package lifecycle

import (
	"errors"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/lifecycle/transition"
	"github.com/vrooli/vrooli/internal/network"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// Exercise the runner's registry and request adapters, separately from the
// portable decision replay. This is the SL1 characterization entry point.
func TestPlanStartDecisionTable(t *testing.T) {
	for _, tc := range []struct {
		view registryRuntimeView
		opts StartOptions
		want transition.Action
	}{
		{registryRuntimeView{}, StartOptions{}, transition.Launch},
		{registryRuntimeView{Present: true}, StartOptions{}, transition.Reconcile},
		{registryRuntimeView{Present: true, UnverifiedReason: "missing boot"}, StartOptions{}, transition.Block},
		{registryRuntimeView{Present: true, Authoritative: true}, StartOptions{}, transition.Reuse},
		{registryRuntimeView{Present: true, Authoritative: true}, StartOptions{stopFirst: true}, transition.Replace},
		{registryRuntimeView{Present: true, Authoritative: true}, StartOptions{ForceSetup: true}, transition.Replace},
		{registryRuntimeView{Present: true, Authoritative: true}, StartOptions{refreshDependency: true}, transition.Replace},
	} {
		facts := transition.Facts{Presence: tc.view.presence(), Intent: startIntent(tc.opts, forceSetupFor(tc.opts, "worker")), Readiness: transition.Serving, Freshness: transition.Stale}
		if got := transition.Decide(facts); got != tc.want {
			t.Errorf("%+v got %s want %s", facts, got, tc.want)
		}
	}
}

func TestStopTransitionOwnership(t *testing.T) {
	for _, tc := range []struct {
		name    string
		wantErr error
	}{
		{"explicit", nil},
		{"live-demand", nil},
		{"claimed", scenarioruntime.ErrDemandStopOwned},
		{"signaling", scenarioruntime.ErrDemandStopOwned},
		{"unknown-process", process.ErrOwnershipUnknown},
		{"missing-process-boot", process.ErrOwnershipUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			root, home := t.TempDir(), t.TempDir()
			writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{Service: scenario.ServiceMetadata{Name: "worker"}})
			store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			seedRunningLease(t, ctx, store, "worker", "owner", "build", scenarioruntime.SupervisionPolicyDemand)
			initial, err := store.GetInstance(ctx, "owner")
			if err != nil {
				t.Fatal(err)
			}
			expected := scenarioruntime.StatusStopped
			switch tc.name {
			case "claimed", "signaling":
				claimed, err := store.ClaimDemandStopCandidates(ctx, time.Now(), "idle")
				if err != nil || len(claimed) != 1 {
					t.Fatalf("claim: %+v %v", claimed, err)
				}
				if tc.name == "signaling" {
					if err := store.BeginDemandStop(ctx, initial.InstanceID, initial.Generation); err != nil {
						t.Fatal(err)
					}
				}
				expected = scenarioruntime.StatusStopping
			case "live-demand":
				seedDependencyDemand(t, ctx, store, "consumer", "worker")
			case "unknown-process", "missing-process-boot":
				bootID := "boot-test"
				if tc.name == "missing-process-boot" {
					bootID = ""
				}
				pid := 423131
				_, err := store.AddProcessRef(ctx, scenarioruntime.ProcessRef{InstanceID: initial.InstanceID, PID: &pid, Status: scenarioruntime.ProcessRefStatusRunning, HostBootID: bootID, ProcessID: "unknown", StartedAt: time.Now()})
				if err != nil {
					t.Fatal(err)
				}
				expected = scenarioruntime.StatusRunning
			}
			r := newA38LifecycleRunner(t, root, home)
			r.deps.readProcessEnv = func(int) (map[string]string, error) {
				if tc.name == "missing-process-boot" {
					t.Fatal("inspected an unbound PID before proving its boot identity")
				}
				return nil, errors.New("identity unavailable")
			}
			r.deps.signalPID = func(int, bool) error { t.Fatal("unexpected PID signal"); return nil }
			r.deps.signalProcessGroup = func(int, bool) error { t.Fatal("unexpected group signal"); return nil }
			err = r.StopContext(ctx, "worker", StopOptions{})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("stop: %v want %v", err, tc.wantErr)
			}
			got, err := store.GetInstance(ctx, "owner")
			if err != nil || got.Status != expected {
				t.Fatalf("runtime %+v err=%v want %s", got, err, expected)
			}
			op := latestStartOperation(t, home, "worker")
			if op.Operation != "stop" || !op.IsTerminal() || (tc.wantErr == nil) != (op.Status == scenarioruntime.StartOperationStatusSucceeded) {
				t.Fatalf("stop operation %+v", op)
			}
			if tc.name == "claimed" || tc.name == "signaling" {
				if _, err := r.StartContext(ctx, "worker", StartOptions{}); !errors.Is(err, scenarioruntime.ErrDemandStopOwned) {
					t.Fatalf("start bypassed pending demand stop: %v", err)
				}
				started, err := store.DemandStopStarted(ctx, initial.InstanceID, initial.Generation)
				if err != nil || started != (tc.name == "signaling") {
					t.Fatalf("claim changed: %t %v", started, err)
				}
			}
		})
	}
}

func TestStopDoesNotSignalUnverifiedListeners(t *testing.T) {
	r := &Runner{deps: lifecycleDeps{
		inspectPort: func(int) network.PortInspection { return listenerInspection(101, 202, 303) },
		readProcessEnv: func(pid int) (map[string]string, error) {
			switch pid {
			case 101:
				return managedListenerEnv("other", "live"), nil
			case 202:
				return nil, errors.New("unavailable")
			default:
				return map[string]string{}, nil
			}
		},
		signalPID: func(int, bool) error { t.Fatal("signal sent without ownership"); return nil },
	}}
	if err := r.killManagedScenarioListenersContext(t.Context(), map[int]struct{}{9000: {}}, scenarioruntime.InstanceKey{Scenario: "worker"}); err != nil {
		t.Fatal(err)
	}
}
