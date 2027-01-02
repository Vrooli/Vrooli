package server

import (
	"testing"
	"time"

	store "deployment-manager/internal/readiness"
	"deployment-manager/internal/testutil"
	"deployment-manager/readiness"
)

func TestClosureEvidenceAfterReadinessRefresh(t *testing.T) {
	ctx := t.Context()
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(store.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := store.NewSQLRepository(db, "sqlite")
	id := cloudPreviewIdentity()
	review := readiness.Review{Identity: id}
	if _, err := repo.CreateOrGet(ctx, &review); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	signal := readiness.EvidenceItem{ReviewKey: review.Key, CriterionID: "observability", Status: readiness.SignalPassed,
		CandidateCommit: id.CandidateCommit, ArtifactDigest: id.ArtifactDigest, PolicyVersion: id.PolicyVersion, Producer: "owner",
		Target: id.Targets[0], Environment: "cloud", ObservedAt: now.Add(-time.Hour), Reference: "owner:receipt"}
	if err := repo.ReplaceEvaluation(ctx, review, []readiness.EvidenceItem{signal}, nil, readiness.ReviewAgentReview); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetGoal(ctx, review.Key, "review-goal"); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecordGoalClosure(ctx, review.Key, signal.ObservedAt); err != nil {
		t.Fatal(err)
	}
	if err := repo.Approve(ctx, review.Key, id, "operator", signal.ObservedAt); err != nil {
		t.Fatal(err)
	}
	read := closureEvidenceLookup(repo)
	original, err := read(ctx, review.Key)
	if err != nil || original.ApprovedAt == nil {
		t.Fatalf("missing original approval: %v", err)
	}
	approved, err := repo.Get(ctx, review.Key)
	if err != nil {
		t.Fatal(err)
	}
	signal.ObservedAt = now
	if err := repo.ReplaceEvaluation(ctx, *approved, []readiness.EvidenceItem{signal}, nil, readiness.ReviewBlocked); err != nil {
		t.Fatal(err)
	}
	fresh, err := read(ctx, review.Key)
	if err != nil || fresh.ApprovedAt != nil || fresh.Key != original.Key || fresh.EvidenceSetDigest == original.EvidenceSetDigest {
		t.Fatalf("missing changed review evidence: %+v, %v", fresh, err)
	}
	if decision, err := readinessLookup(repo, nil, readiness.DefaultChecklist(), nil)(ctx, review.Key); err == nil || decision != nil {
		t.Fatal("closure lookup granted publication authority")
	}
}
