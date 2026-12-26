package autoplace

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/vrooli/api-core/database"

	"personal-planner/internal/calendar"
	"personal-planner/internal/workspace"
)

// Workspaces lends each private workspace to a background job.
type Workspaces interface {
	ExistingKeys() ([]string, error)
	WithBackgroundWorkspace(ctx context.Context, key string, use func(*database.RoutedDB) error) error
}

// Runner decides when a workspace needs a placement pass. Every tick it reads
// a fingerprint of everything that affects placement (calendar.
// PlacementFingerprint). A pass runs when:
//   - the fingerprint differs from the last pass's and has held still for a
//     tick (debounced, so a burst of edits causes one pass);
//   - the owner's day rolled over since the last pass;
//   - the last pass is older than Sweep (time moved on: blocks whose time
//     passed move forward); or
//   - the workspace was never placed.
type Runner struct {
	Placer     Placer
	Workspaces Workspaces
	Logger     *log.Logger
	// Tick defaults to 2 seconds and Sweep to 10 minutes.
	Tick, Sweep time.Duration
	// Missing reports a workspace that disappeared between discovery and use.
	Missing error

	mu   sync.Mutex
	seen map[string]string
}

// Start runs the runner until the returned stop is called.
func (r *Runner) Start(parent context.Context) func() {
	tick := r.Tick
	if tick <= 0 {
		tick = 2 * time.Second
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(tick)
		defer ticker.Stop()
		for {
			r.Pass(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// Pass visits every workspace once.
func (r *Runner) Pass(ctx context.Context) {
	keys, err := r.Workspaces.ExistingKeys()
	if err != nil {
		r.Logger.Print("flexible placement: workspace discovery is unavailable")
		return
	}
	for _, key := range keys {
		if ctx.Err() != nil {
			return
		}
		err := r.Workspaces.WithBackgroundWorkspace(ctx, key, func(db *database.RoutedDB) error {
			return r.Visit(ctx, key, db)
		})
		if err != nil && (r.Missing == nil || !errors.Is(err, r.Missing)) && ctx.Err() == nil {
			r.Logger.Printf("flexible placement: a workspace pass will retry: %v", err)
		}
	}
}

// Visit runs a placement pass in one workspace when one is due.
func (r *Runner) Visit(ctx context.Context, key string, db database.SQLExecutor) error {
	due, err := r.due(ctx, key, db)
	if err != nil || !due {
		return err
	}
	_, err = r.Placer.Run(WithWorkspaceKey(ctx, key), db)
	if err == nil {
		r.remember(key, "")
	}
	return err
}

func (r *Runner) due(ctx context.Context, key string, db database.SQLExecutor) (bool, error) {
	state, err := calendar.ReadPlacementState(ctx, db)
	if err != nil {
		return false, err
	}
	now := r.Placer.Clock.Now()
	if state.PlacedAt.IsZero() {
		return true, nil
	}
	sweep := r.Sweep
	if sweep <= 0 {
		sweep = 10 * time.Minute
	}
	if now.Sub(state.PlacedAt) >= sweep {
		return true, nil
	}
	location, err := workspace.ReadTimezone(ctx, db, state.OwnerSubject)
	if err != nil {
		return false, err
	}
	if now.In(location).Format(time.DateOnly) != state.PlacedDay {
		return true, nil
	}
	fingerprint, err := calendar.PlacementFingerprint(ctx, db)
	if err != nil || fingerprint == state.Fingerprint {
		r.remember(key, fingerprint)
		return false, err
	}
	// Changed since the last pass: wait until it holds still for a tick.
	previous := r.remember(key, fingerprint)
	return previous == fingerprint, nil
}

// remember records the fingerprint seen for key and returns the previous one.
func (r *Runner) remember(key, fingerprint string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen == nil {
		r.seen = map[string]string{}
	}
	previous := r.seen[key]
	r.seen[key] = fingerprint
	return previous
}

type workspaceKey struct{}

// WithWorkspaceKey names the workspace a background pass or an app's call
// works in, for rules keyed by workspace (reminder coverage). An owner's own
// request carries its workspace in its identity instead.
func WithWorkspaceKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, workspaceKey{}, key)
}

// WorkspaceKey is the key WithWorkspaceKey recorded, or "".
func WorkspaceKey(ctx context.Context) string {
	key, _ := ctx.Value(workspaceKey{}).(string)
	return key
}
