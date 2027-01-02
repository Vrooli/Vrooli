package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"git-control-tower/internal/sourceexport"
	testdb "github.com/vrooli/api-core/databasetest"
)

func sourceMirrorTestStore(t *testing.T) *SourceMirrorStore {
	t.Helper()
	db := testdb.OpenSQLiteMemory(t)
	_, err := db.ExecContext(context.Background(), `CREATE TABLE git_source_mirror_operations (
		operation_id TEXT PRIMARY KEY, distribution_id TEXT NOT NULL, repository_id TEXT NOT NULL,
		target_identity TEXT NOT NULL, destination_prefix TEXT NOT NULL, plan_json TEXT NOT NULL,
		unresolved_json TEXT NOT NULL DEFAULT '[]', runtime_json TEXT NOT NULL DEFAULT '[]',
		artifact_digest TEXT NOT NULL, source_scenario TEXT NOT NULL DEFAULT '', source_target_kind TEXT NOT NULL DEFAULT '', source_target_id TEXT NOT NULL DEFAULT '', source_digest TEXT NOT NULL DEFAULT '',
		closure_digest TEXT NOT NULL DEFAULT '', recipe_digest TEXT NOT NULL DEFAULT '', policy_digest TEXT NOT NULL DEFAULT '',
		artifact_id TEXT NOT NULL DEFAULT '', approval_digest TEXT NOT NULL DEFAULT '', state TEXT NOT NULL, manifest_digest TEXT NOT NULL DEFAULT '',
		applied_paths_json TEXT NOT NULL DEFAULT '[]', error_category TEXT NOT NULL DEFAULT '',
		safe_error TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
		created_at_ns INTEGER NOT NULL DEFAULT 0
	)`)
	if err != nil {
		t.Fatal(err)
	}
	return NewSourceMirrorStore(db)
}

func TestSourceMirrorStorePersistsPlanAndCompareAndSwapState(t *testing.T) {
	store := sourceMirrorTestStore(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	record := MirrorOperationRecord{ID: "op-1", DistributionID: "dist-1", RepositoryID: "repo-1", TargetIdentity: "target-1", DestinationPrefix: "packages/demo", Plan: sourceexport.DestinationPlan{TargetIdentity: "target-1", Prefix: "packages/demo", Digest: "sha256:plan"}, Unresolved: []string{"runtime-config"}, RuntimeRequirements: []string{"go"}, ArtifactDigest: "sha256:artifact", SourceScenario: "demo", SourceTargetKind: "scenario", SourceTargetID: "demo", SourceDigest: "sha256:source", ClosureDigest: "sha256:closure", RecipeDigest: "sha256:recipe", PolicyDigest: "sha256:policy", ArtifactID: "artifact-1", ApprovalDigest: "sha256:approval", State: "prepared", CreatedAt: now, UpdatedAt: now}
	if err := store.Create(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	invalidInitial := record
	invalidInitial.ID = "op-invalid-initial"
	invalidInitial.State = mirrorUnknown
	if err := store.Create(context.Background(), invalidInitial); !errors.Is(err, ErrMirrorOperationTransition) {
		t.Fatalf("unknown initial state should be rejected: %v", err)
	}
	got, err := store.Get(context.Background(), "op-1")
	if err != nil || got.Plan.Digest != record.Plan.Digest || got.Unresolved[0] != "runtime-config" || got.State != "prepared" {
		t.Fatalf("loaded record = %+v, %v", got, err)
	}
	for _, target := range []string{"prepared", "unknown", "applied", "failed"} {
		if err := store.Transition(context.Background(), "op-1", []string{"prepared"}, target, sourceexport.ApplyReceipt{}, "", "", now.Add(time.Second)); !errors.Is(err, ErrMirrorOperationTransition) {
			t.Fatalf("prepared -> %s should be rejected by the durable graph, got %v", target, err)
		}
	}
	receipt := sourceexport.ApplyReceipt{PlanDigest: record.Plan.Digest, ManifestDigest: "sha256:readback", AppliedPaths: []string{"packages/demo/a.go"}}
	if err := store.Transition(context.Background(), "op-1", []string{"prepared"}, "applying", sourceexport.ApplyReceipt{}, "", "", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := store.Transition(context.Background(), "op-1", []string{"applying"}, "applied", receipt, "", "", now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	got, err = store.Get(context.Background(), "op-1")
	if err != nil || got.State != "applied" || got.ManifestDigest != receipt.ManifestDigest || len(got.AppliedPaths) != 1 {
		t.Fatalf("applied record = %+v, %v", got, err)
	}
	if err := store.Transition(context.Background(), "op-1", []string{"prepared"}, "applying", sourceexport.ApplyReceipt{}, "", "", now.Add(3*time.Second)); !errors.Is(err, ErrMirrorOperationState) {
		t.Fatalf("stale transition error = %v", err)
	}
	if err := store.Transition(context.Background(), "op-1", []string{"applied"}, "applying", sourceexport.ApplyReceipt{}, "", "", now.Add(4*time.Second)); !errors.Is(err, ErrMirrorOperationTransition) {
		t.Fatalf("applied -> applying should be rejected by the durable graph, got %v", err)
	}
}

func TestSourceMirrorStoreListsFilteredHistoryWithStableCursor(t *testing.T) {
	store := sourceMirrorTestStore(t)
	base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for index, item := range []struct{ id, distribution, repository string }{
		{"op-a", "dist-1", "repo-a"}, {"op-b", "dist-1", "repo-b"},
		{"op-c", "dist-1", "repo-a"}, {"op-d", "dist-2", "repo-a"},
	} {
		created := base.Add(time.Duration(index+1) * time.Second)
		record := MirrorOperationRecord{ID: item.id, DistributionID: item.distribution, RepositoryID: item.repository, DestinationPrefix: "exports/demo", Plan: sourceexport.DestinationPlan{Digest: "sha256:" + item.id}, ArtifactDigest: "sha256:artifact", State: mirrorPrepared, CreatedAt: created, UpdatedAt: created}
		if err := store.Create(context.Background(), record); err != nil {
			t.Fatal(err)
		}
	}
	first, err := store.ListSummaries(context.Background(), "dist-1", "repo-a", 0, "", 2)
	if err != nil || len(first.Operations) != 2 {
		t.Fatalf("first history page = %+v, %v", first, err)
	}
	if first.Operations[0].ID != "op-c" || first.Operations[1].ID != "op-a" {
		t.Fatalf("history order = %+v", first.Operations)
	}
	last := first.Operations[len(first.Operations)-1]
	second, err := store.ListSummaries(context.Background(), "dist-1", "repo-a", last.CreatedAtNS, last.ID, 2)
	if err != nil || len(second.Operations) != 0 {
		t.Fatalf("history after final cursor = %+v, %v", second, err)
	}
	all, err := store.ListSummaries(context.Background(), "dist-1", "", 0, "", 10)
	if err != nil || len(all.Operations) != 3 {
		t.Fatalf("distribution history = %+v, %v", all, err)
	}
}

func TestSourceMirrorOperationGraphAllowsOnlyRecoveryAndApplyEdges(t *testing.T) {
	allowed := map[string][]string{
		mirrorPrepared: {mirrorApplying},
		mirrorApplying: {mirrorPrepared, mirrorUnknown, mirrorApplied},
		mirrorUnknown:  {mirrorApplying},
		mirrorApplied:  {},
	}
	states := []string{mirrorPrepared, mirrorApplying, mirrorUnknown, mirrorApplied, "failed", "conflict", "drifted"}
	for _, from := range states {
		for _, to := range states {
			want := false
			for _, allowedTo := range allowed[from] {
				if to == allowedTo {
					want = true
					break
				}
			}
			if got := mirrorTransitionAllowed(from, to); got != want {
				t.Errorf("mirror transition %q -> %q = %t, want %t", from, to, got, want)
			}
		}
	}
}

func TestSourceMirrorStoreReturnsUntouchedInterruptedApplyToPrepared(t *testing.T) {
	store := sourceMirrorTestStore(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	record := MirrorOperationRecord{ID: "op-recovery", DistributionID: "dist-1", RepositoryID: "repo-1", TargetIdentity: "target-1", DestinationPrefix: "packages/demo", Plan: sourceexport.DestinationPlan{TargetIdentity: "target-1", Prefix: "packages/demo", Digest: "sha256:plan"}, ArtifactDigest: "sha256:artifact", State: mirrorPrepared, CreatedAt: now, UpdatedAt: now}
	if err := store.Create(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	if err := store.Transition(context.Background(), record.ID, []string{mirrorPrepared}, mirrorApplying, sourceexport.ApplyReceipt{}, "", "", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := store.Transition(context.Background(), record.ID, []string{mirrorApplying}, mirrorPrepared, sourceexport.ApplyReceipt{PlanDigest: record.Plan.Digest}, "", "", now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(context.Background(), record.ID)
	if err != nil || got.State != mirrorPrepared {
		t.Fatalf("untouched interrupted apply was not safely restored: state=%q err=%v", got.State, err)
	}
}

func TestEnsureSourceMirrorTargetColumnsMigratesExistingOperations(t *testing.T) {
	db := testdb.OpenSQLiteMemory(t)
	if _, err := db.ExecContext(context.Background(), `CREATE TABLE git_source_mirror_operations (operation_id TEXT PRIMARY KEY, source_scenario TEXT NOT NULL DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
	if err := ensureSourceMirrorTargetColumns(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	columns, err := tableColumns(context.Background(), db, "git_source_mirror_operations")
	if err != nil {
		t.Fatal(err)
	}
	if !columns["source_target_kind"] || !columns["source_target_id"] {
		t.Fatalf("typed source identity columns were not added: %v", columns)
	}
}

func TestEnsureSourceMirrorOrderingColumnBackfillsLegacyTimes(t *testing.T) {
	db := testdb.OpenSQLiteMemory(t)
	if _, err := db.ExecContext(context.Background(), `CREATE TABLE git_source_mirror_operations (
		operation_id TEXT PRIMARY KEY, distribution_id TEXT NOT NULL, repository_id TEXT NOT NULL,
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(context.Background(), `INSERT INTO git_source_mirror_operations (operation_id, distribution_id, repository_id, created_at, updated_at) VALUES
		('older', 'dist-1', 'repo-1', '2026-12-07T12:00:00Z', '2026-12-07T12:00:00Z'),
		('newer', 'dist-1', 'repo-1', '2026-12-07T12:00:00.123456789Z', '2026-12-07T12:00:00.123456789Z')`); err != nil {
		t.Fatal(err)
	}
	if err := ensureSourceMirrorOrderingColumn(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var olderNS, newerNS int64
	if err := db.QueryRowContext(context.Background(), "SELECT created_at_ns FROM git_source_mirror_operations WHERE operation_id = 'older'").Scan(&olderNS); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(context.Background(), "SELECT created_at_ns FROM git_source_mirror_operations WHERE operation_id = 'newer'").Scan(&newerNS); err != nil {
		t.Fatal(err)
	}
	if newerNS <= olderNS {
		t.Fatalf("backfilled creation order = older %d, newer %d", olderNS, newerNS)
	}
}

func TestMirrorApprovalDigestBindsSourceAndDestinationIdentity(t *testing.T) {
	base := MirrorOperationRecord{ID: "op-1", DistributionID: "dist-1", RepositoryID: "repo-1", TargetIdentity: "target-1", SourceScenario: "demo", SourceTargetKind: "scenario", SourceTargetID: "demo", SourceDigest: "sha256:source", ClosureDigest: "sha256:closure", RecipeDigest: "sha256:recipe", PolicyDigest: "sha256:policy", ArtifactID: "artifact-1", ArtifactDigest: "sha256:artifact", Plan: sourceexport.DestinationPlan{Digest: "sha256:plan"}}
	first, err := mirrorApprovalDigest(base)
	if err != nil {
		t.Fatal(err)
	}
	changedSource := base
	changedSource.ArtifactDigest = "sha256:other-artifact"
	second, err := mirrorApprovalDigest(changedSource)
	if err != nil {
		t.Fatal(err)
	}
	changedClosure := base
	changedClosure.ClosureDigest = "sha256:other-closure"
	fourth, err := mirrorApprovalDigest(changedClosure)
	if err != nil {
		t.Fatal(err)
	}
	changedObligations := base
	changedObligations.Unresolved = []string{"review required"}
	fifth, err := mirrorApprovalDigest(changedObligations)
	if err != nil {
		t.Fatal(err)
	}
	changedTarget := base
	changedTarget.TargetIdentity = "target-2"
	third, err := mirrorApprovalDigest(changedTarget)
	if err != nil {
		t.Fatal(err)
	}
	if first == second || first == third || first == fourth || first == fifth {
		t.Fatal("approval digest did not bind source, dependency closure, obligations, and target identity")
	}
	changedSourceTarget := base
	changedSourceTarget.SourceTargetKind = "resource"
	changedSourceTarget.SourceTargetID = "demo"
	sixth, err := mirrorApprovalDigest(changedSourceTarget)
	if err != nil || first == sixth {
		t.Fatalf("approval digest did not bind typed source target: %v", err)
	}
}
