package main

import (
	"context"
	"strconv"
	"testing"

	"connectrpc.com/connect"
	repov1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo"
)

func TestGetCommitAttemptIsScopedToResolvedRepository(t *testing.T) {
	ctx := context.Background()
	repos := newTestRepoStore(t)
	first, err := repos.Upsert(ctx, RepoRecord{Path: t.TempDir(), Name: "first"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := repos.Upsert(ctx, RepoRecord{Path: t.TempDir(), Name: "second"})
	if err != nil {
		t.Fatal(err)
	}
	attempts := testCommitAttemptStore(t)
	attempt := CommitAttempt{IntentID: "intent-scoped", Repository: first.Path, CandidateTree: "tree", MessageDigest: "sha256:digest"}
	if err := attempts.Begin(ctx, attempt); err != nil {
		t.Fatal(err)
	}
	outcome := CommitAttemptOutcome{ErrorCode: "commit_outcome_unknown", FailureStage: "git_mutation", SafeSummary: "Inspect history before retrying.", MutationMS: 23}
	if err := attempts.Settle(ctx, attempt.IntentID, commitAttemptUnknown, "", outcome); err != nil {
		t.Fatal(err)
	}
	server := &Server{repos: NewRepoService(repos, NewFakeGitRunner()), commitAttempts: attempts}

	response, err := server.getCommitAttemptConnect(ctx, &repov1.GetCommitAttemptRequest{RepositoryId: strconv.FormatInt(first.ID, 10), IntentId: attempt.IntentID})
	if err != nil || response.GetState() != commitAttemptUnknown || response.GetCandidateTree() != "tree" || response.GetErrorCode() != outcome.ErrorCode || response.GetFailureStage() != outcome.FailureStage || response.GetSafeSummary() != outcome.SafeSummary || response.GetMutationDurationMs() != outcome.MutationMS {
		t.Fatalf("owned attempt response = %#v, %v", response, err)
	}
	_, err = server.getCommitAttemptConnect(ctx, &repov1.GetCommitAttemptRequest{RepositoryId: strconv.FormatInt(second.ID, 10), IntentId: attempt.IntentID})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-repository attempt read = %v, want not found", err)
	}
	_, err = server.getCommitAttemptConnect(ctx, &repov1.GetCommitAttemptRequest{RepositoryId: strconv.FormatInt(first.ID, 10), IntentId: "missing"})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("missing attempt read = %v, want not found", err)
	}
	if first.ID == second.ID {
		t.Fatal("test repositories must have distinct identities")
	}
}

func TestGetCommitAttemptRequiresIntentID(t *testing.T) {
	server := &Server{commitAttempts: testCommitAttemptStore(t)}
	_, err := server.getCommitAttemptConnect(context.Background(), &repov1.GetCommitAttemptRequest{RepositoryId: "1"})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing intent error = %v", err)
	}
}
