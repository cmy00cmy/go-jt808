package db

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type permissionSeed struct {
	Code   string
	Name   string
	Module string
}

var defaultPermissions = []permissionSeed{
	{Code: "device:read", Name: "查看设备与实时位置", Module: "device"},
	{Code: "device:write", Name: "新增/编辑/删除设备及划拨组织", Module: "device"},
	{Code: "device:command", Name: "下发终端控制指令", Module: "device"},
	{Code: "location:read", Name: "查看实时监控与空间查车", Module: "location"},
	{Code: "trajectory:read", Name: "查询历史轨迹与回放", Module: "trajectory"},
	{Code: "alarm:read", Name: "查看告警记录", Module: "alarm"},
	{Code: "alarm:handle", Name: "处理与消警", Module: "alarm"},
	{Code: "geofence:read", Name: "查看电子围栏", Module: "geofence"},
	{Code: "geofence:write", Name: "创建/编辑/删除电子围栏", Module: "geofence"},
	{Code: "org:read", Name: "查看组织架构", Module: "system"},
	{Code: "org:write", Name: "管理组织架构", Module: "system"},
	{Code: "user:read", Name: "查看用户", Module: "system"},
	{Code: "user:write", Name: "管理用户", Module: "system"},
	{Code: "role:read", Name: "查看角色权限", Module: "system"},
	{Code: "role:write", Name: "管理角色权限", Module: "system"},
	{Code: "apikey:manage", Name: "管理组织 API Key", Module: "system"},
	{Code: "simulator:use", Name: "使用内置终端模拟器", Module: "simulator"},
	{Code: "system:config", Name: "修改系统运行配置", Module: "system"},
}

// SeedResult returns IDs created/loaded during initial database seeding.
type SeedResult struct {
	RootOrgID       int64
	RootOrgPath     string
	UnassignedOrgID int64
	UnassignedPath  string
}

// Seed idempotently populates root/unassigned organizations, permissions, built-in roles,
// default admin user, and runtime settings.
func Seed(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config) (*SeedResult, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin seed tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 1. Root organization
	var rootID int64
	var rootPath string
	err = tx.QueryRow(ctx, `SELECT id, path FROM organizations WHERE code = 'root'`).Scan(&rootID, &rootPath)
	if err != nil {
		if err := tx.QueryRow(ctx, `
			INSERT INTO organizations (parent_id, name, code, path, is_default_unassigned)
			VALUES (NULL, '驭浪总平台', 'root', '/pending/', FALSE)
			RETURNING id
		`).Scan(&rootID); err != nil {
			return nil, fmt.Errorf("insert root org: %w", err)
		}
		rootPath = fmt.Sprintf("/%d/", rootID)
		if _, err := tx.Exec(ctx, `UPDATE organizations SET path = $1 WHERE id = $2`, rootPath, rootID); err != nil {
			return nil, fmt.Errorf("update root org path: %w", err)
		}
	}

	// 2. Default unassigned organization
	var unassignedID int64
	var unassignedPath string
	err = tx.QueryRow(ctx, `SELECT id, path FROM organizations WHERE is_default_unassigned = TRUE LIMIT 1`).Scan(&unassignedID, &unassignedPath)
	if err != nil {
		if err := tx.QueryRow(ctx, `
			INSERT INTO organizations (parent_id, name, code, path, is_default_unassigned)
			VALUES ($1, '待分配设备池', 'unassigned', '/pending/', TRUE)
			RETURNING id
		`, rootID).Scan(&unassignedID); err != nil {
			return nil, fmt.Errorf("insert unassigned org: %w", err)
		}
		unassignedPath = fmt.Sprintf("%s%d/", rootPath, unassignedID)
		if _, err := tx.Exec(ctx, `UPDATE organizations SET path = $1 WHERE id = $2`, unassignedPath, unassignedID); err != nil {
			return nil, fmt.Errorf("update unassigned org path: %w", err)
		}
	}

	// 3. Permissions catalog
	permIDs := make(map[string]int64, len(defaultPermissions))
	for _, p := range defaultPermissions {
		var pid int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO permissions (code, name, module)
			VALUES ($1, $2, $3)
			ON CONFLICT (code) DO UPDATE SET name = EXCLUDED.name, module = EXCLUDED.module
			RETURNING id
		`, p.Code, p.Name, p.Module).Scan(&pid); err != nil {
			return nil, fmt.Errorf("upsert permission %s: %w", p.Code, err)
		}
		permIDs[p.Code] = pid
	}

	// 4. Built-in roles
	roleDefs := []struct {
		Code  string
		Name  string
		Desc  string
		Perms []string
	}{
		{
			Code: "super_admin",
			Name: "超级管理员",
			Desc: "拥有全平台组织、设备、权限及系统设置完全权限",
			Perms: func() []string {
				out := make([]string, 0, len(defaultPermissions))
				for _, p := range defaultPermissions {
					out = append(out, p.Code)
				}
				return out
			}(),
		},
		{
			Code: "org_dispatcher",
			Name: "组织调度员",
			Desc: "管理所属组织及下级车队设备、围栏、告警与指令下发",
			Perms: []string{
				"device:read", "device:write", "device:command",
				"location:read", "trajectory:read",
				"alarm:read", "alarm:handle",
				"geofence:read", "geofence:write",
				"org:read", "user:read", "apikey:manage", "simulator:use",
			},
		},
		{
			Code: "org_observer",
			Name: "只读观察员",
			Desc: "仅查看所属组织及下级设备实时位置、轨迹、围栏与告警",
			Perms: []string{
				"device:read", "location:read", "trajectory:read",
				"alarm:read", "geofence:read", "org:read",
			},
		},
	}

	roleIDs := make(map[string]int64, len(roleDefs))
	for _, r := range roleDefs {
		var rid int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO roles (org_id, code, name, description, is_system)
			VALUES (NULL, $1, $2, $3, TRUE)
			ON CONFLICT (code) DO UPDATE SET name = EXCLUDED.name, description = EXCLUDED.description
			RETURNING id
		`, r.Code, r.Name, r.Desc).Scan(&rid); err != nil {
			return nil, fmt.Errorf("upsert role %s: %w", r.Code, err)
		}
		roleIDs[r.Code] = rid
		for _, pCode := range r.Perms {
			if pid, ok := permIDs[pCode]; ok {
				if _, err := tx.Exec(ctx, `
					INSERT INTO role_permissions (role_id, permission_id)
					VALUES ($1, $2) ON CONFLICT DO NOTHING
				`, rid, pid); err != nil {
					return nil, fmt.Errorf("grant %s to %s: %w", pCode, r.Code, err)
				}
			}
		}
	}

	// 5. Default admin user
	var existingUserID int64
	err = tx.QueryRow(ctx, `SELECT id FROM users WHERE username = $1`, cfg.Auth.DefaultAdminUsername).Scan(&existingUserID)
	if err != nil {
		hashBytes, err := bcrypt.GenerateFromPassword([]byte(cfg.Auth.DefaultAdminPassword), bcrypt.DefaultCost)
		if err != nil {
			return nil, fmt.Errorf("hash default admin password: %w", err)
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO users (org_id, username, password_hash, display_name, status)
			VALUES ($1, $2, $3, '平台管理员', 1)
			RETURNING id
		`, rootID, cfg.Auth.DefaultAdminUsername, string(hashBytes)).Scan(&existingUserID); err != nil {
			return nil, fmt.Errorf("insert default admin user: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO user_roles (user_id, role_id)
		VALUES ($1, $2) ON CONFLICT DO NOTHING
	`, existingUserID, roleIDs["super_admin"]); err != nil {
		return nil, fmt.Errorf("assign super_admin role: %w", err)
	}

	// 6. Seed default runtime settings if missing
	autoOnboardJSON, _ := json.Marshal(map[string]any{"enabled": cfg.Ingest.AutoOnboard})
	if _, err := tx.Exec(ctx, `
		INSERT INTO system_settings (key, value) VALUES ('auto_onboard', $1::jsonb)
		ON CONFLICT (key) DO NOTHING
	`, string(autoOnboardJSON)); err != nil {
		return nil, fmt.Errorf("seed auto_onboard setting: %w", err)
	}
	mapJSON, _ := json.Marshal(map[string]any{
		"provider":       cfg.Map.Provider,
		"tianditu_token": cfg.Map.TiandituToken,
	})
	if _, err := tx.Exec(ctx, `
		INSERT INTO system_settings (key, value) VALUES ('map', $1::jsonb)
		ON CONFLICT (key) DO NOTHING
	`, string(mapJSON)); err != nil {
		return nil, fmt.Errorf("seed map setting: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit seed tx: %w", err)
	}

	return &SeedResult{
		RootOrgID:       rootID,
		RootOrgPath:     rootPath,
		UnassignedOrgID: unassignedID,
		UnassignedPath:  unassignedPath,
	}, nil
}
