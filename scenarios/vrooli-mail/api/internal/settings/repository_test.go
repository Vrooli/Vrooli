package settings

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	_ "modernc.org/sqlite"
)

func TestStoreUsesDefaultsOnceAndRejectsStaleUpdates(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store := Store{DB: db, Defaults: Policy{AllowOwnerAgentsRead: true}}
	first, err := store.Read(ctx)
	if err != nil || first.Revision != 1 || !first.AllowOwnerAgentsRead || first.AllowOwnerAgentsDraft {
		t.Fatalf("defaults %+v %v", first, err)
	}
	updated, err := store.Update(ctx, Policy{AllowOwnerAgentsDraft: true}, first.Revision)
	if err != nil || updated.Revision != 2 || updated.AllowOwnerAgentsRead || !updated.AllowOwnerAgentsDraft {
		t.Fatalf("updated %+v %v", updated, err)
	}
	if _, err = store.Update(ctx, first, first.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	store.Defaults = Policy{AllowOwnerAgentsRead: true}
	// Existing policy reads must not attempt writes, even conflict-ignored
	// inserts: readers may use a read-only connection or contend with writers.
	if _, err = db.Exec(`CREATE TRIGGER reject_settings_insert BEFORE INSERT ON mail_settings BEGIN SELECT RAISE(FAIL, 'unexpected insert'); END`); err != nil {
		t.Fatal(err)
	}
	again, err := store.Read(ctx)
	if err != nil || again != updated {
		t.Fatalf("defaults overwrote policy %+v %v", again, err)
	}
}
