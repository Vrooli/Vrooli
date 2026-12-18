package workspace

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
)

func testRepo(t *testing.T) Repository {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	return NewSQLiteRepository(db, schedule.System())
}

func TestLocalRecoverySelectionOpensOnlyTheRequestedExistingDataset(t *testing.T) {
	r := testRepo(t)
	ctx := context.Background()
	base := NewService(r)
	older, err := base.Create(ctx, CreateInput{Name: "Older", OwnerSubject: LocalOwnerSubject, IdempotencyKey: "older"})
	if err != nil {
		t.Fatal(err)
	}
	newer, err := base.Create(ctx, CreateInput{Name: "Newer", OwnerSubject: LocalOwnerSubject, IdempotencyKey: "newer"})
	if err != nil {
		t.Fatal(err)
	}
	local, err := NewLocalServiceForRecovery(ctx, r, older.ID)
	if err != nil {
		t.Fatal(err)
	}
	visible, err := local.List(ctx, LocalOwnerSubject)
	if err != nil || len(visible) != 1 || visible[0].ID != older.ID {
		t.Fatalf("selected local dataset = %+v, %v", visible, err)
	}
	if _, err := local.Get(ctx, newer.ID, LocalOwnerSubject); err == nil {
		t.Fatal("normal service scope selected a different preserved dataset")
	}
	if _, err := NewLocalServiceForRecovery(ctx, r, "missing"); err == nil {
		t.Fatal("unknown local recovery selection was accepted")
	}
}

func TestLoadActiveDatasetIDIsStrictAndOptional(t *testing.T) {
	dir := t.TempDir()
	if id, err := LoadActiveDatasetID(dir); err != nil || id != "" {
		t.Fatalf("missing optional config = %q, %v", id, err)
	}
	path := filepath.Join(dir, activeDatasetConfigName)
	if err := os.WriteFile(path, []byte(`{"version":1,"activeDatasetId":"legacy-id"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if id, err := LoadActiveDatasetID(dir); err != nil || id != "legacy-id" {
		t.Fatalf("valid config = %q, %v", id, err)
	}
	for _, invalid := range []string{
		`{"version":2,"activeDatasetId":"legacy-id"}`,
		`{"version":1,"activeDatasetId":" "}`,
		`{"version":1,"activeDatasetId":"legacy-id","owner":"alice"}`,
		`{"version":1,"activeDatasetId":"legacy-id"}{}`,
	} {
		if err := os.WriteFile(path, []byte(invalid), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadActiveDatasetID(dir); err == nil {
			t.Fatalf("invalid config accepted: %s", invalid)
		}
	}
}

func TestMigrateLegacyOwnersPreservesDatasetsAndIsIdempotent(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct{ id, owner string }{{"older", "owner-a"}, {"newer", "owner-b"}, {"nooch-demo", "test"}} {
		if _, err := db.Exec(`INSERT INTO workspaces(id,name,owner_subject,revision,created_at,updated_at) VALUES(?,?,?,1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`, row.id, row.id, row.owner); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO workspace_idempotency(owner_subject,idempotency_key,request_hash,workspace_id,created_at) VALUES('owner-a','older-retry','hash-a','older','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacyOwners(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacyOwners(context.Background(), db); err != nil {
		t.Fatalf("second migration: %v", err)
	}
	rows, err := db.Query(`SELECT id,owner_subject FROM workspaces ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var id, owner string
		if err := rows.Scan(&id, &owner); err != nil {
			t.Fatal(err)
		}
		got[id] = owner
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got["older"] != LocalOwnerSubject || got["newer"] != LocalOwnerSubject || got["nooch-demo"] != "test" {
		t.Fatalf("migrated workspace records = %#v", got)
	}
	var migratedOwner, datasetID string
	if err := db.QueryRow(`SELECT owner_subject,workspace_id FROM workspace_idempotency WHERE idempotency_key='older-retry'`).Scan(&migratedOwner, &datasetID); err != nil {
		t.Fatal(err)
	}
	if migratedOwner != LocalOwnerSubject || datasetID != "older" {
		t.Fatalf("idempotency record changed: owner=%q dataset=%q", migratedOwner, datasetID)
	}
}

func TestMigrateLegacyOwnersRejectsIdempotencyCollisionsWithoutMutation(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct{ id, owner string }{{"older", "owner-a"}, {"newer", "owner-b"}} {
		if _, err := db.Exec(`INSERT INTO workspaces(id,name,owner_subject,revision,created_at,updated_at) VALUES(?,?,?,1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`, row.id, row.id, row.owner); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO workspace_idempotency(owner_subject,idempotency_key,request_hash,workspace_id,created_at) VALUES(?, 'same-key', ?, ?, '2026-01-01T00:00:00Z')`, row.owner, row.owner, row.id); err != nil {
			t.Fatal(err)
		}
	}
	if err := MigrateLegacyOwners(context.Background(), db); err == nil {
		t.Fatal("migration accepted a conflicting idempotency key")
	}
	var ownerCount, migrationCount int
	if err := db.QueryRow(`SELECT COUNT(DISTINCT owner_subject) FROM workspaces`).Scan(&ownerCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM workspace_migrations WHERE name=?`, localOwnerMigration).Scan(&migrationCount); err != nil {
		t.Fatal(err)
	}
	if ownerCount != 2 || migrationCount != 0 {
		t.Fatalf("failed migration partially mutated data: owners=%d migration marker=%d", ownerCount, migrationCount)
	}
}

func TestWorkspaceOwnershipAndIdempotency(t *testing.T) {
	r := testRepo(t)
	ctx := context.Background()
	w, err := NewService(r).Create(ctx, CreateInput{Name: " Home ", OwnerSubject: "alice", IdempotencyKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	again, err := NewService(r).Create(ctx, CreateInput{Name: "Home", OwnerSubject: "alice", IdempotencyKey: "k1"})
	if err != nil || again.ID != w.ID {
		t.Fatalf("retry got %#v, %v", again, err)
	}
	if _, err := NewService(r).Create(ctx, CreateInput{Name: "Other", OwnerSubject: "alice", IdempotencyKey: "k1"}); err == nil {
		t.Fatal("changed payload did not conflict")
	}
	if _, err := NewService(r).Get(ctx, w.ID, "bob"); err == nil {
		t.Fatal("foreign workspace was readable")
	}
	items, err := NewService(r).List(ctx, "bob")
	if err != nil || len(items) != 0 {
		t.Fatalf("foreign list: %#v, %v", items, err)
	}
}

func TestLocalServiceHidesDemoAndAllowsOneImplicitDataset(t *testing.T) {
	r := testRepo(t)
	ctx := context.Background()
	base := NewService(r)
	if _, err := r.Create(ctx, Workspace{ID: "nooch-demo", Name: "Nooch demo", OwnerSubject: LocalOwnerSubject}); err != nil {
		t.Fatal(err)
	}
	legacy, err := base.Create(ctx, CreateInput{Name: "Older personal data", OwnerSubject: LocalOwnerSubject, IdempotencyKey: "legacy"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := base.Create(ctx, CreateInput{Name: "Home", OwnerSubject: LocalOwnerSubject, IdempotencyKey: "home"}); err != nil {
		t.Fatal(err)
	}
	local, err := NewLocalService(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	visible, err := local.List(ctx, LocalOwnerSubject)
	if err != nil || len(visible) != 1 || visible[0].Name != "Home" {
		t.Fatalf("local dataset list = %+v, %v", visible, err)
	}
	created, err := local.Create(ctx, CreateInput{Name: "Another dataset", OwnerSubject: "ignored", IdempotencyKey: "another"})
	if err != nil || created.ID != visible[0].ID {
		t.Fatalf("second create switched/created a dataset: %+v, %v", created, err)
	}
	if _, err := local.Get(ctx, "nooch-demo", LocalOwnerSubject); err == nil {
		t.Fatal("demo became a caller-selectable personal dataset")
	}
	if _, err := local.Get(ctx, legacy.ID, LocalOwnerSubject); err == nil {
		t.Fatal("normal service scope selected a legacy dataset")
	}
	recovery, ok := local.(RecoveryReader)
	if !ok {
		t.Fatal("local service has no explicit recovery reader")
	}
	if got, err := recovery.GetLegacyForRecovery(ctx, legacy.ID); err != nil || got.ID != legacy.ID {
		t.Fatalf("legacy recovery read = %+v, %v", got, err)
	}
	if _, err := local.Get(ctx, "another-id", LocalOwnerSubject); err == nil {
		t.Fatal("caller selected a nonexistent dataset")
	}
}
