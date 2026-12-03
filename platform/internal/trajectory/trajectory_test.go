package trajectory

import (
	"testing"
	"time"
)

func TestBuildResultStatsStopsAndSimplify(t *testing.T) {
	base := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	pts := make([]Point, 0, 30)
	// Moving 10 points east
	for i := 0; i < 10; i++ {
		pts = append(pts, Point{
			ID:      int64(i + 1),
			GPSTime: base.Add(time.Duration(i*10) * time.Second),
			Lng:     116.400 + float64(i)*0.001,
			Lat:     39.900,
			Speed:   45.0,
		})
	}
	// Stationary for 240 seconds
	for i := 0; i < 5; i++ {
		pts = append(pts, Point{
			ID:      int64(20 + i),
			GPSTime: base.Add(time.Duration(100+i*60) * time.Second),
			Lng:     116.409,
			Lat:     39.900,
			Speed:   0.0,
		})
	}
	// Moving again with an alarm point
	for i := 0; i < 5; i++ {
		alarm := int64(0)
		if i == 2 {
			alarm = 2
		}
		pts = append(pts, Point{
			ID:        int64(30 + i),
			GPSTime:   base.Add(time.Duration(400+i*10) * time.Second),
			Lng:       116.409 + float64(i)*0.001,
			Lat:       39.901,
			Speed:     60.0,
			AlarmSign: alarm,
		})
	}

	res := BuildResult("13800138000", pts, 8, 180)
	if res.Summary.RawPoints != 20 {
		t.Fatalf("expected 20 raw points, got %d", res.Summary.RawPoints)
	}
	if !res.Summary.Simplified || len(res.Points) > 8 {
		t.Fatalf("expected simplified <= 8 points, got %d (simplified=%v)", len(res.Points), res.Summary.Simplified)
	}
	if res.Summary.StopCount != 1 {
		t.Fatalf("expected 1 stop segment, got %d", res.Summary.StopCount)
	}
	if res.Summary.MaxSpeedKmh != 60.0 {
		t.Fatalf("expected max speed 60.0, got %v", res.Summary.MaxSpeedKmh)
	}
	if res.Summary.DistanceKm <= 0.5 {
		t.Fatalf("expected non-trivial distance, got %v", res.Summary.DistanceKm)
	}

	// Ensure alarm point is preserved
	hasAlarm := false
	for _, p := range res.Points {
		if p.AlarmSign == 2 {
			hasAlarm = true
			break
		}
	}
	if !hasAlarm {
		t.Fatalf("expected alarm point to be preserved during simplification")
	}
}
