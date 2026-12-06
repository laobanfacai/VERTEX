package server

import (
	"database/sql"
	"fmt"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"wsartex/db"
)

// TestMain acquires a PostgreSQL advisory lock (7337741002) for the entire
// server test suite so cross-package DELETE cleanup races with db/agent
// packages are avoided when running `go test ./...`.
//
// It also drops the tasks an earlier package left behind. NewManager reloads
// every row in `tasks` and restarts a planner/worker loop for each live one,
// so leftovers from the db package would keep writing activities into the
// shared test database — and their background goroutines race the per-test
// TempDir cleanup ("directory is not empty").
func TestMain(m *testing.M) {
	dsn, _, err := db.DSN()
	if err != nil {
		os.Exit(m.Run())
	}
	conn, err := sql.Open("pgx", dsn)
	if err != nil || conn.Ping() != nil {
		os.Exit(m.Run())
	}
	defer conn.Close()
	if _, err := conn.Exec(`SELECT pg_advisory_lock(7337741002)`); err != nil {
		os.Exit(m.Run())
	}
	defer conn.Exec(`SELECT pg_advisory_unlock(7337741002)`) //nolint:errcheck
	dropLeftoverTasks(conn)
	os.Exit(m.Run())
}

// dropLeftoverTasks removes every task row plus its exploration graph. The
// exploration children cascade from `explorations`, but `tasks` references it
// with ON DELETE RESTRICT, so the task rows go first.
func dropLeftoverTasks(conn *sql.DB) {
	rows, err := conn.Query(`SELECT id, exploration_id FROM tasks`)
	if err != nil {
		return
	}
	type taskRow struct {
		id  int64
		exp int64
	}
	var leftovers []taskRow
	for rows.Next() {
		var r taskRow
		if err := rows.Scan(&r.id, &r.exp); err != nil {
			rows.Close()
			return
		}
		leftovers = append(leftovers, r)
	}
	rows.Close()
	for _, r := range leftovers {
		if _, err := conn.Exec(`DELETE FROM tasks WHERE id=$1`, r.id); err != nil {
			return
		}
	}
	for _, r := range leftovers {
		if r.exp > 0 {
			if _, err := conn.Exec(fmt.Sprintf(`DELETE FROM explorations WHERE id=%d`, r.exp)); err != nil {
				continue
			}
		}
	}
}
