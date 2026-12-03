package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/auth"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/ingest"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/jt808server"
	"github.com/cuteLittleDevil/go-jt808/protocol/model"
	"github.com/cuteLittleDevil/go-jt808/service"
	"github.com/cuteLittleDevil/go-jt808/shared/consts"
	"github.com/gin-gonic/gin"
)

func (a *App) requireDeviceForCommand(c *gin.Context) (ingest.DeviceSnapshot, bool) {
	p := auth.Current(c)
	phone := strings.TrimSpace(c.Param("id"))
	snap, ok := a.state.Get(phone)
	if !ok {
		Fail(c, http.StatusNotFound, "设备不存在")
		return ingest.DeviceSnapshot{}, false
	}
	if !p.CanAccessOrgPath(snap.OrgPath) {
		Fail(c, http.StatusForbidden, "无权向该设备下发指令")
		return ingest.DeviceSnapshot{}, false
	}
	return snap, true
}

func (a *App) persistCommandLog(
	ctx context.Context,
	p *auth.Principal,
	snap ingest.DeviceSnapshot,
	cmdCode, cmdName string,
	reqPayload, respPayload any,
	status, errMsg string,
) int64 {
	reqBytes, _ := json.Marshal(reqPayload)
	respBytes, _ := json.Marshal(respPayload)
	if len(reqBytes) == 0 {
		reqBytes = []byte("{}")
	}
	if len(respBytes) == 0 {
		respBytes = []byte("{}")
	}
	var opID *int64
	if p.UserID > 0 {
		opID = &p.UserID
	}
	var respondedAt *time.Time
	if status == "success" {
		now := time.Now()
		respondedAt = &now
	}
	var id int64
	_ = a.pool.QueryRow(ctx, `
		INSERT INTO device_commands
		(device_id, org_id, phone, command_code, command_name, request_payload, response_payload, status, error_msg, operator_id, operator_name, responded_at)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9, $10, $11, $12)
		RETURNING id
	`, snap.ID, snap.OrgID, snap.Phone, cmdCode, cmdName, string(reqBytes), string(respBytes),
		status, errMsg, opID, p.Username, respondedAt).Scan(&id)
	return id
}

func classifyCommandError(err error) string {
	if err == nil {
		return "success"
	}
	if errors.Is(err, service.ErrNotExistKey) {
		return "offline"
	}
	if errors.Is(err, service.ErrWriteDataOverTime) {
		return "timeout"
	}
	return "error"
}

func (a *App) cmdQueryLocation(c *gin.Context) {
	snap, ok := a.requireDeviceForCommand(c)
	if !ok {
		return
	}
	p := auth.Current(c)
	p8201 := &model.P0x8201{}
	reply := a.jt808.SendActiveMessage(snap.Phone, consts.P8201QueryLocation, p8201.Encode(), 5*time.Second)

	if reply.ExtensionFields.Err != nil {
		st := classifyCommandError(reply.ExtensionFields.Err)
		errMsg := reply.ExtensionFields.Err.Error()
		logID := a.persistCommandLog(c.Request.Context(), p, snap, "0x8201", "点名查询位置", map[string]any{}, map[string]any{}, st, errMsg)
		Fail(c, http.StatusBadGateway, fmt.Sprintf("指令下发失败(%s): %s (log_id=%d)", st, errMsg, logID))
		return
	}

	var t0201 model.T0x0201
	if err := t0201.Parse(reply.JTMessage); err != nil {
		logID := a.persistCommandLog(c.Request.Context(), p, snap, "0x8201", "点名查询位置", map[string]any{}, map[string]any{}, "error", err.Error())
		Fail(c, http.StatusBadGateway, fmt.Sprintf("解析 0x0201 失败: %v (log_id=%d)", err, logID))
		return
	}
	lng, lat := jt808server.DecodeCoordinates(t0201.Longitude, t0201.Latitude, t0201.StatusSignDetails)
	resp := gin.H{
		"serial_number": t0201.RespondSerialNumber,
		"lng":           lng,
		"lat":           lat,
		"speed":         float64(t0201.Speed) / 10.0,
		"direction":     t0201.Direction,
		"altitude":      t0201.Altitude,
		"date_time":     t0201.DateTime,
		"alarm_sign":    t0201.AlarmSign,
		"status_sign":   t0201.StatusSign,
	}
	logID := a.persistCommandLog(c.Request.Context(), p, snap, "0x8201", "点名查询位置", map[string]any{}, resp, "success", "")
	resp["command_log_id"] = logID
	OK(c, resp)
}

func (a *App) cmdSendText(c *gin.Context) {
	snap, ok := a.requireDeviceForCommand(c)
	if !ok {
		return
	}
	var req struct {
		Text              string `json:"text" binding:"required"`
		Urgent            bool   `json:"urgent"`
		Display           bool   `json:"display"`
		TTS               bool   `json:"tts"`
		AdvertisingScreen bool   `json:"advertising_screen"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, "文本内容不能为空")
		return
	}
	if !req.Urgent && !req.Display && !req.TTS && !req.AdvertisingScreen {
		req.Display = true
	}

	p8300 := &model.P0x8300{
		Text: req.Text,
		P0x8300TextFlagDetails: model.P0x8300TextFlagDetails{
			Urgent:            req.Urgent,
			Display:           req.Display,
			TTS:               req.TTS,
			AdvertisingScreen: req.AdvertisingScreen,
		},
	}
	p := auth.Current(c)
	reply := a.jt808.SendActiveMessage(snap.Phone, consts.P8300TextInfoDistribution, p8300.Encode(), 5*time.Second)

	if reply.ExtensionFields.Err != nil {
		st := classifyCommandError(reply.ExtensionFields.Err)
		errMsg := reply.ExtensionFields.Err.Error()
		logID := a.persistCommandLog(c.Request.Context(), p, snap, "0x8300", "下发文本信息", req, map[string]any{}, st, errMsg)
		Fail(c, http.StatusBadGateway, fmt.Sprintf("指令下发失败(%s): %s (log_id=%d)", st, errMsg, logID))
		return
	}

	var t0001 model.T0x0001
	_ = t0001.Parse(reply.JTMessage)
	resp := gin.H{
		"serial_number": t0001.SerialNumber,
		"reply_id":      fmt.Sprintf("0x%04x", t0001.ID),
		"result":        t0001.Result,
	}
	logID := a.persistCommandLog(c.Request.Context(), p, snap, "0x8300", "下发文本信息", req, resp, "success", "")
	resp["command_log_id"] = logID
	OK(c, resp)
}

func (a *App) cmdQueryParams(c *gin.Context) {
	snap, ok := a.requireDeviceForCommand(c)
	if !ok {
		return
	}
	p := auth.Current(c)
	p8104 := &model.P0x8104{}
	reply := a.jt808.SendActiveMessage(snap.Phone, consts.P8104QueryTerminalParams, p8104.Encode(), 5*time.Second)

	if reply.ExtensionFields.Err != nil {
		st := classifyCommandError(reply.ExtensionFields.Err)
		errMsg := reply.ExtensionFields.Err.Error()
		logID := a.persistCommandLog(c.Request.Context(), p, snap, "0x8104", "查询终端参数", map[string]any{}, map[string]any{}, st, errMsg)
		Fail(c, http.StatusBadGateway, fmt.Sprintf("指令下发失败(%s): %s (log_id=%d)", st, errMsg, logID))
		return
	}

	var t0104 model.T0x0104
	if err := t0104.Parse(reply.JTMessage); err != nil {
		logID := a.persistCommandLog(c.Request.Context(), p, snap, "0x8104", "查询终端参数", map[string]any{}, map[string]any{}, "error", err.Error())
		Fail(c, http.StatusBadGateway, fmt.Sprintf("解析 0x0104 失败: %v (log_id=%d)", err, logID))
		return
	}
	resp := gin.H{
		"serial_number":  t0104.RespondSerialNumber,
		"param_count":    t0104.RespondParamCount,
		"params":         t0104.TerminalParamDetails,
	}
	logID := a.persistCommandLog(c.Request.Context(), p, snap, "0x8104", "查询终端参数", map[string]any{}, resp, "success", "")
	resp["command_log_id"] = logID
	OK(c, resp)
}

func (a *App) cmdSetParams(c *gin.Context) {
	snap, ok := a.requireDeviceForCommand(c)
	if !ok {
		return
	}
	var req struct {
		HeartbeatIntervalSec *uint32 `json:"heartbeat_interval_sec"`
		TCPTimeoutSec        *uint32 `json:"tcp_timeout_sec"`
		ReportIntervalSec    *uint32 `json:"report_interval_sec"`
		MaxSpeedKmh          *uint32 `json:"max_speed_kmh"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}

	var details model.TerminalParamDetails
	var count uint8
	if req.HeartbeatIntervalSec != nil {
		details.T0x001HeartbeatInterval = model.ParamContent[uint32]{ID: 0x001, Len: 4, Value: *req.HeartbeatIntervalSec}
		count++
	}
	if req.TCPTimeoutSec != nil {
		details.T0x002TCPRespondOverTime = model.ParamContent[uint32]{ID: 0x002, Len: 4, Value: *req.TCPTimeoutSec}
		count++
	}
	if req.ReportIntervalSec != nil {
		details.T0x029DefaultReportingTimeInterval = model.ParamContent[uint32]{ID: 0x029, Len: 4, Value: *req.ReportIntervalSec}
		count++
	}
	if req.MaxSpeedKmh != nil {
		details.T0x055MaxSpeed = model.ParamContent[uint32]{ID: 0x055, Len: 4, Value: *req.MaxSpeedKmh}
		count++
	}
	if count == 0 {
		Fail(c, http.StatusBadRequest, "请至少指定一项需要设置的终端参数")
		return
	}

	p8103 := &model.P0x8103{
		ParamTotal:           count,
		TerminalParamDetails: details,
	}
	p := auth.Current(c)
	reply := a.jt808.SendActiveMessage(snap.Phone, consts.P8103SetTerminalParams, p8103.Encode(), 5*time.Second)

	if reply.ExtensionFields.Err != nil {
		st := classifyCommandError(reply.ExtensionFields.Err)
		errMsg := reply.ExtensionFields.Err.Error()
		logID := a.persistCommandLog(c.Request.Context(), p, snap, "0x8103", "设置终端参数", req, map[string]any{}, st, errMsg)
		Fail(c, http.StatusBadGateway, fmt.Sprintf("指令下发失败(%s): %s (log_id=%d)", st, errMsg, logID))
		return
	}

	var t0001 model.T0x0001
	_ = t0001.Parse(reply.JTMessage)
	resp := gin.H{
		"serial_number": t0001.SerialNumber,
		"reply_id":      fmt.Sprintf("0x%04x", t0001.ID),
		"result":        t0001.Result,
	}
	logID := a.persistCommandLog(c.Request.Context(), p, snap, "0x8103", "设置终端参数", req, resp, "success", "")
	resp["command_log_id"] = logID
	OK(c, resp)
}

func (a *App) listCommands(c *gin.Context) {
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
		where = append(where, fmt.Sprintf("dc.phone ILIKE $%d", argIdx))
		args = append(args, "%"+phone+"%")
		argIdx++
	}
	if code := strings.TrimSpace(c.Query("command_code")); code != "" {
		where = append(where, fmt.Sprintf("dc.command_code = $%d", argIdx))
		args = append(args, code)
		argIdx++
	}
	if st := strings.TrimSpace(c.Query("status")); st != "" {
		where = append(where, fmt.Sprintf("dc.status = $%d", argIdx))
		args = append(args, st)
		argIdx++
	}

	whereSQL := strings.Join(where, " AND ")
	var total int64
	if err := a.pool.QueryRow(c.Request.Context(),
		"SELECT COUNT(*) FROM device_commands dc JOIN organizations o ON o.id = dc.org_id WHERE "+whereSQL,
		args...,
	).Scan(&total); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}

	queryArgs := append(args, pageSize, offset)
	rows, err := a.pool.Query(c.Request.Context(), fmt.Sprintf(`
		SELECT dc.id, dc.device_id, dc.org_id, o.name, dc.phone, dc.command_code, dc.command_name,
		       dc.request_payload, dc.response_payload, dc.status, dc.error_msg, dc.operator_name,
		       dc.created_at, dc.responded_at
		FROM device_commands dc
		JOIN organizations o ON o.id = dc.org_id
		WHERE %s
		ORDER BY dc.created_at DESC, dc.id DESC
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
			id, devID, orgID                           int64
			orgName, phone, code, name, status, errMsg string
			opName                                     string
			reqBytes, respBytes                        []byte
			createdAt                                  time.Time
			respondedAt                                *time.Time
		)
		if err := rows.Scan(
			&id, &devID, &orgID, &orgName, &phone, &code, &name,
			&reqBytes, &respBytes, &status, &errMsg, &opName, &createdAt, &respondedAt,
		); err == nil {
			var reqObj, respObj any
			_ = json.Unmarshal(reqBytes, &reqObj)
			_ = json.Unmarshal(respBytes, &respObj)
			items = append(items, gin.H{
				"id": id, "device_id": devID, "org_id": orgID, "org_name": orgName,
				"phone": phone, "command_code": code, "command_name": name,
				"request_payload": reqObj, "response_payload": respObj,
				"status": status, "error_msg": errMsg, "operator_name": opName,
				"created_at": createdAt, "responded_at": respondedAt,
			})
		}
	}
	OK(c, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}
