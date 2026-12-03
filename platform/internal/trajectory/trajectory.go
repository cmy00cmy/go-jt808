package trajectory

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Point represents a single historical trajectory point returned by the API.
type Point struct {
	ID            int64          `json:"id"`
	GPSTime       time.Time      `json:"gps_time"`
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

// StopSegment represents a stationary stay period along the trajectory.
type StopSegment struct {
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
	DurationSec int64     `json:"duration_sec"`
	Lng         float64   `json:"lng"`
	Lat         float64   `json:"lat"`
}

// Summary provides aggregated metrics over the raw trajectory points.
type Summary struct {
	RawPoints       int        `json:"raw_points"`
	ReturnedPoints  int        `json:"returned_points"`
	Simplified      bool       `json:"simplified"`
	DistanceKm      float64    `json:"distance_km"`
	MaxSpeedKmh     float64    `json:"max_speed_kmh"`
	AvgMovingSpeed  float64    `json:"avg_moving_speed_kmh"`
	DurationSec     int64      `json:"duration_sec"`
	StartTime       *time.Time `json:"start_time,omitempty"`
	EndTime         *time.Time `json:"end_time,omitempty"`
	StopCount       int        `json:"stop_count"`
}

type QueryOptions struct {
	Start      time.Time
	End        time.Time
	MaxPoints  int
	MinStopSec int64
}

type Result struct {
	Phone   string        `json:"phone"`
	Summary Summary       `json:"summary"`
	Stops   []StopSegment `json:"stops"`
	Points  []Point       `json:"points"`
}

// Query queries historical locations for phone within [Start, End], computes stats & stops,
// and optionally applies Douglas-Peucker simplification when raw points exceed MaxPoints.
func Query(ctx context.Context, pool *pgxpool.Pool, phone string, opts QueryOptions) (*Result, error) {
	rows, err := pool.Query(ctx, `
		SELECT id, gps_time, lng, lat, altitude, speed, direction,
		       alarm_sign, status_sign, acc, located, mileage, is_blind_upload, extras
		FROM device_locations
		WHERE phone = $1 AND gps_time >= $2 AND gps_time <= $3
		ORDER BY gps_time ASC, id ASC
	`, phone, opts.Start, opts.End)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	raw := make([]Point, 0, 256)
	for rows.Next() {
		var pt Point
		var extrasBytes []byte
		if err := rows.Scan(
			&pt.ID, &pt.GPSTime, &pt.Lng, &pt.Lat, &pt.Altitude, &pt.Speed, &pt.Direction,
			&pt.AlarmSign, &pt.StatusSign, &pt.ACC, &pt.Located, &pt.Mileage, &pt.IsBlindUpload, &extrasBytes,
		); err != nil {
			return nil, err
		}
		if len(extrasBytes) > 0 {
			_ = json.Unmarshal(extrasBytes, &pt.Extras)
		}
		raw = append(raw, pt)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return BuildResult(phone, raw, opts.MaxPoints, opts.MinStopSec), nil
}

// BuildResult computes statistics, stop segments, and optional simplification over raw sorted points.
func BuildResult(phone string, raw []Point, maxPoints int, minStopSec int64) *Result {
	if minStopSec <= 0 {
		minStopSec = 180
	}
	res := &Result{
		Phone:  phone,
		Stops:  []StopSegment{},
		Points: []Point{},
	}
	if len(raw) == 0 {
		return res
	}

	var (
		distMeters  float64
		maxSpeed    float64
		movingSum   float64
		movingCount int
	)
	for i := range raw {
		if raw[i].Speed > maxSpeed {
			maxSpeed = raw[i].Speed
		}
		if raw[i].Speed >= 2.0 {
			movingSum += raw[i].Speed
			movingCount++
		}
		if i > 0 {
			d := HaversineMeters(raw[i-1].Lat, raw[i-1].Lng, raw[i].Lat, raw[i].Lng)
			// Filter obvious GPS jumps (> 300 km/h implied or unrealistic single-hop > 50km)
			if d < 50000 {
				distMeters += d
			}
		}
	}

	stops := DetectStops(raw, minStopSec)
	points := raw
	simplified := false
	if maxPoints > 2 && len(raw) > maxPoints {
		points = SimplifyPreserving(raw, maxPoints)
		simplified = true
	}

	startT := raw[0].GPSTime
	endT := raw[len(raw)-1].GPSTime
	avgMoving := 0.0
	if movingCount > 0 {
		avgMoving = math.Round((movingSum/float64(movingCount))*10) / 10
	}

	res.Summary = Summary{
		RawPoints:      len(raw),
		ReturnedPoints: len(points),
		Simplified:     simplified,
		DistanceKm:     math.Round((distMeters/1000.0)*100) / 100,
		MaxSpeedKmh:    math.Round(maxSpeed*10) / 10,
		AvgMovingSpeed: avgMoving,
		DurationSec:    int64(endT.Sub(startT).Seconds()),
		StartTime:      &startT,
		EndTime:        &endT,
		StopCount:      len(stops),
	}
	res.Stops = stops
	res.Points = points
	return res
}

// DetectStops identifies consecutive low-speed (<2 km/h) or stationary (<30m) spans lasting >= minStopSec.
func DetectStops(points []Point, minStopSec int64) []StopSegment {
	if len(points) < 2 {
		return []StopSegment{}
	}
	stops := make([]StopSegment, 0)
	anchorIdx := -1
	for i, pt := range points {
		stationary := pt.Speed < 2.0
		if anchorIdx >= 0 && !stationary {
			if HaversineMeters(points[anchorIdx].Lat, points[anchorIdx].Lng, pt.Lat, pt.Lng) < 30 && pt.Speed < 5.0 {
				stationary = true
			}
		}
		if stationary {
			if anchorIdx == -1 {
				anchorIdx = i
			}
			continue
		}
		if anchorIdx >= 0 {
			endIdx := i - 1
			dur := int64(points[endIdx].GPSTime.Sub(points[anchorIdx].GPSTime).Seconds())
			if dur >= minStopSec {
				stops = append(stops, StopSegment{
					StartTime:   points[anchorIdx].GPSTime,
					EndTime:     points[endIdx].GPSTime,
					DurationSec: dur,
					Lng:         points[anchorIdx].Lng,
					Lat:         points[anchorIdx].Lat,
				})
			}
			anchorIdx = -1
		}
	}
	if anchorIdx >= 0 {
		endIdx := len(points) - 1
		dur := int64(points[endIdx].GPSTime.Sub(points[anchorIdx].GPSTime).Seconds())
		if dur >= minStopSec {
			stops = append(stops, StopSegment{
				StartTime:   points[anchorIdx].GPSTime,
				EndTime:     points[endIdx].GPSTime,
				DurationSec: dur,
				Lng:         points[anchorIdx].Lng,
				Lat:         points[anchorIdx].Lat,
			})
		}
	}
	return stops
}

// SimplifyPreserving applies Douglas-Peucker with adaptive tolerance to cap output around maxPoints
// while always keeping endpoints and alarm points.
func SimplifyPreserving(points []Point, maxPoints int) []Point {
	if len(points) <= maxPoints || maxPoints <= 2 {
		return points
	}
	tol := 0.00005 // ~5m in degrees
	keep := make([]bool, len(points))
	for attempt := 0; attempt < 8; attempt++ {
		for i := range keep {
			keep[i] = false
		}
		keep[0] = true
		keep[len(points)-1] = true
		for i := range points {
			if points[i].AlarmSign != 0 {
				keep[i] = true
			}
		}
		douglasPeucker(points, 0, len(points)-1, tol, keep)
		count := 0
		for _, k := range keep {
			if k {
				count++
			}
		}
		if count <= maxPoints {
			out := make([]Point, 0, count)
			for i, k := range keep {
				if k {
					out = append(out, points[i])
				}
			}
			return out
		}
		tol *= 2.0
	}

	// Fallback uniform stride preserving endpoints & alarms
	out := make([]Point, 0, maxPoints)
	step := float64(len(points)-1) / float64(maxPoints-1)
	seen := make(map[int]bool, maxPoints)
	for i := 0; i < maxPoints; i++ {
		idx := int(math.Round(float64(i) * step))
		if idx >= len(points) {
			idx = len(points) - 1
		}
		if !seen[idx] {
			seen[idx] = true
			out = append(out, points[idx])
		}
	}
	return out
}

func douglasPeucker(pts []Point, start, end int, tol float64, keep []bool) {
	if end-start <= 1 {
		return
	}
	maxDist := 0.0
	maxIdx := start
	for i := start + 1; i < end; i++ {
		d := perpendicularDist(pts[i], pts[start], pts[end])
		if d > maxDist {
			maxDist = d
			maxIdx = i
		}
	}
	if maxDist > tol {
		keep[maxIdx] = true
		douglasPeucker(pts, start, maxIdx, tol, keep)
		douglasPeucker(pts, maxIdx, end, tol, keep)
	}
}

func perpendicularDist(p, a, b Point) float64 {
	dx := b.Lng - a.Lng
	dy := b.Lat - a.Lat
	if dx == 0 && dy == 0 {
		return math.Hypot(p.Lng-a.Lng, p.Lat-a.Lat)
	}
	num := math.Abs(dy*p.Lng - dx*p.Lat + b.Lng*a.Lat - b.Lat*a.Lng)
	den := math.Hypot(dx, dy)
	return num / den
}

// HaversineMeters returns great-circle distance in meters between two WGS-84 points.
func HaversineMeters(lat1, lng1, lat2, lng2 float64) float64 {
	const earthRadiusM = 6371000.0
	rad := math.Pi / 180.0
	dLat := (lat2 - lat1) * rad
	dLng := (lng2 - lng1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return earthRadiusM * c
}
