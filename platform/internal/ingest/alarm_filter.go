package ingest

import (
	"sync"
	"time"
)

// AlarmDeduplicator suppresses sustained (1 -> 1) and rapid-flapping (0 -> 1 -> 0 -> 1)
// terminal alarm bits per (deviceID, alarmType).
type AlarmDeduplicator struct {
	mu       sync.Mutex
	cooldown time.Duration
	active   map[int64]map[string]bool
	lastEmit map[int64]map[string]time.Time
}

// NewAlarmDeduplicator creates a rising-edge + cooldown alarm filter.
func NewAlarmDeduplicator(cooldown time.Duration) *AlarmDeduplicator {
	if cooldown < 0 {
		cooldown = 0
	}
	return &AlarmDeduplicator{
		cooldown: cooldown,
		active:   make(map[int64]map[string]bool),
		lastEmit: make(map[int64]map[string]time.Time),
	}
}

// Filter updates the device's active alarm state and returns only the alarm types
// that should be persisted and emitted for this packet.
// Callers MUST pass empty/nil alarmTypes on normal packets too so cleared bits reset active state.
func (d *AlarmDeduplicator) Filter(deviceID int64, alarmTypes []string, now time.Time) []string {
	if now.IsZero() {
		now = time.Now()
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if len(alarmTypes) == 0 {
		delete(d.active, deviceID)
		return nil
	}

	prevActive := d.active[deviceID]
	devLast := d.lastEmit[deviceID]
	curSet := make(map[string]bool, len(alarmTypes))
	var emit []string

	for _, t := range alarmTypes {
		if t == "" || curSet[t] {
			continue
		}
		curSet[t] = true

		// Suppress sustained active state (1 -> 1).
		if prevActive != nil && prevActive[t] {
			continue
		}
		// Suppress rapid flapping within cooldown window.
		if d.cooldown > 0 && devLast != nil {
			if last, ok := devLast[t]; ok && !last.IsZero() && now.Sub(last) < d.cooldown {
				continue
			}
		}

		if devLast == nil {
			devLast = make(map[string]time.Time)
			d.lastEmit[deviceID] = devLast
		}
		devLast[t] = now
		emit = append(emit, t)
	}

	d.active[deviceID] = curSet
	return emit
}
