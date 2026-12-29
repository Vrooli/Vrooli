package lifecycle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliutil"

	"github.com/vrooli/vrooli/internal/network"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// TestRunnerStartShadowInstanceIsolatedFromLive is the unit-level form of the
// P1 spike gate: a live instance and a `@shadow` instance of the same scenario
// run concurrently on distinct ports as distinct registry instances, and
// stopping the shadow leaves the live instance and its port claims fully intact
// (the reap-sibling regression). It also proves the `name@variant` argument is
// equivalent to the `--instance` flag and that the variant-keyed advisory lock
// lets the two variants start without serializing into ErrScenarioBusy.
func TestRunnerStartShadowInstanceIsolatedFromLive(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	runner := newLifecycleRunnerForTest(t, root, home, nil)
	ctx := context.Background()

	liveRes, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("Start(alpha live): %v", err)
	}
	cleanupRunner(t, runner, "alpha", StopOptions{})

	// "alpha@shadow" must be exactly equivalent to passing --instance shadow.
	shadowRes, err := runner.Start("alpha@shadow", StartOptions{})
	if err != nil {
		t.Fatalf("Start(alpha@shadow): %v", err)
	}
	shadowStopped := false
	t.Cleanup(func() {
		if !shadowStopped {
			if err := runner.Stop("alpha", StopOptions{Variant: "shadow"}); err != nil {
				t.Errorf("Stop(alpha@shadow) during cleanup: %v", err)
			}
		}
	})

	// Distinct first-choice ports from the variant-aware CRC seed.
	if liveRes.AllocatedPorts["api"] == 0 || shadowRes.AllocatedPorts["api"] == 0 {
		t.Fatalf("missing api ports: live=%v shadow=%v", liveRes.AllocatedPorts, shadowRes.AllocatedPorts)
	}
	if liveRes.AllocatedPorts["api"] == shadowRes.AllocatedPorts["api"] {
		t.Fatalf("live and shadow share api port %d; expected distinct", liveRes.AllocatedPorts["api"])
	}

	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	liveInst := mustSingleRunningInstance(t, store, "alpha", scenarioruntime.DefaultVariant)
	shadowInst := mustSingleRunningInstance(t, store, "alpha", "shadow")
	if liveInst.InstanceID == shadowInst.InstanceID {
		t.Fatal("live and shadow resolved to the same registry instance")
	}
	if liveInst.Variant != scenarioruntime.DefaultVariant || shadowInst.Variant != "shadow" {
		t.Fatalf("variants = (%q, %q), want (live, shadow)", liveInst.Variant, shadowInst.Variant)
	}

	liveClaimsBefore := activeClaimCount(t, store, liveInst.InstanceID)
	if liveClaimsBefore == 0 {
		t.Fatal("live instance has no active port claims before shadow stop")
	}

	// The reap-sibling regression: stopping the shadow must NOT mark or release
	// the live instance's rows.
	if err := runner.Stop("alpha", StopOptions{Variant: "shadow"}); err != nil {
		t.Fatalf("Stop(alpha shadow): %v", err)
	}
	shadowStopped = true

	stillLive, err := store.GetInstance(ctx, liveInst.InstanceID)
	if err != nil {
		t.Fatalf("GetInstance(live): %v", err)
	}
	if stillLive.Status != scenarioruntime.StatusRunning {
		t.Fatalf("live status = %q after shadow stop, want running (reap-sibling)", stillLive.Status)
	}
	if got := activeClaimCount(t, store, liveInst.InstanceID); got != liveClaimsBefore {
		t.Fatalf("live active claims dropped from %d to %d after shadow stop (reap-sibling)", liveClaimsBefore, got)
	}

	stoppedShadow, err := store.GetInstance(ctx, shadowInst.InstanceID)
	if err != nil {
		t.Fatalf("GetInstance(shadow): %v", err)
	}
	if stoppedShadow.Status == scenarioruntime.StatusRunning {
		t.Fatalf("shadow status = %q after stop, want stopped", stoppedShadow.Status)
	}
}

func mustSingleRunningInstance(t *testing.T, store *scenarioruntime.SQLiteStore, scenario, variant string) scenarioruntime.Instance {
	t.Helper()
	instances, err := store.ListInstances(context.Background(), scenarioruntime.InstanceFilter{
		Scenario: scenario,
		Variant:  variant,
		Statuses: []string{scenarioruntime.StatusRunning},
	})
	if err != nil {
		t.Fatalf("ListInstances(%s@%s): %v", scenario, variant, err)
	}
	if len(instances) != 1 {
		t.Fatalf("running instances for %s@%s = %d, want exactly one", scenario, variant, len(instances))
	}
	return instances[0]
}

func activeClaimCount(t *testing.T, store *scenarioruntime.SQLiteStore, instanceID string) int {
	t.Helper()
	claims, err := store.ListPortClaims(context.Background(), scenarioruntime.PortClaimFilter{
		InstanceID: instanceID,
		Statuses:   scenarioruntime.ActivePortClaimStatuses(),
	})
	if err != nil {
		t.Fatalf("ListPortClaims(%s): %v", instanceID, err)
	}
	return len(claims)
}

// TestStopVariantLeavesLiveFixedPortListener is the stop-side twin of
// cleanupFixedPortOrphans' live-only rule. Stopping web-console@presentation
// killed live web-console's UI because the UI port is fixed in the manifest
// and the stop path cleaned every listener on it.
func TestStopVariantLeavesLiveFixedPortListener(t *testing.T) {
	const fixedUIPort = 36235
	const livePID = 4242

	for _, tc := range []struct {
		variant    string
		wantSignal bool
	}{
		{variant: "presentation", wantSignal: false},
		{variant: "", wantSignal: true},
	} {
		t.Run("variant="+tc.variant, func(t *testing.T) {
			root := t.TempDir()
			home := t.TempDir()
			manifest := lifecycleFixtureManifest("alpha")
			manifest.Ports["ui"] = scenario.Port{EnvVar: "UI_PORT", Port: intPtr(fixedUIPort)}
			writeLifecycleFixtureManifest(t, root, manifest)

			listening := true
			var signaled []int
			runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
				deps.readScenarioRecords = func(string, string) ([]process.Record, error) { return nil, nil }
				deps.inspectPort = func(port int) network.PortInspection {
					if port == fixedUIPort && listening {
						return listenerInspection(livePID)
					}
					return listenerInspection()
				}
				deps.readProcessEnv = func(int) (map[string]string, error) { return managedListenerEnv("alpha", "live"), nil }
				deps.listeningPIDs = func(port int) ([]int, error) {
					if port == fixedUIPort && listening {
						return []int{livePID}, nil
					}
					return nil, nil
				}
				deps.signalPID = func(pid int, _ bool) error {
					signaled = append(signaled, pid)
					listening = false
					return nil
				}
				deps.isPIDRunning = func(int) bool { return false }
			})

			if err := runner.cleanupScenarioRuntimeWithRegistryContext(context.Background(), "alpha", tc.variant, "", true, false, false); err != nil {
				t.Fatalf("cleanup(alpha@%s): %v", tc.variant, err)
			}
			if got := len(signaled) > 0; got != tc.wantSignal {
				t.Fatalf("alpha@%s stop signaled fixed-port listener = %v (%v), want %v", tc.variant, got, signaled, tc.wantSignal)
			}
		})
	}
}

// TestVariantBuildRefusedWhileLiveServesSharedOutputs covers the other half of
// the presentation-instance incident: starting web-console@presentation rebuilt
// the API binary and UI bundle in the working tree that live web-console serves.
func TestVariantBuildRefusedWhileLiveServesSharedOutputs(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")
	runner := newLifecycleRunnerForTest(t, root, home, nil)

	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("Start(alpha live): %v", err)
	}
	cleanupRunner(t, runner, "alpha", StopOptions{})

	_, err := runner.Start("alpha@presentation", StartOptions{ForceSetup: true})
	if err == nil {
		_ = runner.Stop("alpha", StopOptions{Variant: "presentation"})
		t.Fatal("variant rebuild was admitted while live alpha serves the shared build outputs")
	}
	if !strings.Contains(err.Error(), "cannot build safely alongside active instance(s) alpha") || !strings.Contains(err.Error(), "declared build outputs are not staged and distinct") {
		t.Fatalf("variant rebuild error = %v, want the precise output-overlap fence", err)
	}
	_ = runner.Stop("alpha", StopOptions{Variant: "presentation"})

	// With fresh outputs the variant needs no build and starts beside live.
	if _, err := runner.Start("alpha@presentation", StartOptions{}); err != nil {
		t.Fatalf("Start(alpha@presentation) with fresh outputs: %v", err)
	}
	if err := runner.Stop("alpha", StopOptions{Variant: "presentation"}); err != nil {
		t.Fatalf("Stop(alpha@presentation): %v", err)
	}
}

func TestVariantBuildAdmitsIndependentSourceTree(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeLifecycleFixture(t, root, "alpha")
	runner := newLifecycleRunnerForTest(t, root, home, nil)
	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatal(err)
	}
	cleanupRunner(t, runner, "alpha", StopOptions{})
	copyRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(copyRoot, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	item := scenario.Scenario{Slug: "alpha", Variant: "presentation", Path: copyRoot,
		Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{
			"api": {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api"}},
		}}}
	if err := runner.admitVariantBuild(context.Background(), item); err != nil {
		t.Fatalf("independent --path tree rejected: %v", err)
	}
	// A renamed source tree is not isolation if its build directory still
	// resolves into the serving source tree.
	if err := os.Remove(filepath.Join(copyRoot, "api")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "scenarios", "alpha"), filepath.Join(copyRoot, "api")); err != nil {
		t.Fatal(err)
	}
	if err := runner.admitVariantBuild(context.Background(), item); err == nil {
		t.Fatal("symlink into serving tree admitted")
	}
}

func TestDisposableInstanceStopRetryUsesOriginalVariantAndSource(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeLifecycleFixture(t, root, "alpha")
	source := filepath.Join(root, "scenarios", "alpha")
	runner := newLifecycleRunnerForTest(t, root, home, nil)

	variant := "workspace-0123456789abcdef0123456789abcdef"
	t.Cleanup(func() {
		if err := runner.Stop("alpha", StopOptions{Variant: variant, CustomPath: source}); err != nil {
			t.Errorf("cleanup disposable instance: %v", err)
		}
	})
	started, err := runner.Start("alpha", StartOptions{Variant: variant, CustomPath: source})
	if err != nil {
		t.Fatalf("Start disposable instance: %v", err)
	}
	if got := started.AllocatedPorts["api"]; got == 0 {
		t.Fatalf("disposable instance has no allocated API port: %v", started.AllocatedPorts)
	}

	stop := StopOptions{Variant: variant, CustomPath: source}
	if err := runner.Stop("alpha", stop); err != nil {
		t.Fatalf("first Stop: %v", err)
	}
	// Retrying cleanup after a lost acknowledgement is safe and targets the
	// same variant/source contract rather than the operator's live instance.
	if err := runner.Stop("alpha", stop); err != nil {
		t.Fatalf("retry Stop: %v", err)
	}
}

func TestWorkspaceSandboxVariantsClaimDistinctPortsAndLocks(t *testing.T) {
	rootA, rootB, home := t.TempDir(), t.TempDir(), t.TempDir()
	writeLifecycleFixture(t, rootA, "alpha")
	writeLifecycleFixture(t, rootB, "alpha")
	sourceA := filepath.Join(rootA, "scenarios", "alpha")
	sourceB := filepath.Join(rootB, "scenarios", "alpha")
	runner := newLifecycleRunnerForTest(t, rootA, home, nil)
	variantA := "wsb-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	variantB := "wsb-" + strings.ReplaceAll(uuid.NewString(), "-", "")

	a, err := runner.Start("alpha", StartOptions{Variant: variantA, CustomPath: sourceA})
	if err != nil {
		t.Fatalf("start sandbox A: %v", err)
	}
	cleanupRunner(t, runner, "alpha", StopOptions{Variant: variantA, CustomPath: sourceA})
	b, err := runner.Start("alpha", StartOptions{Variant: variantB, CustomPath: sourceB})
	if err != nil {
		t.Fatalf("start sandbox B: %v", err)
	}
	cleanupRunner(t, runner, "alpha", StopOptions{Variant: variantB, CustomPath: sourceB})
	if a.AllocatedPorts["api"] == 0 || b.AllocatedPorts["api"] == 0 || a.AllocatedPorts["api"] == b.AllocatedPorts["api"] {
		t.Fatalf("sandbox variants shared or missed API ports: A=%v B=%v", a.AllocatedPorts, b.AllocatedPorts)
	}
	if err := runner.Stop("alpha", StopOptions{Variant: variantA, CustomPath: sourceA}); err != nil {
		t.Fatalf("stop sandbox A: %v", err)
	}
	store, err := scenarioruntime.NewSQLiteStore(context.Background(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("open runtime store: %v", err)
	}
	defer store.Close()
	if instance := mustSingleRunningInstance(t, store, "alpha", variantB); instance.Variant != variantB {
		t.Fatalf("sandbox B instance after A stop = %+v", instance)
	}
}

// TestApplyVariantDependenciesPublishesFollowList covers the #4 routing switch:
// a non-live instance publishes the list discovery reads, a live instance
// refuses it, and an undeclared dependency is rejected before start.
func TestApplyVariantDependenciesPublishesFollowList(t *testing.T) {
	item := scenario.Scenario{
		Slug:    "web-console",
		Variant: "presentation",
		Manifest: scenario.ServiceManifest{Dependencies: scenario.Dependencies{Scenarios: map[string]scenario.Dependency{
			"vrooli-bridge": {}, "audio-tools": {},
		}}},
	}

	envVars := map[string]string{}
	if err := applyVariantDependencies(item, []string{"audio-tools", "vrooli-bridge"}, envVars); err != nil {
		t.Fatalf("applyVariantDependencies: %v", err)
	}
	if got := envVars[cliutil.EnvVariantDependencies]; got != "audio-tools,vrooli-bridge" {
		t.Fatalf("published follow list = %q", got)
	}

	if err := applyVariantDependencies(item, []string{"integration-hub"}, map[string]string{}); err == nil {
		t.Error("undeclared dependency was accepted")
	}

	live := item
	live.Variant = "live"
	if err := applyVariantDependencies(live, []string{"audio-tools"}, map[string]string{}); err == nil {
		t.Error("live instance accepted a variant dependency list")
	}

	empty := map[string]string{}
	if err := applyVariantDependencies(item, nil, empty); err != nil || len(empty) != 0 {
		t.Errorf("no list should publish nothing: err=%v env=%v", err, empty)
	}
}

func TestIndependentBuildRejectsEscapingOutputsAndInstallTrees(t *testing.T) {
	for _, mode := range []string{"absolute-output", "install-link", "dangling-build-link", "unknown-serving-root"} {
		t.Run(mode, func(t *testing.T) {
			root, serving := t.TempDir(), t.TempDir()
			if err := os.Mkdir(filepath.Join(root, "api"), 0o755); err != nil {
				t.Fatal(err)
			}
			component := scenario.Component{Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api"}}
			switch mode {
			case "absolute-output":
				component.Build.Output = filepath.Join(serving, "api")
			case "install-link":
				if err := os.Symlink(serving, filepath.Join(root, "api", "node_modules")); err != nil {
					t.Fatal(err)
				}
			case "dangling-build-link":
				if err := os.Remove(filepath.Join(root, "api")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(serving, "missing"), filepath.Join(root, "api")); err != nil {
					t.Fatal(err)
				}
			case "unknown-serving-root":
				serving = ""
			}
			item := scenario.Scenario{Slug: "alpha", Variant: "presentation", Path: root, Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{"api": component}}}
			if isolatedVariantBuild(item, serving, "live", t.TempDir(), false) {
				t.Fatal("unsafe independent build admitted")
			}
		})
	}
}

func TestVariantBuildCanUseDistinctOutputsInTheSharedSourceTree(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"go.mod": "module alpha\n", "go.sum": ""} {
		if err := os.WriteFile(filepath.Join(root, "api", name), []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	component := scenario.Component{Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/bin/{scenario}-{variant}"}}
	if err := recordInstallDigest(root, root, component, builderRegistry["go_module"]); err != nil {
		t.Fatal(err)
	}
	item := scenario.Scenario{Slug: "alpha", Variant: "shadow", Path: root, Manifest: scenario.ServiceManifest{
		Components: map[string]scenario.Component{
			"api": component,
		},
	}}
	if !isolatedVariantBuild(item, root, "live", root, false) {
		t.Fatal("distinct staged per-variant artifacts were rejected")
	}
	if isolatedVariantBuild(item, root, "live", root, true) {
		t.Fatal("force setup was admitted while another variant serves the shared dependency tree")
	}
	if isolatedVariantBuild(item, root, "shadow", root, false) {
		t.Fatal("variant was admitted with its own outputs as the serving instance")
	}

	item.Manifest.Components["api"] = scenario.Component{Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api"}}
	if isolatedVariantBuild(item, root, "live", root, false) {
		t.Fatal("default shared output was admitted alongside a serving variant")
	}
}

func TestVariantBuildAllowsMissingGoInstallStateButRejectsUnsafeInstall(t *testing.T) {
	t.Run("go module download is safe with staged output", func(t *testing.T) {
		root := t.TempDir()
		apiRoot := filepath.Join(root, "api")
		if err := os.MkdirAll(apiRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, value := range map[string]string{"go.mod": "module alpha\n", "go.sum": ""} {
			if err := os.WriteFile(filepath.Join(apiRoot, name), []byte(value), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		component := scenario.Component{Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/bin/{scenario}-{variant}"}}
		item := scenario.Scenario{Slug: "alpha", Variant: "lab", Path: root, Manifest: scenario.ServiceManifest{
			Components: map[string]scenario.Component{"api": component},
		}}
		needed, reason, err := installNeeded(root, root, component, builderRegistry["go_module"])
		if err != nil || !needed || reason != "install digest missing" {
			t.Fatalf("installNeeded = (%t, %q, %v), want missing install digest", needed, reason, err)
		}
		if !isolatedVariantBuild(item, root, "live", root, false) {
			t.Fatal("missing go mod download marker blocked a distinct staged variant build")
		}
	})

	t.Run("pnpm install remains unsafe", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "ui"), 0o755); err != nil {
			t.Fatal(err)
		}
		component := scenario.Component{Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui", Output: "ui/dist-{variant}/index.html"}}
		item := scenario.Scenario{Slug: "alpha", Variant: "lab", Path: root, Manifest: scenario.ServiceManifest{
			Components: map[string]scenario.Component{"ui": component},
		}}
		reason := isolatedVariantBuildReason(item, root, "live", root, false)
		if reason == "" {
			t.Fatal("missing pnpm install state was admitted beside a serving variant")
		}
		if !strings.Contains(reason, "component ui requires an install") || !strings.Contains(reason, "shared dependency tree safely") {
			t.Fatalf("isolation reason = %q, want the unsafe UI install cause", reason)
		}
	})
}

func TestVariantBuildAdmissionAllowsFreshDependenciesAndDistinctArtifacts(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeLifecycleFixture(t, root, "alpha")
	runner := newLifecycleRunnerForTest(t, root, home, nil)
	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("Start(alpha live): %v", err)
	}
	cleanupRunner(t, runner, "alpha", StopOptions{})

	sourceRoot := filepath.Join(root, "scenarios", "alpha")
	apiDir := filepath.Join(sourceRoot, "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"go.mod": "module alpha\n", "go.sum": ""} {
		if err := os.WriteFile(filepath.Join(apiDir, name), []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	component := scenario.Component{Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/bin/{scenario}-{variant}"}}
	if err := recordInstallDigest(root, sourceRoot, component, builderRegistry["go_module"]); err != nil {
		t.Fatal(err)
	}
	item := scenario.Scenario{Slug: "alpha", Variant: "presentation", Path: sourceRoot, Manifest: scenario.ServiceManifest{
		Components: map[string]scenario.Component{"api": component},
	}}
	if err := runner.admitVariantBuild(context.Background(), item); err != nil {
		t.Fatalf("distinct variant output was refused: %v", err)
	}
	if err := runner.admitVariantBuild(context.Background(), item, true); err == nil {
		t.Fatal("force setup was admitted while the live variant serves shared build dependencies")
	}
}

func TestStopPathCannotStopDifferentLiveDirectory(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeLifecycleFixture(t, root, "alpha")
	runner := newLifecycleRunnerForTest(t, root, home, nil)
	started, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cleanupRunner(t, runner, "alpha", StopOptions{})
	other := t.TempDir()
	writeLifecycleFixture(t, other, "alpha")
	err = runner.Stop("alpha", StopOptions{CustomPath: filepath.Join(other, "scenarios", "alpha")})
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("wrong-path stop returned %v", err)
	}
	store, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	mustSingleRunningInstance(t, store, "alpha", "live")
	if !network.CaptureTCPListenerPorts().Listening(started.AllocatedPorts["api"]).Listening {
		t.Fatal("wrong-path stop interrupted live API")
	}
	alias := filepath.Join(other, "alias")
	if err := os.Symlink(filepath.Join(root, "scenarios", "alpha"), alias); err != nil {
		t.Fatal(err)
	}
	if err := runner.Stop("alpha", StopOptions{CustomPath: alias}); err != nil {
		t.Fatalf("same directory through symlink: %v", err)
	}
}
