package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/simulator"
	"github.com/gin-gonic/gin"
)

type simulatorProfileReq struct {
	Phone            string               `json:"phone"`
	PlateNo          string               `json:"plate_no"`
	RoutePreset      string               `json:"route_preset"`
	Waypoints        []simulator.Waypoint `json:"waypoints"`
	InterpolateSteps int                  `json:"interpolate_steps"`
	IntervalMs       int                  `json:"interval_ms"`
	SpeedKmh         float64              `json:"speed_kmh"`
	TriggerAlarm     bool                 `json:"trigger_alarm"`
	Remark           string               `json:"remark"`
	AutoStart        bool                 `json:"auto_start"`
}

type simulatorDeviceView struct {
	ID               int64                `json:"id"`
	Phone            string               `json:"phone"`
	PlateNo          string               `json:"plate_no"`
	RoutePreset      string               `json:"route_preset"`
	Waypoints        []simulator.Waypoint `json:"waypoints"`
	InterpolateSteps int                  `json:"interpolate_steps"`
	IntervalMs       int                  `json:"interval_ms"`
	SpeedKmh         float64              `json:"speed_kmh"`
	TriggerAlarm     bool                 `json:"trigger_alarm"`
	Remark           string               `json:"remark"`
	Running          bool                 `json:"running"`
	SentPackets      uint64               `json:"sent_packets"`
	CurrentIndex     int                  `json:"current_index"`
	TotalPoints      int                  `json:"total_points"`
	LoopCount        uint64               `json:"loop_count"`
	LastLng          float64              `json:"last_lng"`
	LastLat          float64              `json:"last_lat"`
	StartedAt        *time.Time           `json:"started_at,omitempty"`
	LastTextMsg      string               `json:"last_text_msg,omitempty"`
	CreatedAt        *time.Time           `json:"created_at,omitempty"`
	UpdatedAt        *time.Time           `json:"updated_at,omitempty"`
}

func normalizeSimulatorProfileReq(req *simulatorProfileReq) (string, string, error) {
	phone := simulator.NormalizePhone(req.Phone)
	if phone == "" {
		return "", "", &badRequestErr{"终端编号不能为空"}
	}
	req.Phone = phone
	req.PlateNo = strings.TrimSpace(req.PlateNo)
	if req.PlateNo == "" {
		tail := phone
		if len(tail) > 3 {
			tail = tail[len(tail)-3:]
		}
		req.PlateNo = "驭浪-SIM" + tail
	}
	pts, err := simulator.ValidateWaypoints(req.Waypoints)
	if err != nil {
		return "", "", &badRequestErr{err.Error()}
	}
	req.Waypoints = pts

	preset := strings.ToLower(strings.TrimSpace(req.RoutePreset))
	if len(pts) > 0 {
		if preset == "" {
			preset = "custom"
		}
		if req.InterpolateSteps <= 0 {
			req.InterpolateSteps = 1
		}
	} else {
		presets := simulator.PresetRoutes()
		if preset == "" || preset == "custom" {
			preset = "beijing"
		}
		if _, ok := presets[preset]; !ok {
			preset = "beijing"
		}
		if req.InterpolateSteps <= 0 {
			req.InterpolateSteps = 8
		}
	}
	if req.InterpolateSteps > 20 {
		req.InterpolateSteps = 20
	}
	req.RoutePreset = preset

	if req.IntervalMs <= 0 {
		req.IntervalMs = 2000
	}
	if req.IntervalMs < 200 {
		req.IntervalMs = 200
	}
	if req.SpeedKmh <= 0 {
		req.SpeedKmh = 48
	}

	wpBytes, err := json.Marshal(req.Waypoints)
	if err != nil || string(wpBytes) == "null" {
		wpBytes = []byte("[]")
	}
	return phone, string(wpBytes), nil
}

type badRequestErr struct{ msg string }

func (e *badRequestErr) Error() string { return e.msg }

func (a *App) loadSimulatorProfileByID(ctx context.Context, id int64) (simulatorDeviceView, error) {
	var (
		item      simulatorDeviceView
		wpBytes   []byte
		createdAt time.Time
		updatedAt time.Time
	)
	err := a.pool.QueryRow(ctx, `
		SELECT id, phone, plate_no, route_preset, waypoints, interpolate_steps,
		       interval_ms, speed_kmh, trigger_alarm, remark, created_at, updated_at
		FROM simulator_devices
		WHERE id = $1
	`, id).Scan(
		&item.ID, &item.Phone, &item.PlateNo, &item.RoutePreset, &wpBytes,
		&item.InterpolateSteps, &item.IntervalMs, &item.SpeedKmh, &item.TriggerAlarm,
		&item.Remark, &createdAt, &updatedAt,
	)
	if err != nil {
		return item, err
	}
	_ = json.Unmarshal(wpBytes, &item.Waypoints)
	item.CreatedAt = &createdAt
	item.UpdatedAt = &updatedAt
	return item, nil
}

func (a *App) listSimulators(c *gin.Context) {
	rows, err := a.pool.Query(c.Request.Context(), `
		SELECT id, phone, plate_no, route_preset, waypoints, interpolate_steps,
		       interval_ms, speed_kmh, trigger_alarm, remark, created_at, updated_at
		FROM simulator_devices
		ORDER BY id DESC
	`)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	runningList := a.sim.List()
	runningByPhone := make(map[string]simulator.SimStatus, len(runningList))
	for _, st := range runningList {
		runningByPhone[st.Phone] = st
	}
	presets := simulator.PresetRoutes()
	seenPhones := make(map[string]bool)
	items := make([]simulatorDeviceView, 0)

	for rows.Next() {
		var (
			item      simulatorDeviceView
			wpBytes   []byte
			createdAt time.Time
			updatedAt time.Time
		)
		if err := rows.Scan(
			&item.ID, &item.Phone, &item.PlateNo, &item.RoutePreset, &wpBytes,
			&item.InterpolateSteps, &item.IntervalMs, &item.SpeedKmh, &item.TriggerAlarm,
			&item.Remark, &createdAt, &updatedAt,
		); err != nil {
			continue
		}
		_ = json.Unmarshal(wpBytes, &item.Waypoints)
		if item.Waypoints == nil {
			item.Waypoints = []simulator.Waypoint{}
		}
		item.CreatedAt = &createdAt
		item.UpdatedAt = &updatedAt
		seenPhones[item.Phone] = true

		if st, ok := runningByPhone[item.Phone]; ok {
			item.Running = true
			item.SentPackets = st.SentPackets
			item.CurrentIndex = st.CurrentIndex
			item.TotalPoints = st.TotalPoints
			item.LoopCount = st.LoopCount
			item.LastLng = st.LastLng
			item.LastLat = st.LastLat
			startedAt := st.StartedAt
			item.StartedAt = &startedAt
			item.LastTextMsg = st.LastTextMsg
		} else if len(item.Waypoints) > 0 {
			item.LastLng = item.Waypoints[0].Lng
			item.LastLat = item.Waypoints[0].Lat
			item.TotalPoints = len(item.Waypoints)
		} else if p := presets[item.RoutePreset]; len(p) > 0 {
			item.LastLng = p[0].Lng
			item.LastLat = p[0].Lat
			item.TotalPoints = len(p)
		}
		items = append(items, item)
	}

	// Include any ad-hoc running simulators started via legacy /simulator/start not stored in DB.
	for _, st := range runningList {
		if seenPhones[st.Phone] {
			continue
		}
		startedAt := st.StartedAt
		items = append(items, simulatorDeviceView{
			ID:               0,
			Phone:            st.Phone,
			PlateNo:          st.PlateNo,
			RoutePreset:      st.RoutePreset,
			Waypoints:        st.Waypoints,
			InterpolateSteps: st.InterpolateSteps,
			IntervalMs:       st.IntervalMs,
			SpeedKmh:         st.SpeedKmh,
			TriggerAlarm:     st.TriggerAlarm,
			Running:          true,
			SentPackets:      st.SentPackets,
			CurrentIndex:     st.CurrentIndex,
			TotalPoints:      st.TotalPoints,
			LoopCount:        st.LoopCount,
			LastLng:          st.LastLng,
			LastLat:          st.LastLat,
			StartedAt:        &startedAt,
			LastTextMsg:      st.LastTextMsg,
		})
	}

	OK(c, items)
}

func (a *App) createSimulatorDevice(c *gin.Context) {
	var req simulatorProfileReq
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	phone, wpJSON, err := normalizeSimulatorProfileReq(&req)
	if err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}

	var id int64
	err = a.pool.QueryRow(c.Request.Context(), `
		INSERT INTO simulator_devices
		(phone, plate_no, route_preset, waypoints, interpolate_steps, interval_ms, speed_kmh, trigger_alarm, remark)
		VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8, $9)
		RETURNING id
	`, phone, req.PlateNo, req.RoutePreset, wpJSON, req.InterpolateSteps, req.IntervalMs, req.SpeedKmh, req.TriggerAlarm, req.Remark).Scan(&id)
	if err != nil {
		Fail(c, http.StatusBadRequest, "添加模拟设备失败（终端编号可能已存在）: "+err.Error())
		return
	}

	if req.AutoStart {
		if _, err := a.sim.Start(simulator.StartRequest{
			Phone:            phone,
			PlateNo:          req.PlateNo,
			RoutePreset:      req.RoutePreset,
			Waypoints:        req.Waypoints,
			InterpolateSteps: req.InterpolateSteps,
			IntervalMs:       req.IntervalMs,
			SpeedKmh:         req.SpeedKmh,
			TriggerAlarm:     req.TriggerAlarm,
		}); err != nil {
			Fail(c, http.StatusConflict, err.Error())
			return
		}
	}

	item, _ := a.loadSimulatorProfileByID(c.Request.Context(), id)
	OK(c, item)
}

func (a *App) updateSimulatorDevice(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	existing, err := a.loadSimulatorProfileByID(c.Request.Context(), id)
	if err != nil {
		Fail(c, http.StatusNotFound, "模拟设备不存在")
		return
	}

	var req simulatorProfileReq
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	phone, wpJSON, err := normalizeSimulatorProfileReq(&req)
	if err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}

	_, err = a.pool.Exec(c.Request.Context(), `
		UPDATE simulator_devices
		SET phone = $1, plate_no = $2, route_preset = $3, waypoints = $4::jsonb,
		    interpolate_steps = $5, interval_ms = $6, speed_kmh = $7, trigger_alarm = $8,
		    remark = $9, updated_at = NOW()
		WHERE id = $10
	`, phone, req.PlateNo, req.RoutePreset, wpJSON, req.InterpolateSteps, req.IntervalMs, req.SpeedKmh, req.TriggerAlarm, req.Remark, id)
	if err != nil {
		Fail(c, http.StatusBadRequest, "更新模拟设备失败（终端编号可能已存在）: "+err.Error())
		return
	}

	_, wasRunning := a.sim.GetStatus(existing.Phone)
	if wasRunning {
		a.sim.Stop(existing.Phone)
	}
	if req.AutoStart || wasRunning {
		if _, err := a.sim.Start(simulator.StartRequest{
			Phone:            phone,
			PlateNo:          req.PlateNo,
			RoutePreset:      req.RoutePreset,
			Waypoints:        req.Waypoints,
			InterpolateSteps: req.InterpolateSteps,
			IntervalMs:       req.IntervalMs,
			SpeedKmh:         req.SpeedKmh,
			TriggerAlarm:     req.TriggerAlarm,
		}); err != nil {
			Fail(c, http.StatusConflict, err.Error())
			return
		}
	}

	item, _ := a.loadSimulatorProfileByID(c.Request.Context(), id)
	OK(c, item)
}

func (a *App) deleteSimulatorDevice(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	existing, err := a.loadSimulatorProfileByID(c.Request.Context(), id)
	if err != nil {
		Fail(c, http.StatusNotFound, "模拟设备不存在")
		return
	}
	a.sim.Stop(existing.Phone)
	if _, err := a.pool.Exec(c.Request.Context(), `DELETE FROM simulator_devices WHERE id = $1`, id); err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	OK(c, gin.H{"deleted": true})
}

func (a *App) startSimulatorDevice(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	item, err := a.loadSimulatorProfileByID(c.Request.Context(), id)
	if err != nil {
		Fail(c, http.StatusNotFound, "模拟设备不存在")
		return
	}
	st, err := a.sim.Start(simulator.StartRequest{
		Phone:            item.Phone,
		PlateNo:          item.PlateNo,
		RoutePreset:      item.RoutePreset,
		Waypoints:        item.Waypoints,
		InterpolateSteps: item.InterpolateSteps,
		IntervalMs:       item.IntervalMs,
		SpeedKmh:         item.SpeedKmh,
		TriggerAlarm:     item.TriggerAlarm,
	})
	if err != nil {
		Fail(c, http.StatusConflict, err.Error())
		return
	}
	OK(c, st)
}

func (a *App) stopSimulatorDevice(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	item, err := a.loadSimulatorProfileByID(c.Request.Context(), id)
	if err != nil {
		Fail(c, http.StatusNotFound, "模拟设备不存在")
		return
	}
	stopped := a.sim.Stop(item.Phone)
	OK(c, gin.H{"stopped": stopped, "phone": item.Phone})
}

func (a *App) startAllSimulators(c *gin.Context) {
	rows, err := a.pool.Query(c.Request.Context(), `
		SELECT phone, plate_no, route_preset, waypoints, interpolate_steps, interval_ms, speed_kmh, trigger_alarm
		FROM simulator_devices
		ORDER BY id ASC
	`)
	if err != nil {
		Fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	var started, alreadyRunning, failed int
	for rows.Next() {
		var (
			req     simulator.StartRequest
			wpBytes []byte
		)
		if err := rows.Scan(
			&req.Phone, &req.PlateNo, &req.RoutePreset, &wpBytes,
			&req.InterpolateSteps, &req.IntervalMs, &req.SpeedKmh, &req.TriggerAlarm,
		); err != nil {
			continue
		}
		_ = json.Unmarshal(wpBytes, &req.Waypoints)
		if _, running := a.sim.GetStatus(req.Phone); running {
			alreadyRunning++
			continue
		}
		if _, err := a.sim.Start(req); err != nil {
			failed++
		} else {
			started++
		}
	}
	OK(c, gin.H{
		"started":         started,
		"already_running": alreadyRunning,
		"failed":          failed,
	})
}

func (a *App) startSimulator(c *gin.Context) {
	var req simulator.StartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	// If phone matches a saved profile and caller didn't pass custom waypoints, reuse saved waypoints.
	if len(req.Waypoints) == 0 && req.Phone != "" {
		var (
			wpBytes []byte
			preset  string
			steps   int
		)
		err := a.pool.QueryRow(c.Request.Context(), `
			SELECT route_preset, waypoints, interpolate_steps FROM simulator_devices WHERE phone = $1
		`, simulator.NormalizePhone(req.Phone)).Scan(&preset, &wpBytes, &steps)
		if err == nil {
			var pts []simulator.Waypoint
			_ = json.Unmarshal(wpBytes, &pts)
			if len(pts) > 0 && (req.RoutePreset == "" || req.RoutePreset == "custom") {
				req.Waypoints = pts
				req.RoutePreset = preset
				if req.InterpolateSteps <= 0 {
					req.InterpolateSteps = steps
				}
			}
		}
	}
	st, err := a.sim.Start(req)
	if err != nil {
		Fail(c, http.StatusConflict, err.Error())
		return
	}
	OK(c, st)
}

func (a *App) stopSimulator(c *gin.Context) {
	var req struct {
		Phone string `json:"phone"`
		All   bool   `json:"all"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.All {
		a.sim.StopAll()
		OK(c, gin.H{"stopped_all": true})
		return
	}
	if req.Phone == "" {
		Fail(c, http.StatusBadRequest, "请指定 phone 或 all=true")
		return
	}
	stopped := a.sim.Stop(req.Phone)
	if !stopped {
		Fail(c, http.StatusNotFound, "模拟终端未运行")
		return
	}
	OK(c, gin.H{"stopped": true, "phone": req.Phone})
}
