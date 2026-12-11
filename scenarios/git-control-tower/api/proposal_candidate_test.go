// [REQ:GCT-PROPOSAL-CAPTURE]
package main

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"git-control-tower/internal/policygate"
	"git-control-tower/internal/proposals"
)

func candidateFixture(t *testing.T, files map[string]string) (*proposals.MemoryGit, *proposals.Service, proposals.Repo) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	store, err := proposals.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	git := proposals.NewMemoryGit(files)
	repo := proposals.Repo{ID: "fixture", Git: git}
	return git, proposals.NewService(store), repo
}

func candidateProposal(t *testing.T, service *proposals.Service, repo proposals.Repo, paths ...string) proposals.View {
	t.Helper()
	result, err := service.Create(context.Background(), repo, proposals.CreateRequest{
		Subject: "Reviewed contents", Paths: paths,
		Actor: proposals.Actor{Subject: "fixture-agent", Kind: "vrooli-agent"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return result.View
}

func candidateApplyContext() context.Context {
	now := time.Now()
	return policygate.WithIntent(authorizedHumanContextWithoutIntent(), policygate.HumanIntent{
		ID: "fixture-intent", PrincipalID: "test-operator", Operation: proposals.OperationApply,
		Consumed: true, ConsumedAt: &now, ExpiresAt: now.Add(time.Minute),
	})
}

func prepareMemoryProposal(service *proposals.Service, repo proposals.Repo, proposal proposals.View) func(context.Context, string) (proposals.CommitOutcome, error) {
	return func(ctx context.Context, _ string) (proposals.CommitOutcome, error) {
		return service.PrepareCommit(ctx, repo, proposal.ID, proposal.Revision, nil, false)
	}
}

func TestProposalCandidatePublishesFrozenCaptureAndPreservesOtherWork(t *testing.T) {
	git, service, repo := candidateFixture(t, map[string]string{"a.txt": "base\n", "keep.txt": "keep\n"})
	git.Write("a.txt", "staged\n")
	git.StageDirect("a.txt")
	git.Write("a.txt", "staged plus unstaged\n")
	git.Write("keep.txt", "unrelated unfinished work\n")

	proposal := candidateProposal(t, service, repo, "a.txt")
	_, before, after, err := service.ReviewFile(context.Background(), repo, proposal.ID, proposal.Revision, "a.txt")
	if err != nil || string(before) != "base\n" || string(after) != "staged plus unstaged\n" {
		t.Fatalf("captured bytes = %q -> %q, err=%v", before, after, err)
	}

	result, err := service.Apply(candidateApplyContext(), repo, proposals.ApplyRequest{
		ID: proposal.ID, Revision: proposal.Revision, AcknowledgePriorWork: true,
	}, prepareMemoryProposal(service, repo, proposal))
	if err != nil || !result.Success || !result.Verified {
		t.Fatalf("apply = %+v, err=%v", result, err)
	}
	facts, err := git.CommitFacts(context.Background(), result.CommitOID)
	if err != nil || len(facts.Blobs) != 1 || facts.Blobs["a.txt"] == "" {
		t.Fatalf("committed facts = %+v, err=%v", facts, err)
	}
	status, err := git.Status(context.Background())
	if err != nil || len(status) != 1 || status[0].Path != "keep.txt" || status[0].XY != ".M" {
		t.Fatalf("unrelated worktree state = %+v, err=%v", status, err)
	}
	_, _, retained, err := service.ReviewFile(context.Background(), repo, proposal.ID, proposal.Revision, "a.txt")
	if err != nil || string(retained) != "staged plus unstaged\n" {
		t.Fatalf("proposal did not retain its reviewed bytes: %q, err=%v", retained, err)
	}
}

func TestProposalCaptureExcludesIndexOnlyChangeWithoutChangingIndex(t *testing.T) {
	git, service, repo := candidateFixture(t, map[string]string{"a.txt": "base\n", "keep.txt": "keep\n"})
	git.Write("a.txt", "staged work\n")
	git.StageDirect("a.txt")
	git.Write("a.txt", "base\n")
	git.Write("keep.txt", "reviewed change\n")
	indexBefore, err := git.StagedPaths(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	proposal := candidateProposal(t, service, repo, "a.txt", "keep.txt")
	if len(proposal.Files) != 1 || proposal.Files[0].Path != "keep.txt" || len(proposal.Excluded) != 1 || proposal.Excluded[0].Reason != "matches_commit_base" {
		t.Fatalf("capture = %+v", proposal)
	}
	indexAfter, err := git.StagedPaths(context.Background())
	if err != nil || len(indexAfter) != len(indexBefore) || indexAfter[0] != indexBefore[0] || indexAfter[0] != "a.txt" {
		t.Fatalf("index changed: before=%v after=%v err=%v", indexBefore, indexAfter, err)
	}
}

func TestProposalApplyRefusesContentDriftAndKeepsCurrentHead(t *testing.T) {
	git, service, repo := candidateFixture(t, map[string]string{"a.txt": "base\n"})
	git.Write("a.txt", "reviewed\n")
	proposal := candidateProposal(t, service, repo, "a.txt")
	head := git.HeadOID()
	git.Write("a.txt", "later edit\n")

	result, err := service.Apply(candidateApplyContext(), repo, proposals.ApplyRequest{
		ID: proposal.ID, Revision: proposal.Revision, AcknowledgePriorWork: true,
	}, prepareMemoryProposal(service, repo, proposal))
	if err != nil || result.Success || result.Refusal == nil || result.Refusal.Code != proposals.RefuseContentDrift || git.HeadOID() != head {
		t.Fatalf("drift apply = %+v, err=%v, head=%s", result, err, git.HeadOID())
	}
}

func TestProposalApplyRefusesBaseMovementTouchingReviewedPath(t *testing.T) {
	git, service, repo := candidateFixture(t, map[string]string{"a.txt": "base\n", "other.txt": "other\n"})
	git.Write("a.txt", "reviewed\n")
	proposal := candidateProposal(t, service, repo, "a.txt")
	git.CommitOutside(map[string]string{"a.txt": "newer committed content\n"})
	git.Write("a.txt", "reviewed\n") // keep the captured worktree bytes constant; only HEAD moved.
	head := git.HeadOID()

	result, err := service.Apply(candidateApplyContext(), repo, proposals.ApplyRequest{
		ID: proposal.ID, Revision: proposal.Revision, AcknowledgePriorWork: true,
	}, prepareMemoryProposal(service, repo, proposal))
	if err != nil || result.Success || result.Refusal == nil || result.Refusal.Code != proposals.RefuseBaseMoved || git.HeadOID() != head {
		t.Fatalf("moved-base apply = %+v, err=%v, head=%s", result, err, git.HeadOID())
	}
}
