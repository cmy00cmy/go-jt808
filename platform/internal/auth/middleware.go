package auth

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const principalCtxKey = "yulang_principal"

// Current returns the authenticated Principal stored in Gin context.
func Current(c *gin.Context) *Principal {
	v, ok := c.Get(principalCtxKey)
	if !ok {
		return nil
	}
	p, _ := v.(*Principal)
	return p
}

// Authenticate validates either Authorization Bearer JWT, X-API-Key, or ?token= (for WebSocket).
func (s *Service) Authenticate() gin.HandlerFunc {
	return func(c *gin.Context) {
		var (
			p   *Principal
			err error
		)

		apiKey := strings.TrimSpace(c.GetHeader("X-API-Key"))
		if apiKey == "" {
			apiKey = strings.TrimSpace(c.Query("api_key"))
		}
		if apiKey != "" {
			p, err = s.ResolveAPIKey(c.Request.Context(), apiKey)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "message": err.Error()})
				return
			}
			c.Set(principalCtxKey, p)
			c.Next()
			return
		}

		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		var token string
		if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
			token = strings.TrimSpace(authHeader[7:])
		} else {
			token = strings.TrimSpace(c.Query("token"))
		}
		if token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "未提供认证凭证"})
			return
		}

		uid, err := s.ParseToken(token)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "登录凭证无效或已过期"})
			return
		}
		p, err = s.LoadUserPrincipal(c.Request.Context(), uid)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "message": err.Error()})
			return
		}
		c.Set(principalCtxKey, p)
		c.Next()
	}
}

// RequirePerm checks that the current Principal owns the required permission code.
func RequirePerm(perm string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := Current(c)
		if p == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "未认证"})
			return
		}
		if !p.HasPerm(perm) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": 403, "message": "缺少权限: " + perm})
			return
		}
		c.Next()
	}
}

// RequireSuperAdmin restricts access to super_admin principals.
func RequireSuperAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := Current(c)
		if p == nil || !p.IsSuperAdmin {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": 403, "message": "仅超级管理员可操作"})
			return
		}
		c.Next()
	}
}
