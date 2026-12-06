package llmrec

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// TestMain acquires the same PostgreSQL advisory lock (7337741002) that the
// db, agent, server and evidence suites hold. The llmrec tests write to
// llm_usage and read it back by profile name; without the lock they race the
// other packages' global cleanup and the row count comes back short.
func TestMain(m *testing.M) {
	dsn := os.Getenv("WSARTEX_PG_DSN")
	if dsn == "" {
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
	os.Exit(m.Run())
}
