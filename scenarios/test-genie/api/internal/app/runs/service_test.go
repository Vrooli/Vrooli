package runs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"test-genie/internal/execution"
	"test-genie/internal/executionevidence"
	"test-genie/internal/orchestrator"
	"test-genie/internal/orchestrator/phases"
	"test-genie/internal/orchestrator/providerreadiness"
	sharedartifacts "test-genie/internal/shared/artifacts"
	sharedruns "test-genie/internal/shared/runs"
	"test-genie/internal/testsqlite"

	"github.com/vrooli/freshness-go/treedigest"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
)

type fixedExecutionPlanner struct {
	preview *execution.ExecutionPlanPreview
}

func (p fixedExecutionPlanner) Preview(context.Context, orchestrator.SuiteExecutionRequest) (*execution.ExecutionPlanPreview, error) {
	return p.preview, nil
}

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	root := newFleetRoot(t)
	// The read-only index RPCs under test need neither the run manager nor the
	// planner.
	return NewService(root, nil, nil, nil).SetArtifactRootResolver(testArtifactRoot(root)), root
}

func testArtifactRoot(root string) func(string) (string, error) {
	return func(scenario string) (string, error) { return filepath.Join(root, scenario), nil }
}

// TestRunQueryForNonScenarioNameIsNotFoundAndCreatesNothing pins the rule that
// makes a bare name a scenario: it must carry a scenario manifest. Without this
// every well-formed word resolved to scenarios/<word>, so a run query for a
// resource, package or top-level directory name both answered as if the target
// existed and created the directory on the way.
func TestRunQueryForNonScenarioNameIsNotFoundAndCreatesNothing(t *testing.T) {
	svc, root := newTestService(t)

	for _, name := range []string{"minio", "maturity-go", "docs", "internal"} {
		_, err := svc.ListRuns(context.Background(), connect.NewRequest(&runspb.ListRunsRequest{Target: name}))
		if err == nil {
			t.Fatalf("ListRuns(%q): want error, got nil", name)
		}
		if got := connect.CodeOf(err); got != connect.CodeNotFound {
			t.Fatalf("ListRuns(%q) code = %v, want %v", name, got, connect.CodeNotFound)
		}
		if _, statErr := os.Stat(filepath.Join(root, name)); !os.IsNotExist(statErr) {
			t.Fatalf("querying %q created %s", name, filepath.Join(root, name))
		}
	}
}

// newFleetRoot returns a temporary scenarios root holding one real scenario,
// "demo". The manifest is what makes the directory a scenario: the service
// refuses a bare name whose directory carries no .vrooli/service.json, which is
// what stops a run query for a non-scenario name from creating a directory.
func newFleetRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "demo", ".vrooli")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func seedRecord(t *testing.T, root string, rec sharedruns.RunRecord) {
	seedRunRecord(t, root, rec, true)
}

func seedLegacyRecord(t *testing.T, root string, rec sharedruns.RunRecord) {
	seedRunRecord(t, root, rec, false)
}

// seedRunRecord makes ordinary fixtures canonical terminal runs. Tests that
// exercise historical degradation opt out explicitly instead of accidentally
// relying on an incomplete snapshot.
func seedRunRecord(t *testing.T, root string, rec sharedruns.RunRecord, terminalSnapshot bool) {
	t.Helper()
	if rec.TreeDigest == "" {
		rec.TreeDigest = "td:test"
	}
	index := sharedruns.NewIndex(filepath.Join(root, "demo"))
	if err := index.Append(rec); err != nil {
		t.Fatalf("seed %s: %v", rec.RunID, err)
	}
	if terminalSnapshot && (rec.Status == sharedruns.StatusPassed || rec.Status == sharedruns.StatusFailed || rec.Status == sharedruns.StatusAborted) {
		if err := index.Finalize(rec.RunID, &orchestrator.SuiteExecutionResult{GateQuality: true}, func(*sharedruns.RunRecord) error { return nil }); err != nil {
			t.Fatalf("finalize fixture %s: %v", rec.RunID, err)
		}
	}
}

func seedDescriptorSnapshot(t *testing.T, root, runID string, phases ...sharedruns.PhaseDescriptorSnapshot) {
	t.Helper()
	snapshot, err := sharedruns.NewDescriptorSnapshot(phases)
	if err != nil {
		t.Fatalf("build descriptor snapshot for %s: %v", runID, err)
	}
	scenarioDir := filepath.Join(root, "demo")
	if err := sharedruns.WriteDescriptorSnapshot(scenarioDir, runID, snapshot); err != nil {
		t.Fatalf("write descriptor snapshot for %s: %v", runID, err)
	}
	if err := sharedruns.NewIndex(scenarioDir).Update(runID, func(record *sharedruns.RunRecord) error {
		record.DescriptorSnapshotSchemaVersion = snapshot.SchemaVersion
		record.DescriptorSnapshotDigest = snapshot.Digest
		return nil
	}); err != nil {
		t.Fatalf("stamp descriptor snapshot for %s: %v", runID, err)
	}
}

func capturedPhase(phase, displayName string) sharedruns.PhaseDescriptorSnapshot {
	return sharedruns.PhaseDescriptorSnapshot{
		Phase: phase, DisplayName: displayName,
		Applicability: sharedruns.ApplicabilityDecisionSnapshot{Status: "applies", Planned: true},
	}
}

func TestListAndGetRun(t *testing.T) {
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{RunID: "r1", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed})
	seedRecord(t, root, sharedruns.RunRecord{RunID: "r2", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusFailed})

	list, err := svc.ListRuns(context.Background(), connect.NewRequest(&runspb.ListRunsRequest{Target: "demo"}))
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(list.Msg.GetRuns()) != 2 {
		t.Fatalf("expected 2 runs, got %d", len(list.Msg.GetRuns()))
	}
	if list.Msg.GetRuns()[0].GetRunId() != "r2" {
		t.Fatalf("expected newest-first (r2), got %s", list.Msg.GetRuns()[0].GetRunId())
	}

	// Status filter.
	failed, err := svc.ListRuns(context.Background(), connect.NewRequest(&runspb.ListRunsRequest{Target: "demo", Status: "failed"}))
	if err != nil {
		t.Fatalf("ListRuns(failed): %v", err)
	}
	if len(failed.Msg.GetRuns()) != 1 || failed.Msg.GetRuns()[0].GetRunId() != "r2" {
		t.Fatalf("status filter failed: %v", failed.Msg.GetRuns())
	}

	got, err := svc.GetRun(context.Background(), connect.NewRequest(&runspb.GetRunRequest{Target: "demo", RunId: "r1"}))
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if got.Msg.GetRun().GetStatus() != sharedruns.StatusPassed {
		t.Fatalf("unexpected status: %s", got.Msg.GetRun().GetStatus())
	}

	// Missing run → NotFound.
	if _, err := svc.GetRun(context.Background(), connect.NewRequest(&runspb.GetRunRequest{Target: "demo", RunId: "nope"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}
}

func TestListRunsBoundedPagesAreSnapshotPinnedAndNewestFirst(t *testing.T) {
	svc, root := newTestService(t)
	started := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	for index, id := range []string{"r1", "r2", "r3"} {
		seedRecord(t, root, sharedruns.RunRecord{
			RunID: id, Scenario: "demo", StartedAt: started.Add(time.Duration(index) * time.Minute),
			Status: sharedruns.StatusFailed,
		})
	}

	first, err := svc.ListRuns(context.Background(), connect.NewRequest(&runspb.ListRunsRequest{
		Target: "demo", Status: "failed", PageSize: 2,
	}))
	if err != nil {
		t.Fatalf("ListRuns first page: %v", err)
	}
	if got := []string{first.Msg.GetRuns()[0].GetRunId(), first.Msg.GetRuns()[1].GetRunId()}; got[0] != "r3" || got[1] != "r2" {
		t.Fatalf("first page IDs = %v, want [r3 r2]", got)
	}
	if first.Msg.GetNextCursor() != "r2" || first.Msg.GetSnapshotFingerprint() == "" {
		t.Fatalf("first page continuation = (%q, %q), want cursor r2 and fingerprint", first.Msg.GetNextCursor(), first.Msg.GetSnapshotFingerprint())
	}

	second, err := svc.ListRuns(context.Background(), connect.NewRequest(&runspb.ListRunsRequest{
		Target: "demo", Status: "failed", PageSize: 2, Cursor: first.Msg.GetNextCursor(),
		SnapshotFingerprint: first.Msg.GetSnapshotFingerprint(),
	}))
	if err != nil {
		t.Fatalf("ListRuns second page: %v", err)
	}
	if len(second.Msg.GetRuns()) != 1 || second.Msg.GetRuns()[0].GetRunId() != "r1" || second.Msg.GetNextCursor() != "" {
		t.Fatalf("second page = (%v, %q), want [r1] and no cursor", second.Msg.GetRuns(), second.Msg.GetNextCursor())
	}
}

func TestListRunsRejectsSnapshotDriftDuringPagination(t *testing.T) {
	svc, root := newTestService(t)
	started := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	for index, id := range []string{"r1", "r2"} {
		seedRecord(t, root, sharedruns.RunRecord{
			RunID: id, Scenario: "demo", StartedAt: started.Add(time.Duration(index) * time.Minute),
			Status: sharedruns.StatusFailed,
		})
	}
	first, err := svc.ListRuns(context.Background(), connect.NewRequest(&runspb.ListRunsRequest{Target: "demo", Status: "failed", PageSize: 1}))
	if err != nil {
		t.Fatalf("ListRuns first page: %v", err)
	}
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "r3", Scenario: "demo", StartedAt: started.Add(2 * time.Minute), Status: sharedruns.StatusFailed,
	})
	_, err = svc.ListRuns(context.Background(), connect.NewRequest(&runspb.ListRunsRequest{
		Target: "demo", Status: "failed", PageSize: 1,
		Cursor: first.Msg.GetNextCursor(), SnapshotFingerprint: first.Msg.GetSnapshotFingerprint(),
	}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("ListRuns after index drift code = %v, want FailedPrecondition (err %v)", connect.CodeOf(err), err)
	}
}

func TestListRunsBoundsAndValidatesPaginationArguments(t *testing.T) {
	svc, _ := newTestService(t)
	for _, req := range []*runspb.ListRunsRequest{
		{Target: "demo", PageSize: 1001},
		{Target: "demo", PageSize: 1, Limit: 1},
		{Target: "demo", Cursor: "r1"},
		{Target: "demo", PageSize: 1, Cursor: "r1", SnapshotFingerprint: "   "},
		{Target: "demo", PageSize: 1, Cursor: "missing", SnapshotFingerprint: "unused"},
	} {
		_, err := svc.ListRuns(context.Background(), connect.NewRequest(req))
		if err == nil || connect.CodeOf(err) != connect.CodeInvalidArgument && connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Errorf("ListRuns(%+v) error = %v, want argument or cursor error", req, err)
		}
	}
}

func TestListDeletedRunsRejectsWhitespaceSnapshotWithCursor(t *testing.T) {
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{RunID: "gone", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusFailed})
	if _, err := svc.DeleteRun(context.Background(), connect.NewRequest(&runspb.DeleteRunRequest{Target: "demo", RunId: "gone"})); err != nil {
		t.Fatalf("DeleteRun: %v", err)
	}
	for _, snapshot := range []string{"", "   "} {
		_, err := svc.ListDeletedRuns(context.Background(), connect.NewRequest(&runspb.ListDeletedRunsRequest{
			Target: "demo", PageSize: 1, Cursor: "gone", SnapshotFingerprint: snapshot,
		}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("ListDeletedRuns with snapshot %q code=%v err=%v, want InvalidArgument", snapshot, connect.CodeOf(err), err)
		}
	}
}

func TestListDeletedRunsIsBoundedAndSeparateFromActiveRuns(t *testing.T) {
	svc, root := newTestService(t)
	started := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	for index, id := range []string{"gone-1", "gone-2", "retained"} {
		seedRecord(t, root, sharedruns.RunRecord{RunID: id, Scenario: "demo", StartedAt: started.Add(time.Duration(index) * time.Minute), Status: sharedruns.StatusFailed})
	}
	for _, id := range []string{"gone-2", "gone-1"} {
		if _, err := svc.DeleteRun(context.Background(), connect.NewRequest(&runspb.DeleteRunRequest{Target: "demo", RunId: id})); err != nil {
			t.Fatalf("DeleteRun(%s): %v", id, err)
		}
	}
	active, err := svc.ListRuns(context.Background(), connect.NewRequest(&runspb.ListRunsRequest{Target: "demo"}))
	if err != nil || len(active.Msg.GetRuns()) != 1 || active.Msg.GetRuns()[0].GetRunId() != "retained" {
		t.Fatalf("ListRuns after deletion = %+v, err=%v; want only retained run", active, err)
	}
	first, err := svc.ListDeletedRuns(context.Background(), connect.NewRequest(&runspb.ListDeletedRunsRequest{Target: "demo", PageSize: 1}))
	if err != nil || len(first.Msg.GetDeletedRuns()) != 1 || first.Msg.GetDeletedRuns()[0].GetRunId() != "gone-1" || first.Msg.GetDeletedRuns()[0].GetReason() != "explicit" {
		t.Fatalf("ListDeletedRuns first page = %+v, err=%v", first, err)
	}
	second, err := svc.ListDeletedRuns(context.Background(), connect.NewRequest(&runspb.ListDeletedRunsRequest{
		Target: "demo", PageSize: 1, Cursor: first.Msg.GetNextCursor(), SnapshotFingerprint: first.Msg.GetSnapshotFingerprint(),
	}))
	if err != nil || len(second.Msg.GetDeletedRuns()) != 1 || second.Msg.GetDeletedRuns()[0].GetRunId() != "gone-2" || second.Msg.GetNextCursor() != "" {
		t.Fatalf("ListDeletedRuns second page = %+v, err=%v", second, err)
	}
	seedRecord(t, root, sharedruns.RunRecord{RunID: "gone-3", Scenario: "demo", StartedAt: started.Add(4 * time.Minute), Status: sharedruns.StatusFailed})
	if _, err := svc.DeleteRun(context.Background(), connect.NewRequest(&runspb.DeleteRunRequest{Target: "demo", RunId: "gone-3"})); err != nil {
		t.Fatalf("DeleteRun(gone-3): %v", err)
	}
	_, err = svc.ListDeletedRuns(context.Background(), connect.NewRequest(&runspb.ListDeletedRunsRequest{
		Target: "demo", PageSize: 1, Cursor: first.Msg.GetNextCursor(), SnapshotFingerprint: first.Msg.GetSnapshotFingerprint(),
	}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("ListDeletedRuns after snapshot drift code=%v err=%v, want FailedPrecondition", connect.CodeOf(err), err)
	}
}

func TestListDeletedRunsStatusFilterPreservesFullHistoryForOtherConsumers(t *testing.T) {
	svc, root := newTestService(t)
	now := time.Now().UTC()
	for _, record := range []sharedruns.RunRecord{
		{RunID: "policy-pass", Scenario: "demo", StartedAt: now.Add(-72 * time.Hour), Status: sharedruns.StatusPassed},
		{RunID: "policy-failed", Scenario: "demo", StartedAt: now.Add(-72 * time.Hour), Status: sharedruns.StatusFailed},
		{RunID: "explicit-pass", Scenario: "demo", StartedAt: now, Status: sharedruns.StatusPassed},
		{RunID: "explicit-failed", Scenario: "demo", StartedAt: now, Status: sharedruns.StatusFailed},
		{RunID: "explicit-aborted", Scenario: "demo", StartedAt: now, Status: sharedruns.StatusAborted},
		{RunID: "legacy-unknown", Scenario: "demo", StartedAt: now, Status: sharedruns.StatusFailed},
	} {
		seedRecord(t, root, record)
	}
	artifactRoot := filepath.Join(root, "demo")
	policyReport, err := sharedruns.NewRetentionService(artifactRoot, sharedruns.RetentionPolicy{KeepMaxAgeDays: 1}).Collect(context.Background())
	if err != nil || len(policyReport.Deleted) != 2 {
		t.Fatalf("policy Collect deleted=%v err=%v; want two expired runs", policyReport.Deleted, err)
	}
	for _, runID := range []string{"explicit-pass", "explicit-failed", "explicit-aborted"} {
		if _, err := svc.DeleteRun(context.Background(), connect.NewRequest(&runspb.DeleteRunRequest{Target: "demo", RunId: runID})); err != nil {
			t.Fatalf("DeleteRun(%s): %v", runID, err)
		}
	}
	legacyDir := filepath.Join(artifactRoot, sharedartifacts.CoverageRoot, "retention-tombstones")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy, err := json.Marshal(map[string]any{
		"runId": "legacy-unknown", "createdAt": now.Format(time.RFC3339Nano), "reason": "explicit",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "legacy-unknown.json"), legacy, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sharedruns.NewRetentionService(artifactRoot, sharedruns.DefaultRetentionPolicy()).Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile legacy pointer: %v", err)
	}

	all := make([]*runspb.DeletedRunInfo, 0)
	var cursor, snapshot string
	for page := 0; page < 4; page++ {
		response, err := svc.ListDeletedRuns(context.Background(), connect.NewRequest(&runspb.ListDeletedRunsRequest{
			Target: "demo", PageSize: 2, Cursor: cursor, SnapshotFingerprint: snapshot,
		}))
		if err != nil {
			t.Fatalf("ListDeletedRuns unfiltered page %d: %v", page, err)
		}
		all = append(all, response.Msg.GetDeletedRuns()...)
		cursor, snapshot = response.Msg.GetNextCursor(), response.Msg.GetSnapshotFingerprint()
		if cursor == "" {
			break
		}
	}
	if len(all) != 6 {
		t.Fatalf("unfiltered owner history returned %d rows, want all six: %+v", len(all), all)
	}
	allStatuses := make(map[string]string, len(all))
	for _, row := range all {
		allStatuses[row.GetRunId()] = row.GetStatus()
	}
	for runID, want := range map[string]string{
		"policy-pass": sharedruns.StatusPassed, "policy-failed": sharedruns.StatusFailed,
		"explicit-pass": sharedruns.StatusPassed, "explicit-failed": sharedruns.StatusFailed,
		"explicit-aborted": sharedruns.StatusAborted,
		"legacy-unknown":   "unknown",
	} {
		if allStatuses[runID] != want {
			t.Errorf("unfiltered status for %s = %q, want %q", runID, allStatuses[runID], want)
		}
	}

	filteredFirst, err := svc.ListDeletedRuns(context.Background(), connect.NewRequest(&runspb.ListDeletedRunsRequest{
		Target: "demo", PageSize: 2, Statuses: []string{"unknown", "failed"},
	}))
	if err != nil || len(filteredFirst.Msg.GetDeletedRuns()) != 2 || filteredFirst.Msg.GetDeletedRuns()[0].GetRunId() != "explicit-failed" || filteredFirst.Msg.GetDeletedRuns()[1].GetRunId() != "legacy-unknown" {
		t.Fatalf("filtered first page = %+v, err=%v", filteredFirst, err)
	}
	filteredSecond, err := svc.ListDeletedRuns(context.Background(), connect.NewRequest(&runspb.ListDeletedRunsRequest{
		Target: "demo", PageSize: 2, Cursor: filteredFirst.Msg.GetNextCursor(),
		SnapshotFingerprint: filteredFirst.Msg.GetSnapshotFingerprint(), Statuses: []string{"failed", "unknown"},
	}))
	if err != nil || len(filteredSecond.Msg.GetDeletedRuns()) != 1 || filteredSecond.Msg.GetDeletedRuns()[0].GetRunId() != "policy-failed" {
		t.Fatalf("filtered second page = %+v, err=%v", filteredSecond, err)
	}
	for _, page := range [][]*runspb.DeletedRunInfo{filteredFirst.Msg.GetDeletedRuns(), filteredSecond.Msg.GetDeletedRuns()} {
		for _, row := range page {
			if row.GetStatus() != sharedruns.StatusFailed && row.GetStatus() != "unknown" {
				t.Fatalf("filtered owner view included non-failure %s with status %q", row.GetRunId(), row.GetStatus())
			}
		}
	}
	if _, err := svc.ListDeletedRuns(context.Background(), connect.NewRequest(&runspb.ListDeletedRunsRequest{
		Target: "demo", PageSize: 2, Statuses: []string{"future-status"},
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid deleted-run status filter code=%v err=%v", connect.CodeOf(err), err)
	}
}

func TestListDeletedRunsUsesIndexedRetentionStore(t *testing.T) {
	svc, root := newTestService(t)
	repo := execution.NewSuiteExecutionRepository(testsqlite.Open(t))
	svc.SetRetentionStore(repo)
	runID := "sqlite-deleted-run"
	seedRecord(t, root, sharedruns.RunRecord{RunID: runID, Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusFailed})
	if _, err := svc.DeleteRun(context.Background(), connect.NewRequest(&runspb.DeleteRunRequest{Target: "demo", RunId: runID})); err != nil {
		t.Fatalf("DeleteRun through indexed owner: %v", err)
	}
	page, err := svc.ListDeletedRuns(context.Background(), connect.NewRequest(&runspb.ListDeletedRunsRequest{Target: "demo", PageSize: 1, Statuses: []string{"failed"}}))
	if err != nil || len(page.Msg.GetDeletedRuns()) != 1 || page.Msg.GetDeletedRuns()[0].GetRunId() != runID || page.Msg.GetDeletedRuns()[0].GetStatus() != "failed" || page.Msg.GetSnapshotFingerprint() == "" {
		t.Fatalf("ListDeletedRuns from indexed owner = %+v, err=%v", page, err)
	}
}

func TestPinUnpinAndForceDelete(t *testing.T) {
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{RunID: "r1", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed})

	pinned, err := svc.PinRun(context.Background(), connect.NewRequest(&runspb.PinRunRequest{Target: "demo", RunId: "r1", PinnedBy: "gct:baseline:x", Reason: "baseline"}))
	if err != nil {
		t.Fatalf("PinRun: %v", err)
	}
	if len(pinned.Msg.GetRun().GetPins()) != 1 {
		t.Fatalf("expected 1 pin, got %v", pinned.Msg.GetRun().GetPins())
	}

	// Deleting a pinned run without force → FailedPrecondition.
	if _, err := svc.DeleteRun(context.Background(), connect.NewRequest(&runspb.DeleteRunRequest{Target: "demo", RunId: "r1"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("expected FailedPrecondition for pinned delete, got %v", err)
	}

	if _, err := svc.UnpinRun(context.Background(), connect.NewRequest(&runspb.UnpinRunRequest{Target: "demo", RunId: "r1", PinnedBy: "gct:baseline:x"})); err != nil {
		t.Fatalf("UnpinRun: %v", err)
	}

	del, err := svc.DeleteRun(context.Background(), connect.NewRequest(&runspb.DeleteRunRequest{Target: "demo", RunId: "r1"}))
	if err != nil {
		t.Fatalf("DeleteRun: %v", err)
	}
	if !del.Msg.GetDeleted() {
		t.Fatal("expected deleted=true")
	}
}

func mustCompareRuns(t *testing.T, svc *Service, request *runspb.CompareRunsRequest) *connect.Response[runspb.CompareRunsResponse] {
	t.Helper()
	response, err := svc.CompareRuns(context.Background(), connect.NewRequest(request))
	if err != nil {
		t.Fatalf("CompareRuns: %v", err)
	}
	return response
}

func mustFinalizeComparisonResult(t *testing.T, index *sharedruns.Index, runID string, result *orchestrator.SuiteExecutionResult) {
	t.Helper()
	if err := index.Finalize(runID, result, func(*sharedruns.RunRecord) error { return nil }); err != nil {
		t.Fatalf("finalize comparison fixture %s: %v", runID, err)
	}
}

func TestCompareRunsClassification(t *testing.T) {
	svc, root := newTestService(t)
	// Baseline: workflows + tests + structure all pass.
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "base", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{
			{Name: "playbooks", Status: "passed"},
			{Name: "unit", Status: "failed"}, // preexisting failure
			{Name: "structure", Status: "passed"},
		},
	})
	seedDescriptorSnapshot(t, root, "base",
		capturedPhase("playbooks", "Workflows"), capturedPhase("unit", "Unit"), capturedPhase("structure", "Structure"),
	)
	// Current: workflows regressed, a new phase fails, unit still fails, structure clean.
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "cur", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusFailed,
		Phases: []sharedruns.PhaseRecord{
			{Name: "playbooks", Status: "failed"},   // regression (passed → failed)
			{Name: "unit", Status: "failed"},        // preexisting
			{Name: "structure", Status: "passed"},   // clean
			{Name: "integration", Status: "failed"}, // new failure (absent in base)
		},
	})
	seedDescriptorSnapshot(t, root, "cur",
		capturedPhase("playbooks", "Workflow Evidence"), capturedPhase("unit", "Unit"),
		capturedPhase("structure", "Structure"), capturedPhase("integration", "Integration"),
	)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	got := map[string]string{}
	for _, p := range resp.Msg.GetPhases() {
		got[p.GetPhase()] = p.GetVerdict()
	}
	if got["playbooks"] != verdictRegression {
		t.Errorf("playbooks: want regression, got %s", got["playbooks"])
	}
	if got["unit"] != verdictPreexisting {
		t.Errorf("unit: want preexisting, got %s", got["unit"])
	}
	if got["structure"] != verdictClean {
		t.Errorf("structure: want clean, got %s", got["structure"])
	}
	if got["integration"] != verdictNewFailure {
		t.Errorf("integration: want new-failure, got %s", got["integration"])
	}
	var integration *runspb.PhaseDiff
	for _, phase := range resp.Msg.GetPhases() {
		if phase.GetPhase() == "integration" {
			integration = phase
		}
	}
	if integration == nil || len(integration.GetReasons()) != 1 || integration.GetReasons()[0].GetCode() != runspb.PhaseComparisonReasonCode_PHASE_COMPARISON_REASON_CODE_NEW_PHASE {
		t.Fatalf("integration comparison reason = %+v", integration)
	}
	if gotDisplay := resp.Msg.GetPhases()[0].GetDescriptorB().GetDisplayName(); gotDisplay != "Workflow Evidence" {
		t.Fatalf("captured current display name = %q", gotDisplay)
	}
	// Overall verdict is the worst (regression).
	if resp.Msg.GetVerdict() != verdictRegression {
		t.Errorf("overall verdict: want regression, got %s", resp.Msg.GetVerdict())
	}

	// Phase filter restricts output.
	filtered := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur", Phase: "structure"})
	if len(filtered.Msg.GetPhases()) != 1 || filtered.Msg.GetPhases()[0].GetPhase() != "structure" {
		t.Fatalf("phase filter failed: %v", filtered.Msg.GetPhases())
	}
}

func TestCompareRunsDifferentGitSHAsRemainBehaviorallyComparable(t *testing.T) { // [REQ:TESTGENIE-DESCRIPTOR-SNAPSHOT-P0]
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "base-sha", Scenario: "demo", GitSha: "1111111", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{{Name: "unit", Status: "passed"}},
	})
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "current-sha", Scenario: "demo", GitSha: "2222222", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{{Name: "unit", Status: "passed"}},
	})
	seedDescriptorSnapshot(t, root, "base-sha", capturedPhase("unit", "Unit"))
	seedDescriptorSnapshot(t, root, "current-sha", capturedPhase("unit", "Unit"))

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base-sha", RunIdB: "current-sha"})
	if resp.Msg.GetVerdict() != verdictClean || len(resp.Msg.GetPhases()) != 1 || resp.Msg.GetPhases()[0].GetVerdict() != verdictClean {
		t.Fatalf("different SHA comparison = %+v", resp.Msg)
	}
}

func TestCompareRunsStablePreflightFailureIsPreexisting(t *testing.T) {
	svc, root := newTestService(t)
	baseResult := &orchestrator.SuiteExecutionResult{
		ScenarioName: "demo", Success: false, Verdict: "FAIL",
		FailureReason:     "start target scenario demo: exit status 1\n  Error: scenario \"demo\" failed health checks\n",
		SourceFingerprint: "src:demo", SourceScope: "scenario:demo", SourceStable: true,
		ConfigurationFingerprint: "cfg:demo", PhaseSetDigest: "phases:demo", DescriptorSnapshotDigest: "desc:demo",
		GateQuality: false,
	}
	currentResult := *baseResult
	currentResult.FailureReason = "start target scenario demo: exit status 1\ntime=2026-01-01T00:00:00Z\n  Error: scenario \"demo\" failed health checks\n"

	seedRecord(t, root, sharedruns.RunRecord{RunID: "base", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusFailed})
	seedRecord(t, root, sharedruns.RunRecord{RunID: "cur", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusFailed})
	mustFinalizeComparisonResult(t, sharedruns.NewIndex(filepath.Join(root, "demo")), "base", baseResult)
	mustFinalizeComparisonResult(t, sharedruns.NewIndex(filepath.Join(root, "demo")), "cur", &currentResult)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	if resp.Msg.GetVerdict() != verdictPreexisting || resp.Msg.GetBehavior() != "preexisting" || resp.Msg.GetCoverage() != "measured" {
		t.Fatalf("stable preflight comparison = %+v", resp.Msg)
	}
	hasDiagnostic := false
	for _, diagnostic := range resp.Msg.GetDiagnostics() {
		if diagnostic.GetCode() == "stable_preflight_failure" {
			hasDiagnostic = true
			break
		}
	}
	if len(resp.Msg.GetPhases()) != 0 || !hasDiagnostic {
		t.Fatalf("stable preflight evidence = %+v", resp.Msg)
	}
}

func TestCompareRunsChangedPreflightFailureRemainsNotComparable(t *testing.T) {
	svc, root := newTestService(t)
	baseResult := &orchestrator.SuiteExecutionResult{
		ScenarioName: "demo", Success: false, Verdict: "FAIL", FailureReason: "  Error: scenario \"demo\" failed health checks\n",
		SourceFingerprint: "src:demo", SourceScope: "scenario:demo", SourceStable: true,
		ConfigurationFingerprint: "cfg:demo", PhaseSetDigest: "phases:demo", DescriptorSnapshotDigest: "desc:demo",
	}
	currentResult := *baseResult
	currentResult.FailureReason = "  Error: scenario \"demo\" phase \"setup\" step \"build\" failed with exit code 1\n"
	seedRecord(t, root, sharedruns.RunRecord{RunID: "base", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusFailed})
	seedRecord(t, root, sharedruns.RunRecord{RunID: "cur", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusFailed})
	mustFinalizeComparisonResult(t, sharedruns.NewIndex(filepath.Join(root, "demo")), "base", baseResult)
	mustFinalizeComparisonResult(t, sharedruns.NewIndex(filepath.Join(root, "demo")), "cur", &currentResult)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	if resp.Msg.GetVerdict() != verdictNotComparable {
		t.Fatalf("changed preflight comparison = %+v", resp.Msg)
	}
}

func TestCompareRunsUsesCapturedCatalogEvolutionAndTypedReasons(t *testing.T) { // [REQ:TESTGENIE-DESCRIPTOR-SNAPSHOT-P0]
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "old", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{
			{Name: "stable", Status: "passed"},
			{Name: "retired", Status: "passed"},
			{Name: "conditional", Status: "passed"},
			{Name: "runtime", Status: "passed"},
		},
	})
	oldStable := capturedPhase("stable", "Original Label")
	oldStable.Provider = "old-provider"
	seedDescriptorSnapshot(t, root, "old",
		oldStable, capturedPhase("retired", "Retired Phase"), capturedPhase("conditional", "Conditional"), capturedPhase("runtime", "Runtime"),
	)

	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "new", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{
			{Name: "new-phase", Status: "passed"},
			{Name: "stable", Status: "passed"},
			{Name: "runtime", Status: "provider_unavailable"},
		},
	})
	newStable := capturedPhase("stable", "Renamed Label")
	newStable.Provider = "new-provider"
	inapplicable := capturedPhase("conditional", "Conditional")
	inapplicable.Applicability = sharedruns.ApplicabilityDecisionSnapshot{Status: "not_applicable", Planned: false}
	seedDescriptorSnapshot(t, root, "new",
		capturedPhase("new-phase", "New Phase"), newStable, inapplicable, capturedPhase("runtime", "Runtime"),
	)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "old", RunIdB: "new"})
	if got := resp.Msg.GetPhases()[0].GetPhase(); got != "new-phase" {
		t.Fatalf("comparison order starts with %q, want current captured order", got)
	}
	byPhase := map[string]*runspb.PhaseDiff{}
	for _, diff := range resp.Msg.GetPhases() {
		byPhase[diff.GetPhase()] = diff
	}
	if got := byPhase["stable"].GetDescriptorA().GetDisplayName(); got != "Original Label" {
		t.Fatalf("baseline historical label = %q", got)
	}
	if diff := byPhase["stable"]; diff.GetDescriptorB().GetDisplayName() != "Renamed Label" || diff.GetDescriptorB().GetProvider() != "new-provider" {
		t.Fatalf("current historical descriptor = %+v", diff.GetDescriptorB())
	}
	assertComparisonReason(t, byPhase["new-phase"], runspb.PhaseComparisonReasonCode_PHASE_COMPARISON_REASON_CODE_NEW_PHASE)
	assertComparisonReason(t, byPhase["retired"], runspb.PhaseComparisonReasonCode_PHASE_COMPARISON_REASON_CODE_RETIRED_PHASE)
	assertComparisonReason(t, byPhase["conditional"], runspb.PhaseComparisonReasonCode_PHASE_COMPARISON_REASON_CODE_INAPPLICABLE)
	assertComparisonReason(t, byPhase["runtime"], runspb.PhaseComparisonReasonCode_PHASE_COMPARISON_REASON_CODE_PROVIDER_UNAVAILABLE)
}

func TestLegacyIndexComparisonPreservesHistoricalAnchorBehavior(t *testing.T) {
	a := runProjection{descriptorErr: sharedruns.ErrDescriptorSnapshotNotFound, record: sharedruns.RunRecord{
		TreeDigest: "tree:before", PhaseSetDigest: "phase-set:same",
		Phases: []sharedruns.PhaseRecord{{Name: "unit", Status: "failed"}},
	}}
	b := runProjection{descriptorErr: sharedruns.ErrDescriptorSnapshotNotFound, record: sharedruns.RunRecord{
		TreeDigest: "tree:after", PhaseSetDigest: "phase-set:same",
		Phases: []sharedruns.PhaseRecord{{Name: "unit", Status: "failed"}},
	}}
	if !legacyIndexComparable(a, b) {
		t.Fatal("matching compact indexes should support a legacy anchor comparison")
	}
	if got := comparisonProvenance(a, b); got != "legacy-index" {
		t.Fatalf("provenance = %q, want legacy-index", got)
	}
	if got := legacyVerdict(&runspb.CompareRunsResponse{
		Behavior: "preexisting", Coverage: "measured", Compatibility: "compatible", Provenance: "legacy-index",
	}); got != verdictPreexisting {
		t.Fatalf("legacy verdict = %q, want %q", got, verdictPreexisting)
	}
}

func inapplicablePhase(phase, displayName string) sharedruns.PhaseDescriptorSnapshot {
	descriptor := capturedPhase(phase, displayName)
	descriptor.Applicability = sharedruns.ApplicabilityDecisionSnapshot{Status: "not_applicable", Planned: false}
	return descriptor
}

// A conditional phase that is not applicable in BOTH runs is a matched state
// with no regression signal: it stays visible in the phase table (with
// Symmetric inapplicability is an honest coverage gap, not a hidden clean
// result. Comparable phases still retain their independent behavior outcome.
func TestCompareRunsSymmetricInapplicableIsExplicitlyUnmeasured(t *testing.T) {
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "base", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusFailed,
		Phases: []sharedruns.PhaseRecord{
			{Name: "unit", Status: "failed"}, // preexisting failure
			{Name: "structure", Status: "passed"},
		},
	})
	seedDescriptorSnapshot(t, root, "base",
		capturedPhase("unit", "Unit"), capturedPhase("structure", "Structure"), inapplicablePhase("ai-conformance", "AI Conformance"),
	)
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "cur", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusFailed,
		Phases: []sharedruns.PhaseRecord{
			{Name: "unit", Status: "failed"},
			{Name: "structure", Status: "passed"},
		},
	})
	seedDescriptorSnapshot(t, root, "cur",
		capturedPhase("unit", "Unit"), capturedPhase("structure", "Structure"), inapplicablePhase("ai-conformance", "AI Conformance"),
	)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	byPhase := map[string]*runspb.PhaseDiff{}
	for _, diff := range resp.Msg.GetPhases() {
		byPhase[diff.GetPhase()] = diff
	}
	// The inapplicable phase remains visible with its reason and explicit
	// unmeasured coverage; it is never silently promoted to clean.
	assertComparisonReason(t, byPhase["ai-conformance"], runspb.PhaseComparisonReasonCode_PHASE_COMPARISON_REASON_CODE_INAPPLICABLE)
	if got := byPhase["ai-conformance"].GetCoverage(); got != "unmeasured" {
		t.Errorf("ai-conformance coverage: want unmeasured, got %s", got)
	}
	if got := resp.Msg.GetBehavior(); got != "preexisting" {
		t.Errorf("overall behavior: want preexisting, got %s", got)
	}
	if got := resp.Msg.GetVerdict(); got != verdictPreexisting {
		t.Errorf("legacy verdict: want %s, got %s", verdictPreexisting, got)
	}
}

func TestCompareRunsSymmetricBestEffortProviderUnavailableIsNeutralCoverageGap(t *testing.T) {
	svc, root := newTestService(t)
	for _, runID := range []string{"base", "cur"} {
		seedRecord(t, root, sharedruns.RunRecord{RunID: runID, Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed, Phases: []sharedruns.PhaseRecord{{Name: "architecture", Status: "provider_unavailable"}}})
		descriptor := capturedPhase("architecture", "Architecture")
		descriptor.ComparisonFingerprint = "architecture:v1"
		descriptor.Policy.Unavailable = "skip_without_failing"
		seedDescriptorSnapshot(t, root, runID, descriptor)
	}
	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	// Fixture records intentionally lack execution provenance, so their legacy
	// aggregate verdict remains not-comparable; the policy under test is that
	// this phase no longer degrades measured coverage.
	if got := resp.Msg.GetCoverage(); got != "measured" {
		t.Fatalf("aggregate coverage: want measured, got %s", got)
	}
	if got := resp.Msg.GetPhases()[0].GetCoverage(); got != "unmeasured" {
		t.Fatalf("phase coverage: want unmeasured, got %s", got)
	}
	assertComparisonReason(t, resp.Msg.GetPhases()[0], runspb.PhaseComparisonReasonCode_PHASE_COMPARISON_REASON_CODE_PROVIDER_UNAVAILABLE)
}

func TestCompareRunsSymmetricSkippedProviderGapIgnoresLifecycleNoise(t *testing.T) {
	svc, root := newTestService(t)
	for _, runID := range []string{"base", "cur"} {
		seedRunRecord(t, root, sharedruns.RunRecord{
			RunID: runID, Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
			Phases: []sharedruns.PhaseRecord{{Name: "templates", Status: "skipped"}},
		}, false)
		descriptor := capturedPhase("templates", "Templates")
		descriptor.ComparisonFingerprint = "templates:v1"
		seedDescriptorSnapshot(t, root, runID, descriptor)
	}

	baseResult := &orchestrator.SuiteExecutionResult{
		SourceFingerprint: "src:base", SourceScope: "scenario:demo", SourceStable: true,
		ConfigurationFingerprint: "cfg:shared",
		Phases:                   []orchestrator.PhaseExecutionResult{{Name: "templates", Status: "skipped"}},
		ProviderReadiness: []providerreadiness.Outcome{{
			Phase: "templates", ProviderScenario: "template-manager",
			Status: providerreadiness.OutcomeSkippedBestEffort, BestEffort: true,
			Message: "time=2026-08-06T17:30:12Z\nError: scenario \"template-manager\" phase \"setup\" step \"build-api\" failed with exit code 1 (log: /tmp/base.log)",
		}},
	}
	currentResult := *baseResult
	currentResult.SourceFingerprint = "src:current"
	currentResult.ConfigurationFingerprint = "cfg:changed-by-unrelated-phase"
	currentResult.ProviderReadiness = []providerreadiness.Outcome{{
		Phase: "templates", ProviderScenario: "template-manager",
		Status: providerreadiness.OutcomeSkippedBestEffort, BestEffort: true,
		Message: "time=2026-08-06T17:31:44Z\npid: 12345\nError: scenario \"template-manager\" phase \"setup\" step \"build-api\" failed with exit code 1 (log: /tmp/current.log)",
	}}
	index := sharedruns.NewIndex(filepath.Join(root, "demo"))
	mustFinalizeComparisonResult(t, index, "base", baseResult)
	mustFinalizeComparisonResult(t, index, "cur", &currentResult)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	if got := resp.Msg.GetVerdict(); got != verdictClean {
		t.Fatalf("overall verdict: want %s, got %s", verdictClean, got)
	}
	if got := resp.Msg.GetCoverage(); got != "measured" {
		t.Fatalf("aggregate coverage: want measured, got %s", got)
	}
	phase := resp.Msg.GetPhases()[0]
	if phase.GetCoverage() != "measured" || phase.GetBehavior() != "preexisting" || !hasComparisonDiagnostic(phase, "provider_gap_preexisting") {
		t.Fatalf("symmetric skipped provider gap comparison = %+v", phase)
	}
}

func TestCompareRunsAdvisoryProviderGapWithChangedSourceIsNeutral(t *testing.T) {
	svc, root := newTestService(t)
	baseDescriptor := capturedPhase("templates", "Templates")
	baseDescriptor.ComparisonFingerprint = "templates:v1"
	baseDescriptor.Policy.ResultGating = "advisory"
	baseDescriptor.Policy.Unavailable = "advisory"
	currentDescriptor := baseDescriptor

	seedRunRecord(t, root, sharedruns.RunRecord{
		RunID: "base", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{{Name: "templates", Status: "passed"}},
	}, false)
	seedDescriptorSnapshot(t, root, "base", baseDescriptor)
	seedRunRecord(t, root, sharedruns.RunRecord{
		RunID: "cur", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{{Name: "templates", Status: "skipped"}},
	}, false)
	seedDescriptorSnapshot(t, root, "cur", currentDescriptor)

	baseResult := &orchestrator.SuiteExecutionResult{
		SourceFingerprint: "src:base", SourceScope: "scenario:demo", SourceStable: true,
		ConfigurationFingerprint: "cfg:shared",
		Phases:                   []orchestrator.PhaseExecutionResult{{Name: "templates", Status: "passed"}},
	}
	currentResult := &orchestrator.SuiteExecutionResult{
		SourceFingerprint: "src:current", SourceScope: "scenario:demo", SourceStable: true,
		ConfigurationFingerprint: "cfg:shared",
		Phases:                   []orchestrator.PhaseExecutionResult{{Name: "templates", Status: "skipped"}},
		ProviderReadiness: []providerreadiness.Outcome{{
			Phase: "templates", ProviderScenario: "template-manager",
			Status: providerreadiness.OutcomeSkippedBestEffort, BestEffort: true,
		}},
	}
	index := sharedruns.NewIndex(filepath.Join(root, "demo"))
	mustFinalizeComparisonResult(t, index, "base", baseResult)
	mustFinalizeComparisonResult(t, index, "cur", currentResult)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	if got := resp.Msg.GetVerdict(); got != verdictClean {
		t.Fatalf("overall verdict: want %s, got %s", verdictClean, got)
	}
	if got := resp.Msg.GetCoverage(); got != "measured" {
		t.Fatalf("aggregate coverage: want measured, got %s", got)
	}
	phase := resp.Msg.GetPhases()[0]
	if phase.GetCoverage() != "measured" || phase.GetBehavior() != "preexisting" || !hasComparisonDiagnostic(phase, "provider_gap_preexisting") {
		t.Fatalf("advisory provider gap comparison = %+v", phase)
	}
}

func TestCompareRunsResolvedBestEffortProviderOutageIsCurrentOnlyEvidence(t *testing.T) {
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{RunID: "base", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed, Phases: []sharedruns.PhaseRecord{{Name: "architecture", Status: "provider_unavailable"}}})
	seedRecord(t, root, sharedruns.RunRecord{RunID: "cur", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed, Phases: []sharedruns.PhaseRecord{{Name: "architecture", Status: "passed"}}})
	for _, runID := range []string{"base", "cur"} {
		descriptor := capturedPhase("architecture", "Architecture")
		descriptor.ComparisonFingerprint = "architecture:v1"
		descriptor.Policy.Unavailable = "skip_without_failing"
		seedDescriptorSnapshot(t, root, runID, descriptor)
	}
	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	if got := resp.Msg.GetCoverage(); got != "measured" {
		t.Fatalf("aggregate coverage: want measured, got %s", got)
	}
	if got := resp.Msg.GetPhases()[0].GetCoverage(); got != "current-only" {
		t.Fatalf("coverage: want current-only, got %s", got)
	}
	if !hasComparisonDiagnostic(resp.Msg.GetPhases()[0], "provider_recovered") {
		t.Fatalf("resolved outage diagnostic missing: %#v", resp.Msg.GetPhases()[0].GetDiagnostics())
	}
}

func TestCompareRunsResolvedAdvisorySkippedProviderGapIsCurrentOnlyEvidence(t *testing.T) {
	svc, root := newTestService(t)
	baseDescriptor := capturedPhase("templates", "Templates")
	baseDescriptor.ComparisonFingerprint = "templates:v1"
	baseDescriptor.Policy.ResultGating = "advisory"
	baseDescriptor.Policy.Unavailable = "advisory"
	currentDescriptor := baseDescriptor
	for _, runID := range []string{"base", "cur"} {
		status := "skipped"
		if runID == "cur" {
			status = "passed"
		}
		seedRunRecord(t, root, sharedruns.RunRecord{
			RunID: runID, Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
			Phases: []sharedruns.PhaseRecord{{Name: "templates", Status: status}},
		}, false)
	}
	seedDescriptorSnapshot(t, root, "base", baseDescriptor)
	seedDescriptorSnapshot(t, root, "cur", currentDescriptor)

	baseResult := &orchestrator.SuiteExecutionResult{
		SourceFingerprint: "src:base", SourceScope: "scenario:demo", SourceStable: true,
		ConfigurationFingerprint: "cfg:base",
		Phases:                   []orchestrator.PhaseExecutionResult{{Name: "templates", Status: "skipped"}},
		ProviderReadiness: []providerreadiness.Outcome{{
			Phase: "templates", ProviderScenario: "template-manager",
			Status: providerreadiness.OutcomeSkippedBestEffort, BestEffort: true,
		}},
	}
	currentResult := &orchestrator.SuiteExecutionResult{
		SourceFingerprint: "src:current", SourceScope: "scenario:demo", SourceStable: true,
		ConfigurationFingerprint: "cfg:current",
		Phases:                   []orchestrator.PhaseExecutionResult{{Name: "templates", Status: "passed"}},
	}
	index := sharedruns.NewIndex(filepath.Join(root, "demo"))
	mustFinalizeComparisonResult(t, index, "base", baseResult)
	mustFinalizeComparisonResult(t, index, "cur", currentResult)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	if got := resp.Msg.GetVerdict(); got != verdictClean {
		t.Fatalf("overall verdict: want %s, got %s", verdictClean, got)
	}
	if got := resp.Msg.GetCoverage(); got != "measured" {
		t.Fatalf("aggregate coverage: want measured, got %s", got)
	}
	phase := resp.Msg.GetPhases()[0]
	if phase.GetCoverage() != "current-only" || !hasComparisonDiagnostic(phase, "provider_recovered") {
		t.Fatalf("resolved advisory provider gap comparison = %+v", phase)
	}
}

func TestCompareRunsAdditivePassingPhaseDoesNotPoisonAggregate(t *testing.T) {
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "base", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{{Name: "unit", Status: "passed"}},
	})
	seedDescriptorSnapshot(t, root, "base", capturedPhase("unit", "Unit"))
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "cur", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{
			{Name: "unit", Status: "passed"},
			{Name: "monetization-conformance", Status: "passed"},
		},
	})
	additive := capturedPhase("monetization-conformance", "Monetization Conformance")
	additive.ComparisonMode = "additive"
	seedDescriptorSnapshot(t, root, "cur", capturedPhase("unit", "Unit"), additive)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	if got := resp.Msg.GetVerdict(); got != verdictClean {
		t.Fatalf("overall verdict: want %s, got %s", verdictClean, got)
	}
	if got := resp.Msg.GetCoverage(); got != "measured" {
		t.Fatalf("aggregate coverage: want measured, got %s", got)
	}
	var phase *runspb.PhaseDiff
	for _, candidate := range resp.Msg.GetPhases() {
		if candidate.GetPhase() == "monetization-conformance" {
			phase = candidate
			break
		}
	}
	if phase == nil || phase.GetVerdict() != verdictClean || phase.GetBehavior() != "clean" || phase.GetCoverage() != "current-only" || phase.GetCompatibility() != "additive" || !hasComparisonDiagnostic(phase, "additive_phase") {
		t.Fatalf("additive phase comparison = %+v", phase)
	}
}

func TestCompareRunsAdditiveFailingPhaseIsNewFailure(t *testing.T) {
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "base", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{{Name: "unit", Status: "passed"}},
	})
	seedDescriptorSnapshot(t, root, "base", capturedPhase("unit", "Unit"))
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "cur", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusFailed,
		Phases: []sharedruns.PhaseRecord{
			{Name: "unit", Status: "passed"},
			{Name: "monetization-conformance", Status: "failed"},
		},
	})
	additive := capturedPhase("monetization-conformance", "Monetization Conformance")
	additive.ComparisonMode = "additive"
	seedDescriptorSnapshot(t, root, "cur", capturedPhase("unit", "Unit"), additive)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	if got := resp.Msg.GetVerdict(); got != verdictNewFailure {
		t.Fatalf("overall verdict: want %s, got %s", verdictNewFailure, got)
	}
	for _, phase := range resp.Msg.GetPhases() {
		if phase.GetPhase() == "monetization-conformance" && phase.GetVerdict() != verdictNewFailure {
			t.Fatalf("additive failure comparison = %+v", phase)
		}
	}
}

func hasComparisonDiagnostic(diff *runspb.PhaseDiff, code string) bool {
	for _, diagnostic := range diff.GetDiagnostics() {
		if diagnostic.GetCode() == code {
			return true
		}
	}
	return false
}

func TestCompareRunsSameKeyContractChangeRequiresExplicitCompatibility(t *testing.T) {
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{RunID: "base", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed, Phases: []sharedruns.PhaseRecord{{Name: "unit", Status: "passed"}}})
	base := capturedPhase("unit", "Unit")
	base.Provider = "unit-health-v1"
	seedDescriptorSnapshot(t, root, "base", base)
	seedRecord(t, root, sharedruns.RunRecord{RunID: "cur", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusFailed, Phases: []sharedruns.PhaseRecord{{Name: "unit", Status: "failed"}}})
	changed := capturedPhase("unit", "Unit")
	changed.Provider = "unit-health-v2"
	seedDescriptorSnapshot(t, root, "cur", changed)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	phase := resp.Msg.GetPhases()[0]
	if phase.GetCompatibility() != "changed-unreviewed" || phase.GetBehavior() != "unknown" || phase.GetVerdict() != verdictNotComparable {
		t.Fatalf("unreviewed contract change = %+v", phase)
	}

	changed.ComparisonMode = "compatible"
	seedDescriptorSnapshot(t, root, "cur", changed)
	resp = mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	phase = resp.Msg.GetPhases()[0]
	if phase.GetCompatibility() != "compatible" || phase.GetBehavior() != "regression" || phase.GetVerdict() != verdictRegression {
		t.Fatalf("compatible contract change = %+v", phase)
	}
}

func TestCompareRunsUnknownPhaseStatusCannotLookClean(t *testing.T) {
	svc, root := newTestService(t)
	for _, runID := range []string{"base", "cur"} {
		seedRecord(t, root, sharedruns.RunRecord{RunID: runID, Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed, Phases: []sharedruns.PhaseRecord{{Name: "unit", Status: "future_terminal_state"}}})
		seedDescriptorSnapshot(t, root, runID, capturedPhase("unit", "Unit"))
	}
	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	phase := resp.Msg.GetPhases()[0]
	if phase.GetBehavior() != "unknown" || phase.GetVerdict() != verdictNotComparable {
		t.Fatalf("unknown terminal status = %+v", phase)
	}
}

func TestComparisonProvenanceRequiresGateQualityTerminalEvidence(t *testing.T) {
	verified := runProjection{record: sharedruns.RunRecord{TreeDigest: "td:verified"}, result: &orchestrator.SuiteExecutionResult{GateQuality: true}}
	if got := comparisonProvenance(verified, verified); got != "strict" {
		t.Fatalf("gate-quality provenance = %q", got)
	}
	volatile := verified
	volatile.result = &orchestrator.SuiteExecutionResult{}
	if got := comparisonProvenance(verified, volatile); got != "volatile" {
		t.Fatalf("exploratory provenance = %q", got)
	}
	if got := comparisonProvenance(verified, runProjection{record: sharedruns.RunRecord{TreeDigest: "td:legacy"}}); got != "legacy" {
		t.Fatalf("snapshotless provenance = %q", got)
	}
}

// Asymmetric applicability (applicable in one run, not applicable in the
// other) means the tested surface changed between the runs, so it still
// forces the run-level verdict to not-comparable.
func TestCompareRunsAsymmetricInapplicableStillNotComparable(t *testing.T) {
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "base", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{
			{Name: "structure", Status: "passed"},
			{Name: "conditional", Status: "passed"},
		},
	})
	seedDescriptorSnapshot(t, root, "base",
		capturedPhase("structure", "Structure"), capturedPhase("conditional", "Conditional"),
	)
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "cur", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{
			{Name: "structure", Status: "passed"},
		},
	})
	seedDescriptorSnapshot(t, root, "cur",
		capturedPhase("structure", "Structure"), inapplicablePhase("conditional", "Conditional"),
	)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	if got := resp.Msg.GetVerdict(); got != verdictNotComparable {
		t.Errorf("overall verdict: want %s, got %s", verdictNotComparable, got)
	}
}

// A newly catalogued phase that is explicitly not applicable and consequently
// has no phase result did not exercise a surface on either side. It remains
// visible as an unmeasured catalog change, but must not make otherwise measured
// behavior incomparable.
func TestCompareRunsNewInapplicablePhaseWithoutResultIsNeutral(t *testing.T) {
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "base", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{{Name: "structure", Status: "passed"}},
	})
	seedDescriptorSnapshot(t, root, "base", capturedPhase("structure", "Structure"))
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "cur", Scenario: "demo", StartedAt: time.Now().UTC().Add(time.Minute), Status: sharedruns.StatusPassed,
		Phases: []sharedruns.PhaseRecord{{Name: "structure", Status: "passed"}},
	})
	seedDescriptorSnapshot(t, root, "cur",
		capturedPhase("structure", "Structure"), inapplicablePhase("new-conditional", "New Conditional"),
	)

	resp := mustCompareRuns(t, svc, &runspb.CompareRunsRequest{Target: "demo", RunIdA: "base", RunIdB: "cur"})
	byPhase := map[string]*runspb.PhaseDiff{}
	for _, diff := range resp.Msg.GetPhases() {
		byPhase[diff.GetPhase()] = diff
	}
	assertComparisonReason(t, byPhase["new-conditional"], runspb.PhaseComparisonReasonCode_PHASE_COMPARISON_REASON_CODE_NEW_PHASE)
	assertComparisonReason(t, byPhase["new-conditional"], runspb.PhaseComparisonReasonCode_PHASE_COMPARISON_REASON_CODE_INAPPLICABLE)
	if got := byPhase["new-conditional"].GetCoverage(); got != "unmeasured" {
		t.Fatalf("new conditional coverage: want unmeasured, got %s", got)
	}
	if got := resp.Msg.GetCoverage(); got != "measured" {
		t.Errorf("aggregate coverage: want measured, got %s", got)
	}
	if got := resp.Msg.GetVerdict(); got != verdictClean {
		t.Errorf("overall verdict: want %s, got %s", verdictClean, got)
	}
}

func assertComparisonReason(t *testing.T, diff *runspb.PhaseDiff, code runspb.PhaseComparisonReasonCode) {
	t.Helper()
	if diff == nil {
		t.Fatalf("missing phase diff for reason %s", code)
	}
	for _, reason := range diff.GetReasons() {
		if reason.GetCode() == code {
			return
		}
	}
	t.Fatalf("phase %s reasons = %+v, want %s", diff.GetPhase(), diff.GetReasons(), code)
}

func TestGetPhaseArtifact(t *testing.T) {
	svc, root := newTestService(t)
	scenarioDir := filepath.Join(root, "demo")
	seedRecord(t, root, sharedruns.RunRecord{RunID: "r1", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed})

	phaseDir := sharedartifacts.RunPhaseResultsDir(scenarioDir, "r1")
	if err := os.MkdirAll(phaseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(phaseDir, "unit.json"), []byte(`{"phase":"unit","status":"passed"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	resp, err := svc.GetPhaseArtifact(context.Background(), connect.NewRequest(&runspb.GetPhaseArtifactRequest{Target: "demo", RunId: "r1", Phase: "unit"}))
	if err != nil {
		t.Fatalf("GetPhaseArtifact: %v", err)
	}
	if resp.Msg.GetContentType() != "application/json" {
		t.Errorf("unexpected content type: %s", resp.Msg.GetContentType())
	}
	if resp.Msg.GetContent() == "" {
		t.Error("expected non-empty content")
	}

	// Missing artifact → NotFound.
	if _, err := svc.GetPhaseArtifact(context.Background(), connect.NewRequest(&runspb.GetPhaseArtifactRequest{Target: "demo", RunId: "r1", Phase: "missing"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}
	if err := os.WriteFile(filepath.Join(phaseDir, "oversized.json"), make([]byte, maxPhaseArtifactResponseBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetPhaseArtifact(context.Background(), connect.NewRequest(&runspb.GetPhaseArtifactRequest{Target: "demo", RunId: "r1", Phase: "oversized"})); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("oversized artifact code = %s err=%v", connect.CodeOf(err), err)
	}
}

func TestListAndGetRunArtifactsUseOpaqueTypedReferences(t *testing.T) { // [REQ:TESTGENIE-TYPED-EVIDENCE-P0]
	svc, root := newTestService(t)
	scenarioDir := filepath.Join(root, "demo")
	runID := "artifacts"
	seedRecord(t, root, sharedruns.RunRecord{RunID: runID, Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed})
	seedDescriptorSnapshot(t, root, runID, sharedruns.PhaseDescriptorSnapshot{
		Phase: "future-visual", EvidenceKinds: []string{sharedartifacts.ArtifactKindScreenshot},
		Applicability: sharedruns.ApplicabilityDecisionSnapshot{Status: "applies", Planned: true},
	})
	pageDir := filepath.Join(sharedartifacts.RunUISmokePagesDir(scenarioDir, runID), "home")
	if err := os.MkdirAll(pageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pageDir, "page.json"), []byte(`{"page":"/home","label":"Home"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pageDir, "screenshot.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog, err := sharedartifacts.DiscoverArtifactCatalog(
		scenarioDir, runID, artifactPhaseDeclarations(scenarioDir, runID), time.Unix(100, 0), false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := sharedartifacts.WriteArtifactCatalog(scenarioDir, catalog); err != nil {
		t.Fatal(err)
	}

	listed, err := svc.ListRunArtifacts(context.Background(), connect.NewRequest(&runspb.ListRunArtifactsRequest{
		Target: "demo", RunId: runID, Kinds: []string{sharedartifacts.ArtifactKindScreenshot},
	}))
	if err != nil {
		t.Fatalf("ListRunArtifacts: %v", err)
	}
	if listed.Msg.GetLegacyDiscovered() || len(listed.Msg.GetArtifacts()) != 1 {
		t.Fatalf("artifact list = %+v", listed.Msg)
	}
	artifact := listed.Msg.GetArtifacts()[0]
	if artifact.GetAccessPath() != "" {
		t.Fatalf("catalog reference exposes transfer route: %+v", artifact)
	}
	if artifact.GetProducingPhase() != "future-visual" || artifact.GetKind() != sharedartifacts.ArtifactKindScreenshot {
		t.Fatalf("artifact metadata = %+v", artifact)
	}
	if strings.Contains(artifact.GetAccessPath(), "ui-smoke") || strings.Contains(artifact.GetId(), "screenshot") {
		t.Fatalf("public reference leaks storage path: %+v", artifact)
	}
	if artifact.GetComparison().GetSemantics() != "advisory" {
		t.Fatalf("visual comparison semantics = %+v", artifact.GetComparison())
	}
	got, err := svc.GetRunArtifact(context.Background(), connect.NewRequest(&runspb.GetRunArtifactRequest{
		Target: "demo", RunId: runID, ArtifactId: artifact.GetId(),
	}))
	if err != nil {
		t.Fatalf("GetRunArtifact: %v", err)
	}
	if got.Msg.GetArtifact().GetId() != artifact.GetId() {
		t.Fatalf("detail = %+v", got.Msg)
	}
	if got.Msg.GetArtifact().GetAccessPath() == "" {
		t.Fatalf("metadata response is missing its transfer capability: %+v", got.Msg.GetArtifact())
	}
}

func TestRunArtifactCatalogLegacyAndCrossRunErrorsAreExplicit(t *testing.T) { // [REQ:TESTGENIE-TYPED-EVIDENCE-P0]
	svc, root := newTestService(t)
	scenarioDir := filepath.Join(root, "demo")
	for _, runID := range []string{"legacy-a", "legacy-b"} {
		seedRecord(t, root, sharedruns.RunRecord{RunID: runID, Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed})
		runDir := sharedartifacts.RunDir(scenarioDir, runID)
		if err := os.MkdirAll(runDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(runDir, "future.bin"), []byte(runID), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	legacy, err := svc.ListRunArtifacts(context.Background(), connect.NewRequest(&runspb.ListRunArtifactsRequest{Target: "demo", RunId: "legacy-a"}))
	if err != nil {
		t.Fatal(err)
	}
	if !legacy.Msg.GetLegacyDiscovered() || len(legacy.Msg.GetDegradedReasons()) == 0 {
		t.Fatalf("legacy projection = %+v", legacy.Msg)
	}
	foreign, err := svc.ListRunArtifacts(context.Background(), connect.NewRequest(&runspb.ListRunArtifactsRequest{Target: "demo", RunId: "legacy-b"}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.GetRunArtifact(context.Background(), connect.NewRequest(&runspb.GetRunArtifactRequest{
		Target: "demo", RunId: "legacy-a", ArtifactId: foreign.Msg.GetArtifacts()[0].GetId(),
	}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("foreign artifact code = %s err=%v", connect.CodeOf(err), err)
	}
	_, err = svc.ListRunArtifacts(context.Background(), connect.NewRequest(&runspb.ListRunArtifactsRequest{Target: "../demo", RunId: "legacy-a"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("scenario traversal code = %s err=%v", connect.CodeOf(err), err)
	}
}

func TestGetRunFindings(t *testing.T) {
	svc, root := newTestService(t)
	scenarioDir := filepath.Join(root, "demo")
	seedRecord(t, root, sharedruns.RunRecord{RunID: "r1", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed})

	runDir := sharedartifacts.RunDir(scenarioDir, "r1")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// The detailed findings document is deliberately opaque to the summary RPC.
	findings := `{
	  "scenario": "demo",
	  "runId": "r1",
	  "verdict": "pass",
	  "phases": [
	    {"name": "contracts", "status": "passed", "findingSource": "cli",
	     "phasePresentation": {"contract_version": "v1", "provider": "cli-health", "phase": "contracts", "current_level": "L3", "next_level": "L4", "ceiling_level": "L4", "north_star": "Verified primitives.", "next_action": "Prove the primitive.", "blocking_finding_codes": ["arch.primitive_unverified"]},
	     "findingsSummary": {"warnings": 1, "total": 1}}
	  ]
	}`
	if err := os.WriteFile(sharedartifacts.RunFindingsArtifactPath(scenarioDir, "r1"), []byte(findings), 0o644); err != nil {
		t.Fatal(err)
	}
	writer, err := executionevidence.NewWriter(runDir)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := writer.ReferenceExisting("findings", "findings.document", sharedartifacts.FindingsArtifactFile, "application/json", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteManifest(executionevidence.Manifest{
		SchemaVersion: executionevidence.SchemaVersion, RunID: "r1", Scenario: "demo", Verdict: "pass", CreatedAt: time.Now().UTC(), Findings: ref,
		Phases: []executionevidence.PhaseSummary{{
			Name: "contracts", Status: "passed", FindingSource: "cli", FindingsSummary: &runspb.PhaseFindingsSummary{Warnings: 1, Total: 1},
			PhasePresentation: &commonv1.PhasePresentation{ContractVersion: "v1", Provider: "cli-health", Phase: "contracts", CurrentLevel: "L3", NextLevel: "L4", CeilingLevel: "L4", NorthStar: "Verified primitives.", NextAction: "Prove the primitive.", BlockingFindingCodes: []string{"arch.primitive_unverified"}},
		}, {
			Name: "experience", Status: "failed", CacheSourceRunID: "prior",
			RuntimeCaptures:          []*runspb.RuntimeCaptureObservation{{ViewportProfile: "mobile", RequestedWidth: 390, RequestedHeight: 844}},
			RuntimeCapturesTruncated: true,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	// The summary projection is self-contained. Removing the detailed payload
	// proves this RPC cannot accidentally hydrate it to render phase standing.
	if err := os.Remove(sharedartifacts.RunFindingsArtifactPath(scenarioDir, "r1")); err != nil {
		t.Fatal(err)
	}

	resp, err := svc.GetRunFindings(context.Background(), connect.NewRequest(&runspb.GetRunFindingsRequest{Target: "demo", RunId: "r1"}))
	if err != nil {
		t.Fatalf("GetRunFindings: %v", err)
	}
	if len(resp.Msg.GetPhases()) != 2 {
		t.Fatalf("want 2 phases, got %d", len(resp.Msg.GetPhases()))
	}
	experience := resp.Msg.GetPhases()[1]
	if len(experience.GetRuntimeCaptures()) != 1 || experience.GetRuntimeCaptures()[0].GetRequestedWidth() != 390 ||
		!experience.GetRuntimeCapturesTruncated() || experience.GetCacheSourceRunId() != "prior" {
		t.Fatalf("runtime capture provenance was lost: %+v", experience)
	}
	st := resp.Msg.GetPhases()[0].GetPhasePresentation()
	if st == nil || st.GetCurrentLevel() != "L3" || st.GetNextLevel() != "L4" || st.GetNorthStar() != "Verified primitives." {
		t.Fatalf("standing not read back from evidence manifest: %+v", st)
	}
	if st.GetNextAction() != "Prove the primitive." || len(st.GetBlockingFindingCodes()) != 1 {
		t.Fatalf("standing detail missing: %+v", st)
	}

	// "latest" resolves through the lightweight latest run manifest; findings
	// are not copied under coverage/latest.
	if err := os.MkdirAll(sharedartifacts.LatestDirPath(scenarioDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sharedartifacts.LatestManifestPath(scenarioDir), []byte(`{"run_id":"r1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetRunFindings(context.Background(), connect.NewRequest(&runspb.GetRunFindingsRequest{Target: "demo", RunId: "latest"})); err != nil {
		t.Fatalf("GetRunFindings latest: %v", err)
	}

	// Missing artifact → NotFound.
	if _, err := svc.GetRunFindings(context.Background(), connect.NewRequest(&runspb.GetRunFindingsRequest{Target: "demo", RunId: "nope"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}
}

func TestGetRunFindingsDoesNotReadArtifactWithoutManifest(t *testing.T) {
	svc, root := newTestService(t)
	scenarioDir := filepath.Join(root, "demo")
	seedRecord(t, root, sharedruns.RunRecord{RunID: "historical", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed})
	if err := os.MkdirAll(sharedartifacts.RunDir(scenarioDir, "historical"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A manifest-less historical artifact must not be decoded by the new runtime.
	findings := `{
	  "scenario": "demo",
	  "runId": "historical",
	  "verdict": "pass",
	  "phases": [{
	    "name": "ui-health",
	    "status": "passed",
	    "findingSource": "ui",
	    "maturityStanding": {"provider": "ui-health", "phase": "ui-health", "current_level": "L2", "next_level": "L3"}
	  }]
	}`
	if err := os.WriteFile(sharedartifacts.RunFindingsArtifactPath(scenarioDir, "historical"), []byte(findings), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := svc.GetRunFindings(context.Background(), connect.NewRequest(&runspb.GetRunFindingsRequest{Target: "demo", RunId: "historical"}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("manifest-less artifact code = %s err=%v", connect.CodeOf(err), err)
	}
}

func TestGetRunFindingsRejectsStaleManifestIdentity(t *testing.T) {
	for _, tc := range []struct {
		name     string
		manifest executionevidence.Manifest
	}{
		{
			name: "different run",
			manifest: executionevidence.Manifest{
				SchemaVersion: executionevidence.SchemaVersion, RunID: "older-run", Scenario: "demo", Verdict: "pass",
				CreatedAt: time.Now().UTC(), Findings: executionevidence.ArtifactRef{ID: "findings", Kind: "findings.document", RelativePath: "findings.json", SHA256: "sha256:fixture"},
			},
		},
		{
			name: "different scenario",
			manifest: executionevidence.Manifest{
				SchemaVersion: executionevidence.SchemaVersion, RunID: "current-run", Scenario: "other", Verdict: "pass",
				CreatedAt: time.Now().UTC(), Findings: executionevidence.ArtifactRef{ID: "findings", Kind: "findings.document", RelativePath: "findings.json", SHA256: "sha256:fixture"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, root := newTestService(t)
			seedRecord(t, root, sharedruns.RunRecord{RunID: "current-run", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusFailed})
			runDir := sharedartifacts.RunDir(filepath.Join(root, "demo"), "current-run")
			writer, err := executionevidence.NewWriter(runDir)
			if err != nil {
				t.Fatal(err)
			}
			if err := writer.WriteManifest(tc.manifest); err != nil {
				t.Fatal(err)
			}

			_, err = svc.GetRunFindings(context.Background(), connect.NewRequest(&runspb.GetRunFindingsRequest{Target: "demo", RunId: "current-run"}))
			if connect.CodeOf(err) != connect.CodeFailedPrecondition {
				t.Fatalf("GetRunFindings code = %s, want failed precondition; err=%v", connect.CodeOf(err), err)
			}
		})
	}
}

func TestGetRunFindingsRejectsUnsafeRunIdentity(t *testing.T) {
	t.Run("request path segment", func(t *testing.T) {
		svc, root := newTestService(t)
		_, err := svc.GetRunFindings(context.Background(), connect.NewRequest(&runspb.GetRunFindingsRequest{
			Target: "demo", RunId: "../outside",
		}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("GetRunFindings code = %s, want invalid argument; err=%v", connect.CodeOf(err), err)
		}
		if _, statErr := os.Stat(filepath.Join(root, "outside", executionevidence.ManifestFile)); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("unsafe request caused an outside manifest read: %v", statErr)
		}
	})

	t.Run("corrupt latest pointer", func(t *testing.T) {
		svc, root := newTestService(t)
		scenarioDir := filepath.Join(root, "demo")
		if err := os.MkdirAll(sharedartifacts.LatestDirPath(scenarioDir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sharedartifacts.LatestManifestPath(scenarioDir), []byte(`{"run_id":"../outside"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := svc.GetRunFindings(context.Background(), connect.NewRequest(&runspb.GetRunFindingsRequest{
			Target: "demo", RunId: "latest",
		}))
		if connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Fatalf("GetRunFindings code = %s, want failed precondition; err=%v", connect.CodeOf(err), err)
		}
		if _, statErr := os.Stat(filepath.Join(root, "outside", executionevidence.ManifestFile)); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("unsafe latest pointer caused an outside manifest read: %v", statErr)
		}
	})
}

func TestGetRunFindingsExplainsPrePhaseFailureWithoutEvidenceManifest(t *testing.T) {
	svc, root := newTestService(t)
	seedRecord(t, root, sharedruns.RunRecord{
		RunID:     "preflight-failed",
		Scenario:  "demo",
		StartedAt: time.Now().UTC(),
		Status:    sharedruns.StatusFailed,
	})

	_, err := svc.GetRunFindings(context.Background(), connect.NewRequest(&runspb.GetRunFindingsRequest{
		Target: "demo",
		RunId:  "preflight-failed",
	}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("GetRunFindings code = %s, want failed precondition; err=%v", connect.CodeOf(err), err)
	}
	if !strings.Contains(err.Error(), "failed before phase execution") || !strings.Contains(err.Error(), "runs status") {
		t.Fatalf("GetRunFindings error = %v, want pre-phase failure guidance", err)
	}
}

// FindRun returns the newest completed run that matches every shape filter, and
// found=false when none does. It is the reuse primitive git-control-tower
// queries: only a clean, comprehensive+baseline run at the requested sha should
// match (so a quick run, a dirty run, or a different sha is never reused).
func TestFindRun(t *testing.T) {
	svc, root := newTestService(t)
	base := time.Now().UTC()
	comprehensivePhases := phases.DefaultPresets()[phases.PresetComprehensive.String()]
	comprehensiveDigest := phases.PhaseSetDigest(comprehensivePhases)
	// A matching clean comprehensive+baseline run at sha "abc".
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "match", Scenario: "demo", StartedAt: base, Status: sharedruns.StatusPassed,
		GitSha: "abc", Preset: "comprehensive", CaptureProfile: "baseline",
		PlannedPhases: comprehensivePhases, PhaseSetDigest: comprehensiveDigest,
	})
	// A newer run that should NOT match: different preset.
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "wrong-preset", Scenario: "demo", StartedAt: base.Add(time.Minute), Status: sharedruns.StatusPassed,
		GitSha: "abc", Preset: "quick", CaptureProfile: "baseline",
	})
	// A newer run that should NOT match: dirty tree.
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "dirty", Scenario: "demo", StartedAt: base.Add(2 * time.Minute), Status: sharedruns.StatusPassed,
		GitSha: "abc", Preset: "comprehensive", CaptureProfile: "baseline", GitDirty: true,
	})
	// A newer run that should NOT match: different sha.
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "other-sha", Scenario: "demo", StartedAt: base.Add(3 * time.Minute), Status: sharedruns.StatusPassed,
		GitSha: "def", Preset: "comprehensive", CaptureProfile: "baseline",
	})

	resp, err := svc.FindRun(context.Background(), connect.NewRequest(&runspb.FindRunRequest{
		Target: "demo", GitSha: "abc", Preset: "comprehensive", CaptureProfile: "baseline",
		Status: "passed", RequireClean: true,
	}))
	if err != nil {
		t.Fatalf("FindRun: %v", err)
	}
	if !resp.Msg.GetFound() {
		t.Fatal("expected a matching run")
	}
	if got := resp.Msg.GetRun().GetRunId(); got != "match" {
		t.Fatalf("FindRun matched %q, want the clean comprehensive+baseline run \"match\"", got)
	}

	// No run at this sha → found=false.
	miss, err := svc.FindRun(context.Background(), connect.NewRequest(&runspb.FindRunRequest{
		Target: "demo", GitSha: "zzz", Preset: "comprehensive", CaptureProfile: "baseline", RequireClean: true,
	}))
	if err != nil {
		t.Fatalf("FindRun(miss): %v", err)
	}
	if miss.Msg.GetFound() {
		t.Fatalf("expected no match for an unknown sha, got %q", miss.Msg.GetRun().GetRunId())
	}
}

func TestFindRunRequiresCurrentComprehensivePhaseSetDigest(t *testing.T) {
	svc, root := newTestService(t)
	base := time.Now().UTC()
	currentPhases := phases.DefaultPresets()[phases.PresetComprehensive.String()]
	currentDigest := phases.PhaseSetDigest(currentPhases)

	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "stale-shape", Scenario: "demo", StartedAt: base, Status: sharedruns.StatusPassed,
		GitSha: "abc", Preset: "comprehensive", CaptureProfile: "baseline",
		PlannedPhases: []string{"structure", "unit"}, PhaseSetDigest: phases.PhaseSetDigest([]string{"structure", "unit"}),
	})
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "match-shape", Scenario: "demo", StartedAt: base.Add(time.Minute), Status: sharedruns.StatusPassed,
		GitSha: "abc", Preset: "comprehensive", CaptureProfile: "baseline",
		PlannedPhases: currentPhases, PhaseSetDigest: currentDigest,
	})

	resp, err := svc.FindRun(context.Background(), connect.NewRequest(&runspb.FindRunRequest{
		Target: "demo", GitSha: "abc", Preset: "comprehensive", CaptureProfile: "baseline",
		Status: "passed", RequireClean: true,
	}))
	if err != nil {
		t.Fatalf("FindRun: %v", err)
	}
	if !resp.Msg.GetFound() || resp.Msg.GetRun().GetRunId() != "match-shape" {
		t.Fatalf("FindRun matched %#v, want current phase-set run", resp.Msg.GetRun())
	}
	if got := resp.Msg.GetRun().GetPhaseSetDigest(); got != currentDigest {
		t.Fatalf("RunInfo phase_set_digest = %q, want %q", got, currentDigest)
	}
}

func TestFindRunWithoutCaptureProfileMatchesOrdinaryComprehensiveRun(t *testing.T) {
	svc, root := newTestService(t)
	planned := phases.DefaultPresets()[phases.PresetComprehensive.String()]
	seedRecord(t, root, sharedruns.RunRecord{
		RunID: "ordinary", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed,
		Preset: "comprehensive", CaptureProfile: "", PlannedPhases: planned,
		PhaseSetDigest: phases.PhaseSetDigest(planned),
	})

	resp, err := svc.FindRun(context.Background(), connect.NewRequest(&runspb.FindRunRequest{
		Target: "demo", Preset: "comprehensive", Status: "passed",
	}))
	if err != nil {
		t.Fatalf("FindRun: %v", err)
	}
	if !resp.Msg.GetFound() || resp.Msg.GetRun().GetRunId() != "ordinary" {
		t.Fatalf("ordinary default-profile run was not reusable: %+v", resp.Msg.GetRun())
	}
}

func TestFindRunGateQualityRejectsPartialPassingHistory(t *testing.T) {
	svc, root := newTestService(t)
	now := time.Now().UTC()
	index := sharedruns.NewIndex(filepath.Join(root, "demo"))
	for _, verdict := range []string{orchestrator.SuiteVerdictPass, orchestrator.SuiteVerdictPartial} {
		seedLegacyRecord(t, root, sharedruns.RunRecord{RunID: verdict, Scenario: "demo", StartedAt: now, Status: sharedruns.StatusPassed})
		if err := index.Finalize(verdict, &orchestrator.SuiteExecutionResult{GateQuality: true, Verdict: verdict, Success: true}, func(*sharedruns.RunRecord) error { return nil }); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Second)
	}
	resp, err := svc.FindRun(t.Context(), connect.NewRequest(&runspb.FindRunRequest{Target: "demo", Status: "passed", RequireGateQuality: true}))
	if err != nil || resp.Msg.GetRun().GetRunId() != orchestrator.SuiteVerdictPass {
		t.Fatalf("expected full pass instead of the newer partial result: response=%v err=%v", resp, err)
	}
}

func TestFindRunGateQualityRejectsCleanButUnprovenHistory(t *testing.T) {
	svc, root := newTestService(t)
	seedLegacyRecord(t, root, sharedruns.RunRecord{RunID: "clean-history", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed, GitSha: "abc", Preset: "comprehensive", CaptureProfile: "baseline"})
	resp, err := svc.FindRun(context.Background(), connect.NewRequest(&runspb.FindRunRequest{Target: "demo", GitSha: "abc", Preset: "comprehensive", CaptureProfile: "baseline", RequireClean: true, RequireGateQuality: true}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Msg.GetFound() {
		t.Fatalf("gate-quality reuse accepted historical run: %+v", resp.Msg.GetRun())
	}
}

// [REQ:TG-SHARED-WORKSPACE-CACHE-P0] Reuse keys are the declared scenario
// scope plus validation configuration, not the whole repository's dirty bit.
func TestFindRunMatchesCurrentScopedSourceAndConfiguration(t *testing.T) {
	svc, root := newTestService(t)
	scenarioDir := filepath.Join(root, "demo")
	if err := os.WriteFile(filepath.Join(scenarioDir, "relevant.txt"), []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	digest, err := treedigest.Compute(scenarioDir)
	if err != nil {
		t.Fatal(err)
	}
	planned := phases.DefaultPresets()[phases.PresetComprehensive.String()]
	phaseDigest := phases.PhaseSetDigest(planned)
	seedRecord(t, root, sharedruns.RunRecord{RunID: "matching", Scenario: "demo", StartedAt: time.Now().UTC(), Status: sharedruns.StatusPassed, TreeDigest: digest, Preset: "comprehensive", CaptureProfile: "baseline", PlannedPhases: planned, PhaseSetDigest: phaseDigest})
	index := sharedruns.NewIndex(scenarioDir)
	if err := index.Finalize("matching", &orchestrator.SuiteExecutionResult{SourceFingerprint: digest, SourceScope: "scenario:demo", SourceStable: true, ConfigurationFingerprint: "cfg:one"}, func(*sharedruns.RunRecord) error { return nil }); err != nil {
		t.Fatal(err)
	}
	svc.planner = fixedExecutionPlanner{preview: &execution.ExecutionPlanPreview{ScenarioName: "demo", PhaseSetDigest: phaseDigest, ConfigurationFingerprint: "cfg:one"}}
	find := func() *runspb.FindRunResponse {
		resp, err := svc.FindRun(context.Background(), connect.NewRequest(&runspb.FindRunRequest{Target: "demo", Preset: "comprehensive", CaptureProfile: "baseline", MatchCurrentSource: true}))
		if err != nil {
			t.Fatal(err)
		}
		return resp.Msg
	}
	if got := find(); !got.GetFound() || got.GetRun().GetRunId() != "matching" {
		t.Fatalf("matching shared scope was not reused: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(root, "unrelated.txt"), []byte("other agent"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := find(); !got.GetFound() {
		t.Fatalf("unrelated workspace edit invalidated cache: %+v", got)
	}
	svc.planner = fixedExecutionPlanner{preview: &execution.ExecutionPlanPreview{ScenarioName: "demo", PhaseSetDigest: phaseDigest, ConfigurationFingerprint: "cfg:changed"}}
	if got := find(); got.GetFound() {
		t.Fatalf("validation configuration change incorrectly reused %q", got.GetRun().GetRunId())
	}
	svc.planner = fixedExecutionPlanner{preview: &execution.ExecutionPlanPreview{ScenarioName: "demo", PhaseSetDigest: phaseDigest, ConfigurationFingerprint: "cfg:one"}}
	if err := os.WriteFile(filepath.Join(scenarioDir, "relevant.txt"), []byte("after"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := find(); got.GetFound() {
		t.Fatalf("relevant source edit incorrectly reused %q", got.GetRun().GetRunId())
	}
}
