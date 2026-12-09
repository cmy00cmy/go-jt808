package simulator

import (
	"testing"
)

func TestNormalizePhoneAndTail(t *testing.T) {
	if got := NormalizePhone(" 0013800138001 "); got != "13800138001" {
		t.Fatalf("expected 13800138001, got %q", got)
	}
	if got := phoneTail("12", 4); got != "12" {
		t.Fatalf("expected safe short tail 12, got %q", got)
	}
	if got := phoneTail("13800138001", 4); got != "8001" {
		t.Fatalf("expected 8001, got %q", got)
	}
}

func TestValidateWaypoints(t *testing.T) {
	valid := []Waypoint{{Lng: 119.974, Lat: 31.811}, {Lng: -73.985, Lat: -33.868}}
	got, err := ValidateWaypoints(valid)
	if err != nil || len(got) != 2 {
		t.Fatalf("expected valid waypoints, got %v err=%v", got, err)
	}
	if _, err := ValidateWaypoints([]Waypoint{{Lng: 181, Lat: 30}}); err == nil {
		t.Fatalf("expected error for out-of-range lng")
	}
	if _, err := ValidateWaypoints([]Waypoint{{Lng: 116, Lat: -95}}); err == nil {
		t.Fatalf("expected error for out-of-range lat")
	}
}

func TestInterpolateRoute(t *testing.T) {
	single := []Waypoint{{Lng: 116.4, Lat: 39.9}}
	if got := interpolateRoute(single, 8); len(got) != 1 {
		t.Fatalf("expected 1 point for single waypoint, got %d", len(got))
	}
	two := []Waypoint{{Lng: 116.0, Lat: 39.0}, {Lng: 116.4, Lat: 39.4}}
	if got := interpolateRoute(two, 1); len(got) != 2 {
		t.Fatalf("expected exact 2 points when steps=1, got %d", len(got))
	}
	if got := interpolateRoute(two, 4); len(got) != 5 {
		t.Fatalf("expected 5 points when steps=4, got %d", len(got))
	}
}
