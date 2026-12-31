//go:build ignore

// Seed prepares the routed SQLite test database used by the mutating manual
// workflow Device Control playbook. It creates no platform identity and has no external
// side effect; the browser journey creates its synthetic identity itself.
package main

import (
	"database/sql"
	"log"
	"os"
	"strings"

	_ "modernc.org/sqlite"
)

func main() {
	// The playbooks isolation manager leases this run its own database and
	// names it in the playbooks-scoped variables. The generic pair is not read:
	// it would let this seed truncate whatever database was in the environment.
	dsn := strings.TrimSpace(os.Getenv("PLAYBOOKS_SQLITE_DSN"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("PLAYBOOKS_SQLITE_PATH"))
	}
	if dsn == "" {
		log.Fatal("seed: PLAYBOOKS_SQLITE_DSN or PLAYBOOKS_SQLITE_PATH is required")
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	// Only the leased pool receives this synthetic campaign. Leave the
	// operator ledger empty so profile creation is part of the browser proof.
	if _, err = db.Exec(`
 CREATE TABLE IF NOT EXISTS channel_manager_state (id INTEGER PRIMARY KEY CHECK(id=1), state_json TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS channel_manager_workspace(id INTEGER PRIMARY KEY CHECK(id=1),revision INTEGER NOT NULL CHECK(revision>0),state_json TEXT NOT NULL CHECK(json_valid(state_json)));
 DELETE FROM channel_manager_state;
 INSERT OR REPLACE INTO channel_manager_workspace(id,revision,state_json) VALUES(1,1,'{"s":{"custom":true,"name":"Operator checks","goal":"Review manual operations","url":"https://example.test/","accounts":[],"posts":[],"msgs":[],"checks":[],"logs":[],"paused":false},"prefs":{"zone":"UTC"}}');
 `); err != nil {
		log.Fatal(err)
	}
}
