//go:build ignore

// Workflow Health supplies a fresh, already initialized Agent Inbox database.
// Never resolve a project default or create an unbound database.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/url"
	"os"
	"path/filepath"

	"agent-inbox/persistence"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

func main() {
	root, lease := os.Getenv("VROOLI_STORAGE_ROOT"), os.Getenv("TEST_GENIE_ROUTING_LEASE_ID")
	target := filepath.Join(root, "target.db")
	if os.Getenv("TEST_GENIE_SEEDS") != "1" || uuid.Validate(lease) != nil || !filepath.IsAbs(root) ||
		filepath.Base(root) != "test-genie-playbooks-"+lease || os.Getenv("PLAYBOOKS_SEED_STATE_DIR") != root || os.Getenv("PLAYBOOKS_SQLITE_PATH") != target {
		log.Fatal("Agent Inbox requires a private workflow lease")
	}
	real, err := filepath.EvalSymlinks(target)
	if err != nil || real != target {
		log.Fatal("expected the leased database file")
	}
	dsn := url.URL{Scheme: "file", Path: target, RawQuery: "mode=rw"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		log.Fatal("open leased database")
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	repo := persistence.NewRepository(db)
	chats, err := repo.ListChats(ctx, false, false)
	if err != nil || len(chats) != 0 {
		log.Fatal("expected a clean Agent Inbox schema")
	}
	title := "Inbox fixture " + lease[:8]
	if _, err := repo.CreateChat(ctx, title, "local/delivery-receipt", "bubble", "llm"); err != nil {
		log.Fatal("insert initial conversation")
	}
	out, err := os.OpenFile(filepath.Join(root, "seed-state.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		log.Fatal("seed output already exists or is unavailable")
	}
	err = json.NewEncoder(out).Encode(map[string]string{"inbox_fixture": title, "inbox_message": "Message " + lease[:8]})
	if closeErr := out.Close(); err != nil || closeErr != nil {
		log.Fatal("write seed output")
	}
}
