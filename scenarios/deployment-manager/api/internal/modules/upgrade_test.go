package modules

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deployment-manager/internal/business"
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
