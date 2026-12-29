package resources

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"time"

	resourcecontrol "github.com/vrooli/vrooli/internal/resources/control"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/tuning"
)

// The runtime supervisor looks at every resource on an interval and keeps what
// it saw in the runtime registry. Everybody else reads that. Looking costs
// seconds; reading costs milliseconds.
const (
	// runningEngineInterval spaces looks at a managed service that runs.
	runningEngineInterval = 90 * time.Second
	// quietResourceInterval spaces looks at everything else: stopped services
	// and installed tools change when somebody changes them, and that is
	// recorded at once.
	quietResourceInterval = 10 * time.Minute
	// statusSweepConcurrency keeps the sweep from competing with real work.
	statusSweepConcurrency = 3
	// statusSweepPause is how often the sweep asks what is due.
	statusSweepPause = 5 * time.Second
	// lookAfterCancel bounds the last look when the caller has given up waiting.
	lookAfterCancel = 5 * time.Second
	// StatusStaleAfter is when a reader should say a state is old. The slowest
	// resource is looked at every ten minutes, so older means nobody is looking.
	StatusStaleAfter = 2 * quietResourceInterval
)

func (c *Controller) openRegistry(ctx context.Context, readOnly bool) (*scenarioruntime.SQLiteStore, error) {
	return scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: c.Home, ReadOnly: readOnly})
}

// EngineStates reads what is recorded. A registry that does not exist yet, or
// that the supervisor has not brought up to date, holds nothing: nobody has
// looked.
func (c *Controller) EngineStates(ctx context.Context) (map[string]scenarioruntime.EngineState, error) {
	path, err := scenarioruntime.DefaultDBPath(c.Home)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return map[string]scenarioruntime.EngineState{}, nil
	}
	store, err := c.openRegistry(ctx, true)
	if errors.Is(err, scenarioruntime.ErrRegistryOutdated) {
		return map[string]scenarioruntime.EngineState{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read last known states: %w", err)
	}
	defer store.Close()
	states, err := store.ListEngineStates(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]scenarioruntime.EngineState, len(states))
	for _, state := range states {
		out[state.Engine] = state
	}
	return out, nil
}

// LastKnownStatuses answers for every resource without asking any of them.
func (c *Controller) LastKnownStatuses(ctx context.Context) (StatusReport, error) {
	discovered, err := c.DiscoverReport()
	if err != nil {
		return StatusReport{}, err
	}
	states, err := c.EngineStates(ctx)
	if err != nil {
		return StatusReport{}, err
	}
	report := StatusReport{Items: make([]Status, 0, len(discovered.Items)), Failures: discovered.Failures}
	for _, item := range discovered.Items {
		state, known := states[item.Name]
		if !known {
			report.Items = append(report.Items, Status{Resource: item, StatusCode: resourcecontrol.StatusCodeNotObserved, Message: "not looked at yet"})
			continue
		}
		report.Items = append(report.Items, statusFromState(item, state))
	}
	return report, nil
}

func statusFromState(item Resource, state scenarioruntime.EngineState) Status {
	return Status{
		Resource: item, Installed: state.Installed, Running: state.Running, Healthy: state.Healthy, Serving: state.Serving,
		Health: state.Health, StatusCode: state.StatusCode, Message: state.Message, ProbeError: state.ProbeError,
		DeclaredMode: state.DeclaredMode, ObservedMode: state.ObservedMode, ModeDrift: state.ModeDrift, ModeReason: state.ModeReason,
		ObservedAt: state.ObservedAt,
	}
}

func stateFromStatus(status Status) scenarioruntime.EngineState {
	return scenarioruntime.EngineState{
		Engine: status.Resource.Name, Installed: status.Installed, Running: status.Running, Healthy: status.Healthy, Serving: status.Serving,
		Health: status.Health, StatusCode: status.StatusCode, Message: status.Message, ProbeError: status.ProbeError,
		DeclaredMode: status.DeclaredMode, ObservedMode: status.ObservedMode, ModeDrift: status.ModeDrift, ModeReason: status.ModeReason,
		ObservedAt: status.ObservedAt,
	}
}

type observationContextKey struct{}

// observationOnly reports whether a look is for the record. Such a look reads
// processes and health and does not audit the bytes of installed artifacts.
func observationOnly(ctx context.Context) bool {
	yes, _ := ctx.Value(observationContextKey{}).(bool)
	return yes
}

// observe looks at one resource now.
func (c *Controller) observe(ctx context.Context, item Resource) (scenarioruntime.EngineState, error) {
	return observeWith(ctx, item, func(ctx context.Context) (Status, error) {
		return c.resourceControl().StatusForResourceContext(ctx, item, false)
	})
}

// observeWith turns a look into a record. A look that fails is itself an
// observation: the resource is recorded as not answering, with the reason.
func observeWith(ctx context.Context, item Resource, look func(context.Context) (Status, error)) (scenarioruntime.EngineState, error) {
	startedAt := time.Now().UTC()
	status, err := look(context.WithValue(ctx, observationContextKey{}, true))
	if ctx.Err() != nil {
		return scenarioruntime.EngineState{}, ctx.Err()
	}
	if err != nil {
		status = Status{Resource: item, Installed: item.Exists, StatusCode: StatusCodeUnavailable, Message: "its state could not be read", ProbeError: err.Error(), ObservedAt: startedAt}
	}
	return stateFromStatus(status), nil
}

// recordAfterChange looks at a resource an operation has just changed. It
// outlives the caller's cancellation, because the change has happened. Failing
// to record is reported and never fails the operation.
func (c *Controller) recordAfterChange(ctx context.Context, item Resource, look func(context.Context) (Status, error)) {
	limit := tuning.ResourceControlTimeout()
	if ctx.Err() != nil {
		limit = min(limit, lookAfterCancel)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	defer cancel()
	err := func() error {
		state, err := observeWith(ctx, item, look)
		if err != nil {
			return err
		}
		store, err := c.openRegistry(ctx, false)
		if err != nil {
			return err
		}
		defer store.Close()
		return store.RecordEngineState(ctx, state)
	}()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: the new state of %s was not recorded: %v\n", item.Name, err)
	}
}

// waitUntilNotStopping lets a sleep that is under way finish before a start.
// Without a registry nothing can be putting it to sleep, so the start goes on.
func (c *Controller) waitUntilNotStopping(ctx context.Context, name string) error {
	store, err := c.openRegistry(ctx, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: start %s without the runtime registry: %v\n", name, err)
		return ctx.Err()
	}
	defer store.Close()
	for {
		err := store.RequireEngineAwake(ctx, name)
		if !errors.Is(err, scenarioruntime.ErrEngineStopping) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(time.Second):
		}
	}
}

// StatusSweep keeps the last known state of every resource. One runs per host,
// inside the runtime supervisor.
type StatusSweep struct {
	Store scenarioruntime.EngineStateRepository
	// Resources lists what to look at, and Observe looks at one.
	Resources func() ([]Resource, error)
	Observe   func(ctx context.Context, item Resource) (scenarioruntime.EngineState, error)
	Now       func() time.Time
	Logf      func(format string, args ...any)

	mu  sync.Mutex
	due map[string]time.Time
}

// NewStatusSweep returns the production sweep.
func (c *Controller) NewStatusSweep(store scenarioruntime.EngineStateRepository, logf func(string, ...any)) *StatusSweep {
	return &StatusSweep{Store: store, Resources: c.sweptResources, Observe: c.observe, Now: time.Now, Logf: logf}
}

// sweptResources is every resource that can be read. One broken file must not
// stop the others from being looked at.
func (c *Controller) sweptResources() ([]Resource, error) {
	report, err := c.DiscoverReport()
	return report.Items, err
}

// Run sweeps until its context ends.
func (s *StatusSweep) Run(ctx context.Context) error {
	for {
		if err := s.Once(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(statusSweepPause):
		}
	}
}

// Once looks at everything that is due and returns when all of it is recorded.
func (s *StatusSweep) Once(ctx context.Context) error {
	items, err := s.Resources()
	if err != nil {
		return fmt.Errorf("list resources: %w", err)
	}
	now := s.Now()
	slots := make(chan struct{}, statusSweepConcurrency)
	var wait sync.WaitGroup
	for _, item := range items {
		if !s.isDue(item.Name, now) {
			continue
		}
		select {
		case <-ctx.Done():
			wait.Wait()
			return ctx.Err()
		case slots <- struct{}{}:
		}
		wait.Go(func() {
			defer func() { <-slots }()
			s.look(ctx, item)
		})
	}
	wait.Wait()
	return ctx.Err()
}

func (s *StatusSweep) look(ctx context.Context, item Resource) {
	state, err := s.Observe(ctx, item)
	if err == nil {
		err = s.Store.RecordEngineState(ctx, state)
	}
	if err != nil {
		if ctx.Err() == nil {
			s.Logf("look at %s: %v", item.Name, err)
		}
		return
	}
	interval := quietResourceInterval
	if state.Running && item.Driver == manifestpkg.DriverManagedService {
		interval = runningEngineInterval
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.due[item.Name] = s.Now().Add(interval)
}

func (s *StatusSweep) isDue(name string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.due == nil {
		s.due = map[string]time.Time{}
	}
	return !now.Before(s.due[name])
}
