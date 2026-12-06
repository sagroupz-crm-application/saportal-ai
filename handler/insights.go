// Package handler — insights.go: deterministic, explainable AI-style signals.
// No external model is called. Every metric comes from live records within the
// caller's workspace, role-menu entitlement and hierarchy scope.
package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"ai/services"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ModelConfig configures the optional OpenAI-compatible drafting provider.
type ModelConfig struct {
	BaseURL string
	APIKey  string
	Name    string
	Timeout time.Duration
}

// Handler bundles ai service dependencies.
type Handler struct {
	DB     *services.Pool
	Model  ModelConfig
	Models *services.ModelStore
}

type Factor struct {
	Label  string `json:"label"`
	Impact int    `json:"impact"`
	Detail string `json:"detail"`
}

type ScoreResult struct {
	OpportunityID string    `json:"opportunity_id"`
	Name          string    `json:"name"`
	Probability   int       `json:"probability"`
	Grade         string    `json:"grade"`
	Factors       []Factor  `json:"factors"`
	Actions       []string  `json:"recommended_actions"`
	ScoredAt      time.Time `json:"scored_at"`
}

func grade(p int) string {
	switch {
	case p >= 75:
		return "Hot"
	case p >= 50:
		return "Warm"
	case p >= 30:
		return "Watch"
	default:
		return "Cold"
	}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ScoreOpportunity scores one accessible opportunity's estimated win probability.
func (h *Handler) ScoreOpportunity(w http.ResponseWriter, r *http.Request) {
	p, _ := services.FromContext(r.Context())
	if _, ok := h.authorize(w, r, p, "sales", "opportunities"); !ok {
		return
	}
	oppID, err := uuid.Parse(services.IDFromPath(r, "id"))
	if err != nil {
		services.Error(w, r, services.BadRequest("invalid opportunity id"))
		return
	}
	scope, err := h.resolveDataScope(r, p, "", "", "")
	if err != nil {
		services.Error(w, r, err)
		return
	}
	args := append(scope.args(p), oppID)

	var name string
	var stagePct float64
	var targetValue, closedAmount *float64
	var closeDate *time.Time
	var createdAt time.Time
	var outcome *string
	err = h.DB.QueryRow(r.Context(), salesScopeCTE+`
		SELECT s.name, COALESCE(sm.percentage, 0), s.target_value,
		       s.tentative_close_date, s.created_at, sm.outcome, s.closed_amount
		FROM scoped s LEFT JOIN stage_master sm ON sm.id = s.stage_id
		WHERE s.id = $5`, args...).
		Scan(&name, &stagePct, &targetValue, &closeDate, &createdAt, &outcome, &closedAmount)
	if errors.Is(err, pgx.ErrNoRows) {
		services.Error(w, r, services.NotFound("opportunity not found in your access scope"))
		return
	}
	if err != nil {
		services.Error(w, r, err)
		return
	}

	var lastTouch *time.Time
	var visitCount, docCount, pendingStageReq int
	if err := h.DB.QueryRow(r.Context(), `
		SELECT
		  (SELECT max(ts) FROM (
		     SELECT v.completed_at AS ts FROM visits v WHERE v.project_id = $1 AND v.completed_at IS NOT NULL
		     UNION ALL SELECT r.created_at FROM opportunity_remarks r WHERE r.project_id = $1
		     UNION ALL SELECT sc.created_at FROM stage_change_requests sc WHERE sc.project_id = $1 AND sc.status = 'approved'
		     UNION ALL SELECT d.uploaded_at FROM opportunity_documents d WHERE d.project_id = $1
		   ) t),
		  (SELECT count(*) FROM visits v WHERE v.project_id = $1),
		  (SELECT count(*) FROM opportunity_documents d WHERE d.project_id = $1),
		  (SELECT count(*) FROM stage_change_requests sc WHERE sc.project_id = $1 AND sc.status = 'pending')`,
		oppID).Scan(&lastTouch, &visitCount, &docCount, &pendingStageReq); err != nil {
		services.Error(w, r, err)
		return
	}

	var avgWon float64
	if err := h.DB.QueryRow(r.Context(), salesScopeCTE+`
		SELECT COALESCE(avg(s.closed_amount), 0) FROM scoped s
		WHERE s.stage_outcome = 'won' AND s.closed_amount > 0 AND s.id <> $5`, args...).Scan(&avgWon); err != nil {
		services.Error(w, r, err)
		return
	}

	factors := []Factor{{Label: "Stage progress", Impact: int(math.Round(stagePct)), Detail: fmt.Sprintf("stage is %.0f%% complete", stagePct)}}
	actions := []string{}
	now := time.Now()
	open := outcome == nil || (*outcome != "won" && *outcome != "lost")

	if open {
		if lastTouch != nil {
			days := int(now.Sub(*lastTouch).Hours() / 24)
			switch {
			case days <= 7:
				factors = append(factors, Factor{"Engagement recency", 10, "client touched within the last 7 days"})
			case days <= 14:
				factors = append(factors, Factor{"Engagement recency", 5, "client touched within the last 14 days"})
			case days <= 30:
				factors = append(factors, Factor{"Engagement recency", 0, fmt.Sprintf("last touch %d days ago", days)})
			default:
				factors = append(factors, Factor{"Engagement recency", -15, fmt.Sprintf("no client touch in %d days", days)})
				actions = append(actions, fmt.Sprintf("No client touch in %d days — schedule a visit or call this week.", days))
			}
		} else {
			factors = append(factors, Factor{"Engagement recency", -10, "no visits, remarks or documents logged yet"})
			actions = append(actions, "Log a visit or add a remark to start building the engagement trail.")
		}
		if targetValue != nil && avgWon > 0 {
			ratio := *targetValue / avgWon
			switch {
			case ratio > 3:
				factors = append(factors, Factor{"Deal size", -8, fmt.Sprintf("₹%.0f is %.1f× your average won deal (₹%.0f)", *targetValue, ratio, avgWon)})
				actions = append(actions, "Unusually large deal — involve the vertical head and plan a longer cycle.")
			case ratio >= 0.3:
				factors = append(factors, Factor{"Deal size", 5, fmt.Sprintf("₹%.0f is a typical deal size for this access scope", *targetValue)})
			}
		}
		if closeDate != nil {
			daysToClose := int(closeDate.Sub(now).Hours() / 24)
			switch {
			case daysToClose < 0:
				factors = append(factors, Factor{"Closing date", -20, fmt.Sprintf("tentative close date passed %d days ago", -daysToClose)})
				actions = append(actions, "The tentative close date has passed — update it or close the opportunity as lost.")
			case daysToClose <= 14 && stagePct < 50:
				factors = append(factors, Factor{"Closing date", -5, fmt.Sprintf("closes in %d days but the stage is only %.0f%% complete", daysToClose, stagePct)})
				actions = append(actions, fmt.Sprintf("Closing in %d days — agree on next steps with the client now.", daysToClose))
			}
		}
		if age := int(now.Sub(createdAt).Hours() / 24); age > 90 && stagePct < 50 {
			factors = append(factors, Factor{"Aging", -10, fmt.Sprintf("%d days old and still under 50%% complete", age)})
			actions = append(actions, "Long-running opportunity — requalify the deal or drop it to keep the pipeline honest.")
		}
		if visitCount == 0 {
			actions = append(actions, "No visits logged — plan a client visit to advance the stage.")
		}
		if docCount == 0 {
			actions = append(actions, "No documents attached — add the quotation or visiting card to strengthen the file.")
		}
		if pendingStageReq > 0 {
			actions = append(actions, "A stage change is awaiting approval — follow up with your lead.")
		}
		if len(actions) == 0 {
			actions = append(actions, "Momentum looks good — propose the next stage and keep the weekly cadence.")
		}
	} else {
		factors = append(factors, Factor{"Outcome", 0, "opportunity already closed"})
		if outcome != nil && *outcome == "won" && closedAmount != nil {
			actions = append(actions, fmt.Sprintf("Won at ₹%.0f — record the win reason in remarks for the team playbook.", *closedAmount))
		} else {
			actions = append(actions, "Closed lost — record the loss reason in remarks to improve future scoring.")
		}
	}

	score := 0
	for _, factor := range factors {
		score += factor.Impact
	}
	services.JSON(w, http.StatusOK, map[string]any{"data": ScoreResult{
		OpportunityID: oppID.String(), Name: name, Probability: clamp(score, 5, 97),
		Grade: grade(clamp(score, 5, 97)), Factors: factors, Actions: actions, ScoredAt: now,
	}})
}

// OpportunityInsights surfaces actionable pipeline and approval risks.
func (h *Handler) OpportunityInsights(w http.ResponseWriter, r *http.Request) {
	p, _ := services.FromContext(r.Context())
	access, ok := h.authorize(w, r, p, "sales", "dashboard")
	if !ok {
		return
	}
	scope, err := h.resolveDataScope(r, p, "", "", "")
	if err != nil {
		services.Error(w, r, err)
		return
	}
	args := scope.args(p)

	var openCount int
	var pipeline float64
	if err := h.DB.QueryRow(r.Context(), salesScopeCTE+`
		SELECT count(*), COALESCE(sum(s.target_value),0) FROM scoped s
		WHERE s.stage_outcome IS DISTINCT FROM 'won' AND s.stage_outcome IS DISTINCT FROM 'lost'`, args...).
		Scan(&openCount, &pipeline); err != nil {
		services.Error(w, r, err)
		return
	}

	var wonMTD, winRate, avgStageDays float64
	if err := h.DB.QueryRow(r.Context(), salesScopeCTE+`
		SELECT
		  COALESCE(sum(s.closed_amount) FILTER (WHERE s.stage_outcome = 'won' AND s.closed_at >= date_trunc('month', now())),0),
		  CASE WHEN count(*) FILTER (WHERE s.stage_outcome IN ('won','lost') AND s.closed_at >= now() - interval '90 days') = 0 THEN 0
		       ELSE count(*) FILTER (WHERE s.stage_outcome = 'won' AND s.closed_at >= now() - interval '90 days')::float8
		            / count(*) FILTER (WHERE s.stage_outcome IN ('won','lost') AND s.closed_at >= now() - interval '90 days') END,
		  COALESCE(avg(EXTRACT(EPOCH FROM (now() - sc.last_change))/86400.0) FILTER (WHERE sc.last_change IS NOT NULL),0)
		FROM scoped s
		LEFT JOIN LATERAL (
		  SELECT max(created_at) AS last_change FROM stage_change_requests x
		  WHERE x.project_id = s.id AND x.status = 'approved'
		) sc ON true`, args...).Scan(&wonMTD, &winRate, &avgStageDays); err != nil {
		services.Error(w, r, err)
		return
	}

	idle, err := h.rows(r, salesScopeCTE+`
		SELECT s.id, s.name, s.target_value, COALESCE(sm.percentage,0) AS stage_pct,
		       COALESCE(EXTRACT(DAY FROM (now() - m.last_touch))::int, 999) AS days_idle
		FROM scoped s JOIN stage_master sm ON sm.id = s.stage_id
		LEFT JOIN LATERAL (
		  SELECT max(ts) AS last_touch FROM (
		    SELECT v.completed_at AS ts FROM visits v WHERE v.project_id = s.id AND v.completed_at IS NOT NULL
		    UNION ALL SELECT r.created_at FROM opportunity_remarks r WHERE r.project_id = s.id
		    UNION ALL SELECT d.uploaded_at FROM opportunity_documents d WHERE d.project_id = s.id
		  ) t
		) m ON true
		WHERE s.stage_outcome IS DISTINCT FROM 'won' AND s.stage_outcome IS DISTINCT FROM 'lost'
		  AND (m.last_touch IS NULL OR m.last_touch < now() - interval '21 days')
		ORDER BY s.target_value DESC NULLS LAST LIMIT 10`, args...)
	if err != nil {
		services.Error(w, r, err)
		return
	}
	closing, err := h.rows(r, salesScopeCTE+`
		SELECT s.id, s.name, s.target_value, s.tentative_close_date, COALESCE(sm.percentage,0) AS stage_pct
		FROM scoped s JOIN stage_master sm ON sm.id = s.stage_id
		WHERE s.stage_outcome IS DISTINCT FROM 'won' AND s.stage_outcome IS DISTINCT FROM 'lost'
		  AND s.tentative_close_date BETWEEN CURRENT_DATE AND CURRENT_DATE + 14
		ORDER BY s.tentative_close_date LIMIT 10`, args...)
	if err != nil {
		services.Error(w, r, err)
		return
	}
	pending, err := h.pendingApprovalCounts(r, p, access)
	if err != nil {
		services.Error(w, r, err)
		return
	}

	services.JSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"open_opportunities": openCount, "pipeline_value": pipeline, "won_this_month": wonMTD,
		"win_rate_90d": math.Round(winRate * 100), "avg_days_in_stage": math.Round(avgStageDays),
		"idle_opportunities": idle, "closing_within_14d": closing,
		"pending_stage_reqs": pending.Stage, "pending_claims": pending.Claims, "pending_leaves": pending.Leaves,
	}})
}

// WeeklySummary returns only non-zero, meaningful activity lines.
func (h *Handler) WeeklySummary(w http.ResponseWriter, r *http.Request) {
	p, _ := services.FromContext(r.Context())
	access, ok := h.authorize(w, r, p, "sales", "dashboard")
	if !ok {
		return
	}
	scope, err := h.resolveDataScope(r, p, "", "", "")
	if err != nil {
		services.Error(w, r, err)
		return
	}
	args := scope.args(p)
	lines := []string{}

	var created, won int
	var createdValue, wonValue float64
	if err := h.DB.QueryRow(r.Context(), salesScopeCTE+`
		SELECT count(*) FILTER (WHERE s.created_at >= date_trunc('week', now())),
		       COALESCE(sum(s.target_value) FILTER (WHERE s.created_at >= date_trunc('week', now())),0),
		       count(*) FILTER (WHERE s.stage_outcome='won' AND s.closed_at >= date_trunc('week', now())),
		       COALESCE(sum(s.closed_amount) FILTER (WHERE s.stage_outcome='won' AND s.closed_at >= date_trunc('week', now())),0)
		FROM scoped s`, args...).Scan(&created, &createdValue, &won, &wonValue); err != nil {
		services.Error(w, r, err)
		return
	}
	if created > 0 {
		lines = append(lines, fmt.Sprintf("%d new %s worth %s created this week.", created, plural(created, "opportunity", "opportunities"), money(createdValue)))
	}
	if won > 0 {
		lines = append(lines, fmt.Sprintf("%d %s closed won for %s.", won, plural(won, "deal", "deals"), money(wonValue)))
		top, err := h.rows(r, salesScopeCTE+`
			SELECT u.name, COALESCE(sum(s.closed_amount),0) AS closed
			FROM scoped s JOIN users u ON u.id = COALESCE(s.salesperson_id,s.lead_source_user_id,s.created_by)
			WHERE s.stage_outcome = 'won' AND s.closed_at >= date_trunc('week', now())
			GROUP BY u.name ORDER BY closed DESC LIMIT 1`, args...)
		if err != nil {
			services.Error(w, r, err)
			return
		}
		if len(top) > 0 {
			lines = append(lines, fmt.Sprintf("Top closer this week: %v (%s).", top[0]["name"], money(number(top[0]["closed"]))))
		}
	}

	if access.allowed(p, "field_tracking", "visits") {
		var visits int
		var km float64
		if err := h.DB.QueryRow(r.Context(), scopeUsersCTE+`
			SELECT count(*), COALESCE(sum(v.km),0) FROM visits v
			WHERE org_in_subtree(v.org_id,$1) AND v.created_at >= date_trunc('week', now())
			  AND (($2='' AND $3='' AND $4='') OR v.user_id IN (SELECT id FROM scope_users))`, args...).
			Scan(&visits, &km); err != nil {
			services.Error(w, r, err)
			return
		}
		if visits > 0 {
			lines = append(lines, fmt.Sprintf("%d %s logged, covering %.0f km.", visits, plural(visits, "visit", "visits"), km))
		}
	}
	if access.allowed(p, "claims", "claims") {
		var expenses float64
		if err := h.DB.QueryRow(r.Context(), scopeUsersCTE+`
			SELECT COALESCE(sum(e.amount),0) FROM expenses e
			WHERE org_in_subtree(e.org_id,$1) AND e.created_at >= date_trunc('week', now())
			  AND (($2='' AND $3='' AND $4='') OR e.user_id IN (SELECT id FROM scope_users))`, args...).Scan(&expenses); err != nil {
			services.Error(w, r, err)
			return
		}
		if expenses > 0 {
			lines = append(lines, fmt.Sprintf("%s in expenses submitted this week.", money(expenses)))
		}
	}
	services.JSON(w, http.StatusOK, map[string]any{"data": map[string]any{"week": lines}})
}

// AttendanceInsights uses active users, the configured work week, and recorded
// shift lateness. It never compares check-ins against a hard-coded clock time.
func (h *Handler) AttendanceInsights(w http.ResponseWriter, r *http.Request) {
	p, _ := services.FromContext(r.Context())
	if p.Role.IsFieldStaff() {
		services.Error(w, r, services.Forbidden("team attendance insights require an approver role"))
		return
	}
	if _, ok := h.authorize(w, r, p, "attendance", "attendance"); !ok {
		return
	}
	scope, err := h.resolveDataScope(r, p, "", "", "")
	if err != nil {
		services.Error(w, r, err)
		return
	}

	var weekRaw, workspaceZone *string
	if err := h.DB.QueryRow(r.Context(), `
		SELECT (SELECT value::text FROM org_settings WHERE org_id=$1 AND key='work_week'), cw.settings->>'timezone'
		FROM organizations o JOIN client_workspaces cw ON cw.id=o.workspace_id WHERE o.id=$1`, p.OrgID).
		Scan(&weekRaw, &workspaceZone); err != nil {
		services.Error(w, r, err)
		return
	}
	zone := "Asia/Kolkata"
	if workspaceZone != nil && *workspaceZone != "" {
		zone = *workspaceZone
	}
	workingDays := map[int]bool{1: true, 2: true, 3: true, 4: true, 5: true, 6: true}
	if weekRaw != nil {
		var week struct {
			WorkingDays []int  `json:"working_days"`
			Timezone    string `json:"timezone"`
		}
		if err := json.Unmarshal([]byte(*weekRaw), &week); err != nil {
			services.Error(w, r, fmt.Errorf("invalid work week configuration: %w", err))
			return
		}
		if week.Timezone != "" {
			zone = week.Timezone
		}
		if len(week.WorkingDays) > 0 {
			workingDays = map[int]bool{}
			for _, day := range week.WorkingDays {
				if day >= 1 && day <= 7 {
					workingDays[day] = true
				}
			}
		}
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		location = time.FixedZone("Asia/Kolkata", 5*60*60+30*60)
	}
	today := time.Now().In(location)
	weekday := (int(today.Weekday())+6)%7 + 1
	workingToday := workingDays[weekday]
	dayText := today.Format("2006-01-02")
	args := scope.args(p)

	absentN := 0
	if workingToday {
		if err := h.DB.QueryRow(r.Context(), scopeUsersCTE+`
			SELECT count(*) FROM users u
			WHERE org_in_subtree(u.org_id,$1) AND u.is_active
			  AND u.role IN ('marketing_user','employee','lead','manager')
			  AND (($2='' AND $3='' AND $4='') OR u.id IN (SELECT id FROM scope_users))
			  AND NOT EXISTS (SELECT 1 FROM daily_logs d WHERE d.user_id=u.id AND d.day=$5::date)`,
			append(args, dayText)...).Scan(&absentN); err != nil {
			services.Error(w, r, err)
			return
		}
	}

	pendingN := 0
	if err := h.DB.QueryRow(r.Context(), scopeUsersCTE+`
		SELECT count(*) FROM daily_logs d
		WHERE org_in_subtree(d.org_id,$1) AND d.approval IN ('pending_lead','pending_hr')
		  AND (($2='' AND $3='' AND $4='') OR d.user_id IN (SELECT id FROM scope_users))`, args...).Scan(&pendingN); err != nil {
		services.Error(w, r, err)
		return
	}
	var avgLate *float64
	if err := h.DB.QueryRow(r.Context(), scopeUsersCTE+`
		SELECT avg(d.late_minutes) FROM daily_logs d
		WHERE org_in_subtree(d.org_id,$1) AND d.day >= $5::date - 6 AND d.check_in_at IS NOT NULL
		  AND d.is_working_day AND (($2='' AND $3='' AND $4='') OR d.user_id IN (SELECT id FROM scope_users))`,
		append(args, dayText)...).Scan(&avgLate); err != nil {
		services.Error(w, r, err)
		return
	}

	lines := []string{}
	if absentN > 0 {
		lines = append(lines, fmt.Sprintf("%d active team members have no attendance record today.", absentN))
	}
	if pendingN > 0 {
		lines = append(lines, fmt.Sprintf("%d attendance %s waiting for approval.", pendingN, plural(pendingN, "request is", "requests are")))
	}
	if avgLate != nil && *avgLate > 0 {
		lines = append(lines, fmt.Sprintf("Average lateness over the last 7 days is %.0f minutes beyond each record's configured shift grace period.", *avgLate))
	}
	if len(lines) == 0 {
		if workingToday {
			lines = append(lines, "No attendance exceptions were detected from today's records.")
		} else {
			lines = append(lines, "Today is a configured non-working day; no absence alert was generated.")
		}
	}
	services.JSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"absent_today": absentN, "pending_approvals": pendingN, "average_late_minutes": avgLate,
		"is_working_day": workingToday, "insights": lines,
	}})
}

func number(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		var parsed float64
		if _, err := fmt.Sscan(fmt.Sprint(v), &parsed); err == nil {
			return parsed
		}
		return 0
	}
}

// rows returns complete result sets and propagates scan/read failures.
func (h *Handler) rows(r *http.Request, q string, args ...any) ([]map[string]any, error) {
	rows, err := h.DB.Query(r.Context(), q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := rows.FieldDescriptions()
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := map[string]any{}
		for i, col := range cols {
			m[string(col.Name)] = vals[i]
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
