package handler

import (
	"fmt"
	"net/http"
	"strings"

	"ai/services"
)

type portalModuleDoc struct {
	Key         string
	Label       string
	Group       string
	Feature     string
	Href        string
	PermKey     string
	MinRoles    []services.Role
	Aliases     []string
	Summary     string
	Workflow    string
	ConfigWhere string
}

var portalCatalog = []portalModuleDoc{
	{Key: "dashboard", Label: "Overview", Group: "Workspace", Href: "/dashboard", Aliases: []string{"overview", "home", "command center"}, Summary: "Daily command center showing live CRM pipeline pulse, AI action brief, goals attainment, pending approval SLA, and recent team announcements.", Workflow: "Use Overview to monitor KPIs or switch to My Dashboards / Customize to build custom charts.", ConfigWhere: "Workspace > Overview"},
	{Key: "announcements", Label: "Announcements", Group: "Workspace", Feature: "notifications", Href: "/announcements", Aliases: []string{"announcement", "celebration", "birthday", "anniversary", "kudos"}, Summary: "Company-wide feed for birthdays, work anniversaries, appreciations, achievements, and general notices with optional photo attachments.", Workflow: "Post directly or ask AI ('Add announcement: ...'); HR/Admins configure automatic birthday/anniversary reminders."},
	{Key: "collaboration", Label: "Collaboration", Group: "Workspace", Feature: "field_tracking", Href: "/collaboration", Aliases: []string{"spaces", "team spaces", "chat space"}, Summary: "Shared team workspaces uniting Beat tasks, schedules, checklists, discussions, and attachments.", Workflow: "Create or open a space from Collaboration or Beat & Tasks."},
	{Key: "leads", Label: "Leads", Group: "Sales (CRM)", Feature: "sales", Href: "/leads", Aliases: []string{"lead", "prospect", "prospects"}, Summary: "Capture, qualify, score, track follow-ups, and log activities on prospects before converting them into Customer + Opportunity.", Workflow: "New -> Contacted -> Qualified -> Convert to Customer & Opportunity. Leads & field staff see only their own/created leads; Managers+ see team/org leads.", ConfigWhere: "Administration > Custom Fields (lead extensions)"},
	{Key: "opportunities", Label: "Opportunities", Group: "Sales (CRM)", Feature: "sales", Href: "/opportunities", Aliases: []string{"opportunity", "deals", "pipeline", "quotations", "quotes"}, Summary: "End-to-end deal lifecycle with stages, contacts, line items, discounts, quotations (PDF), and stage-change approval requests.", Workflow: "Create Opportunity -> Add Products & Contacts -> Generate Quotation -> Request Stage Advance -> Close Won/Lost.", ConfigWhere: "Administration > Opportunity Stages & Quotation Templates"},
	{Key: "products", Label: "Product Master", Group: "Sales (CRM)", Feature: "sales", Href: "/products", Aliases: []string{"product", "catalog", "price list", "items", "sku"}, Summary: "4-level hierarchy (Segment -> Vertical -> Brand -> Item) with SKU codes, pricing, stock, and bulk Excel/CSV import.", Workflow: "Managers/Leads/Admins can maintain products or attach an Excel price list in AI Assistant to bulk-update SKUs."},
	{Key: "sales-targets", Label: "Sales Targets", Group: "Sales (CRM)", Feature: "sales", Href: "/sales-targets", Aliases: []string{"target", "targets", "quota", "quotas"}, Summary: "Annual revenue quotas mapped to salespeople, segments, verticals, and brands with custom 12-month splits and cumulative attainment charts.", Workflow: "Managers/Leads/MD/HR set annual quotas and monthly splits; attainment updates automatically from Closed Won opportunities."},
	{Key: "organizations", Label: "Customers", Group: "Sales (CRM)", Feature: "sales", Href: "/organizations", Aliases: []string{"customer", "customers", "accounts master", "companies"}, Summary: "External customer companies with parent-group hierarchies, contacts, billing addresses, and custom fields.", Workflow: "Create customers manually, convert from Leads, or bulk-import via AI / Bulk Upload (requires internal_divisions.create)."},
	{Key: "accounts", Label: "Account 360", Group: "Sales (CRM)", Feature: "sales", Href: "/accounts", Aliases: []string{"account 360", "customer 360", "account view"}, Summary: "Unified customer 360 view combining opportunities, contacts, quotations, orders, and Beat tasks per customer.", Workflow: "Select any customer organization to inspect open pipeline, won value, order balances, and tasks."},
	{Key: "sales-dashboard", Label: "Sales Dashboard", Group: "Sales (CRM)", Feature: "sales", Href: "/sales-dashboard", Aliases: []string{"sales analytics", "revenue dashboard", "funnel dashboard"}, Summary: "Salesforce-style analytics with Open Pipeline, Weighted Forecast, Closed Won, Win Rate, cumulative charts, and click-to-drill popups.", Workflow: "Scoped automatically: Field Staff see own deals, Leads see team, Managers see 2-level hierarchy, MD/Admin see org subtree."},
	{Key: "orders", Label: "Orders & Payments", Group: "Operations", Feature: "operations", Href: "/orders", Aliases: []string{"order", "orders", "sales order", "payments", "collections"}, Summary: "Track confirmed sales orders, fulfillment statuses (draft/confirmed/dispatched/completed), and payment collections.", Workflow: "Create orders directly or from won quotes; record payments and track outstanding receivables."},
	{Key: "service-orders", Label: "Service Dispatch", Group: "Operations", Feature: "operations", Href: "/service-orders", Aliases: []string{"service dispatch", "service order", "technicians", "dispatch"}, Summary: "Schedule field service jobs, match technician skills, and track completion.", Workflow: "Managers/Leads create & assign service orders; technicians update completion status."},
	{Key: "attendance", Label: "Attendance", Group: "People (HRA)", Feature: "attendance", Href: "/attendance", Aliases: []string{"check in", "checkin", "daily log", "wfh", "attendance"}, Summary: "Daily check-in/check-out across Office (geofenced), WFH, Site Visit, and On Duty with Lead -> HR approval for non-office/regularized entries.", Workflow: "Check in -> Check out -> Pending Lead Approval -> HR Approval. Data visibility honors Roles Data Scopes (self/team/all)."},
	{Key: "leaves", Label: "Leaves & Holidays", Group: "People (HRA)", Feature: "leaves", Href: "/leaves", Aliases: []string{"leave", "leaves", "holiday", "holidays", "time off", "regularization"}, Summary: "Apply for leave, check pro-rated accrual balances, view company holidays, and regularize missed attendance days.", Workflow: "Apply Leave (or use AI Assistant) -> Lead/Workflow Approval -> HR Final Approval. Balances deduct automatically on approval.", ConfigWhere: "Leave Types & Holidays tabs (HR/Manager)"},
	{Key: "timesheets", Label: "Timesheets", Group: "People (HRA)", Feature: "timesheets", Href: "/timesheets", Aliases: []string{"timesheet", "timesheets", "hours", "time log"}, Summary: "Log project & task hours manually or via timers and submit weekly timesheets for manager/lead approval.", Workflow: "Log Draft Hours -> Submit Week -> Manager/Lead Approval."},
	{Key: "beat-plans", Label: "Beat & Tasks", Group: "People (HRA)", Feature: "field_tracking", Href: "/beat-plans", Aliases: []string{"beat", "beat plan", "tasks", "task board"}, Summary: "Weekly customer visit schedules and collaborative field tasks with checklists, time tracking, and manager submission.", Workflow: "Draft Beat Plan -> Submit -> Lead/Manager Approval."},
	{Key: "visits", Label: "Field Visits", Group: "People (HRA)", Feature: "field_tracking", Href: "/visits", Aliases: []string{"visit", "visits", "field visit", "mileage", "km"}, Summary: "GPS-tracked client visits calculating travelled km and linked to vehicle reimbursement claims.", Workflow: "Start Visit -> Arrive/Ping -> Complete -> Manager Approval."},
	{Key: "goals", Label: "Goals & Appraisal", Group: "People (HRA)", Href: "/goals", Aliases: []string{"goal", "goals", "appraisal", "plr", "review", "kra"}, Summary: "Self-set annual KRA goals, quarterly self/manager reviews with scores, and Performance Linked Reward (PLR) increments.", Workflow: "Draft Goal -> Submit -> Head Approval -> HR Approval -> Quarterly Reviews -> PLR Calculation."},
	{Key: "trips", Label: "Travel & Bills", Group: "Finance (HRA)", Feature: "claims", Href: "/trips", Aliases: []string{"trip", "trips", "travel", "bills", "outstation"}, Summary: "Manage outstation travel trips and itemized flight, train, hotel, food, and toll bills.", Workflow: "Create Trip -> Add Bills/Receipts -> Submit for Approval."},
	{Key: "claims", Label: "Expense Claims", Group: "Finance (HRA)", Feature: "claims", Href: "/claims", Aliases: []string{"claim", "claims", "expense", "expenses", "reimbursement"}, Summary: "Consolidate travel/visit expenses into claims with two-tier approval (Manager Tier-1 -> HR Tier-2) and payment tracking.", Workflow: "Generate Claim -> Submit -> Tier-1 Manager Approval -> Tier-2 HR Approval -> Mark Paid."},
	{Key: "onboarding", Label: "Onboarding", Group: "HR", Href: "/onboarding", Aliases: []string{"joiner", "self onboarding"}, Summary: "Self-onboarding wizard for new hires covering personal, education, experience, family, nominee details, and signed documents.", Workflow: "New Hire Submits -> HR/MD Validates in HR Approvals -> Target Role Activates."},
	{Key: "referrals", Label: "Referrals", Group: "HR", Href: "/referrals", Aliases: []string{"referral", "hiring", "job openings", "jobs"}, Summary: "Internal job openings board, employee candidate referrals, offer letters, and referral bonus payout tracking.", Workflow: "Submit Referral -> Interview/Hire Status -> Referral Bonus Paid via HR Approvals."},
	{Key: "payroll", Label: "Payroll", Group: "HR", Feature: "payroll", Href: "/payroll", Aliases: []string{"salary", "payslip", "payslips", "salary structure", "lop"}, Summary: "Employees view their own monthly payslips; HR Admin / Super Admin configure salary components, employee salary structures, generate/finalize payslips (with automatic LOP deduction), and export CSV.", Workflow: "HR Configure Components & Structures -> Generate Draft Payslips -> Review/Finalize -> Employee Downloads Payslip."},
	{Key: "hr-approvals", Label: "HR Approvals", Group: "HR", Href: "/hr-approvals", MinRoles: []services.Role{services.RoleHRAdmin, services.RoleMD}, Aliases: []string{"hr queue", "hr approval"}, Summary: "Unified HR queue for pending onboarding validations, referral bonuses due, and draft payslips awaiting finalization.", Workflow: "Validate Onboarding -> Mark Referral Bonus Paid -> Finalize Payslips (HR/Super Admin)."},
	{Key: "hr-reports", Label: "HR Reports", Group: "HR", Href: "/hr-reports", MinRoles: []services.Role{services.RoleHRAdmin, services.RoleMD}, Aliases: []string{"hr summary", "org summary", "headcount report"}, Summary: "Division-by-division HR metrics combining active headcount, attendance work modes, leave days, and monthly payroll totals.", Workflow: "Select Period/Month -> Review Internal Divisions -> Export CSV."},
	{Key: "reports", Label: "Reports", Group: "Insights", Feature: "reports", Href: "/reports", Aliases: []string{"report", "report builder", "export csv", "saved reports"}, Summary: "Interactive report builder across opportunities, attendance, visits, timesheets, expenses, users, and items plus saved custom reports and CSV exports.", Workflow: "Pick Dataset -> Apply Filters & Grouping -> Save or Export CSV (or ask AI directly!)."},
	{Key: "ask-ai", Label: "AI Assistant", Group: "Insights", Feature: "ai", Href: "/ask-ai", Aliases: []string{"assistant", "ai chat", "copilot"}, Summary: "Full-screen conversational AI workspace for voice commands, natural-language queries, dynamic reports, form actions, and bulk file validation/import."},
	{Key: "requests", Label: "Requests", Group: "Support", Href: "/requests", Aliases: []string{"ticket", "tickets", "helpdesk", "it support"}, Summary: "Internal service desk tickets (IT support, advances, travel tickets, cards) routed through configurable multi-level SLA approvals."},
	{Key: "bugs", Label: "Report & Bug", Group: "Support", Href: "/bugs", Aliases: []string{"bug", "bugs", "issue report"}, Summary: "Log application defects and track triage status to closure."},
	{Key: "users", Label: "Users", Group: "Administration", Href: "/users", PermKey: "users.view", Aliases: []string{"user", "employees", "staff", "directory"}, Summary: "Onboard users, assign roles, reporting managers, internal divisions, shifts, vehicles, and bulk-import spreadsheets.", Workflow: "Create User / Bulk Import -> Manage Active Status -> Reassign Managers or Reset Passwords."},
	{Key: "roles", Label: "Roles & Access", Group: "Administration", Href: "/roles", PermKey: "roles.view", Aliases: []string{"role", "permissions", "rbac", "data scope", "data scopes"}, Summary: "Configure custom roles with exact Screen Menus, Action Permissions matrix (view/create/edit/delete/approve/export), and Row-Level Data Scopes (Self / Team / All)."},
	{Key: "stages", Label: "Opportunity Stages", Group: "Administration", Href: "/stages", PermKey: "stages.view", Aliases: []string{"stage", "stages", "sales stages"}, Summary: "Define pipeline stage order, win probability %, colors, terminal outcomes, mandatory fields per stage, and role transition gates."},
	{Key: "workflows", Label: "Approval Workflows", Group: "Administration", Href: "/workflows", PermKey: "workflows.view", Aliases: []string{"workflow", "workflows", "approval chain", "escalation"}, Summary: "Build multi-step conditional approval chains across leaves, claims, trips, timesheets, tickets, and opportunities with SLA escalation and delegation."},
	{Key: "automations", Label: "Automation Rules", Group: "Administration", Feature: "module_builder", Href: "/automations", Aliases: []string{"automation", "webhook", "webhooks"}, Summary: "Configure event-driven triggers (e.g. opportunity.won, leave.approved) to send notifications, create tasks, or invoke HTTPS webhooks."},
	{Key: "custom-fields", Label: "Custom Fields", Group: "Administration", Href: "/custom-fields", PermKey: "custom_fields.view", Aliases: []string{"custom field", "custom fields", "dynamic fields"}, Summary: "Add workspace-owned custom fields (text, select, number, date, lookup, formula, conditional visibility) to any business entity."},
	{Key: "rates", Label: "Expense Rates", Group: "Administration", Feature: "claims", Href: "/rates", PermKey: "expense_rates.view", Aliases: []string{"expense rate", "mileage rate", "vehicle rate"}, Summary: "Set per-km vehicle reimbursement rates, daily km caps, and effective dates."},
	{Key: "settings", Label: "Business Rules", Group: "Administration", Href: "/settings", PermKey: "settings.view", Aliases: []string{"business rules", "policies", "shifts", "number series", "ai provider", "labels"}, Summary: "Central workspace rules: shifts, work calendars, attendance geofences, discount tiers, number series formats, workspace terminology labels, and AI provider config."},
	{Key: "client-setup", Label: "Workspace & Hierarchy", Group: "Administration", Href: "/client-setup", PermKey: "workspace.view", Aliases: []string{"workspace setup", "hierarchy", "feature toggles"}, Summary: "Configure workspace branding, enabled CRM/HRA modules, company details, and division hierarchy."},
	{Key: "internal-organizations", Label: "Internal Divisions", Group: "Administration", Href: "/internal-organizations", PermKey: "hierarchy.view", Aliases: []string{"division", "divisions", "departments", "branches", "geofence"}, Summary: "Maintain internal company divisions, sub-divisions, and office geofence coordinates."},
	{Key: "quotation-templates", Label: "Quotation Templates", Group: "Administration", Feature: "sales", Href: "/quotation-templates", Aliases: []string{"quotation template", "quote template", "pdf template"}, Summary: "Design reusable PDF quotation layouts, terms, branding, and version history with AI copilot assistance."},
	{Key: "modules", Label: "Module Builder", Group: "Administration", Feature: "module_builder", Href: "/modules", Aliases: []string{"custom module", "module builder"}, Summary: "Create lightweight custom business modules and dynamic tables without code changes."},
	{Key: "audit-logs", Label: "Audit Logs", Group: "Administration", Href: "/audit-logs", PermKey: "audit_logs.view", Aliases: []string{"audit", "audit log", "undo", "revert", "changelog"}, Summary: "Immutable security & governance trail with old/new JSON diffs, CSV export, and one-click Undo rollback for supported configuration changes."},
}

func (h *Handler) canSeeCatalogItem(r *http.Request, p services.Principal, access workspaceAccess, doc portalModuleDoc) bool {
	if !access.allowed(p, doc.Feature, doc.Key) {
		return false
	}
	if len(doc.MinRoles) > 0 && p.Role != services.RoleSuperAdmin {
		ok := false
		for _, role := range doc.MinRoles {
			if p.Role == role {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if doc.PermKey != "" && !h.hasPermission(r, p, doc.PermKey) {
		return false
	}
	return true
}

func findCatalogDoc(q string) (portalModuleDoc, bool) {
	s := strings.ToLower(strings.TrimSpace(q))
	bestScore := 0
	var best portalModuleDoc
	for _, doc := range portalCatalog {
		score := 0
		labelLow := strings.ToLower(doc.Label)
		if strings.Contains(s, labelLow) {
			score = len(labelLow) + 20
		}
		for _, alias := range doc.Aliases {
			if strings.Contains(s, alias) && len(alias)+10 > score {
				score = len(alias) + 10
			}
		}
		if score > bestScore {
			bestScore = score
			best = doc
		}
	}
	return best, bestScore > 0
}

func matchNavigationCommand(q string) (portalModuleDoc, bool) {
	s := strings.ToLower(strings.TrimSpace(q))
	triggers := []string{"go to ", "goto ", "open ", "navigate to ", "take me to ", "show me ", "switch to "}
	matchedTrigger := false
	for _, t := range triggers {
		if strings.HasPrefix(s, t) || strings.Contains(s, " "+t) {
			matchedTrigger = true
			break
		}
	}
	if !matchedTrigger {
		return portalModuleDoc{}, false
	}
	return findCatalogDoc(s)
}

func isKnowledgeQuery(q string) bool {
	s := strings.ToLower(strings.TrimSpace(q))
	for _, prefix := range []string{"how ", "what ", "where ", "explain ", "guide ", "help", "which module", "who can", "why ", "tell me about "} {
		if strings.HasPrefix(s, prefix) || strings.Contains(s, " "+prefix) {
			return true
		}
	}
	return false
}

func (h *Handler) answerNavigation(r *http.Request, p services.Principal, access workspaceAccess, doc portalModuleDoc) (string, map[string]any, error) {
	if !h.canSeeCatalogItem(r, p, access, doc) {
		return "", nil, services.Forbidden(fmt.Sprintf("You do not have access to %s (%s) under your current role or workspace permissions.", doc.Label, doc.Group))
	}
	ans := fmt.Sprintf("Opening **%s** (%s).\n%s", doc.Label, doc.Group, doc.Summary)
	return ans, map[string]any{
		"type":          "open",
		"label":         "Open " + doc.Label,
		"href":          doc.Href,
		"auto_navigate": true,
	}, nil
}

func (h *Handler) answerKnowledge(r *http.Request, p services.Principal, access workspaceAccess, q string) (string, map[string]any) {
	s := strings.ToLower(q)
	if strings.Contains(s, "which module") || strings.Contains(s, "my access") || strings.Contains(s, "what can i do") || s == "help" || strings.Contains(s, "capabilities") {
		grouped := map[string][]string{}
		order := []string{}
		for _, doc := range portalCatalog {
			if !h.canSeeCatalogItem(r, p, access, doc) {
				continue
			}
			if _, ok := grouped[doc.Group]; !ok {
				order = append(order, doc.Group)
			}
			grouped[doc.Group] = append(grouped[doc.Group], doc.Label)
		}
		lines := []string{fmt.Sprintf("You are signed in with role **%s**. Accessible modules in your workspace:", p.Role)}
		for _, grp := range order {
			lines = append(lines, fmt.Sprintf("• %s: %s", grp, strings.Join(grouped[grp], ", ")))
		}
		lines = append(lines, "\nYou can ask or speak commands to navigate, create records, validate & bulk-upload Excel/CSV files, approve queues, or generate filtered CRM & HRA reports.")
		return strings.Join(lines, "\n"), nil
	}

	if doc, ok := findCatalogDoc(s); ok {
		if !h.canSeeCatalogItem(r, p, access, doc) {
			return fmt.Sprintf("You do not have permission to access **%s** (%s) under your current role (%s).", doc.Label, doc.Group, p.Role), nil
		}
		lines := []string{
			fmt.Sprintf("**%s** (%s)", doc.Label, doc.Group),
			doc.Summary,
		}
		if doc.Workflow != "" {
			lines = append(lines, "Workflow: "+doc.Workflow)
		}
		if doc.ConfigWhere != "" {
			lines = append(lines, "Configuration: "+doc.ConfigWhere)
		}
		return strings.Join(lines, "\n\n"), map[string]any{"type": "open", "label": "Open " + doc.Label, "href": doc.Href}
	}

	return "I know every CRM and HRA screen, workflow, and configuration in SA Portal. Try asking:\n" +
		"• “How do approval workflows work?” or “Explain opportunity stages”\n" +
		"• “Go to Sales Dashboard” or “Open Attendance”\n" +
		"• “Create lead for Acme Corp” or “Apply for leave” or “Check in WFH”\n" +
		"• “Generate pipeline report won this month” or “Expense claims report”\n" +
		"• Attach a CSV/XLSX spreadsheet to validate & bulk import records within your permissions.", nil
}
