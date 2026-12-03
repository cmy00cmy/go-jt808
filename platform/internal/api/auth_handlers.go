package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/auth"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/db"
	"github.com/gin-gonic/gin"
)

func (a *App) health(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	pgVer, postgisVer, err := db.PostGISVersion(ctx, a.pool)
	dbStatus := "ok"
	if err != nil {
		dbStatus = "error: " + err.Error()
	}

	var partCount int
	_ = a.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM pg_inherits i
		JOIN pg_class p ON p.oid = i.inhparent
		WHERE p.relname = 'device_locations'
	`).Scan(&partCount)

	totalDevices, onlineDevices := a.state.Stats("/")
	queued, written, dropped := a.writer.Metrics()

	OK(c, gin.H{
		"status":         "ok",
		"database":       dbStatus,
		"postgres":       pgVer,
		"postgis":        postgisVer,
		"partitions":     partCount,
		"devices_total":  totalDevices,
		"devices_online": onlineDevices,
		"ingest": gin.H{
			"auto_onboard": a.state.AutoOnboard(),
			"queued":       queued,
			"written":      written,
			"dropped":      dropped,
		},
		"mqtt": a.mqtt.Status(),
		"time": time.Now(),
	})
}

func (a *App) publicConfig(c *gin.Context) {
	ctx := c.Request.Context()
	mapCfg := map[string]any{
		"provider":       a.cfg.Map.Provider,
		"tianditu_token": a.cfg.Map.TiandituToken,
	}
	var raw []byte
	if err := a.pool.QueryRow(ctx, `SELECT value FROM system_settings WHERE key = 'map'`).Scan(&raw); err == nil {
		_ = json.Unmarshal(raw, &mapCfg)
	}
	OK(c, gin.H{
		"map":          mapCfg,
		"auto_onboard": a.state.AutoOnboard(),
		"mqtt_enabled": a.mqtt.Status().Enabled,
	})
}

func (a *App) login(c *gin.Context) {
	var req struct {
		Username string `json:"username" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "请输入用户名和密码")
		return
	}
	p, tok, exp, err := a.authSvc.Login(c.Request.Context(), req.Username, req.Password)
	if err != nil {
		Fail(c, http.StatusUnauthorized, err.Error())
		return
	}
	OK(c, gin.H{
		"token":      tok,
		"expires_at": exp,
		"user":       principalDTO(p),
	})
}

func (a *App) me(c *gin.Context) {
	p := auth.Current(c)
	OK(c, principalDTO(p))
}

func (a *App) changePassword(c *gin.Context) {
	p := auth.Current(c)
	if p.AuthType != auth.AuthTypeJWT || p.UserID == 0 {
		Fail(c, http.StatusBadRequest, "仅登录用户可修改密码")
		return
	}
	var req struct {
		OldPassword string `json:"old_password" binding:"required"`
		NewPassword string `json:"new_password" binding:"required,min=6"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "参数错误，新密码至少6位")
		return
	}
	var curHash string
	if err := a.pool.QueryRow(c.Request.Context(), `SELECT password_hash FROM users WHERE id = $1`, p.UserID).Scan(&curHash); err != nil {
		Fail(c, http.StatusNotFound, "用户不存在")
		return
	}
	if !auth.CheckPassword(curHash, req.OldPassword) {
		Fail(c, http.StatusBadRequest, "原密码不正确")
		return
	}
	newHash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		Fail(c, http.StatusInternalServerError, "密码加密失败")
		return
	}
	if _, err := a.pool.Exec(c.Request.Context(), `UPDATE users SET password_hash = $1, updated_at = NOW() WHERE id = $2`, newHash, p.UserID); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"updated": true})
}

func (a *App) getSettings(c *gin.Context) {
	ctx := c.Request.Context()
	mapCfg := map[string]any{
		"provider":       a.cfg.Map.Provider,
		"tianditu_token": a.cfg.Map.TiandituToken,
	}
	var raw []byte
	if err := a.pool.QueryRow(ctx, `SELECT value FROM system_settings WHERE key = 'map'`).Scan(&raw); err == nil {
		_ = json.Unmarshal(raw, &mapCfg)
	}
	OK(c, gin.H{
		"auto_onboard": a.state.AutoOnboard(),
		"map":          mapCfg,
		"mqtt":         a.mqtt.Status(),
	})
}

func (a *App) updateSettings(c *gin.Context) {
	var req struct {
		AutoOnboard   *bool   `json:"auto_onboard"`
		Provider      *string `json:"provider"`
		TiandituToken *string `json:"tianditu_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "无效参数")
		return
	}
	ctx := c.Request.Context()

	if req.AutoOnboard != nil {
		a.state.SetAutoOnboard(*req.AutoOnboard)
		b, _ := json.Marshal(map[string]any{"enabled": *req.AutoOnboard})
		_, err := a.pool.Exec(ctx, `
			INSERT INTO system_settings (key, value, updated_at) VALUES ('auto_onboard', $1::jsonb, NOW())
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()
		`, string(b))
		if err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if req.Provider != nil || req.TiandituToken != nil {
		cur := map[string]any{
			"provider":       a.cfg.Map.Provider,
			"tianditu_token": a.cfg.Map.TiandituToken,
		}
		var raw []byte
		if err := a.pool.QueryRow(ctx, `SELECT value FROM system_settings WHERE key = 'map'`).Scan(&raw); err == nil {
			_ = json.Unmarshal(raw, &cur)
		}
		if req.Provider != nil {
			cur["provider"] = *req.Provider
		}
		if req.TiandituToken != nil {
			cur["tianditu_token"] = *req.TiandituToken
		}
		b, _ := json.Marshal(cur)
		_, err := a.pool.Exec(ctx, `
			INSERT INTO system_settings (key, value, updated_at) VALUES ('map', $1::jsonb, NOW())
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()
		`, string(b))
		if err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	}

	a.getSettings(c)
}

func principalDTO(p *auth.Principal) gin.H {
	perms := make([]string, 0, len(p.Permissions))
	for k, ok := range p.Permissions {
		if ok {
			perms = append(perms, k)
		}
	}
	return gin.H{
		"user_id":        p.UserID,
		"username":       p.Username,
		"display_name":   p.DisplayName,
		"org_id":         p.OrgID,
		"org_name":       p.OrgName,
		"org_path":       p.OrgPath,
		"is_super_admin": p.IsSuperAdmin,
		"roles":          p.Roles,
		"permissions":    perms,
		"auth_type":      p.AuthType,
	}
}
