//go:build ignore

// Only the routed test pool receives these fixtures. One historical record
// tests an existing program, with no publishing grant or browser assignment.
// New profiles must always be created as drafts by the normal UI.
package main

import (
	"database/sql"
	"log"
	"os"
	"strings"

	"channel-manager/handlers/channelmanager"
	_ "modernc.org/sqlite"
)

func main() {
	dsn := strings.TrimSpace(os.Getenv("PLAYBOOKS_SQLITE_DSN"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("PLAYBOOKS_SQLITE_PATH"))
	}
	if dsn == "" {
		log.Fatal("missing routed playbook storage")
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		log.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec(channelmanager.Schema()); err != nil {
		log.Fatal(err)
	}
	// A new allocation is empty. Never erase another run or an operator ledger.
	if _, err = tx.Exec(`
 INSERT INTO channel_manager_state(id,state_json) VALUES(1,'{"revision":1,"identities":{"fixture-existing":{"id":"fixture-existing","platform_id":"x","handle":"@fixture","purpose":"brand","status":"draft","lifecycle":"draft","environment_ref":"synthetic","automation_mode":"manual","attestations":{"region_locked":true,"unique_fingerprint":true}}}}');
 INSERT INTO channel_manager_workspace(id,revision,state_json) VALUES(1,1,'{"s":{"custom":true,"name":"Operator checks","goal":"Review manual operations","url":"https://example.test/","accounts":[],"posts":[],"msgs":[],"checks":[],"logs":[],"paused":false},"prefs":{"zone":"UTC"}}');
 `); err != nil {
		log.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		log.Fatal(err)
	}
}
