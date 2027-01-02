package control

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devicehistory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"

	"github.com/google/uuid"
)

const (
	deviceHistoryWorkers   = 4
	deviceHistoryIOTimeout = 8 * time.Second
	deviceHistorySettle    = 350 * time.Millisecond
	deviceHistoryPixels    = 6 * 1024 * 1024
)

type deviceHistoryJobs struct {
	mu      sync.Mutex
	pending map[string]*deviceHistoryJob
	stop    context.CancelFunc
	run     context.Context
	done    chan struct{}
	closed  bool
}

type deviceHistoryJob struct {
	ctx     context.Context
	binding DeviceTargetRunBinding
	epoch   string
	action  string
	verify  func(context.Context) error
}

// QueueDeviceTargetCheckpoint receives verified attachment/tap events from
// the agent gateway. One capture and one coalesced update per target bound
// the work without waiting on native capture in the input path.
func (s *Service) QueueDeviceTargetCheckpoint(ctx context.Context, binding DeviceTargetRunBinding, epoch, action string, verify func(context.Context) error) {
	if s.db == nil || verify == nil || (action != "attach" && action != "tap") {
		return
	}
	jobs := &s.deviceHistoryJobs
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	if jobs.closed {
		return
	}
	job := &deviceHistoryJob{context.WithoutCancel(ctx), binding, epoch, action, verify}
	if _, running := jobs.pending[binding.TargetID]; running {
		jobs.pending[binding.TargetID] = job
		return
	}
	if len(jobs.pending) >= deviceHistoryWorkers {
		return
	}
	if jobs.pending == nil {
		jobs.pending = make(map[string]*deviceHistoryJob)
	}
	if len(jobs.pending) == 0 {
		jobs.run, jobs.stop = context.WithCancel(context.Background())
		jobs.done = make(chan struct{})
	}
	jobs.pending[binding.TargetID] = nil
	run := jobs.run
	go func() {
		for {
			s.captureDeviceTargetCheckpoint(run, job)
			jobs.mu.Lock()
			job = jobs.pending[binding.TargetID]
			if job == nil || jobs.closed {
				delete(jobs.pending, binding.TargetID)
				if len(jobs.pending) == 0 {
					jobs.stop()
					close(jobs.done)
				}
				jobs.mu.Unlock()
				return
			}
			jobs.pending[binding.TargetID] = nil
			jobs.mu.Unlock()
		}
	}()
}

// QuiesceDeviceTargetHistory stops best-effort capture and joins its workers
// before the provider closes its routed database.
func (s *Service) QuiesceDeviceTargetHistory(ctx context.Context) error {
	jobs := &s.deviceHistoryJobs
	jobs.mu.Lock()
	jobs.closed = true
	if jobs.stop == nil {
		jobs.mu.Unlock()
		return nil
	}
	jobs.stop()
	done := jobs.done
	jobs.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) captureDeviceTargetCheckpoint(run context.Context, job *deviceHistoryJob) {
	binding := job.binding
	deadline := time.Now().Add(deviceHistoryIOTimeout)
	if binding.ExpiresAt.Before(deadline) {
		deadline = binding.ExpiresAt
	}
	ctx, cancel := context.WithDeadline(job.ctx, deadline)
	defer cancel()
	stop := context.AfterFunc(run, cancel)
	defer stop()
	if run.Err() != nil {
		return
	}
	if job.action == "tap" {
		timer := time.NewTimer(deviceHistorySettle)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return
		}
	}
	// Recheck the exact admitted epoch independently of the transport. A
	// newer human or agent turn must not produce pixels for this checkpoint.
	if !s.historyTurnHeld(ctx, binding, job.epoch) || job.verify(ctx) != nil || !s.historyTurnHeld(ctx, binding, job.epoch) {
		return
	}
	record, err := s.deviceTarget(binding.TargetID)
	if err != nil {
		return
	}
	bindingAtCapture := attachmentOf(record)
	if s.checkAttachment(ctx, binding.TargetID, bindingAtCapture) != nil {
		return
	}
	adapter, _ := s.deviceTargetAdapter(record, false)
	availability := devicehistory.Unavailable
	var frame strategy.Frame
	if guard, ok := adapter.(interface {
		CaptureWorkspaceHistory(context.Context, int, int) (strategy.Frame, error)
	}); ok {
		captureCtx, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
		frame, err = guard.CaptureWorkspaceHistory(captureCtx, devicehistory.MaxImageBytes, deviceHistoryPixels)
		cancel()
		switch {
		case errors.Is(err, androidadb.ErrWorkspaceCaptureWithheld):
			availability = devicehistory.Withheld
		case err == nil && frame.MediaType == "image/png" && len(frame.Bytes) > 0 && len(frame.Bytes) <= devicehistory.MaxImageBytes &&
			frame.Width > 0 && frame.Height > 0 && frame.Width <= deviceHistoryPixels/frame.Height:
			availability = devicehistory.Available
		}
	} else if adapter != nil {
		availability = devicehistory.Withheld
	}
	capturedAt := frame.Timestamp
	if capturedAt.IsZero() {
		capturedAt = time.Now().UTC()
	}
	entry := devicehistory.Checkpoint{
		ID: uuid.NewString(), AgentRunID: binding.RunID.String(), Action: job.action,
		CapturedAt: capturedAt, Availability: availability,
	}
	var image []byte
	if availability == devicehistory.Available {
		entry.Width, entry.Height, image = frame.Width, frame.Height, frame.Bytes
	}
	if ctx.Err() != nil || !s.historyTurnHeld(ctx, binding, job.epoch) || job.verify(ctx) != nil || !s.historyTurnHeld(ctx, binding, job.epoch) {
		return
	}
	if _, err := s.deviceTarget(binding.TargetID); err != nil || s.checkAttachment(ctx, binding.TargetID, bindingAtCapture) != nil {
		return
	}
	err = devicehistory.New(s.db).AppendIfHeld(ctx, binding.Owner, binding.TargetID, job.epoch, deviceTargetAgentActorPrefix+binding.RunID.String(), entry, image)
	if err != nil && ctx.Err() == nil {
		log.Print("device control could not retain an Android workspace checkpoint")
	}
}

func (s *Service) historyTurnHeld(ctx context.Context, binding DeviceTargetRunBinding, epoch string) bool {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	_, err := s.deviceTargetAgentLeaseLocked(ctx, binding, epoch)
	return err == nil
}

func (s *Service) ListDeviceTargetHistory(ctx context.Context, id, owner string) ([]devicehistory.Checkpoint, error) {
	if _, err := s.deviceTarget(id); err != nil {
		return nil, err
	}
	if s.db == nil {
		return []devicehistory.Checkpoint{}, nil
	}
	return devicehistory.New(s.db).List(ctx, owner, id, time.Now())
}

func (s *Service) DeviceTargetHistoryImage(ctx context.Context, id, owner, checkpointID string) ([]byte, error) {
	if _, err := s.deviceTarget(id); err != nil {
		return nil, err
	}
	if s.db == nil {
		return nil, devicehistory.ErrCheckpointNotFound
	}
	return devicehistory.New(s.db).Image(ctx, owner, id, checkpointID, time.Now())
}
