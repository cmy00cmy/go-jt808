package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/auth"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Envelope{
		Code:    0,
		Message: "ok",
		Data:    data,
	})
}

func Fail(c *gin.Context, httpStatus int, msg string) {
	c.JSON(httpStatus, Envelope{
		Code:    httpStatus,
		Message: msg,
	})
}

func parsePage(c *gin.Context) (page int, pageSize int, offset int) {
	page, _ = strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ = strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	offset = (page - 1) * pageSize
	return page, pageSize, offset
}

func lookupOrgPath(ctx context.Context, pool *pgxpool.Pool, orgID int64) (string, string, error) {
	var name, path string
	err := pool.QueryRow(ctx, `SELECT name, path FROM organizations WHERE id = $1`, orgID).Scan(&name, &path)
	return name, path, err
}

func effectiveOrgFilter(p *auth.Principal, requestedOrgID int64, pool *pgxpool.Pool, ctx context.Context) (string, bool) {
	if requestedOrgID > 0 {
		_, reqPath, err := lookupOrgPath(ctx, pool, requestedOrgID)
		if err != nil {
			return "", false
		}
		if !p.CanAccessOrgPath(reqPath) {
			return "", false
		}
		return reqPath, true
	}
	if p.IsSuperAdmin {
		return "/", true
	}
	return p.OrgPath, true
}
