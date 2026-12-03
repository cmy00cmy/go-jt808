package jt808server

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/config"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/event"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/ingest"
	"github.com/cuteLittleDevil/go-jt808/protocol/jt808"
	"github.com/cuteLittleDevil/go-jt808/protocol/model"
	"github.com/cuteLittleDevil/go-jt808/service"
	"github.com/cuteLittleDevil/go-jt808/shared/consts"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Server wraps go-jt808 service.GoJT808 and bridges device lifecycle & telemetry to PostgreSQL and EventBus.
type Server struct {
	svc    *service.GoJT808
	pool   *pgxpool.Pool
	state  *ingest.DeviceStateStore
	writer *ingest.BatchWriter
	bus    event.Bus
	cfg    config.ServerConfig

	regMu sync.Mutex
}

func New(
	cfg config.ServerConfig,
	pool *pgxpool.Pool,
	state *ingest.DeviceStateStore,
	writer *ingest.BatchWriter,
	bus event.Bus,
) *Server {
	s := &Server{
		pool:   pool,
		state:  state,
		writer: writer,
		bus:    bus,
		cfg:    cfg,
	}

	opts := []service.Option{
		service.WithHostPorts(cfg.JT808Addr),
		service.WithNetwork("tcp"),
		service.WithKeyFunc(s.resolveKey),
		service.WithCustomTerminalEventer(func() service.TerminalEventer {
			return &terminalEvents{srv: s}
		}),
		service.WithCustomHandleFunc(func() map[consts.JT808CommandType]service.Handler {
			return map[consts.JT808CommandType]service.Handler{
				consts.T0100Register:            &registerHandler{srv: s},
				consts.T0102RegisterAuth:        &authHandler{srv: s},
				consts.T0002HeartBeat:           &heartbeatHandler{srv: s},
				consts.T0200LocationReport:      &locationHandler{srv: s},
				consts.T0704LocationBatchUpload: &batchLocationHandler{srv: s},
			}
		}),
	}
	if cfg.JT808IdleTimeoutSec > 0 {
		opts = append(opts, service.WithTerminalTimeout(
			time.Duration(cfg.JT808IdleTimeoutSec)*time.Second,
			func(t service.TerminalTimeout) {
				slog.Info("jt808 terminal idle timeout",
					slog.String("key", t.Key),
					slog.String("addr", t.Address),
					slog.Duration("idle", t.IdleTimeout))
			},
		))
	}

	s.svc = service.New(opts...)
	return s
}

func (s *Server) Start() {
	go s.svc.Run()
}

// SendActiveMessage dispatches an active platform command to an online terminal and waits for its reply.
func (s *Server) SendActiveMessage(phone string, cmd consts.JT808CommandType, body []byte, timeout time.Duration) *service.Message {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	activeMsg := service.NewActiveMessage(phone, cmd, body, timeout)
	return s.svc.SendActiveMessage(activeMsg)
}

func (s *Server) resolveKey(msg *service.Message) (string, bool) {
	phone := msg.JTMessage.Header.TerminalPhoneNo
	if phone == "" {
		return "", false
	}
	if _, ok := s.state.Get(phone); ok {
		return phone, true
	}
	if s.state.AutoOnboard() {
		return phone, true
	}
	// Strict whitelist mode: reject unknown devices on non-register packets.
	return "", false
}

// ensureDevice creates or fetches a device in PostgreSQL + DeviceStateStore when auto_onboard is enabled.
func (s *Server) ensureDevice(phone string, reg *model.T0x0100, version consts.ProtocolVersionType) (ingest.DeviceSnapshot, bool) {
	if snap, ok := s.state.Get(phone); ok && reg == nil {
		return snap, true
	}

	s.regMu.Lock()
	defer s.regMu.Unlock()

	if snap, ok := s.state.Get(phone); ok && reg == nil {
		return snap, true
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	existing, hasExisting := s.state.Get(phone)
	if !hasExisting && !s.state.AutoOnboard() {
		return ingest.DeviceSnapshot{}, false
	}

	authCode := phone
	if hasExisting && existing.AuthCode != "" {
		authCode = existing.AuthCode
	}

	if hasExisting {
		if reg != nil {
			_, err := s.pool.Exec(ctx, `
				UPDATE devices
				SET terminal_id = COALESCE(NULLIF($1, ''), terminal_id),
				    plate_no = COALESCE(NULLIF($2, ''), plate_no),
				    plate_color = CASE WHEN $3 > 0 THEN $3 ELSE plate_color END,
				    manufacturer_id = COALESCE(NULLIF($4, ''), manufacturer_id),
				    terminal_model = COALESCE(NULLIF($5, ''), terminal_model),
				    protocol_version = $6,
				    auth_code = COALESCE(NULLIF(auth_code, ''), $7),
				    online = TRUE,
				    last_online_at = NOW(),
				    updated_at = NOW()
				WHERE phone = $8
			`, reg.TerminalID, reg.LicensePlateNumber, int16(reg.PlateColor),
				reg.ManufacturerID, reg.TerminalModel, int16(reg.Version), authCode, phone)
			if err != nil {
				slog.Error("update device on register failed", slog.String("phone", phone), slog.Any("err", err))
			} else {
				if reg.TerminalID != "" {
					existing.TerminalID = reg.TerminalID
				}
				if reg.LicensePlateNumber != "" {
					existing.PlateNo = reg.LicensePlateNumber
				}
				if reg.PlateColor > 0 {
					existing.PlateColor = int16(reg.PlateColor)
				}
				if reg.ManufacturerID != "" {
					existing.ManufacturerID = reg.ManufacturerID
				}
				if reg.TerminalModel != "" {
					existing.TerminalModel = reg.TerminalModel
				}
				existing.ProtocolVersion = int16(reg.Version)
				existing.AuthCode = authCode
				existing.Online = true
				now := time.Now()
				existing.LastOnlineAt = &now
				s.state.Upsert(existing)
			}
		}
		return existing, true
	}

	// Auto-onboard new device into default unassigned org
	var terminalID, plateNo, manufacturerID, terminalModel string
	var plateColor int16
	protoVer := int16(version)
	if protoVer == 0 {
		protoVer = int16(consts.JT808Protocol2013)
	}
	if reg != nil {
		terminalID = reg.TerminalID
		plateNo = reg.LicensePlateNumber
		plateColor = int16(reg.PlateColor)
		manufacturerID = reg.ManufacturerID
		terminalModel = reg.TerminalModel
		if reg.Version != 0 {
			protoVer = int16(reg.Version)
		}
	}

	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO devices (
			org_id, phone, terminal_id, plate_no, plate_color, alias,
			manufacturer_id, terminal_model, protocol_version, auth_code,
			online, last_online_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, TRUE, NOW())
		ON CONFLICT (phone) DO UPDATE SET
			online = TRUE,
			last_online_at = NOW(),
			updated_at = NOW()
		RETURNING id
	`, s.state.DefaultUnassignedOrgID, phone, terminalID, plateNo, plateColor, plateNo,
		manufacturerID, terminalModel, protoVer, authCode).Scan(&id)
	if err != nil {
		slog.Error("auto-onboard device insert failed", slog.String("phone", phone), slog.Any("err", err))
		return ingest.DeviceSnapshot{}, false
	}

	now := time.Now()
	snap := ingest.DeviceSnapshot{
		ID:              id,
		OrgID:           s.state.DefaultUnassignedOrgID,
		OrgName:         s.state.DefaultUnassignedOrg,
		OrgPath:         s.state.DefaultUnassignedPath,
		Phone:           phone,
		TerminalID:      terminalID,
		PlateNo:         plateNo,
		PlateColor:      plateColor,
		Alias:           plateNo,
		ManufacturerID:  manufacturerID,
		TerminalModel:   terminalModel,
		ProtocolVersion: protoVer,
		AuthCode:        authCode,
		Online:          true,
		LastOnlineAt:    &now,
	}
	s.state.Upsert(snap)
	slog.Info("auto-onboarded jt808 device", slog.String("phone", phone), slog.Int64("device_id", id))
	return snap, true
}

func (s *Server) markOnline(phone string, online bool, address string) {
	now := time.Now()
	snap, ok := s.state.SetOnline(phone, online, now)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if online {
		_, _ = s.pool.Exec(ctx, `UPDATE devices SET online = TRUE, last_online_at = $1, updated_at = NOW() WHERE phone = $2`, now, phone)
	} else {
		_, _ = s.pool.Exec(ctx, `UPDATE devices SET online = FALSE, last_offline_at = $1, updated_at = NOW() WHERE phone = $2`, now, phone)
	}

	s.bus.Publish(event.Envelope{
		Type:      event.TypeStatus,
		OrgID:     snap.OrgID,
		OrgPath:   snap.OrgPath,
		DeviceID:  snap.ID,
		Phone:     phone,
		PlateNo:   snap.PlateNo,
		Timestamp: now,
		Data: event.StatusPayload{
			Online:  online,
			Address: address,
			At:      now,
		},
	})
}

func (s *Server) recordLocationItem(
	phone string,
	version consts.ProtocolVersionType,
	sourceCmd consts.JT808CommandType,
	isBlind bool,
	item model.T0x0200LocationItem,
	additions model.T0x0200AdditionDetails,
) {
	snap, ok := s.ensureDevice(phone, nil, version)
	if !ok {
		return
	}
	now := time.Now()
	lng, lat := DecodeCoordinates(item.Longitude, item.Latitude, item.StatusSignDetails)
	gpsTime := ParseJT808Time(item.DateTime, now)
	speed := float64(item.Speed) / 10.0
	mileage, extras := ExtractExtras(additions)
	alarmTypes := ExtractAlarmTypes(item.AlarmSignDetails)

	rec := ingest.LocationRecord{
		DeviceID:      snap.ID,
		OrgID:         snap.OrgID,
		Phone:         phone,
		PlateNo:       snap.PlateNo,
		GPSTime:       gpsTime,
		ServerTime:    now,
		SourceCmd:     int16(sourceCmd),
		IsBlindUpload: isBlind,
		Lng:           lng,
		Lat:           lat,
		Altitude:      int(item.Altitude),
		Speed:         speed,
		Direction:     int(item.Direction),
		AlarmSign:     int64(item.AlarmSign),
		StatusSign:    int64(item.StatusSign),
		ACC:           item.StatusSignDetails.ACC,
		Located:       item.StatusSignDetails.Location,
		Mileage:       mileage,
		AlarmTypes:    alarmTypes,
		Extras:        extras,
	}

	s.writer.Enqueue(rec)
	updatedSnap, _ := s.state.UpdateLocation(rec)
	if updatedSnap.ID == 0 {
		updatedSnap = snap
	}

	s.bus.Publish(event.Envelope{
		Type:      event.TypeLocation,
		OrgID:     updatedSnap.OrgID,
		OrgPath:   updatedSnap.OrgPath,
		DeviceID:  updatedSnap.ID,
		Phone:     phone,
		PlateNo:   updatedSnap.PlateNo,
		Timestamp: now,
		Data: event.LocationPayload{
			GPSTime:       gpsTime,
			ServerTime:    now,
			Lng:           lng,
			Lat:           lat,
			Altitude:      int(item.Altitude),
			Speed:         speed,
			Direction:     int(item.Direction),
			AlarmSign:     int64(item.AlarmSign),
			StatusSign:    int64(item.StatusSign),
			ACC:           item.StatusSignDetails.ACC,
			Located:       item.StatusSignDetails.Location,
			Mileage:       mileage,
			IsBlindUpload: isBlind,
			Extras:        extras,
		},
	})
}

type terminalEvents struct {
	srv     *Server
	address string
}

func (t *terminalEvents) OnJoinEvent(msg *service.Message, key string, err error) {
	if err == nil && key != "" {
		t.srv.markOnline(key, true, t.address)
	}
}

func (t *terminalEvents) OnLeaveEvent(key string) {
	if key != "" {
		t.srv.markOnline(key, false, t.address)
	}
}

func (t *terminalEvents) OnNotSupportedEvent(msg *service.Message) {
	slog.Debug("jt808 unsupported command",
		slog.String("phone", msg.JTMessage.Header.TerminalPhoneNo),
		slog.String("cmd", fmt.Sprintf("0x%04x", uint16(msg.Command))))
}

func (t *terminalEvents) OnReadExecutionEvent(_ *service.Message) {}
func (t *terminalEvents) OnWriteExecutionEvent(_ service.Message) {}

type registerHandler struct {
	model.T0x0100
	srv      *Server
	accepted bool
	authCode string
}

func (h *registerHandler) OnReadExecutionEvent(msg *service.Message) {
	if err := h.Parse(msg.JTMessage); err != nil {
		h.accepted = false
		return
	}
	phone := msg.JTMessage.Header.TerminalPhoneNo
	snap, ok := h.srv.ensureDevice(phone, &h.T0x0100, msg.JTMessage.Header.ProtocolVersion)
	h.accepted = ok
	if ok {
		h.authCode = snap.AuthCode
	}
}

func (h *registerHandler) ReplyBody(jtMsg *jt808.JTMessage) ([]byte, error) {
	result := byte(0)
	if !h.accepted {
		result = 4 // 数据库中无该终端
	}
	p8100 := &model.P0x8100{
		RespondSerialNumber: jtMsg.Header.SerialNumber,
		Result:              result,
		AuthCode:            h.authCode,
	}
	return p8100.Encode(), nil
}

func (h *registerHandler) OnWriteExecutionEvent(_ service.Message) {}

type authHandler struct {
	model.T0x0102
	srv      *Server
	accepted bool
}

func (h *authHandler) OnReadExecutionEvent(msg *service.Message) {
	if err := h.Parse(msg.JTMessage); err != nil {
		h.accepted = false
		return
	}
	phone := msg.JTMessage.Header.TerminalPhoneNo
	snap, ok := h.srv.ensureDevice(phone, nil, msg.JTMessage.Header.ProtocolVersion)
	if !ok {
		h.accepted = false
		return
	}
	if h.srv.state.AutoOnboard() {
		h.accepted = true
	} else {
		h.accepted = snap.AuthCode == "" || snap.AuthCode == h.AuthCode || snap.Phone == h.AuthCode
	}
	if h.accepted {
		h.srv.markOnline(phone, true, "")
	}
}

func (h *authHandler) ReplyBody(jtMsg *jt808.JTMessage) ([]byte, error) {
	result := byte(0)
	if !h.accepted {
		result = 1
	}
	p8001 := &model.P0x8001{
		RespondSerialNumber: jtMsg.Header.SerialNumber,
		RespondID:           jtMsg.Header.ID,
		Result:              result,
	}
	return p8001.Encode(), nil
}

func (h *authHandler) OnWriteExecutionEvent(_ service.Message) {}

type heartbeatHandler struct {
	model.T0x0002
	srv *Server
}

func (h *heartbeatHandler) OnReadExecutionEvent(msg *service.Message) {
	phone := msg.JTMessage.Header.TerminalPhoneNo
	if snap, ok := h.srv.state.Get(phone); ok && !snap.Online {
		h.srv.markOnline(phone, true, "")
	}
}

func (h *heartbeatHandler) OnWriteExecutionEvent(_ service.Message) {}

type locationHandler struct {
	model.T0x0200
	srv *Server
}

func (h *locationHandler) OnReadExecutionEvent(msg *service.Message) {
	if err := h.Parse(msg.JTMessage); err != nil {
		slog.Warn("parse 0x0200 failed", slog.String("phone", msg.JTMessage.Header.TerminalPhoneNo), slog.Any("err", err))
		return
	}
	h.srv.recordLocationItem(
		msg.JTMessage.Header.TerminalPhoneNo,
		msg.JTMessage.Header.ProtocolVersion,
		consts.T0200LocationReport,
		false,
		h.T0x0200LocationItem,
		h.T0x0200AdditionDetails,
	)
}

func (h *locationHandler) OnWriteExecutionEvent(_ service.Message) {}

type batchLocationHandler struct {
	model.T0x0704
	srv *Server
}

func (h *batchLocationHandler) OnReadExecutionEvent(msg *service.Message) {
	if err := h.Parse(msg.JTMessage); err != nil {
		slog.Warn("parse 0x0704 failed", slog.String("phone", msg.JTMessage.Header.TerminalPhoneNo), slog.Any("err", err))
		return
	}
	isBlind := h.LocationType == 1
	for _, item := range h.Items {
		h.srv.recordLocationItem(
			msg.JTMessage.Header.TerminalPhoneNo,
			msg.JTMessage.Header.ProtocolVersion,
			consts.T0704LocationBatchUpload,
			isBlind,
			item.T0x0200LocationItem,
			item.T0x0200AdditionDetails,
		)
	}
}

func (h *batchLocationHandler) OnWriteExecutionEvent(_ service.Message) {}
