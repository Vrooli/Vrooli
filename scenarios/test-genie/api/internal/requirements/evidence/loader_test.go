package evidence

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/artifactpaths"

	"test-genie/internal/requirements/types"
)

// memReader implements Reader for testing.
type memReader struct {
	files map[string][]byte
	dirs  map[string][]fs.DirEntry
}

func newMemReader() *memReader {
	return &memReader{
		files: make(map[string][]byte),
		dirs:  make(map[string][]fs.DirEntry),
	}
}

func (r *memReader) ReadFile(path string) ([]byte, error) {
	if data, ok := r.files[path]; ok {
		return data, nil
	}
	return nil, os.ErrNotExist
}

func (r *memReader) ReadDir(path string) ([]fs.DirEntry, error) {
	if entries, ok := r.dirs[path]; ok {
		return entries, nil
	}
	return nil, os.ErrNotExist
}

func (r *memReader) Exists(path string) bool {
	_, hasFile := r.files[path]
	_, hasDir := r.dirs[path]
	return hasFile || hasDir
}

type memDirEntry struct {
	name  string
	isDir bool
}

func (e *memDirEntry) Name() string               { return e.name }
func (e *memDirEntry) IsDir() bool                { return e.isDir }
func (e *memDirEntry) Type() fs.FileMode          { return 0 }
func (e *memDirEntry) Info() (fs.FileInfo, error) { return nil, nil }

func TestLoader_LoadAll_Empty(t *testing.T) {
	reader := newMemReader()
	loader := New(reader)

	bundle, err := loader.LoadAll(context.Background(), "/test/scenario")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if bundle == nil {
		t.Fatal("expected non-nil bundle")
	}
	if !bundle.IsEmpty() {
		t.Error("expected empty bundle")
	}
}

func TestLoader_LoadPhaseResults_NoDirectory(t *testing.T) {
	reader := newMemReader()
	loader := New(reader)

	results, err := loader.LoadPhaseResults(context.Background(), "/test/scenario")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("expected empty results, got: %d", len(results))
	}
}

func TestLoader_LoadPhaseResults_WithFiles(t *testing.T) {
	reader := newMemReader()
	const runID = "20251208-151044-loadtest"
	// The latest manifest points the loader at the most recent run.
	reader.files["/test/scenario/coverage/latest/manifest.json"] = []byte(`{"run_id":"` + runID + `"}`)
	runDir := "/test/scenario/coverage/runs/" + runID + "/phase-results"
	reader.dirs[runDir] = []fs.DirEntry{
		&memDirEntry{name: "unit.json", isDir: false},
	}
	reader.files[runDir+"/unit.json"] = []byte(`{
		"phase": "unit",
		"status": "passed",
		"duration_seconds": 5.5,
		"test_count": 10,
		"pass_count": 10,
		"requirement_ids": ["REQ-001", "REQ-002"]
	}`)

	loader := New(reader)
	results, err := loader.LoadPhaseResults(context.Background(), "/test/scenario")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if len(results) == 0 {
		t.Error("expected non-empty results")
	}
}

func TestLoadRunPhaseResultsUsesExplicitRunAndRejectsMalformedFiles(t *testing.T) {
	const runID = "20261207-123456-a1b2c3d4"
	reader := newMemReader()
	dir := artifactpaths.RunPhaseResultsDir("/artifacts", runID)
	reader.dirs[dir] = []fs.DirEntry{&memDirEntry{name: "unit.json"}}
	reader.files[filepath.Join(dir, "unit.json")] = []byte(`{"phase":"unit","results":[{"requirement_id":"REQ-001","status":"passed"}]}`)

	results, err := LoadRunPhaseResults(context.Background(), reader, "/artifacts", runID)
	if err != nil {
		t.Fatal(err)
	}
	if got := results["REQ-001"]; len(got) != 1 || got[0].Status != types.LivePassed {
		t.Fatalf("explicit run observations = %+v", results)
	}

	reader.files[filepath.Join(dir, "unit.json")] = []byte("{")
	if _, err := LoadRunPhaseResults(context.Background(), reader, "/artifacts", runID); err == nil {
		t.Fatal("malformed retained phase result must be rejected")
	}
	if _, err := LoadRunPhaseResults(context.Background(), reader, "/artifacts", "../latest"); err == nil {
		t.Fatal("invalid run ID must be rejected")
	}
}

func TestLoader_LoadVitestEvidence_NoFile(t *testing.T) {
	reader := newMemReader()
	loader := New(reader)

	evidence, err := loader.LoadVitestEvidence(context.Background(), "/test/scenario")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if len(evidence) != 0 {
		t.Errorf("expected empty evidence, got: %d", len(evidence))
	}
}

func TestLoader_LoadVitestEvidence_WithFile(t *testing.T) {
	reader := newMemReader()
	// Vitest coverage file expects files array with requirements list
	reader.files["/test/scenario/ui/coverage/vitest-requirements.json"] = []byte(`{
		"files": [
			{
				"path": "src/component.ts",
				"requirements": ["REQ-001"],
				"coverage": 85.5,
				"coveredLines": 100,
				"totalLines": 117
			}
		],
		"testFiles": [
			{
				"path": "src/component.test.ts",
				"requirementId": "REQ-001",
				"status": "passed",
				"duration": 0.5
			}
		]
	}`)

	loader := New(reader)
	evidence, err := loader.LoadVitestEvidence(context.Background(), "/test/scenario")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if len(evidence) == 0 {
		t.Error("expected non-empty evidence")
	}
	if results, ok := evidence["REQ-001"]; !ok {
		t.Error("expected evidence for REQ-001")
	} else if len(results) == 0 {
		t.Error("expected at least 1 result for REQ-001")
	}
}

func TestLoader_LoadManualValidations_NoFile(t *testing.T) {
	reader := newMemReader()
	loader := New(reader)

	manifest, err := loader.LoadManualValidations(context.Background(), "/test/scenario")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if manifest != nil && manifest.Count() > 0 {
		t.Error("expected empty manifest")
	}
}

func TestLoader_LoadManualValidations_WithFile(t *testing.T) {
	reader := newMemReader()
	reader.files["/test/scenario/coverage/manual-validations/log.jsonl"] = []byte(`{"requirement_id": "REQ-001", "status": "passed", "validated_at": "2024-01-01T00:00:00Z"}
{"requirement_id": "REQ-002", "status": "failed", "validated_at": "2024-01-02T00:00:00Z"}`)

	loader := New(reader)
	manifest, err := loader.LoadManualValidations(context.Background(), "/test/scenario")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if manifest == nil {
		t.Fatal("expected non-nil manifest")
	}
	if manifest.Count() != 2 {
		t.Errorf("expected 2 entries, got: %d", manifest.Count())
	}
	if v, ok := manifest.Get("REQ-001"); !ok {
		t.Error("expected REQ-001 in manifest")
	} else if v.Status != "passed" {
		t.Errorf("unexpected status: %s", v.Status)
	}
}

func TestLoader_LoadManualValidations_BusinessHealthLedger(t *testing.T) {
	const scenarioRoot = "/source/web-search"
	const artifactRoot = "/runs/web-search"
	reader := newMemReader()
	legacyPath := artifactpaths.ManualValidationsPath(artifactRoot)
	reader.files[legacyPath] = []byte(`{"requirement_id":"REQ-P1-014","status":"passed","validated_at":"2024-01-01T00:00:00Z"}`)
	loader := &loader{reader: reader, artifactRoot: func(string) (string, error) { return artifactRoot, nil }}

	manifest, err := loader.LoadManualValidations(t.Context(), scenarioRoot)
	if err != nil || manifest == nil || manifest.ManifestPath != legacyPath {
		t.Fatalf("legacy ledger when source ledger is absent: %v, %v", manifest, err)
	}

	sourcePath := artifactpaths.ManualValidationsPath(scenarioRoot)
	reader.files[sourcePath] = []byte(`{"scenario":"web-search","requirement_id":"REQ-P1-014","attested_by":"reviewer","attested_at":"2025-01-01T00:00:00Z","expires_at":"2100-01-01T00:00:00Z","notes":"Checked exact revisions."}
{"scenario":"web-search","requirement_id":"REQ-P1-014","attested_by":"older","attested_at":"2024-01-01T00:00:00Z","expires_at":"2024-02-01T00:00:00Z"}
{"scenario":"web-search","requirement_id":"REQ-P0-010","attested_by":"reviewer","attested_at":"2024-01-01T00:00:00Z","expires_at":"2024-02-01T00:00:00Z"}
{"scenario":"web-search","requirement_id":"REQ-P0-011","attested_by":"reviewer","attested_at":"2024-01-01T00:00:00Z"}
{"scenario":"other","requirement_id":"REQ-P0-012","attested_by":"reviewer","attested_at":"2024-01-01T00:00:00Z","expires_at":"2100-01-01T00:00:00Z"}
{"scenario":"web-search","requirement_id":"REQ-P1-013","attested_by":"reviewer","attested_at":"2024-01-01T00:00:00Z","expires_at":"2100-01-01T00:00:00Z","status":"failed"}`)
	manifest, err = loader.LoadManualValidations(t.Context(), scenarioRoot)
	if err != nil || manifest == nil || manifest.ManifestPath != sourcePath {
		t.Fatalf("Business Health source ledger: %v, %v", manifest, err)
	}
	current, ok := manifest.Get("REQ-P1-014")
	if !ok || current.ToLiveStatus() != types.LivePassed || current.ValidatedBy != "reviewer" ||
		current.ValidatedAt.Year() != 2025 || current.Notes != "Checked exact revisions." || current.ArtifactPath != sourcePath {
		t.Fatalf("current attestation: %+v", current)
	}
	expired, ok := manifest.Get("REQ-P0-010")
	if !ok || expired.ToLiveStatus() != types.LiveNotRun {
		t.Fatalf("expired attestation: %+v", expired)
	}
	for _, id := range []string{"REQ-P0-011", "REQ-P0-012", "REQ-P1-013"} {
		if invalid, ok := manifest.Get(id); ok {
			t.Errorf("invalid attestation %s was loaded: %+v", id, invalid)
		}
	}
}

func TestLoader_LoadExternalAutomationEvidence_WithProviderReceipt(t *testing.T) {
	reader := newMemReader()
	dir := "/test/scenario/bas/evidence"
	reader.dirs[dir] = []fs.DirEntry{
		&memDirEntry{name: "journeys.json", isDir: false},
	}
	reader.files[dir+"/journeys.json"] = []byte(`{
		"schema_version": 1,
		"producer": "browser-automation-studio",
		"scenario": "test-scenario",
		"generated_at": "2026-08-12T22:00:00Z",
		"records": [{
			"requirement_id": "REQ-JOURNEY",
			"validation_ref": "bas/cases/experience/first-run.json",
			"status": "passed",
			"phase": "integration",
			"evidence": "BAS execution run-1 produced video.webm",
			"source_path": "bas/cases/experience/first-run.json",
			"run_id": "run-1",
			"metadata": {"artifact_sha256": "abc"}
		}]
	}`)

	loader := New(reader)
	results, err := loader.LoadExternalAutomationEvidence(context.Background(), "/test/scenario")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	records := results.Get("REQ-JOURNEY")
	if len(records) != 1 {
		t.Fatalf("expected one journey record, got %d", len(records))
	}
	if records[0].Status != types.LivePassed {
		t.Fatalf("expected passed status, got %q", records[0].Status)
	}
	if records[0].Metadata["run_id"] != "run-1" {
		t.Fatalf("expected run provenance, got %#v", records[0].Metadata)
	}
}

func TestLoader_LoadExternalAutomationEvidence_RejectsUnprovenRows(t *testing.T) {
	reader := newMemReader()
	dir := "/test/scenario/coverage/external-evidence"
	reader.dirs[dir] = []fs.DirEntry{
		&memDirEntry{name: "invalid.json", isDir: false},
	}
	reader.files[dir+"/invalid.json"] = []byte(`{
		"schema_version": 1,
		"producer": "browser-automation-studio",
		"scenario": "test-scenario",
		"generated_at": "2026-08-12T22:00:00Z",
		"records": [{"requirement_id":"REQ-JOURNEY","status":"passed"}]
	}`)

	loader := New(reader)
	results, err := loader.LoadExternalAutomationEvidence(context.Background(), "/test/scenario")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if results.Count() != 0 {
		t.Fatalf("expected invalid row to be rejected, got %d records", results.Count())
	}
}

func TestLoader_LoadAll_WithAllSources(t *testing.T) {
	reader := newMemReader()

	// Phase results
	reader.dirs["/test/scenario/coverage/phase-results"] = []fs.DirEntry{
		&memDirEntry{name: "unit.json", isDir: false},
	}
	reader.files["/test/scenario/coverage/phase-results/unit.json"] = []byte(`{
		"phase": "unit",
		"status": "passed"
	}`)

	// Vitest evidence (correct format with files/testFiles arrays)
	reader.files["/test/scenario/ui/coverage/vitest-requirements.json"] = []byte(`{
		"files": [{"path": "src/test.ts", "requirements": ["REQ-001"]}]
	}`)

	// Manual validations
	reader.files["/test/scenario/coverage/manual-validations/log.jsonl"] = []byte(`{"requirement_id": "REQ-002", "status": "passed"}`)

	loader := New(reader)
	bundle, err := loader.LoadAll(context.Background(), "/test/scenario")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if bundle == nil {
		t.Fatal("expected non-nil bundle")
	}
	if bundle.IsEmpty() {
		t.Error("expected non-empty bundle")
	}
	if len(bundle.VitestEvidence) == 0 {
		t.Error("expected vitest evidence")
	}
	if bundle.ManualValidations == nil || bundle.ManualValidations.Count() == 0 {
		t.Error("expected manual validations")
	}
}

func TestEvidenceBundle_IsEmpty(t *testing.T) {
	bundle := types.NewEvidenceBundle()

	if !bundle.IsEmpty() {
		t.Error("new bundle should be empty")
	}

	bundle.PhaseResults["test"] = []types.EvidenceRecord{{}}

	if bundle.IsEmpty() {
		t.Error("bundle with phase results should not be empty")
	}
}

func TestManualValidation_IsExpired(t *testing.T) {
	pastDate := time.Now().Add(-24 * time.Hour)
	futureDate := time.Now().Add(24 * time.Hour)

	expired := types.ManualValidation{
		RequirementID: "REQ-001",
		ExpiresAt:     pastDate,
	}
	if !expired.IsExpired() {
		t.Error("past expiration should be expired")
	}

	notExpired := types.ManualValidation{
		RequirementID: "REQ-002",
		ExpiresAt:     futureDate,
	}
	if notExpired.IsExpired() {
		t.Error("future expiration should not be expired")
	}

	noExpiration := types.ManualValidation{
		RequirementID: "REQ-003",
	}
	if noExpiration.IsExpired() {
		t.Error("no expiration should not be expired")
	}
}

func TestManualValidation_ToLiveStatus(t *testing.T) {
	passed := types.ManualValidation{
		RequirementID: "REQ-001",
		Status:        "passed",
	}
	if passed.ToLiveStatus() != types.LivePassed {
		t.Errorf("expected passed, got: %s", passed.ToLiveStatus())
	}

	failed := types.ManualValidation{
		RequirementID: "REQ-002",
		Status:        "failed",
	}
	if failed.ToLiveStatus() != types.LiveFailed {
		t.Errorf("expected failed, got: %s", failed.ToLiveStatus())
	}

	expired := types.ManualValidation{
		RequirementID: "REQ-003",
		Status:        "passed",
		ExpiresAt:     time.Now().Add(-24 * time.Hour),
	}
	if expired.ToLiveStatus() != types.LiveNotRun {
		t.Errorf("expired should return not_run, got: %s", expired.ToLiveStatus())
	}
}

func TestEvidenceMap_Merge(t *testing.T) {
	map1 := types.EvidenceMap{
		"REQ-001": []types.EvidenceRecord{{Phase: "unit"}},
	}
	map2 := types.EvidenceMap{
		"REQ-001": []types.EvidenceRecord{{Phase: "integration"}},
		"REQ-002": []types.EvidenceRecord{{Phase: "unit"}},
	}

	map1.Merge(map2)

	if len(map1["REQ-001"]) != 2 {
		t.Errorf("expected 2 records for REQ-001, got: %d", len(map1["REQ-001"]))
	}
	if len(map1["REQ-002"]) != 1 {
		t.Errorf("expected 1 record for REQ-002, got: %d", len(map1["REQ-002"]))
	}
}

func TestGetPhaseStatus_UsesUntimestampedPhaseRecord(t *testing.T) {
	evidence := types.EvidenceMap{
		"__phase__unit": {{Phase: "unit", Status: types.LivePassed}},
	}
	if got := GetPhaseStatus(evidence, "unit"); got != types.LivePassed {
		t.Fatalf("GetPhaseStatus() = %q, want %q", got, types.LivePassed)
	}
}

// Integration test using real filesystem
func TestLoader_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	scenarioDir := filepath.Join(tmpDir, "scenario")
	artifactRoot, err := artifactpaths.ScenarioRoot("scenario")
	if err != nil {
		t.Fatal(err)
	}
	runID := "20260827-051100-governed"
	phaseResultsDir := artifactpaths.RunPhaseResultsDir(artifactRoot, runID)
	manualDir := filepath.Dir(artifactpaths.ManualValidationsPath(artifactRoot))
	vitestDir := filepath.Join(scenarioDir, "ui", "coverage")

	// Create directories
	for _, dir := range []string{phaseResultsDir, manualDir, vitestDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("create dir: %v", err)
		}
	}
	latestDir := filepath.Dir(artifactpaths.LatestManifestPath(artifactRoot))
	if err := os.MkdirAll(latestDir, 0o755); err != nil {
		t.Fatalf("create latest dir: %v", err)
	}
	if err := os.WriteFile(artifactpaths.LatestManifestPath(artifactRoot), []byte(`{"run_id":"`+runID+`"}`), 0o644); err != nil {
		t.Fatalf("write latest manifest: %v", err)
	}

	// Write phase result
	phaseData := []byte(`{"phase": "unit", "status": "passed", "test_count": 5}`)
	if err := os.WriteFile(filepath.Join(phaseResultsDir, "unit.json"), phaseData, 0o644); err != nil {
		t.Fatalf("write phase result: %v", err)
	}

	// Write vitest evidence
	vitestData := []byte(`[{"requirement_id": "REQ-001", "status": "passed", "file_path": "test.ts"}]`)
	if err := os.WriteFile(filepath.Join(vitestDir, "vitest-requirements.json"), vitestData, 0o644); err != nil {
		t.Fatalf("write vitest: %v", err)
	}

	// Write manual validations
	manualData := []byte(`{"requirement_id": "REQ-002", "status": "passed", "validated_at": "2024-01-01T00:00:00Z"}`)
	if err := os.WriteFile(filepath.Join(manualDir, "log.jsonl"), manualData, 0o644); err != nil {
		t.Fatalf("write manual: %v", err)
	}

	loader := NewDefault()
	bundle, err := loader.LoadAll(context.Background(), scenarioDir)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if bundle.IsEmpty() {
		t.Error("expected non-empty bundle")
	}

	t.Logf("Loaded evidence bundle:")
	t.Logf("  - Phase results: %d requirement mappings", len(bundle.PhaseResults))
	t.Logf("  - Vitest evidence: %d requirements", len(bundle.VitestEvidence))
	if bundle.ManualValidations != nil {
		t.Logf("  - Manual validations: %d entries", bundle.ManualValidations.Count())
	}
}
