package handler

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"ai/services"
)

type reportPayload struct {
	Title          string              `json:"title"`
	Subtitle       string              `json:"subtitle"`
	Module         string              `json:"module"`
	FiltersApplied []string            `json:"filters_applied"`
	Summary        []map[string]string `json:"summary"`
	Columns        []map[string]string `json:"columns"`
	Rows           []map[string]any    `json:"rows"`
	TotalRows      int                 `json:"total_rows"`
	OpenHref       string              `json:"open_href"`
}

func isReportRequest(q string) bool {
	s := strings.ToLower(q)
	if strings.Contains(s, "how ") || strings.Contains(s, "explain ") {
		return false
	}
	return strings.Contains(s, "report") || strings.Contains(s, "analytics") ||
		strings.Contains(s, "export ") || strings.Contains(s, "breakdown")
}

func parseReportDateWindow(q string) (from, to, label string) {
	s := strings.ToLower(q)
	now := time.Now()
	switch {
	case strings.Contains(s, "today"):
		d := now.Format("2006-01-02")
		return d, d, "Today (" + d + ")"
	case strings.Contains(s, "this week"):
		offset := (int(now.Weekday()) + 6) % 7
		start := now.AddDate(0, 0, -offset)
		return start.Format("2006-01-02"), now.Format("2006-01-02"), "This week"
	case strings.Contains(s, "last month"):
		firstThis := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		lastPrev := firstThis.AddDate(0, 0, -1)
		firstPrev := time.Date(lastPrev.Year(), lastPrev.Month(), 1, 0, 0, 0, 0, now.Location())
		return firstPrev.Format("2006-01-02"), lastPrev.Format("2006-01-02"), "Last month"
	case strings.Contains(s, "this quarter"):
		qMonth := ((int(now.Month())-1)/3)*3 + 1
		start := time.Date(now.Year(), time.Month(qMonth), 1, 0, 0, 0, 0, now.Location())
		return start.Format("2006-01-02"), now.Format("2006-01-02"), "This quarter"
	case strings.Contains(s, "this year"):
		start := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())
		return start.Format("2006-01-02"), now.Format("2006-01-02"), "This year"
	case strings.Contains(s, "this month"):
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		return start.Format("2006-01-02"), now.Format("2006-01-02"), "This month"
	default:
		return "", "", ""
	}
}

func detectReportTopic(q string) string {
	s := strings.ToLower(q)
	switch {
	case strings.Contains(s, "hr org") || strings.Contains(s, "hr summary") || strings.Contains(s, "hr report") || strings.Contains(s, "headcount") || strings.Contains(s, "payroll"):
		return "hr_org_summary"
	case strings.Contains(s, "audit"):
		return "audit"
	case strings.Contains(s, "lead"):
		return "leads"
	case strings.Contains(s, "attendance") || strings.Contains(s, "check-in") || strings.Contains(s, "wfh"):
		return "attendance"
	case strings.Contains(s, "leave"):
		return "leaves"
	case strings.Contains(s, "expense") || strings.Contains(s, "claim"):
		return "claims"
	case strings.Contains(s, "timesheet") || strings.Contains(s, "hour"):
		return "timesheets"
	case strings.Contains(s, "visit") || strings.Contains(s, "km"):
		return "visits"
	case strings.Contains(s, "order"):
		return "orders"
	case strings.Contains(s, "target") || strings.Contains(s, "quota"):
		return "targets"
	default:
		return "pipeline"
	}
}

func (h *Handler) runDynamicReport(r *http.Request, p services.Principal, access workspaceAccess, q string) (string, map[string]any, error) {
	topic := detectReportTopic(q)
	from, to, dateLabel := parseReportDateWindow(q)
	s := strings.ToLower(q)
	filters := []string{}
	if dateLabel != "" {
		filters = append(filters, "Period: "+dateLabel)
	}

	var rep reportPayload
	var err error

	switch topic {
	case "hr_org_summary":
		if p.Role != services.RoleSuperAdmin && p.Role != services.RoleHRAdmin && p.Role != services.RoleMD {
			return "", nil, services.Forbidden("HR summary & payroll reports require HR Admin, MD, or Super Admin role.")
		}
		if !access.allowed(p, "", "hr-reports") {
			return "", nil, services.Forbidden("HR Reports is not enabled for your role.")
		}
		month := time.Now().Format("2006-01") + "-01"
		rows, qerr := h.DB.Query(r.Context(), `
			SELECT o.name, COALESCE(po.name,''),
			       (SELECT count(*) FROM users u WHERE u.org_id=o.id AND u.is_active) AS headcount,
			       COALESCE(a.days,0), COALESCE(l.approved_days,0), COALESCE(pl.payslips,0), COALESCE(pl.gross,0), COALESCE(pl.net,0)
			FROM organizations o
			LEFT JOIN organizations po ON po.id=o.parent_id
			LEFT JOIN LATERAL (
			  SELECT count(*) AS days FROM daily_logs dl WHERE dl.org_id=o.id AND ($2='' OR dl.day>=$2::date) AND ($3='' OR dl.day<=$3::date)
			) a ON true
			LEFT JOIN LATERAL (
			  SELECT COALESCE(sum(lr.days) FILTER (WHERE lr.status='approved'),0) AS approved_days
			  FROM leave_requests lr WHERE lr.org_id=o.id AND ($2='' OR lr.to_day>=$2::date) AND ($3='' OR lr.from_day<=$3::date)
			) l ON true
			LEFT JOIN LATERAL (
			  SELECT count(*) AS payslips, COALESCE(sum(ps.gross),0) AS gross, COALESCE(sum(ps.net_pay),0) AS net
			  FROM payslips ps WHERE ps.org_id=o.id AND ps.month=$4::date
			) pl ON true
			WHERE org_in_subtree(o.id,$1) AND o.kind='internal'
			ORDER BY po.name NULLS FIRST, o.name LIMIT 100`, p.OrgID, from, to, month)
		if qerr != nil {
			return "", nil, qerr
		}
		defer rows.Close()
		var totHead, totPayslips int
		var totGross, totNet float64
		dataRows := []map[string]any{}
		for rows.Next() {
			var orgName, parentName string
			var hc, days, pays int
			var leaveDays, gross, net float64
			if err = rows.Scan(&orgName, &parentName, &hc, &days, &leaveDays, &pays, &gross, &net); err != nil {
				return "", nil, err
			}
			totHead += hc
			totPayslips += pays
			totGross += gross
			totNet += net
			dataRows = append(dataRows, map[string]any{
				"division": orgName, "parent": parentName, "headcount": hc,
				"attendance_days": days, "leave_days": leaveDays, "payslips": pays, "gross": money(gross), "net_pay": money(net),
			})
		}
		rep = reportPayload{
			Title: "HR & Payroll Division Summary", Subtitle: "Active headcount, attendance, leaves and payroll across internal divisions",
			Module: "HRA", FiltersApplied: filters, OpenHref: "/hr-reports", TotalRows: len(dataRows), Rows: dataRows,
			Summary: []map[string]string{
				{"label": "Divisions", "value": fmt.Sprintf("%d", len(dataRows))},
				{"label": "Active Headcount", "value": fmt.Sprintf("%d", totHead)},
				{"label": "Gross Payroll", "value": money(totGross)},
				{"label": "Net Payout", "value": money(totNet)},
			},
			Columns: []map[string]string{
				{"key": "division", "label": "Division"}, {"key": "headcount", "label": "Headcount"},
				{"key": "attendance_days", "label": "Attendance"}, {"key": "leave_days", "label": "Leave Days"},
				{"key": "payslips", "label": "Payslips"}, {"key": "gross", "label": "Gross"}, {"key": "net_pay", "label": "Net Pay"},
			},
		}

	case "audit":
		if !h.hasPermission(r, p, "audit_logs.view") || !access.allowed(p, "", "audit-logs") {
			return "", nil, services.Forbidden("Audit Log reports require audit_logs.view permission.")
		}
		rows, qerr := h.DB.Query(r.Context(), `
			SELECT a.at, COALESCE(u.name,'System'), a.action, a.entity, COALESCE(host(a.ip_address),'Not recorded')
			FROM audit_logs a LEFT JOIN users u ON u.id=a.actor_id
			WHERE org_in_subtree(a.org_id,$1)
			  AND ($2='' OR a.at::date>=$2::date) AND ($3='' OR a.at::date<=$3::date)
			ORDER BY a.at DESC LIMIT 50`, p.OrgID, from, to)
		if qerr != nil {
			return "", nil, qerr
		}
		defer rows.Close()
		dataRows := []map[string]any{}
		for rows.Next() {
			var at time.Time
			var actor, action, entity, ip string
			if err = rows.Scan(&at, &actor, &action, &entity, &ip); err != nil {
				return "", nil, err
			}
			dataRows = append(dataRows, map[string]any{
				"when": at.Format("2006-01-02 15:04"), "actor": actor, "action": action, "entity": entity, "ip": ip,
			})
		}
		rep = reportPayload{
			Title: "Governance Audit Report", Subtitle: "Latest workspace security and configuration events",
			Module: "Administration", FiltersApplied: filters, OpenHref: "/audit-logs", TotalRows: len(dataRows), Rows: dataRows,
			Summary: []map[string]string{{"label": "Events", "value": fmt.Sprintf("%d", len(dataRows))}},
			Columns: []map[string]string{
				{"key": "when", "label": "Timestamp"}, {"key": "actor", "label": "Actor"},
				{"key": "action", "label": "Action"}, {"key": "entity", "label": "Entity"}, {"key": "ip", "label": "Source IP"},
			},
		}

	case "leads":
		if !access.allowed(p, "sales", "leads") {
			return "", nil, services.Forbidden("Leads module is not enabled for your role.")
		}
		statusFilter := ""
		for _, st := range []string{"new", "contacted", "qualified", "converted", "unqualified"} {
			if strings.Contains(s, st) {
				statusFilter = st
				filters = append(filters, "Status: "+st)
				break
			}
		}
		restricted := p.Role == services.RoleLead || p.Role.IsFieldStaff()
		rows, qerr := h.DB.Query(r.Context(), `
			SELECT l.company_name, COALESCE(l.contact_name,'—'), l.status, l.rating,
			       COALESCE(u.name,'Unassigned'), COALESCE(l.estimated_value,0), l.created_at
			FROM sales_leads l LEFT JOIN users u ON u.id=l.owner_id
			WHERE l.workspace_id=client_workspace_id($1)
			  AND (l.owner_id=$2 OR l.created_by=$2 OR (NOT $3 AND org_in_subtree(l.org_id,$1)))
			  AND ($4='' OR l.status=$4)
			  AND ($5='' OR l.created_at::date>=$5::date) AND ($6='' OR l.created_at::date<=$6::date)
			ORDER BY l.updated_at DESC LIMIT 100`, p.OrgID, p.UserID, restricted, statusFilter, from, to)
		if qerr != nil {
			return "", nil, qerr
		}
		defer rows.Close()
		var totVal float64
		var converted int
		dataRows := []map[string]any{}
		for rows.Next() {
			var comp, contact, st, rating, owner string
			var est float64
			var created time.Time
			if err = rows.Scan(&comp, &contact, &st, &rating, &owner, &est, &created); err != nil {
				return "", nil, err
			}
			totVal += est
			if st == "converted" {
				converted++
			}
			dataRows = append(dataRows, map[string]any{
				"company": comp, "contact": contact, "status": st, "rating": rating,
				"owner": owner, "value": money(est), "created": created.Format("2006-01-02"),
			})
		}
		rep = reportPayload{
			Title: "Leads Report", Subtitle: "Filtered by your workspace and role ownership scope",
			Module: "CRM", FiltersApplied: filters, OpenHref: "/leads", TotalRows: len(dataRows), Rows: dataRows,
			Summary: []map[string]string{
				{"label": "Leads", "value": fmt.Sprintf("%d", len(dataRows))},
				{"label": "Converted", "value": fmt.Sprintf("%d", converted)},
				{"label": "Est. Value", "value": money(totVal)},
			},
			Columns: []map[string]string{
				{"key": "company", "label": "Company"}, {"key": "contact", "label": "Contact"},
				{"key": "status", "label": "Status"}, {"key": "rating", "label": "Rating"},
				{"key": "owner", "label": "Owner"}, {"key": "value", "label": "Est. Value"},
			},
		}

	case "attendance":
		if !access.allowed(p, "attendance", "attendance") {
			return "", nil, services.Forbidden("Attendance is not enabled for your role.")
		}
		modeFilter := ""
		switch {
		case strings.Contains(s, "wfh"):
			modeFilter = "wfh"
		case strings.Contains(s, "site"):
			modeFilter = "site_visit"
		case strings.Contains(s, "office"):
			modeFilter = "office"
		case strings.Contains(s, "od") || strings.Contains(s, "on duty"):
			modeFilter = "od"
		}
		if modeFilter != "" {
			filters = append(filters, "Mode: "+modeFilter)
		}
		scope := resolveFeatureDataScope(r.Context(), h.DB, p, "attendance")
		rows, qerr := h.DB.Query(r.Context(), `
			SELECT dl.day, u.name, dl.work_mode::text, COALESCE(dl.approval::text,'none'), COALESCE(dl.total_km,0)
			FROM daily_logs dl JOIN users u ON u.id=dl.user_id
			WHERE org_in_subtree(dl.org_id,$1)
			`+featureScopeSQL("dl.user_id", "$2", scope)+`
			  AND ($3='' OR dl.work_mode::text=$3)
			  AND ($4='' OR dl.day>=$4::date) AND ($5='' OR dl.day<=$5::date)
			ORDER BY dl.day DESC, u.name LIMIT 100`, p.OrgID, p.UserID, modeFilter, from, to)
		if qerr != nil {
			return "", nil, qerr
		}
		defer rows.Close()
		var totKm float64
		dataRows := []map[string]any{}
		for rows.Next() {
			var day time.Time
			var uname, mode, appr string
			var km float64
			if err = rows.Scan(&day, &uname, &mode, &appr, &km); err != nil {
				return "", nil, err
			}
			totKm += km
			dataRows = append(dataRows, map[string]any{
				"date": day.Format("2006-01-02"), "employee": uname, "mode": mode, "approval": appr, "km": fmt.Sprintf("%.1f", km),
			})
		}
		rep = reportPayload{
			Title: "Attendance Report", Subtitle: fmt.Sprintf("Data scope: %s", scope),
			Module: "HRA", FiltersApplied: filters, OpenHref: "/attendance", TotalRows: len(dataRows), Rows: dataRows,
			Summary: []map[string]string{
				{"label": "Entries", "value": fmt.Sprintf("%d", len(dataRows))},
				{"label": "Total KM", "value": fmt.Sprintf("%.1f km", totKm)},
			},
			Columns: []map[string]string{
				{"key": "date", "label": "Date"}, {"key": "employee", "label": "Employee"},
				{"key": "mode", "label": "Work Mode"}, {"key": "approval", "label": "Approval"}, {"key": "km", "label": "KM"},
			},
		}

	case "claims":
		if !access.allowed(p, "claims", "claims") {
			return "", nil, services.Forbidden("Expense Claims is not enabled for your role.")
		}
		statusFilter := ""
		switch {
		case strings.Contains(s, "approved"):
			statusFilter = "tier2_approved"
		case strings.Contains(s, "rejected"):
			statusFilter = "rejected"
		case strings.Contains(s, "pending") || strings.Contains(s, "submitted"):
			statusFilter = "submitted"
		}
		if statusFilter != "" {
			filters = append(filters, "Status: "+statusFilter)
		}
		scope := resolveFeatureDataScope(r.Context(), h.DB, p, "expense_claims")
		rows, qerr := h.DB.Query(r.Context(), `
			SELECT u.name, c.period_start, c.period_end, c.total_amount, c.status::text, COALESCE(c.payment_status::text,'unpaid')
			FROM claims c JOIN users u ON u.id=c.user_id
			WHERE org_in_subtree(c.org_id,$1)
			`+featureScopeSQL("c.user_id", "$2", scope)+`
			  AND ($3='' OR c.status::text=$3)
			  AND ($4='' OR c.created_at::date>=$4::date) AND ($5='' OR c.created_at::date<=$5::date)
			ORDER BY c.created_at DESC LIMIT 100`, p.OrgID, p.UserID, statusFilter, from, to)
		if qerr != nil {
			return "", nil, qerr
		}
		defer rows.Close()
		var totalAmt float64
		dataRows := []map[string]any{}
		for rows.Next() {
			var uname, st, pay string
			var ps, pe time.Time
			var amt float64
			if err = rows.Scan(&uname, &ps, &pe, &amt, &st, &pay); err != nil {
				return "", nil, err
			}
			totalAmt += amt
			dataRows = append(dataRows, map[string]any{
				"employee": uname, "period": ps.Format("2006-01-02") + " → " + pe.Format("2006-01-02"),
				"amount": money(amt), "status": st, "payment": pay,
			})
		}
		rep = reportPayload{
			Title: "Expense Claims Report", Subtitle: fmt.Sprintf("Data scope: %s", scope),
			Module: "Finance", FiltersApplied: filters, OpenHref: "/claims", TotalRows: len(dataRows), Rows: dataRows,
			Summary: []map[string]string{
				{"label": "Claims", "value": fmt.Sprintf("%d", len(dataRows))},
				{"label": "Total Amount", "value": money(totalAmt)},
			},
			Columns: []map[string]string{
				{"key": "employee", "label": "Employee"}, {"key": "period", "label": "Period"},
				{"key": "amount", "label": "Amount"}, {"key": "status", "label": "Status"}, {"key": "payment", "label": "Payment"},
			},
		}

	case "leaves":
		if !access.allowed(p, "leaves", "leaves") {
			return "", nil, services.Forbidden("Leaves module is not enabled for your role.")
		}
		statusFilter := ""
		switch {
		case strings.Contains(s, "approved"):
			statusFilter = "approved"
		case strings.Contains(s, "rejected"):
			statusFilter = "rejected"
		case strings.Contains(s, "pending"):
			statusFilter = "pending_lead"
		}
		scope := resolveFeatureDataScope(r.Context(), h.DB, p, "leaves")
		rows, qerr := h.DB.Query(r.Context(), `
			SELECT u.name, lt.name, lr.from_day, lr.to_day, lr.days, lr.status::text
			FROM leave_requests lr JOIN users u ON u.id=lr.user_id JOIN leave_types lt ON lt.id=lr.leave_type_id
			WHERE org_in_subtree(lr.org_id,$1)
			`+featureScopeSQL("lr.user_id", "$2", scope)+`
			  AND ($3='' OR lr.status::text=$3)
			  AND ($4='' OR lr.to_day>=$4::date) AND ($5='' OR lr.from_day<=$5::date)
			ORDER BY lr.from_day DESC LIMIT 100`, p.OrgID, p.UserID, statusFilter, from, to)
		if qerr != nil {
			return "", nil, qerr
		}
		defer rows.Close()
		var totalDays float64
		dataRows := []map[string]any{}
		for rows.Next() {
			var uname, ltype, st string
			var fd, td time.Time
			var days float64
			if err = rows.Scan(&uname, &ltype, &fd, &td, &days, &st); err != nil {
				return "", nil, err
			}
			totalDays += days
			dataRows = append(dataRows, map[string]any{
				"employee": uname, "type": ltype, "dates": fd.Format("2006-01-02") + " → " + td.Format("2006-01-02"),
				"days": fmt.Sprintf("%.1f", days), "status": st,
			})
		}
		rep = reportPayload{
			Title: "Leave Requests Report", Subtitle: fmt.Sprintf("Data scope: %s", scope),
			Module: "HRA", FiltersApplied: filters, OpenHref: "/leaves", TotalRows: len(dataRows), Rows: dataRows,
			Summary: []map[string]string{
				{"label": "Requests", "value": fmt.Sprintf("%d", len(dataRows))},
				{"label": "Total Days", "value": fmt.Sprintf("%.1f", totalDays)},
			},
			Columns: []map[string]string{
				{"key": "employee", "label": "Employee"}, {"key": "type", "label": "Leave Type"},
				{"key": "dates", "label": "Dates"}, {"key": "days", "label": "Days"}, {"key": "status", "label": "Status"},
			},
		}

	case "timesheets":
		if !access.allowed(p, "timesheets", "timesheets") {
			return "", nil, services.Forbidden("Timesheets module is not enabled for your role.")
		}
		scope := resolveFeatureDataScope(r.Context(), h.DB, p, "timesheets")
		rows, qerr := h.DB.Query(r.Context(), `
			SELECT t.work_date, u.name, pr.name, t.hours, t.status::text
			FROM timesheets t JOIN users u ON u.id=t.user_id JOIN projects pr ON pr.id=t.project_id
			WHERE org_in_subtree(t.org_id,$1)
			`+featureScopeSQL("t.user_id", "$2", scope)+`
			  AND ($3='' OR t.work_date>=$3::date) AND ($4='' OR t.work_date<=$4::date)
			ORDER BY t.work_date DESC LIMIT 100`, p.OrgID, p.UserID, from, to)
		if qerr != nil {
			return "", nil, qerr
		}
		defer rows.Close()
		var totHours float64
		dataRows := []map[string]any{}
		for rows.Next() {
			var wd time.Time
			var uname, pname, st string
			var hrs float64
			if err = rows.Scan(&wd, &uname, &pname, &hrs, &st); err != nil {
				return "", nil, err
			}
			totHours += hrs
			dataRows = append(dataRows, map[string]any{
				"date": wd.Format("2006-01-02"), "employee": uname, "project": pname, "hours": fmt.Sprintf("%.2f", hrs), "status": st,
			})
		}
		rep = reportPayload{
			Title: "Timesheets & Project Hours Report", Subtitle: fmt.Sprintf("Data scope: %s", scope),
			Module: "HRA", FiltersApplied: filters, OpenHref: "/timesheets", TotalRows: len(dataRows), Rows: dataRows,
			Summary: []map[string]string{
				{"label": "Entries", "value": fmt.Sprintf("%d", len(dataRows))},
				{"label": "Total Hours", "value": fmt.Sprintf("%.2f h", totHours)},
			},
			Columns: []map[string]string{
				{"key": "date", "label": "Date"}, {"key": "employee", "label": "Employee"},
				{"key": "project", "label": "Opportunity / Project"}, {"key": "hours", "label": "Hours"}, {"key": "status", "label": "Status"},
			},
		}

	case "visits":
		if !access.allowed(p, "field_tracking", "visits") {
			return "", nil, services.Forbidden("Field Visits module is not enabled for your role.")
		}
		scope := resolveFeatureDataScope(r.Context(), h.DB, p, "visits")
		rows, qerr := h.DB.Query(r.Context(), `
			SELECT v.created_at::date, u.name, COALESCE(c.name,'—'), v.mode::text, COALESCE(v.km,0), COALESCE(v.status::text,'draft')
			FROM visits v JOIN users u ON u.id=v.user_id LEFT JOIN clients c ON c.id=v.client_id
			WHERE org_in_subtree(v.org_id,$1)
			`+featureScopeSQL("v.user_id", "$2", scope)+`
			  AND ($3='' OR v.created_at::date>=$3::date) AND ($4='' OR v.created_at::date<=$4::date)
			ORDER BY v.created_at DESC LIMIT 100`, p.OrgID, p.UserID, from, to)
		if qerr != nil {
			return "", nil, qerr
		}
		defer rows.Close()
		var totKm float64
		dataRows := []map[string]any{}
		for rows.Next() {
			var dt time.Time
			var uname, cname, mode, st string
			var km float64
			if err = rows.Scan(&dt, &uname, &cname, &mode, &km, &st); err != nil {
				return "", nil, err
			}
			totKm += km
			dataRows = append(dataRows, map[string]any{
				"date": dt.Format("2006-01-02"), "employee": uname, "client": cname, "mode": mode, "km": fmt.Sprintf("%.1f", km), "status": st,
			})
		}
		rep = reportPayload{
			Title: "Field Visits & Mileage Report", Subtitle: fmt.Sprintf("Data scope: %s", scope),
			Module: "Field Tracking", FiltersApplied: filters, OpenHref: "/visits", TotalRows: len(dataRows), Rows: dataRows,
			Summary: []map[string]string{
				{"label": "Visits", "value": fmt.Sprintf("%d", len(dataRows))},
				{"label": "Total KM", "value": fmt.Sprintf("%.1f km", totKm)},
			},
			Columns: []map[string]string{
				{"key": "date", "label": "Date"}, {"key": "employee", "label": "Employee"},
				{"key": "client", "label": "Client"}, {"key": "mode", "label": "Travel Mode"}, {"key": "km", "label": "KM"}, {"key": "status", "label": "Status"},
			},
		}

	case "orders":
		if !access.allowed(p, "operations", "orders") {
			return "", nil, services.Forbidden("Orders module is not enabled for your role.")
		}
		ownSQL := ""
		args := []any{p.OrgID, from, to}
		if p.Role.IsFieldStaff() {
			ownSQL = " AND so.owner_id = $4"
			args = append(args, p.UserID)
		}
		rows, qerr := h.DB.Query(r.Context(), `
			SELECT so.order_number, COALESCE(cu.name,'—'), COALESCE(u.name,'—'), so.status, COALESCE(so.total_amount,0), so.created_at
			FROM sales_orders so
			LEFT JOIN organizations cu ON cu.id=so.customer_org_id
			LEFT JOIN users u ON u.id=so.owner_id
			WHERE org_in_subtree(so.org_id,$1)`+ownSQL+`
			  AND ($2='' OR so.created_at::date>=$2::date) AND ($3='' OR so.created_at::date<=$3::date)
			ORDER BY so.created_at DESC LIMIT 100`, args...)
		if qerr != nil {
			return "", nil, qerr
		}
		defer rows.Close()
		var totalAmt float64
		dataRows := []map[string]any{}
		for rows.Next() {
			var num, cust, owner, st string
			var amt float64
			var dt time.Time
			if err = rows.Scan(&num, &cust, &owner, &st, &amt, &dt); err != nil {
				return "", nil, err
			}
			totalAmt += amt
			dataRows = append(dataRows, map[string]any{
				"order_no": num, "customer": cust, "owner": owner, "status": st, "amount": money(amt), "date": dt.Format("2006-01-02"),
			})
		}
		rep = reportPayload{
			Title: "Sales Orders Report", Subtitle: "Order values and fulfillment status in your access scope",
			Module: "Operations", FiltersApplied: filters, OpenHref: "/orders", TotalRows: len(dataRows), Rows: dataRows,
			Summary: []map[string]string{
				{"label": "Orders", "value": fmt.Sprintf("%d", len(dataRows))},
				{"label": "Total Order Value", "value": money(totalAmt)},
			},
			Columns: []map[string]string{
				{"key": "order_no", "label": "Order #"}, {"key": "customer", "label": "Customer"},
				{"key": "owner", "label": "Owner"}, {"key": "status", "label": "Status"}, {"key": "amount", "label": "Total"},
			},
		}

	case "targets":
		if !access.allowed(p, "sales", "sales-targets") {
			return "", nil, services.Forbidden("Sales Targets is not enabled for your role.")
		}
		args := []any{p.OrgID}
		scopeWhere := ""
		switch p.Role {
		case services.RoleSuperAdmin, services.RoleHRAdmin, services.RoleMD:
		case services.RoleManager:
			scopeWhere = " AND (t.user_id=$2 OR u.manager_id=$2 OR u.manager_id IN (SELECT id FROM users WHERE manager_id=$2))"
			args = append(args, p.UserID)
		case services.RoleLead:
			scopeWhere = " AND (t.user_id=$2 OR u.manager_id=$2)"
			args = append(args, p.UserID)
		default:
			scopeWhere = " AND t.user_id=$2"
			args = append(args, p.UserID)
		}
		rows, qerr := h.DB.Query(r.Context(), `
			SELECT COALESCE(u.name,u.email,''), t.fy_year, COALESCE(seg.name,'All segments'), t.annual_amount
			FROM sales_targets t JOIN users u ON u.id=t.user_id
			LEFT JOIN product_master seg ON seg.id=t.segment_id
			WHERE t.is_active AND t.workspace_id=client_workspace_id($1)`+scopeWhere+`
			ORDER BY t.fy_year DESC, u.name LIMIT 100`, args...)
		if qerr != nil {
			return "", nil, qerr
		}
		defer rows.Close()
		var totQuota float64
		dataRows := []map[string]any{}
		for rows.Next() {
			var uname, fy, seg string
			var amt float64
			if err = rows.Scan(&uname, &fy, &seg, &amt); err != nil {
				return "", nil, err
			}
			totQuota += amt
			dataRows = append(dataRows, map[string]any{
				"salesperson": uname, "fy": fy, "segment": seg, "annual_target": money(amt),
			})
		}
		rep = reportPayload{
			Title: "Sales Targets Report", Subtitle: "Hierarchy-scoped salesperson revenue targets",
			Module: "CRM", FiltersApplied: filters, OpenHref: "/sales-targets", TotalRows: len(dataRows), Rows: dataRows,
			Summary: []map[string]string{
				{"label": "Allocations", "value": fmt.Sprintf("%d", len(dataRows))},
				{"label": "Total Quota", "value": money(totQuota)},
			},
			Columns: []map[string]string{
				{"key": "salesperson", "label": "Salesperson"}, {"key": "fy", "label": "FY"},
				{"key": "segment", "label": "Segment"}, {"key": "annual_target", "label": "Annual Target"},
			},
		}

	default: // "pipeline"
		if !access.allowed(p, "sales", "opportunities") {
			return "", nil, services.Forbidden("Opportunities module is not enabled for your role.")
		}
		scope, serr := h.resolveDataScope(r, p, "", "", "")
		if serr != nil {
			return "", nil, serr
		}
		outcomeFilter := ""
		switch {
		case strings.Contains(s, "won") || strings.Contains(s, "closed won"):
			outcomeFilter = "won"
		case strings.Contains(s, "lost"):
			outcomeFilter = "lost"
		case strings.Contains(s, "open") || strings.Contains(s, "active"):
			outcomeFilter = "open"
		}
		if outcomeFilter != "" {
			filters = append(filters, "Outcome: "+outcomeFilter)
		}
		args := append(scope.args(p), outcomeFilter, from, to)
		rows, qerr := h.DB.Query(r.Context(), salesScopeCTE+`
			SELECT COALESCE(s.opportunity_number,'—'), s.name, COALESCE(cust.name,'—'), COALESCE(sp.name,'—'),
			       COALESCE(sm.name,'—'), COALESCE(s.target_value,0), COALESCE(s.closed_amount,0), s.created_at
			FROM scoped s
			LEFT JOIN stage_master sm ON sm.id=s.stage_id
			LEFT JOIN organizations cust ON cust.id=s.customer_org_id
			LEFT JOIN users sp ON sp.id=s.salesperson_id
			WHERE ($5='' OR ($5='open' AND s.stage_outcome IS DISTINCT FROM 'won' AND s.stage_outcome IS DISTINCT FROM 'lost') OR s.stage_outcome=$5)
			  AND ($6='' OR s.created_at::date>=$6::date) AND ($7='' OR s.created_at::date<=$7::date)
			ORDER BY COALESCE(s.target_value,0) DESC, s.created_at DESC LIMIT 100`, args...)
		if qerr != nil {
			return "", nil, qerr
		}
		defer rows.Close()
		var totTarget, totClosed float64
		dataRows := []map[string]any{}
		for rows.Next() {
			var num, name, cust, sp, stage string
			var tgt, cl float64
			var dt time.Time
			if err = rows.Scan(&num, &name, &cust, &sp, &stage, &tgt, &cl, &dt); err != nil {
				return "", nil, err
			}
			totTarget += tgt
			totClosed += cl
			dataRows = append(dataRows, map[string]any{
				"number": num, "opportunity": name, "customer": cust, "owner": sp, "stage": stage, "value": money(tgt),
			})
		}
		rep = reportPayload{
			Title: "Sales Opportunities Report", Subtitle: "Live pipeline filtered by your role hierarchy scope",
			Module: "CRM", FiltersApplied: filters, OpenHref: "/opportunities", TotalRows: len(dataRows), Rows: dataRows,
			Summary: []map[string]string{
				{"label": "Deals", "value": fmt.Sprintf("%d", len(dataRows))},
				{"label": "Target Value", "value": money(totTarget)},
				{"label": "Closed Won", "value": money(totClosed)},
			},
			Columns: []map[string]string{
				{"key": "number", "label": "Opp #"}, {"key": "opportunity", "label": "Opportunity"},
				{"key": "customer", "label": "Customer"}, {"key": "owner", "label": "Salesperson"},
				{"key": "stage", "label": "Stage"}, {"key": "value", "label": "Value"},
			},
		}
	}

	ans := fmt.Sprintf("Generated **%s** (%d %s).", rep.Title, rep.TotalRows, plural(rep.TotalRows, "record", "records"))
	return ans, map[string]any{"type": "report", "report": rep}, nil
}
