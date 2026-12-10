// Package handler — ask.go: conversational AI endpoint over live records.
// Deterministic intent matching, parameterized SQL, role/team scoping and a
// complete audit trail. Query failures are returned as errors, never as zeros.
package handler

import (
	"fmt"
	"math"
	"net/http"
	"sort"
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

type chatHistoryTurn struct {
	Role     string `json:"role"`
	Text     string `json:"text"`
	Intent   string `json:"intent,omitempty"`
	TopicKey string `json:"topic_key,omitempty"`
}

type chatSessionDraft struct {
	Endpoint string `json:"endpoint,omitempty"`
	Type     string `json:"type,omitempty"`
	Title    string `json:"title,omitempty"`
	Message  string `json:"message,omitempty"`
}

// Ask handles POST /api/v1/ai/ask. Besides read-only questions it accepts chat
// attachments: pre-parsed price-list rows (import intent) and uploaded images
// (attached to an announcement). Write intents return a permission-gated
// "execute" action the UI confirms and then runs through the gateway with the
// caller's own session, so the target service's role checks stay in force.
func (h *Handler) Ask(w http.ResponseWriter, r *http.Request) {
	p, _ := services.FromContext(r.Context())
	var req struct {
		Question      string            `json:"question"`
		Attachments   []chatAttachment  `json:"attachments"`
		ImportRows    []map[string]any  `json:"import_rows"`
		ImportHeaders []string          `json:"import_headers"`
		SessionID     string            `json:"session_id"`
		CurrentPath   string            `json:"current_path"`
		History       []chatHistoryTurn `json:"history"`
		LastTopic     string            `json:"last_topic"`
		LastIntent    string            `json:"last_intent"`
		LastDraft     chatSessionDraft  `json:"last_draft"`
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

	headers := req.ImportHeaders
	if len(headers) == 0 && len(req.ImportRows) > 0 {
		for k := range req.ImportRows[0] {
			headers = append(headers, k)
		}
		sort.Strings(headers)
	}

	lastTopic := strings.TrimSpace(req.LastTopic)
	if lastTopic == "" {
		for i := len(req.History) - 1; i >= 0; i-- {
			if tk := strings.TrimSpace(req.History[i].TopicKey); tk != "" {
				lastTopic = tk
				break
			}
			if doc, ok := findCatalogDoc(req.History[i].Text); ok {
				lastTopic = doc.Key
				break
			}
		}
	}

	lastIntent := strings.TrimSpace(req.LastIntent)
	if lastIntent == "" {
		for i := len(req.History) - 1; i >= 0; i-- {
			if in := strings.TrimSpace(req.History[i].Intent); in != "" {
				lastIntent = in
				break
			}
		}
	}

	actx := actionContext{
		question:          q,
		importRowCount:    len(req.ImportRows),
		importHeaders:     headers,
		sessionID:         strings.TrimSpace(req.SessionID),
		currentPath:       strings.TrimSpace(req.CurrentPath),
		history:           req.History,
		lastTopicKey:      lastTopic,
		lastIntent:        lastIntent,
		lastDraftEndpoint: strings.TrimSpace(req.LastDraft.Endpoint),
		lastDraftTitle:    strings.TrimSpace(req.LastDraft.Title),
		lastDraftMessage:  strings.TrimSpace(req.LastDraft.Message),
	}
	for _, a := range req.Attachments {
		if a.FileKey != "" && strings.HasPrefix(strings.ToLower(a.ContentType), "image/") {
			actx.imageKey = a.FileKey
			actx.imageName = a.Name
		}
	}

	intent, answer, action, topicKey, err := h.dispatchAsk(r, p, actx)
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
	if topicKey != "" {
		data["topic_key"] = topicKey
	}
	if action != nil {
		data["action"] = action
	}

	services.JSON(w, http.StatusOK, map[string]any{"data": data})
}

func isExplanatoryManualQuestion(q string) bool {
	s := normalizeKnowledgeQuery(q)
	return containsAny(s, "explain", "manual", "how to use", "how does", "refers to", "what is menu", "what is the menu", "step by step", "detail explanation", "detailed explanation", "user guide", "walkthrough")
}

func (h *Handler) dispatchAsk(r *http.Request, p services.Principal, actx actionContext) (string, string, map[string]any, string, error) {
	access, err := h.loadAccess(r, p)
	if err != nil {
		return "", "", nil, "", err
	}
	q := actx.question

	if isBulkUploadIntent(q, actx.importRowCount) {
		ans, act, err := h.answerBulkUpload(r, p, access, actx)
		return "bulk_import", ans, act, "", err
	}
	qLow := strings.ToLower(strings.TrimSpace(q))
	explicitNav := strings.HasPrefix(qLow, "go to ") || strings.HasPrefix(qLow, "goto ") ||
		strings.HasPrefix(qLow, "open ") || strings.HasPrefix(qLow, "navigate to ") || strings.HasPrefix(qLow, "switch to ")
	if explicitNav {
		if doc, ok := matchNavigationCommand(q); ok {
			ans, act, err := h.answerNavigation(r, p, access, doc)
			return "navigate", ans, act, doc.Key, err
		}
	}
	if isAnnouncementDraftIntent(q, actx) {
		ans, act, err := h.answerAction(r, "create_announcement", p, access, actx)
		return "create_announcement", ans, act, "announcements", err
	}
	if isReportRequest(q) {
		ans, act, err := h.runDynamicReport(r, p, access, q)
		return "report", ans, act, "", err
	}
	if isDetailFollowUp(q) && actx.lastTopicKey != "" {
		ans, act, topicKey := h.answerKnowledge(r, p, access, q, actx.lastTopicKey)
		return "knowledge", ans, act, topicKey, nil
	}
	if isExplanatoryManualQuestion(q) {
		ans, act, topicKey := h.answerKnowledge(r, p, access, q, actx.lastTopicKey)
		return "knowledge", ans, act, topicKey, nil
	}
	if doc, ok := matchNavigationCommand(q); ok {
		ans, act, err := h.answerNavigation(r, p, access, doc)
		return "navigate", ans, act, doc.Key, err
	}
	if actIntent := matchActionIntent(q); actIntent != "" {
		ans, act, err := h.answerAction(r, actIntent, p, access, actx)
		return actIntent, ans, act, "", err
	}

	intent := matchOperationalIntent(q)
	if intent != "" {
		ans, err := h.answerOperational(r, intent, p, access)
		if err != nil {
			return intent, "", nil, "", err
		}
		return intent, ans, h.actionForOperational(r, intent, p, access), "", nil
	}

	if isKnowledgeQuery(q) {
		ans, act, topicKey := h.answerKnowledge(r, p, access, q, actx.lastTopicKey)
		return "knowledge", ans, act, topicKey, nil
	}
	if _, ok := findCatalogDoc(q); ok {
		ans, act, topicKey := h.answerKnowledge(r, p, access, q, actx.lastTopicKey)
		return "knowledge", ans, act, topicKey, nil
	}

	ans, act, topicKey := h.answerConversational(r, p, access, actx)
	return "general", ans, act, topicKey, nil
}

func matchOperationalIntent(q string) string {
	s := strings.ToLower(q)
	switch {
	case strings.Contains(s, "approval") && (strings.Contains(s, "pending") || strings.Contains(s, "awaiting") || strings.Contains(s, "queue") || strings.Contains(s, "need")):
		return "pending_approvals"
	case containsAny(s, "attendance", "present days", "work from home", "wfh"):
		return "my_attendance"
	case containsAny(s, "top ", "biggest deal", "largest deal"):
		return "top_opportunities"
	case containsAny(s, "expense", "claim", "reimburs", "travel bill"):
		return "expenses_summary"
	case containsAny(s, "target", "quota", "goal"):
		return "quota_target"
	case containsAny(s, "pipeline", "opportunit", "deal", "sales summary", "funnel"):
		return "pipeline_summary"
	default:
		return ""
	}
}

func (h *Handler) generalCapabilitiesAnswer(r *http.Request, p services.Principal, access workspaceAccess) string {
	lines := []string{
		"I can guide you through SA Portal, navigate screens, run actions/approvals, validate bulk spreadsheets, and build reports — all strictly within your role permissions.",
	}
	if access.allowed(p, "sales", "opportunities") {
		lines = append(lines, "• “Show my sales pipeline report” or “Create lead: <company>”")
	}
	if access.allowed(p, "leaves", "leaves") {
		lines = append(lines, "• “Apply for leave” or “Leave report this month”")
	}
	if access.allowed(p, "attendance", "attendance") {
		lines = append(lines, "• “Check in WFH” or “My attendance this month”")
	}
	if access.allowed(p, "", "announcements") {
		lines = append(lines, "• “Add announcement: <message>”")
	}
	if access.allowed(p, "", "requests") {
		lines = append(lines, "• “Raise a ticket: <subject>” or “My tickets”")
	}
	visible := 0
	for _, doc := range portalCatalog {
		if h.canSeeCatalogItem(r, p, access, doc) {
			visible++
		}
	}
	lines = append(lines, fmt.Sprintf("• “What modules can I access?” (%d screens enabled) or “Go to <screen>”", visible))
	return strings.Join(lines, "\n")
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

func (h *Handler) answerOperational(r *http.Request, intent string, p services.Principal, access workspaceAccess) (string, error) {
	feature, menu := "", ""
	switch intent {
	case "my_attendance":
		feature, menu = "attendance", "attendance"
	case "expenses_summary":
		feature, menu = "claims", "claims"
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
	question          string
	imageKey          string
	imageName         string
	importRowCount    int
	importHeaders     []string
	sessionID         string
	currentPath       string
	history           []chatHistoryTurn
	lastTopicKey      string
	lastIntent        string
	lastDraftEndpoint string
	lastDraftTitle    string
	lastDraftMessage  string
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

// actionForOperational attaches a scoped quick link to read-only KPI summaries.
func (h *Handler) actionForOperational(_ *http.Request, intent string, p services.Principal, access workspaceAccess) map[string]any {
	switch intent {
	case "my_attendance":
		return map[string]any{"type": "open", "label": "Open attendance", "href": "/attendance"}
	case "expenses_summary":
		return map[string]any{"type": "open", "label": "Open expense claims", "href": "/claims"}
	case "pipeline_summary", "top_opportunities":
		if access.allowed(p, "sales", "sales-dashboard") {
			return map[string]any{"type": "open", "label": "Open Sales Dashboard", "href": "/sales-dashboard"}
		}
		return map[string]any{"type": "open", "label": "Open opportunities", "href": "/opportunities"}
	}
	return nil
}
