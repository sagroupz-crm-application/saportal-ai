// Package handler — ask.go: conversational AI endpoint over live records.
// Deterministic intent matching, parameterized SQL, role/team scoping and a
// complete audit trail. Query failures are returned as errors, never as zeros.
package handler

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"ai/services"
)

const maxQuestionRunes = 500
const maxImportRows = 2000

// chatAttachment is a file the user attached to a chat message. Excel price
// lists are parsed client-side and arrive as import_rows; images arrive as an
// uploaded blob file_key (via the announcements image uploader).
type chatAttachment struct {
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	FileKey     string `json:"file_key"`
}

// Ask handles POST /api/v1/ai/ask. Besides read-only questions it accepts chat
// attachments: pre-parsed price-list rows (import intent) and uploaded images
// (attached to an announcement). Write intents return a permission-gated
// "execute" action the UI confirms and then runs through the gateway with the
// caller's own session, so the target service's role checks stay in force.
func (h *Handler) Ask(w http.ResponseWriter, r *http.Request) {
	p, _ := services.FromContext(r.Context())
	var req struct {
		Question    string           `json:"question"`
		Attachments []chatAttachment `json:"attachments"`
		ImportRows  []map[string]any `json:"import_rows"`
	}
	if err := services.Decode(r, &req); err != nil {
		services.Error(w, r, err)
		return
	}
	q := strings.TrimSpace(req.Question)
	if q == "" && len(req.ImportRows) == 0 && len(req.Attachments) == 0 {
		services.Error(w, r, services.BadRequest("question is required"))
		return
	}
	if utf8.RuneCountInString(q) > maxQuestionRunes {
		services.Error(w, r, services.BadRequest("question must be 500 characters or fewer"))
		return
	}
	if len(req.Attachments) > 5 {
		services.Error(w, r, services.BadRequest("at most 5 attachments are allowed per message"))
		return
	}
	if len(req.ImportRows) > maxImportRows {
		services.Error(w, r, services.BadRequest(fmt.Sprintf("at most %d import rows are allowed per message", maxImportRows)))
		return
	}

	intent := matchIntent(q, len(req.ImportRows))
	actx := actionContext{question: q, importRowCount: len(req.ImportRows)}
	for _, a := range req.Attachments {
		if a.FileKey != "" && strings.HasPrefix(strings.ToLower(a.ContentType), "image/") {
			actx.imageKey = a.FileKey
			actx.imageName = a.Name
		}
	}
	answer, err := h.answer(r, intent, p, actx)
	if err != nil {
		services.Error(w, r, err)
		return
	}

	// Audit trail — logging must not change an otherwise valid answer.
	_, _ = h.DB.Exec(r.Context(),
		`INSERT INTO ai_query_logs (org_id, user_id, question, intent) VALUES ($1,$2,$3,$4)`,
		p.OrgID, p.UserID, q, intent)

	data := map[string]any{
		"intent": intent, "question": q, "answer": answer,
		"answered_at": time.Now().UTC(),
	}
	if action := h.actionFor(r, intent, p, actx); action != nil {
		data["action"] = action
	}

	services.JSON(w, http.StatusOK, map[string]any{"data": data})
}

func matchIntent(q string, importRowCount int) string {
	s := strings.ToLower(q)
	has := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(s, word) {
				return true
			}
		}
		return false
	}
	if importRowCount > 0 || (has("import", "upload") && has("price list", "pricelist", "price sheet", "product")) {
		return "import_products"
	}
	if has("announcement", "announce", "broadcast", "circular") &&
		(has("add", "create", "post", "publish", "share", "send", "put up", "make") || strings.Contains(s, "announce:") || strings.Contains(s, "announcement:")) {
		return "create_announcement"
	}
	if has("my ticket", "my request", "my open ticket", "show my ticket", "list my ticket", "view my ticket", "track my ticket") {
		return "my_tickets"
	}
	if has("ticket", "request", "issue") &&
		(has("raise", "create", "log", "file", "open", "submit", "report", "need") || strings.Contains(s, "ticket:") || strings.Contains(s, "request:")) {
		return "create_ticket"
	}
	switch {
	case strings.Contains(s, "approval") && (strings.Contains(s, "pending") || strings.Contains(s, "awaiting") || strings.Contains(s, "queue") || strings.Contains(s, "need")):
		return "pending_approvals"
	case has("attendance", "check in", "check-in", "checkin", "present days", "work from home", "wfh"):
		return "my_attendance"
	case has("top ", "biggest deal", "largest deal"):
		return "top_opportunities"
	case (has("apply", "request", "book", "want", "need", "raise", "file") && strings.Contains(s, "leave")) || has("apply for leave", "leave application"):
		return "apply_leave"
	case has("expense", "claim", "reimburs", "travel bill"):
		return "expenses_summary"
	case has("target", "quota", "goal"):
		return "quota_target"
	case has("pipeline", "opportunit", "deal", "sales summary", "funnel"):
		return "pipeline_summary"
	default:
		return "general"
	}
}

func formatIndianInt(n int64) string {
	if n < 0 {
		return "-" + formatIndianInt(-n)
	}
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	last3 := s[len(s)-3:]
	rest := s[:len(s)-3]
	var parts []string
	for len(rest) > 2 {
		parts = append([]string{rest[len(rest)-2:]}, parts...)
		rest = rest[:len(rest)-2]
	}
	if len(rest) > 0 {
		parts = append([]string{rest}, parts...)
	}
	return fmt.Sprintf("%s,%s", strings.Join(parts, ","), last3)
}

func money(v float64) string {
	if v >= 10000000 {
		return fmt.Sprintf("₹%.2f Cr", v/10000000)
	}
	if v >= 100000 {
		return fmt.Sprintf("₹%.2f L", v/100000)
	}
	return "₹" + formatIndianInt(int64(math.Round(v)))
}

func (h *Handler) answer(r *http.Request, intent string, p services.Principal, actx actionContext) (string, error) {
	if intent == "general" {
		return "I can answer questions about your SA Portal data — and I can also do things for you. Try:\n" +
			"• “Show my sales pipeline” — opportunity counts and value by stage\n" +
			"• “What is pending my approval?” — your actionable approval queue\n" +
			"• “My attendance this month” — your check-in summary\n" +
			"• “Top opportunities” — biggest open deals in your access scope\n" +
			"• “Expenses this month” — claim and reimbursement status\n" +
			"• “My target / quota” — targets vs closed amount\n" +
			"• “Add announcement: <your message>” — posts a company notice after you confirm\n" +
			"• “Import this price list” with the Excel file attached — imports products in bulk\n" +
			"• “Raise a ticket: <subject>” — logs a request through the approval chain\n" +
			"• “Apply for leave” — fill and submit the leave form right here", nil
	}

	access, err := h.loadAccess(r, p)
	if err != nil {
		return "", err
	}
	feature, menu := "", ""
	switch intent {
	case "my_attendance":
		feature, menu = "attendance", "attendance"
	case "apply_leave":
		feature, menu = "leaves", "leaves"
	case "expenses_summary":
		feature, menu = "claims", "claims"
	case "create_announcement":
		feature, menu = "", "announcements"
	case "import_products":
		feature, menu = "sales", "products"
	case "create_ticket", "my_tickets":
		feature, menu = "", "requests"
	default:
		feature, menu = "sales", "opportunities"
	}
	if intent == "pending_approvals" {
		if !access.allowed(p, "sales", "opportunities") && !access.allowed(p, "claims", "claims") &&
			!access.allowed(p, "leaves", "leaves") && !access.allowed(p, "attendance", "attendance") {
			return "", services.Forbidden("no approval-enabled modules are available for your role or workspace")
		}
	} else if !access.allowed(p, feature, menu) {
		return "", services.Forbidden("this action is not enabled for your role or workspace")
	}

	if intent == "create_announcement" {
		text := extractAnnouncementText(actx.question)
		if text == "" {
			return "", services.BadRequest("tell me the announcement text, e.g. “add announcement: welcome to the team”")
		}
		out := "I will post this announcement to the company feed — confirm below:\n\n“" + text + "”"
		if actx.imageKey != "" {
			out += "\n\nWith the attached image (" + actx.imageName + ")."
		}
		return out, nil
	}

	if intent == "import_products" {
		if actx.importRowCount == 0 {
			return "Attach the price-list Excel file and I will map its columns (segment, vertical, brand, sub-brand, code, description, stock, units, prices) and import every row. Rows are matched by item code, so re-importing updates prices instead of duplicating.", nil
		}
		return fmt.Sprintf("I parsed %d item row(s) from your Excel file. Confirm below and I will import them into the product master — existing item codes get updated, new ones are created.", actx.importRowCount), nil
	}

	if intent == "create_ticket" {
		subject := extractTicketSubject(actx.question)
		if subject == "" {
			return "", services.BadRequest("tell me what the ticket is about, e.g. “raise a ticket: my laptop charger is broken”")
		}
		return "I will raise a request for you — the form below is pre-filled with your subject. Pick the request type, add any details, and submit. It goes through the same approval chain as the Requests page.", nil
	}

	if intent == "my_tickets" {
		return "Your requests live on the Requests screen — open it below to track status and approvals.", nil
	}

	scope, err := h.resolveDataScope(r, p, "", "", "")
	if err != nil {
		return "", err
	}
	args := scope.args(p)

	switch intent {
	case "pending_approvals":
		lines := []string{}
		if access.allowed(p, "sales", "opportunities") {
			rows, err := h.DB.Query(r.Context(), `
				SELECT COALESCE(pr.opportunity_number,'Opportunity'), pr.name, COALESCE(pr.target_value,0)
				FROM projects pr
				WHERE org_in_subtree(pr.org_id,$1) AND pr.approval_status = 'pending'
				  AND (pr.approver_id = $2 OR $3)
				ORDER BY pr.created_at LIMIT 10`,
				p.OrgID, p.UserID, p.Role == services.RoleSuperAdmin || p.Role == services.RoleHRAdmin || p.Role == services.RoleMD)
			if err != nil {
				return "", err
			}
			for rows.Next() {
				var no, name string
				var value float64
				if err := rows.Scan(&no, &name, &value); err != nil {
					rows.Close()
					return "", err
				}
				lines = append(lines, fmt.Sprintf("• Opportunity %s “%s” — %s", no, name, money(value)))
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return "", err
			}
		}
		pending, err := h.pendingApprovalCounts(r, p, access)
		if err != nil {
			return "", err
		}
		if pending.Stage > 0 {
			lines = append(lines, fmt.Sprintf("• %d stage-change %s awaiting a decision.", pending.Stage, plural(pending.Stage, "request", "requests")))
		}
		if pending.Claims > 0 {
			lines = append(lines, fmt.Sprintf("• %d expense %s awaiting your decision.", pending.Claims, plural(pending.Claims, "claim", "claims")))
		}
		if pending.Leaves > 0 {
			lines = append(lines, fmt.Sprintf("• %d leave %s awaiting your decision.", pending.Leaves, plural(pending.Leaves, "request", "requests")))
		}
		if len(lines) == 0 {
			return "No approvals are currently assigned to you.", nil
		}
		return "Your actionable approval queue:\n" + strings.Join(lines, "\n"), nil

	case "my_attendance":
		var days, office, wfh, site, od, pending int
		if err := h.DB.QueryRow(r.Context(), `
			SELECT count(*), count(*) FILTER (WHERE work_mode = 'office'),
			       count(*) FILTER (WHERE work_mode = 'wfh'), count(*) FILTER (WHERE work_mode = 'site_visit'),
			       count(*) FILTER (WHERE work_mode = 'od'),
			       count(*) FILTER (WHERE approval IN ('pending_lead','pending_hr'))
			FROM daily_logs
			WHERE org_id = $1 AND user_id = $2 AND date_trunc('month', day) = date_trunc('month', now())`,
			p.OrgID, p.UserID).Scan(&days, &office, &wfh, &site, &od, &pending); err != nil {
			return "", err
		}
		return fmt.Sprintf("Your attendance this month:\n• Days logged: %d\n• Office: %d | WFH: %d | Site visit: %d | OD: %d\n• Pending approvals: %d",
			days, office, wfh, site, od, pending), nil

	case "apply_leave":
		return "Fill in the quick leave form below — it submits straight to the leave workflow with the same validations and approvals as the Leaves screen.", nil

	case "top_opportunities":
		rows, err := h.DB.Query(r.Context(), salesScopeCTE+`
			SELECT s.name, COALESCE(sm.name,'—'), COALESCE(sm.percentage,0), COALESCE(s.target_value,0)
			FROM scoped s LEFT JOIN stage_master sm ON sm.id = s.stage_id
			WHERE s.stage_outcome IS DISTINCT FROM 'won' AND s.stage_outcome IS DISTINCT FROM 'lost'
			ORDER BY s.target_value DESC NULLS LAST LIMIT 5`, args...)
		if err != nil {
			return "", err
		}
		lines := []string{}
		for rows.Next() {
			var name, stage string
			var pct, value float64
			if err := rows.Scan(&name, &stage, &pct, &value); err != nil {
				rows.Close()
				return "", err
			}
			lines = append(lines, fmt.Sprintf("%d. %s — %s (%.0f%%) — %s", len(lines)+1, name, stage, pct, money(value)))
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return "", err
		}
		if len(lines) == 0 {
			return "No open opportunities are available in your current access scope.", nil
		}
		return "Top open opportunities by target value:\n" + strings.Join(lines, "\n"), nil

	case "expenses_summary":
		var submitted, approved, rejected, paid int
		var sumSubmitted, sumApproved, sumPaid float64
		if err := h.DB.QueryRow(r.Context(), scopeUsersCTE+`
			SELECT count(*) FILTER (WHERE c.status IN ('submitted','tier1_approved')),
			       count(*) FILTER (WHERE c.status = 'tier2_approved'), count(*) FILTER (WHERE c.status = 'rejected'),
			       count(*) FILTER (WHERE c.payment_status = 'paid'),
			       COALESCE(sum(c.total_amount) FILTER (WHERE c.status IN ('submitted','tier1_approved')),0),
			       COALESCE(sum(c.total_amount) FILTER (WHERE c.status = 'tier2_approved'),0),
			       COALESCE(sum(c.total_amount) FILTER (WHERE c.payment_status = 'paid'),0)
			FROM claims c
			WHERE org_in_subtree(c.org_id,$1) AND date_trunc('month', c.created_at) = date_trunc('month', now())
			  AND (($2='' AND $3='' AND $4='') OR c.user_id IN (SELECT id FROM scope_users))`, args...).
			Scan(&submitted, &approved, &rejected, &paid, &sumSubmitted, &sumApproved, &sumPaid); err != nil {
			return "", err
		}
		return fmt.Sprintf("Expense claims this month for your access scope:\n• Pending: %d (%s)\n• Approved: %d (%s)\n• Rejected: %d\n• Reimbursed (paid): %d (%s)",
			submitted, money(sumSubmitted), approved, money(sumApproved), rejected, paid, money(sumPaid)), nil

	case "quota_target":
		rows, err := h.DB.Query(r.Context(), scopeUsersCTE+`
			SELECT COALESCE(t.title,'Sales target'), t.period_start, t.period_end, COALESCE(t.target_amount,0),
			       COALESCE((SELECT sum(pr.closed_amount) FROM projects pr
			                 JOIN stage_master sm ON sm.id=pr.stage_id
			                 WHERE org_in_subtree(pr.org_id,$1) AND sm.outcome='won'
			                   AND pr.closed_at >= t.period_start AND pr.closed_at < t.period_end + 1
			                   AND (pr.salesperson_id=t.user_id OR pr.lead_source_user_id=t.user_id OR pr.created_by=t.user_id
			                        OR EXISTS(SELECT 1 FROM project_members pm WHERE pm.project_id=pr.id AND pm.user_id=t.user_id))),0)
			FROM targets t
			WHERE org_in_subtree(t.org_id,$1) AND t.period_end >= now()::date
			  AND (($2='' AND $3='' AND $4='') OR t.user_id IN (SELECT id FROM scope_users))
			ORDER BY t.period_start LIMIT 5`, args...)
		if err != nil {
			return "", err
		}
		lines := []string{}
		for rows.Next() {
			var title string
			var start, end time.Time
			var target, closed float64
			if err := rows.Scan(&title, &start, &end, &target, &closed); err != nil {
				rows.Close()
				return "", err
			}
			pct := 0.0
			if target > 0 {
				pct = closed / target * 100
			}
			lines = append(lines, fmt.Sprintf("• %s (%s → %s): target %s, closed %s (%.0f%%)",
				title, start.Format("Jan 2"), end.Format("Jan 2"), money(target), money(closed), pct))
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return "", err
		}
		if len(lines) == 0 {
			return "No active targets are configured in your current access scope. Contact an administrator to configure sales targets.", nil
		}
		return "Active targets and closure progress:\n" + strings.Join(lines, "\n"), nil

	case "pipeline_summary":
		var total int
		var openSum, closedSum float64
		if err := h.DB.QueryRow(r.Context(), salesScopeCTE+`
			SELECT count(*),
			       COALESCE(sum(s.target_value) FILTER (WHERE s.stage_outcome IS DISTINCT FROM 'won' AND s.stage_outcome IS DISTINCT FROM 'lost'),0),
			       COALESCE(sum(s.closed_amount) FILTER (WHERE s.stage_outcome = 'won'),0)
			FROM scoped s`, args...).Scan(&total, &openSum, &closedSum); err != nil {
			return "", err
		}
		rows, err := h.DB.Query(r.Context(), salesScopeCTE+`
			SELECT COALESCE(sm.name,'—'), count(*), COALESCE(sum(s.target_value),0)
			FROM scoped s LEFT JOIN stage_master sm ON sm.id = s.stage_id
			WHERE s.stage_outcome IS DISTINCT FROM 'won' AND s.stage_outcome IS DISTINCT FROM 'lost'
			GROUP BY sm.name ORDER BY 3 DESC LIMIT 6`, args...)
		if err != nil {
			return "", err
		}
		stageLines := []string{}
		for rows.Next() {
			var name string
			var count int
			var value float64
			if err := rows.Scan(&name, &count, &value); err != nil {
				rows.Close()
				return "", err
			}
			stageLines = append(stageLines, fmt.Sprintf("• %s: %d deals, %s", name, count, money(value)))
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return "", err
		}
		out := fmt.Sprintf("Sales pipeline for your access scope:\n• Total opportunities: %d\n• Open pipeline value: %s\n• Won (closed) value: %s",
			total, money(openSum), money(closedSum))
		if len(stageLines) > 0 {
			out += "\nOpen pipeline by stage:\n" + strings.Join(stageLines, "\n")
		}
		return out, nil
	}

	return "", services.BadRequest("unsupported question")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// actionContext carries the parsed request context an action card needs:
// the raw question (to recover the announcement text), an uploaded image
// file_key, and the count of pre-parsed price-list rows.
type actionContext struct {
	question       string
	imageKey       string
	imageName      string
	importRowCount int
}

// extractAnnouncementText removes the trigger phrase ("add announcement:",
// "please post an announcement that …") and returns the notice body.
func extractAnnouncementText(q string) string {
	s := strings.TrimSpace(q)
	lower := strings.ToLower(s)
	cut := func(prefix string) (string, bool) {
		if strings.HasPrefix(lower, prefix) {
			return strings.TrimSpace(s[len(prefix):]), true
		}
		return s, false
	}
	for _, prefix := range []string{
		"add an announcement:", "add announcement:", "announcement:", "announce:",
		"post an announcement:", "post announcement:", "create an announcement:", "create announcement:",
		"publish an announcement:", "publish announcement:", "broadcast:", "share an announcement:",
	} {
		if rest, ok := cut(prefix); ok {
			return trimAnnouncement(rest)
		}
	}
	// Inline phrasing: "post an announcement that the office is closed tomorrow".
	for _, marker := range []string{"announcement that", "announce that", "announce "} {
		if i := strings.Index(lower, marker); i >= 0 {
			return trimAnnouncement(s[i+len(marker):])
		}
	}
	return trimAnnouncement(s)
}

func trimAnnouncement(s string) string {
	s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "\"'"))
	if i := strings.Index(s, " that "); i > 0 && i < 12 {
		s = strings.TrimSpace(s[i+5:])
	}
	if len(s) > 1000 {
		runes := []rune(s)
		s = string(runes[:1000])
	}
	return s
}

func announcementTitle(text string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= 60 {
		return string(runes)
	}
	return string(runes[:57]) + "…"
}

// extractTicketSubject removes the trigger phrase ("raise a ticket:",
// "report an issue that …") and returns the request subject.
func extractTicketSubject(q string) string {
	s := strings.TrimSpace(q)
	lower := strings.ToLower(s)
	cut := func(prefix string) (string, bool) {
		if strings.HasPrefix(lower, prefix) {
			return strings.TrimSpace(s[len(prefix):]), true
		}
		return s, false
	}
	for _, prefix := range []string{
		"raise a ticket:", "raise ticket:", "ticket:", "create a ticket:", "create ticket:",
		"log a ticket:", "log ticket:", "file a ticket:", "file ticket:", "open a ticket:",
		"open ticket:", "submit a ticket:", "submit ticket:", "raise a request:", "raise request:",
		"create a request:", "create request:", "submit a request:", "submit request:", "request:",
		"report an issue:", "report issue:", "report a problem:", "report problem:",
	} {
		if rest, ok := cut(prefix); ok {
			return trimAnnouncement(rest)
		}
	}
	for _, marker := range []string{"ticket that", "ticket for", "ticket about", "request that", "request for", "issue with", "issue:"} {
		if i := strings.Index(lower, marker); i >= 0 {
			return trimAnnouncement(s[i+len(marker):])
		}
	}
	return trimAnnouncement(s)
}

// actionFor maps an intent to a structured follow-up the chat widget renders:
// a mini-form submitted through the real API, a deep-link into a screen, or an
// "execute" card the user confirms to run a write through the gateway with
// their own session (target services keep enforcing role permissions).
// Nil means the intent is text-only. Access checks mirror answer().
func (h *Handler) actionFor(r *http.Request, intent string, p services.Principal, actx actionContext) map[string]any {
	switch intent {
	case "apply_leave":
		access, err := h.loadAccess(r, p)
		if err != nil || !access.allowed(p, "leaves", "leaves") {
			return nil
		}
		return map[string]any{
			"type":            "form",
			"title":           "Apply for leave",
			"endpoint":        "/api/v1/leaves/requests",
			"method":          "POST",
			"success_message": "Leave request submitted for approval.",
			"fields": []map[string]any{
				{"name": "leave_type_id", "label": "Leave type", "type": "select", "options_endpoint": "/api/v1/leaves/types", "option_label": "name", "option_value": "id", "required": true},
				{"name": "from_day", "label": "From date", "type": "date", "required": true},
				{"name": "to_day", "label": "To date", "type": "date", "required": true},
				{"name": "session", "label": "Session", "type": "select", "required": true, "options": []map[string]string{
					{"value": "full", "label": "Full day"},
					{"value": "first_half", "label": "First half"},
					{"value": "second_half", "label": "Second half"},
				}},
				{"name": "reason", "label": "Reason", "type": "textarea"},
			},
		}
	case "create_announcement":
		access, err := h.loadAccess(r, p)
		if err != nil || !access.allowed(p, "", "announcements") {
			return nil
		}
		text := extractAnnouncementText(actx.question)
		if text == "" {
			return nil
		}
		payload := map[string]any{
			"type": "general", "title": announcementTitle(text), "message": text,
		}
		if actx.imageKey != "" {
			payload["image_file_key"] = actx.imageKey
		}
		return map[string]any{
			"type":            "execute",
			"title":           "Post announcement to the company feed",
			"summary":         text,
			"endpoint":        "/api/v1/announcements",
			"method":          "POST",
			"payload":         payload,
			"confirm_label":   "Post announcement",
			"success_message": "Announcement posted to the feed.",
		}
	case "import_products":
		access, err := h.loadAccess(r, p)
		if err != nil || !access.allowed(p, "sales", "products") {
			return nil
		}
		if actx.importRowCount == 0 {
			return nil
		}
		return map[string]any{
			"type":              "execute",
			"title":             fmt.Sprintf("Import %d price-list row(s) into the product master", actx.importRowCount),
			"summary":           "Excel rows are matched by item code — existing items are updated with the new prices, new item codes are created.",
			"endpoint":          "/api/v1/products/import",
			"method":            "POST",
			"payload_from_rows": true,
			"confirm_label":     fmt.Sprintf("Import %d row(s)", actx.importRowCount),
			"success_message":   "Price list imported into the product master.",
		}
	case "create_ticket":
		access, err := h.loadAccess(r, p)
		if err != nil || !access.allowed(p, "", "requests") {
			return nil
		}
		subject := extractTicketSubject(actx.question)
		if subject == "" {
			return nil
		}
		return map[string]any{
			"type":            "form",
			"title":           "Raise a request",
			"endpoint":        "/api/v1/tickets",
			"method":          "POST",
			"success_message": "Request raised — it is now in the approval chain.",
			"fields": []map[string]any{
				{"name": "request_type_id", "label": "Request type", "type": "select", "options_endpoint": "/api/v1/request-types", "option_label": "name", "option_value": "id", "required": true},
				{"name": "subject", "label": "Subject", "type": "text", "required": true, "value": subject},
				{"name": "description", "label": "Details", "type": "textarea"},
			},
		}
	case "my_tickets":
		access, err := h.loadAccess(r, p)
		if err != nil || !access.allowed(p, "", "requests") {
			return nil
		}
		return map[string]any{"type": "open", "label": "Open my requests", "href": "/requests"}
	case "my_attendance":
		return map[string]any{"type": "open", "label": "Open attendance", "href": "/attendance"}
	case "expenses_summary":
		return map[string]any{"type": "open", "label": "Open expense claims", "href": "/claims"}
	}
	return nil
}
