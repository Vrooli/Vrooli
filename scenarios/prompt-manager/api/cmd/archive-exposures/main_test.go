package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/storage"
)

func fixture(t *testing.T, extra string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "source.db")
	dsn, err := storage.SQLiteDSNAt(src, storage.SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE experiment_exposures (
	id INTEGER PRIMARY KEY, experiment_id TEXT NOT NULL, variant_id TEXT NOT NULL,
	run_id TEXT NOT NULL, execution_id TEXT NOT NULL, node_id TEXT NOT NULL,
	attempt_id TEXT NOT NULL, read_skill_id TEXT NOT NULL, provenance TEXT NOT NULL,
	observed_at TEXT NOT NULL, idempotency_key TEXT NOT NULL UNIQUE);
	CREATE TABLE unrelated (id TEXT PRIMARY KEY, value TEXT NOT NULL);
	INSERT INTO unrelated VALUES ('key','durable');
	WITH RECURSIVE ids(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM ids WHERE i<5000)
	INSERT INTO experiment_exposures SELECT i,'','','','','','','skill','unattributed','2026',i FROM ids;
	INSERT INTO experiment_exposures VALUES
	(5001,'e','','','','','','skill','unattributed','2026','a'),
	(5002,'','v','','','','','skill','unattributed','2026','b'),
	(5003,'','','run','','','','skill','verified-run','2026','c'),
	(5004,'','','','workflow','','','skill','unattributed','2026','d'),
	(5005,'','','','','node','','skill','unattributed','2026','e'),
	(5006,'','','','','','attempt','skill','unattributed','2026','f'),
	(5007,'','','','','','','skill','unknown','2026','g');` + extra)
	if err != nil {
		t.Fatal(err)
	}
	return src, filepath.Join(dir, "prepared")
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPrepare(t *testing.T) {
	src, out := fixture(t, "")
	original := read(t, src)
	if err := prepare(src, out); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, read(t, src)) {
		t.Fatal("source changed")
	}
	path := filepath.Join(out, "candidate.db")
	if len(read(t, path)) >= len(original) {
		t.Fatal("candidate did not shrink")
	}
	dsn, err := storage.SQLiteReadOnlyDSNAt(path)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ids, value string
	if err := db.QueryRow("SELECT group_concat(id, ',') FROM (SELECT id FROM experiment_exposures ORDER BY id)").Scan(&ids); err != nil || ids != "5001,5002,5003,5004,5005,5006,5007" {
		t.Fatalf("retained ids %q, err %v", ids, err)
	}
	if err := db.QueryRow("SELECT value FROM unrelated WHERE id='key'").Scan(&value); err != nil || value != "durable" {
		t.Fatalf("unrelated data %q, err %v", value, err)
	}
	if err := prepare(src, out); err == nil {
		t.Fatal("accepted existing output directory")
	}
	if err := restore(filepath.Join(out, "original.db.gz"), filepath.Join(out, "wrong.db"), []byte("bad")); err == nil {
		t.Fatal("accepted wrong backup digest")
	}
}

func TestRejectUnsafeSources(t *testing.T) {
	for name, extra := range map[string]string{
		"trigger":    "CREATE TRIGGER t AFTER DELETE ON experiment_exposures BEGIN DELETE FROM unrelated; END;",
		"cascade":    "CREATE TABLE refs(id INTEGER REFERENCES experiment_exposures(id) ON DELETE CASCADE);",
		"no-orphans": "DELETE FROM experiment_exposures WHERE id<=5000;",
		"wal":        "",
	} {
		t.Run(name, func(t *testing.T) {
			src, out := fixture(t, extra)
			if name == "wal" {
				if err := os.WriteFile(src+"-wal", nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := prepare(src, out); err == nil {
				t.Fatal("accepted unsafe or ineligible source")
			}
			if _, err := os.Stat(filepath.Join(out, "candidate.db")); !os.IsNotExist(err) {
				t.Fatal("published unsafe candidate")
			}
		})
	}
}
