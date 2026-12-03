package ingest

import (
	"reflect"
	"testing"
	"time"
)

func TestAlarmDeduplicatorSustainedAndCooldown(t *testing.T) {
	d := NewAlarmDeduplicator(5 * time.Minute)
	base := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// 1. First rising edge 0 -> 1 emits.
	got := d.Filter(1, []string{"power_undervoltage"}, base)
	if !reflect.DeepEqual(got, []string{"power_undervoltage"}) {
		t.Fatalf("expected initial emit, got %v", got)
	}

	// 2. Sustained 1 -> 1 -> 1 suppresses even well past cooldown.
	for _, offset := range []time.Duration{10 * time.Second, 2 * time.Minute, 10 * time.Minute} {
		if got := d.Filter(1, []string{"power_undervoltage"}, base.Add(offset)); len(got) != 0 {
			t.Fatalf("expected sustained alarm at +%v to be suppressed, got %v", offset, got)
		}
	}

	// 3. Clear (1 -> 0) resets active state; after cooldown elapsed since t=0, a new rising edge emits once.
	if got := d.Filter(1, nil, base.Add(11*time.Minute)); len(got) != 0 {
		t.Fatalf("expected empty on clear, got %v", got)
	}
	if got := d.Filter(1, []string{"power_undervoltage"}, base.Add(11*time.Minute+30*time.Second)); !reflect.DeepEqual(got, []string{"power_undervoltage"}) {
		t.Fatalf("expected re-emit after clear and cooldown elapsed, got %v", got)
	}
}

func TestAlarmDeduplicatorFlappingWithinCooldown(t *testing.T) {
	d := NewAlarmDeduplicator(5 * time.Minute)
	base := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// Initial trigger at t=0
	if got := d.Filter(1, []string{"overspeed"}, base); len(got) != 1 {
		t.Fatalf("expected initial emit, got %v", got)
	}
	// Clear at t=10s
	d.Filter(1, nil, base.Add(10*time.Second))
	// Re-trigger at t=20s (within 5m of t=0) -> suppressed
	if got := d.Filter(1, []string{"overspeed"}, base.Add(20*time.Second)); len(got) != 0 {
		t.Fatalf("expected flap within cooldown to be suppressed, got %v", got)
	}
	// Clear at t=4m50s, re-trigger at t=5m05s -> allowed!
	d.Filter(1, nil, base.Add(4*time.Minute+50*time.Second))
	if got := d.Filter(1, []string{"overspeed"}, base.Add(5*time.Minute+5*time.Second)); len(got) != 1 {
		t.Fatalf("expected emit after cooldown elapsed, got %v", got)
	}
}

func TestAlarmDeduplicatorIndependentTypesAndDevices(t *testing.T) {
	d := NewAlarmDeduplicator(5 * time.Minute)
	base := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// Device 1 gets power_undervoltage
	if got := d.Filter(1, []string{"power_undervoltage"}, base); len(got) != 1 {
		t.Fatalf("expected device 1 emit, got %v", got)
	}
	// Device 1 keeps power_undervoltage AND gains overspeed -> only overspeed emits
	got := d.Filter(1, []string{"power_undervoltage", "overspeed", "overspeed"}, base.Add(10*time.Second))
	if !reflect.DeepEqual(got, []string{"overspeed"}) {
		t.Fatalf("expected only new alarm type overspeed, got %v", got)
	}
	// Device 2 gets power_undervoltage -> independent device emits
	if got := d.Filter(2, []string{"power_undervoltage"}, base.Add(10*time.Second)); len(got) != 1 {
		t.Fatalf("expected device 2 emit, got %v", got)
	}
}
