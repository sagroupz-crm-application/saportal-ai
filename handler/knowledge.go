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
	Manual      string
}

var portalCatalog = []portalModuleDoc{
	// Workspace
	{
		Key: "dashboard", Label: "Overview", Group: "Workspace", Href: "/dashboard",
		Aliases: []string{"overview", "home", "command center"},
		Summary: "Daily command center showing live CRM pipeline pulse, AI action brief, goals attainment, pending approval SLA, and recent team announcements.",
		Workflow: "Use Overview to monitor KPIs or switch to My Dashboards / Customize to build custom charts.",
		ConfigWhere: "Workspace > Overview",
		Manual: "**Purpose:** Your daily operational command center combining CRM revenue pulse, AI priority brief, goal progress, pending approval counts, and recent team announcements.\n\n**Key Features & Sections:**\n1. **My Action Brief (AI):** Highlights overdue items, upcoming meetings, and priority follow-ups in your access scope.\n2. **Pipeline & Goals Cards:** Shows Open Pipeline, Closed Won revenue, Active Goals attainment %, and Pending Approvals awaiting your decision.\n3. **View Switcher:** Toggle between **Overview**, **My Dashboards** (personal custom widgets), and **Customize** to arrange KPI/chart cards.\n\n**Role Scoping:** Automatically scopes all KPIs and action counts to your role hierarchy (Self, Team, Hierarchy, or Workspace).",
	},
	{
		Key: "announcements", Label: "Announcements", Group: "Workspace", Feature: "notifications", Href: "/announcements",
		Aliases: []string{"announcement", "celebration", "birthday", "anniversary", "kudos"},
		Summary: "Company-wide feed for birthdays, work anniversaries, appreciations, achievements, and general notices with optional photo attachments.",
		Workflow: "Post directly or ask AI ('Add announcement: ...'); HR/Admins configure automatic birthday/anniversary reminders.",
		Manual: "**Purpose:** Social & official broadcast feed for general notices, appreciations/kudos, achievements, and automatic birthday or work-anniversary celebrations.\n\n**How to Use:**\n1. Filter the feed by category tabs (`All`, `General`, `Appreciation`, `Achievement`, `Birthday`, `Anniversary`).\n2. Click **Post announcement** (or tell AI *\"Add announcement: <message>\"*) to publish with optional uploaded banner/photo.\n3. React or comment on posts across the workspace.",
	},
	{
		Key: "collaboration", Label: "Collaboration", Group: "Workspace", Feature: "field_tracking", Href: "/collaboration",
		Aliases: []string{"spaces", "team spaces", "chat space"},
		Summary: "Shared team workspaces uniting Beat tasks, schedules, checklists, discussions, and attachments.",
		Workflow: "Create or open a space from Collaboration or Beat & Tasks.",
		Manual: "**Purpose:** Shared execution workspaces linking field Beat tasks, team schedules, checklists, comments, and shared files.\n\n**How to Use:**\n1. Open an existing team space or click **+ New space**.\n2. Link Beat tasks or customer accounts into the space.\n3. Assign collaborators, tick off subtasks/checklists, upload documents, and track live activity in one thread.",
	},

	// Sales (CRM)
	{
		Key: "sales-dashboard", Label: "Sales Dashboard", Group: "Sales (CRM)", Feature: "sales", Href: "/sales-dashboard",
		Aliases: []string{"sales analytics", "revenue dashboard", "funnel dashboard"},
		Summary: "Salesforce-style analytics with Open Pipeline, Weighted Forecast, Closed Won, Win Rate, cumulative charts, and click-to-drill popups.",
		Workflow: "Scoped automatically: Field Staff see own deals, Leads see team, Managers see 2-level hierarchy, MD/Admin see org subtree.",
		Manual: "**Purpose:** Interactive Salesforce-style executive CRM analytics.\n\n**Key Visualizations & Drill-Down:**\n1. **Top KPI Strip:** Open Pipeline, Weighted Forecast (target × stage %), Closed Won, and Win Rate %.\n2. **Cumulative Charts:** Click any bar, stage slice, or cumulative data point across Stage Funnel, Outcome Mix, and Rep Leaderboard to open a **drill-down popup** listing the underlying opportunities.\n3. **Filters:** Slice by Timeframe (`All Time`, `This Quarter`, `This Month`, `Custom`), Salesperson / Lead / Manager scope (within your role limits), and Segment/Vertical.",
	},
	{
		Key: "leads", Label: "Leads", Group: "Sales (CRM)", Feature: "sales", Href: "/leads",
		Aliases: []string{"lead", "prospect", "prospects"},
		Summary: "Capture, qualify, score, track follow-ups, and log activities on prospects before converting them into Customer + Opportunity.",
		Workflow: "New -> Contacted -> Qualified -> Convert to Customer & Opportunity. Leads & field staff see only their own/created leads; Managers+ see team/org leads.",
		ConfigWhere: "Administration > Custom Fields (lead extensions)",
		Manual: "**Purpose:** Manage inbound and outbound prospects prior to formal deal creation.\n\n**Step-by-Step Operations Manual:**\n1. **Capture Lead:** Click **+ New lead** (or ask AI *\"Create lead for <Company>\"* or bulk-upload CSV/Excel). Enter Company Name (mandatory), Contact, Email/Phone, Source, Rating (`cold`/`warm`/`hot`), and Estimated Value.\n2. **Log Activities & Qualify:** Open any lead → record Calls, Notes, Meetings, Emails, or Next Follow-Up dates; move Status (`new` → `contacted` → `qualified` or `unqualified`).\n3. **Convert Lead:** Click **Convert** on a qualified lead to automatically create a **Customer Organization** and linked **Opportunity** in one step without re-entering data.",
	},
	{
		Key: "organizations", Label: "Customers", Group: "Sales (CRM)", Feature: "sales", Href: "/organizations",
		Aliases: []string{"customer", "customers", "accounts master", "companies"},
		Summary: "External customer companies with parent-group hierarchies, contacts, billing addresses, and custom fields.",
		Workflow: "Create customers manually, convert from Leads, or bulk-import via AI / Bulk Upload (requires internal_divisions.create).",
		Manual: "**Purpose:** External B2B customer master database supporting multi-branch parent-child company hierarchies and customer locations.\n\n**How to Use:**\n1. Click **+ New customer** (requires `internal_divisions.create`) or use Bulk Upload / Lead Conversion.\n2. Link an optional Parent Customer to group regional branches under one corporate account.\n3. Open any customer to add physical Delivery/Site Locations, Contacts, and Custom Fields.",
	},
	{
		Key: "accounts", Label: "Account 360", Group: "Sales (CRM)", Feature: "sales", Href: "/accounts",
		Aliases: []string{"account 360", "customer 360", "account view"},
		Summary: "Unified customer 360 view combining opportunities, contacts, quotations, orders, and Beat tasks per customer.",
		Workflow: "Select any customer organization to inspect open pipeline, won value, order balances, and tasks.",
		Manual: "**Purpose:** Single-screen Customer 360 view aggregating all commercial and service history for an account.\n\n**What You See:** Active & historical Opportunities, Generated Quotations, Orders & Outstanding Payments, Contacts, Customer Locations, and Scheduled Beat Visits/Tasks.",
	},
	{
		Key: "opportunities", Label: "Opportunities", Group: "Sales (CRM)", Feature: "sales", Href: "/opportunities",
		Aliases: []string{"opportunity", "deals", "pipeline", "quotations", "quotes"},
		Summary: "End-to-end deal lifecycle with stages, contacts, line items, discounts, quotations (PDF), and stage-change approval requests.",
		Workflow: "Create Opportunity -> Add Products & Contacts -> Generate Quotation -> Request Stage Advance -> Close Won/Lost.",
		ConfigWhere: "Administration > Opportunity Stages & Quotation Templates",
		Manual: "**Purpose:** Track qualified B2B deals from discovery through quotation, approval, and Won/Lost closure.\n\n**Step-by-Step Operations Manual:**\n1. **Create Deal:** Click **+ New opportunity** → pick Customer, Initial Stage, Expected Close Date, and Target Value (auto-updates if you add product line items).\n2. **Line Items & Contacts:** Inside Opportunity Details, attach contacts and select **Product Master** items (Qty × Unit Price).\n3. **Generate Quotation (PDF):** Pick a Quotation Template, apply discounts (high discounts route automatically through Approval Workflows), and download/share the immutable PDF quote.\n4. **Advance Stage:** Use **Request Stage Change** — Lead/Manager approves governed stage transitions until Closed Won or Closed Lost.",
	},
	{
		Key: "products", Label: "Product Master", Group: "Sales (CRM)", Feature: "sales", Href: "/products",
		Aliases: []string{"product", "catalog", "price list", "items", "sku"},
		Summary: "4-level hierarchy (Segment -> Vertical -> Brand -> Item) with SKU codes, pricing, stock, and bulk Excel/CSV import.",
		Workflow: "Managers/Leads/Admins can maintain products or attach an Excel price list in AI Assistant to bulk-update SKUs.",
		Manual: "**Purpose:** 4-tier commercial catalog hierarchy (`Segment` → `Vertical` → `Brand` → `Item SKU`) driving Opportunity line items, Sales Targets, Quotations, and Orders.\n\n**How to Use:**\n1. Browse or add Segment/Vertical/Brand nodes on the catalog tree.\n2. Add individual SKUs with Vendor Price, MRP, Selling Price, Unit (UOM), and Stock Qty.\n3. **Bulk Update:** Upload a `.xlsx`/`.csv` price sheet directly on Product Master or via AI Assistant — existing item codes update prices automatically, new SKUs are created.",
	},
	{
		Key: "sales-targets", Label: "Sales Targets", Group: "Sales (CRM)", Feature: "sales", Href: "/sales-targets",
		Aliases: []string{"target", "targets", "quota", "quotas"},
		Summary: "Annual revenue quotas mapped to salespeople, segments, verticals, and brands with custom 12-month splits and cumulative attainment charts.",
		Workflow: "Managers/Leads/MD/HR set annual quotas and monthly splits; attainment updates automatically from Closed Won opportunities.",
		Manual: "**Purpose:** Plan and track revenue quotas by salesperson and product dimension across the financial year.\n\n**How to Use:**\n1. Managers / Leads / MD / HR click **+ New Target** → assign a Salesperson, Title, Period, Annual Target Amount, and optional Segment/Vertical/Brand.\n2. Click **Edit split** / **Custom (%)** to customize the 12-month weightage distribution.\n3. View live **Target vs Closed Won** attainment bars and cumulative variance charts scoped strictly to your hierarchy.",
	},

	// Operations
	{
		Key: "orders", Label: "Orders & Payments", Group: "Operations", Feature: "operations", Href: "/orders",
		Aliases: []string{"order", "orders", "order & payment", "order and payment", "orders & payments", "orders and payments", "sales order", "payments", "collections", "receivables"},
		Summary: "Field-ready sales order capture with product price snapshots, multi-stage fulfillment tracking, partial/full payment collection, and auditable collection history.",
		Workflow: "Create Order (+ Product/Custom Line Items) -> Advance Fulfillment Status (draft -> confirmed -> dispatched -> completed) -> Collect & Track Payments.",
		Manual: "**What Orders & Payments Does:**\nManages the post-sale commercial execution loop — capturing confirmed customer orders with locked line-item pricing, tracking fulfillment status, recording installment/full payments, and monitoring outstanding receivables.\n\n**Screen Layout & KPI Strip:**\n• **Top Cards:** Displays **Orders in view**, **Order value**, **Collected**, and **Outstanding** (`Order value − Collected`).\n• **Filters & Export:** Search by order number or customer, filter by fulfillment status (`draft`, `confirmed`, `dispatched`, `completed`, `cancelled`), or click **Export CSV**.\n\n**Step-by-Step Usage Manual:**\n1. **Create a Sales Order (`+ New order`):**\n   • Pick an optional **Customer organization** and **Order owner** (Managers+ can assign another rep).\n   • Add **Items** from Level-4 Product Master (product name, SKU, and unit price snapshot at order creation) or add custom line items (`Quantity > 0`, `Unit price >= 0`).\n   • Enter **Discount**, **Tax**, **Notes**, and **Custom Fields**. Total calculates as `max(0, Subtotal − Discount + Tax)` with idempotency protection against duplicate submits.\n2. **Manage Fulfillment Status (`Details` → `Update order status`):**\n   • Authorized managers advance orders across `draft` → `confirmed` → `dispatched` → `completed` (or `cancelled`).\n3. **Collect & Track Payments (`Collect` button or `Details` → `Collect payment`):**\n   • Opens the collection drawer showing the **Outstanding balance** (`Total − Paid`), pre-filled up to the remaining due.\n   • Choose Payment **Method** (`Cash`, `Bank transfer`, `UPI`, `Card`, `Cheque`, `Other`), add transaction/cheque **Reference**, and **Collection notes**.\n   • Each collection updates the **Collection badge** (`unpaid` / `partial` / `paid`) and appends an immutable entry under **Payment history** with date, collector, and reference.\n\n**Role Permissions:**\n• `employee` & `marketing_user`: Can create orders and collect payments within scope; cannot alter fulfillment statuses.\n• `lead`, `manager`, `hr_admin`, `md`, `super_admin`: Full order management, owner assignment, and fulfillment status updates.",
	},
	{
		Key: "service-orders", Label: "Service Dispatch", Group: "Operations", Feature: "operations", Href: "/service-orders",
		Aliases: []string{"service dispatch", "service order", "technicians", "dispatch"},
		Summary: "Schedule field service jobs, match technician skills, and track completion.",
		Workflow: "Managers/Leads create & assign service orders; technicians update completion status.",
		Manual: "**Purpose:** Coordinate field installation, maintenance, and warranty service tickets with skill-matched technician dispatch.\n\n**Step-by-Step Operations Manual:**\n1. **Create Service Job:** Pick Customer, Location/Order reference, Required Skills, Scheduled Date, and Priority.\n2. **Dispatch Technician:** Eligible technicians with matching skills highlight automatically; assign one to dispatch.\n3. **Field Completion:** Assigned technicians update job status (`scheduled` → `in_progress` → `completed`), log resolution notes, and capture customer sign-off.",
	},

	// Finance (HRA)
	{
		Key: "trips", Label: "Travel & Bills", Group: "Finance (HRA)", Feature: "claims", Href: "/trips",
		Aliases: []string{"trip", "trips", "travel", "bills", "outstation"},
		Summary: "Manage outstation travel trips and itemized flight, train, hotel, food, and toll bills.",
		Workflow: "Create Trip -> Add Bills/Receipts -> Submit for Approval.",
		Manual: "**Purpose:** Log outstation business trips and itemized travel bills (Air/Train/Hotel/Meals/Local Conveyance) with receipt uploads before converting into Expense Claims.\n\n**How to Use:**\n1. Click **+ New trip** (or ask AI *\"Plan trip to Mumbai\"*) with Title, Destination, Start Date, and End Date.\n2. Inside the Trip, add **Bills** with category, vendor, date, amount, and receipt image/PDF (AI receipt scanner auto-extracts vendor/amount).\n3. Submit the trip for workflow approval or bundle bills directly into **Expense Claims**.",
	},
	{
		Key: "claims", Label: "Expense Claims", Group: "Finance (HRA)", Feature: "claims", Href: "/claims",
		Aliases: []string{"claim", "claims", "expense", "expenses", "reimbursement"},
		Summary: "Consolidate travel/visit expenses into claims with two-tier approval (Manager Tier-1 -> HR Tier-2) and payment tracking.",
		Workflow: "Generate Claim -> Submit -> Tier-1 Manager Approval -> Tier-2 HR Approval -> Mark Paid.",
		Manual: "**Purpose:** Consolidate employee field-visit mileage and outstation travel bills into auditable reimbursement claims.\n\n**Step-by-Step Operations Manual:**\n1. **Generate Claim:** Click **+ Generate Claim** → select period/unclaimed trips & visits → review calculated total.\n2. **Submit for Approval:** Once submitted, the claim routes to **Tier-1 (Lead/Manager)** and then **Tier-2 (HR/Admin)**.\n3. **Disbursement & Tracking:** HR marks approved claims **Paid** with payout reference; employees track status (`draft` → `submitted` → `tier1_approved` → `tier2_approved` → `paid` / `rejected`).",
	},

	// People (HRA)
	{
		Key: "attendance", Label: "Attendance", Group: "People (HRA)", Feature: "attendance", Href: "/attendance",
		Aliases: []string{"check in", "checkin", "daily log", "wfh", "attendance"},
		Summary: "Daily check-in/check-out across Office (geofenced), WFH, Site Visit, and On Duty with Lead -> HR approval for non-office/regularized entries.",
		Workflow: "Check in -> Check out -> Pending Lead Approval -> HR Approval. Data visibility honors Roles Data Scopes (self/team/all).",
		Manual: "**Purpose:** Record daily attendance work modes and track team presence across office locations and field work.\n\n**How to Use:**\n1. **Check In / Check Out:** Select work mode (`Office`, `WFH`, `Site Visit`, or `On Duty`). Non-office modes require work plan remarks; Office check-in validates office geofence coordinates if configured.\n2. **Approvals:** WFH/Site Visit/OD logs queue for Lead → HR approval.\n3. **Regularization:** Missed days can be regularized from **Leaves & Holidays** → Regularization tab.",
	},
	{
		Key: "leaves", Label: "Leaves & Holidays", Group: "People (HRA)", Feature: "leaves", Href: "/leaves",
		Aliases: []string{"leave", "leaves", "holiday", "holidays", "time off", "regularization"},
		Summary: "Apply for leave, check pro-rated accrual balances, view company holidays, and regularize missed attendance days.",
		Workflow: "Apply Leave (or use AI Assistant) -> Lead/Workflow Approval -> HR Final Approval. Balances deduct automatically on approval.",
		ConfigWhere: "Leave Types & Holidays tabs (HR/Manager)",
		Manual: "**Purpose:** End-to-end time-off management, holiday calendar, and attendance regularization.\n\n**Tabs & Usage:**\n1. **My Leaves:** View live Accrued / Used / Available balance per Leave Type; click **Apply Leave** (or ask AI *\"Apply for leave\"*) choosing Full Day, First Half, or Second Half.\n2. **Regularization:** Submit missed punch fixes with date and reason for manager approval.\n3. **Approvals Queue:** Managers/Leads/HR approve or reject pending requests (`configured multi-step workflow` or `Lead -> HR`).\n4. **Holidays & Leave Types (HR/Manager):** Maintain optional/mandatory holidays and accrual policies (or bulk-import via CSV/Excel).",
	},
	{
		Key: "timesheets", Label: "Timesheets", Group: "People (HRA)", Feature: "timesheets", Href: "/timesheets",
		Aliases: []string{"timesheet", "timesheets", "hours", "time log"},
		Summary: "Log project & task hours manually or via timers and submit weekly timesheets for manager/lead approval.",
		Workflow: "Log Draft Hours -> Submit Week -> Manager/Lead Approval.",
		Manual: "**Purpose:** Capture billable and internal work hours against opportunities/projects.\n\n**How to Use:**\n1. **Log Hours:** Add daily entries (Project/Opportunity, Work Date, Hours, Task Summary) manually, with the live timer, or via AI Assistant (*\"Log timesheet hours\"*).\n2. **Submit Week:** Submit draft entries in bulk for Lead/Manager sign-off (`draft` → `submitted` → `approved` / `rejected`).",
	},
	{
		Key: "beat-plans", Label: "Beat & Tasks", Group: "People (HRA)", Feature: "field_tracking", Href: "/beat-plans",
		Aliases: []string{"beat", "beat plan", "tasks", "task board"},
		Summary: "Weekly customer visit schedules and collaborative field tasks with checklists, time tracking, and manager submission.",
		Workflow: "Draft Beat Plan -> Submit -> Lead/Manager Approval.",
		Manual: "**Purpose:** Plan weekly field sales/service customer beats and manage collaborative team task boards.\n\n**How to Use:**\n1. Create a weekly Beat Plan adding customer stops by day and submit for Lead/Manager approval.\n2. Track shared Tasks with priorities, assignees, checklists, due dates, and time logs.",
	},
	{
		Key: "visits", Label: "Field Visits", Group: "People (HRA)", Feature: "field_tracking", Href: "/visits",
		Aliases: []string{"visit", "visits", "field visit", "mileage", "km"},
		Summary: "GPS-tracked client visits calculating travelled km and linked to vehicle reimbursement claims.",
		Workflow: "Start Visit -> Arrive/Ping -> Complete -> Manager Approval.",
		Manual: "**Purpose:** Log verifiable GPS client visits and compute reimbursable travel distance.\n\n**How to Use:**\n1. Select Customer and Purpose → click **Start Visit**.\n2. Record Arrival / Ping location coordinates and Completion notes.\n3. Completed visits calculate distance (`km`) using your assigned vehicle's **Expense Rate** and route to Manager approval before becoming claimable.",
	},
	{
		Key: "goals", Label: "Goals & Appraisal", Group: "People (HRA)", Href: "/goals",
		Aliases: []string{"goal", "goals", "appraisal", "plr", "review", "kra"},
		Summary: "Self-set annual KRA goals, quarterly self/manager reviews with scores, and Performance Linked Reward (PLR) increments.",
		Workflow: "Draft Goal -> Submit -> Head Approval -> HR Approval -> Quarterly Reviews -> PLR Calculation.",
		Manual: "**Purpose:** Annual performance KRA setting, quarterly review scoring, and Performance Linked Reward (PLR) payouts.\n\n**How to Use:**\n1. **Set Goals:** Employees draft annual goals with Category, FY Year, and Weightage % summing to 100%, then submit for Head & HR approval.\n2. **Quarterly Reviews:** Submit Q1–Q4 self-ratings and achievements; Managers score and add review remarks.\n3. **PLR:** Final appraisal scores drive PLR eligibility (scoped strictly: Employees see only own PLR; MD/HR/Super Admin oversee organization PLR).",
	},

	// HR
	{
		Key: "referrals", Label: "Referrals", Group: "HR", Href: "/referrals",
		Aliases: []string{"referral", "hiring", "job openings", "jobs"},
		Summary: "Internal job openings board, employee candidate referrals, offer letters, and referral bonus payout tracking.",
		Workflow: "Submit Referral -> Interview/Hire Status -> Referral Bonus Paid via HR Approvals.",
		Manual: "**Purpose:** Internal recruitment requisition workflow, employee referral portal, and referral bonus management.\n\n**How to Use:**\n1. Managers submit Hiring Requisitions → MD approves → HR publishes active **Job Openings**.\n2. Any employee can refer a candidate with signed resume upload.\n3. HR tracks interview stages, generates Offer Letters, and marks referral bonuses eligible/paid.",
	},
	{
		Key: "onboarding", Label: "Onboarding", Group: "HR", Href: "/onboarding",
		Aliases: []string{"joiner", "self onboarding"},
		Summary: "Self-onboarding wizard for new hires covering personal, education, experience, family, nominee details, and signed documents.",
		Workflow: "New Hire Submits -> HR/MD Validates in HR Approvals -> Target Role Activates.",
		Manual: "**Purpose:** Structured new-joiner onboarding packet and compliance verification.\n\n**How to Use:**\n1. New hires complete Personal, Education, Work Experience, Family/Nominee details, and digitally sign policy documents.\n2. Submit packet → HR/MD reviews and approves in **HR Approvals** to activate full workspace access.",
	},
	{
		Key: "payroll", Label: "Payroll", Group: "HR", Feature: "payroll", Href: "/payroll",
		Aliases: []string{"salary", "payslip", "payslips", "salary structure", "lop"},
		Summary: "Employees view their own monthly payslips; HR Admin / Super Admin configure salary components, employee salary structures, generate/finalize payslips (with automatic LOP deduction), and export CSV.",
		Workflow: "HR Configure Components & Structures -> Generate Draft Payslips -> Review/Finalize -> Employee Downloads Payslip.",
		Manual: "**Purpose:** Secure monthly salary administration and employee payslip self-service.\n\n**Role Behavior:**\n• **Employees / CRM / Leads / Managers / MD:** See **Payslips tab only**, strictly scoped to their **own payslips** (view/download).\n• **HR Admin & Super Admin:** Access **Salary Components**, **Salary Structures**, **Generate / Refresh Drafts** (factors in Loss of Pay from approved unpaid leaves/absences), **Finalize** locks, and **CSV Export**.",
	},
	{
		Key: "hr-approvals", Label: "HR Approvals", Group: "HR", Href: "/hr-approvals", MinRoles: []services.Role{services.RoleHRAdmin, services.RoleMD},
		Aliases: []string{"hr queue", "hr approval"},
		Summary: "Unified HR queue for pending onboarding validations, referral bonuses due, and draft payslips awaiting finalization.",
		Workflow: "Validate Onboarding -> Mark Referral Bonus Paid -> Finalize Payslips (HR/Super Admin).",
		Manual: "**Purpose:** Central HR operations inbox consolidating onboarding verifications, referral bonus payouts, and pending payroll runs (`HR Admin`, `MD`, and `Super Admin` only).",
	},
	{
		Key: "hr-reports", Label: "HR Reports", Group: "HR", Href: "/hr-reports", MinRoles: []services.Role{services.RoleHRAdmin, services.RoleMD},
		Aliases: []string{"hr summary", "org summary", "headcount report"},
		Summary: "Division-by-division HR metrics combining active headcount, attendance work modes, leave days, and monthly payroll totals.",
		Workflow: "Select Period/Month -> Review Internal Divisions -> Export CSV.",
		Manual: "**Purpose:** Executive HR & Payroll division summary (`HR Admin`, `MD`, and `Super Admin` only).\n\n**How to Use:** Select date window/month to compare active headcount, logged attendance days, approved leave days, payslip count, Gross Pay, and Net Pay across every Internal Division, then export CSV.",
	},

	// Insights
	{
		Key: "reports", Label: "Reports", Group: "Insights", Feature: "reports", Href: "/reports",
		Aliases: []string{"report", "report builder", "export csv", "saved reports"},
		Summary: "Interactive report builder across opportunities, attendance, visits, timesheets, expenses, users, and items plus saved custom reports and CSV exports.",
		Workflow: "Pick Dataset -> Apply Filters & Grouping -> Save or Export CSV (or ask AI directly!).",
		Manual: "**Purpose:** Self-service operational BI builder and CSV exporter across CRM & HRA datasets.\n\n**How to Use:** Pick dataset (`Opportunities`, `Attendance`, `Visits`, `Timesheets`, `Expenses`, `Users`, `Products`), apply date/status/group filters, save reusable views, or ask the **AI Assistant** directly (e.g., *\"Generate pipeline report won this month\"*).",
	},
	{
		Key: "ask-ai", Label: "AI Assistant", Group: "Insights", Feature: "ai", Href: "/ask-ai",
		Aliases: []string{"assistant", "ai chat", "copilot"},
		Summary: "Full-screen conversational AI workspace for voice commands, natural-language queries, dynamic reports, form actions, and bulk file validation/import.",
		Manual: "**Purpose:** Natural-language & voice-enabled copilot synced across the entire portal.\n\n**Capabilities:** Explain any module/workflow, voice-navigate to permitted screens, fill & submit CRM/HRA forms, validate & bulk-upload `.csv`/`.xlsx` files, and generate RBAC-scoped reports with CSV export.",
	},

	// Support
	{
		Key: "requests", Label: "Requests", Group: "Support", Href: "/requests",
		Aliases: []string{"ticket", "tickets", "helpdesk", "it support"},
		Summary: "Internal service desk tickets (IT support, advances, travel tickets, cards) routed through configurable multi-level SLA approvals.",
		Workflow: "Raise Ticket -> Multi-level Approval Chain -> SLA Escalation -> Closed.",
		Manual: "**Purpose:** Internal employee service desk for IT access, travel bookings, salary advances, and admin requests.\n\n**How to Use:** Click **+ New request** (or ask AI *\"Raise a ticket: ...\"*), pick a Request Type, enter Subject/Details, and track multi-step approver progress and SLA status.",
	},
	{
		Key: "bugs", Label: "Report & Bug", Group: "Support", Href: "/bugs",
		Aliases: []string{"bug", "bugs", "issue report"},
		Summary: "Log application defects and track triage status to closure.",
		Manual: "**Purpose:** Internal defect tracker for reporting portal issues with severity, steps to reproduce, and live status triage (`open` → `in_progress` → `resolved` → `closed`).",
	},

	// Administration
	{
		Key: "client-setup", Label: "Workspace & Hierarchy", Group: "Administration", Href: "/client-setup", PermKey: "workspace.view",
		Aliases: []string{"workspace setup", "hierarchy", "feature toggles"},
		Summary: "Configure workspace branding, enabled CRM/HRA modules, company details, and division hierarchy.",
		Manual: "**Purpose:** Tenant root control panel for workspace name/branding, subscription feature flags (`sales`, `attendance`, `leaves`, `claims`, `payroll`, `operations`, `timesheets`, `field_tracking`, `reports`, `ai`, `module_builder`), and company hierarchy.",
	},
	{
		Key: "internal-organizations", Label: "Internal Divisions", Group: "Administration", Href: "/internal-organizations", PermKey: "hierarchy.view",
		Aliases: []string{"division", "divisions", "departments", "branches", "geofence"},
		Summary: "Maintain internal company divisions, sub-divisions, and office geofence coordinates.",
		Manual: "**Purpose:** Define your company's internal tree of branches/departments plus each office's GPS coordinates (`lat`/`lng`/`radius`) used for geofenced Office Attendance check-ins.",
	},
	{
		Key: "settings", Label: "Business Rules", Group: "Administration", Href: "/settings", PermKey: "settings.view",
		Aliases: []string{"business rules", "policies", "shifts", "number series", "ai provider", "labels"},
		Summary: "Central workspace rules: shifts, work calendars, attendance geofences, discount tiers, number series formats, workspace terminology labels, and AI provider config.",
		Manual: "**Purpose:** Central policy & configuration console.\n\n**Sections:** Working Shifts & Weekly Off Calendars, Attendance Geofence & Late Thresholds, Discount Approval Tiers, Document Number Series (`OPP-`, `ORD-`, `QT-`), Custom Terminology Labels, Onboarding Document Templates, and AI Provider API configuration.",
	},
	{
		Key: "roles", Label: "Roles & Access", Group: "Administration", Href: "/roles", PermKey: "roles.view",
		Aliases: []string{"role", "permissions", "rbac", "data scope", "data scopes"},
		Summary: "Configure custom roles with exact Screen Menus, Action Permissions matrix (view/create/edit/delete/approve/export), and Row-Level Data Scopes (Self / Team / All).",
		Manual: "**Purpose:** Fine-grained RBAC builder enforcing zero-trust access across WebUI and APIs.\n\n**3 Security Layers Per Role:**\n1. **Menu Access:** Controls which sidebar screens/URLs the role can enter.\n2. **Data Scopes (`Self` / `Team` / `All`):** Overrides row visibility per module (Leads, Opportunities, Customers, Attendance, Leaves, Timesheets, Visits, Claims, Goals).\n3. **Action Permission Matrix:** Enforces backend Create/Edit/Delete/Approve/Export permissions (`role_permissions`).",
	},
	{
		Key: "users", Label: "Users", Group: "Administration", Href: "/users", PermKey: "users.view",
		Aliases: []string{"user", "employees", "staff", "directory"},
		Summary: "Onboard users, assign roles, reporting managers, internal divisions, shifts, vehicles, and bulk-import spreadsheets.",
		Workflow: "Create User / Bulk Import -> Manage Active Status -> Reassign Managers or Reset Passwords.",
		Manual: "**Purpose:** Staff directory & user lifecycle management.\n\n**How to Use:** Create single users or bulk-upload spreadsheets (via UI drawer or AI Assistant), assign Roles, Reporting Managers (drives team approvals & CRM/HRA hierarchy scope), Internal Divisions, Shifts, and Vehicle types; Reset Passwords or Unlock accounts when needed.",
	},
	{
		Key: "clients", Label: "Client Master", Group: "Administration", Feature: "sales", Href: "/clients",
		Aliases: []string{"client master", "field clients"},
		Summary: "Maintain client accounts used by visits, beat schedules, and field work.",
		Manual: "**Purpose:** Master directory of client sites/entities linked to field schedules, visits, and operations.",
	},
	{
		Key: "stages", Label: "Opportunity Stages", Group: "Administration", Href: "/stages", PermKey: "stages.view",
		Aliases: []string{"stage", "stages", "sales stages"},
		Summary: "Define pipeline stage order, win probability %, colors, terminal outcomes, mandatory fields per stage, and role transition gates.",
		Manual: "**Purpose:** Configure your custom sales funnel pipeline.\n\n**Settings Per Stage:** Sequence order, Win Probability % (used for Weighted Forecast), badge colour, Terminal Outcome (`open`, `won`, `lost`, `on_hold`, `cancelled`), mandatory fields required before entering the stage, and allowed approver roles.",
	},
	{
		Key: "quotation-templates", Label: "Quotation Templates", Group: "Administration", Feature: "sales", Href: "/quotation-templates",
		Aliases: []string{"quotation template", "quote template", "pdf template"},
		Summary: "Design reusable PDF quotation layouts, terms, branding, and version history with AI copilot assistance.",
		Manual: "**Purpose:** Manage branded PDF quotation layouts, header/footer terms, tax tables, and versioned templates (with AI draft copilot).",
	},
	{
		Key: "rates", Label: "Expense Rates", Group: "Administration", Feature: "claims", Href: "/rates", PermKey: "expense_rates.view",
		Aliases: []string{"expense rate", "mileage rate", "vehicle rate"},
		Summary: "Set per-km vehicle reimbursement rates, daily km caps, and effective dates.",
		Manual: "**Purpose:** Date-effective mileage reimbursement rate table by vehicle type (`two_wheeler`, `car`, etc.) including daily km caps.",
	},
	{
		Key: "custom-fields", Label: "Custom Fields", Group: "Administration", Href: "/custom-fields", PermKey: "custom_fields.view",
		Aliases: []string{"custom field", "custom fields", "dynamic fields"},
		Summary: "Add workspace-owned custom fields (text, select, number, date, lookup, formula, conditional visibility) to any business entity.",
		Manual: "**Purpose:** Extend Leads, Customers, Opportunities, Orders, Users, and Custom Modules with schema-validated dynamic fields, formulas, and conditional visibility rules without touching code.",
	},
	{
		Key: "workflows", Label: "Approval Workflows", Group: "Administration", Href: "/workflows", PermKey: "workflows.view",
		Aliases: []string{"workflow", "workflows", "approval chain", "escalation"},
		Summary: "Build multi-step conditional approval chains across leaves, claims, trips, timesheets, tickets, and opportunities with SLA escalation and delegation.",
		Manual: "**Purpose:** Visual multi-step approval engine governing Leaves, Claims, Trips, Timesheets, Requests, and Opportunities.\n\n**Capabilities:** Trigger conditions (e.g., Amount > ₹10,000 or Leave Days > 3), sequential Role/Manager/Specific-User steps, SLA timers with auto-escalation, and out-of-office delegation.",
	},
	{
		Key: "automations", Label: "Automation Rules", Group: "Administration", Feature: "module_builder", Href: "/automations",
		Aliases: []string{"automation", "webhook", "webhooks"},
		Summary: "Configure event-driven triggers (e.g. opportunity.won, leave.approved) to send notifications, create tasks, or invoke HTTPS webhooks.",
		Manual: "**Purpose:** Asynchronous event-driven automation & signed HTTPS webhook delivery logs with automatic retries.",
	},
	{
		Key: "modules", Label: "Module Builder", Group: "Administration", Feature: "module_builder", Href: "/modules",
		Aliases: []string{"custom module", "module builder"},
		Summary: "Create lightweight custom business modules and dynamic tables without code changes.",
		Manual: "**Purpose:** Low-code workspace builder to define custom record types, custom fields, and list/detail screens.",
	},
	{
		Key: "audit-logs", Label: "Audit Logs", Group: "Administration", Href: "/audit-logs", PermKey: "audit_logs.view",
		Aliases: []string{"audit", "audit log", "undo", "revert", "changelog"},
		Summary: "Immutable security & governance trail with old/new JSON diffs, CSV export, and one-click Undo rollback for supported configuration changes.",
		Manual: "**Purpose:** Tamper-evident compliance & change ledger (`audit_logs.view` permission required).\n\n**How to Use:** Filter by actor, module, entity, action, or date range; inspect before/after JSON diffs; export CSV; or click **Undo** (requires `settings.edit`) to safely revert supported configuration/role/master changes.",
	},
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

func normalizeKnowledgeQuery(q string) string {
	s := strings.ToLower(strings.TrimSpace(q))
	replacer := strings.NewReplacer(
		"explaination", "explanation",
		"explenation", "explanation",
		"manuvall", "manual",
		"manval", "manual",
		"properply", "properly",
		"proprly", "properly",
		"refers too", "refers to",
		"order & payment", "orders & payments",
		"order and payment", "orders & payments",
		" & ", " & ",
	)
	return replacer.Replace(s)
}

func findCatalogDoc(q string) (portalModuleDoc, bool) {
	s := normalizeKnowledgeQuery(q)
	bestScore := 0
	var best portalModuleDoc
	for _, doc := range portalCatalog {
		score := 0
		labelLow := strings.ToLower(doc.Label)
		if strings.Contains(s, labelLow) {
			score = len(labelLow) + 25
		}
		for _, alias := range doc.Aliases {
			if strings.Contains(s, alias) && len(alias)+12 > score {
				score = len(alias) + 12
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
	s := normalizeKnowledgeQuery(q)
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

func wantsDetailedGuide(q string) bool {
	s := normalizeKnowledgeQuery(q)
	return containsAny(s, "detail", "detailed", "explanation", "explain", "how to", "how do i", "use it", "use this", "manual", "step", "guide", "walkthrough", "properly", "more info", "refers to", "what is", "what does")
}

func isDetailFollowUp(q string) bool {
	if _, direct := findCatalogDoc(q); direct {
		return false
	}
	s := normalizeKnowledgeQuery(q)
	return wantsDetailedGuide(s) && containsAny(s, "it", "this", "that", "same", "detail", "manual", "how to", "more", "explain", "use")
}

func isKnowledgeQuery(q string) bool {
	s := normalizeKnowledgeQuery(q)
	for _, prefix := range []string{"how ", "what ", "whats ", "where ", "explain ", "guide ", "help", "which module", "who can", "why ", "tell me", "i need detail", "detail"} {
		if strings.HasPrefix(s, prefix) || strings.Contains(s, " "+prefix) {
			return true
		}
	}
	return wantsDetailedGuide(s)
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

func findDocByKey(key string) (portalModuleDoc, bool) {
	for _, doc := range portalCatalog {
		if doc.Key == key {
			return doc, true
		}
	}
	return portalModuleDoc{}, false
}

func (h *Handler) answerKnowledge(r *http.Request, p services.Principal, access workspaceAccess, q, lastTopicKey string) (string, map[string]any, string) {
	s := normalizeKnowledgeQuery(q)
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
		lines = append(lines, "\nYou can ask or speak commands to explain any screen's step-by-step operations manual, navigate screens, create records, validate & bulk-upload CSV/Excel files, or generate filtered CRM & HRA reports.")
		return strings.Join(lines, "\n"), nil, ""
	}

	doc, ok := findCatalogDoc(s)
	if !ok && lastTopicKey != "" && isDetailFollowUp(q) {
		doc, ok = findDocByKey(lastTopicKey)
	}
	if ok {
		if !h.canSeeCatalogItem(r, p, access, doc) {
			return fmt.Sprintf("You do not have permission to access **%s** (%s) under your current role (%s).", doc.Label, doc.Group, p.Role), nil, ""
		}
		lines := []string{fmt.Sprintf("**%s** (%s — Operations Manual)", doc.Label, doc.Group)}
		if wantsDetailedGuide(q) && doc.Manual != "" {
			lines = append(lines, doc.Manual)
			if doc.Workflow != "" {
				lines = append(lines, "**Workflow Summary:** "+doc.Workflow)
			}
		} else {
			lines = append(lines, doc.Summary)
			if doc.Workflow != "" {
				lines = append(lines, "**Workflow:** "+doc.Workflow)
			}
			if doc.Manual != "" {
				lines = append(lines, doc.Manual)
			}
		}
		if doc.ConfigWhere != "" {
			lines = append(lines, "**Configuration:** "+doc.ConfigWhere)
		}
		return strings.Join(lines, "\n\n"), map[string]any{"type": "open", "label": "Open " + doc.Label, "href": doc.Href}, doc.Key
	}

	return "I know every CRM and HRA screen, operations manual, workflow, and configuration in SA Portal. Try asking:\n" +
		"• “Explain Orders & Payments in detail” or “How to use Leads”\n" +
		"• “Go to Sales Dashboard” or “Open Attendance”\n" +
		"• “Create lead for Acme Corp” or “Apply for leave” or “Check in WFH”\n" +
		"• “Generate pipeline report won this month” or “Expense claims report”\n" +
		"• Attach a CSV/XLSX spreadsheet to validate & bulk import records within your permissions.", nil, ""
}
