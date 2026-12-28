package pipeline

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/health"
	"scenario-to-desktop-api/preflight"
)

func TestFileStoreReloadPreservesPreflight(t *testing.T) {
	dir := t.TempDir()
	store, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.Save(&Status{
		PipelineID: "desktop", Status: StatusCompleted,
		Stages: map[string]*StageResult{
			StagePreflight: {
				Stage: StagePreflight, Status: StatusCompleted,
				Details: &preflight.Response{Ready: &preflight.Ready{
					Ready:   true,
					Details: map[string]health.Status{"worker": {Message: "unavailable"}},
				}},
			},
		},
	})
	reopened, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	job, ok := reopened.Get("desktop")
	if !ok || job.Stages[StagePreflight] == nil {
		t.Fatal("lost the saved preflight stage")
	}
	ready := stageResultToProto(job.Stages[StagePreflight]).GetDetails().GetPreflight().GetReady()
	if !ready.GetReady() || len(ready.GetDetails()) != 1 ||
		ready.GetDetails()[0].GetServiceId() != "worker" ||
		ready.GetDetails()[0].GetMessage() != "unavailable" {
		t.Fatalf("lost readiness evidence after restart: %+v", ready)
	}
}

func TestFileStoreCreation(t *testing.T) {
	tempDir := t.TempDir()

	store, err := NewFileStore(tempDir)
	if err != nil {
		t.Fatalf("NewFileStore error: %v", err)
	}
	if store == nil {
		t.Fatalf("expected store to be created")
	}
}

func TestFileStoreCreatesDirectory(t *testing.T) {
	tempDir := t.TempDir()
	subDir := filepath.Join(tempDir, "nested", "pipeline", "data")

	store, err := NewFileStore(subDir)
	if err != nil {
		t.Fatalf("NewFileStore error: %v", err)
	}
	if store == nil {
		t.Fatalf("expected store to be created")
	}

	// Directory should exist
	info, err := os.Stat(subDir)
	if err != nil {
		t.Fatalf("expected directory to exist: %v", err)
	}
	if !info.IsDir() {
		t.Errorf("expected path to be a directory")
	}
}

func TestFileStoreSaveAndGet(t *testing.T) {
	tempDir := t.TempDir()
	store, _ := NewFileStore(tempDir)

	status := &Status{
		PipelineID:   "pipeline-123",
		ScenarioName: "test-scenario",
		Status:       StatusRunning,
		StartedAt:    time.Now().Unix(),
		Stages:       make(map[string]*StageResult),
	}

	store.Save(status)

	retrieved, ok := store.Get("pipeline-123")
	if !ok {
		t.Fatalf("expected to retrieve saved status")
	}
	if retrieved.PipelineID != "pipeline-123" {
		t.Errorf("expected PipelineID 'pipeline-123', got %q", retrieved.PipelineID)
	}
	if retrieved.ScenarioName != "test-scenario" {
		t.Errorf("expected ScenarioName 'test-scenario', got %q", retrieved.ScenarioName)
	}
}

func TestFileStoreGetNonexistent(t *testing.T) {
	tempDir := t.TempDir()
	store, _ := NewFileStore(tempDir)

	_, ok := store.Get("nonexistent")
	if ok {
		t.Errorf("expected false for nonexistent pipeline")
	}
}

func TestFileStorePersistence(t *testing.T) {
	tempDir := t.TempDir()

	// Create first store instance and save data
	store1, err := NewFileStore(tempDir)
	if err != nil {
		t.Fatalf("NewFileStore error: %v", err)
	}

	status := &Status{
		PipelineID:   "persistent-pipeline",
		ScenarioName: "persistence-test",
		Status:       StatusCompleted,
		StartedAt:    time.Now().Unix(),
		CompletedAt:  time.Now().Unix(),
		Stages: map[string]*StageResult{
			"bundle": {
				Stage:       "bundle",
				Status:      StatusCompleted,
				CompletedAt: time.Now().Unix(),
			},
		},
		StageOrder: []string{"bundle", "preflight", "generate"},
		Config: &PipelineConfig{
			ScenarioName: "persistence-test",
		},
	}
	store1.Save(status)

	// Verify file was created
	filePath := filepath.Join(tempDir, "persistent-pipeline.json")
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		t.Fatalf("expected file to be created at %s", filePath)
	}

	// Create a new store instance (simulating restart)
	store2, err := NewFileStore(tempDir)
	if err != nil {
		t.Fatalf("NewFileStore error on second create: %v", err)
	}

	// Data should be loaded from disk
	retrieved, ok := store2.Get("persistent-pipeline")
	if !ok {
		t.Fatalf("expected to retrieve pipeline after store recreation")
	}
	if retrieved.PipelineID != "persistent-pipeline" {
		t.Errorf("expected PipelineID 'persistent-pipeline', got %q", retrieved.PipelineID)
	}
	if retrieved.ScenarioName != "persistence-test" {
		t.Errorf("expected ScenarioName 'persistence-test', got %q", retrieved.ScenarioName)
	}
	if retrieved.Status != StatusCompleted {
		t.Errorf("expected Status 'completed', got %q", retrieved.Status)
	}
	if len(retrieved.Stages) != 1 {
		t.Errorf("expected 1 stage result, got %d", len(retrieved.Stages))
	}
	if retrieved.Config == nil {
		t.Errorf("expected PipelineConfig to be preserved")
	}
}

func TestFileStoreLoadOnStartup(t *testing.T) {
	tempDir := t.TempDir()

	// Manually create JSON files before creating store
	pipelines := []struct {
		id       string
		scenario string
	}{
		{"pipeline-1", "scenario-a"},
		{"pipeline-2", "scenario-b"},
		{"pipeline-3", "scenario-c"},
	}

	for _, p := range pipelines {
		filePath := filepath.Join(tempDir, p.id+".json")
		content := `{
			"pipeline_id": "` + p.id + `",
			"scenario_name": "` + p.scenario + `",
			"status": "completed",
			"stages": {},
			"stage_order": ["bundle"]
		}`
		if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}
	}

	// Create store - should load existing files
	store, err := NewFileStore(tempDir)
	if err != nil {
		t.Fatalf("NewFileStore error: %v", err)
	}

	// All pipelines should be loaded
	for _, p := range pipelines {
		retrieved, ok := store.Get(p.id)
		if !ok {
			t.Errorf("expected pipeline %q to be loaded", p.id)
			continue
		}
		if retrieved.ScenarioName != p.scenario {
			t.Errorf("expected ScenarioName %q for %q, got %q", p.scenario, p.id, retrieved.ScenarioName)
		}
	}

	// Verify list returns all
	all := store.List()
	if len(all) != 3 {
		t.Errorf("expected 3 pipelines in list, got %d", len(all))
	}
}

func TestFileStoreUpdate(t *testing.T) {
	tempDir := t.TempDir()
	store, _ := NewFileStore(tempDir)

	status := &Status{
		PipelineID:   "update-test",
		ScenarioName: "test",
		Status:       StatusPending,
		Stages:       make(map[string]*StageResult),
	}
	store.Save(status)

	// Update the status
	updated := store.Update("update-test", func(s *Status) {
		s.Status = StatusCompleted
		s.CompletedAt = time.Now().Unix()
	})
	if !updated {
		t.Errorf("expected Update to return true")
	}

	// Verify in-memory update
	retrieved, _ := store.Get("update-test")
	if retrieved.Status != StatusCompleted {
		t.Errorf("expected status 'completed', got %q", retrieved.Status)
	}

	// Verify persisted to disk
	store2, _ := NewFileStore(tempDir)
	retrieved2, ok := store2.Get("update-test")
	if !ok {
		t.Fatalf("expected to retrieve updated pipeline from disk")
	}
	if retrieved2.Status != StatusCompleted {
		t.Errorf("expected persisted status 'completed', got %q", retrieved2.Status)
	}
}

func TestFileStoreUpdateNonexistent(t *testing.T) {
	tempDir := t.TempDir()
	store, _ := NewFileStore(tempDir)

	updated := store.Update("nonexistent", func(s *Status) {
		s.Status = StatusCompleted
	})
	if updated {
		t.Errorf("expected Update to return false for nonexistent")
	}
}

func TestFileStoreUpdateStage(t *testing.T) {
	tempDir := t.TempDir()
	store, _ := NewFileStore(tempDir)

	status := &Status{
		PipelineID:   "stage-update-test",
		ScenarioName: "test",
		Status:       StatusRunning,
		Stages:       make(map[string]*StageResult),
	}
	store.Save(status)

	// Update a stage
	result := &StageResult{
		Stage:       "bundle",
		Status:      StatusFailed,
		CompletedAt: time.Now().Unix(),
		Error:       "retained stage diagnostic excerpt",
	}
	updated := store.UpdateStage("stage-update-test", "bundle", result)
	if !updated {
		t.Errorf("expected UpdateStage to return true")
	}

	// Verify in-memory update
	retrieved, _ := store.Get("stage-update-test")
	if retrieved.Stages["bundle"].Status != StatusFailed {
		t.Errorf("expected bundle stage status 'failed'")
	}
	if retrieved.Stages["bundle"].Error != "retained stage diagnostic excerpt" {
		t.Errorf("expected in-memory stage error, got %q", retrieved.Stages["bundle"].Error)
	}

	// Verify persisted to disk
	store2, _ := NewFileStore(tempDir)
	retrieved2, ok := store2.Get("stage-update-test")
	if !ok {
		t.Fatalf("expected to retrieve pipeline from disk")
	}
	if retrieved2.Stages["bundle"].Status != StatusFailed {
		t.Errorf("expected persisted bundle stage status 'failed'")
	}
	if retrieved2.Stages["bundle"].Error != "retained stage diagnostic excerpt" {
		t.Errorf("expected persisted stage error, got %q", retrieved2.Stages["bundle"].Error)
	}
}

func TestFileStoreDelete(t *testing.T) {
	tempDir := t.TempDir()
	store, _ := NewFileStore(tempDir)

	status := &Status{
		PipelineID:   "delete-test",
		ScenarioName: "test",
		Status:       StatusCompleted,
		Stages:       make(map[string]*StageResult),
	}
	store.Save(status)

	// Verify file exists
	filePath := filepath.Join(tempDir, "delete-test.json")
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		t.Fatalf("expected file to exist before delete")
	}

	// Delete
	deleted := store.Delete("delete-test")
	if !deleted {
		t.Errorf("expected Delete to return true")
	}

	// Verify removed from memory
	_, ok := store.Get("delete-test")
	if ok {
		t.Errorf("expected pipeline to be deleted from memory")
	}

	// Verify file deleted
	if _, err := os.Stat(filePath); !os.IsNotExist(err) {
		t.Errorf("expected file to be deleted from disk")
	}
}

func TestFileStoreDeleteNonexistent(t *testing.T) {
	tempDir := t.TempDir()
	store, _ := NewFileStore(tempDir)

	deleted := store.Delete("nonexistent")
	if deleted {
		t.Errorf("expected Delete to return false for nonexistent")
	}
}

func TestFileStoreList(t *testing.T) {
	tempDir := t.TempDir()
	store, _ := NewFileStore(tempDir)

	// Save multiple pipelines
	for i := 0; i < 5; i++ {
		store.Save(&Status{
			PipelineID:   "list-test-" + string(rune('a'+i)),
			ScenarioName: "test",
			Status:       StatusCompleted,
			Stages:       make(map[string]*StageResult),
		})
	}

	all := store.List()
	if len(all) != 5 {
		t.Errorf("expected 5 pipelines, got %d", len(all))
	}
}

func TestFileStoreCleanup(t *testing.T) {
	tempDir := t.TempDir()
	store, _ := NewFileStore(tempDir)
	now := time.Now()

	// Create pipelines with different completion times
	oldCompleted := &Status{
		PipelineID:  "old-completed",
		Status:      StatusCompleted,
		CompletedAt: now.Add(-48 * time.Hour).Unix(),
		Stages:      make(map[string]*StageResult),
	}
	recentCompleted := &Status{
		PipelineID:  "recent-completed",
		Status:      StatusCompleted,
		CompletedAt: now.Add(-1 * time.Hour).Unix(),
		Stages:      make(map[string]*StageResult),
	}
	running := &Status{
		PipelineID: "running",
		Status:     StatusRunning,
		Stages:     make(map[string]*StageResult),
	}
	oldFailed := &Status{
		PipelineID:  "old-failed",
		Status:      StatusFailed,
		CompletedAt: now.Add(-72 * time.Hour).Unix(),
		Stages:      make(map[string]*StageResult),
	}

	store.Save(oldCompleted)
	store.Save(recentCompleted)
	store.Save(running)
	store.Save(oldFailed)

	// Cleanup pipelines older than 24 hours
	cutoffTime := now.Add(-24 * time.Hour).Unix()
	store.Cleanup(cutoffTime)

	// Old completed and old failed should be deleted
	if _, ok := store.Get("old-completed"); ok {
		t.Error("expected old-completed to be cleaned up")
	}
	if _, ok := store.Get("old-failed"); ok {
		t.Error("expected old-failed to be cleaned up")
	}

	// Recent completed and running should remain
	if _, ok := store.Get("recent-completed"); !ok {
		t.Error("expected recent-completed to remain")
	}
	if _, ok := store.Get("running"); !ok {
		t.Error("expected running to remain")
	}

	// Verify files are also deleted
	if _, err := os.Stat(filepath.Join(tempDir, "old-completed.json")); !os.IsNotExist(err) {
		t.Error("expected old-completed.json to be deleted")
	}
	if _, err := os.Stat(filepath.Join(tempDir, "old-failed.json")); !os.IsNotExist(err) {
		t.Error("expected old-failed.json to be deleted")
	}
}
