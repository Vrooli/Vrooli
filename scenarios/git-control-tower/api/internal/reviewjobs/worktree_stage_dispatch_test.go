package reviewjobs

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestStageDispatchIntentClaimsRecoversAndFencesLateSettlement(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	entry, _, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{
		ID: "stage", RepositoryID: "repo", SnapshotDigest: "snapshot", Paths: []string{"file.go"},
		RequestKey: "capture", SelectionID: "selection", SelectionSource: 1,
		SelectionPayload:  `{"snapshot":{"captured_at":"now","digest":"snapshot"},"captured_worktree":{"file.go":{"After":"YQ=="}}}`,
		StageAuthorizedBy: "operator", State: WorktreeQueueQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an older store that has the immutable grant but predates the
	// dispatch-intent table; queue initialization must backfill the intent.
	if _, err = db.ExecContext(ctx, `DELETE FROM gct_worktree_stage_dispatch_intents WHERE entry_id=?`, entry.ID); err != nil {
		t.Fatal(err)
	}
	pending, err := store.ListPendingWorktreeStageGrants(ctx, "", 20)
	if err != nil || len(pending) != 1 || pending[0].EntryID != entry.ID {
		t.Fatalf("authorized stage intent not discoverable: %+v, %v", pending, err)
	}
	first, err := store.ClaimWorktreeStageDispatch(ctx, pending[0])
	if err != nil || first.Fence != 1 {
		t.Fatalf("first dispatch claim: %+v, %v", first, err)
	}
	if _, err = store.ClaimWorktreeStageDispatch(ctx, pending[0]); !errors.Is(err, ErrStageDispatchInProgress) {
		t.Fatalf("live dispatch lease was not exclusive: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE gct_worktree_stage_dispatch_intents SET lease_until=? WHERE entry_id=?`, time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano), entry.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.RecoverExpiredWorktreeStageDispatch(ctx, first); err != nil {
		t.Fatalf("expired stage intent did not enter recovery: %v", err)
	}
	var recovering string
	if err = db.QueryRowContext(ctx, `SELECT state FROM gct_worktree_stage_dispatch_intents WHERE entry_id=?`, entry.ID).Scan(&recovering); err != nil || recovering != "recovering" {
		t.Fatalf("recovery state=%q err=%v", recovering, err)
	}
	recoveredPending, err := store.ListPendingWorktreeStageGrants(ctx, "", 20)
	if err != nil || len(recoveredPending) != 1 {
		t.Fatalf("expired intent not offered for recovery: %+v, %v", recoveredPending, err)
	}
	second, err := store.ClaimWorktreeStageDispatch(ctx, recoveredPending[0])
	if err != nil || second.Fence != 2 {
		t.Fatalf("dispatch takeover did not advance fence: %+v, %v", second, err)
	}
	if err = store.SettleWorktreeStageGrant(ctx, first, "", &WorktreeStageApplyTiming{StartedAt: time.Now(), ReturnedAt: time.Now()}); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("late first-generation settlement passed its fence: %v", err)
	}
	if err = store.SettleWorktreeStageGrant(ctx, second, "", &WorktreeStageApplyTiming{StartedAt: time.Now(), ReturnedAt: time.Now()}); err != nil {
		t.Fatalf("current generation could not settle: %v", err)
	}
	if grants, err := store.ListPendingWorktreeStageGrants(ctx, "", 20); err != nil || len(grants) != 0 {
		t.Fatalf("settled stage intent remained pending: %+v, %v", grants, err)
	}
	var state string
	if err = db.QueryRowContext(ctx, `SELECT state FROM gct_worktree_stage_dispatch_intents WHERE entry_id=?`, entry.ID).Scan(&state); err != nil || state != "settled" {
		t.Fatalf("durable intent state=%q err=%v", state, err)
	}
}

func TestStageDispatchFailureRemainsRetryable(t *testing.T) {
	ctx := context.Background()
	store, _ := queueStore(t)
	entry, _, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{
		ID: "stage", RepositoryID: "repo", SnapshotDigest: "snapshot", Paths: []string{"file.go"},
		RequestKey: "capture", SelectionID: "selection", SelectionSource: 1,
		SelectionPayload:  `{"snapshot":{"captured_at":"now","digest":"snapshot"},"captured_worktree":{"file.go":{"After":"YQ=="}}}`,
		StageAuthorizedBy: "operator", State: WorktreeQueueQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := store.ListPendingWorktreeStageGrants(ctx, "", 20)
	if err != nil || len(pending) != 1 {
		t.Fatalf("authorized stage intent not discoverable: %+v, %v", pending, err)
	}
	claimed, err := store.ClaimWorktreeStageDispatch(ctx, pending[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = store.FailWorktreeStageDispatch(ctx, claimed, "fake adapter returned unknown"); err != nil {
		t.Fatal(err)
	}
	retry, err := store.ListPendingWorktreeStageGrants(ctx, "", 20)
	if err != nil || len(retry) != 1 || retry[0].EntryID != entry.ID {
		t.Fatalf("retryable intent not rediscovered: %+v, %v", retry, err)
	}
	claimedAgain, err := store.ClaimWorktreeStageDispatch(ctx, retry[0])
	if err != nil || claimedAgain.Fence != claimed.Fence+1 {
		t.Fatalf("retry did not receive a new fence: %+v, %v", claimedAgain, err)
	}
	if err = store.FailWorktreeStageDispatch(ctx, claimed, "late failure"); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("late failure changed the retry generation: %v", err)
	}
}
