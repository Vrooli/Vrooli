package lifecycle

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/vrooli/vrooli/internal/lifecycle/transition"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestStartIntentIsTargetScoped(t *testing.T) {
	parent := StartOptions{stopFirst: true, restartAfterStop: true, reuseDependencyStateAfterStop: true, ForceLifecycle: true, ForceSetup: true, ForceSetupScenario: "parent", refreshDependency: true}
	child := clearDependencyOperationOwnership(parent)
	if got := startIntent(parent, forceSetupFor(parent, "parent")); got != transition.Restart {
		t.Fatal(got)
	}
	if got := startIntent(child, forceSetupFor(child, "child")); got != transition.Ensure || child.restartAfterStop || child.ForceLifecycle || child.reuseDependencyStateAfterStop {
		t.Fatalf("child inherited parent authority: %+v", child)
	}
	child.refreshDependency = true
	if got := startIntent(child, false); got != transition.RefreshDependency {
		t.Fatal(got)
	}
	if got := startIntent(child, true); got != transition.ForceSetup {
		t.Fatal(got)
	}
}

func TestUnverifiedOwnershipBlocksEveryReplacement(t *testing.T) {
	view := registryRuntimeView{Present: true, UnverifiedReason: "host evidence unavailable"}
	for _, intent := range []transition.Intent{transition.Ensure, transition.ForceSetup, transition.Restart, transition.RefreshDependency} {
		if got := transition.Decide(transition.Facts{Intent: intent, Presence: view.presence(), Readiness: transition.Unavailable, Freshness: transition.Stale}); got != transition.Block {
			t.Fatalf("%s: %s", intent, got)
		}
	}
}

func TestReuseUsesOneServingObservation(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	var probes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		probes.Add(1)
		_, _ = io.WriteString(w, `{"status":"healthy","readiness":true}`)
	}))
	defer server.Close()
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service:   scenario.ServiceMetadata{Name: "worker"},
		Lifecycle: scenario.Lifecycle{Health: &scenario.HealthConfig{Checks: []scenario.HealthCheck{{Name: "ready", Type: "http", Target: server.URL, Critical: true}}}},
	})
	store, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	seedRunningLease(t, t.Context(), store, "worker", "serving", "sha256:prior", scenarioruntime.SupervisionPolicyManaged)
	runner := newA38LifecycleRunner(t, root, home)
	result, err := runner.StartContext(t.Context(), "worker", StartOptions{})
	if err != nil || !result.AlreadyRunning || result.Freshness != transition.Stale || result.Health != "healthy" || probes.Load() != 1 {
		t.Fatalf("reuse with drift: probes=%d result=%+v error=%v", probes.Load(), result, err)
	}
	snapshot, err := store.GetHealthSnapshot(t.Context(), "serving")
	if err != nil || snapshot.Status != result.Health {
		t.Fatalf("recorded observation %+v, error=%v", snapshot, err)
	}
}
