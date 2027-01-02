package ai

import (
	"context"
	"errors"
	"fmt"
	"sync"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/capacity"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
)

// busyIfTransient classes a capacity-ledger call that timed out (the fleet-wide
// admission lock was held longer than the call's bound) as capacity-busy: the
// job goes back to the queue and retries with backoff instead of failing for a
// condition that clears by itself. Any other error keeps its own class, and the
// job's own cancellation is not a timeout.
func busyIfTransient(err error) error {
	if err != nil && errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, jobs.ErrCapacityBusy) {
		return fmt.Errorf("%w: %w", jobs.ErrCapacityBusy, err)
	}
	return err
}

func (e *Engine) admitModelMemory(group *leaseGroup, model models.Model, owner string, local bool) error {
	_, err := e.admitModelMemoryFloor(group, model, owner, local, 0)
	return err
}

func validateModelMemoryBudget(model models.Model) error {
	if model.Hardware.MinRAMGB <= 0 || model.Hardware.MinRAMGB > 1024 {
		return fmt.Errorf("ai: model %q requires a bounded host RAM budget before local execution", model.ID)
	}
	return nil
}

// admitModelMemoryFloor reserves the model's declared RAM or a higher phase
// floor and returns its lease for an owner that later shrinks it.
func (e *Engine) admitModelMemoryFloor(group *leaseGroup, model models.Model, owner string, local bool, floor int64) (capacity.MemoryLease, error) {
	if err := e.holdUse(model.ID, "model", group.onRelease); err != nil {
		if errors.Is(err, models.ErrModelInUse) {
			return nil, fmt.Errorf("%w: %w", jobs.ErrCapacityBusy, err)
		}
		return nil, err
	}
	if !local || e.deps.Memory == nil {
		return nil, nil
	}
	if err := validateModelMemoryBudget(model); err != nil {
		return nil, err
	}
	return group.claim("local RAM", e.deps.Memory, owner, max(int64(model.Hardware.MinRAMGB)<<30, floor))
}

// Acquire in the context maintained by all preceding claims, so losing any
// lease interrupts the worker. Missing leases always fail admission.
func (g *leaseGroup) claim(kind string, admit capacity.MemoryAdmission, owner string, amount int64) (capacity.MemoryLease, error) {
	lease, err := admit(g.ctx, owner, amount)
	if err != nil {
		return nil, fmt.Errorf("ai: %s capacity: %w", kind, busyIfTransient(err))
	}
	if lease == nil {
		return nil, fmt.Errorf("ai: %s admission returned no lease", kind)
	}
	g.renew(kind, lease)
	return lease, nil
}

func (g *leaseGroup) onRelease(fn func()) {
	g.releases = append(g.releases, func(context.Context) error { fn(); return nil })
}

// leaseGroup retains failed releases for a later retry. Renewal is stopped and
// joined once before any lease is released, preventing late heartbeats.
type leaseGroup struct {
	mu                  sync.Mutex
	ctx                 context.Context
	stops               []func()
	finish              []func(context.Context) error
	releases            []func(context.Context) error
	diskRelease         func(context.Context) error
	diskStopRenew       func()
	diskLeaseID         string
	diskCompletion      func() *sharedcapacity.DiskJobReceipt
	diskCleanupVerified bool
	// activity holds the leases whose owner reports idleness. The broker never
	// infers it, so a claim nobody reports on reads idle while its job runs.
	activity []capacity.ActivityLease
}

// activityFunc adapts a reporting function (a GPU claim held through the
// broker seam) to the lease interface the group tracks.
type activityFunc func(context.Context, bool) error

func (f activityFunc) ReportActivity(ctx context.Context, active bool) error { return f(ctx, active) }

// setActivity reports every claim in the group active or idle. It is best
// effort for the caller: a report that fails leaves the claim reading idle, which
// never stops the work.
func (g *leaseGroup) setActivity(ctx context.Context, active bool) error {
	g.mu.Lock()
	leases := append([]capacity.ActivityLease(nil), g.activity...)
	g.mu.Unlock()
	var errs []error
	for _, lease := range leases {
		if err := lease.ReportActivity(ctx, active); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func newLeaseGroup(ctx context.Context) *leaseGroup {
	return &leaseGroup{ctx: ctx, diskCleanupVerified: true}
}

func (g *leaseGroup) renew(kind string, lease capacity.MemoryLease) {
	if reporter, ok := lease.(capacity.ActivityLease); ok {
		g.mu.Lock()
		g.activity = append(g.activity, reporter)
		g.mu.Unlock()
	}
	var completedDiskJob *sharedcapacity.DiskJobReceipt
	if kind == "disk job" {
		if disk, ok := lease.(sharedcapacity.DiskJobLease); ok {
			lease = &diskCompletionRecorder{DiskJobLease: disk, record: func(receipt sharedcapacity.DiskJobReceipt) {
				completedDiskJob = &receipt
			}}
		}
	}
	scope := sharedcapacity.Maintain(g.ctx, lease)
	g.ctx = scope.Context()
	release := func(ctx context.Context) error {
		if err := scope.Release(ctx); err != nil {
			return fmt.Errorf("ai: release %s capacity: %w", kind, err)
		}
		return nil
	}
	if kind == "disk job" {
		g.diskRelease = release
		g.diskStopRenew = scope.StopRenew
		if disk, ok := lease.(sharedcapacity.DiskJobLease); ok {
			g.diskLeaseID = disk.Reservation().ID
		}
		if _, ok := lease.(sharedcapacity.DiskJobLease); ok {
			g.diskCompletion = func() *sharedcapacity.DiskJobReceipt { return completedDiskJob }
		}
		return
	}
	g.releases = append(g.releases, release)
}

// diskCompletionRecorder preserves the capacity owner's terminal receipt while
// still letting Scope stop renewal and close its broker after the lease completes.
type diskCompletionRecorder struct {
	sharedcapacity.DiskJobLease
	record func(sharedcapacity.DiskJobReceipt)
}

func (l *diskCompletionRecorder) Release(ctx context.Context) error {
	receipt, err := l.Complete(ctx)
	if err != nil {
		return err
	}
	if l.record != nil {
		l.record(receipt)
	}
	return nil
}

func (g *leaseGroup) release(ctx context.Context) error {
	return g.releaseWithDisk(ctx, true)
}

func (g *leaseGroup) releaseInference(ctx context.Context) error {
	return g.releaseWithDisk(ctx, false)
}

func (g *leaseGroup) markDiskCleanupVerified(verified bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.diskCleanupVerified = verified
}

func (g *leaseGroup) completedDiskJob() *sharedcapacity.DiskJobReceipt {
	if g.diskCompletion == nil {
		return nil
	}
	return g.diskCompletion()
}

func (g *leaseGroup) releaseWithDisk(ctx context.Context, includeDisk bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	// A worker that did not stop is running work, not an expiring claim.
	err := releasePending(ctx, g.finish)
	if err != nil {
		err = fmt.Errorf("%w: %w", jobs.ErrReleaseLeaksWork, err)
	}
	for i := len(g.stops) - 1; i >= 0; i-- {
		g.stops[i]()
	}
	g.stops = nil
	err = errors.Join(err, releasePending(ctx, g.releases))
	if !includeDisk || g.diskRelease == nil {
		return err
	}
	if !g.diskCleanupVerified {
		if g.diskStopRenew != nil {
			g.diskStopRenew()
			g.diskStopRenew = nil
		}
		return errors.Join(err, fmt.Errorf("%w: %w: disk job lease %s remains active", jobs.ErrReleaseLeaksWork, ErrDiskOutputCleanupUnverified, g.diskLeaseID))
	}
	if releaseErr := g.diskRelease(ctx); releaseErr != nil {
		return errors.Join(err, releaseErr)
	}
	g.diskRelease, g.diskStopRenew = nil, nil
	return err
}

func releasePending(ctx context.Context, pending []func(context.Context) error) error {
	var failures []error
	for i := len(pending) - 1; i >= 0; i-- {
		if pending[i] == nil {
			continue
		}
		if err := pending[i](ctx); err != nil {
			failures = append(failures, err)
		} else {
			pending[i] = nil
		}
	}
	return errors.Join(failures...)
}
