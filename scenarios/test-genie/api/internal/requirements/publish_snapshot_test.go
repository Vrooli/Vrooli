package requirements

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/freshness-go/treedigest"
	"github.com/vrooli/vrooli/packages/artifactpaths"

	"test-genie/internal/requirements/snapshot"
	sharedruns "test-genie/internal/shared/runs"
)

func TestPublishRunSnapshotUsesRecordedEvidenceAndPreservesDeclarations(t *testing.T) {
	ctx := t.Context()
	source, artifacts := t.TempDir(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, body string) {
		t.Helper()
		must(os.MkdirAll(filepath.Dir(path), 0o755))
		must(os.WriteFile(path, []byte(body), 0o600))
	}
	reqPath := filepath.Join(source, "requirements", "module.json")
	prdPath := filepath.Join(source, "PRD.md")
	const declarations = `{"requirements":[{"id":"REQ-001","status":"planned","prd_ref":"OT-P0-001","validation":[{"type":"test","phase":"unit","ref":"unit_test.go","status":"planned"}]}]}`
	const prd = "# Planner fixture\n\n- [ ] OT-P0-001\n"
	write(filepath.Join(source, "requirements", "index.json"), `{"imports":["module.json"]}`)
	write(reqPath, declarations)
	write(prdPath, prd)
	digest, err := treedigest.Compute(source)
	must(err)

	id := sharedruns.NewRunID()
	idx := sharedruns.NewIndex(artifacts)
	must(idx.Append(sharedruns.RunRecord{
		RunID: id, Scenario: filepath.Base(source), Status: sharedruns.StatusInProgress, TreeDigest: digest,
	}))
	must(idx.Finalize(id, json.RawMessage(`{"sourceStable":true,"phases":[{"name":"unit","status":"passed"}]}`),
		func(run *sharedruns.RunRecord) error {
			run.Status = sharedruns.StatusPassed
			run.CompletedAt = time.Now()
			run.Phases = []sharedruns.PhaseRecord{{Name: "unit", Status: "passed"}}
			return nil
		}))
	write(artifactpaths.LatestManifestPath(artifacts), `{"run_id":"`+id+`"}`)
	write(filepath.Join(artifactpaths.RunPhaseResultsDir(artifacts, id), "unit.json"),
		`{"phase":"unit","status":"passed","results":[{"test_file":"unit_test.go","requirement_id":"REQ-001","status":"passed"}]}`)

	svc := NewServiceWithDeps(NewOSReader(), NewOSWriter())
	svc.artifactRoot = func(string) (string, error) { return artifacts, nil }
	snap, err := svc.PublishRunSnapshot(ctx, source, id)
	must(err)
	if snap.Suite.RunID != id || len(snap.Suite.Phases) != 1 || snap.Suite.TreeDigest != digest {
		t.Fatalf("unexpected suite provenance: %+v", snap.Suite)
	}
	if snap.Summary.PassRate != 100 || snap.Summary.CompletionRate != 0 || snap.OperationalTargets[0].Status != "pending" {
		t.Fatalf("expected observed evidence with unchanged acceptance, got %+v, %+v", snap.Summary, snap.OperationalTargets)
	}

	snapshotPath := artifactpaths.RequirementsSnapshotPath(artifacts)
	data, err := os.ReadFile(snapshotPath)
	must(err)
	var saved snapshot.Snapshot
	must(json.Unmarshal(data, &saved))
	if saved.Suite.RunID != id {
		t.Fatalf("snapshot recorded suite %s, want %s", saved.Suite.RunID, id)
	}
	raw, err := os.ReadFile(reqPath)
	must(err)
	if string(raw) != declarations {
		t.Fatal("requirement declarations were modified")
	}
	raw, err = os.ReadFile(prdPath)
	must(err)
	if string(raw) != prd {
		t.Fatal("PRD was modified")
	}

	write(artifactpaths.LatestManifestPath(artifacts), `{"run_id":"newer-suite"}`)
	_, err = svc.PublishRunSnapshot(ctx, source, id)
	if err == nil || !strings.Contains(err.Error(), "is not the latest recorded suite") {
		t.Fatalf("expected newer-run rejection, got %v", err)
	}
	write(artifactpaths.LatestManifestPath(artifacts), `{"run_id":"`+id+`"}`)

	write(prdPath, prd+"Source changed after execution.\n")
	_, err = svc.PublishRunSnapshot(ctx, source, id)
	if err == nil || !strings.Contains(err.Error(), "does not match the current scenario source") {
		t.Fatalf("expected source mismatch, got %v", err)
	}
	raw, err = os.ReadFile(snapshotPath)
	must(err)
	if string(data) != string(raw) {
		t.Fatal("stale suite replaced the good snapshot")
	}
}
