package restores

import (
	"context"
	"strings"
	"sync"
	"time"

	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/platformreceipts"
)

const staleVerifyCancellationWait = 15 * time.Second
const maxCancellationReasonBytes = 240

// workerControl ties one durable restore row to the exact worker that can
// write its scratch tree. Its done signal is closed only after the engine call
// returned, scratch cleanup completed, terminal state was persisted, and the
// workgate ticket was released.
type workerControl struct {
	ctx               context.Context
	cancel            context.CancelFunc
	done              chan struct{}
	mu                sync.Mutex
	cancelRequestedAt time.Time
	cancelReason      string
}

type CancelResult struct {
	Restore Restore
	Pending bool
}

func newWorkerControl(parent context.Context) *workerControl {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &workerControl{ctx: ctx, cancel: cancel, done: make(chan struct{})}
}

func (s *service) baseContext() context.Context {
	if s.deps.BaseContext != nil {
		return s.deps.BaseContext
	}
	return context.Background()
}

func (s *service) registerWorker(id string, control *workerControl) {
	s.activeMu.Lock()
	s.active[id] = control
	s.activeMu.Unlock()
}

func (s *service) completeWorker(id string, control *workerControl) {
	if control == nil {
		return
	}
	s.activeMu.Lock()
	if s.active[id] == control {
		delete(s.active, id)
	}
	s.activeMu.Unlock()
	control.cancel()
	close(control.done)
}

func (s *service) CancelStaleVerify(ctx context.Context, id string, expectedRequestedAt time.Time, reason string) (CancelResult, error) {
	id = strings.TrimSpace(id)
	reason = strings.TrimSpace(reason)
	if id == "" {
		return CancelResult{}, ErrInvalidRestore{Field: "id", Reason: "required"}
	}
	if reason == "" || len(reason) > maxCancellationReasonBytes || strings.ContainsAny(reason, "\r\n\x00") {
		return CancelResult{}, ErrInvalidRestore{Field: "reason", Reason: "must be 1-240 bytes without line breaks"}
	}
	if expectedRequestedAt.IsZero() {
		return CancelResult{}, ErrInvalidRestore{Field: "expected_requested_at", Reason: "required"}
	}
	if !engine.ProcessTreeCancellationSupported() {
		return CancelResult{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "process-tree cancellation is unsupported on this host"}
	}

	record, err := s.deps.Repo.GetRestore(ctx, id)
	if err != nil {
		return CancelResult{}, err
	}
	if record.Mode != ModeVerify {
		return CancelResult{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "only scratch verifications can be cancelled"}
	}
	if !record.RequestedAt.Equal(expectedRequestedAt) {
		return CancelResult{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "requested_at changed; reread the restore before retrying"}
	}
	if terminal(record.Status) {
		return CancelResult{Restore: record}, nil
	}
	staleSince := record.UpdatedAt
	if record.Status == RestoreRequested || staleSince.IsZero() {
		staleSince = record.RequestedAt
	}
	staleAfter := s.operationTimeout()
	if s.deps.Clock.Now().UTC().Sub(staleSince) < staleAfter {
		return CancelResult{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "restore is younger than the configured operation timeout"}
	}

	s.activeMu.Lock()
	control := s.active[id]
	s.activeMu.Unlock()
	if control == nil {
		return CancelResult{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "no in-process worker handle; refusing to infer process exit from the record"}
	}
	control.mu.Lock()
	select {
	case <-control.done:
		control.mu.Unlock()
		current, getErr := s.deps.Repo.GetRestore(ctx, id)
		if getErr != nil {
			return CancelResult{}, getErr
		}
		if terminal(current.Status) {
			return CancelResult{Restore: current}, nil
		}
		return CancelResult{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "worker ended without a terminal restore record"}
	default:
	}
	current, err := s.deps.Repo.GetRestore(ctx, id)
	if err != nil {
		control.mu.Unlock()
		return CancelResult{}, err
	}
	if current.Mode != ModeVerify || current.Status != record.Status || !current.RequestedAt.Equal(expectedRequestedAt) {
		control.mu.Unlock()
		return CancelResult{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "restore changed while cancellation was being prepared"}
	}
	requestedAt := current.CancelRequestedAt
	if requestedAt.IsZero() {
		requestedAt = s.deps.Clock.Now().UTC()
		current, err = s.deps.Repo.RequestVerifyCancellation(ctx, id, expectedRequestedAt, requestedAt, reason)
		if err != nil {
			control.mu.Unlock()
			return CancelResult{}, err
		}
		control.cancelRequestedAt = requestedAt
		control.cancelReason = reason
	} else if current.CancelReason != reason {
		control.mu.Unlock()
		return CancelResult{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "a cancellation with a different reason is already recorded"}
	} else {
		control.cancelRequestedAt = requestedAt
		control.cancelReason = reason
	}
	control.cancel()
	control.mu.Unlock()

	wait := s.deps.CancellationWaitTimeout
	if wait <= 0 {
		wait = staleVerifyCancellationWait
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-control.done:
		final, err := s.deps.Repo.GetRestore(ctx, id)
		if err != nil {
			return CancelResult{}, err
		}
		if !terminal(final.Status) {
			return CancelResult{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "worker stopped without persisting a terminal result"}
		}
		return CancelResult{Restore: final}, nil
	case <-timer.C:
		current, err := s.deps.Repo.GetRestore(ctx, id)
		if err != nil {
			return CancelResult{}, err
		}
		return CancelResult{Restore: current, Pending: !terminal(current.Status)}, nil
	case <-ctx.Done():
		current, getErr := s.deps.Repo.GetRestore(context.WithoutCancel(ctx), id)
		if getErr != nil {
			return CancelResult{}, getErr
		}
		return CancelResult{Restore: current, Pending: !terminal(current.Status)}, nil
	}
}

func (s *service) operationTimeout() time.Duration {
	if s.deps.OperationTimeout > 0 {
		return s.deps.OperationTimeout
	}
	return defaultRestoreOperationTimeout
}

func (s *service) finishFailedJob(ctx context.Context, job RestoreJob, errMsg string) {
	if job.control == nil {
		s.finishFailed(ctx, job.Restore.ID, errMsg)
		return
	}
	job.control.mu.Lock()
	defer job.control.mu.Unlock()
	if !job.control.cancelRequestedAt.IsZero() {
		errMsg = "stale scratch verification cancelled at " + job.control.cancelRequestedAt.UTC().Format(time.RFC3339Nano) +
			" (reason: " + job.control.cancelReason + "): " + errMsg
	}
	s.finishFailed(context.WithoutCancel(ctx), job.Restore.ID, errMsg)
}

func (s *service) finishVerifiedJob(ctx context.Context, job RestoreJob, checksum string) {
	if job.control == nil {
		s.finishVerified(ctx, job, checksum)
		return
	}
	job.control.mu.Lock()
	defer job.control.mu.Unlock()
	if !job.control.cancelRequestedAt.IsZero() || ctx.Err() != nil {
		cause := ctx.Err()
		if cause == nil {
			cause = context.Canceled
		}
		errMsg := cause.Error()
		if !job.control.cancelRequestedAt.IsZero() {
			errMsg = "stale scratch verification cancelled at " + job.control.cancelRequestedAt.UTC().Format(time.RFC3339Nano) +
				" (reason: " + job.control.cancelReason + "): " + errMsg
		}
		s.finishFailed(context.WithoutCancel(ctx), job.Restore.ID, errMsg)
		return
	}
	s.finishVerified(ctx, job, checksum)
}

func (s *service) finishVerified(ctx context.Context, job RestoreJob, checksum string) {
	now := s.deps.Clock.Now().UTC()
	if err := s.deps.Repo.FinishRestore(ctx, job.Restore.ID, EventVerified, checksum, now, now, ""); err != nil {
		s.logf("verify %s finish: %v", job.Restore.ID, err)
	} else if s.deps.PlatformReceipts != nil {
		if err := s.deps.PlatformReceipts.Record(ctx, platformreceipts.Input{
			Capability: "scratch_restore", Outcome: "passed", Operation: job.Restore.ID,
			TargetID: job.Restore.TargetID, DestinationID: job.Restore.DestinationID,
			Proof: checksum, ObservedAt: now,
		}); err != nil {
			s.logf("verify %s platform receipt: %v", job.Restore.ID, err)
		}
	}
}
