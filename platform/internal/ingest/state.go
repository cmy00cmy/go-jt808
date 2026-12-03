package ingest

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DeviceSnapshot holds the thread-safe cached state for a single JT808 device.
type DeviceSnapshot struct {
	ID              int64          `json:"id"`
	OrgID           int64          `json:"org_id"`
	OrgName         string         `json:"org_name"`
	OrgPath         string         `json:"org_path"`
	Phone           string         `json:"phone"`
	TerminalID      string         `json:"terminal_id"`
	PlateNo         string         `json:"plate_no"`
	PlateColor      int16          `json:"plate_color"`
	Alias           string         `json:"alias"`
	ManufacturerID  string         `json:"manufacturer_id"`
	TerminalModel   string         `json:"terminal_model"`
	ProtocolVersion int16          `json:"protocol_version"`
	AuthCode        string         `json:"auth_code"`
	Online          bool           `json:"online"`
	LastOnlineAt    *time.Time     `json:"last_online_at,omitempty"`
	LastOfflineAt   *time.Time     `json:"last_offline_at,omitempty"`
	LastGPSTime     *time.Time     `json:"last_gps_time,omitempty"`
	LastLng         *float64       `json:"last_lng,omitempty"`
	LastLat         *float64       `json:"last_lat,omitempty"`
	LastAltitude    int            `json:"last_altitude"`
	LastSpeed       float64        `json:"last_speed"`
	LastDirection   int            `json:"last_direction"`
	LastAlarmSign   int64          `json:"last_alarm_sign"`
	LastStatusSign  int64          `json:"last_status_sign"`
	LastACC         bool           `json:"last_acc"`
	LastMileage     float64        `json:"last_mileage"`
	LastExtras      map[string]any `json:"last_extras,omitempty"`
	Remark          string         `json:"remark"`
}

// DeviceStateStore caches devices in memory for fast JT808 ingestion and real-time map queries.
type DeviceStateStore struct {
	mu                      sync.RWMutex
	byPhone                 map[string]*DeviceSnapshot
	DefaultUnassignedOrgID  int64
	DefaultUnassignedOrg    string
	DefaultUnassignedPath   string
	autoOnboard             atomic.Bool
}

func NewDeviceStateStore(seed *db.SeedResult, autoOnboard bool) *DeviceStateStore {
	s := &DeviceStateStore{
		byPhone:                make(map[string]*DeviceSnapshot),
		DefaultUnassignedOrgID: seed.UnassignedOrgID,
		DefaultUnassignedOrg:   "待分配设备池",
		DefaultUnassignedPath:  seed.UnassignedPath,
	}
	s.autoOnboard.Store(autoOnboard)
	return s
}

func (s *DeviceStateStore) AutoOnboard() bool {
	return s.autoOnboard.Load()
}

func (s *DeviceStateStore) SetAutoOnboard(v bool) {
	s.autoOnboard.Store(v)
}

// LoadFromDB hydrates the cache from PostgreSQL and clears stale online flags on cold boot.
func (s *DeviceStateStore) LoadFromDB(ctx context.Context, pool *pgxpool.Pool) error {
	// Reset stale online flags after server restart
	_, _ = pool.Exec(ctx, `UPDATE devices SET online = FALSE WHERE online = TRUE`)

	rows, err := pool.Query(ctx, `
		SELECT d.id, d.org_id, o.name, o.path, d.phone, d.terminal_id, d.plate_no, d.plate_color,
		       d.alias, d.manufacturer_id, d.terminal_model, d.protocol_version, d.auth_code,
		       d.online, d.last_online_at, d.last_offline_at, d.last_gps_time, d.last_lng, d.last_lat,
		       d.last_altitude, d.last_speed, d.last_direction, d.last_alarm_sign, d.last_status_sign,
		       d.last_acc, d.last_mileage, d.last_extras, d.remark
		FROM devices d
		JOIN organizations o ON o.id = d.org_id
	`)
	if err != nil {
		return err
	}
	defer rows.Close()

	next := make(map[string]*DeviceSnapshot)
	for rows.Next() {
		var item DeviceSnapshot
		var extrasBytes []byte
		if err := rows.Scan(
			&item.ID, &item.OrgID, &item.OrgName, &item.OrgPath, &item.Phone, &item.TerminalID,
			&item.PlateNo, &item.PlateColor, &item.Alias, &item.ManufacturerID, &item.TerminalModel,
			&item.ProtocolVersion, &item.AuthCode, &item.Online, &item.LastOnlineAt, &item.LastOfflineAt,
			&item.LastGPSTime, &item.LastLng, &item.LastLat, &item.LastAltitude, &item.LastSpeed,
			&item.LastDirection, &item.LastAlarmSign, &item.LastStatusSign, &item.LastACC,
			&item.LastMileage, &extrasBytes, &item.Remark,
		); err != nil {
			return err
		}
		if len(extrasBytes) > 0 {
			_ = json.Unmarshal(extrasBytes, &item.LastExtras)
		}
		next[item.Phone] = &item
	}
	if err := rows.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	s.byPhone = next
	s.mu.Unlock()
	return nil
}

func (s *DeviceStateStore) Get(phone string) (DeviceSnapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.byPhone[phone]
	if !ok {
		return DeviceSnapshot{}, false
	}
	cp := *d
	return cp, true
}

func (s *DeviceStateStore) Upsert(snap DeviceSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := snap
	s.byPhone[snap.Phone] = &cp
}

func (s *DeviceStateStore) SetOnline(phone string, online bool, at time.Time) (DeviceSnapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.byPhone[phone]
	if !ok {
		return DeviceSnapshot{}, false
	}
	d.Online = online
	t := at
	if online {
		d.LastOnlineAt = &t
	} else {
		d.LastOfflineAt = &t
	}
	return *d, true
}

func (s *DeviceStateStore) UpdateLocation(rec LocationRecord) (DeviceSnapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.byPhone[rec.Phone]
	if !ok {
		return DeviceSnapshot{}, false
	}
	d.Online = true
	gps := rec.GPSTime
	lng := rec.Lng
	lat := rec.Lat
	d.LastGPSTime = &gps
	d.LastLng = &lng
	d.LastLat = &lat
	d.LastAltitude = rec.Altitude
	d.LastSpeed = rec.Speed
	d.LastDirection = rec.Direction
	d.LastAlarmSign = rec.AlarmSign
	d.LastStatusSign = rec.StatusSign
	d.LastACC = rec.ACC
	d.LastMileage = rec.Mileage
	d.LastExtras = rec.Extras
	return *d, true
}

func (s *DeviceStateStore) UpdateOrg(phone string, orgID int64, orgName, orgPath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, ok := s.byPhone[phone]; ok {
		d.OrgID = orgID
		d.OrgName = orgName
		d.OrgPath = orgPath
	}
}

func (s *DeviceStateStore) Delete(phone string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byPhone, phone)
}

// ListByOrgPath returns snapshots visible under orgPath subtree matching optional filters.
func (s *DeviceStateStore) ListByOrgPath(orgPath string, onlineFilter *bool, keyword string) []DeviceSnapshot {
	kw := strings.ToLower(strings.TrimSpace(keyword))
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]DeviceSnapshot, 0, len(s.byPhone))
	for _, d := range s.byPhone {
		if orgPath != "" && !strings.HasPrefix(d.OrgPath, orgPath) {
			continue
		}
		if onlineFilter != nil && d.Online != *onlineFilter {
			continue
		}
		if kw != "" {
			if !strings.Contains(strings.ToLower(d.Phone), kw) &&
				!strings.Contains(strings.ToLower(d.PlateNo), kw) &&
				!strings.Contains(strings.ToLower(d.Alias), kw) &&
				!strings.Contains(strings.ToLower(d.TerminalID), kw) {
				continue
			}
		}
		out = append(out, *d)
	}
	return out
}

func (s *DeviceStateStore) Stats(orgPath string) (total int, online int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, d := range s.byPhone {
		if orgPath != "" && !strings.HasPrefix(d.OrgPath, orgPath) {
			continue
		}
		total++
		if d.Online {
			online++
		}
	}
	return total, online
}
