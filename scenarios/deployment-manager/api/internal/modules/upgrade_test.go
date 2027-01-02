package modules

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deployment-manager/internal/business"
	internalreadiness "deployment-manager/internal/readiness"
	domain "deployment-manager/readiness"
)

func openUpgradeDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func bootTwice(t *testing.T, db *sql.DB) {
	t.Helper()
	for range 2 {
		if err := Initialize(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}
	var result string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil || result != "ok" {
		t.Fatalf("integrity check failed: %v", err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&count); err != nil || count != 0 {
		t.Fatalf("foreign key violations: %d (%v)", count, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM pragma_index_list('releases') WHERE name='idx_releases_idempotency' AND [unique]=1 AND partial=1").Scan(&count); err != nil || count != 1 {
		t.Fatalf("release identity index missing: %v", err)
	}
}

// Keep the old DDL independent of the current domain schema. A fresh database
// would never exercise a replay against unanswered, delivered and closed rows.
func TestUpgradeExistingInbox(t *testing.T) {
	db := openUpgradeDB(t, ":memory:")
	_, err := db.Exec(`
 CREATE TABLE shop_questions(id INTEGER PRIMARY KEY, app TEXT NOT NULL,shop TEXT NOT NULL,source_key TEXT NOT NULL,
 kind TEXT NOT NULL, body TEXT NOT NULL, due TEXT NOT NULL, draft TEXT NOT NULL DEFAULT '',
 answered INTEGER NOT NULL DEFAULT 0,revision INTEGER NOT NULL DEFAULT 1, UNIQUE(app,shop,source_key));
 CREATE TABLE shop_refund_notices(question_id INTEGER PRIMARY KEY REFERENCES shop_questions(id),
 intent TEXT NOT NULL,retry_at INTEGER NOT NULL DEFAULT 0,accepted_at INTEGER);
 INSERT INTO shop_questions VALUES
 (9,'a','web','return','Refund','duplicate','2027-01-01T00:00:00Z','edited',0,4),
 (12,'a','web','issue','Review','help','','sent externally',1,7),
 (14,'a','web','return2','Refund','order','2027-02-01T00:00:00Z','pending',0,2);
 INSERT INTO shop_refund_notices VALUES(9,'first',0,42),(14,'second',99,NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	bootTwice(t, db)
	inbox := business.Inbox{DB: db}
	rows, err := inbox.List(t.Context(), "a")
	if err != nil || len(rows) != 3 {
		t.Fatalf("inbox size %d: %v", len(rows), err)
	}
	if rows[0].ID != 9 || rows[0].Draft != "edited" || rows[0].Revision != 4 || rows[0].Notice != "handed_off" || rows[1].Notice != "retrying" || rows[2].Revision != 7 || !rows[2].Answered || rows[2].Draft != "sent externally" || rows[2].Stars != nil || rows[2].Wish != nil {
		t.Fatal("inbox history changed")
	}
	if err := inbox.Add(t.Context(), rows[0]); err != nil {
		t.Fatal(err)
	}
	pending, err := inbox.Pending(t.Context())
	if err != nil || len(pending) != 1 || pending[0].Count != 2 || pending[0].Due != "2027-01-01T00:00:00Z" {
		t.Fatal(pending, err)
	}
	var kept int
	if err := db.QueryRow("SELECT count(*) FROM shop_refund_notices WHERE (question_id=9 AND intent='first' AND accepted_at=42) OR (question_id=14 AND intent='second' AND retry_at=99 AND accepted_at IS NULL)").Scan(&kept); err != nil || kept != 2 {
		t.Fatal("refund handoff changed", err)
	}
}

// The source is opened read-only. Only private copies under t.TempDir receive
// DDL. Compare rows without logging customer, profile or deployment contents.
func TestInstalledSchemaCopy(t *testing.T) {
	source := os.Getenv("NASHIRA_UPGRADE_SOURCE")
	if source == "" {
		t.Skip("set NASHIRA_UPGRADE_SOURCE to rehearse an installed SQLite upgrade")
	}
	path, err := filepath.Abs(source)
	if err != nil {
		t.Fatal(err)
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	original := openUpgradeDB(t, uri.String())
	dir := t.TempDir()
	before, after := filepath.Join(dir, "before.db"), filepath.Join(dir, "after.db")
	if _, err := original.Exec("VACUUM INTO ?", before); err != nil {
		t.Fatal(err)
	}
	baseline := openUpgradeDB(t, before)
	if _, err := baseline.Exec("VACUUM INTO ?", after); err != nil {
		t.Fatal(err)
	}
	db := openUpgradeDB(t, after)
	bootTwice(t, db)
	if _, err := db.Exec("ATTACH DATABASE ? AS prior", before); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT name FROM prior.sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(tables) == 0 {
		t.Fatal("source has no application tables")
	}
	var total int
	for _, name := range tables {
		table := "\"" + strings.ReplaceAll(name, "\"", "\"\"") + "\""
		var columns string
		if err := db.QueryRow(`SELECT group_concat('"' || replace(name,'"','""') || '"', ',') FROM pragma_table_info(?, 'prior')`, name).Scan(&columns); err != nil {
			t.Fatal(err)
		}
		prior := "SELECT " + columns + ",count(*) FROM prior." + table + " GROUP BY " + columns
		current := "SELECT " + columns + ",count(*) FROM main." + table + " GROUP BY " + columns
		var count, changed int
		if err := db.QueryRow("SELECT (SELECT count(*) FROM prior."+table+"), EXISTS("+prior+" EXCEPT "+current+") OR EXISTS("+current+" EXCEPT "+prior+")").Scan(&count, &changed); err != nil || changed != 0 {
			t.Fatalf("table %s changed: %v", name, err)
		}
		total += count
	}
	t.Logf("verified %d existing tables and %d rows across two boots", len(tables), total)
}

// Keep the historical constraint independent of the current domain schema.
// Earlier databases have a different column order after additive repairs.
func legacyReviewDB(t *testing.T) (*sql.DB, domain.Review) {
	t.Helper()
	db := openUpgradeDB(t, ":memory:")
	if _, err := db.Exec(`
 PRAGMA foreign_keys=ON;
 CREATE TABLE readiness_reviews (
 review_key TEXT PRIMARY KEY, scenario TEXT NOT NULL, profile_id TEXT NOT NULL,
 candidate_commit TEXT NOT NULL, artifact_digest TEXT NOT NULL, targets_json TEXT NOT NULL,
 channel TEXT NOT NULL, policy_version INTEGER NOT NULL, status TEXT NOT NULL, comparison_mode TEXT NOT NULL,
 predecessor_release_id TEXT, predecessor_commit TEXT, predecessor_artifact_digest TEXT,
 created_at TIMESTAMP NOT NULL, updated_at TIMESTAMP NOT NULL, goal_ref TEXT, goal_closed_at TIMESTAMP,
 approved_at TIMESTAMP, approved_by TEXT,
 UNIQUE (scenario, profile_id, candidate_commit, artifact_digest, targets_json, channel, policy_version));`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(internalreadiness.Schema()); err != nil {
		t.Fatal(err)
	}
	review := domain.Review{Identity: domain.ReviewIdentity{
		Scenario: "landing-page-business-suite", ProfileID: "cloud", CandidateCommit: "abc",
		ArtifactDigest: "sha256:artifact", Targets: []string{"linux-x64"}, Channel: "stable", PolicyVersion: 2,
		CandidateID: "build", DestinationRevisionID: "server-a", AuthorizationEpoch: 1,
	}}
	repo := internalreadiness.NewSQLRepository(db, "sqlite")
	if _, err := repo.CreateOrGet(t.Context(), &review); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE readiness_reviews SET status='approved', approved_by='operator', approved_at=created_at;
 INSERT INTO readiness_human_checks VALUES(?, 'contact', 'passed', 'reviewer', 'proof', CURRENT_TIMESTAMP)`, review.Key); err != nil {
		t.Fatal(err)
	}
	return db, review
}

func TestUpgradeReviewIdentity(t *testing.T) {
	db, first := legacyReviewDB(t)
	repo := internalreadiness.NewSQLRepository(db, "sqlite")
	second := domain.Review{Identity: first.Identity}
	second.Identity.DestinationRevisionID = "server-b"
	if _, err := repo.CreateOrGet(t.Context(), &second); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Fatalf("fixture should reject identical artifact on second server: %v", err)
	}
	if err := Initialize(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var indexes int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_index_list('readiness_reviews')
 WHERE name IN ('readiness_profile_history','idx_readiness_reviews_lineage')`).Scan(&indexes); err != nil || indexes != 2 {
		t.Fatalf("missing review indexes after first boot: count=%d, err=%v", indexes, err)
	}
	if reused, err := repo.CreateOrGet(t.Context(), &second); err != nil || reused {
		t.Fatalf("create second review after upgrade: reused=%t, err=%v", reused, err)
	}
	bootTwice(t, db)
	for _, original := range []domain.Review{first, second} {
		retry := domain.Review{Identity: original.Identity}
		if reused, err := repo.CreateOrGet(t.Context(), &retry); err != nil || !reused || retry.Key != original.Key {
			t.Fatalf("lookup after reboot: reused=%t, err=%v", reused, err)
		}
		checks, err := repo.ListHumanChecks(t.Context(), original.Key)
		if err != nil {
			t.Fatal(err)
		}
		if original.Key == first.Key {
			if retry.Status != domain.ReviewApproved || retry.ApprovedBy != "operator" || retry.ApprovedAt == nil || !retry.ApprovedAt.Equal(first.CreatedAt) || len(checks) != 1 || checks[0].EvidenceReference != "proof" {
				t.Fatal("original approval or independent evidence changed")
			}
		} else if retry.Status != domain.ReviewCollecting || retry.ApprovedAt != nil || len(checks) != 0 {
			t.Fatal("second destination inherited the first destination's approval or evidence")
		}
	}
	var enabled bool
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&enabled); err != nil || !enabled {
		t.Fatalf("foreign keys disabled after upgrade: %v", err)
	}
}

func TestUpgradeReviewIdentityRollsBackUnknownColumns(t *testing.T) {
	db, first := legacyReviewDB(t)
	if _, err := db.Exec(`ALTER TABLE readiness_reviews ADD COLUMN imported_note TEXT;
 UPDATE readiness_reviews SET imported_note='keep'`); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(t.Context(), db); err == nil || !strings.Contains(err.Error(), "imported_note") {
		t.Fatalf("expected rollback on unknown source column: %v", err)
	}
	var kept int
	if err := db.QueryRow(`SELECT count(*) FROM readiness_reviews r
 JOIN readiness_review_release_bindings b USING(review_key)
 JOIN readiness_human_checks h USING(review_key)
 WHERE r.review_key=? AND r.imported_note='keep' AND b.destination_revision_id='server-a' AND h.evidence_reference='proof'`, first.Key).Scan(&kept); err != nil || kept != 1 {
		t.Fatalf("rollback changed review or dependent records: %v", err)
	}
	var enabled bool
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&enabled); err != nil || !enabled {
		t.Fatalf("foreign keys disabled after rollback: %v", err)
	}
}

func TestUpgradeReviewIdentityRollsBackDependentForeignKey(t *testing.T) {
	db, _ := legacyReviewDB(t)
	if _, err := db.Exec(`
 CREATE TABLE imported_reviews (
 scenario TEXT, profile_id TEXT, candidate_commit TEXT, artifact_digest TEXT, targets_json TEXT, channel TEXT, policy_version INTEGER,
 FOREIGN KEY(scenario, profile_id, candidate_commit, artifact_digest, targets_json, channel, policy_version)
 REFERENCES readiness_reviews(scenario, profile_id, candidate_commit, artifact_digest, targets_json, channel, policy_version));
 INSERT INTO imported_reviews SELECT scenario, profile_id, candidate_commit, artifact_digest, targets_json, channel, policy_version FROM readiness_reviews;`); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(t.Context(), db); err == nil || !strings.Contains(err.Error(), "foreign key") {
		t.Fatalf("expected rollback before breaking an existing foreign key: %v", err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&count); err != nil || count != 0 {
		t.Fatalf("invalid foreign keys after rollback: count=%d, err=%v", count, err)
	}
}
