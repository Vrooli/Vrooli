package stagedmessages

import (
	"context"
	"errors"
	"fmt"
	"time"

	"git-control-tower/internal/reviewjobs"
)

func (s *Service) PendingWorktreeStages(ctx context.Context, after string, limit int) ([]reviewjobs.PendingWorktreeStageGrant, error) {
	return s.store.ListPendingWorktreeStageGrants(ctx, after, limit)
}

// AdvanceWorktreeStage must run under the repository mutation lock. A retry
// after private index publication reuses the same captured content and settles
// its existing row.
func (s *Service) AdvanceWorktreeStage(ctx context.Context, grant reviewjobs.PendingWorktreeStageGrant, apply func(context.Context, reviewjobs.WorktreeQueueEntry) error) (bool, error) {
	queue, err := s.store.ListWorktreeQueue(ctx, grant.RepositoryID)
	if err != nil || len(queue.Entries) == 0 {
		return false, err
	}
	entry := &queue.Entries[0]
	if entry.State == reviewjobs.WorktreeQueueStaged {
		entry = findWorktreeQueueEntry(queue.Entries[1:], func(candidate reviewjobs.WorktreeQueueEntry) bool {
			return candidate.State == reviewjobs.WorktreeQueueQueued || candidate.State == reviewjobs.WorktreeQueueFailed
		})
	}
	// Discovery is ordered by grant ID for paging. Only the repository's
	// next stage candidate can use its grant.
	if entry == nil || entry.ID != grant.EntryID || entry.SnapshotDigest != grant.SnapshotDigest || entry.State != reviewjobs.WorktreeQueueQueued {
		return false, nil
	}
	subject, err := s.store.WorktreeStageGrant(ctx, grant.RepositoryID, grant.EntryID, grant.SnapshotDigest)
	if err != nil || subject == "" {
		return false, err
	}
	grant, err = s.store.ClaimWorktreeStageDispatch(ctx, grant)
	if err != nil {
		return false, err
	}
	entry.StageAuthorizedBy = subject
	startedAt := time.Now()
	applyErr := apply(ctx, *entry)
	timing := &reviewjobs.WorktreeStageApplyTiming{StartedAt: startedAt, ReturnedAt: time.Now()}
	var reason string
	if errors.Is(applyErr, ErrConflict) {
		reason = "The index changed after this group was captured. Review or remove the group."
	} else if applyErr != nil {
		if settleErr := s.store.FailWorktreeStageDispatch(context.WithoutCancel(ctx), grant, "The stage writer did not confirm application; retry is safe from the immutable capture."); settleErr != nil {
			return false, fmt.Errorf("stage apply failed (%v) and retryable intent could not be persisted: %w", applyErr, settleErr)
		}
		return false, applyErr
	}
	if err := s.store.SettleWorktreeStageGrant(ctx, grant, reason, timing); err != nil {
		return false, err
	}
	return reason == "", nil
}
