package api

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/auth"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/ingest"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/trajectory"
	"github.com/gin-gonic/gin"
)

func (a *App) listDevices(c *gin.Context) {
	p := auth.Current(c)
	page, pageSize, offset := parsePage(c)
	reqOrgID, _ := strconv.ParseInt(c.Query("org_id"), 10, 64)
	orgPath, ok := effectiveOrgFilter(p, reqOrgID, a.pool, c.Request.Context())
	if !ok {
		Fail(c, http.StatusForbidden, "无权访问该组织")
		return
	}
	keyword := strings.TrimSpace(c.Query("keyword"))
	onlineQ := strings.TrimSpace(c.Query("online"))

	where := []string{"o.path LIKE $1 || '%'"}
	args := []any{orgPath}
	argIdx := 2

	if keyword != "" {
		where = append(where, fmt.Sprintf("(d.phone ILIKE $%d OR d.plate_no ILIKE $%d OR d.alias ILIKE $%d OR d.terminal_id ILIKE $%d)", argIdx, argIdx, argIdx, argIdx))
		args = append(args, "%"+keyword+"%")
		argIdx++
	}
	if onlineQ == "true" || onlineQ == "false" {
		where = append(where, fmt.Sprintf("d.online = $%d", argIdx))
		args = append(args, onlineQ == "true")
		argIdx++
	}

	whereSQL := strings.Join(where, " AND ")
	var total int64
	if err := a.pool.QueryRow(c.Request.Context(),
		"SELECT COUNT(*) FROM devices d JOIN organizations o ON o.id = d.org_id WHERE "+whereSQL,
		args...,
	).Scan(&total); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}

	queryArgs := append(args, pageSize, offset)
	rows, err := a.pool.Query(c.Request.Context(), fmt.Sprintf(`
		SELECT d.id, d.org_id, o.name, o.path, d.phone, d.terminal_id, d.plate_no, d.plate_color,
		       d.alias, d.manufacturer_id, d.terminal_model, d.protocol_version, d.auth_code,
		       d.online, d.last_online_at, d.last_offline_at, d.last_gps_time, d.last_lng, d.last_lat,
		       d.last_altitude, d.last_speed, d.last_direction, d.last_alarm_sign, d.last_status_sign,
		       d.last_acc, d.last_mileage, d.remark, d.created_at, d.updated_at
		FROM devices d
		JOIN organizations o ON o.id = d.org_id
		WHERE %s
		ORDER BY d.online DESC, d.updated_at DESC, d.id DESC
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
			id, orgID, alarmSign, statusSign int64
			orgName, orgPathVal, phone       string
			terminalID, plateNo, alias       string
			mfgID, termModel, authCode       string
			remark                           string
			plateColor, protoVer             int16
			online, acc                      bool
			alt, dir                         int
			speed, mileage                   float64
			lastLng, lastLat                 *float64
			lastOn, lastOff, lastGPS         *time.Time
			createdAt, updatedAt             time.Time
		)
		if err := rows.Scan(
			&id, &orgID, &orgName, &orgPathVal, &phone, &terminalID, &plateNo, &plateColor,
			&alias, &mfgID, &termModel, &protoVer, &authCode,
			&online, &lastOn, &lastOff, &lastGPS, &lastLng, &lastLat,
			&alt, &speed, &dir, &alarmSign, &statusSign,
			&acc, &mileage, &remark, &createdAt, &updatedAt,
		); err == nil {
			items = append(items, gin.H{
				"id": id, "org_id": orgID, "org_name": orgName, "org_path": orgPathVal,
				"phone": phone, "terminal_id": terminalID, "plate_no": plateNo, "plate_color": plateColor,
				"alias": alias, "manufacturer_id": mfgID, "terminal_model": termModel,
				"protocol_version": protoVer, "auth_code": authCode,
				"online": online, "last_online_at": lastOn, "last_offline_at": lastOff,
				"last_gps_time": lastGPS, "last_lng": lastLng, "last_lat": lastLat,
				"last_altitude": alt, "last_speed": speed, "last_direction": dir,
				"last_alarm_sign": alarmSign, "last_status_sign": statusSign,
				"last_acc": acc, "last_mileage": mileage, "remark": remark,
				"created_at": createdAt, "updated_at": updatedAt,
			})
		}
	}

	OK(c, gin.H{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

func (a *App) getDevice(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var phone, orgPath string
	if err := a.pool.QueryRow(c.Request.Context(), `
		SELECT d.phone, o.path FROM devices d JOIN organizations o ON o.id = d.org_id WHERE d.id = $1
	`, id).Scan(&phone, &orgPath); err != nil {
		Fail(c, http.StatusNotFound, "设备不存在")
		return
	}
	if !p.CanAccessOrgPath(orgPath) {
		Fail(c, http.StatusForbidden, "无权查看该设备")
		return
	}
	if snap, ok := a.state.Get(phone); ok {
		OK(c, snap)
		return
	}
	Fail(c, http.StatusNotFound, "设备不存在")
}

func (a *App) createDevice(c *gin.Context) {
	p := auth.Current(c)
	var req struct {
		OrgID           int64  `json:"org_id"`
		Phone           string `json:"phone" binding:"required"`
		TerminalID      string `json:"terminal_id"`
		PlateNo         string `json:"plate_no"`
		PlateColor      int16  `json:"plate_color"`
		Alias           string `json:"alias"`
		ProtocolVersion int16  `json:"protocol_version"`
		AuthCode        string `json:"auth_code"`
		Remark          string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "设备手机号不能为空")
		return
	}
	orgID := p.OrgID
	if req.OrgID > 0 {
		orgID = req.OrgID
	}
	orgName, orgPath, err := lookupOrgPath(c.Request.Context(), a.pool, orgID)
	if err != nil || !p.CanAccessOrgPath(orgPath) {
		Fail(c, http.StatusForbidden, "目标组织无权操作")
		return
	}
	phone := strings.TrimSpace(req.Phone)
	if req.ProtocolVersion == 0 {
		req.ProtocolVersion = 2
	}
	if req.AuthCode == "" {
		req.AuthCode = phone
	}

	var id int64
	err = a.pool.QueryRow(c.Request.Context(), `
		INSERT INTO devices (org_id, phone, terminal_id, plate_no, plate_color, alias, protocol_version, auth_code, remark)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id
	`, orgID, phone, req.TerminalID, req.PlateNo, req.PlateColor, req.Alias, req.ProtocolVersion, req.AuthCode, req.Remark).Scan(&id)
	if err != nil {
		Fail(c, http.StatusBadRequest, "创建设备失败（手机号可能已存在）: "+err.Error())
		return
	}

	snap := ingest.DeviceSnapshot{
		ID:              id,
		OrgID:           orgID,
		OrgName:         orgName,
		OrgPath:         orgPath,
		Phone:           phone,
		TerminalID:      req.TerminalID,
		PlateNo:         req.PlateNo,
		PlateColor:      req.PlateColor,
		Alias:           req.Alias,
		ProtocolVersion: req.ProtocolVersion,
		AuthCode:        req.AuthCode,
		Remark:          req.Remark,
	}
	a.state.Upsert(snap)
	OK(c, snap)
}

func (a *App) updateDevice(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var phone, curOrgPath string
	if err := a.pool.QueryRow(c.Request.Context(), `
		SELECT d.phone, o.path FROM devices d JOIN organizations o ON o.id = d.org_id WHERE d.id = $1
	`, id).Scan(&phone, &curOrgPath); err != nil {
		Fail(c, http.StatusNotFound, "设备不存在")
		return
	}
	if !p.CanAccessOrgPath(curOrgPath) {
		Fail(c, http.StatusForbidden, "无权编辑该设备")
		return
	}

	var req struct {
		OrgID           int64  `json:"org_id"`
		TerminalID      string `json:"terminal_id"`
		PlateNo         string `json:"plate_no"`
		PlateColor      int16  `json:"plate_color"`
		Alias           string `json:"alias"`
		ProtocolVersion int16  `json:"protocol_version"`
		AuthCode        string `json:"auth_code"`
		Remark          string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.ProtocolVersion == 0 {
		req.ProtocolVersion = 2
	}

	var orgName, orgPath string
	if req.OrgID > 0 {
		var err error
		orgName, orgPath, err = lookupOrgPath(c.Request.Context(), a.pool, req.OrgID)
		if err != nil || !p.CanAccessOrgPath(orgPath) {
			Fail(c, http.StatusForbidden, "目标组织无权操作")
			return
		}
		_, err = a.pool.Exec(c.Request.Context(), `
			UPDATE devices
			SET org_id = $1, terminal_id = $2, plate_no = $3, plate_color = $4, alias = $5,
			    protocol_version = $6, auth_code = $7, remark = $8, updated_at = NOW()
			WHERE id = $9
		`, req.OrgID, req.TerminalID, req.PlateNo, req.PlateColor, req.Alias, req.ProtocolVersion, req.AuthCode, req.Remark, id)
		if err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		_, err := a.pool.Exec(c.Request.Context(), `
			UPDATE devices
			SET terminal_id = $1, plate_no = $2, plate_color = $3, alias = $4,
			    protocol_version = $5, auth_code = $6, remark = $7, updated_at = NOW()
			WHERE id = $8
		`, req.TerminalID, req.PlateNo, req.PlateColor, req.Alias, req.ProtocolVersion, req.AuthCode, req.Remark, id)
		if err != nil {
			Fail(c, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if snap, ok := a.state.Get(phone); ok {
		snap.TerminalID = req.TerminalID
		snap.PlateNo = req.PlateNo
		snap.PlateColor = req.PlateColor
		snap.Alias = req.Alias
		snap.ProtocolVersion = req.ProtocolVersion
		snap.AuthCode = req.AuthCode
		snap.Remark = req.Remark
		if req.OrgID > 0 {
			snap.OrgID = req.OrgID
			snap.OrgName = orgName
			snap.OrgPath = orgPath
		}
		a.state.Upsert(snap)
	}
	OK(c, gin.H{"id": id})
}

func (a *App) assignDeviceOrg(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var phone, curOrgPath string
	if err := a.pool.QueryRow(c.Request.Context(), `
		SELECT d.phone, o.path FROM devices d JOIN organizations o ON o.id = d.org_id WHERE d.id = $1
	`, id).Scan(&phone, &curOrgPath); err != nil {
		Fail(c, http.StatusNotFound, "设备不存在")
		return
	}
	if !p.CanAccessOrgPath(curOrgPath) {
		Fail(c, http.StatusForbidden, "无权操作该设备")
		return
	}
	var req struct {
		OrgID int64 `json:"org_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "请选择目标组织")
		return
	}
	orgName, orgPath, err := lookupOrgPath(c.Request.Context(), a.pool, req.OrgID)
	if err != nil || !p.CanAccessOrgPath(orgPath) {
		Fail(c, http.StatusForbidden, "无权划拨到该组织")
		return
	}
	if _, err := a.pool.Exec(c.Request.Context(), `UPDATE devices SET org_id = $1, updated_at = NOW() WHERE id = $2`, req.OrgID, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	a.state.UpdateOrg(phone, req.OrgID, orgName, orgPath)
	OK(c, gin.H{"id": id, "org_id": req.OrgID, "org_name": orgName})
}

func (a *App) deleteDevice(c *gin.Context) {
	p := auth.Current(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var phone, orgPath string
	if err := a.pool.QueryRow(c.Request.Context(), `
		SELECT d.phone, o.path FROM devices d JOIN organizations o ON o.id = d.org_id WHERE d.id = $1
	`, id).Scan(&phone, &orgPath); err != nil {
		Fail(c, http.StatusNotFound, "设备不存在")
		return
	}
	if !p.CanAccessOrgPath(orgPath) {
		Fail(c, http.StatusForbidden, "无权删除该设备")
		return
	}
	if _, err := a.pool.Exec(c.Request.Context(), `DELETE FROM devices WHERE id = $1`, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	a.state.Delete(phone)
	OK(c, gin.H{"deleted": true})
}

func (a *App) realtimeDevices(c *gin.Context) {
	p := auth.Current(c)
	reqOrgID, _ := strconv.ParseInt(c.Query("org_id"), 10, 64)
	orgPath, ok := effectiveOrgFilter(p, reqOrgID, a.pool, c.Request.Context())
	if !ok {
		Fail(c, http.StatusForbidden, "无权访问该组织")
		return
	}

	var onlinePtr *bool
	if o := strings.TrimSpace(c.Query("online")); o == "true" || o == "false" {
		val := o == "true"
		onlinePtr = &val
	}
	keyword := c.Query("keyword")
	items := a.state.ListByOrgPath(orgPath, onlinePtr, keyword)
	sort.Slice(items, func(i, j int) bool {
		if items[i].Online != items[j].Online {
			return items[i].Online
		}
		return items[i].ID > items[j].ID
	})
	total, online := a.state.Stats(orgPath)
	OK(c, gin.H{
		"total":  total,
		"online": online,
		"items":  items,
	})
}

func (a *App) deviceTrajectory(c *gin.Context) {
	p := auth.Current(c)
	phone := strings.TrimSpace(c.Param("id"))
	var orgPath string
	if err := a.pool.QueryRow(c.Request.Context(), `
		SELECT o.path FROM devices d JOIN organizations o ON o.id = d.org_id WHERE d.phone = $1
	`, phone).Scan(&orgPath); err != nil {
		Fail(c, http.StatusNotFound, "设备不存在")
		return
	}
	if !p.CanAccessOrgPath(orgPath) {
		Fail(c, http.StatusForbidden, "无权查看该设备轨迹")
		return
	}

	now := time.Now()
	start := now.Add(-24 * time.Hour)
	end := now
	if raw := strings.TrimSpace(c.Query("start")); raw != "" {
		if t, err := parseFlexibleTime(raw); err == nil {
			start = t
		} else {
			Fail(c, http.StatusBadRequest, "start 时间格式无效，请使用 RFC3339 或 YYYY-MM-DD HH:MM:SS")
			return
		}
	}
	if raw := strings.TrimSpace(c.Query("end")); raw != "" {
		if t, err := parseFlexibleTime(raw); err == nil {
			end = t
		} else {
			Fail(c, http.StatusBadRequest, "end 时间格式无效，请使用 RFC3339 或 YYYY-MM-DD HH:MM:SS")
			return
		}
	}
	maxPoints, _ := strconv.Atoi(c.DefaultQuery("max_points", "2000"))
	minStopSec, _ := strconv.ParseInt(c.DefaultQuery("min_stop_sec", "180"), 10, 64)

	res, err := trajectory.Query(c.Request.Context(), a.pool, phone, trajectory.QueryOptions{
		Start:      start,
		End:        end,
		MaxPoints:  maxPoints,
		MinStopSec: minStopSec,
	})
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, res)
}

func parseFlexibleTime(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", raw, loc); err == nil {
		return t, nil
	}
	return time.ParseInLocation("2006-01-02", raw, loc)
}
