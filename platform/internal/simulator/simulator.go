package simulator

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/cuteLittleDevil/go-jt808/protocol/jt808"
	"github.com/cuteLittleDevil/go-jt808/protocol/model"
	"github.com/cuteLittleDevil/go-jt808/shared/consts"
	"github.com/cuteLittleDevil/go-jt808/terminal"
)

type Waypoint struct {
	Lng float64 `json:"lng"`
	Lat float64 `json:"lat"`
}

type StartRequest struct {
	Phone            string     `json:"phone"`
	PlateNo          string     `json:"plate_no"`
	RoutePreset      string     `json:"route_preset"` // beijing | shenzhen | shanghai | custom
	Waypoints        []Waypoint `json:"waypoints"`
	InterpolateSteps int        `json:"interpolate_steps"`
	IntervalMs       int        `json:"interval_ms"`
	SpeedKmh         float64    `json:"speed_kmh"`
	TriggerAlarm     bool       `json:"trigger_alarm"`
}

type SimStatus struct {
	Phone            string     `json:"phone"`
	PlateNo          string     `json:"plate_no"`
	RoutePreset      string     `json:"route_preset"`
	Waypoints        []Waypoint `json:"waypoints,omitempty"`
	InterpolateSteps int        `json:"interpolate_steps"`
	IntervalMs       int        `json:"interval_ms"`
	SpeedKmh         float64    `json:"speed_kmh"`
	TriggerAlarm     bool       `json:"trigger_alarm"`
	Running          bool       `json:"running"`
	SentPackets      uint64     `json:"sent_packets"`
	CurrentIndex     int        `json:"current_index"`
	TotalPoints      int        `json:"total_points"`
	LoopCount        uint64     `json:"loop_count"`
	LastLng          float64    `json:"last_lng"`
	LastLat          float64    `json:"last_lat"`
	StartedAt        time.Time  `json:"started_at"`
	LastTextMsg      string     `json:"last_text_msg,omitempty"`
}

var presetRoutes = map[string][]Waypoint{
	"beijing": {
		{Lng: 116.391275, Lat: 39.906217},
		{Lng: 116.397451, Lat: 39.908722},
		{Lng: 116.407396, Lat: 39.904200},
		{Lng: 116.416200, Lat: 39.907800},
		{Lng: 116.418400, Lat: 39.914500},
		{Lng: 116.408800, Lat: 39.918200},
		{Lng: 116.397900, Lat: 39.916100},
		{Lng: 116.391275, Lat: 39.906217},
	},
	"shenzhen": {
		{Lng: 114.057868, Lat: 22.543099},
		{Lng: 114.065200, Lat: 22.544800},
		{Lng: 114.072500, Lat: 22.541900},
		{Lng: 114.075100, Lat: 22.535600},
		{Lng: 114.066400, Lat: 22.531800},
		{Lng: 114.058100, Lat: 22.535200},
		{Lng: 114.057868, Lat: 22.543099},
	},
	"shanghai": {
		{Lng: 121.473701, Lat: 31.230416},
		{Lng: 121.482100, Lat: 31.233500},
		{Lng: 121.490400, Lat: 31.236800},
		{Lng: 121.495200, Lat: 31.229800},
		{Lng: 121.486100, Lat: 31.224900},
		{Lng: 121.476500, Lat: 31.226100},
		{Lng: 121.473701, Lat: 31.230416},
	},
}

type simRunner struct {
	mu      sync.RWMutex
	status  SimStatus
	cancel  context.CancelFunc
	done    chan struct{}
	lastLoc model.T0x0200LocationItem
}

type Manager struct {
	jt808DialAddr string
	mu            sync.Mutex
	runners       map[string]*simRunner
}

func NewManager(jt808ListenAddr string) *Manager {
	dialAddr := jt808ListenAddr
	if strings.HasPrefix(dialAddr, ":") {
		dialAddr = "127.0.0.1" + dialAddr
	} else if strings.HasPrefix(dialAddr, "0.0.0.0:") {
		dialAddr = "127.0.0.1:" + strings.TrimPrefix(dialAddr, "0.0.0.0:")
	}
	return &Manager{
		jt808DialAddr: dialAddr,
		runners:       make(map[string]*simRunner),
	}
}

func NormalizePhone(raw string) string {
	return strings.TrimLeft(strings.TrimSpace(raw), "0")
}

func phoneTail(phone string, n int) string {
	if len(phone) <= n {
		return phone
	}
	return phone[len(phone)-n:]
}

func ValidateWaypoints(pts []Waypoint) ([]Waypoint, error) {
	if len(pts) == 0 {
		return nil, nil
	}
	out := make([]Waypoint, 0, len(pts))
	for i, p := range pts {
		if math.IsNaN(p.Lng) || math.IsInf(p.Lng, 0) || math.IsNaN(p.Lat) || math.IsInf(p.Lat, 0) {
			return nil, fmt.Errorf("第 %d 个坐标包含非法数值", i+1)
		}
		if p.Lng < -180 || p.Lng > 180 || p.Lat < -90 || p.Lat > 90 {
			return nil, fmt.Errorf("第 %d 个坐标超出范围 (经度 [-180,180], 纬度 [-90,90])", i+1)
		}
		out = append(out, p)
	}
	return out, nil
}

func PresetRoutes() map[string][]Waypoint {
	out := make(map[string][]Waypoint, len(presetRoutes))
	for k, pts := range presetRoutes {
		cp := make([]Waypoint, len(pts))
		copy(cp, pts)
		out[k] = cp
	}
	return out
}

func (m *Manager) Start(req StartRequest) (SimStatus, error) {
	phone := NormalizePhone(req.Phone)
	if phone == "" {
		phone = "13800138001"
	}
	if strings.TrimSpace(req.PlateNo) == "" {
		req.PlateNo = "驭浪-SIM" + phoneTail(phone, 3)
	}
	if req.IntervalMs <= 0 {
		req.IntervalMs = 2000
	}
	if req.IntervalMs < 200 {
		req.IntervalMs = 200
	}
	if req.SpeedKmh <= 0 {
		req.SpeedKmh = 48.0
	}

	waypoints, err := ValidateWaypoints(req.Waypoints)
	if err != nil {
		return SimStatus{}, err
	}

	preset := strings.ToLower(strings.TrimSpace(req.RoutePreset))
	steps := req.InterpolateSteps
	if len(waypoints) >= 1 {
		if preset == "" {
			preset = "custom"
		}
		if steps <= 0 {
			steps = 1
		}
	} else {
		if preset == "" || preset == "custom" {
			preset = "beijing"
		}
		p, ok := presetRoutes[preset]
		if !ok {
			p = presetRoutes["beijing"]
			preset = "beijing"
		}
		waypoints = append([]Waypoint(nil), p...)
		if steps <= 0 {
			steps = 8
		}
	}
	if steps > 20 {
		steps = 20
	}

	routePts := interpolateRoute(waypoints, steps)

	m.mu.Lock()
	if existing, ok := m.runners[phone]; ok {
		m.mu.Unlock()
		existing.mu.RLock()
		st := existing.status
		existing.mu.RUnlock()
		return st, fmt.Errorf("模拟终端 %s 已在运行中", phone)
	}

	ctx, cancel := context.WithCancel(context.Background())
	r := &simRunner{
		status: SimStatus{
			Phone:            phone,
			PlateNo:          strings.TrimSpace(req.PlateNo),
			RoutePreset:      preset,
			Waypoints:        append([]Waypoint(nil), waypoints...),
			InterpolateSteps: steps,
			IntervalMs:       req.IntervalMs,
			SpeedKmh:         req.SpeedKmh,
			TriggerAlarm:     req.TriggerAlarm,
			Running:          true,
			TotalPoints:      len(routePts),
			LastLng:          waypoints[0].Lng,
			LastLat:          waypoints[0].Lat,
			StartedAt:        time.Now(),
		},
		cancel: cancel,
		done:   make(chan struct{}),
	}
	m.runners[phone] = r
	m.mu.Unlock()

	go m.runLoop(ctx, r, routePts)
	return r.status, nil
}

func (m *Manager) Stop(phone string) bool {
	p := NormalizePhone(phone)
	if p == "" {
		return false
	}
	m.mu.Lock()
	r, ok := m.runners[p]
	if ok {
		delete(m.runners, p)
	}
	m.mu.Unlock()
	if !ok {
		return false
	}
	r.cancel()
	<-r.done
	return true
}

func (m *Manager) StopAll() {
	m.mu.Lock()
	list := make([]*simRunner, 0, len(m.runners))
	for k, r := range m.runners {
		list = append(list, r)
		delete(m.runners, k)
	}
	m.mu.Unlock()
	for _, r := range list {
		r.cancel()
		<-r.done
	}
}

func (m *Manager) GetStatus(phone string) (SimStatus, bool) {
	p := NormalizePhone(phone)
	m.mu.Lock()
	r, ok := m.runners[p]
	m.mu.Unlock()
	if !ok {
		return SimStatus{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.status, true
}

func (m *Manager) List() []SimStatus {
	m.mu.Lock()
	list := make([]*simRunner, 0, len(m.runners))
	for _, r := range m.runners {
		list = append(list, r)
	}
	m.mu.Unlock()

	out := make([]SimStatus, 0, len(list))
	for _, r := range list {
		r.mu.RLock()
		out = append(out, r.status)
		r.mu.RUnlock()
	}
	return out
}

func (m *Manager) runLoop(ctx context.Context, r *simRunner, routePts []Waypoint) {
	defer close(r.done)
	defer func() {
		r.mu.Lock()
		r.status.Running = false
		r.mu.Unlock()
		m.mu.Lock()
		if cur, ok := m.runners[r.status.Phone]; ok && cur == r {
			delete(m.runners, r.status.Phone)
		}
		m.mu.Unlock()
	}()

	conn, err := net.DialTimeout("tcp", m.jt808DialAddr, 5*time.Second)
	if err != nil {
		slog.Error("simulator dial jt808 failed", slog.String("addr", m.jt808DialAddr), slog.Any("err", err))
		return
	}
	defer func() { _ = conn.Close() }()

	term := terminal.New(terminal.WithHeader(consts.JT808Protocol2013, r.status.Phone))
	var writeMu sync.Mutex
	sendPacket := func(data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_, err := conn.Write(data)
		return err
	}

	// Background reader to handle server replies & active commands (0x8201, 0x8300, 0x8104, 0x8103)
	go m.readLoop(ctx, conn, term, r, sendPacket)

	// 1. Register (0x0100)
	reg := &model.T0x0100{
		ProvinceID:         11,
		CityID:             101,
		ManufacturerID:     "YLGPS",
		TerminalModel:      "YL-SIM-2013",
		TerminalID:         "SIM" + phoneTail(r.status.Phone, 4),
		PlateColor:         1,
		LicensePlateNumber: r.status.PlateNo,
		Version:            consts.JT808Protocol2013,
	}
	if err := sendPacket(term.CreateCommandData(consts.T0100Register, reg.Encode())); err != nil {
		return
	}
	time.Sleep(150 * time.Millisecond)

	// 2. Auth (0x0102)
	auth := &model.T0x0102{
		AuthCode: r.status.Phone,
		Version:  consts.JT808Protocol2013,
	}
	if err := sendPacket(term.CreateCommandData(consts.T0102RegisterAuth, auth.Encode())); err != nil {
		return
	}

	idx := 0
	var loops uint64
	mileage10 := uint32(100)
	ticker := time.NewTicker(time.Duration(r.status.IntervalMs) * time.Millisecond)
	defer ticker.Stop()

	sendPoint := func() bool {
		curIdx := idx
		pt := routePts[curIdx]
		nextPt := routePts[(curIdx+1)%len(routePts)]
		bearing := 0
		if pt.Lng != nextPt.Lng || pt.Lat != nextPt.Lat {
			bearing = calcBearing(pt.Lat, pt.Lng, nextPt.Lat, nextPt.Lng)
		}
		idx = (curIdx + 1) % len(routePts)

		alarmSign := uint32(0)
		if r.status.TriggerAlarm && (curIdx%5 == 0) {
			alarmSign = 1 << 1 // overspeed alarm
		}

		// Status: ACC ON (bit0) + Located (bit1) + South(bit2)/West(bit3) + GPS (bit18)
		statusSign := uint32((1 << 0) | (1 << 1) | (1 << 18))
		if pt.Lat < 0 {
			statusSign |= 1 << 2
		}
		if pt.Lng < 0 {
			statusSign |= 1 << 3
		}

		now := time.Now().In(loadCST())
		item := model.T0x0200LocationItem{
			AlarmSign:  alarmSign,
			StatusSign: statusSign,
			Latitude:   uint32(math.Round(math.Abs(pt.Lat) * 1e6)),
			Longitude:  uint32(math.Round(math.Abs(pt.Lng) * 1e6)),
			Altitude:   45,
			Speed:      uint16(math.Round(r.status.SpeedKmh * 10)),
			Direction:  uint16(bearing),
			DateTime:   now.Format("2006-01-02 15:04:05"),
		}

		loc := &model.T0x0200{
			T0x0200LocationItem: item,
		}
		// Encode base + 0x01 mileage addition (4 bytes)
		body := loc.Encode()
		mileBuf := make([]byte, 6)
		mileBuf[0] = byte(consts.A0x01Mile)
		mileBuf[1] = 4
		mileage10 += 2
		binary.BigEndian.PutUint32(mileBuf[2:6], mileage10)
		body = append(body, mileBuf...)

		if err := sendPacket(term.CreateCommandData(consts.T0200LocationReport, body)); err != nil {
			return false
		}

		if idx == 0 {
			loops++
		}

		r.mu.Lock()
		r.lastLoc = item
		r.status.SentPackets++
		r.status.CurrentIndex = curIdx + 1
		r.status.TotalPoints = len(routePts)
		r.status.LoopCount = loops
		r.status.LastLng = pt.Lng
		r.status.LastLat = pt.Lat
		r.mu.Unlock()
		return true
	}

	if !sendPoint() {
		return
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !sendPoint() {
				return
			}
		}
	}
}

func (m *Manager) readLoop(ctx context.Context, conn net.Conn, term *terminal.Terminal, r *simRunner, send func([]byte) error) {
	buf := make([]byte, 4096)
	var acc []byte
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, err := conn.Read(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				slog.Debug("simulator read ended", slog.String("phone", r.status.Phone), slog.Any("err", err))
			}
			return
		}
		acc = append(acc, buf[:n]...)
		for {
			start := bytes.IndexByte(acc, 0x7e)
			if start < 0 {
				acc = acc[:0]
				break
			}
			if start > 0 {
				acc = acc[start:]
			}
			end := bytes.IndexByte(acc[1:], 0x7e)
			if end < 0 {
				break
			}
			frame := acc[:end+2]
			acc = acc[end+2:]

			jtMsg := jt808.NewJTMessage()
			if err := jtMsg.Decode(frame); err != nil {
				continue
			}
			cmd := consts.JT808CommandType(jtMsg.Header.ID)
			switch cmd {
			case consts.P8201QueryLocation:
				r.mu.RLock()
				loc := r.lastLoc
				r.mu.RUnlock()
				reply := &model.T0x0201{
					RespondSerialNumber: jtMsg.Header.SerialNumber,
					T0x0200LocationItem: loc,
				}
				_ = send(term.CreateCommandData(consts.T0201QueryLocation, reply.Encode()))
			case consts.P8300TextInfoDistribution:
				var p8300 model.P0x8300
				if err := p8300.Parse(jtMsg); err == nil {
					r.mu.Lock()
					r.status.LastTextMsg = p8300.Text
					r.mu.Unlock()
				}
				ack := &model.T0x0001{
					SerialNumber: jtMsg.Header.SerialNumber,
					ID:           jtMsg.Header.ID,
					Result:       0,
				}
				_ = send(term.CreateCommandData(consts.T0001GeneralRespond, ack.Encode()))
			case consts.P8104QueryTerminalParams:
				reply := &model.T0x0104{
					RespondSerialNumber: jtMsg.Header.SerialNumber,
					RespondParamCount:   2,
					TerminalParamDetails: model.TerminalParamDetails{
						T0x001HeartbeatInterval: model.ParamContent[uint32]{
							ID:    0x001,
							Len:   4,
							Value: 30,
						},
						T0x029DefaultReportingTimeInterval: model.ParamContent[uint32]{
							ID:    0x029,
							Len:   4,
							Value: uint32(max(1, r.status.IntervalMs/1000)),
						},
					},
				}
				_ = send(term.CreateCommandData(consts.T0104QueryParameter, reply.Encode()))
			case consts.P8103SetTerminalParams:
				ack := &model.T0x0001{
					SerialNumber: jtMsg.Header.SerialNumber,
					ID:           jtMsg.Header.ID,
					Result:       0,
				}
				_ = send(term.CreateCommandData(consts.T0001GeneralRespond, ack.Encode()))
			}
		}
	}
}

func interpolateRoute(waypoints []Waypoint, stepsPerSeg int) []Waypoint {
	if len(waypoints) <= 1 || stepsPerSeg <= 1 {
		out := make([]Waypoint, len(waypoints))
		copy(out, waypoints)
		return out
	}
	out := make([]Waypoint, 0, len(waypoints)*stepsPerSeg)
	for i := 0; i < len(waypoints)-1; i++ {
		a, b := waypoints[i], waypoints[i+1]
		for s := 0; s < stepsPerSeg; s++ {
			t := float64(s) / float64(stepsPerSeg)
			out = append(out, Waypoint{
				Lng: a.Lng + (b.Lng-a.Lng)*t,
				Lat: a.Lat + (b.Lat-a.Lat)*t,
			})
		}
	}
	out = append(out, waypoints[len(waypoints)-1])
	return out
}

func calcBearing(lat1, lng1, lat2, lng2 float64) int {
	rad := math.Pi / 180.0
	phi1, phi2 := lat1*rad, lat2*rad
	dLam := (lng2 - lng1) * rad
	y := math.Sin(dLam) * math.Cos(phi2)
	x := math.Cos(phi1)*math.Sin(phi2) - math.Sin(phi1)*math.Cos(phi2)*math.Cos(dLam)
	deg := math.Mod(math.Atan2(y, x)*(180.0/math.Pi)+360.0, 360.0)
	return int(math.Round(deg))
}

func loadCST() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}
