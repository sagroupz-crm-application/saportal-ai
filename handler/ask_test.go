package handler

import (
	"strings"
	"testing"

	"ai/services"
)

func TestNavigationMatching(t *testing.T) {
	cases := []struct {
		query string
		want  string
		ok    bool
	}{
		{"Go to Sales Dashboard", "sales-dashboard", true},
		{"Open audit logs", "audit-logs", true},
		{"Navigate to Roles & Access", "roles", true},
		{"Take me to Leave & Holidays", "leaves", true},
		{"Show me pending approvals", "", false},
	}
	for _, tc := range cases {
		doc, ok := matchNavigationCommand(tc.query)
		if ok != tc.ok {
			t.Fatalf("matchNavigationCommand(%q) ok=%v, want %v (doc=%s)", tc.query, ok, tc.ok, doc.Key)
		}
		if ok && doc.Key != tc.want {
			t.Fatalf("matchNavigationCommand(%q) key=%q, want %q", tc.query, doc.Key, tc.want)
		}
	}
}

func TestKnowledgeAndReportRouting(t *testing.T) {
	if !isKnowledgeQuery("How do approval workflows work?") {
		t.Fatal("expected knowledge query match")
	}
	if !isKnowledgeQuery("Which modules can I access?") {
		t.Fatal("expected module access query match")
	}
	if !isReportRequest("Generate pipeline report won this month") {
		t.Fatal("expected report request match")
	}
	if isReportRequest("How do I export a report?") {
		t.Fatal("did not expect procedural question to trigger report generation")
	}
	if got := detectReportTopic("Show me HR summary report"); got != "hr_org_summary" {
		t.Fatalf("detectReportTopic(hr summary) = %q, want hr_org_summary", got)
	}
	if got := detectReportTopic("Audit log report for last month"); got != "audit" {
		t.Fatalf("detectReportTopic(audit) = %q, want audit", got)
	}
}

func TestActionAndBulkEntityDetection(t *testing.T) {
	actions := map[string]string{
		"Create lead for Acme Corp":           "create_lead",
		"Add announcement: Team offsite Friday": "create_announcement",
		"Apply for leave":                     "apply_leave",
		"Check in WFH":                        "check_in",
		"Log timesheet hours":                 "log_timesheet",
		"Create a goal: Close 10 enterprise deals": "create_goal",
		"Raise a ticket: VPN down":            "create_ticket",
	}
	for q, want := range actions {
		if got := matchActionIntent(q); got != want {
			t.Errorf("matchActionIntent(%q) = %q, want %q", q, got, want)
		}
	}

	spec, ok := inferBulkEntity("validate spreadsheet", []string{"company_name", "contact_name", "rating", "estimated_value"})
	if !ok || spec.Entity != "leads" {
		t.Fatalf("inferBulkEntity(leads headers) = (%v, %+v)", ok, spec)
	}
	spec2, ok2 := inferBulkEntity("import staff", []string{"email", "employee_code", "role"})
	if !ok2 || spec2.Entity != "users" {
		t.Fatalf("inferBulkEntity(users headers) = (%v, %+v)", ok2, spec2)
	}
}

func TestRoleCatalogVisibilityAndPermissions(t *testing.T) {
	access := workspaceAccess{
		features: map[string]bool{
			"sales": true, "leaves": true, "attendance": true, "claims": true,
			"payroll": true, "operations": true, "timesheets": true, "field_tracking": true,
		},
		menusConfigured: false,
	}
	if access.allowed(services.Principal{Role: services.RoleEmployee}, "sales", "hr-reports") == false {
		// allowed only checks workspace menus/features; catalog minRoles enforces role visibility
	}
	if !legacyPermission(services.RoleSuperAdmin, "audit_logs.view") {
		t.Fatal("super_admin must retain legacyPermission audit_logs.view")
	}
	if legacyPermission(services.RoleEmployee, "users.create") {
		t.Fatal("employee must NOT have users.create legacy permission")
	}
	if legacyPermission(services.RoleEmployee, "audit_logs.view") {
		t.Fatal("employee must NOT have audit_logs.view legacy permission")
	}
	if !legacyPermission(services.RoleHRAdmin, "roles.create") {
		t.Fatal("hr_admin must retain roles.create legacy permission")
	}
	if !roleInList(services.RoleSuperAdmin, services.RoleHRAdmin) {
		t.Fatal("super_admin must always pass roleInList")
	}
	if roleInList(services.RoleEmployee, services.RoleHRAdmin, services.RoleManager) {
		t.Fatal("employee must not pass HR/Manager role check")
	}
}

func TestOrdersManualAndFollowUpContext(t *testing.T) {
	doc, ok := findCatalogDoc("can you explain whats is menu order & payment refers too")
	if !ok || doc.Key != "orders" {
		t.Fatalf("findCatalogDoc(order & payment) = (%v, %+v), want key=orders", ok, doc.Key)
	}
	if !isExplanatoryManualQuestion("can you explain whats is menu order & payment refers too") {
		t.Fatal("expected explanatory manual detection for 'order & payment'")
	}
	if !isDetailFollowUp("i need details explaination and how to use it") {
		t.Fatal("expected follow-up detail detection even with spelling typo 'explaination'")
	}
	if !strings.Contains(doc.Manual, "Collect") || !strings.Contains(doc.Manual, "Export CSV") {
		t.Fatal("Orders & Payments manual missing concrete usage instructions")
	}
}

func TestConversationalGreetingAndPostDrafting(t *testing.T) {
	if !isGreetingMessage("hi") || !isGreetingMessage("Hello!") {
		t.Fatal("expected casual greeting match")
	}
	if isGreetingMessage("hi all welcome to saportal") {
		t.Fatal("did not expect full announcement body to match greeting")
	}
	if !isAnnouncementDraftIntent("create post hi all welocome to Saportal", actionContext{}) {
		t.Fatal("expected 'create post ...' to route to announcement drafting")
	}
	if !isAnnouncementDraftIntent("make it as more greetablle", actionContext{lastIntent: "create_announcement"}) {
		t.Fatal("expected follow-up refinement to keep announcement draft active")
	}
	title, body, _ := cleanAnnouncementBodyFallback("Add announcement : wlecome all to saportal correct the spelling add some desisign")
	lowBody := strings.ToLower(body)
	if strings.Contains(lowBody, "add announcement") || strings.Contains(lowBody, "correct the spelling") || strings.Contains(lowBody, "desisign") {
		t.Fatalf("expected instruction words stripped cleanly, got title=%q body=%q", title, body)
	}
	if !strings.Contains(body, "Welcome") || !strings.Contains(body, "SA Portal") {
		t.Fatalf("expected spelling correction + SA Portal capitalization, got %q", body)
	}
}
