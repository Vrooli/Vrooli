package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"git-control-tower/internal/sourceexport"
	testdb "github.com/vrooli/api-core/databasetest"
)

func TestSourceMirrorStorePersistsPlanAndCompareAndSwapState(t *testing.T) {
	db := testdb.OpenSQLiteMemory(t)
	_, err := db.ExecContext(context.Background(), `CREATE TABLE git_source_mirror_operations (
		operation_id TEXT PRIMARY KEY, distribution_id TEXT NOT NULL, repository_id TEXT NOT NULL,
		target_identity TEXT NOT NULL, destination_prefix TEXT NOT NULL, plan_json TEXT NOT NULL,
		unresolved_json TEXT NOT NULL DEFAULT '[]', runtime_json TEXT NOT NULL DEFAULT '[]',
		artifact_digest TEXT NOT NULL, source_scenario TEXT NOT NULL DEFAULT '', source_digest TEXT NOT NULL DEFAULT '',
		closure_digest TEXT NOT NULL DEFAULT '', recipe_digest TEXT NOT NULL DEFAULT '', policy_digest TEXT NOT NULL DEFAULT '',
		artifact_id TEXT NOT NULL DEFAULT '', approval_digest TEXT NOT NULL DEFAULT '', state TEXT NOT NULL, manifest_digest TEXT NOT NULL DEFAULT '',
		applied_paths_json TEXT NOT NULL DEFAULT '[]', error_category TEXT NOT NULL DEFAULT '',
		safe_error TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`)
	if err != nil {
		t.Fatal(err)
	}
	store := NewSourceMirrorStore(db)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	record := MirrorOperationRecord{ID: "op-1", DistributionID: "dist-1", RepositoryID: "repo-1", TargetIdentity: "target-1", DestinationPrefix: "packages/demo", Plan: sourceexport.DestinationPlan{TargetIdentity: "target-1", Prefix: "packages/demo", Digest: "sha256:plan"}, Unresolved: []string{"runtime-config"}, RuntimeRequirements: []string{"go"}, ArtifactDigest: "sha256:artifact", SourceScenario: "demo", SourceDigest: "sha256:source", ClosureDigest: "sha256:closure", RecipeDigest: "sha256:recipe", PolicyDigest: "sha256:policy", ArtifactID: "artifact-1", ApprovalDigest: "sha256:approval", State: "prepared", CreatedAt: now, UpdatedAt: now}
	if err := store.Create(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(context.Background(), "op-1")
	if err != nil || got.Plan.Digest != record.Plan.Digest || got.Unresolved[0] != "runtime-config" || got.State != "prepared" {
		t.Fatalf("loaded record = %+v, %v", got, err)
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
}

func TestMirrorApprovalDigestBindsSourceAndDestinationIdentity(t *testing.T) {
	base := MirrorOperationRecord{ID: "op-1", DistributionID: "dist-1", RepositoryID: "repo-1", TargetIdentity: "target-1", SourceScenario: "demo", SourceDigest: "sha256:source", ClosureDigest: "sha256:closure", RecipeDigest: "sha256:recipe", PolicyDigest: "sha256:policy", ArtifactID: "artifact-1", ArtifactDigest: "sha256:artifact", Plan: sourceexport.DestinationPlan{Digest: "sha256:plan"}}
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
}
