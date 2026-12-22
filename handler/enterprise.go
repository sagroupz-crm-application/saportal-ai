// Package handler — enterprise.go: explainable deal briefs, quota forecasting
// and duplicate detection over authorized live records.
package handler

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"ai/services"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// DealBrief builds an extractive summary of one accessible opportunity.
func (h *Handler) DealBrief(w http.ResponseWriter, r *http.Request) {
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

	var name, stageName string
	var stagePct float64
	var target, closed *float64
	var closeDate *time.Time
	var outcome *string
	var salesperson, customer *string
	err = h.DB.QueryRow(r.Context(), salesScopeCTE+`
		SELECT s.name, COALESCE(sm.name,'—'), COALESCE(sm.percentage,0), s.target_value,
		       s.closed_amount, s.tentative_close_date, sm.outcome,
		       (SELECT u.name FROM users u WHERE u.id = s.salesperson_id),
		       (SELECT o.name FROM organizations o WHERE o.id = s.customer_org_id)
		FROM scoped s LEFT JOIN stage_master sm ON sm.id = s.stage_id
		WHERE s.id = $5`, args...).
		Scan(&name, &stageName, &stagePct, &target, &closed, &closeDate, &outcome, &salesperson, &customer)
	if errors.Is(err, pgx.ErrNoRows) {
		services.Error(w, r, services.NotFound("opportunity not found in your access scope"))
		return
	}
	if err != nil {
		services.Error(w, r, err)
		return
	}

	var visits, remarks, docs, contacts, quotes int
	var lastTouch *time.Time
	var inStageDays *float64
	if err := h.DB.QueryRow(r.Context(), `
		SELECT (SELECT count(*) FROM visits v WHERE v.project_id = $1),
		       (SELECT count(*) FROM opportunity_remarks x WHERE x.project_id = $1),
		       (SELECT count(*) FROM opportunity_documents d WHERE d.project_id = $1),
		       (SELECT count(*) FROM opportunity_contacts c WHERE c.project_id = $1),
		       (SELECT count(*) FROM quotations q WHERE q.project_id = $1),
		       (SELECT max(ts) FROM (
		           SELECT v.completed_at AS ts FROM visits v WHERE v.project_id = $1 AND v.completed_at IS NOT NULL
		           UNION ALL SELECT x.created_at FROM opportunity_remarks x WHERE x.project_id = $1
		           UNION ALL SELECT d.uploaded_at FROM opportunity_documents d WHERE d.project_id = $1) t),
		       (SELECT EXTRACT(DAY FROM (now() - max(sc.created_at)))
		          FROM stage_change_requests sc WHERE sc.project_id = $1 AND sc.status = 'approved')`,
		oppID).Scan(&visits, &remarks, &docs, &contacts, &quotes, &lastTouch, &inStageDays); err != nil {
		services.Error(w, r, err)
		return
	}

	brief := []string{}
	open := outcome == nil || (*outcome != "won" && *outcome != "lost")
	header := fmt.Sprintf("%s is at stage “%s” (%.0f%% complete)", name, stageName, stagePct)
	if !open && outcome != nil {
		header = fmt.Sprintf("%s closed %s", name, strings.ToUpper(*outcome))
	}
	brief = append(brief, header+".")
	if customer != nil {
		brief = append(brief, fmt.Sprintf("Customer: %s.", *customer))
	}
	if salesperson != nil {
		brief = append(brief, fmt.Sprintf("Owned by %s.", *salesperson))
	}
	if target != nil {
		line := fmt.Sprintf("Target value ₹%.0f.", *target)
		if closed != nil && *closed > 0 {
			line += fmt.Sprintf(" Closed at ₹%.0f.", *closed)
		}
		brief = append(brief, line)
	}
	if closeDate != nil && open {
		brief = append(brief, fmt.Sprintf("Tentative close: %s.", closeDate.Format("02 Jan 2006")))
	}
	if inStageDays != nil {
		brief = append(brief, fmt.Sprintf("Spent %.0f days in the current stage.", *inStageDays))
	}
	brief = append(brief, fmt.Sprintf("Engagement so far: %d visit(s), %d remark(s), %d document(s), %d contact(s), %d quotation(s).",
		visits, remarks, docs, contacts, quotes))
	if lastTouch != nil && open {
		brief = append(brief, fmt.Sprintf("Last activity %d days ago.", int(time.Since(*lastTouch).Hours()/24)))
	}

	gaps := []string{}
	if open {
		if quotes == 0 {
			gaps = append(gaps, "No quotation generated yet — create one from the line items.")
		}
		if contacts == 0 {
			gaps = append(gaps, "No contact persons mapped — add the decision maker and influencers.")
		}
		if docs == 0 {
			gaps = append(gaps, "Deal file has no supporting documents.")
		}
		if visits == 0 {
			gaps = append(gaps, "No client visits logged — field engagement not evidenced.")
		}
	}
	services.JSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"opportunity_id": oppID.String(), "name": name, "brief": brief, "gaps": gaps,
	}})
}

// QuotaForecast suggests next month's target from scoped weighted pipeline and
// 90-day win velocity. An unauthorized user_id is rejected, never ignored.
func (h *Handler) QuotaForecast(w http.ResponseWriter, r *http.Request) {
	p, _ := services.FromContext(r.Context())
	if _, ok := h.authorize(w, r, p, "sales", "dashboard"); !ok {
		return
	}
	userFilter := r.URL.Query().Get("user_id")
	if userFilter != "" {
		if _, err := uuid.Parse(userFilter); err != nil {
			services.Error(w, r, services.BadRequest("invalid user_id"))
			return
		}
	}
	scope, err := h.resolveDataScope(r, p, userFilter, "", "")
	if err != nil {
		services.Error(w, r, err)
		return
	}
	if userFilter != "" && scope.UserID != userFilter {
		services.Error(w, r, services.Forbidden("the requested user is outside your access scope"))
		return
	}
	args := scope.args(p)
	scopeLabel := "organization"
	if scope.UserID != "" {
		scopeLabel = "user"
	} else if scope.LeadID != "" || scope.ManagerID != "" {
		scopeLabel = "team"
	}

	var weightedPipeline, rawPipeline, wonVelocity float64
	var wonCount int
	if err := h.DB.QueryRow(r.Context(), salesScopeCTE+`
		SELECT COALESCE(sum(s.target_value * COALESCE(sm.percentage,0) / 100.0)
		         FILTER (WHERE s.stage_outcome IS DISTINCT FROM 'won' AND s.stage_outcome IS DISTINCT FROM 'lost'),0),
		       COALESCE(sum(s.target_value) FILTER (WHERE s.stage_outcome IS DISTINCT FROM 'won' AND s.stage_outcome IS DISTINCT FROM 'lost'),0),
		       COALESCE(sum(s.closed_amount) FILTER (WHERE s.stage_outcome = 'won' AND s.closed_at >= now() - interval '90 days'),0),
		       count(*) FILTER (WHERE s.stage_outcome = 'won' AND s.closed_at >= now() - interval '90 days')
		FROM scoped s LEFT JOIN stage_master sm ON sm.id = s.stage_id`, args...).
		Scan(&weightedPipeline, &rawPipeline, &wonVelocity, &wonCount); err != nil {
		services.Error(w, r, err)
		return
	}

	periodStart := time.Date(time.Now().Year(), time.Now().Month()+1, 1, 0, 0, 0, 0, time.Now().Location())
	fyStartYear := periodStart.Year()
	if periodStart.Month() < time.April {
		fyStartYear--
	}
	fyLabel := fmt.Sprintf("%d-%02d", fyStartYear, (fyStartYear+1)%100)
	var existingTarget *float64
	var targetTotal float64
	var targetCount int
	if err := h.DB.QueryRow(r.Context(), scopeUsersCTE+`
		SELECT COALESCE(sum(t.annual_amount / 12.0),0), count(*) FROM sales_targets t
		WHERE t.is_active AND t.workspace_id = client_workspace_id($1) AND t.fy_year = $5
		  AND (($2='' AND $3='' AND $4='') OR t.user_id IN (SELECT id FROM scope_users))`,
		append(args, fyLabel)...).Scan(&targetTotal, &targetCount); err != nil {
		services.Error(w, r, err)
		return
	}
	if targetCount > 0 {
		existingTarget = &targetTotal
	}

	monthlyVelocity := wonVelocity / 3.0
	suggested := math.Max(monthlyVelocity, weightedPipeline/3.0)
	suggested = math.Round(suggested*1.2/1000) * 1000
	lines := []string{
		fmt.Sprintf("Weighted pipeline: %s across %s raw pipeline.", money(weightedPipeline), money(rawPipeline)),
		fmt.Sprintf("90-day win velocity: %s across %d wins → %s/month.", money(wonVelocity), wonCount, money(monthlyVelocity)),
	}
	if weightedPipeline == 0 && wonVelocity == 0 {
		lines = append(lines, "There is not enough pipeline or closure history to recommend a target yet.")
	} else {
		lines = append(lines, fmt.Sprintf("Suggested %s target for %s: %s (20%% stretch over the stronger signal).",
			scopeLabel, periodStart.Format("Jan 2006"), money(suggested)))
	}
	if existingTarget != nil {
		coverage := 0.0
		if *existingTarget > 0 {
			coverage = weightedPipeline / *existingTarget * 100
		}
		lines = append(lines, fmt.Sprintf("Configured target %s → weighted pipeline covers %.0f%% of it.", money(*existingTarget), coverage))
	}
	services.JSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"scope": scopeLabel, "period": periodStart.Format("2006-01"),
		"weighted_pipeline": weightedPipeline, "raw_pipeline": rawPipeline,
		"monthly_win_velocity": monthlyVelocity, "suggested_target": suggested,
		"existing_target": existingTarget, "notes": lines,
	}})
}

// Duplicates flags likely-duplicate opportunities within the caller's scope.
func (h *Handler) Duplicates(w http.ResponseWriter, r *http.Request) {
	p, _ := services.FromContext(r.Context())
	if _, ok := h.authorize(w, r, p, "sales", "opportunities"); !ok {
		return
	}
	scope, err := h.resolveDataScope(r, p, "", "", "")
	if err != nil {
		services.Error(w, r, err)
		return
	}
	type opp struct {
		id, name string
		cust     *string
	}
	rows, err := h.DB.Query(r.Context(), salesScopeCTE+`
		SELECT s.id::text, s.name, (SELECT o.name FROM organizations o WHERE o.id = s.customer_org_id)
		FROM scoped s WHERE s.stage_outcome IS DISTINCT FROM 'lost'
		ORDER BY s.created_at DESC LIMIT 400`, scope.args(p)...)
	if err != nil {
		services.Error(w, r, err)
		return
	}
	var opps []opp
	for rows.Next() {
		var o opp
		if err := rows.Scan(&o.id, &o.name, &o.cust); err != nil {
			rows.Close()
			services.Error(w, r, err)
			return
		}
		opps = append(opps, o)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		services.Error(w, r, err)
		return
	}

	type dup struct {
		A      string `json:"a"`
		B      string `json:"b"`
		Names  string `json:"names"`
		Score  int    `json:"score"`
		Reason string `json:"reason"`
	}
	dups := []dup{}
	for i := 0; i < len(opps); i++ {
		for j := i + 1; j < len(opps); j++ {
			similarity := bigramScore(opps[i].name, opps[j].name)
			sameCustomer := opps[i].cust != nil && opps[j].cust != nil && *opps[i].cust == *opps[j].cust
			if similarity >= 65 || (sameCustomer && similarity >= 45) {
				reason := "similar names"
				if sameCustomer {
					reason = "same customer + similar names"
				}
				dups = append(dups, dup{A: opps[i].id, B: opps[j].id,
					Names: fmt.Sprintf("%s ↔ %s", opps[i].name, opps[j].name), Score: similarity, Reason: reason})
			}
		}
	}
	services.JSON(w, http.StatusOK, map[string]any{"data": map[string]any{"scanned": len(opps), "duplicates": dups}})
}

// bigramScore returns the Dice bigram similarity of two strings (0-100).
func bigramScore(a, b string) int {
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 100
	}
	bigrams := func(s string) map[string]int {
		m := map[string]int{}
		for i := 0; i < len(s)-1; i++ {
			m[s[i:i+2]]++
		}
		return m
	}
	ba, bb := bigrams(a), bigrams(b)
	overlap, na, nb := 0, 0, 0
	for _, count := range ba {
		na += count
	}
	for key, count := range bb {
		nb += count
		if other, ok := ba[key]; ok {
			if other < count {
				overlap += other
			} else {
				overlap += count
			}
		}
	}
	if na+nb == 0 {
		return 0
	}
	return int(math.Round(200.0 * float64(overlap) / float64(na+nb)))
}
