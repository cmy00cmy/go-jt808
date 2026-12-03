package db

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

var dailyPartitionNameRe = regexp.MustCompile(`^device_locations_(\d{8})$`)

// DailyPartitionSpec represents a UTC daily partition definition for device_locations.
type DailyPartitionSpec struct {
	TableName string
	DayStart  time.Time
	DayEnd    time.Time
}

// BuildDailyPartitionSpecs builds daily UTC partition specifications covering
// [now - lookbackDays, now + lookaheadDays].
func BuildDailyPartitionSpecs(now time.Time, lookbackDays, lookaheadDays int) []DailyPartitionSpec {
	if lookbackDays < 0 {
		lookbackDays = 0
	}
	if lookaheadDays < 0 {
		lookaheadDays = 0
	}
	utcDay := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	specs := make([]DailyPartitionSpec, 0, lookbackDays+lookaheadDays+1)
	for offset := -lookbackDays; offset <= lookaheadDays; offset++ {
		start := utcDay.AddDate(0, 0, offset)
		end := start.AddDate(0, 0, 1)
		specs = append(specs, DailyPartitionSpec{
			TableName: fmt.Sprintf("device_locations_%s", start.Format("20060102")),
			DayStart:  start,
			DayEnd:    end,
		})
	}
	return specs
}

// BuildCreatePartitionSQL builds an idempotent DDL statement for a daily partition.
func BuildCreatePartitionSQL(spec DailyPartitionSpec) string {
	return fmt.Sprintf(
		`CREATE TABLE IF NOT EXISTS %s PARTITION OF device_locations FOR VALUES FROM ('%s') TO ('%s');`,
		spec.TableName,
		spec.DayStart.UTC().Format("2006-01-02 15:04:05+00"),
		spec.DayEnd.UTC().Format("2006-01-02 15:04:05+00"),
	)
}

// EnsureDailyPartitions creates daily partitions around now.
func EnsureDailyPartitions(ctx context.Context, pool *pgxpool.Pool, now time.Time, lookbackDays, lookaheadDays int) ([]string, error) {
	specs := BuildDailyPartitionSpecs(now, lookbackDays, lookaheadDays)
	created := make([]string, 0, len(specs))
	for _, spec := range specs {
		sqlStmt := BuildCreatePartitionSQL(spec)
		if _, err := pool.Exec(ctx, sqlStmt); err != nil {
			return created, fmt.Errorf("create partition %s: %w", spec.TableName, err)
		}
		created = append(created, spec.TableName)
	}
	return created, nil
}

// DropExpiredPartitions drops daily partitions strictly older than retentionDays (when > 0).
func DropExpiredPartitions(ctx context.Context, pool *pgxpool.Pool, now time.Time, retentionDays int) ([]string, error) {
	if retentionDays <= 0 {
		return nil, nil
	}
	cutoff := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -retentionDays)
	rows, err := pool.Query(ctx, `
		SELECT c.relname
		FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		JOIN pg_class p ON p.oid = i.inhparent
		WHERE p.relname = 'device_locations'
	`)
	if err != nil {
		return nil, fmt.Errorf("list device_locations partitions: %w", err)
	}
	defer rows.Close()

	var candidates []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		matches := dailyPartitionNameRe.FindStringSubmatch(name)
		if len(matches) != 2 {
			continue
		}
		partDay, err := time.ParseInLocation("20060102", matches[1], time.UTC)
		if err != nil {
			continue
		}
		if partDay.Before(cutoff) {
			candidates = append(candidates, name)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var dropped []string
	for _, name := range candidates {
		if _, err := pool.Exec(ctx, fmt.Sprintf(`DROP TABLE IF EXISTS %s;`, name)); err != nil {
			return dropped, fmt.Errorf("drop expired partition %s: %w", name, err)
		}
		dropped = append(dropped, name)
	}
	return dropped, nil
}

// StartPartitionScheduler periodically ensures upcoming daily partitions exist and optionally prunes expired ones.
func StartPartitionScheduler(ctx context.Context, pool *pgxpool.Pool, cfg config.DatabaseConfig) {
	run := func() {
		runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if _, err := EnsureDailyPartitions(runCtx, pool, time.Now(), cfg.PartitionLookbackDays, cfg.PartitionLookaheadDays); err != nil {
			slog.Error("ensure daily partitions failed", slog.Any("err", err))
		}
		if dropped, err := DropExpiredPartitions(runCtx, pool, time.Now(), cfg.PartitionRetentionDays); err != nil {
			slog.Error("drop expired partitions failed", slog.Any("err", err))
		} else if len(dropped) > 0 {
			slog.Info("dropped expired location partitions", slog.Any("tables", dropped))
		}
	}

	ticker := time.NewTicker(6 * time.Hour)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}
