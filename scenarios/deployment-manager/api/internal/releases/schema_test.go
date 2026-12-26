package releases

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	_ "modernc.org/sqlite"
)

func TestSchemaIsTheReleaseDomainSchema(t *testing.T) {
	if len(Schema()) == 0 {
		t.Fatal("release schema is empty")
	}
}

func TestLegacyReleaseSchemaReconcilesBeforeDependentIndex(t *testing.T) {
	db, err := sql.Open("sqlite", "file:release-schema-compat?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	legacy := `CREATE TABLE releases (
        id TEXT PRIMARY KEY,
        profile_id TEXT NOT NULL,
        deployment_id TEXT,
        profile_version INTEGER,
        git_commit_hash TEXT NOT NULL,
        release_version TEXT NOT NULL,
        channel TEXT NOT NULL DEFAULT 'stable',
        status TEXT NOT NULL DEFAULT 'pending',
        release_notes TEXT,
        released_by TEXT,
        promoted_from_release_id TEXT,
        verification_evidence TEXT,
        created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
        published_at TIMESTAMP,
        updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
    );`
	if _, err := db.ExecContext(context.Background(), legacy); err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}

	if err := database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatalf("reconcile legacy schema: %v", err)
	}
	if err := database.ApplySchemas(context.Background(), db, database.SchemaProviderFunc(IndexesSchema)); err != nil {
		t.Fatalf("apply dependent indexes after reconciliation: %v", err)
	}

	if _, err := db.ExecContext(context.Background(), `SELECT idempotency_key FROM releases`); err != nil {
		t.Fatalf("reconciled idempotency_key is unavailable: %v", err)
	}
	rows, err := db.QueryContext(context.Background(), `PRAGMA index_list('releases')`)
	if err != nil {
		t.Fatalf("list release indexes: %v", err)
	}
	defer rows.Close()
	var found bool
	for rows.Next() {
		var seq int
		var name string
		var unique, partial int
		var origin string
		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			t.Fatalf("scan release index: %v", err)
		}
		if strings.EqualFold(name, "idx_releases_idempotency") {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate release indexes: %v", err)
	}
	if !found {
		t.Fatal("dependent idempotency index was not created")
	}
}

func TestLegacyCommitUniqueMigrationPreservesHistoryAndAllowsNewCandidate(t *testing.T) {
	db, err := sql.Open("sqlite", "file:release-schema-identity-migration?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	legacy := `CREATE TABLE releases (
        id TEXT PRIMARY KEY,
        profile_id TEXT NOT NULL,
        deployment_id TEXT,
        profile_version INTEGER,
        git_commit_hash TEXT NOT NULL,
        artifact_digest TEXT,
        candidate_id TEXT,
        destination_revision_id TEXT,
        authorization_epoch INTEGER NOT NULL DEFAULT 1,
        idempotency_key TEXT,
        readiness_review_key TEXT,
        release_version TEXT NOT NULL,
        channel TEXT NOT NULL DEFAULT 'stable',
        status TEXT NOT NULL DEFAULT 'pending',
        release_notes TEXT,
        released_by TEXT,
        promoted_from_release_id TEXT,
        readiness_goal_ref TEXT,
        approved_at_commit TEXT,
        verification_evidence TEXT,
        created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
        published_at TIMESTAMP,
        updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
        UNIQUE(profile_id, git_commit_hash, channel)
    );`
	if _, err := db.Exec(legacy); err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}
	if err := database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatalf("reconcile legacy schema: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO releases (id, profile_id, git_commit_hash, artifact_digest, candidate_id, destination_revision_id, release_version, channel) VALUES ('legacy-release', 'p1', 'commit-1', 'sha256:old', 'candidate-old', 'destination-1', '1.0.0', 'stable')`); err != nil {
		t.Fatalf("insert legacy release: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO release_platforms (release_id, platform, status) VALUES ('legacy-release', 'linux-x64', 'published')`); err != nil {
		t.Fatalf("insert legacy platform: %v", err)
	}

	if err := MigrateLegacyReleaseConstraints(context.Background(), db); err != nil {
		t.Fatalf("migrate legacy uniqueness: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO releases (id, profile_id, git_commit_hash, artifact_digest, candidate_id, destination_revision_id, release_version, channel) VALUES ('new-release', 'p1', 'commit-1', 'sha256:new', 'candidate-new', 'destination-1', '1.1.0', 'stable')`); err != nil {
		t.Fatalf("insert same-commit new candidate: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM releases WHERE profile_id = 'p1' AND git_commit_hash = 'commit-1'`).Scan(&count); err != nil {
		t.Fatalf("count migrated releases: %v", err)
	}
	if count != 2 {
		t.Fatalf("migrated release history count = %d, want 2", count)
	}
	var indexes int
	if err := db.QueryRow("SELECT count(*) FROM pragma_index_list('releases') WHERE name IN ('idx_releases_profile_channel','idx_releases_status','idx_releases_commit','idx_releases_deployment')").Scan(&indexes); err != nil || indexes != 4 {
		t.Fatalf("first boot release indexes: %d, %v", indexes, err)
	}
	var enabled bool
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&enabled); err != nil || !enabled {
		t.Fatalf("foreign keys disabled after migration: %v", err)
	}
	var platforms int
	if err := db.QueryRow(`SELECT COUNT(*) FROM release_platforms WHERE release_id = 'legacy-release'`).Scan(&platforms); err != nil {
		t.Fatalf("count migrated platform rows: %v", err)
	}
	if platforms != 1 {
		t.Fatalf("migrated platform history count = %d, want 1", platforms)
	}
}

func TestReviewBindingsRequireStoredReleaseIdentities(t *testing.T) {
	db, err := sql.Open("sqlite", "file:release-schema-review-fk?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		t.Fatalf("enable foreign keys: %v", err)
	}
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO release_review_bindings
		(review_id, canonical_json, candidate_id, destination_revision_id, status)
		VALUES ('review-1', '{}', 'missing-candidate', 'missing-destination', 'approved')`); err == nil {
		t.Fatal("review binding accepted missing candidate and destination identities")
	}
}

func TestMigrationRetainsUnknownReleaseDataOnRestoreFailure(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
 PRAGMA foreign_keys=ON;
 ALTER TABLE releases ADD COLUMN imported_note TEXT;
 INSERT INTO releases(id,profile_id,git_commit_hash,release_version,imported_note) VALUES('r','p','abc','1','keep');
 CREATE UNIQUE INDEX release_commit_history ON releases(profile_id,git_commit_hash,channel) WHERE status='published';
 CREATE UNIQUE INDEX release_expression ON releases(lower(profile_id),git_commit_hash,channel);
 `); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := MigrateLegacyReleaseConstraints(ctx, db); err != nil {
		t.Fatalf("partial or expression index triggered rebuild: %v", err)
	}
	if _, err := db.Exec("CREATE UNIQUE INDEX legacy ON releases(profile_id,git_commit_hash,channel)"); err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacyReleaseConstraints(ctx, db); err == nil || !strings.Contains(err.Error(), "restore release history") {
		t.Fatalf("expected unknown column to stop rebuild: %v", err)
	}
	var note string
	if err := db.QueryRowContext(ctx, "SELECT imported_note FROM releases WHERE id='r'").Scan(&note); err != nil || note != "keep" {
		t.Fatal("rollback lost release data", err)
	}
	var enabled bool
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil || !enabled {
		t.Fatal("failed migration disabled foreign keys", err)
	}
}
