package lifecycle

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func freshnessPolicyDecision(policy string) dependencyDecision {
	return dependencyDecision{
		policy:          scenario.DependencyStartupPolicyMustStart,
		freshnessPolicy: policy,
	}
}

func TestDependencySourceDriftKeepsServingOwner(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy string
		opts   StartOptions
	}{
		{name: "optional", policy: "optional"},
		{name: "implicit"},
		{name: "reuse_running", policy: scenario.DependencyFreshnessPolicyReuseRunning},
		{name: "explicit_restart", policy: scenario.DependencyFreshnessPolicyRestartWhenStale, opts: StartOptions{restartAfterStop: true}},
		{name: "agent_manager_explicit_restart", policy: scenario.DependencyFreshnessPolicyRestartWhenStale, opts: StartOptions{stopFirst: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, home := t.TempDir(), t.TempDir()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"status":"healthy","readiness":true}`)
			}))
			defer server.Close()
			manifest := scenario.ServiceManifest{
				Service:      scenario.ServiceMetadata{Name: "program-runtime"},
				Lifecycle:    scenario.Lifecycle{Health: &scenario.HealthConfig{Checks: []scenario.HealthCheck{{Name: "api", Type: "http", Target: server.URL, Critical: true}}}},
				Dependencies: scenario.Dependencies{Scenarios: map[string]scenario.Dependency{"agent-manager": {Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyTryStart}}},
			}
			writeLifecycleFixtureManifest(t, root, manifest)
			runner := newLifecycleRunnerForTest(t, root, home, nil)
			item, err := runner.loadScenario("program-runtime", "")
			if err != nil {
				t.Fatal(err)
			}
			identity, err := scenarioBuildIdentity(item)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(item.Path, "PRD.md"), []byte("new authored documentation"), 0o600); err != nil {
				t.Fatal(err)
			}
			host, err := runner.runtimeDeps().hostSession(t.Context(), home)
			if err != nil {
				t.Fatal(err)
			}
			store, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{HomeDir: home})
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			instance, err := store.CreateLease(t.Context(), scenarioruntime.Instance{Scenario: "program-runtime", Status: scenarioruntime.StatusRunning, BuildIdentity: identity, HostBootID: host.BootID}, scenarioruntime.DefaultHeartbeatTTL)
			if err != nil {
				t.Fatal(err)
			}
			dependency := scenario.Dependency{Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyTryStart}
			if tc.policy != "optional" {
				dependency.Required = true
				dependency.StartupPolicy = scenario.DependencyStartupPolicyMustStart
				dependency.FreshnessPolicy = tc.policy
			}
			consumer := scenario.Scenario{Slug: "agent-manager", Manifest: scenario.ServiceManifest{Dependencies: scenario.Dependencies{Scenarios: map[string]scenario.Dependency{"program-runtime": dependency}}}}
			session := newStartSession(t.Context()).childStack("agent-manager")
			failed, err := runner.ensureDependency(t.Context(), consumer, tc.opts, session, 0, "program-runtime", 1)
			if err != nil || failed != "" || !session.isReady("program-runtime") {
				t.Fatalf("healthy serving dependency was churned into its bootstrap cycle: failed=%s err=%v", failed, err)
			}
			instances, err := store.ListInstances(t.Context(), scenarioruntime.InstanceFilter{Scenario: "program-runtime"})
			if err != nil || len(instances) != 1 || instances[0].InstanceID != instance.InstanceID || instances[0].Status != scenarioruntime.StatusRunning || instances[0].BuildIdentity != identity {
				t.Fatalf("reuse replaced the serving owner or fabricated its build identity: %+v %v", instances, err)
			}
		})
	}
}

func TestDependencyBootstrapDefersOptionalAncestor(t *testing.T) {
	for _, required := range []bool{false, true} {
		name := "optional"
		if required {
			name = "required"
		}
		t.Run(name, func(t *testing.T) {
			// No AM manifest, API or registry is needed to defer this edge.
			// Requiring them would deadlock bootstrap before AM can serve its gate.
			runner := &Runner{Out: io.Discard, Err: io.Discard}
			item := scenario.Scenario{Slug: "program-runtime", Manifest: scenario.ServiceManifest{Dependencies: scenario.Dependencies{Scenarios: map[string]scenario.Dependency{"agent-manager": {Enabled: true, Required: required}}}}}
			session := newStartSession(t.Context()).childStack("agent-manager").childStack("program-runtime")
			failed, err := runner.ensureDependency(t.Context(), item, StartOptions{}, session, 0, "agent-manager", 1)
			if required {
				if err == nil || !strings.Contains(err.Error(), "circular scenario dependency") {
					t.Fatalf("required cycle accepted: %v", err)
				}
			} else if err != nil || failed != "agent-manager" {
				t.Fatalf("optional ancestor must defer without maintaining its owner: failed=%s err=%v", failed, err)
			}
		})
	}
}

func TestApplyFreshnessPolicyReuseRunningKeepsProcess(t *testing.T) {
	r := &Runner{Out: io.Discard, Err: io.Discard, Verbosity: VerbosityQuiet}
	dep := scenario.Scenario{Slug: "beta"}
	handled, err := r.applyDependencyFreshnessPolicy("alpha", dep,
		freshnessPolicyDecision(scenario.DependencyFreshnessPolicyReuseRunning),
		registryRuntimeView{}, []string{"main.go content changed"})
	if err != nil {
		t.Fatalf("applyDependencyFreshnessPolicy: %v", err)
	}
	if !handled {
		t.Fatal("reuse_running must keep the running process (handled=true)")
	}
}

func TestApplyFreshnessPolicyKeepsServingDependencyWhenPnpmCannotReuseItsStore(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	ui := filepath.Join(root, "scenarios", "beta", "ui")
	modules := filepath.Join(ui, "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, ".modules.yaml"), []byte("storeDir: /legacy/store/v3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	installLog := filepath.Join(root, "install.log")
	pnpm := "#!/bin/sh\n" +
		"if [ \"$1\" = store ]; then echo \"${npm_config_store_dir:-/current/store}/v10\"; exit 0; fi\n" +
		"echo installed >> " + installLog + "\n"
	if err := os.WriteFile(filepath.Join(bin, "pnpm"), []byte(pnpm), 0o755); err != nil {
		t.Fatal(err)
	}
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "beta"},
		Lifecycle: scenario.Lifecycle{Setup: scenario.Phase{Steps: []scenario.PhaseStep{{
			Name: "install-ui", Exec: []string{"pnpm", "install"}, CWD: "ui",
			Env: map[string]string{"PATH": bin + string(os.PathListSeparator) + os.Getenv("PATH")},
		}}}},
	})
	runner := newLifecycleRunnerForTest(t, root, home, nil)
	dep, err := runner.loadScenario("beta", "")
	if err != nil {
		t.Fatal(err)
	}
	store, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.CreateLease(t.Context(), scenarioruntime.Instance{Scenario: "beta", Status: scenarioruntime.StatusRunning}, scenarioruntime.DefaultHeartbeatTTL); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	runner.Out = &out

	handled, err := runner.applyDependencyFreshnessPolicy("alpha", dep,
		freshnessPolicyDecision(scenario.DependencyFreshnessPolicyRebuildOnly),
		registryRuntimeView{Instance: scenarioruntime.Instance{InstanceID: "beta-live", Status: scenarioruntime.StatusRunning}},
		[]string{"component ui install inputs changed"})
	if err != nil || !handled {
		t.Fatalf("a healthy serving dependency must be reused when pnpm cannot safely select its store: handled=%t err=%v\n%s", handled, err, out.String())
	}
	if _, err := os.Stat(installLog); !os.IsNotExist(err) {
		t.Fatalf("pnpm install must not run against the serving dependency: %v", err)
	}
	if _, err := os.Stat(filepath.Join(modules, ".modules.yaml")); err != nil {
		t.Fatalf("the serving dependency's node_modules must remain intact: %v", err)
	}
	if !strings.Contains(out.String(), "stale but reused per freshness_policy=reuse_running (pnpm store mismatch") {
		t.Fatalf("the lifecycle should explain why it preserved the serving dependency: %s", out.String())
	}
}

func TestApplyFreshnessPolicyRestartWhenStaleNoConsumersProceeds(t *testing.T) {
	home := t.TempDir()
	r := &Runner{Root: t.TempDir(), Home: home, Out: io.Discard, Err: io.Discard, Verbosity: VerbosityQuiet}
	dep := scenario.Scenario{Slug: "beta"}
	// Empty registry: no other live consumers, so restart_when_stale is NOT
	// degraded and the caller is told to proceed with the restart (handled=false).
	handled, err := r.applyDependencyFreshnessPolicy("alpha", dep,
		freshnessPolicyDecision(scenario.DependencyFreshnessPolicyRestartWhenStale),
		registryRuntimeView{Instance: scenarioruntime.Instance{InstanceID: "beta-1"}}, []string{"main.go content changed"})
	if err != nil {
		t.Fatalf("applyDependencyFreshnessPolicy: %v", err)
	}
	if handled {
		t.Fatal("restart_when_stale with no other consumers must proceed to restart (handled=false)")
	}
}

func TestApplyFreshnessPolicyArbitrationDegradesToRebuildOnly(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()

	// A live consumer (gamma) depends on beta. The dep (beta) itself has no
	// setup phase, so the degraded rebuild_only path is a no-op build that keeps
	// the process — we only assert it did NOT restart (handled=true).
	gamma := lifecycleFixtureManifest("gamma")
	gamma.Dependencies.Scenarios = map[string]scenario.Dependency{
		"beta": {Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart},
	}
	writeLifecycleFixtureManifest(t, root, gamma)

	ctx := context.Background()
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	if _, err := store.CreateInstance(ctx, scenarioruntime.Instance{Scenario: "gamma"}); err != nil {
		t.Fatalf("CreateInstance(gamma): %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close freshness test store: %v", err)
	}

	r := &Runner{Root: root, Home: home, Out: io.Discard, Err: io.Discard, Verbosity: VerbosityQuiet}
	// beta dep with an empty setup phase so rebuildDependencyArtifacts is a no-op.
	dep := scenario.Scenario{Slug: "beta", Manifest: scenario.ServiceManifest{Service: scenario.ServiceMetadata{Name: "beta"}}}

	handled, err := r.applyDependencyFreshnessPolicy("alpha", dep,
		freshnessPolicyDecision(scenario.DependencyFreshnessPolicyRestartWhenStale),
		registryRuntimeView{Instance: scenarioruntime.Instance{InstanceID: "beta-1"}}, []string{"main.go content changed"})
	if err != nil {
		t.Fatalf("applyDependencyFreshnessPolicy: %v", err)
	}
	if !handled {
		t.Fatal("arbitration must degrade restart_when_stale to rebuild_only when a live consumer exists (handled=true)")
	}
}

func TestApplyFreshnessPolicyArbitrationReusesWhenOwnerMaintenanceUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name   string
		busy   bool
		reason string
	}{
		{name: "owner admission open", reason: "execution owner admission open; serving stale build"},
		{name: "dependency lock busy", busy: true, reason: "dependency lock busy; serving stale build"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, home := t.TempDir(), t.TempDir()
			gamma := lifecycleFixtureManifest("gamma")
			gamma.Dependencies.Scenarios = map[string]scenario.Dependency{
				"agent-manager": {Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart},
			}
			writeLifecycleFixtureManifest(t, root, gamma)
			writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
				Service:   scenario.ServiceMetadata{Name: "agent-manager"},
				Lifecycle: scenario.Lifecycle{Setup: scenario.Phase{Steps: []scenario.PhaseStep{{Name: "setup-marker", Exec: []string{"bash", "-c", "printf setup >> setup.txt"}}}}},
			})
			store, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{HomeDir: home})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.CreateInstance(t.Context(), scenarioruntime.Instance{Scenario: "gamma"}); err != nil {
				t.Fatal(err)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
				deps.readOwnerMaintenance = func(context.Context, scenario.Scenario) (ownerMaintenanceStanding, error) {
					return ownerMaintenanceStanding{Closed: false}, nil
				}
			})
			capture := &captureSink{}
			runner.WithProgressSink(capture)
			var release func()
			if tc.busy {
				release, err = runner.acquireScenarioLock("agent-manager")
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			}
			dep := scenario.Scenario{Slug: "agent-manager", Manifest: scenario.ServiceManifest{Service: scenario.ServiceMetadata{Name: "agent-manager"}, Lifecycle: scenario.Lifecycle{Setup: scenario.Phase{Steps: []scenario.PhaseStep{{Name: "setup-marker", Exec: []string{"bash", "-c", "printf setup >> setup.txt"}}}}}}}
			handled, err := runner.applyDependencyFreshnessPolicy("alpha", dep,
				freshnessPolicyDecision(scenario.DependencyFreshnessPolicyRestartWhenStale),
				registryRuntimeView{Instance: scenarioruntime.Instance{InstanceID: "agent-manager-1"}}, []string{"build is stale"})
			if err != nil || !handled {
				t.Fatalf("stale owner was not safely reused: handled=%t err=%v", handled, err)
			}
			if len(capture.events) == 0 || capture.events[len(capture.events)-1].Policy != scenario.DependencyFreshnessPolicyReuseRunning || capture.events[len(capture.events)-1].Reason != tc.reason {
				t.Fatalf("unexpected stale-policy event: %+v", capture.events)
			}
		})
	}
}

func TestDependencyRefreshProtectsLeaseAfterEdgeRemoved(t *testing.T) {
	ctx := t.Context()
	root, home := t.TempDir(), t.TempDir()
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	seedDependencyDemand(t, ctx, store, "consumer", "dependency")
	r := newLifecycleRunnerForTest(t, root, home, nil)
	if r.dependencyHasOtherLiveConsumers(ctx, "dependency", scenario.Scenario{Slug: "consumer"}) {
		t.Fatal("own lease blocked refresh")
	}
	if !r.dependencyHasOtherLiveConsumers(ctx, "dependency", scenario.Scenario{Slug: "consumer", Variant: "shadow"}) {
		t.Fatal("another variant ignored live consumer lease")
	}
}
