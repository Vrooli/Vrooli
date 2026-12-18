package runmodel

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestSchemaIsAvailable(t *testing.T) {
	if Schema() == "" {
		t.Fatal("run-model schema must be embedded")
	}
}

func TestSchemaRetiresLegacyTimestampTriggersWithoutChangingRows(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	const revision = "2026-11-06T20:00:00.000000011Z"
	if _, err := db.Exec(`INSERT INTO runs (id, status, updated_at) VALUES ('retained', 'running', ?)`, revision); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO tasks (id, title, scope_path, status, updated_at)
		VALUES ('retained', 'Retained task', '.', 'running', ?)`, revision); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		CREATE TRIGGER update_runs_updated_at AFTER UPDATE ON runs FOR EACH ROW
			BEGIN UPDATE runs SET updated_at = datetime('now') WHERE id = NEW.id; END;
		CREATE TRIGGER update_tasks_updated_at AFTER UPDATE ON tasks FOR EACH ROW
			BEGIN UPDATE tasks SET updated_at = datetime('now') WHERE id = NEW.id; END;
	`); err != nil {
		t.Fatal(err)
	}
	const readRun = `SELECT status, updated_at FROM runs WHERE id='retained'`
	const readTask = `SELECT status, updated_at FROM tasks WHERE id='retained'`
	checkRow := func(query, wantStatus, wantRevision string) {
		t.Helper()
		var status, updatedAt string
		if err := db.QueryRow(query).Scan(&status, &updatedAt); err != nil {
			t.Fatal(err)
		}
		if status != wantStatus || updatedAt != wantRevision {
			t.Fatalf("row state = %q %q, want %q %q", status, updatedAt, wantStatus, wantRevision)
		}
	}
	for range 2 {
		if _, err := db.Exec(Schema()); err != nil {
			t.Fatal(err)
		}
		checkRow(readRun, "running", revision)
		checkRow(readTask, "running", revision)
	}
	const next = "2026-11-06T20:00:00.000001011Z"
	if _, err := db.Exec(`UPDATE runs SET status='complete', updated_at=? WHERE id='retained'`, next); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE tasks SET status='completed', updated_at=? WHERE id='retained'`, next); err != nil {
		t.Fatal(err)
	}
	checkRow(readRun, "complete", next)
	checkRow(readTask, "completed", next)
}
