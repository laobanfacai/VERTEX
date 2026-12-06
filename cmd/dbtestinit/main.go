// Command dbtestinit prepares a throwaway database for the Go test suite:
// it seeds the admin password and the RBAC catalog so authenticated routes
// (which require an admin user to exist) work on a freshly created database.
//
// Usage:
//
//	go run ./cmd/dbtestinit -dsn "$WSARTEX_PG_DSN" -password "testpassword"
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"golang.org/x/crypto/bcrypt"

	"wsartex/db"
)

func main() {
	dsn := flag.String("dsn", os.Getenv("WSARTEX_PG_DSN"), "PostgreSQL DSN (defaults to $WSARTEX_PG_DSN)")
	password := flag.String("password", "testpassword", "admin password to seed")
	seedLLM := flag.Bool("llm", true, "seed an active LLM profile so tasks resolve a provider")
	concurrency := flag.Bool("concurrency", false, "keep the task concurrency cap enabled (default: off in tests)")
	flag.Parse()

	if *dsn == "" {
		log.Fatal("no DSN: pass -dsn or set WSARTEX_PG_DSN")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(*password), bcrypt.DefaultCost)
	if err != nil {
		log.Fatalf("hash password: %v", err)
	}
	d, err := db.Open(*dsn)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer d.Close()

	if _, err := d.InsertSettingIfAbsent("auth.password_hash", string(hash)); err != nil {
		log.Fatalf("seed password: %v", err)
	}
	if err := d.BootstrapRBAC(string(hash)); err != nil {
		log.Fatalf("bootstrap rbac: %v", err)
	}
	if *seedLLM {
		if err := seedActiveProfile(d); err != nil {
			log.Fatalf("seed llm profile: %v", err)
		}
	}
	if !*concurrency {
		// The concurrency cap is ON by default since commit 3f0523a (limit 5).
		// In a shared test database the leftovers of an earlier package occupy
		// every slot, so a freshly created task lands in the FIFO queue instead
		// of being admitted — and a queued task never seeds its goal nodes.
		// Tests that exercise the cap itself re-enable it explicitly.
		if err := d.SetSetting("task_concurrency_enabled", "false"); err != nil {
			log.Fatalf("disable concurrency cap: %v", err)
		}
	}
	fmt.Println("test database initialised: admin password + RBAC catalog seeded")
}

// seedActiveProfile inserts an active LLM profile. Tests that exercise task
// admission need a resolvable provider: without one every task stays queued
// ("no runnable LLM configuration"), which is correct at runtime but is not
// what those tests assert. The endpoint is never contacted — only the
// provider resolution path matters.
//
// The profile disables connect/empty retries on purpose. The base URL points
// at a closed port, so every call fails; with the built-in retry ladder
// (0.5s + 1s + 2s) the failure takes ~3.5s, which is longer than the goal
// seeding poll window in TestCoreTaskLifecyclePG and makes the test fail on a
// timing artefact rather than on behaviour. Fail-fast keeps the "LLM
// produced nothing ⇒ fallback goal" path observable within the window.
func seedActiveProfile(d *db.DB) error {
	var exists bool
	if err := d.QueryRow(`SELECT EXISTS(SELECT 1 FROM llm_profiles WHERE is_default)`).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err := d.Exec(`INSERT INTO llm_profiles(name,format,base_url,model,api_key,is_default,streaming,
retry_connect_attempts,retry_empty_attempts)
VALUES('test-default','openai','http://127.0.0.1:1/v1','test-model','test-key',true,true,-1,-1)`)
	return err
}
