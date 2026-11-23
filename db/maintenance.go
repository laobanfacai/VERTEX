package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// TableStat is one row's storage footprint for the maintenance view.
type TableStat struct {
	Name       string `json:"name"`
	TotalBytes int64  `json:"total_bytes"`
	LiveTuples int64  `json:"live_tuples"`
	DeadTuples int64  `json:"dead_tuples"`
}

// MaintenanceStats is the database storage snapshot shown on the maintenance
// card: the whole-database size plus the largest tables with their dead-tuple
// counts (dead tuples are the space a plain VACUUM reclaims for reuse and a
// VACUUM FULL returns to the operating system).
type MaintenanceStats struct {
	DatabaseBytes int64       `json:"database_bytes"`
	Tables        []TableStat `json:"tables"`
	CapturedAt    time.Time   `json:"captured_at"`
}

// MaintenanceStats reads the current database size and the largest tables.
func (d *DB) MaintenanceStats(ctx context.Context, limit int) (MaintenanceStats, error) {
	if limit <= 0 || limit > 50 {
		limit = 12
	}
	out := MaintenanceStats{CapturedAt: time.Now()}
	if err := d.QueryRowContext(ctx, `SELECT pg_database_size(current_database())`).Scan(&out.DatabaseBytes); err != nil {
		return out, fmt.Errorf("read database size: %w", err)
	}
	rows, err := d.QueryContext(ctx, `
		SELECT relname,
		       pg_total_relation_size(relid),
		       COALESCE(n_live_tup, 0),
		       COALESCE(n_dead_tup, 0)
		FROM pg_stat_user_tables
		ORDER BY pg_total_relation_size(relid) DESC
		LIMIT $1`, limit)
	if err != nil {
		return out, fmt.Errorf("read table stats: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var t TableStat
		if err := rows.Scan(&t.Name, &t.TotalBytes, &t.LiveTuples, &t.DeadTuples); err != nil {
			return out, err
		}
		out.Tables = append(out.Tables, t)
	}
	return out, rows.Err()
}

// execSimple runs a statement over the simple query protocol on a dedicated
// connection. VACUUM cannot run inside a transaction block or as a prepared
// statement, so it must not go through database/sql's extended-protocol path.
// pgx's Conn.Exec with no arguments uses the simple protocol, which VACUUM
// requires.
func (d *DB) execSimple(ctx context.Context, sql string) error {
	conn, err := d.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(driverConn any) error {
		pc, ok := driverConn.(*stdlib.Conn)
		if !ok {
			return fmt.Errorf("unexpected driver connection type %T", driverConn)
		}
		var pgxConn *pgx.Conn = pc.Conn()
		_, execErr := pgxConn.Exec(ctx, sql)
		return execErr
	})
}

// VacuumAnalyze runs a plain VACUUM (ANALYZE) over the whole database. It takes
// only a light lock, never blocking reads or writes, and returns reclaimed
// space to each table's free list (the on-disk files do not shrink). Safe to
// run automatically after a deletion.
func (d *DB) VacuumAnalyze(ctx context.Context) error {
	return d.execSimple(ctx, "VACUUM (ANALYZE)")
}

// VacuumFullResult reports what a compaction pass reclaimed.
type VacuumFullResult struct {
	Tables      []string      `json:"tables"`
	BeforeBytes int64         `json:"before_bytes"`
	AfterBytes  int64         `json:"after_bytes"`
	FreedBytes  int64         `json:"freed_bytes"`
	DurationMS  int64         `json:"duration_ms"`
	Duration    time.Duration `json:"-"`
}

// compactTables is the curated set VACUUM FULL rewrites: the tables that grow
// large and leave dead space behind when tasks are deleted. The whole-database
// VACUUM FULL is intentionally avoided; it would take an exclusive lock on
// every table and need temporary space equal to the entire database.
var compactTables = []string{"activity", "llm_records", "findings", "exploration_nodes", "exploration_edges"}

// VacuumFull rewrites the curated large tables, returning freed disk space to
// the operating system. Each VACUUM FULL takes an ACCESS EXCLUSIVE lock on its
// table for the duration of the rewrite, so this blocks the engine's writes and
// must be triggered explicitly, never automatically. Time scales with the live
// (surviving) data rewritten, not with the dead rows removed.
func (d *DB) VacuumFull(ctx context.Context) (VacuumFullResult, error) {
	res := VacuumFullResult{Tables: compactTables}
	_ = d.QueryRowContext(ctx, `SELECT pg_database_size(current_database())`).Scan(&res.BeforeBytes)
	start := time.Now()
	for _, table := range compactTables {
		// Skip a table that does not exist rather than aborting the whole pass.
		var exists bool
		if err := d.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
			return res, fmt.Errorf("check table %s: %w", table, err)
		}
		if !exists {
			continue
		}
		if err := d.execSimple(ctx, "VACUUM (FULL, ANALYZE) "+table); err != nil {
			return res, fmt.Errorf("vacuum full %s: %w", table, err)
		}
	}
	res.Duration = time.Since(start)
	res.DurationMS = res.Duration.Milliseconds()
	_ = d.QueryRowContext(ctx, `SELECT pg_database_size(current_database())`).Scan(&res.AfterBytes)
	res.FreedBytes = res.BeforeBytes - res.AfterBytes
	if res.FreedBytes < 0 {
		res.FreedBytes = 0
	}
	return res, nil
}

// TaskDeleteEstimate approximates the storage a task deletion reclaims from the
// database. The exploration-scoped tables (activity, nodes, edges) hold the bulk
// of a task's rows; their on-disk footprint is estimated as row count times the
// table's average physical row size (pg_total_relation_size / reltuples), which
// avoids scanning the heap. The figure is an estimate, not an exact byte count.
type TaskDeleteEstimate struct {
	ActivityRows int64 `json:"activity_rows"`
	NodeRows     int64 `json:"node_rows"`
	EdgeRows     int64 `json:"edge_rows"`
	DBBytes      int64 `json:"db_bytes"`
}

// TaskDeleteEstimate reads the row counts and estimated byte footprint of the
// exploration-scoped tables a task deletion removes.
func (d *DB) TaskDeleteEstimate(ctx context.Context, explorationID int64) (TaskDeleteEstimate, error) {
	var out TaskDeleteEstimate
	// Per-table average physical row size from the planner's statistics.
	avg := map[string]float64{}
	rows, err := d.QueryContext(ctx, `
		SELECT relname,
		       pg_total_relation_size(oid)::float8 / GREATEST(reltuples, 1)
		FROM pg_class
		WHERE relname IN ('activity','exploration_nodes','exploration_edges')
		  AND relkind = 'r'`)
	if err != nil {
		return out, fmt.Errorf("read table averages: %w", err)
	}
	for rows.Next() {
		var name string
		var perRow float64
		if err := rows.Scan(&name, &perRow); err != nil {
			rows.Close()
			return out, err
		}
		avg[name] = perRow
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	if err := d.QueryRowContext(ctx, `
		SELECT
			COALESCE((SELECT count(*) FROM activity WHERE exploration_id=$1), 0),
			COALESCE((SELECT count(*) FROM exploration_nodes WHERE exploration_id=$1), 0),
			COALESCE((SELECT count(*) FROM exploration_edges WHERE exploration_id=$1), 0)`,
		explorationID).Scan(&out.ActivityRows, &out.NodeRows, &out.EdgeRows); err != nil {
		return out, fmt.Errorf("count exploration rows: %w", err)
	}
	out.DBBytes = int64(float64(out.ActivityRows)*avg["activity"]) +
		int64(float64(out.NodeRows)*avg["exploration_nodes"]) +
		int64(float64(out.EdgeRows)*avg["exploration_edges"])
	return out, nil
}
