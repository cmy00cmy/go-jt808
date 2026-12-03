package event

import (
	"sync"
	"sync/atomic"
	"time"
)

type EventType string

const (
	TypeLocation EventType = "location"
	TypeStatus   EventType = "status"
	TypeAlarm    EventType = "alarm"
)

// Envelope wraps any domain event pushed across WebSocket and MQTT.
type Envelope struct {
	Type      EventType `json:"type"`
	OrgID     int64     `json:"org_id"`
	OrgPath   string    `json:"org_path"`
	DeviceID  int64     `json:"device_id"`
	Phone     string    `json:"phone"`
	PlateNo   string    `json:"plate_no"`
	Timestamp time.Time `json:"timestamp"`
	Data      any       `json:"data"`
}

// LocationPayload represents a real-time WGS-84 position update.
type LocationPayload struct {
	GPSTime       time.Time      `json:"gps_time"`
	ServerTime    time.Time      `json:"server_time"`
	Lng           float64        `json:"lng"`
	Lat           float64        `json:"lat"`
	Altitude      int            `json:"altitude"`
	Speed         float64        `json:"speed"`
	Direction     int            `json:"direction"`
	AlarmSign     int64          `json:"alarm_sign"`
	StatusSign    int64          `json:"status_sign"`
	ACC           bool           `json:"acc"`
	Located       bool           `json:"located"`
	Mileage       float64        `json:"mileage"`
	IsBlindUpload bool           `json:"is_blind_upload"`
	Extras        map[string]any `json:"extras,omitempty"`
}

// StatusPayload represents a terminal online/offline state change.
type StatusPayload struct {
	Online  bool      `json:"online"`
	Address string    `json:"address,omitempty"`
	At      time.Time `json:"at"`
}

// AlarmPayload represents either a terminal alarm or a PostGIS geofence alarm.
type AlarmPayload struct {
	AlarmID     int64     `json:"alarm_id,omitempty"`
	AlarmSource string    `json:"alarm_source"`
	AlarmType   string    `json:"alarm_type"`
	AlarmFlag   int64     `json:"alarm_flag,omitempty"`
	GeofenceID  *int64    `json:"geofence_id,omitempty"`
	Geofence    string    `json:"geofence_name,omitempty"`
	Lng         float64   `json:"lng"`
	Lat         float64   `json:"lat"`
	Speed       float64   `json:"speed"`
	GPSTime     time.Time `json:"gps_time"`
}

// Bus decouples JT808 ingestion from downstream real-time consumers (WS, MQTT, Geofence).
type Bus interface {
	Publish(ev Envelope)
	Subscribe(name string, buffer int) (ch <-chan Envelope, unsubscribe func())
	DroppedCount() uint64
}

// MemoryBus is a non-blocking in-process fan-out event bus.
type MemoryBus struct {
	mu      sync.RWMutex
	subs    map[uint64]chan Envelope
	nextID  uint64
	dropped atomic.Uint64
}

func NewMemoryBus() *MemoryBus {
	return &MemoryBus{
		subs: make(map[uint64]chan Envelope),
	}
}

func (b *MemoryBus) Publish(ev Envelope) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now()
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subs {
		select {
		case ch <- ev:
		default:
			b.dropped.Add(1)
		}
	}
}

func (b *MemoryBus) Subscribe(_ string, buffer int) (<-chan Envelope, func()) {
	if buffer <= 0 {
		buffer = 1024
	}
	ch := make(chan Envelope, buffer)
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.subs[id] = ch
	b.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			if subCh, ok := b.subs[id]; ok {
				delete(b.subs, id)
				close(subCh)
			}
			b.mu.Unlock()
		})
	}
	return ch, unsub
}

func (b *MemoryBus) DroppedCount() uint64 {
	return b.dropped.Load()
}
