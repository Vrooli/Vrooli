package stagedmessages

import (
	"context"
	"errors"
	"testing"

	"git-control-tower/internal/reviewjobs"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func TestAdvanceWorktreeStageRecoversOnlyAuthorizedCapture(t *testing.T) {
	service, store, _, _ := serviceFixture(t)
	ctx := t.Context()
	entry := reviewjobs.WorktreeQueueEntry{
		ID: "plain", RepositoryID: "repo", RequestKey: "plain", SelectionID: "plain",
		SnapshotDigest: "digest", SelectionPayload: "captured", State: reviewjobs.WorktreeQueueQueued,
		SelectionSource: int32(v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE),
		Paths:           []string{"a.go"},
	}
	head, revision, err := store.EnqueueCapturedSelection(ctx, entry)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.UpdateWorktreeQueueEntry(ctx, entry.RepositoryID, head.ID, head.ID, revision, reviewjobs.WorktreeQueueStaged, ""); err != nil {
		t.Fatal(err)
	}
	entry.ID, entry.RequestKey, entry.SelectionID = "authorized", "authorized", "authorized"
	entry.Paths, entry.StageAuthorizedBy = []string{"b.go"}, "operator"
	if _, _, err := store.EnqueueCapturedSelection(ctx, entry); err != nil {
		t.Fatal(err)
	}
	pending, err := service.PendingWorktreeStages(ctx, "", 20)
	if err != nil || len(pending) != 1 || pending[0].EntryID != "authorized" {
		t.Fatalf("unexpected pending grants: %+v, %v", pending, err)
	}
	transient := errors.New("simulated publication unavailable")
	attempts := 0
	apply := func(_ context.Context, captured reviewjobs.WorktreeQueueEntry) error {
		attempts++
		if captured.ID != entry.ID || captured.SnapshotDigest != entry.SnapshotDigest || captured.StageAuthorizedBy != "operator" {
			t.Fatalf("wrong capture applied: %+v", captured)
		}
		if attempts == 1 {
			return transient
		}
		return nil
	}
	grant := pending[0]
	wrongDigest := grant
	wrongDigest.SnapshotDigest = "different"
	ok, err := service.AdvanceWorktreeStage(ctx, wrongDigest, apply)
	if ok || err != nil || attempts != 0 {
		t.Fatalf("stale discovery authorized a write: %v, %v, %d", ok, err, attempts)
	}
	ok, err = service.AdvanceWorktreeStage(ctx, grant, apply)
	if ok || !errors.Is(err, transient) {
		t.Fatalf("transient failure was not retryable: %v, %v", ok, err)
	}
	receipt, err := store.ReadWorktreeSelectionTimeline(ctx, entry.RepositoryID, entry.SelectionID)
	if err != nil || receipt.StageApplyStartedAt != nil || receipt.StageApplyReturnedAt != nil {
		t.Fatalf("failed apply produced a successful timing receipt: %+v, %v", receipt, err)
	}
	ok, err = service.AdvanceWorktreeStage(ctx, grant, apply)
	if !ok || err != nil {
		t.Fatalf("retry did not settle: %v, %v", ok, err)
	}
	ok, err = service.AdvanceWorktreeStage(ctx, grant, apply)
	if ok || err != nil || attempts != 2 {
		t.Fatalf("settled grant applied again: %v, %v, %d", ok, err, attempts)
	}
	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil || len(queue.Entries) != 2 || queue.Entries[0].State != reviewjobs.WorktreeQueueStaged || queue.Entries[1].State != reviewjobs.WorktreeQueueStaged {
		t.Fatalf("wrong queue settlement: %+v, %v", queue, err)
	}
}

func TestAdvanceWorktreeStageKeepsRepositoryOrderAcrossGrantDiscovery(t *testing.T) {
	service, store, _, _ := serviceFixture(t)
	ctx := t.Context()
	for _, id := range []string{"head", "z-first-tail", "a-later-tail"} {
		entry := reviewjobs.WorktreeQueueEntry{
			ID: id, RepositoryID: "repo", RequestKey: id, SelectionID: id,
			SnapshotDigest: "digest-" + id, SelectionPayload: "captured",
			State: reviewjobs.WorktreeQueueQueued, Paths: []string{id + ".go"},
			SelectionSource:   int32(v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE),
			StageAuthorizedBy: "operator",
		}
		if _, _, err := store.EnqueueCapturedSelection(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
	grant := func(id string) reviewjobs.PendingWorktreeStageGrant {
		return reviewjobs.PendingWorktreeStageGrant{RepositoryID: "repo", EntryID: id, SnapshotDigest: "digest-" + id}
	}
	for _, attempt := range []struct {
		id   string
		want bool
	}{
		{"head", true},
		{"a-later-tail", false},
		{"z-first-tail", true},
		{"a-later-tail", true},
	} {
		applied := false
		ok, err := service.AdvanceWorktreeStage(ctx, grant(attempt.id), func(context.Context, reviewjobs.WorktreeQueueEntry) error {
			applied = true
			return nil
		})
		if err != nil || ok != attempt.want || applied != attempt.want {
			t.Fatalf("stage %q: applied=%v ok=%v err=%v, want write=%v", attempt.id, applied, ok, err, attempt.want)
		}
	}
}
