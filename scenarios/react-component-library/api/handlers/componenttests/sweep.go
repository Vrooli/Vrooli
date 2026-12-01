package componenttests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	domain "react-component-library/internal/componenttests"

	componenttestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests"
)

// A library-wide sweep (hundreds of versions behind a two-slot browser queue)
// takes far longer than any one RPC can stay open, so the server owns it: a
// sweepRunner starts the work on a context of its own and the RPCs only start,
// read and stop it. A client that disconnects, times out or is killed leaves
// the sweep running; a server restart leaves it durable and resumable.

// sweepTarget is one version a sweep covers.
type sweepTarget struct {
	ComponentID string
	LibraryID   string
	Version     string
}

func (t sweepTarget) key() string { return t.LibraryID + "@" + t.Version }

// sweepDeps are the boundaries a sweep crosses. The handler supplies the
// production ones; tests supply their own.
type sweepDeps struct {
	repo domain.SweepRepository
	// plan lists the versions a sweep with this component filter covers.
	plan func(ctx context.Context, filter string) ([]sweepTarget, error)
	// probe fails when the browser boundary cannot run a sweep at all.
	probe func(ctx context.Context) error
	// run tests one version and records its evidence.
	run func(ctx context.Context, target sweepTarget, includeClosure bool) (domain.Report, error)
	// priorVerdict is the verdict of a durable report that is still current for
	// the version, when one exists.
	priorVerdict func(ctx context.Context, target sweepTarget) (string, bool)
}

type sweepWorker struct {
	id      string
	filter  string
	cancel  context.CancelFunc
	done    chan struct{}
	current string // guarded by sweepRunner.mu
}

// sweepRunner owns every sweep this server is running.
type sweepRunner struct {
	deps sweepDeps
	// ctx is the server's lifetime, never a request's.
	ctx context.Context
	// startMu makes "join the running sweep or start one" a single decision.
	startMu sync.Mutex
	mu      sync.Mutex
	active  map[string]*sweepWorker
}

func newSweepRunner(ctx context.Context, deps sweepDeps) *sweepRunner {
	return &sweepRunner{deps: deps, ctx: ctx, active: map[string]*sweepWorker{}}
}

// sweepSnapshot is a sweep's durable record with the worker facts layered on.
type sweepSnapshot struct {
	Sweep   domain.Sweep
	Planned int
	Alive   bool
	Current string
}

const (
	sweepInterrupted = "interrupted"
	// sweepErrorCap bounds the errors a sweep keeps; the verdicts stay complete.
	sweepErrorCap = 200
)

// Start begins a sweep, or continues the newest unfinished one with resume,
// and returns at once. A sweep already running for the same filter is joined.
func (r *sweepRunner) Start(ctx context.Context, filter string, resume, includeClosure bool) (sweepSnapshot, bool, error) {
	r.startMu.Lock()
	defer r.startMu.Unlock()
	r.mu.Lock()
	for _, worker := range r.active {
		if worker.filter == filter {
			r.mu.Unlock()
			snapshot, err := r.read(ctx, worker.id)
			return snapshot, true, err
		}
	}
	r.mu.Unlock()
	if err := r.deps.probe(ctx); err != nil {
		return sweepSnapshot{}, false, fmt.Errorf("refusing to start component sweep: %w", err)
	}
	var sweep domain.Sweep
	resumed := false
	if resume {
		found, err := r.deps.repo.LatestOpen(ctx, filter)
		switch {
		case err == nil:
			sweep, resumed = found, true
		case errors.Is(err, sql.ErrNoRows):
		default:
			return sweepSnapshot{}, false, err
		}
	}
	if !resumed {
		started, err := r.deps.repo.Start(ctx, filter, includeClosure, "")
		if err != nil {
			return sweepSnapshot{}, false, err
		}
		sweep = started
	} else {
		if sweep.Status != domain.SweepRunning {
			if err := sweep.TransitionStatus(domain.SweepRunning); err != nil {
				return sweepSnapshot{}, false, err
			}
		}
		sweep.CompletedAt = time.Time{}
		sweep.Errors = nil
		if err := r.deps.repo.Save(ctx, sweep); err != nil {
			return sweepSnapshot{}, false, err
		}
	}
	workerCtx, cancel := context.WithCancel(r.ctx)
	worker := &sweepWorker{id: sweep.ID, filter: filter, cancel: cancel, done: make(chan struct{})}
	r.mu.Lock()
	r.active[sweep.ID] = worker
	r.mu.Unlock()
	go r.work(workerCtx, worker, sweep, resume)
	snapshot, err := r.read(ctx, sweep.ID)
	return snapshot, false, err
}

// Status reads a sweep: the newest one when id is empty.
func (r *sweepRunner) Status(ctx context.Context, id string) (sweepSnapshot, error) {
	return r.read(ctx, id)
}

// Cancel stops a sweep after the version in flight. A sweep marked running
// that no worker owns (the server restarted) is marked cancelled directly.
func (r *sweepRunner) Cancel(ctx context.Context, id string) (sweepSnapshot, error) {
	r.mu.Lock()
	worker := r.active[id]
	r.mu.Unlock()
	if worker != nil {
		worker.cancel()
		select {
		case <-worker.done:
		case <-ctx.Done():
		case <-time.After(10 * time.Second):
		}
		return r.read(ctx, id)
	}
	sweep, err := r.deps.repo.Get(ctx, id)
	if err != nil {
		return sweepSnapshot{}, err
	}
	if sweep.Status == domain.SweepRunning {
		if err := sweep.TransitionStatus(domain.SweepCancelled); err != nil {
			return sweepSnapshot{}, err
		}
		sweep.CompletedAt = time.Now().UTC()
		if err := r.deps.repo.Save(ctx, sweep); err != nil {
			return sweepSnapshot{}, err
		}
	}
	return r.read(ctx, id)
}

// Stop cancels every sweep and waits for the workers: the server's shutdown.
func (r *sweepRunner) Stop() {
	r.mu.Lock()
	workers := make([]*sweepWorker, 0, len(r.active))
	for _, worker := range r.active {
		workers = append(workers, worker)
	}
	r.mu.Unlock()
	for _, worker := range workers {
		worker.cancel()
	}
	for _, worker := range workers {
		<-worker.done
	}
}

func (r *sweepRunner) read(ctx context.Context, id string) (sweepSnapshot, error) {
	var sweep domain.Sweep
	var err error
	if id == "" {
		sweep, err = r.deps.repo.Latest(ctx)
	} else {
		sweep, err = r.deps.repo.Get(ctx, id)
	}
	if err != nil {
		return sweepSnapshot{}, err
	}
	snapshot := sweepSnapshot{Sweep: sweep}
	r.mu.Lock()
	if worker := r.active[sweep.ID]; worker != nil {
		snapshot.Alive, snapshot.Current = true, worker.current
	}
	r.mu.Unlock()
	if targets, planErr := r.deps.plan(ctx, sweep.ComponentFilter); planErr == nil {
		snapshot.Planned = len(targets)
	}
	return snapshot, nil
}

func (r *sweepRunner) setCurrent(worker *sweepWorker, key string) {
	r.mu.Lock()
	worker.current = key
	r.mu.Unlock()
}

// work is the sweep itself: one version at a time, a checkpoint after each.
func (r *sweepRunner) work(ctx context.Context, worker *sweepWorker, sweep domain.Sweep, resume bool) {
	// The final state is written on a context that outlives a cancel.
	settle := context.WithoutCancel(ctx)
	defer func() {
		if recovered := recover(); recovered != nil {
			sweep.Errors = append(sweep.Errors, fmt.Sprintf("sweep worker panicked: %v", recovered))
			r.finish(settle, &sweep, domain.SweepFailed)
		}
		r.mu.Lock()
		delete(r.active, worker.id)
		r.mu.Unlock()
		close(worker.done)
	}()
	targets, err := r.deps.plan(ctx, sweep.ComponentFilter)
	if err != nil {
		sweep.Errors = append(sweep.Errors, fmt.Sprintf("plan sweep: %v", err))
		r.finish(settle, &sweep, domain.SweepFailed)
		return
	}
	for _, target := range targets {
		if ctx.Err() != nil {
			r.finish(settle, &sweep, domain.SweepCancelled)
			return
		}
		key := target.key()
		previous := sweep.Results[key]
		if previous == "" && resume {
			if verdict, ok := r.deps.priorVerdict(ctx, target); ok {
				previous = verdict
				sweep.Results[key] = verdict
				if err := r.deps.repo.Save(ctx, sweep); err != nil {
					sweep.Errors = append(sweep.Errors, fmt.Sprintf("%s: save checkpoint: %v", key, err))
					r.finish(settle, &sweep, domain.SweepFailed)
					return
				}
			}
		}
		if previous != "" && previous != string(domain.VerdictBlocked) {
			continue
		}
		r.setCurrent(worker, key)
		report, runErr := r.deps.run(ctx, target, sweep.IncludeClosure)
		if runErr != nil && ctx.Err() != nil {
			// Stopped mid-version: it has no verdict, so a resume tests it.
			r.finish(settle, &sweep, domain.SweepCancelled)
			return
		}
		if runErr != nil {
			sweep.Results[key] = string(domain.VerdictBlocked)
			addSweepError(&sweep, fmt.Sprintf("%s: %v", key, runErr))
		} else {
			sweep.Results[key] = string(report.Verdict)
		}
		if err := r.deps.repo.Save(ctx, sweep); err != nil {
			sweep.Errors = append(sweep.Errors, fmt.Sprintf("%s: save checkpoint: %v", key, err))
			r.finish(settle, &sweep, domain.SweepFailed)
			return
		}
	}
	r.setCurrent(worker, "")
	counts := countSweep(sweep)
	next := domain.SweepComplete
	switch {
	case counts.blocked > 0:
		next = domain.SweepBlocked
	case len(sweep.Errors) > 0 || counts.failed > 0:
		next = domain.SweepFailed
	}
	r.finish(settle, &sweep, next)
}

func addSweepError(sweep *domain.Sweep, message string) {
	if len(sweep.Errors) < sweepErrorCap {
		sweep.Errors = append(sweep.Errors, message)
	}
}

func (r *sweepRunner) finish(ctx context.Context, sweep *domain.Sweep, status domain.SweepStatus) {
	if err := sweep.TransitionStatus(status); err != nil {
		return
	}
	sweep.CompletedAt = time.Now().UTC()
	_ = r.deps.repo.Save(ctx, *sweep)
}

type sweepCounts struct{ passed, failed, blocked int }

func countSweep(sweep domain.Sweep) sweepCounts {
	var counts sweepCounts
	for _, verdict := range sweep.Results {
		switch domain.Verdict(verdict) {
		case domain.VerdictPassed:
			counts.passed++
		case domain.VerdictFailed:
			counts.failed++
		case domain.VerdictBlocked:
			counts.blocked++
		}
	}
	return counts
}

// sweepState is the one word for where a sweep stands. A sweep recorded as
// running with no worker is interrupted: the server that ran it is gone.
func (s sweepSnapshot) state() string {
	if s.Sweep.Status == domain.SweepRunning && !s.Alive {
		return sweepInterrupted
	}
	return string(s.Sweep.Status)
}

// failures names every version that did not pass cleanly, in a stable order.
func (s sweepSnapshot) failures() []string {
	out := []string{}
	for key, verdict := range s.Sweep.Results {
		if verdict == string(domain.VerdictFailed) || verdict == string(domain.VerdictBlocked) {
			out = append(out, strings.TrimSpace(key)+": "+verdict)
		}
	}
	sort.Strings(out)
	return out
}

func (s sweepSnapshot) toProto() *componenttestsv1.ComponentTestSweepStatus {
	counts := countSweep(s.Sweep)
	out := &componenttestsv1.ComponentTestSweepStatus{
		Id:              s.Sweep.ID,
		State:           s.state(),
		ComponentFilter: s.Sweep.ComponentFilter,
		IncludeClosure:  s.Sweep.IncludeClosure,
		Planned:         int32(s.Planned),
		Done:            int32(len(s.Sweep.Results)),
		Passed:          int32(counts.passed),
		Failed:          int32(counts.failed),
		Blocked:         int32(counts.blocked),
		Current:         s.Current,
		Failures:        s.failures(),
		Errors:          s.Sweep.Errors,
		StartedAt:       timestamppb.New(s.Sweep.StartedAt),
	}
	if !s.Sweep.CompletedAt.IsZero() {
		out.CompletedAt = timestamppb.New(s.Sweep.CompletedAt)
	}
	return out
}
