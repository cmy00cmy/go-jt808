package ingest

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/config"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/event"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LocationRecord is a normalized, deep-copied JT808 position point ready for PG CopyFrom.
type LocationRecord struct {
	DeviceID      int64
	OrgID         int64
	Phone         string
	PlateNo       string
	GPSTime       time.Time
	ServerTime    time.Time
	SourceCmd     int16
	IsBlindUpload bool
	Lng           float64
	Lat           float64
	Altitude      int
	Speed         float64
	Direction     int
	AlarmSign     int64
	StatusSign    int64
	ACC           bool
	Located       bool
	Mileage       float64
	AlarmTypes    []string
	Extras        map[string]any
}

// BatchWriter buffers incoming locations in memory and flushes to PostgreSQL using pgx.CopyFrom.
type BatchWriter struct {
	pool          *pgxpool.Pool
	bus           event.Bus
	state         *DeviceStateStore
	alarmFilter   *AlarmDeduplicator
	ch            chan LocationRecord
	batchSize     int
	flushInterval time.Duration
	wg            sync.WaitGroup
	closeOnce     sync.Once
	dropped       atomic.Uint64
	written       atomic.Uint64
}

func NewBatchWriter(pool *pgxpool.Pool, cfg config.IngestConfig, bus event.Bus, state *DeviceStateStore) *BatchWriter {
	cooldownSec := cfg.AlarmCooldownSec
	if cooldownSec <= 0 {
		cooldownSec = 300
	}
	w := &BatchWriter{
		pool:          pool,
		bus:           bus,
		state:         state,
		alarmFilter:   NewAlarmDeduplicator(time.Duration(cooldownSec) * time.Second),
		ch:            make(chan LocationRecord, cfg.BufferSize),
		batchSize:     cfg.BatchSize,
		flushInterval: time.Duration(cfg.FlushIntervalMs) * time.Millisecond,
	}
	w.wg.Add(1)
	go w.run()
	return w
}

// Enqueue submits a point without blocking JT808 socket read loops.
func (w *BatchWriter) Enqueue(rec LocationRecord) bool {
	select {
	case w.ch <- rec:
		return true
	default:
		w.dropped.Add(1)
		return false
	}
}

func (w *BatchWriter) Metrics() (queued int, written uint64, dropped uint64) {
	return len(w.ch), w.written.Load(), w.dropped.Load()
}

// Shutdown closes the input channel and waits for all buffered points to flush to PostgreSQL.
func (w *BatchWriter) Shutdown(ctx context.Context) {
	w.closeOnce.Do(func() {
		close(w.ch)
	})
	done := make(chan struct{})
	go func() {
		w.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		slog.Warn("batch writer shutdown timed out before full flush")
	}
}

func (w *BatchWriter) run() {
	defer w.wg.Done()
	ticker := time.NewTicker(w.flushInterval)
	defer ticker.Stop()

	buf := make([]LocationRecord, 0, w.batchSize)
	flush := func() {
		if len(buf) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		w.flushBatch(ctx, buf)
		cancel()
		buf = buf[:0]
	}

	for {
		select {
		case rec, ok := <-w.ch:
			if !ok {
				flush()
				return
			}
			buf = append(buf, rec)
			if len(buf) >= w.batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (w *BatchWriter) flushBatch(ctx context.Context, records []LocationRecord) {
	// 1. Bulk insert into partitioned device_locations via CopyFrom
	cols := []string{
		"device_id", "org_id", "phone", "gps_time", "server_time",
		"source_cmd", "is_blind_upload", "lng", "lat", "altitude",
		"speed", "direction", "alarm_sign", "status_sign", "acc",
		"located", "mileage", "extras",
	}

	type pendingAlarm struct {
		rec         LocationRecord
		types       []string
		publishLive bool
	}

	rows := make([][]any, 0, len(records))
	latestByDevice := make(map[int64]LocationRecord, len(records))
	var pendingAlarms []pendingAlarm
	blindSeen := make(map[int64]map[string]bool)

	for _, r := range records {
		extrasJSON := "{}"
		if len(r.Extras) > 0 {
			if b, err := json.Marshal(r.Extras); err == nil {
				extrasJSON = string(b)
			}
		}
		rows = append(rows, []any{
			r.DeviceID, r.OrgID, r.Phone, r.GPSTime, r.ServerTime,
			r.SourceCmd, r.IsBlindUpload, r.Lng, r.Lat, r.Altitude,
			r.Speed, int16(r.Direction), r.AlarmSign, r.StatusSign, r.ACC,
			r.Located, r.Mileage, extrasJSON,
		})
		if prev, exists := latestByDevice[r.DeviceID]; !exists || !r.GPSTime.Before(prev.GPSTime) {
			latestByDevice[r.DeviceID] = r
		}

		if r.IsBlindUpload {
			if len(r.AlarmTypes) > 0 {
				seen := blindSeen[r.DeviceID]
				if seen == nil {
					seen = make(map[string]bool)
					blindSeen[r.DeviceID] = seen
				}
				var dedupTypes []string
				for _, t := range r.AlarmTypes {
					if t != "" && !seen[t] {
						seen[t] = true
						dedupTypes = append(dedupTypes, t)
					}
				}
				if len(dedupTypes) > 0 {
					pendingAlarms = append(pendingAlarms, pendingAlarm{rec: r, types: dedupTypes, publishLive: false})
				}
			}
			continue
		}

		// Always feed live records (including AlarmTypes == nil) into alarmFilter so 1 -> 0 clears active state.
		if emitTypes := w.alarmFilter.Filter(r.DeviceID, r.AlarmTypes, r.ServerTime); len(emitTypes) > 0 {
			pendingAlarms = append(pendingAlarms, pendingAlarm{rec: r, types: emitTypes, publishLive: true})
		}
	}

	copied, err := w.pool.CopyFrom(ctx, pgx.Identifier{"device_locations"}, cols, pgx.CopyFromRows(rows))
	if err != nil {
		slog.Error("CopyFrom device_locations failed", slog.Int("count", len(records)), slog.Any("err", err))
	} else {
		w.written.Add(uint64(copied))
	}

	// 2. Update devices latest snapshot in batch
	if len(latestByDevice) > 0 {
		batch := &pgx.Batch{}
		for _, r := range latestByDevice {
			extrasJSON := "{}"
			if len(r.Extras) > 0 {
				if b, err := json.Marshal(r.Extras); err == nil {
					extrasJSON = string(b)
				}
			}
			batch.Queue(`
				UPDATE devices
				SET last_gps_time = $1,
				    last_lng = $2,
				    last_lat = $3,
				    last_altitude = $4,
				    last_speed = $5,
				    last_direction = $6,
				    last_alarm_sign = $7,
				    last_status_sign = $8,
				    last_acc = $9,
				    last_mileage = $10,
				    last_geom = ST_SetSRID(ST_MakePoint($2, $3), 4326),
				    last_extras = $11::jsonb,
				    online = TRUE,
				    updated_at = NOW()
				WHERE id = $12
			`, r.GPSTime, r.Lng, r.Lat, r.Altitude, r.Speed, int16(r.Direction),
				r.AlarmSign, r.StatusSign, r.ACC, r.Mileage, extrasJSON, r.DeviceID)
		}
		br := w.pool.SendBatch(ctx, batch)
		for range latestByDevice {
			if _, err := br.Exec(); err != nil {
				slog.Warn("update device snapshot failed", slog.Any("err", err))
			}
		}
		_ = br.Close()
	}

	// 3. Persist terminal alarms & publish deduplicated live alarm events
	if len(pendingAlarms) > 0 {
		for _, pa := range pendingAlarms {
			r := pa.rec
			for _, alarmType := range pa.types {
				var alarmID int64
				detailBytes, _ := json.Marshal(map[string]any{
					"alarm_sign":      r.AlarmSign,
					"is_blind_upload": r.IsBlindUpload,
					"extras":          r.Extras,
				})
				err := w.pool.QueryRow(ctx, `
					INSERT INTO device_alarms
					(device_id, org_id, phone, alarm_source, alarm_type, alarm_flag, lng, lat, speed, gps_time, status, detail)
					VALUES ($1, $2, $3, 'terminal', $4, $5, $6, $7, $8, $9, 0, $10::jsonb)
					RETURNING id
				`, r.DeviceID, r.OrgID, r.Phone, alarmType, r.AlarmSign, r.Lng, r.Lat, r.Speed, r.GPSTime, string(detailBytes)).Scan(&alarmID)
				if err != nil {
					slog.Warn("insert terminal alarm failed", slog.String("phone", r.Phone), slog.Any("err", err))
					continue
				}
				if pa.publishLive && w.bus != nil {
					snap, _ := w.state.Get(r.Phone)
					w.bus.Publish(event.Envelope{
						Type:      event.TypeAlarm,
						OrgID:     r.OrgID,
						OrgPath:   snap.OrgPath,
						DeviceID:  r.DeviceID,
						Phone:     r.Phone,
						PlateNo:   r.PlateNo,
						Timestamp: time.Now(),
						Data: event.AlarmPayload{
							AlarmID:     alarmID,
							AlarmSource: "terminal",
							AlarmType:   alarmType,
							AlarmFlag:   r.AlarmSign,
							Lng:         r.Lng,
							Lat:         r.Lat,
							Speed:       r.Speed,
							GPSTime:     r.GPSTime,
						},
					})
				}
			}
		}
	}
}
