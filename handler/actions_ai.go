package handler

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"ai/services"
)

type bulkEntitySpec struct {
	Entity      string
	Title       string
	ModuleKey   string
	Feature     string
	PermKey     string
	MinRoles    []services.Role
	Endpoint    string
	Href        string
	Aliases     []string
	HintHeaders []string
}

var bulkSpecs = []bulkEntitySpec{
	{
		Entity:      "products",
		Title:       "Product Master",
		ModuleKey:   "products",
		Feature:     "sales",
		MinRoles:    []services.Role{services.RoleHRAdmin, services.RoleManager, services.RoleLead},
		Endpoint:    "/api/v1/products/import",
		Href:        "/products",
		Aliases:     []string{"price list", "pricelist", "price sheet", "product", "products", "sku", "catalog", "item"},
		HintHeaders: []string{"item_code", "sku", "mrp", "selling_price", "segment", "vertical", "brand"},
	},
	{
		Entity:      "leads",
		Title:       "Sales Leads",
		ModuleKey:   "leads",
		Feature:     "sales",
		Endpoint:    "/api/v1/leads",
		Href:        "/leads",
		Aliases:     []string{"lead", "leads", "prospect", "prospects"},
		HintHeaders: []string{"company_name", "contact_name", "rating", "estimated_value", "source"},
	},
	{
		Entity:      "customers",
		Title:       "Customers",
		ModuleKey:   "organizations",
		Feature:     "sales",
		MinRoles:    []services.Role{services.RoleHRAdmin, services.RoleMD, services.RoleManager, services.RoleLead},
		Endpoint:    "/api/v1/organizations",
		Href:        "/organizations",
		Aliases:     []string{"customer", "customers", "client company", "accounts master"},
		HintHeaders: []string{"gstin", "billing_address", "customer", "kind"},
	},
	{
		Entity:      "users",
		Title:       "Users & Employees",
		ModuleKey:   "users",
		PermKey:     "users.create",
		Endpoint:    "/api/v1/users/bulk-import",
		Href:        "/users",
		Aliases:     []string{"user", "users", "employee", "employees", "staff"},
		HintHeaders: []string{"employee_code", "email", "role", "password", "manager_email"},
	},
	{
		Entity:      "roles",
		Title:       "Roles & Permissions",
		ModuleKey:   "roles",
		PermKey:     "roles.create",
		Endpoint:    "/api/v1/roles",
		Href:        "/roles",
		Aliases:     []string{"role", "roles", "permission", "permissions"},
		HintHeaders: []string{"menus", "permissions", "role_name", "data_scopes"},
	},
	{
		Entity:      "clients",
		Title:       "Workspaces",
		ModuleKey:   "client-setup",
		PermKey:     "workspace.edit",
		Endpoint:    "/api/v1/clients",
		Href:        "/client-setup",
		Aliases:     []string{"workspace", "workspaces", "tenant", "client setup"},
		HintHeaders: []string{"workspace_name", "domain", "features"},
	},
	{
		Entity:      "internal_divisions",
		Title:       "Internal Divisions",
		ModuleKey:   "internal-organizations",
		PermKey:     "internal_divisions.create",
		Endpoint:    "/api/v1/organizations",
		Href:        "/internal-organizations",
		Aliases:     []string{"division", "divisions", "department", "departments", "branch", "branches"},
		HintHeaders: []string{"parent_name", "geofence_lat", "division"},
	},
	{
		Entity:      "stages",
		Title:       "Opportunity Stages",
		ModuleKey:   "stages",
		PermKey:     "stages.create",
		Endpoint:    "/api/v1/stage-master",
		Href:        "/stages",
		Aliases:     []string{"stage", "stages", "pipeline stage"},
		HintHeaders: []string{"probability", "outcome", "position"},
	},
	{
		Entity:      "expense_rates",
		Title:       "Expense Rates",
		ModuleKey:   "rates",
		Feature:     "claims",
		PermKey:     "expense_rates.create",
		Endpoint:    "/api/v1/expense-rates",
		Href:        "/rates",
		Aliases:     []string{"rate", "rates", "mileage", "vehicle rate", "expense rate"},
		HintHeaders: []string{"vehicle_type", "rate_per_km", "daily_cap_km"},
	},
	{
		Entity:      "leave_policies",
		Title:       "Leave Types & Policies",
		ModuleKey:   "leaves",
		Feature:     "leaves",
		MinRoles:    []services.Role{services.RoleHRAdmin, services.RoleManager},
		Endpoint:    "/api/v1/leaves/types",
		Href:        "/leaves",
		Aliases:     []string{"leave type", "leave types", "leave policy", "leave policies"},
		HintHeaders: []string{"annual_quota", "carry_forward", "requires_doc"},
	},
	{
		Entity:      "holidays",
		Title:       "Company Holidays",
		ModuleKey:   "leaves",
		Feature:     "leaves",
		MinRoles:    []services.Role{services.RoleHRAdmin, services.RoleManager},
		Endpoint:    "/api/v1/leaves/holidays",
		Href:        "/leaves",
		Aliases:     []string{"holiday", "holidays"},
		HintHeaders: []string{"holiday_date", "optional"},
	},
}

func (h *Handler) canRunBulkSpec(r *http.Request, p services.Principal, access workspaceAccess, spec bulkEntitySpec) bool {
	if !access.allowed(p, spec.Feature, spec.ModuleKey) {
		return false
	}
	if len(spec.MinRoles) > 0 && !roleInList(p.Role, spec.MinRoles...) {
		return false
	}
	if spec.PermKey != "" && !h.hasPermission(r, p, spec.PermKey) {
		return false
	}
	return true
}

func roleInList(role services.Role, allowed ...services.Role) bool {
	if role == services.RoleSuperAdmin {
		return true
	}
	for _, r := range allowed {
		if role == r {
			return true
		}
	}
	return false
}

// inferBulkEntity detects which master entity an uploaded spreadsheet belongs to
// from explicit question hints or spreadsheet column headers.
func inferBulkEntity(question string, headers []string) (bulkEntitySpec, bool) {
	qLow := strings.ToLower(question)
	bestScore := 0
	var best bulkEntitySpec

	normHeaders := make([]string, 0, len(headers))
	for _, h := range headers {
		clean := strings.NewReplacer(" ", "_", "-", "_").Replace(strings.ToLower(strings.TrimSpace(h)))
		normHeaders = append(normHeaders, clean)
	}

	for _, spec := range bulkSpecs {
		score := 0
		for _, alias := range spec.Aliases {
			if strings.Contains(qLow, alias) {
				score += len(alias) + 25
			}
		}
		for _, hh := range spec.HintHeaders {
			for _, hdr := range normHeaders {
				if hdr == hh || strings.Contains(hdr, hh) {
					score += 18
				}
			}
		}
		if score > bestScore {
			bestScore = score
			best = spec
		}
	}
	if bestScore == 0 {
		return bulkEntitySpec{}, false
	}
	return best, true
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func isBulkUploadIntent(q string, importRowCount int) bool {
	if importRowCount > 0 {
		return true
	}
	s := strings.ToLower(q)
	hasVerb := containsAny(s, "import", "bulk upload", "bulk import", "upload file", "upload csv", "upload excel", "validate file", "spreadsheet")
	hasTarget := containsAny(s, "price list", "pricelist", "product", "lead", "customer", "user", "employee", "role", "division", "stage", "rate", "holiday", "leave type", "csv", "excel", "xlsx")
	return hasVerb && hasTarget
}

func (h *Handler) answerBulkUpload(r *http.Request, p services.Principal, access workspaceAccess, actx actionContext) (string, map[string]any, error) {
	spec, matched := inferBulkEntity(actx.question, actx.importHeaders)
	if !matched {
		if actx.importRowCount > 0 {
			spec = bulkSpecs[0] // default legacy price-list rows when only rows arrive without recognizable headers
			matched = true
		}
	}

	allowedEntities := make([]string, 0, len(bulkSpecs))
	for _, s := range bulkSpecs {
		if h.canRunBulkSpec(r, p, access, s) {
			allowedEntities = append(allowedEntities, s.Title)
		}
	}

	if !matched {
		if len(allowedEntities) == 0 {
			return "", nil, services.Forbidden("bulk upload is not enabled for your role or workspace")
		}
		sort.Strings(allowedEntities)
		return fmt.Sprintf("Attach a `.csv`, `.xlsx`, `.xls`, or `.json` file and name the target module. Your role can bulk-import: %s. I will inspect columns, validate mandatory fields/duplicates, show a preview with any errors, and import only verified rows on your confirmation.", strings.Join(allowedEntities, ", ")), map[string]any{
			"type":               "bulk_import",
			"title":              "Validate & Upload Data File",
			"supported_entities": allowedEntities,
		}, nil
	}

	if !h.canRunBulkSpec(r, p, access, spec) {
		return "", nil, services.Forbidden(fmt.Sprintf("you do not have permission to bulk-import %s", spec.Title))
	}

	if actx.importRowCount == 0 {
		return fmt.Sprintf("Ready to validate and bulk-import **%s**. Upload your `.csv`, `.xlsx`, `.xls`, or `.json` file below — I will auto-map columns, validate mandatory fields & data formats, highlight any row errors, and let you download or confirm clean rows.", spec.Title), map[string]any{
			"type":               "bulk_import",
			"entity":             spec.Entity,
			"title":              "Bulk Upload: " + spec.Title,
			"endpoint":           spec.Endpoint,
			"open_href":          spec.Href,
			"supported_entities": allowedEntities,
		}, nil
	}

	return fmt.Sprintf("Analyzed **%d** row(s) for **%s**. Review the schema mapping and validation results in the preview card below before confirming upload.", actx.importRowCount, spec.Title), map[string]any{
		"type":      "bulk_import",
		"entity":    spec.Entity,
		"title":     fmt.Sprintf("Validate & Import %d %s row(s)", actx.importRowCount, spec.Title),
		"endpoint":  spec.Endpoint,
		"open_href": spec.Href,
		"row_count": actx.importRowCount,
		"headers":   actx.importHeaders,
	}, nil
}

// matchActionIntent classifies end-to-end transactional or workflow prompts that
// map to AI forms, direct executions, or navigation actions.
func matchActionIntent(q string) string {
	s := strings.ToLower(strings.TrimSpace(q))
	switch {
	case containsAny(s, "announcement", "announce", "broadcast", "circular") &&
		(containsAny(s, "add", "create", "post", "publish", "share", "send", "put up", "make", "draft", "write") || strings.Contains(s, ":")):
		return "create_announcement"
	case containsAny(s, "create post", "create a post", "add post", "add a post", "new post", "publish post", "share post", "post:"):
		return "create_announcement"
	case containsAny(s, "my ticket", "my request", "my open ticket", "show my ticket", "list my ticket", "view my ticket", "track my ticket"):
		return "my_tickets"
	case containsAny(s, "ticket", "request", "issue") &&
		(containsAny(s, "raise", "create", "log", "file", "open", "submit", "report", "need") || strings.Contains(s, "ticket:") || strings.Contains(s, "request:")):
		return "create_ticket"
	case (containsAny(s, "create", "add", "set", "new") && containsAny(s, "goal", "kra", "appraisal goal")):
		return "create_goal"
	case (containsAny(s, "create", "add", "new", "capture", "register", "log") && containsAny(s, "lead", "prospect")):
		return "create_lead"
	case (containsAny(s, "create", "add", "new", "open") && containsAny(s, "opportunity", " deal", "deal:")):
		return "create_opportunity"
	case (containsAny(s, "create", "add", "new", "onboard") && containsAny(s, "customer", "client company")):
		return "create_customer"
	case containsAny(s, "check in", "check-in", "punch in", "mark attendance", "start work"):
		return "check_in"
	case (containsAny(s, "apply", "request", "book", "want", "need", "raise", "file") && strings.Contains(s, "leave")) || containsAny(s, "apply for leave", "leave application"):
		return "apply_leave"
	case (containsAny(s, "log", "add", "record", "submit") && containsAny(s, "timesheet", "hours", "work log")):
		return "log_timesheet"
	case (containsAny(s, "create", "add", "plan", "new", "book") && containsAny(s, "trip", "travel")):
		return "create_trip"
	case (containsAny(s, "create", "add", "invite", "onboard", "new") && containsAny(s, "user", "employee", "staff")):
		return "create_user"
	case (containsAny(s, "create", "add", "new") && strings.Contains(s, "role")):
		return "create_role"
	default:
		return ""
	}
}

var companyExtractRe = regexp.MustCompile(`(?i)(?:lead|prospect|customer|opportunity|deal|trip|goal)(?:\s+(?:for|named|called|:))?\s+([A-Za-z0-9][A-Za-z0-9\s&.,-]{1,60})`)

func extractEntityName(q string) string {
	s := strings.TrimSpace(q)
	if idx := strings.Index(s, ":"); idx >= 0 && idx < len(s)-1 {
		return strings.TrimSpace(s[idx+1:])
	}
	if m := companyExtractRe.FindStringSubmatch(s); len(m) > 1 {
		candidate := strings.TrimSpace(m[1])
		for _, stop := range []string{" with ", " in ", " worth ", " value "} {
			if i := strings.Index(strings.ToLower(candidate), stop); i > 0 {
				candidate = strings.TrimSpace(candidate[:i])
			}
		}
		if candidate != "" && !strings.EqualFold(candidate, "a") && !strings.EqualFold(candidate, "new") {
			return candidate
		}
	}
	return ""
}

// answerAction validates RBAC for the requested CRUD/workflow action and returns
// a user-facing prompt plus structured form/execute metadata.
func (h *Handler) answerAction(r *http.Request, intent string, p services.Principal, access workspaceAccess, actx actionContext) (string, map[string]any, error) {
	switch intent {
	case "create_announcement":
		if !access.allowed(p, "", "announcements") {
			return "", nil, services.Forbidden("announcements are not enabled for your role or workspace")
		}
		draft := h.buildAnnouncementDraft(r, actx)
		if draft.Message == "" {
			return "Tell me what you'd like to announce, for example: “Add announcement: Welcome everyone to SA Portal!”", nil, nil
		}
		payload := map[string]any{"type": draft.Type, "title": draft.Title, "message": draft.Message}
		if actx.imageKey != "" {
			payload["image_file_key"] = actx.imageKey
		}
		return draft.Reply, map[string]any{
			"type":            "execute",
			"preview_kind":    "announcement",
			"title":           draft.Title,
			"summary":         draft.Message,
			"endpoint":        "/api/v1/announcements",
			"method":          "POST",
			"payload":         payload,
			"confirm_label":   "Post announcement",
			"success_message": "Announcement posted to the feed.",
		}, nil

	case "create_lead":
		if !access.allowed(p, "sales", "leads") {
			return "", nil, services.Forbidden("leads are not enabled for your role or workspace")
		}
		name := extractEntityName(actx.question)
		return "Select a company from Customer Master (or enter a new prospect company name) and submit to register the lead in CRM.", map[string]any{
			"type":            "form",
			"title":           "Create Sales Lead",
			"endpoint":        "/api/v1/leads",
			"method":          "POST",
			"success_message": "Lead created in CRM.",
			"fields": []map[string]any{
				{"name": "customer_org_id", "label": "Customer Master", "type": "select", "options_endpoint": "/api/v1/organizations?kind=customer", "option_label": "name", "option_value": "id"},
				{"name": "company_name", "label": "Or new prospect company", "type": "text", "value": name},
				{"name": "contact_name", "label": "Contact person", "type": "text"},
				{"name": "email", "label": "Email", "type": "text"},
				{"name": "phone", "label": "Phone", "type": "text"},
				{"name": "source", "label": "Lead source", "type": "text", "value": "direct"},
				{"name": "rating", "label": "Rating", "type": "select", "required": true, "value": "warm", "options": []map[string]string{
					{"value": "warm", "label": "Warm"},
					{"value": "hot", "label": "Hot"},
					{"value": "cold", "label": "Cold"},
				}},
				{"name": "estimated_value", "label": "Estimated value (₹)", "type": "number"},
				{"name": "notes", "label": "Notes", "type": "textarea"},
			},
		}, nil

	case "create_opportunity":
		if !access.allowed(p, "sales", "opportunities") {
			return "", nil, services.Forbidden("opportunities are not enabled for your role or workspace")
		}
		name := extractEntityName(actx.question)
		return "Fill out the opportunity form below. Once submitted, it enters your scoped pipeline immediately.", map[string]any{
			"type":            "form",
			"title":           "Create Opportunity",
			"endpoint":        "/api/v1/projects",
			"method":          "POST",
			"success_message": "Opportunity created in the pipeline.",
			"fields": []map[string]any{
				{"name": "name", "label": "Opportunity name", "type": "text", "required": true, "value": name},
				{"name": "customer_org_id", "label": "Customer", "type": "select", "required": true, "options_endpoint": "/api/v1/organizations?kind=customer", "option_label": "name", "option_value": "id"},
				{"name": "stage_id", "label": "Initial stage", "type": "select", "options_endpoint": "/api/v1/stage-master", "option_label": "name", "option_value": "id"},
				{"name": "target_value", "label": "Target value (₹)", "type": "number"},
				{"name": "tentative_close_date", "label": "Expected close date", "type": "date"},
				{"name": "description", "label": "Scope / Notes", "type": "textarea"},
			},
		}, nil

	case "create_customer":
		canCreateCust := roleInList(p.Role, services.RoleHRAdmin, services.RoleMD, services.RoleManager, services.RoleLead) ||
			h.hasPermission(r, p, "internal_divisions.create")
		if !access.allowed(p, "sales", "organizations") || !canCreateCust {
			return "", nil, services.Forbidden("creating customers requires a sales management role or Customer Master access")
		}
		name := extractEntityName(actx.question)
		return "Fill in the customer organization details below to add a new CRM account.", map[string]any{
			"type":            "form",
			"title":           "Create Customer Organization",
			"endpoint":        "/api/v1/organizations",
			"method":          "POST",
			"success_message": "Customer organization created.",
			"fields": []map[string]any{
				{"name": "kind", "label": "Kind", "type": "hidden", "value": "customer"},
				{"name": "name", "label": "Customer name", "type": "text", "required": true, "value": name},
				{"name": "industry", "label": "Industry", "type": "text"},
				{"name": "gstin", "label": "GSTIN / Tax ID", "type": "text"},
				{"name": "city", "label": "City", "type": "text"},
				{"name": "billing_address", "label": "Billing address", "type": "textarea"},
			},
		}, nil

	case "check_in":
		if !access.allowed(p, "attendance", "attendance") {
			return "", nil, services.Forbidden("attendance is not enabled for your role or workspace")
		}
		mode := "office"
		desc := ""
		qLow := strings.ToLower(actx.question)
		switch {
		case strings.Contains(qLow, "wfh") || strings.Contains(qLow, "home"):
			mode = "wfh"
			desc = "Work from home check-in via AI Assistant"
		case strings.Contains(qLow, "site"):
			mode = "site_visit"
			desc = "Client site visit check-in via AI Assistant"
		case strings.Contains(qLow, "duty") || strings.Contains(qLow, "od"):
			mode = "od"
			desc = "On-duty check-in via AI Assistant"
		}
		return "Choose your work mode below and submit to check in for today.", map[string]any{
			"type":            "form",
			"title":           "Daily Attendance Check-In",
			"endpoint":        "/api/v1/daily-logs/check-in",
			"method":          "POST",
			"success_message": "Checked in successfully.",
			"fields": []map[string]any{
				{"name": "work_mode", "label": "Work mode", "type": "select", "required": true, "value": mode, "options": []map[string]string{
					{"value": "office", "label": "Office"},
					{"value": "wfh", "label": "Work From Home (WFH)"},
					{"value": "site_visit", "label": "Site Visit"},
					{"value": "od", "label": "On Duty (OD)"},
				}},
				{"name": "description", "label": "Work plan / remarks (required for WFH/Site/OD)", "type": "textarea", "value": desc},
			},
		}, nil

	case "apply_leave":
		if !access.allowed(p, "leaves", "leaves") {
			return "", nil, services.Forbidden("leaves are not enabled for your role or workspace")
		}
		return "Fill out the dates and leave type below to submit your leave request.", map[string]any{
			"type":            "form",
			"title":           "Apply for Leave",
			"endpoint":        "/api/v1/leaves/requests",
			"method":          "POST",
			"success_message": "Leave request submitted for approval.",
			"fields": []map[string]any{
				{"name": "leave_type_id", "label": "Leave type", "type": "select", "options_endpoint": "/api/v1/leaves/types", "option_label": "name", "option_value": "id", "required": true},
				{"name": "from_day", "label": "From date", "type": "date", "required": true},
				{"name": "to_day", "label": "To date", "type": "date", "required": true},
				{"name": "session", "label": "Session", "type": "select", "required": true, "value": "full", "options": []map[string]string{
					{"value": "full", "label": "Full day"},
					{"value": "first_half", "label": "First half"},
					{"value": "second_half", "label": "Second half"},
				}},
				{"name": "reason", "label": "Reason", "type": "textarea"},
			},
		}, nil

	case "log_timesheet":
		if !access.allowed(p, "timesheets", "timesheets") {
			return "", nil, services.Forbidden("timesheets are not enabled for your role or workspace")
		}
		return "Log your project work hours below to save a timesheet entry.", map[string]any{
			"type":            "form",
			"title":           "Log Timesheet Hours",
			"endpoint":        "/api/v1/timesheets",
			"method":          "POST",
			"success_message": "Timesheet hours logged.",
			"fields": []map[string]any{
				{"name": "project_id", "label": "Opportunity / Project", "type": "select", "options_endpoint": "/api/v1/projects", "option_label": "name", "option_value": "id"},
				{"name": "work_date", "label": "Work date", "type": "date", "required": true},
				{"name": "hours", "label": "Hours worked", "type": "number", "required": true, "value": "8"},
				{"name": "description", "label": "Task summary", "type": "textarea", "required": true},
			},
		}, nil

	case "create_trip":
		if !access.allowed(p, "claims", "trips") {
			return "", nil, services.Forbidden("travel & trips are not enabled for your role or workspace")
		}
		title := extractEntityName(actx.question)
		return "Fill out the travel trip dates and destination below.", map[string]any{
			"type":            "form",
			"title":           "Plan Travel Trip",
			"endpoint":        "/api/v1/trips",
			"method":          "POST",
			"success_message": "Travel trip created.",
			"fields": []map[string]any{
				{"name": "title", "label": "Trip title", "type": "text", "required": true, "value": title},
				{"name": "destination", "label": "Destination city", "type": "text", "required": true},
				{"name": "start_date", "label": "Start date", "type": "date", "required": true},
				{"name": "end_date", "label": "End date", "type": "date", "required": true},
			},
		}, nil

	case "create_goal":
		if !access.allowed(p, "", "goals") {
			return "", nil, services.Forbidden("goals are not enabled for your role or workspace")
		}
		title := extractEntityName(actx.question)
		return "Define your KRA goal below. Your account ID is automatically attached for self-goal creation.", map[string]any{
			"type":            "form",
			"title":           "Create KRA Goal",
			"endpoint":        "/api/v1/goals",
			"method":          "POST",
			"success_message": "Goal created.",
			"fields": []map[string]any{
				{"name": "user_id", "label": "Owner", "type": "auto_user_id", "required": true},
				{"name": "fy_year", "label": "Financial year", "type": "text", "required": true, "value": "2026-27"},
				{"name": "title", "label": "Goal title", "type": "text", "required": true, "value": title},
				{"name": "category", "label": "Category", "type": "select", "required": true, "value": "performance", "options": []map[string]string{
					{"value": "performance", "label": "Performance"},
					{"value": "development", "label": "Development"},
					{"value": "reward", "label": "Reward"},
					{"value": "appraisal", "label": "Appraisal"},
				}},
				{"name": "weightage_pct", "label": "Weightage (%)", "type": "number", "required": true, "value": "25"},
				{"name": "description", "label": "Success criteria", "type": "textarea"},
			},
		}, nil

	case "create_user":
		if !access.allowed(p, "", "users") || !h.hasPermission(r, p, "users.create") {
			return "", nil, services.Forbidden("creating users requires users.create permission")
		}
		return "Complete the user details below to create a new staff account.", map[string]any{
			"type":            "form",
			"title":           "Create User Account",
			"endpoint":        "/api/v1/users",
			"method":          "POST",
			"success_message": "User account created.",
			"fields": []map[string]any{
				{"name": "name", "label": "Full name", "type": "text", "required": true},
				{"name": "email", "label": "Work email", "type": "text", "required": true},
				{"name": "employee_code", "label": "Employee code", "type": "text", "required": true},
				{"name": "password", "label": "Temporary password", "type": "text", "required": true, "value": "ChangeMe123!"},
				{"name": "role_id", "label": "Role", "type": "select", "required": true, "options_endpoint": "/api/v1/roles", "option_label": "name", "option_value": "id"},
				{"name": "manager_id", "label": "Reporting manager", "type": "select", "options_endpoint": "/api/v1/users/options", "option_label": "name", "option_value": "id"},
			},
		}, nil

	case "create_role":
		if !access.allowed(p, "", "roles") || !h.hasPermission(r, p, "roles.create") {
			return "", nil, services.Forbidden("creating roles requires roles.create permission")
		}
		name := extractEntityName(actx.question)
		return "Define the role below, then fine-tune its menu and permission matrix in Administration > Roles & Access.", map[string]any{
			"type":            "form",
			"title":           "Create Role",
			"endpoint":        "/api/v1/roles",
			"method":          "POST",
			"success_message": "Role created.",
			"fields": []map[string]any{
				{"name": "name", "label": "Role name", "type": "text", "required": true, "value": name},
				{"name": "description", "label": "Description", "type": "textarea"},
			},
		}, nil

	case "create_ticket":
		if !access.allowed(p, "", "requests") {
			return "", nil, services.Forbidden("requests are not enabled for your role or workspace")
		}
		subject := extractTicketSubject(actx.question)
		if subject == "" {
			return "Tell me what you need and I will prefill the request form — e.g. “Raise a ticket: VPN access needed for new laptop.”", nil, nil
		}
		return "Pick the request type below (the subject is already filled in) and submit.", map[string]any{
			"type":            "form",
			"title":           "Raise a Request",
			"endpoint":        "/api/v1/tickets",
			"method":          "POST",
			"success_message": "Request raised — it is now in the approval chain.",
			"fields": []map[string]any{
				{"name": "request_type_id", "label": "Request type", "type": "select", "options_endpoint": "/api/v1/request-types", "option_label": "name", "option_value": "id", "required": true},
				{"name": "subject", "label": "Subject", "type": "text", "required": true, "value": subject},
				{"name": "description", "label": "Details", "type": "textarea"},
			},
		}, nil

	case "my_tickets":
		if !access.allowed(p, "", "requests") {
			return "", nil, services.Forbidden("requests are not enabled for your role or workspace")
		}
		var rows []struct {
			Code    string
			Subject string
			Status  string
		}
		qRows, qErr := h.DB.Query(r.Context(), `
			SELECT t.code, t.subject, t.status
			FROM tickets t
			WHERE t.requester_id = $1 AND t.org_id = $2
			ORDER BY t.created_at DESC
			LIMIT 8`, p.UserID, p.OrgID)
		if qErr != nil {
			return "", nil, qErr
		}
		defer qRows.Close()
		for qRows.Next() {
			var row struct {
				Code    string
				Subject string
				Status  string
			}
			if err := qRows.Scan(&row.Code, &row.Subject, &row.Status); err != nil {
				return "", nil, err
			}
			rows = append(rows, row)
		}
		if err := qRows.Err(); err != nil {
			return "", nil, err
		}
		openCount := 0
		for _, r := range rows {
			if r.Status == "open" || r.Status == "in_progress" {
				openCount++
			}
		}
		var out string
		if len(rows) == 0 {
			out = "You haven't raised any requests yet."
		} else {
			out = fmt.Sprintf("You have %d open %s (most recent %d):", openCount, plural(openCount, "request", "requests"), len(rows))
			for _, r := range rows {
				out += fmt.Sprintf("\n• %s — %s (%s)", r.Code, r.Subject, r.Status)
			}
		}
		return out, map[string]any{"type": "open", "label": "Open my requests", "href": "/requests"}, nil
	}
	return "", nil, nil
}
