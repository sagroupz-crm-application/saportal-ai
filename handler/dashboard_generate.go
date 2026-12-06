// Package handler — dashboard_generate.go: prompt → personalized dashboard.
// The model may only pick widgets from a fixed catalog (ids + whitelisted
// params) so generated dashboards can never reach arbitrary data. When no AI
// provider is configured or the model output is unusable, a deterministic
// keyword matcher produces a sensible dashboard instead — the feature always
// works, with or without an API key.
package handler

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"ai/services"
)

// dashboardWidget describes one catalog entry: what it shows, the perspective
// it belongs to, and which params the renderer accepts.
type dashboardWidget struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Perspective string   `json:"perspective"` // sales | people | finance | operations | cross
	Description string   `json:"description"`
	Params      []string `json:"params,omitempty"` // allowed param keys (period, limit, days)
}

var dashboardCatalog = []dashboardWidget{
	{ID: "sales_kpis", Title: "Sales KPIs", Perspective: "sales", Description: "Cards: total opportunities, target value, closed won, open pipeline and win rate."},
	{ID: "sales_created_trend", Title: "New opportunities trend", Perspective: "sales", Description: "Bar + line of new opportunities and target value per week or month.", Params: []string{"period"}},
	{ID: "sales_closed_trend", Title: "Closed won trend", Perspective: "sales", Description: "Bar + line of closed-won value and wins per week or month.", Params: []string{"period"}},
	{ID: "sales_funnel", Title: "Pipeline by stage", Perspective: "sales", Description: "Horizontal bars of open pipeline value grouped by opportunity stage."},
	{ID: "sales_outcomes", Title: "Outcomes split", Perspective: "sales", Description: "Donut of open vs won vs lost opportunities."},
	{ID: "sales_by_user", Title: "Top performers", Perspective: "sales", Description: "Table of people ranked by closed value, with deals and wins.", Params: []string{"limit"}},
	{ID: "sales_targets", Title: "Sales targets & attainment", Perspective: "sales", Description: "Target vs achieved amounts with monthly split progress."},
	{ID: "goals_progress", Title: "My goals & appraisal", Perspective: "people", Description: "Active performance goals, quarterly marks and average."},
	{ID: "attendance_summary", Title: "My attendance this month", Perspective: "people", Description: "Days logged split by office, WFH, site visit and OD, plus pending approvals."},
	{ID: "visits_week", Title: "My visits & distance", Perspective: "people", Description: "Visit count and total kilometres for the selected number of days.", Params: []string{"days"}},
	{ID: "timesheet_week", Title: "My timesheet", Perspective: "people", Description: "Recent timesheet entries with project, hours and status.", Params: []string{"days"}},
	{ID: "leaves_balance", Title: "My leave balances", Perspective: "people", Description: "Remaining leave days per leave type."},
	{ID: "payroll_status", Title: "My payslips", Perspective: "people", Description: "Recent payroll runs and net pay."},
	{ID: "claims_status", Title: "Expense claims status", Perspective: "finance", Description: "Claims this month by status: pending, approved, rejected, reimbursed.", Params: []string{"days"}},
	{ID: "order_collections", Title: "Orders & collections", Perspective: "operations", Description: "Sales orders with totals and collection (paid vs outstanding) status."},
	{ID: "service_work", Title: "Service dispatch board", Perspective: "operations", Description: "Service orders by status with technician assignment."},
	{ID: "beat_tasks", Title: "My beat & tasks", Perspective: "operations", Description: "Upcoming beat schedule and open collaborative tasks."},
	{ID: "approvals_sla", Title: "Approvals & SLA", Perspective: "cross", Description: "Pending approvals across modules, overdue counts and oldest waiting item."},
	{ID: "weekly_digest", Title: "AI weekly digest", Perspective: "cross", Description: "AI-written summary of this week's activity in the workspace."},
}

var catalogByID = func() map[string]dashboardWidget {
	m := map[string]dashboardWidget{}
	for _, w := range dashboardCatalog {
		m[w.ID] = w
	}
	return m
}()

const maxPromptRunes = 600

type generatedTile struct {
	ID     string         `json:"id"`
	Title  string         `json:"title,omitempty"`
	Size   string         `json:"size,omitempty"`
	Params map[string]any `json:"params,omitempty"` // models emit numbers; normalized to strings below
}

type generatedDashboard struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Widgets     []generatedTile `json:"widgets"`
	Source      string          `json:"source,omitempty"`
}

// GenerateDashboard handles POST /api/v1/ai/dashboards/generate {"prompt": ...}.
func (h *Handler) GenerateDashboard(w http.ResponseWriter, r *http.Request) {
	p, _ := services.FromContext(r.Context())
	var req struct {
		Prompt string `json:"prompt"`
	}
	if err := services.Decode(r, &req); err != nil {
		services.Error(w, r, err)
		return
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		services.Error(w, r, services.BadRequest("prompt is required"))
		return
	}
	if utf8.RuneCountInString(prompt) > maxPromptRunes {
		services.Error(w, r, services.BadRequest("prompt must be 600 characters or fewer"))
		return
	}

	result, source, err := h.generateDashboardConfig(r, prompt)
	if err != nil {
		// Provider missing or failed: fall back to the deterministic matcher so
		// the feature always returns something useful.
		slog.Warn("dashboard generate fell back to keywords", "err", err)
		result = matchDashboardByKeywords(prompt)
		source = "keywords"
	}

	_, _ = h.DB.Exec(r.Context(),
		`INSERT INTO ai_query_logs (org_id, user_id, question, intent) VALUES ($1,$2,$3,$4)`,
		p.OrgID, p.UserID, prompt, "dashboard_generate")

	services.JSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"name": result.Name, "description": result.Description,
		"widgets": result.Widgets, "source": source,
	}})
}

func (h *Handler) generateDashboardConfig(r *http.Request, prompt string) (generatedDashboard, string, error) {
	model, err := h.modelForRequest(r)
	if err != nil {
		return generatedDashboard{}, "", err
	}
	catalogJSON, _ := json.Marshal(dashboardCatalog)
	system := fmt.Sprintf(`You compose personalized dashboards for a business portal.
Available widgets (pick ONLY these ids):
%s
Rules:
- Choose 2 to 8 widgets that best match the user's request, ordered by importance.
- "params" is optional and only these keys are allowed per widget: period (week|month|quarter|year) for trend widgets, limit (number) for tables, days (number, default 7) for time windows.
- "size" is "half" (default) or "full".
- Reply with ONE JSON object only: {"name": short title, "description": one line, "widgets": [{"id","title?","size?","params?"}]}.`, catalogJSON)

	raw, err := requestModelJSON(r.Context(), model, []map[string]string{
		{"role": "system", "content": system},
		{"role": "user", "content": prompt},
	}, 1200)
	if err != nil {
		return generatedDashboard{}, "", err
	}
	var parsed generatedDashboard
	if err := json.Unmarshal([]byte(extractJSON(raw)), &parsed); err != nil {
		slog.Warn("dashboard generate: unreadable AI payload", "raw", abbreviate(raw, 400))
		return generatedDashboard{}, "", services.BadRequest("the AI returned an unreadable dashboard")
	}
	normalized, err := validateDashboard(parsed)
	if err != nil {
		return generatedDashboard{}, "", err
	}
	return normalized, "ai", nil
}

// validateDashboard drops unknown widgets and illegal params, normalizes
// sizes, dedupes, and enforces the widget budget. It errors only when nothing
// usable remains.
func validateDashboard(in generatedDashboard) (generatedDashboard, error) {
	out := generatedDashboard{
		Name:        strings.TrimSpace(in.Name),
		Description: strings.TrimSpace(in.Description),
	}
	if len([]rune(out.Name)) > 120 {
		out.Name = string([]rune(out.Name)[:120])
	}
	if out.Name == "" {
		out.Name = "My dashboard"
	}
	seen := map[string]bool{}
	for _, tile := range in.Widgets {
		cat, ok := catalogByID[strings.TrimSpace(tile.ID)]
		if !ok || seen[cat.ID] {
			continue
		}
		seen[cat.ID] = true
		clean := generatedTile{ID: cat.ID, Title: strings.TrimSpace(tile.Title), Size: tile.Size}
		if clean.Size != "full" {
			clean.Size = "half"
		}
		if len(clean.Title) > 120 {
			clean.Title = string([]rune(clean.Title)[:120])
		}
		if len(tile.Params) > 0 {
			allowed := map[string]bool{}
			for _, k := range cat.Params {
				allowed[k] = true
			}
			params := map[string]any{}
			for k, v := range tile.Params {
				s := strings.TrimSpace(fmt.Sprintf("%v", v))
				if !allowed[k] || s == "" || len(s) > 20 {
					continue
				}
				params[k] = s
			}
			if len(params) > 0 {
				clean.Params = params
			}
		}
		out.Widgets = append(out.Widgets, clean)
		if len(out.Widgets) >= 8 {
			break
		}
	}
	if len(out.Widgets) == 0 {
		return out, services.BadRequest("no known widgets were selected")
	}
	return out, nil
}

// extractJSON pulls the first {...} block out of a model reply that may wrap
// the JSON in markdown fences or prose.
func extractJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "```") {
		raw = strings.TrimPrefix(raw, "```json")
		raw = strings.TrimPrefix(raw, "```")
		if idx := strings.LastIndex(raw, "```"); idx > 0 {
			raw = raw[:idx]
		}
		raw = strings.TrimSpace(raw)
	}
	if start := strings.Index(raw, "{"); start > 0 {
		raw = raw[start:]
	}
	if end := strings.LastIndex(raw, "}"); end >= 0 && end < len(raw)-1 {
		raw = raw[:end+1]
	}
	return raw
}

// matchDashboardByKeywords is the offline fallback: keyword rules map a prompt
// to a sensible widget set so "customize dashboard" works with no AI provider.
func matchDashboardByKeywords(prompt string) generatedDashboard {
	s := strings.ToLower(prompt)
	has := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(s, word) {
				return true
			}
		}
		return false
	}

	var tiles []generatedTile
	seen := map[string]bool{}
	add := func(id string, params ...string) {
		if seen[id] {
			return
		}
		seen[id] = true
		tile := generatedTile{ID: id, Size: "half"}
		if len(params)%2 == 0 && len(params) > 0 {
			tile.Params = map[string]any{}
			for i := 0; i < len(params); i += 2 {
				tile.Params[params[i]] = params[i+1]
			}
		}
		tiles = append(tiles, tile)
	}

	// Union of every rule that matches — a prompt like "sales pipeline and
	// pending approvals" should surface both perspectives, not just the first.
	if has("attendance", "check in", "check-in", "present") {
		add("attendance_summary")
		add("leaves_balance")
	}
	if has("visit", "field", "km", "kilomet", "travel log") {
		add("visits_week")
		add("beat_tasks")
	}
	if has("expense", "claim", "reimburs", "bill") {
		add("claims_status")
	}
	if has("leave", "holiday", "vacation") {
		add("leaves_balance")
		add("attendance_summary")
	}
	if has("timesheet", "hours", "effort") {
		add("timesheet_week")
	}
	if has("payroll", "payslip", "salary") {
		add("payroll_status")
	}
	if has("goal", "appraisal", "performance review") {
		add("goals_progress")
	}
	if has("target", "quota") {
		add("sales_targets")
	}
	if has("order", "collection", "payment") {
		add("order_collections")
	}
	if has("service", "technician", "dispatch") {
		add("service_work")
	}
	if has("team", "perform", "leaderboard", "user wise") {
		add("sales_by_user", "limit", "8")
	}
	if has("sales", "pipeline", "deal", "opportunit", "funnel", "revenue", "closure") {
		add("sales_kpis")
		add("sales_created_trend", "period", "month")
		add("sales_closed_trend", "period", "month")
		add("sales_funnel")
		add("sales_outcomes")
	}
	if has("approval", "pending", "sla") {
		add("approvals_sla")
	}
	if len(tiles) == 0 {
		add("sales_kpis")
		add("sales_funnel")
		add("approvals_sla")
		add("weekly_digest")
	}
	// Cap the union so a broad prompt does not overflow the grid.
	if len(tiles) > 6 {
		tiles = tiles[:6]
	}
	if !seen["weekly_digest"] && len(tiles) < 6 && has("summary", "digest", "brief", "overview", "week") {
		add("weekly_digest")
	}

	name := titleFromPrompt(prompt)
	return generatedDashboard{Name: name, Description: "Generated from: " + abbreviate(prompt, 120), Widgets: tiles}
}

func titleFromPrompt(prompt string) string {
	words := strings.Fields(prompt)
	if len(words) > 6 {
		words = words[:6]
	}
	title := strings.Join(words, " ")
	if title == "" {
		return "My dashboard"
	}
	title = strings.ToUpper(title[:1]) + title[1:]
	if !strings.HasSuffix(strings.ToLower(title), "dashboard") {
		title += " dashboard"
	}
	return abbreviate(title, 60)
}

func abbreviate(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return string(r)
}
