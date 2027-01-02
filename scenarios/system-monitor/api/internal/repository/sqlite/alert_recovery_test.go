package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestAlertCheckpointSurvivesInterruptedUpgrade(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	open := func(path string) *Repository {
		r, err := NewRepository(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = r.Close() })
		return r
	}
	live := open(filepath.Join(dir, "working.db"))
	if err := live.CreateAlert(ctx, &models.Alert{ID: "active", Type: "threshold", Severity: "warning", Message: "Memory pressure", Timestamp: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	alert, err := live.GetAlert(ctx, "active")
	if err != nil {
		t.Fatal(err)
	}
	if err = live.AcknowledgeAlert(ctx, alert, "operator"); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(dir, "checkpoint.db")
	if _, err = live.db.ExecContext(ctx, "VACUUM INTO ?", snapshot); err != nil {
		t.Fatal(err)
	}
	tx, err := live.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, "ALTER TABLE alerts RENAME TO alerts_in_progress"); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	check := func(repo *Repository) {
		t.Helper()
		rows, err := repo.GetActiveAlerts(ctx)
		if err != nil || len(rows) != 1 || rows[0].ID != "active" || rows[0].AckedAt == nil || rows[0].AckedBy != "operator" || rows[0].Message != "Memory pressure" {
			t.Fatalf("active incident or acknowledgement lost: %v %v", rows, err)
		}
	}
	check(live)
	if _, err = live.db.ExecContext(ctx, "UPDATE alerts SET message='new version'"); err != nil {
		t.Fatal(err)
	}
	restored := open(snapshot)
	var integrity string
	if err = restored.db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity %q: %v", integrity, err)
	}
	check(restored)
}
