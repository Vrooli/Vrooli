package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/tuning"
)

// terminateAndAwait signals every tracked process group, polls the tracked
// record PIDs, and escalates only when the terminate deadline expires. The
// process PID—not the group leader—is the exit condition so descendants that
// survive a leader signal cannot make teardown appear complete.
func (r *Runner) terminateAndAwait(ctx context.Context, records []process.Record, immediate bool) error {
	return r.terminateRegistered(ctx, records, immediate, runtimeRegistryStopSession{})
}

// Verify the entire process tree before changing registry state. A demand
// controller that won the claim in the meantime blocks admission.
func (r *Runner) terminateRegistered(ctx context.Context, records []process.Record, immediate bool, stop runtimeRegistryStopSession) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	tree, err := process.VerifyTeardownTree(records, func(record process.Record) bool {
		// Legacy and registry records share the owner maintenance rule.
		return immediate && isExecutionOwner(record.Scenario) && record.Step == "start-api"
	})
	if err != nil {
		return fmt.Errorf("inspect tracked process trees before teardown: %w", err)
	}
	if err := stop.admit(ctx); err != nil {
		return err
	}
	if len(records) == 0 {
		return nil
	}
	grace, force := teardownTerminatePolicy, teardownForcePolicy
	if immediate {
		grace, force = immediateTeardownPolicy, immediateForcePolicy
	}
	deps := r.runtimeDeps()
	signal := func(force bool) error {
		groups, err := tree.LiveGroups()
		if err != nil {
			return err
		}
		for _, group := range groups {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := deps.signalProcessGroup(group, force); err != nil {
				// A group that exited between inspection and signaling is done.
				live, checkErr := tree.LiveGroups()
				if checkErr != nil {
					return checkErr
				}
				if slices.Contains(live, group) {
					return fmt.Errorf("signal tracked process group %d: %w", group, err)
				}
			}
		}
		return nil
	}
	if err := signal(false); err != nil {
		return err
	}
	if err := r.awaitPIDs(ctx, tree.PIDs, grace); err != nil {
		if !errors.Is(err, ErrAwaitExpired) {
			return err
		}
		if err := signal(true); err != nil {
			return err
		}
		if err := r.awaitPIDs(ctx, tree.PIDs, force); err != nil {
			return fmt.Errorf("tracked processes did not exit after termination and force-kill: %w", err)
		}
	}
	for _, record := range records {
		r.releaseContainment(record.PID)
	}
	return nil
}

func (r *Runner) registerContainment(pid int, release func()) {
	if r == nil || pid <= 0 || release == nil {
		return
	}
	r.containmentMu.Lock()
	if r.containment == nil {
		r.containment = make(map[int]func())
	}
	r.containment[pid] = release
	r.containmentMu.Unlock()
}

func (r *Runner) releaseContainment(pid int) {
	if r == nil || pid <= 0 {
		return
	}
	r.containmentMu.Lock()
	release := r.containment[pid]
	delete(r.containment, pid)
	r.containmentMu.Unlock()
	if release != nil {
		release()
	}
}

func (r *Runner) awaitPIDs(ctx context.Context, pids []int, policy AwaitPolicy) error {
	return AwaitContext(ctx, r.awaitClock(), policy, func() (bool, error) {
		for _, pid := range pids {
			if r.runtimeDeps().isPIDRunning(pid) {
				return false, nil
			}
		}
		return true, nil
	})
}

func (r *Runner) terminatePIDs(ctx context.Context, pids []int) error {
	if ctx == nil {
		ctx = context.Background()
	}
	seen := make(map[int]struct{}, len(pids))
	unique := make([]int, 0, len(pids))
	for _, pid := range pids {
		if pid <= 0 {
			continue
		}
		if _, ok := seen[pid]; ok {
			continue
		}
		seen[pid] = struct{}{}
		unique = append(unique, pid)
		_ = r.runtimeDeps().signalPID(pid, false)
	}
	if len(unique) == 0 {
		return nil
	}
	if err := r.awaitPIDs(ctx, unique, teardownTerminatePolicy); err == nil {
		return nil
	}
	for _, pid := range unique {
		if r.runtimeDeps().isPIDRunning(pid) {
			_ = r.runtimeDeps().signalPID(pid, true)
		}
	}
	if err := r.awaitPIDs(ctx, unique, teardownForcePolicy); err != nil {
		// Orphan cleanup is defensive. The caller has already removed its own
		// registry state; retaining the historical best-effort contract is safer
		// than turning an unrelated listener into a failed scenario start.
		r.logWarn("Orphan listener did not exit before teardown policy", "error", err.Error(), "pids", unique)
	}
	return nil
}

func (r *Runner) waitForInstanceReleased(ctx context.Context, name, variant string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	item, err := r.loadScenarioVariant(name, "", variant)
	if err != nil {
		return err
	}
	return AwaitContext(ctx, r.awaitClock(), restartReleasePolicy, func() (bool, error) {
		view, lookupErr := r.lookupRegistryRuntime(ctx, item)
		if lookupErr != nil {
			// A missing/unavailable row cannot hold a claim visible to the next
			// start, so proceed. The stop path has already verified fixed ports.
			return true, nil
		}
		return !view.Authoritative, nil
	})
}

var (
	// Termination grace is a deadline, not a mandatory delay. A process that
	// exits on the first poll makes teardown return on that first observation.
	teardownTerminatePolicy = AwaitPolicy{Timeout: tuning.LifecycleTransitionTimeout(), Interval: tuning.LifecyclePollInterval()}
	teardownForcePolicy     = AwaitPolicy{Timeout: tuning.LifecycleTransitionTimeout(), Interval: tuning.LifecyclePollInterval()}
	immediateTeardownPolicy = AwaitPolicy{Timeout: 50 * time.Millisecond, Interval: tuning.LifecyclePollInterval()}
	// Explicit restart has crossed its interruption boundary. A force-killed
	// owner must not consume the full graceful transition budget and make
	// recovery miss its contract.
	immediateForcePolicy = AwaitPolicy{Timeout: time.Second, Interval: tuning.LifecyclePollInterval()}
	restartReleasePolicy = AwaitPolicy{Timeout: tuning.LifecycleTransitionTimeout(), Interval: tuning.LifecyclePollInterval()}
)
