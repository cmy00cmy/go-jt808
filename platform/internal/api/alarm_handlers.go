package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/auth"
	"github.com/gin-gonic/gin"
)

func (a *App) listAlarms(c *gin.Context) {
	p := auth.Current(c)
	page, pageSize, offset := parsePage(c)
	reqOrgID, _ := strconv.ParseInt(c.Query("org_id"), 10, 64)
	orgPath, ok := effectiveOrgFilter(p, reqOrgID, a.pool, c.Request.Context())
	if !ok {
		Fail(c, http.StatusForbidden, "无权访问该组织")
		return
	}

	where := []string{"o.path LIKE $1 || '%'"}
	args := []any{orgPath}
	argIdx := 2

	if phone := strings.TrimSpace(c.Query("phone")); phone != "" {
		where = append(where, fmt.Sprintf("a.phone ILIKE $%d", argIdx))
		args = append(args, "%"+phone+"%")
		argIdx++
	}
	if src := strings.TrimSpace(c.Query("alarm_source")); src != "" {
		where = append(where, fmt.Sprintf("a.alarm_source = $%d", argIdx))
		args = append(args, src)
		argIdx++
	}
	if typ := strings.TrimSpace(c.Query("alarm_type")); typ != "" {
		where = append(where, fmt.Sprintf("a.alarm_type = $%d", argIdx))
		args = append(args, typ)
		argIdx++
	}
	if st := strings.TrimSpace(c.Query("status")); st == "0" || st == "1" {
		v, _ := strconv.Atoi(st)
		where = append(where, fmt.Sprintf("a.status = $%d", argIdx))
		args = append(args, v)
		argIdx++
	}
	if s := strings.TrimSpace(c.Query("start")); s != "" {
		if t, err := parseFlexibleTime(s); err == nil {
			where = append(where, fmt.Sprintf("a.gps_time >= $%d", argIdx))
			args = append(args, t)
			argIdx++
		}
	}
	if e := strings.TrimSpace(c.Query("end")); e != "" {
		if t, err := parseFlexibleTime(e); err == nil {
			where = append(where, fmt.Sprintf("a.gps_time <= $%d", argIdx))
			args = append(args, t)
			argIdx++
		}
	}

	whereSQL := strings.Join(where, " AND ")
	var total int64
	if err := a.pool.QueryRow(c.Request.Context(),
		"SELECT COUNT(*) FROM device_alarms a JOIN organizations o ON o.id = a.org_id WHERE "+whereSQL,
		args...,
	).Scan(&total); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}

	queryArgs := append(args, pageSize, offset)
	rows, err := a.pool.Query(c.Request.Context(), fmt.Sprintf(`
		SELECT a.id, a.device_id, a.org_id, o.name, a.phone, COALESCE(d.plate_no, ''),
		       a.alarm_source, a.alarm_type, a.alarm_flag, a.geofence_id, COALESCE(g.name, ''),
		       a.lng, a.lat, a.speed, a.gps_time, a.status, a.handled_by, a.handled_at, a.handle_remark,
		       a.detail, a.created_at
		FROM device_alarms a
		JOIN organizations o ON o.id = a.org_id
		LEFT JOIN devices d ON d.id = a.device_id
		LEFT JOIN geofences g ON g.id = a.geofence_id
		WHERE %s
		ORDER BY a.gps_time DESC, a.id DESC
		LIMIT $%d OFFSET $%d
	`, whereSQL, argIdx, argIdx+1), queryArgs...)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	items := make([]gin.H, 0)
	for rows.Next() {
		var (
			id, devID, orgID, flag int64
			orgName, phone, plate  string
			src, typ, gName        string
			handleRemark           string
			gfID, handledBy        *int64
			lng, lat, speed        float64
			gpsTime, createdAt     time.Time
			handledAt              *time.Time
			status                 int16
			detailBytes            []byte
		)
		if err := rows.Scan(
			&id, &devID, &orgID, &orgName, &phone, &plate,
			&src, &typ, &flag, &gfID, &gName,
			&lng, &lat, &speed, &gpsTime, &status, &handledBy, &handledAt, &handleRemark,
			&detailBytes, &createdAt,
		); err == nil {
			var detail any
			_ = json.Unmarshal(detailBytes, &detail)
			items = append(items, gin.H{
				"id": id, "device_id": devID, "org_id": orgID, "org_name": orgName,
				"phone": phone, "plate_no": plate, "alarm_source": src, "alarm_type": typ,
				"alarm_flag": flag, "geofence_id": gfID, "geofence_name": gName,
				"lng": lng, "lat": lat, "speed": speed, "gps_time": gpsTime,
				"status": status, "handled_by": handledBy, "handled_at": handledAt,
				"handle_remark": handleRemark, "detail": detail, "created_at": createdAt,
			})
		}
	}
	OK(c, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func (a *App) alarmStats(c *gin.Context) {
	p := auth.Current(c)
	prefix := p.OrgPath
	if p.IsSuperAdmin {
		prefix = "/"
	}
	var unhandled, todayTotal int64
	_ = a.pool.QueryRow(c.Request.Context(), `
		SELECT COUNT(*) FROM device_alarms a JOIN organizations o ON o.id = a.org_id
		WHERE o.path LIKE $1 || '%' AND a.status = 0
	`, prefix).Scan(&unhandled)
	_ = a.pool.QueryRow(c.Request.Context(), `
		SELECT COUNT(*) FROM device_alarms a JOIN organizations o ON o.id = a.org_id
		WHERE o.path LIKE $1 || '%' AND a.gps_time >= date_trunc('day', NOW())
	`, prefix).Scan(&todayTotal)

	rows, err := a.pool.Query(c.Request.Context(), `
		SELECT a.alarm_type, COUNT(*)
		FROM device_alarms a
		JOIN organizations o ON o.id = a.org_id
		WHERE o.path LIKE $1 || '%' AND a.status = 0
		GROUP BY a.alarm_type
		ORDER BY COUNT(*) DESC
	`, prefix)
	byType := make([]gin.H, 0)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var typ string
			var cnt int64
			if err := rows.Scan(&typ, &cnt); err == nil {
				byType = append(byType, gin.H{"alarm_type": typ, "count": cnt})
			}
		}
	}
	OK(c, gin.H{
		"unhandled":   unhandled,
		"today_total": todayTotal,
		"by_type":     byType,
	})
}

func (a *App) handleAlarm(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var orgPath string
	if err := a.pool.QueryRow(c.Request.Context(), `
		SELECT o.path FROM device_alarms a JOIN organizations o ON o.id = a.org_id WHERE a.id = $1
	`, id).Scan(&orgPath); err != nil {
		Fail(c, http.StatusNotFound, "告警记录不存在")
		return
	}
	if !p.CanAccessOrgPath(orgPath) {
		Fail(c, http.StatusForbidden, "无权处理该告警")
		return
	}
	var req struct {
		Remark string `json:"remark"`
	}
	_ = c.ShouldBindJSON(&req)
	var handledBy *int64
	if p.UserID > 0 {
		handledBy = &p.UserID
	}
	if _, err := a.pool.Exec(c.Request.Context(), `
		UPDATE device_alarms
		SET status = 1, handled_by = $1, handled_at = NOW(), handle_remark = $2
		WHERE id = $3
	`, handledBy, req.Remark, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"id": id, "status": 1})
}

func (a *App) batchHandleAlarms(c *gin.Context) {
	p := auth.Current(c)
	var req struct {
		IDs    []int64 `json:"ids" binding:"required"`
		Remark string  `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		Fail(c, http.StatusBadRequest, "请选择需要处理的告警 ID")
		return
	}
	prefix := p.OrgPath
	if p.IsSuperAdmin {
		prefix = "/"
	}
	var handledBy *int64
	if p.UserID > 0 {
		handledBy = &p.UserID
	}
	tag, err := a.pool.Exec(c.Request.Context(), `
		UPDATE device_alarms a
		SET status = 1, handled_by = $1, handled_at = NOW(), handle_remark = $2
		FROM organizations o
		WHERE a.org_id = o.id
		  AND o.path LIKE $3 || '%'
		  AND a.id = ANY($4)
	`, handledBy, req.Remark, prefix, req.IDs)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"updated": tag.RowsAffected()})
}
