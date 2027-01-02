package runs_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"test-genie/internal/execution"
	sharedartifacts "test-genie/internal/shared/artifacts"
	sharedruns "test-genie/internal/shared/runs"
	"test-genie/internal/testsqlite"
)

func TestIndexedRetentionMigratesLegacyFilesAndUsesSQLiteAsOwner(t *testing.T) {
	dir := t.TempDir()
	idx := sharedruns.NewIndex(dir)
	now := time.Date(2026, 12, 14, 17, 0, 0, 0, time.UTC)
	for _, run := range []sharedruns.RunRecord{
		{RunID: "legacy-complete", Scenario: "demo", StartedAt: now, Status: sharedruns.StatusFailed},
		{RunID: "pending-old", Scenario: "demo", StartedAt: now, Status: sharedruns.StatusPassed},
	} {
		if err := idx.Append(run); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(sharedartifacts.RunDir(dir, "pending-old"), 0o755); err != nil {
		t.Fatal(err)
	}
	tombstoneDir := filepath.Join(dir, sharedartifacts.CoverageRoot, "retention-tombstones")
	if err := os.MkdirAll(tombstoneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tombstone := range []struct {
		RunID       string    `json:"runId"`
		CreatedAt   time.Time `json:"createdAt"`
		Reason      string    `json:"reason,omitempty"`
		Status      string    `json:"status,omitempty"`
		CompletedAt time.Time `json:"completedAt,omitempty"`
	}{
		{RunID: "legacy-complete", CreatedAt: now.Add(-time.Hour), Reason: "explicit", Status: "failed", CompletedAt: now},
		{RunID: "pending-old", CreatedAt: now.Add(-time.Minute)}, // legacy fields omitted; imported as unknown and recovered
	} {
		data, err := json.Marshal(tombstone)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(tombstoneDir, sharedartifacts.SanitizeFilename(tombstone.RunID)+".json")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	repo := execution.NewSuiteExecutionRepository(testsqlite.Open(t))
	service := sharedruns.NewRetentionService(dir, sharedruns.DefaultRetentionPolicy()).WithDetailStore(repo)
	if err := service.Reconcile(context.Background()); err != nil {
		t.Fatalf("migrate and reconcile legacy history: %v", err)
	}
	for _, runID := range []string{"legacy-complete", "pending-old"} {
		if _, err := os.Stat(filepath.Join(tombstoneDir, runID+".json")); !os.IsNotExist(err) {
			t.Errorf("legacy tombstone %s remains after migration: %v", runID, err)
		}
	}
	if _, err := idx.Find("pending-old"); err != sharedruns.ErrRunNotFound {
		t.Fatalf("pending legacy deletion remains in active index: %v", err)
	}
	page, err := service.ListDeletedPage(context.Background(), nil, "", "", 10)
	if err != nil {
		t.Fatalf("read indexed history: %v", err)
	}
	if len(page.Runs) != 2 || page.Runs[0].RunID != "legacy-complete" || page.Runs[0].Reason != "explicit" || page.Runs[0].Status != "failed" || !page.Runs[0].DeletedAt.Equal(now) || page.Runs[1].RunID != "pending-old" || page.Runs[1].Reason != "unknown" || page.Runs[1].Status != "unknown" {
		t.Fatalf("migrated indexed history = %+v", page.Runs)
	}
}

func TestIndexedRetentionDeletionUsesDurableJournalWithoutJSONTombstone(t *testing.T) {
	dir := t.TempDir()
	idx := sharedruns.NewIndex(dir)
	runID := "indexed-delete"
	if err := idx.Append(sharedruns.RunRecord{RunID: runID, Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sharedartifacts.RunDir(dir, runID), 0o755); err != nil {
		t.Fatal(err)
	}
	repo := execution.NewSuiteExecutionRepository(testsqlite.Open(t))
	service := sharedruns.NewRetentionService(dir, sharedruns.DefaultRetentionPolicy()).WithDetailStore(repo)
	if err := service.Delete(context.Background(), runID, false); err != nil {
		t.Fatalf("Delete through indexed journal: %v", err)
	}
	page, err := service.ListDeletedPage(context.Background(), nil, "", "", 10)
	if err != nil || len(page.Runs) != 1 || page.Runs[0].RunID != runID || page.Runs[0].Status != sharedruns.StatusPassed || page.Runs[0].Reason != "explicit" {
		t.Fatalf("indexed deletion history = %+v, err=%v", page.Runs, err)
	}
	if _, err := os.Stat(filepath.Join(dir, sharedartifacts.CoverageRoot, "retention-tombstones", runID+".json")); !os.IsNotExist(err) {
		t.Fatalf("new production deletion wrote a JSON tombstone: %v", err)
	}
}
