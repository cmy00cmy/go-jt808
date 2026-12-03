package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/auth"
	"github.com/gin-gonic/gin"
)

type orgNode struct {
	ID                  int64      `json:"id"`
	ParentID            *int64     `json:"parent_id"`
	Name                string     `json:"name"`
	Code                string     `json:"code"`
	Path                string     `json:"path"`
	IsDefaultUnassigned bool       `json:"is_default_unassigned"`
	CreatedAt           time.Time  `json:"created_at"`
	Children            []*orgNode `json:"children"`
}

func (a *App) listOrgs(c *gin.Context) {
	p := auth.Current(c)
	prefix := p.OrgPath
	if p.IsSuperAdmin {
		prefix = "/"
	}
	rows, err := a.pool.Query(c.Request.Context(), `
		SELECT id, parent_id, name, code, path, is_default_unassigned, created_at
		FROM organizations
		WHERE path LIKE $1 || '%'
		ORDER BY id ASC
	`, prefix)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	flat := make([]*orgNode, 0)
	byID := make(map[int64]*orgNode)
	for rows.Next() {
		n := &orgNode{Children: []*orgNode{}}
		if err := rows.Scan(&n.ID, &n.ParentID, &n.Name, &n.Code, &n.Path, &n.IsDefaultUnassigned, &n.CreatedAt); err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
		flat = append(flat, n)
		byID[n.ID] = n
	}

	roots := make([]*orgNode, 0)
	for _, n := range flat {
		if n.ParentID != nil {
			if parent, ok := byID[*n.ParentID]; ok {
				parent.Children = append(parent.Children, n)
				continue
			}
		}
		roots = append(roots, n)
	}
	OK(c, gin.H{"tree": roots, "flat": flat})
}

func (a *App) createOrg(c *gin.Context) {
	p := auth.Current(c)
	var req struct {
		ParentID *int64 `json:"parent_id"`
		Name     string `json:"name" binding:"required"`
		Code     string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "组织名称和编码不能为空")
		return
	}
	parentID := p.OrgID
	if req.ParentID != nil && *req.ParentID > 0 {
		parentID = *req.ParentID
	}
	_, parentPath, err := lookupOrgPath(c.Request.Context(), a.pool, parentID)
	if err != nil {
		Fail(c, http.StatusBadRequest, "父级组织不存在")
		return
	}
	if !p.CanAccessOrgPath(parentPath) {
		Fail(c, http.StatusForbidden, "无权在该组织下创建子组织")
		return
	}

	tx, err := a.pool.Begin(c.Request.Context())
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = tx.Rollback(c.Request.Context()) }()

	var newID int64
	err = tx.QueryRow(c.Request.Context(), `
		INSERT INTO organizations (parent_id, name, code, path, is_default_unassigned)
		VALUES ($1, $2, $3, '/pending/', FALSE)
		RETURNING id
	`, parentID, strings.TrimSpace(req.Name), strings.TrimSpace(req.Code)).Scan(&newID)
	if err != nil {
		Fail(c, http.StatusBadRequest, "创建失败（编码可能重复）: "+err.Error())
		return
	}
	newPath := fmt.Sprintf("%s%d/", parentPath, newID)
	if _, err := tx.Exec(c.Request.Context(), `UPDATE organizations SET path = $1 WHERE id = $2`, newPath, newID); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	if err := tx.Commit(c.Request.Context()); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"id": newID, "parent_id": parentID, "name": req.Name, "code": req.Code, "path": newPath})
}

func (a *App) updateOrg(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	_, targetPath, err := lookupOrgPath(c.Request.Context(), a.pool, id)
	if err != nil {
		Fail(c, http.StatusNotFound, "组织不存在")
		return
	}
	if !p.CanAccessOrgPath(targetPath) {
		Fail(c, http.StatusForbidden, "无权修改该组织")
		return
	}
	var req struct {
		Name string `json:"name" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "名称不能为空")
		return
	}
	if _, err := a.pool.Exec(c.Request.Context(), `UPDATE organizations SET name = $1, updated_at = NOW() WHERE id = $2`, strings.TrimSpace(req.Name), id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"id": id, "name": req.Name})
}

func (a *App) deleteOrg(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	_, targetPath, err := lookupOrgPath(c.Request.Context(), a.pool, id)
	if err != nil {
		Fail(c, http.StatusNotFound, "组织不存在")
		return
	}
	if !p.CanAccessOrgPath(targetPath) {
		Fail(c, http.StatusForbidden, "无权删除该组织")
		return
	}
	var code string
	var isUnassigned bool
	_ = a.pool.QueryRow(c.Request.Context(), `SELECT code, is_default_unassigned FROM organizations WHERE id = $1`, id).Scan(&code, &isUnassigned)
	if code == "root" || isUnassigned {
		Fail(c, http.StatusBadRequest, "系统内置根组织或待分配组织不可删除")
		return
	}
	if _, err := a.pool.Exec(c.Request.Context(), `DELETE FROM organizations WHERE id = $1`, id); err != nil {
		Fail(c, http.StatusBadRequest, "请先清理该组织下的子组织、用户及设备: "+err.Error())
		return
	}
	OK(c, gin.H{"deleted": true})
}

func (a *App) listPermissions(c *gin.Context) {
	rows, err := a.pool.Query(c.Request.Context(), `SELECT id, code, name, module FROM permissions ORDER BY module, id`)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	list := make([]gin.H, 0)
	for rows.Next() {
		var id int64
		var code, name, mod string
		if err := rows.Scan(&id, &code, &name, &mod); err == nil {
			list = append(list, gin.H{"id": id, "code": code, "name": name, "module": mod})
		}
	}
	OK(c, list)
}

func (a *App) listRoles(c *gin.Context) {
	rows, err := a.pool.Query(c.Request.Context(), `
		SELECT r.id, r.org_id, r.code, r.name, r.description, r.is_system,
		       COALESCE(ARRAY_AGG(p.code) FILTER (WHERE p.code IS NOT NULL), ARRAY[]::TEXT[]) AS perms
		FROM roles r
		LEFT JOIN role_permissions rp ON rp.role_id = r.id
		LEFT JOIN permissions p ON p.id = rp.permission_id
		GROUP BY r.id
		ORDER BY r.id ASC
	`)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	list := make([]gin.H, 0)
	for rows.Next() {
		var id int64
		var orgID *int64
		var code, name, desc string
		var isSys bool
		var perms []string
		if err := rows.Scan(&id, &orgID, &code, &name, &desc, &isSys, &perms); err == nil {
			list = append(list, gin.H{
				"id": id, "org_id": orgID, "code": code, "name": name,
				"description": desc, "is_system": isSys, "permissions": perms,
			})
		}
	}
	OK(c, list)
}

func (a *App) createRole(c *gin.Context) {
	var req struct {
		Code        string   `json:"code" binding:"required"`
		Name        string   `json:"name" binding:"required"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "角色编码和名称不能为空")
		return
	}
	tx, err := a.pool.Begin(c.Request.Context())
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = tx.Rollback(c.Request.Context()) }()

	var roleID int64
	if err := tx.QueryRow(c.Request.Context(), `
		INSERT INTO roles (org_id, code, name, description, is_system)
		VALUES (NULL, $1, $2, $3, FALSE)
		RETURNING id
	`, strings.TrimSpace(req.Code), strings.TrimSpace(req.Name), req.Description).Scan(&roleID); err != nil {
		Fail(c, http.StatusBadRequest, "创建角色失败: "+err.Error())
		return
	}
	if len(req.Permissions) > 0 {
		if _, err := tx.Exec(c.Request.Context(), `
			INSERT INTO role_permissions (role_id, permission_id)
			SELECT $1, id FROM permissions WHERE code = ANY($2)
		`, roleID, req.Permissions); err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := tx.Commit(c.Request.Context()); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"id": roleID})
}

func (a *App) updateRole(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var req struct {
		Name        string   `json:"name" binding:"required"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "名称不能为空")
		return
	}
	tx, err := a.pool.Begin(c.Request.Context())
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = tx.Rollback(c.Request.Context()) }()

	if _, err := tx.Exec(c.Request.Context(), `
		UPDATE roles SET name = $1, description = $2, updated_at = NOW() WHERE id = $3
	`, strings.TrimSpace(req.Name), req.Description, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := tx.Exec(c.Request.Context(), `DELETE FROM role_permissions WHERE role_id = $1`, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	if len(req.Permissions) > 0 {
		if _, err := tx.Exec(c.Request.Context(), `
			INSERT INTO role_permissions (role_id, permission_id)
			SELECT $1, id FROM permissions WHERE code = ANY($2)
		`, id, req.Permissions); err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := tx.Commit(c.Request.Context()); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"id": id})
}

func (a *App) deleteRole(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var isSys bool
	if err := a.pool.QueryRow(c.Request.Context(), `SELECT is_system FROM roles WHERE id = $1`, id).Scan(&isSys); err != nil {
		Fail(c, http.StatusNotFound, "角色不存在")
		return
	}
	if isSys {
		Fail(c, http.StatusBadRequest, "系统内置角色不可删除")
		return
	}
	if _, err := a.pool.Exec(c.Request.Context(), `DELETE FROM roles WHERE id = $1`, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"deleted": true})
}

func (a *App) listUsers(c *gin.Context) {
	p := auth.Current(c)
	prefix := p.OrgPath
	if p.IsSuperAdmin {
		prefix = "/"
	}
	rows, err := a.pool.Query(c.Request.Context(), `
		SELECT u.id, u.org_id, o.name, u.username, u.display_name, u.status, u.created_at,
		       COALESCE(ARRAY_AGG(r.id) FILTER (WHERE r.id IS NOT NULL), ARRAY[]::BIGINT[]) AS role_ids,
		       COALESCE(ARRAY_AGG(r.name) FILTER (WHERE r.name IS NOT NULL), ARRAY[]::TEXT[]) AS role_names
		FROM users u
		JOIN organizations o ON o.id = u.org_id
		LEFT JOIN user_roles ur ON ur.user_id = u.id
		LEFT JOIN roles r ON r.id = ur.role_id
		WHERE o.path LIKE $1 || '%'
		GROUP BY u.id, o.name
		ORDER BY u.id ASC
	`, prefix)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	list := make([]gin.H, 0)
	for rows.Next() {
		var id, orgID int64
		var orgName, username, displayName string
		var status int16
		var createdAt time.Time
		var roleIDs []int64
		var roleNames []string
		if err := rows.Scan(&id, &orgID, &orgName, &username, &displayName, &status, &createdAt, &roleIDs, &roleNames); err == nil {
			list = append(list, gin.H{
				"id": id, "org_id": orgID, "org_name": orgName, "username": username,
				"display_name": displayName, "status": status, "created_at": createdAt,
				"role_ids": roleIDs, "role_names": roleNames,
			})
		}
	}
	OK(c, list)
}

func (a *App) createUser(c *gin.Context) {
	p := auth.Current(c)
	var req struct {
		OrgID       int64   `json:"org_id" binding:"required"`
		Username    string  `json:"username" binding:"required"`
		Password    string  `json:"password" binding:"required,min=6"`
		DisplayName string  `json:"display_name"`
		Status      *int16  `json:"status"`
		RoleIDs     []int64 `json:"role_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "参数错误: "+err.Error())
		return
	}
	_, targetPath, err := lookupOrgPath(c.Request.Context(), a.pool, req.OrgID)
	if err != nil {
		Fail(c, http.StatusBadRequest, "所属组织不存在")
		return
	}
	if !p.CanAccessOrgPath(targetPath) {
		Fail(c, http.StatusForbidden, "无权在该组织下创建用户")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	st := int16(1)
	if req.Status != nil {
		st = *req.Status
	}

	tx, err := a.pool.Begin(c.Request.Context())
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = tx.Rollback(c.Request.Context()) }()

	var uid int64
	if err := tx.QueryRow(c.Request.Context(), `
		INSERT INTO users (org_id, username, password_hash, display_name, status)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id
	`, req.OrgID, strings.TrimSpace(req.Username), hash, req.DisplayName, st).Scan(&uid); err != nil {
		Fail(c, http.StatusBadRequest, "创建用户失败: "+err.Error())
		return
	}
	if len(req.RoleIDs) > 0 {
		if _, err := tx.Exec(c.Request.Context(), `
			INSERT INTO user_roles (user_id, role_id)
			SELECT $1, id FROM roles WHERE id = ANY($2)
		`, uid, req.RoleIDs); err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := tx.Commit(c.Request.Context()); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"id": uid})
}

func (a *App) updateUser(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var curPath string
	if err := a.pool.QueryRow(c.Request.Context(), `
		SELECT o.path FROM users u JOIN organizations o ON o.id = u.org_id WHERE u.id = $1
	`, id).Scan(&curPath); err != nil {
		Fail(c, http.StatusNotFound, "用户不存在")
		return
	}
	if !p.CanAccessOrgPath(curPath) {
		Fail(c, http.StatusForbidden, "无权修改该用户")
		return
	}

	var req struct {
		OrgID       int64   `json:"org_id" binding:"required"`
		DisplayName string  `json:"display_name"`
		Status      int16   `json:"status"`
		Password    string  `json:"password"`
		RoleIDs     []int64 `json:"role_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	_, nextPath, err := lookupOrgPath(c.Request.Context(), a.pool, req.OrgID)
	if err != nil || !p.CanAccessOrgPath(nextPath) {
		Fail(c, http.StatusForbidden, "目标组织无权访问")
		return
	}

	tx, err := a.pool.Begin(c.Request.Context())
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = tx.Rollback(c.Request.Context()) }()

	if req.Password != "" {
		hash, err := auth.HashPassword(req.Password)
		if err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
		_, err = tx.Exec(c.Request.Context(), `
			UPDATE users SET org_id = $1, display_name = $2, status = $3, password_hash = $4, updated_at = NOW() WHERE id = $5
		`, req.OrgID, req.DisplayName, req.Status, hash, id)
		if err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		_, err = tx.Exec(c.Request.Context(), `
			UPDATE users SET org_id = $1, display_name = $2, status = $3, updated_at = NOW() WHERE id = $4
		`, req.OrgID, req.DisplayName, req.Status, id)
		if err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if _, err := tx.Exec(c.Request.Context(), `DELETE FROM user_roles WHERE user_id = $1`, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	if len(req.RoleIDs) > 0 {
		if _, err := tx.Exec(c.Request.Context(), `
			INSERT INTO user_roles (user_id, role_id)
			SELECT $1, id FROM roles WHERE id = ANY($2)
		`, id, req.RoleIDs); err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := tx.Commit(c.Request.Context()); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"id": id})
}

func (a *App) deleteUser(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if p.UserID == id {
		Fail(c, http.StatusBadRequest, "不能删除当前登录账号")
		return
	}
	var curPath string
	if err := a.pool.QueryRow(c.Request.Context(), `
		SELECT o.path FROM users u JOIN organizations o ON o.id = u.org_id WHERE u.id = $1
	`, id).Scan(&curPath); err != nil {
		Fail(c, http.StatusNotFound, "用户不存在")
		return
	}
	if !p.CanAccessOrgPath(curPath) {
		Fail(c, http.StatusForbidden, "无权删除该用户")
		return
	}
	if _, err := a.pool.Exec(c.Request.Context(), `DELETE FROM users WHERE id = $1`, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"deleted": true})
}

func (a *App) listAPIKeys(c *gin.Context) {
	p := auth.Current(c)
	prefix := p.OrgPath
	if p.IsSuperAdmin {
		prefix = "/"
	}
	rows, err := a.pool.Query(c.Request.Context(), `
		SELECT k.id, k.org_id, o.name, k.name, k.key_prefix, k.scopes, k.enabled, k.expires_at, k.last_used_at, k.created_at
		FROM org_api_keys k
		JOIN organizations o ON o.id = k.org_id
		WHERE o.path LIKE $1 || '%'
		ORDER BY k.id DESC
	`, prefix)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	list := make([]gin.H, 0)
	for rows.Next() {
		var id, orgID int64
		var orgName, name, keyPrefix string
		var scopes []string
		var enabled bool
		var expiresAt, lastUsedAt *time.Time
		var createdAt time.Time
		if err := rows.Scan(&id, &orgID, &orgName, &name, &keyPrefix, &scopes, &enabled, &expiresAt, &lastUsedAt, &createdAt); err == nil {
			list = append(list, gin.H{
				"id": id, "org_id": orgID, "org_name": orgName, "name": name,
				"key_prefix": keyPrefix, "scopes": scopes, "enabled": enabled,
				"expires_at": expiresAt, "last_used_at": lastUsedAt, "created_at": createdAt,
			})
		}
	}
	OK(c, list)
}

func (a *App) createAPIKey(c *gin.Context) {
	p := auth.Current(c)
	var req struct {
		OrgID     int64      `json:"org_id"`
		Name      string     `json:"name" binding:"required"`
		Scopes    []string   `json:"scopes"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "名称不能为空")
		return
	}
	orgID := p.OrgID
	if req.OrgID > 0 {
		orgID = req.OrgID
	}
	_, targetPath, err := lookupOrgPath(c.Request.Context(), a.pool, orgID)
	if err != nil || !p.CanAccessOrgPath(targetPath) {
		Fail(c, http.StatusForbidden, "目标组织无权操作")
		return
	}
	if len(req.Scopes) == 0 {
		req.Scopes = []string{"device:read", "location:read", "trajectory:read", "alarm:read", "geofence:read"}
	}
	rawKey, keyPrefix, keyHash, err := auth.GenerateAPIKey()
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	var createdBy *int64
	if p.UserID > 0 {
		createdBy = &p.UserID
	}
	var id int64
	if err := a.pool.QueryRow(c.Request.Context(), `
		INSERT INTO org_api_keys (org_id, name, key_prefix, key_hash, scopes, enabled, expires_at, created_by)
		VALUES ($1, $2, $3, $4, $5, TRUE, $6, $7)
		RETURNING id
	`, orgID, strings.TrimSpace(req.Name), keyPrefix, keyHash, req.Scopes, req.ExpiresAt, createdBy).Scan(&id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{
		"id":         id,
		"org_id":     orgID,
		"name":       req.Name,
		"key_prefix": keyPrefix,
		"api_key":    rawKey, // Shown once!
		"scopes":     req.Scopes,
	})
}

func (a *App) deleteAPIKey(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var orgPath string
	if err := a.pool.QueryRow(c.Request.Context(), `
		SELECT o.path FROM org_api_keys k JOIN organizations o ON o.id = k.org_id WHERE k.id = $1
	`, id).Scan(&orgPath); err != nil {
		Fail(c, http.StatusNotFound, "API Key 不存在")
		return
	}
	if !p.CanAccessOrgPath(orgPath) {
		Fail(c, http.StatusForbidden, "无权删除该 API Key")
		return
	}
	if _, err := a.pool.Exec(c.Request.Context(), `DELETE FROM org_api_keys WHERE id = $1`, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"deleted": true})
}
