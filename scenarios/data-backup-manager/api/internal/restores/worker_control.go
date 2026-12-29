package restores

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/platformreceipts"
)

const maxCancellationReasonBytes = 240

// workerControl ties one durable restore row to the exact worker that can
// write its scratch tree. Its done signal is closed only after the engine's
// processes ended, scratch cleanup completed and terminal state was persisted.
type workerControl struct {
	done chan struct{}
	disk string

	mu                sync.Mutex
	stop              context.CancelFunc // Set while the worker runs.
	end               context.CancelCauseFunc
	cancelRequestedAt time.Time
	cancelReason      string
}

// start claims the job for its worker, unless it was cancelled before its turn.
func (c *workerControl) start(ctx context.Context, limit time.Duration) (context.Context, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.cancelRequestedAt.IsZero() {
		return ctx, false
	}
	ctx, end := context.WithCancelCause(ctx)
	c.end, c.stop = end, func() { end(nil) }
	if limit > 0 {
		timer := time.AfterFunc(limit, func() { end(errVerifyLimit) })
		c.stop = func() {
			timer.Stop()
			end(nil)
		}
	}
	return ctx, true
}

func (s *service) baseContext() context.Context {
	if s.deps.BaseContext != nil {
		return s.deps.BaseContext
	}
	return context.Background()
}

func (s *service) worker(id string) *workerControl {
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	return s.active[id]
}

func (s *service) completeWorker(id string, control *workerControl) {
	s.activeMu.Lock()
	delete(s.active, id)
	s.activeMu.Unlock()
	control.mu.Lock()
	if control.stop != nil {
		control.stop()
	}
	control.mu.Unlock()
	close(control.done)
}

// submit hands a stored job to the workers when its disk is free.
func (s *service) submit(job RestoreJob) {
	job.control = &workerControl{done: make(chan struct{}), disk: job.disk}
	s.activeMu.Lock()
	s.active[job.Restore.ID] = job.control
	s.activeMu.Unlock()
	if s.turns.take(job) {
		s.hand(job)
	}
}

// hand gives a job whose turn has come to the workers. A verification waits for
// the end of the backups on its disk first, and holds no worker meanwhile.
func (s *service) hand(job RestoreJob) {
	if job.Restore.Mode != ModeVerify || !s.deps.Disks.InBackup(job.disk) {
		s.executor.Submit(job)
		return
	}
	go func() {
		ctx, cancel := context.WithCancel(s.baseContext())
		defer cancel()
		go func() {
			select {
			case <-job.control.done:
				cancel()
			case <-ctx.Done():
			}
		}()
		// One that was cancelled meanwhile goes to its worker too, which gives
		// its turn to the next.
		_ = s.deps.Disks.Wait(ctx, job.disk)
		s.executor.Submit(job)
	}()
}

func (s *service) Reading(ctx context.Context, destinationID string) (bool, error) {
	dest, err := s.deps.Destinations.DestinationForRestore(ctx, destinationID)
	if err != nil {
		return false, err
	}
	return s.turns.taken(dest.disk()), nil
}

func (s *service) CancelVerify(ctx context.Context, id, reason string) (Restore, error) {
	id, reason = strings.TrimSpace(id), strings.TrimSpace(reason)
	if id == "" {
		return Restore{}, ErrInvalidRestore{Field: "id", Reason: "required"}
	}
	if reason == "" || len(reason) > maxCancellationReasonBytes || strings.ContainsAny(reason, "\r\n\x00") {
		return Restore{}, ErrInvalidRestore{Field: "reason", Reason: "must be 1-240 bytes without line breaks"}
	}
	// Taken before the row is read: a worker that ends in between leaves a
	// terminal row.
	control := s.worker(id)
	record, err := s.deps.Repo.GetRestore(ctx, id)
	if err != nil {
		return Restore{}, err
	}
	switch {
	case record.Mode != ModeVerify:
		return Restore{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "only scratch verifications can be cancelled"}
	case terminal(record.Status):
		return record, nil
	case control == nil:
		return Restore{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "no worker of this process runs it"}
	case !engine.ProcessTreeCancellationSupported():
		return Restore{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "process-tree cancellation is unsupported on this host"}
	}
	s.requestStop(context.WithoutCancel(ctx), control, record, reason)
	select {
	case <-control.done:
	case <-ctx.Done():
		return Restore{}, ctx.Err()
	}
	record, err = s.deps.Repo.GetRestore(ctx, id)
	if err != nil {
		return Restore{}, err
	}
	if !terminal(record.Status) {
		return Restore{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "worker stopped without persisting a terminal result"}
	}
	return record, nil
}

func (s *service) requestStop(ctx context.Context, control *workerControl, record Restore, reason string) {
	control.mu.Lock()
	if !control.cancelRequestedAt.IsZero() {
		control.mu.Unlock()
		return
	}
	at := s.deps.Clock.Now().UTC()
	if _, err := s.deps.Repo.RequestVerifyCancellation(ctx, record.ID, record.RequestedAt, at, reason); err != nil {
		// The process ends even when the request cannot be written down.
		s.logf("record cancellation of %s: %v", record.ID, err)
	}
	control.cancelRequestedAt, control.cancelReason = at, reason
	stop := control.stop
	control.mu.Unlock()
	if stop != nil {
		stop()
		return
	}
	// Its turn never came, so there is no process and no scratch folder.
	s.finishFailedJob(ctx, RestoreJob{Restore: record, control: control}, errors.New("it had not started"))
	s.completeWorker(record.ID, control)
	if job, waiting := s.turns.withdraw(control.disk, record.ID); waiting {
		job.work.Done()
	}
}

func (s *service) finishFailedJob(ctx context.Context, job RestoreJob, err error) {
	job.control.mu.Lock()
	defer job.control.mu.Unlock()
	s.finishStopped(ctx, job, err)
}

// finishStopped fails a verification and records who or what stopped it. The
// caller holds the job's control.
func (s *service) finishStopped(ctx context.Context, job RestoreJob, workErr error) {
	id, c, errMsg := job.Restore.ID, job.control, workErr.Error()
	cut, says := s.cutOff(ctx, job.Restore, workErr)
	ctx = context.WithoutCancel(ctx)
	switch {
	case !c.cancelRequestedAt.IsZero():
		errMsg = fmt.Sprintf("verification cancelled at %s (%s): %s", c.cancelRequestedAt.UTC().Format(time.RFC3339), c.cancelReason, errMsg)
	case cut != "":
		s.logf("verify %s cut off (%s): %s", id, cut, errMsg)
		if err := s.deps.Repo.RecordCutOff(ctx, id, cut); err != nil {
			s.logf("record why verify %s was cut off: %v", id, err)
		}
		errMsg = says
	}
	s.finishFailed(ctx, id, errMsg)
}

func (s *service) finishVerifiedJob(ctx context.Context, job RestoreJob, checksum string) {
	job.control.mu.Lock()
	defer job.control.mu.Unlock()
	if err := ctx.Err(); err != nil || !job.control.cancelRequestedAt.IsZero() {
		if err == nil {
			err = context.Canceled
		}
		s.finishStopped(ctx, job, err)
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
