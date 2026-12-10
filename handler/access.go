package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"ai/services"
)

// dataScope mirrors analytics/handler/sales.go. Keep these rules aligned with
// the dashboard: employees see their own records, leads their team, managers
// their two-level hierarchy, and executive/admin roles the organization tree.
type dataScope struct {
	UserID    string
	LeadID    string
	ManagerID string
}

func (s dataScope) args(p services.Principal) []any {
	return []any{p.OrgID, s.UserID, s.LeadID, s.ManagerID}
}

const scopeUsersCTE = `
WITH scope_users AS (
  SELECT u.id FROM users u WHERE
    (NULLIF($2,'') IS NOT NULL AND u.id = NULLIF($2,'')::uuid)
    OR (NULLIF($3,'') IS NOT NULL AND (u.id = NULLIF($3,'')::uuid OR u.manager_id = NULLIF($3,'')::uuid))
    OR (NULLIF($4,'') IS NOT NULL AND (u.id = NULLIF($4,'')::uuid OR u.manager_id = NULLIF($4,'')::uuid
        OR u.manager_id IN (SELECT id FROM users WHERE manager_id = NULLIF($4,'')::uuid)))
)`

const salesScopeCTE = scopeUsersCTE + `,
scoped AS (
  SELECT pr.*, sm.outcome AS stage_outcome
  FROM projects pr LEFT JOIN stage_master sm ON sm.id = pr.stage_id
  WHERE EXISTS(SELECT 1 FROM organizations po
               WHERE po.id=pr.org_id AND po.workspace_id=client_workspace_id($1))
    AND ( ($2::text = '' AND $3::text = '' AND $4::text = '')
          OR pr.salesperson_id IN (SELECT id FROM scope_users)
          OR pr.lead_source_user_id IN (SELECT id FROM scope_users)
          OR pr.created_by IN (SELECT id FROM scope_users)
          OR EXISTS (SELECT 1 FROM project_members pm
                     WHERE pm.project_id = pr.id
                       AND pm.user_id IN (SELECT id FROM scope_users)) )
)`

func (h *Handler) resolveDataScope(r *http.Request, p services.Principal, userID, leadID, managerID string) (dataScope, error) {
	me := p.UserID.String()
	member := func(uid, condition string) (bool, error) {
		var ok bool
		err := h.DB.QueryRow(r.Context(),
			"SELECT EXISTS(SELECT 1 FROM users WHERE id::text = $1 AND "+condition+")", uid, me).Scan(&ok)
		return ok, err
	}
	switch p.Role {
	case services.RoleSuperAdmin, services.RoleHRAdmin, services.RoleMD:
		return dataScope{UserID: userID, LeadID: leadID, ManagerID: managerID}, nil
	case services.RoleManager:
		if userID != "" {
			ok, err := member(userID, "(id::text = $2 OR manager_id::text = $2 OR manager_id IN (SELECT id FROM users WHERE manager_id::text = $2))")
			if err != nil {
				return dataScope{}, err
			}
			if ok {
				return dataScope{UserID: userID}, nil
			}
		}
		if leadID != "" {
			ok, err := member(leadID, "manager_id::text = $2")
			if err != nil {
				return dataScope{}, err
			}
			if ok {
				return dataScope{LeadID: leadID}, nil
			}
		}
		return dataScope{ManagerID: me}, nil
	case services.RoleLead:
		if userID != "" {
			ok, err := member(userID, "(id::text = $2 OR manager_id::text = $2)")
			if err != nil {
				return dataScope{}, err
			}
			if ok {
				return dataScope{UserID: userID}, nil
			}
		}
		return dataScope{LeadID: me}, nil
	default:
		return dataScope{UserID: me}, nil
	}
}

// workspaceAccess combines module entitlements with the user's configured
// role-menu assignment. A nil role menu retains legacy role-based behavior;
// an explicitly assigned empty menu list grants no screen access.
type workspaceAccess struct {
	features        map[string]bool
	menus           map[string]bool
	menusConfigured bool
}

func (h *Handler) loadAccess(r *http.Request, p services.Principal) (workspaceAccess, error) {
	var featureJSON []byte
	var menuJSON []byte
	err := h.DB.QueryRow(r.Context(), `
		SELECT COALESCE(cw.settings->'features','{}'::jsonb)::text,
		       COALESCE(r.menus,'null'::jsonb)::text
		FROM organizations o
		JOIN client_workspaces cw ON cw.id = o.workspace_id
		JOIN users u ON u.id = $2 AND u.workspace_id = cw.id
		LEFT JOIN roles r ON r.id = u.role_id
		WHERE o.id = $1`, p.OrgID, p.UserID).Scan(&featureJSON, &menuJSON)
	if err != nil {
		return workspaceAccess{}, err
	}
	access := workspaceAccess{features: map[string]bool{}, menus: map[string]bool{}}
	if err := json.Unmarshal(featureJSON, &access.features); err != nil {
		return workspaceAccess{}, fmt.Errorf("invalid workspace feature configuration: %w", err)
	}
	if string(menuJSON) != "null" {
		var menus []string
		if err := json.Unmarshal(menuJSON, &menus); err != nil {
			return workspaceAccess{}, fmt.Errorf("invalid role menu configuration: %w", err)
		}
		access.menusConfigured = true
		for _, menu := range menus {
			access.menus[menu] = true
		}
	}
	return access, nil
}

// legacyPermission mirrors saportal-identity's pre-matrix permission fallback.
func legacyPermission(role services.Role, key string) bool {
	if role == services.RoleSuperAdmin {
		return true
	}
	parts := strings.SplitN(key, ".", 2)
	if len(parts) != 2 {
		return false
	}
	module, action := parts[0], parts[1]
	if module == "audit_logs" {
		return action == "view" && (role == services.RoleHRAdmin || role == services.RoleMD || role == services.RoleManager)
	}
	if action == "view" {
		return true
	}
	if role == services.RoleMD {
		return module == "settings" && action == "edit"
	}
	if role != services.RoleHRAdmin {
		return false
	}
	switch module {
	case "users":
		return action == "create" || action == "edit"
	case "roles", "stages", "custom_fields", "workflows", "automations", "hierarchy", "expense_rates":
		return action == "create" || action == "edit" || action == "delete"
	case "settings", "workspace", "labels":
		return action == "edit"
	default:
		return false
	}
}

func (h *Handler) hasPermission(r *http.Request, p services.Principal, key string) bool {
	if key == "" || p.Role == services.RoleSuperAdmin {
		return true
	}
	var currentRole services.Role
	var granted, configured bool
	err := h.DB.QueryRow(r.Context(), `
		SELECT u.role,
			EXISTS(SELECT 1 FROM role_permissions rp
				WHERE rp.role_id=u.role_id AND rp.workspace_id=u.workspace_id AND rp.permission_key=$2),
			EXISTS(SELECT 1 FROM role_permissions rp
				WHERE rp.role_id=u.role_id AND rp.workspace_id=u.workspace_id)
		FROM users u
		WHERE u.id=$1 AND u.workspace_id=client_workspace_id($3) AND u.is_active`,
		p.UserID, key, p.OrgID).Scan(&currentRole, &granted, &configured)
	if err != nil {
		return false
	}
	if currentRole == services.RoleSuperAdmin {
		return true
	}
	if configured {
		return granted
	}
	return legacyPermission(currentRole, key)
}

func resolveFeatureDataScope(ctx context.Context, db *services.Pool, p services.Principal, feature string) string {
	var raw string
	err := db.QueryRow(ctx, `
		SELECT COALESCE(r.data_scopes::text, '{}')
		FROM users u JOIN roles r ON r.id = u.role_id
		WHERE u.id = $1`, p.UserID).Scan(&raw)
	if err == nil && raw != "" && raw != "{}" {
		var scopes map[string]string
		if json.Unmarshal([]byte(raw), &scopes) == nil {
			if s, ok := scopes[feature]; ok && (s == "self" || s == "team" || s == "all") {
				return s
			}
		}
	}
	if p.Role.IsFieldStaff() {
		return "self"
	}
	if p.Role == services.RoleManager || p.Role == services.RoleLead {
		return "team"
	}
	return "all"
}

func featureScopeSQL(column, userParam, scope string) string {
	switch scope {
	case "self":
		return " AND " + column + " = " + userParam + " "
	case "team":
		return ` AND ` + column + ` IN (
			WITH RECURSIVE team AS (
				SELECT id FROM users WHERE id = ` + userParam + `
				UNION ALL
				SELECT u.id FROM users u JOIN team t ON u.manager_id = t.id
			) SELECT id FROM team) `
	default:
		return ""
	}
}

func (a workspaceAccess) allowed(p services.Principal, feature, menu string) bool {
	if enabled, configured := a.features[feature]; feature != "" && configured && !enabled {
		return false
	}
	if p.Role == services.RoleSuperAdmin {
		return true
	}
	if a.menusConfigured {
		return a.menus[menu]
	}
	return true
}

func (h *Handler) authorize(w http.ResponseWriter, r *http.Request, p services.Principal, feature, menu string) (workspaceAccess, bool) {
	access, err := h.loadAccess(r, p)
	if err != nil {
		services.Error(w, r, err)
		return workspaceAccess{}, false
	}
	if !access.allowed(p, feature, menu) {
		services.Error(w, r, services.Forbidden("this information is not enabled for your role or workspace"))
		return workspaceAccess{}, false
	}
	return access, true
}

type pendingCounts struct {
	Stage  int
	Claims int
	Leaves int
}

// pendingApprovalCounts returns queues the caller can actually decide. It
// never labels an employee's own pending requests as waiting for that employee.
func (h *Handler) pendingApprovalCounts(r *http.Request, p services.Principal, access workspaceAccess) (pendingCounts, error) {
	var out pendingCounts
	canFirst := p.Role == services.RoleLead || p.Role == services.RoleManager || p.Role == services.RoleSuperAdmin
	canFinal := p.Role == services.RoleHRAdmin || p.Role == services.RoleSuperAdmin

	if access.allowed(p, "sales", "opportunities") && (canFirst || canFinal) {
		if err := h.DB.QueryRow(r.Context(), `
			SELECT count(*) FROM stage_change_requests sc
			WHERE org_in_subtree(sc.org_id,$1) AND sc.status='pending'`, p.OrgID).Scan(&out.Stage); err != nil {
			return out, err
		}
	}
	if access.allowed(p, "claims", "claims") && (canFirst || canFinal) {
		if err := h.DB.QueryRow(r.Context(), `
			SELECT count(*) FROM claims c
			WHERE org_in_subtree(c.org_id,$1)
			  AND ((c.workflow_step > 0 AND c.status IN ('submitted','tier1_approved')
			        AND workflow_approver_matches(c.org_id,'claim',c.workflow_step,$2,c.user_id))
			    OR (c.workflow_step = 0 AND (($3 AND c.status='submitted') OR ($4 AND c.status='tier1_approved'))))`,
			p.OrgID, p.UserID, canFirst, canFinal).Scan(&out.Claims); err != nil {
			return out, err
		}
	}
	if access.allowed(p, "leaves", "leaves") && (canFirst || canFinal) {
		if err := h.DB.QueryRow(r.Context(), `
			SELECT count(*) FROM leave_requests lr
			WHERE org_in_subtree(lr.org_id,$1)
			  AND ((lr.workflow_step > 0 AND lr.status IN ('pending_lead','pending_hr')
			        AND workflow_approver_matches(lr.org_id,'leave',lr.workflow_step,$2,lr.user_id))
			    OR (lr.workflow_step = 0 AND (($3 AND lr.status='pending_lead') OR ($4 AND lr.status='pending_hr'))))`,
			p.OrgID, p.UserID, canFirst, canFinal).Scan(&out.Leaves); err != nil {
			return out, err
		}
	}
	return out, nil
}
