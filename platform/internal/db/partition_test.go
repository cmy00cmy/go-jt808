package db

import (
	"testing"
	"time"
)

func TestBuildDailyPartitionSpecs(t *testing.T) {
	now := time.Date(2026, 12, 2, 15, 30, 0, 0, time.UTC)
	specs := BuildDailyPartitionSpecs(now, 2, 1)
	if len(specs) != 4 {
		t.Fatalf("expected 4 specs, got %d", len(specs))
	}
	if specs[0].TableName != "device_locations_20261130" {
		t.Fatalf("unexpected first partition: %s", specs[0].TableName)
	}
	if specs[3].TableName != "device_locations_20261203" {
		t.Fatalf("unexpected last partition: %s", specs[3].TableName)
	}

	sql := BuildCreatePartitionSQL(specs[2])
	want := "CREATE TABLE IF NOT EXISTS device_locations_20261202 PARTITION OF device_locations FOR VALUES FROM ('2026-12-02 00:00:00+00') TO ('2026-12-03 00:00:00+00');"
	if sql != want {
		t.Fatalf("got SQL:\n%s\nwant:\n%s", sql, want)
	}
}
