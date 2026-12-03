package geofence

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/event"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TransitionAction describes whether a fence state change triggers an alarm.
type TransitionAction string

const (
	ActionNone  TransitionAction = ""
	ActionEnter TransitionAction = "geofence_enter"
	ActionExit  TransitionAction = "geofence_exit"
)

// EvalTransition evaluates state transitions (outside -> inside / inside -> outside) against ruleType.
// Returns (newState, action). Initial observation seeds state without triggering false alarms unless
// inside on first check? We seed initial outside=false so entering a fence triggers geofence_enter.
func EvalTransition(prevKnown bool, prevInside bool, curInside bool, ruleType string) (TransitionAction, bool) {
	if !prevKnown {
		if curInside && (ruleType == "enter" || ruleType == "both") {
			return ActionEnter, true
		}
		return ActionNone, curInside
	}
	if !prevInside && curInside {
		if ruleType == "enter" || ruleType == "both" {
			return ActionEnter, true
		}
		return ActionNone, true
	}
	if prevInside && !curInside {
		if ruleType == "exit" || ruleType == "both" {
			return ActionExit, false
		}
		return ActionNone, false
	}
	return ActionNone, curInside
}

type fenceMatch struct {
	ID       int64
	Name     string
	RuleType string
	Inside   bool
}

// Engine subscribes to LocationEvents and evaluates PostGIS geofences asynchronously.
type Engine struct {
	pool   *pgxpool.Pool
	bus    event.Bus
	unsub  func()
	wg     sync.WaitGroup
	states sync.Map // key: "deviceID:fenceID" -> bool (inside)
}

func NewEngine(pool *pgxpool.Pool, bus event.Bus) *Engine {
	e := &Engine{
		pool: pool,
		bus:  bus,
	}
	ch, unsub := bus.Subscribe("geofence-engine", 4096)
	e.unsub = unsub
	e.wg.Add(1)
	go e.loop(ch)
	return e
}

func (e *Engine) Close() {
	if e.unsub != nil {
		e.unsub()
	}
	e.wg.Wait()
}

// ResetFenceState clears cached state for a modified/deleted geofence.
func (e *Engine) ResetFenceState(fenceID int64) {
	suffix := fmt.Sprintf(":%d", fenceID)
	e.states.Range(func(key, _ any) bool {
		if ks, ok := key.(string); ok && len(ks) >= len(suffix) && ks[len(ks)-len(suffix):] == suffix {
			e.states.Delete(key)
		}
		return true
	})
}

func (e *Engine) loop(ch <-chan event.Envelope) {
	defer e.wg.Done()
	for ev := range ch {
		if ev.Type != event.TypeLocation {
			continue
		}
		loc, ok := ev.Data.(event.LocationPayload)
		if !ok {
			continue
		}
		if loc.Lng == 0 && loc.Lat == 0 {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		e.evaluate(ctx, ev, loc)
		cancel()
	}
}

func (e *Engine) evaluate(ctx context.Context, ev event.Envelope, loc event.LocationPayload) {
	rows, err := e.pool.Query(ctx, `
		SELECT g.id, g.name, g.rule_type,
		       CASE
		           WHEN g.fence_type = 'circle' THEN
		               ST_DWithin(
		                   ST_SetSRID(ST_MakePoint(g.center_lng, g.center_lat), 4326)::geography,
		                   ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography,
		                   g.radius_m
		               )
		           ELSE
		               ST_Covers(g.geom, ST_SetSRID(ST_MakePoint($1, $2), 4326))
		       END AS inside
		FROM geofences g
		JOIN organizations fo ON fo.id = g.org_id
		WHERE g.enabled = TRUE
		  AND (
		      (g.bind_scope = 'org' AND $3 LIKE fo.path || '%')
		      OR (g.bind_scope = 'devices' AND EXISTS (
		          SELECT 1 FROM geofence_bindings gb
		          WHERE gb.geofence_id = g.id AND gb.device_id = $4
		      ))
		  )
	`, loc.Lng, loc.Lat, ev.OrgPath, ev.DeviceID)
	if err != nil {
		slog.Warn("geofence evaluate query failed", slog.Any("err", err))
		return
	}
	defer rows.Close()

	var matches []fenceMatch
	for rows.Next() {
		var m fenceMatch
		if err := rows.Scan(&m.ID, &m.Name, &m.RuleType, &m.Inside); err != nil {
			slog.Warn("geofence scan failed", slog.Any("err", err))
			return
		}
		matches = append(matches, m)
	}

	for _, m := range matches {
		stateKey := fmt.Sprintf("%d:%d", ev.DeviceID, m.ID)
		prevVal, prevKnown := e.states.Load(stateKey)
		prevInside := false
		if prevKnown {
			prevInside, _ = prevVal.(bool)
		}
		action, nextInside := EvalTransition(prevKnown, prevInside, m.Inside, m.RuleType)
		e.states.Store(stateKey, nextInside)

		if action == ActionNone {
			continue
		}

		detailBytes, _ := json.Marshal(map[string]any{
			"geofence_id":   m.ID,
			"geofence_name": m.Name,
			"rule_type":     m.RuleType,
		})
		var alarmID int64
		err := e.pool.QueryRow(ctx, `
			INSERT INTO device_alarms
			(device_id, org_id, phone, alarm_source, alarm_type, alarm_flag, geofence_id, lng, lat, speed, gps_time, status, detail)
			VALUES ($1, $2, $3, 'geofence', $4, 0, $5, $6, $7, $8, $9, 0, $10::jsonb)
			RETURNING id
		`, ev.DeviceID, ev.OrgID, ev.Phone, string(action), m.ID, loc.Lng, loc.Lat, loc.Speed, loc.GPSTime, string(detailBytes)).Scan(&alarmID)
		if err != nil {
			slog.Warn("insert geofence alarm failed", slog.Any("err", err))
			continue
		}

		fid := m.ID
		e.bus.Publish(event.Envelope{
			Type:      event.TypeAlarm,
			OrgID:     ev.OrgID,
			OrgPath:   ev.OrgPath,
			DeviceID:  ev.DeviceID,
			Phone:     ev.Phone,
			PlateNo:   ev.PlateNo,
			Timestamp: time.Now(),
			Data: event.AlarmPayload{
				AlarmID:     alarmID,
				AlarmSource: "geofence",
				AlarmType:   string(action),
				GeofenceID:  &fid,
				Geofence:    m.Name,
				Lng:         loc.Lng,
				Lat:         loc.Lat,
				Speed:       loc.Speed,
				GPSTime:     loc.GPSTime,
			},
		})
	}
}
