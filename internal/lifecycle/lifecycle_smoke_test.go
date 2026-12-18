//nolint:goconst // test data deliberately reuses stable health fixtures.
package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/lifecycle/transition"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestRunnerStartStopRestart(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}

	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	var logs bytes.Buffer
	originalDefault := slog.Default()
	logger, _ := logx.New(logx.Options{Component: "vrooli", Writer: &logs, Format: logx.FormatJSON})
	slog.SetDefault(logger)
	t.Cleanup(func() { slog.SetDefault(originalDefault) })
	runner := newNativeFixtureRunner(t, root, home, io.Discard, logger)
	// An assertion or a partially successful Start must not leave a detached
	// fixture alive after TempDir removes its registry and executable paths.
	cleanupRunner(t, runner, "alpha", StopOptions{})

	start, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if start.Health != "healthy" {
		t.Fatalf("health = %q, want healthy", start.Health)
	}
	records, err := process.ReadScenarioRecords(home, "alpha")
	if err != nil {
		t.Fatalf("ReadScenarioRecords: %v", err)
	}
	live := process.LiveRecords(records)
	if len(live) != 1 {
		t.Fatalf("expected 1 live record after start, got %#v", live)
	}
	firstPID := live[0].PID

	setupNeeded, _, err := runner.SetupNeeded(start.Scenario, false)
	if err != nil {
		t.Fatalf("SetupNeeded after start: %v", err)
	}
	if setupNeeded {
		t.Fatalf("expected setup to be current after start")
	}

	restarted, err := runner.Restart("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("Restart: %v", err)
	}
	if restarted.Health != "healthy" {
		t.Fatalf("restart health = %q, want healthy", restarted.Health)
	}
	records, err = process.ReadScenarioRecords(home, "alpha")
	if err != nil {
		t.Fatalf("ReadScenarioRecords after restart: %v", err)
	}
	live = process.LiveRecords(records)
	if len(live) != 1 {
		t.Fatalf("expected 1 live record after restart, got %#v", live)
	}
	if live[0].PID == firstPID {
		t.Fatalf("expected new PID after restart, still %d", firstPID)
	}

	if err := runner.Stop("alpha", StopOptions{}); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	records, err = process.ReadScenarioRecords(home, "alpha")
	if err != nil {
		t.Fatalf("ReadScenarioRecords after stop: %v", err)
	}
	if len(process.LiveRecords(records)) != 0 {
		t.Fatalf("expected no live records after stop: %#v", records)
	}
	if !strings.Contains(logs.String(), `"msg":"Scenario start completed"`) {
		t.Fatalf("expected structured start log, got %q", logs.String())
	}
	if !strings.Contains(logs.String(), `"msg":"Scenario stop completed"`) {
		t.Fatalf("expected structured stop log, got %q", logs.String())
	}
	if !strings.Contains(logs.String(), `"scenario":"alpha"`) {
		t.Fatalf("expected scenario attribute in logs, got %q", logs.String())
	}
}

func TestFixtureRestartIgnoresFenceFromSharedProcessHome(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}

	sharedHome := t.TempDir()
	t.Setenv("VROOLI_HOME", sharedHome)
	sharedState := filepath.Join(sharedHome, "fixture-maintenance", "alpha.json")
	const foreignFence = `{"operation_id":"foreign-fixture-restart","closed":true,"drained":true}`
	if err := os.MkdirAll(filepath.Dir(sharedState), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, sharedState, foreignFence)

	root, runtimeHome := t.TempDir(), t.TempDir()
	writeLifecycleFixture(t, root, "alpha")
	runner := newLifecycleRunnerForTest(t, root, runtimeHome, nil)
	cleanupRunner(t, runner, "alpha", StopOptions{})
	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := runner.Restart("alpha", StartOptions{}); err != nil {
		t.Fatalf("Restart read another fixture's fence: %v", err)
	}
	if got := readFile(t, sharedState); got != foreignFence {
		t.Fatalf("restart changed another fixture's fence: %s", got)
	}
	var reopened struct {
		OperationID string `json:"operation_id"`
		Closed      bool   `json:"closed"`
		Drained     bool   `json:"drained"`
	}
	statePath := filepath.Join(root, ".vrooli", "fixture-maintenance", "live", "alpha.json")
	if err := json.Unmarshal([]byte(readFile(t, statePath)), &reopened); err != nil {
		t.Fatal(err)
	}
	owner := latestStartOperation(t, runtimeHome, "alpha")
	if reopened.OperationID == "" || reopened.OperationID != owner.FenceOperationID || reopened.Closed || reopened.Drained {
		t.Fatalf("fixture state after restart = %+v, want open admission for owned fence %q", reopened, owner.FenceOperationID)
	}
}

type restartOrderEngagementResolver struct{ events *[]string }

func (r *restartOrderEngagementResolver) Engagement(string) (EngagementInfo, bool, error) {
	*r.events = append(*r.events, "engagement")
	return EngagementInfo{}, false, nil
}

type restartOrderSink struct{ events *[]string }

func (s *restartOrderSink) Publish(event ProgressEvent) {
	if event.Kind == EventStopStarted {
		*s.events = append(*s.events, "stop")
	}
}

// liveScenarioPID returns the PID of the single live process of a scenario.
func liveScenarioPID(t *testing.T, home, name string) int {
	t.Helper()
	records, err := process.ReadScenarioRecords(home, name)
	if err != nil {
		t.Fatalf("ReadScenarioRecords(%s): %v", name, err)
	}
	live := process.LiveRecords(records)
	if len(live) != 1 {
		t.Fatalf("expected one live %s process, got %#v", name, live)
	}
	return live[0].PID
}

// O14: an explicit restart resolves its source layout and builds its
// replacement before it stops the running instance, as a stale replacement
// does, so a failed build leaves the old instance serving.
func TestRestartBuildsBeforeStoppingAndKeepsServingOnBuildFailure(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}
	root, home := t.TempDir(), t.TempDir()
	writeLifecycleFixture(t, root, "alpha")
	runner := newLifecycleRunnerForTest(t, root, home, nil)
	events := []string{}
	runner.Engagements = &restartOrderEngagementResolver{events: &events}
	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("initial start: %v", err)
	}
	cleanupRunner(t, runner, "alpha", StopOptions{})
	before := liveScenarioPID(t, home, "alpha")

	// A broken source: the replacement build fails.
	mainGo := filepath.Join(root, "scenarios", "alpha", "api", "main.go")
	original, err := os.ReadFile(mainGo)
	if err != nil {
		t.Fatal(err)
	}
	testkitgo.WriteFile(t, mainGo, "package main\n\nfunc main() { undefinedSymbol() }\n")
	events = events[:0]
	runner.WithProgressSink(&restartOrderSink{events: &events})
	_, err = runner.Restart("alpha", StartOptions{})
	if err == nil || !strings.Contains(err.Error(), "was not stopped") {
		t.Fatalf("restart with a broken build: %v", err)
	}
	if slices.Contains(events, "stop") {
		t.Fatalf("a failed replacement build stopped the running instance: %v", events)
	}
	if after := liveScenarioPID(t, home, "alpha"); after != before {
		t.Fatalf("running instance replaced despite the failed build: pid %d -> %d", before, after)
	}

	// Fixed source: the restart builds first, then stops, then serves the
	// new build.
	testkitgo.WriteFile(t, mainGo, string(original)+"\nvar rebuilt = true\n")
	events = events[:0]
	result, err := runner.Restart("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("restart after fix: %v", err)
	}
	if result.Health != "healthy" {
		t.Fatalf("restart health = %q", result.Health)
	}
	stop := slices.Index(events, "stop")
	if stop < 1 || events[0] != "engagement" {
		t.Fatalf("restart ordering = %v, want layout resolution and build before the stop", events)
	}
	if after := liveScenarioPID(t, home, "alpha"); after == before {
		t.Fatalf("restart did not replace the instance (pid %d)", after)
	}
}

func TestAgentManagerRestartKeepsServingWhenReplacementBuildFails(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}
	root, home := t.TempDir(), t.TempDir()
	writeLifecycleFixture(t, root, "agent-manager")
	runner := newLifecycleRunnerForTest(t, root, home, nil)
	if _, err := runner.Start("agent-manager", StartOptions{}); err != nil {
		t.Fatal(err)
	}
	cleanupRunner(t, runner, "agent-manager", StopOptions{})
	before := liveScenarioPID(t, home, "agent-manager")
	mainGo := filepath.Join(root, "scenarios", "agent-manager", "api", "main.go")
	testkitgo.WriteFile(t, mainGo, "package main\n\nfunc main() { undefinedSymbol() }\n")
	events := []string{}
	runner.WithProgressSink(&restartOrderSink{events: &events})
	if _, err := runner.Restart("agent-manager", StartOptions{}); err == nil {
		t.Fatal("broken replacement unexpectedly built")
	}
	if slices.Contains(events, "stop") {
		t.Fatalf("failed replacement stopped the execution owner: %v", events)
	}
	if after := liveScenarioPID(t, home, "agent-manager"); after != before {
		t.Fatalf("serving owner changed after failed build: %d -> %d", before, after)
	}
}

func TestSetupNeededDetectsUpdatedSources(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}

	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	runner := newNativeFixtureRunner(t, root, home, io.Discard)

	cleanupRunner(t, runner, "alpha", StopOptions{})
	result, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Make a real content change to a source input. The content-fingerprint
	// engine marks stale on changed content (not a bare mtime touch — a touch
	// with identical content is intentionally fresh under the new engine).
	sourcePath := filepath.Join(root, "scenarios", "alpha", "api", "handler.go")
	testkitgo.WriteFile(t, sourcePath, "package main\n\nvar changed = true\n")
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(sourcePath, future, future); err != nil {
		t.Fatalf("chtimes %s: %v", sourcePath, err)
	}

	setupNeeded, reasons, err := runner.SetupNeeded(result.Scenario, false)
	if err != nil {
		t.Fatalf("SetupNeeded: %v", err)
	}
	if !setupNeeded {
		t.Fatalf("expected setup to be needed after changing source content")
	}
	if len(reasons) == 0 {
		t.Fatalf("expected setup reasons to be populated")
	}

	before := liveScenarioPID(t, home, "alpha")
	reuse, err := runner.Start("alpha", StartOptions{})
	if err != nil || !reuse.AlreadyRunning || reuse.Freshness != transition.Stale || len(reuse.FreshnessReasons) == 0 || reuse.RuntimeInstanceID != result.RuntimeInstanceID || liveScenarioPID(t, home, "alpha") != before {
		t.Fatalf("ordinary start after drift: result=%+v error=%v", reuse, err)
	}
	op := latestStartOperation(t, home, "alpha")
	if !slices.ContainsFunc(op.Steps(), func(step scenarioruntime.StartOperationStep) bool {
		return step.Name == scenarioruntime.StartStepRuntimeIdentity && step.Evidence["action"] == "reuse" && step.Evidence["freshness"] == "stale" && step.Evidence["freshness_reason"] != ""
	}) {
		t.Fatalf("missing durable drift receipt: %+v", op.Steps())
	}
	if needed, _, err := runner.SetupNeeded(result.Scenario, false); err != nil || !needed {
		t.Fatalf("reuse built changed sources: needed=%t err=%v", needed, err)
	}
	if _, err := runner.Restart("alpha", StartOptions{}); err != nil {
		t.Fatal(err)
	}
	if needed, _, err := runner.SetupNeeded(result.Scenario, false); err != nil || needed || liveScenarioPID(t, home, "alpha") == before {
		t.Fatalf("explicit restart did not deploy: needed=%t err=%v", needed, err)
	}

	if err := runner.Stop("alpha", StopOptions{}); err != nil {
		t.Fatalf("Stop(alpha): %v", err)
	}
}

func TestManifestGoFlagsKeepHealthyStartAndRestartFresh(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}
	t.Setenv("GOFLAGS", "")
	root, home := t.TempDir(), t.TempDir()
	manifest := lifecycleFixtureManifest("alpha")
	manifest.Environment = map[string]string{"GOFLAGS": "-tags=manifest_fixture"}
	writeLifecycleFixtureManifest(t, root, manifest)
	runner := newNativeFixtureRunner(t, root, home, io.Discard)
	cleanupRunner(t, runner, "alpha", StopOptions{})

	_, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("first Start: %v", err)
	}
	binary := filepath.Join(root, "scenarios", "alpha", "api", "mock-api")
	before, err := os.Stat(binary)
	if err != nil {
		t.Fatalf("stat built component: %v", err)
	}
	firstPID := liveScenarioPID(t, home, "alpha")

	reused, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("reuse Start: %v", err)
	}
	if !reused.AlreadyRunning || liveScenarioPID(t, home, "alpha") != firstPID {
		t.Fatalf("manifest-tagged healthy instance was not reused: reused=%t pid=%d firstPID=%d", reused.AlreadyRunning, liveScenarioPID(t, home, "alpha"), firstPID)
	}

	if _, err := runner.Restart("alpha", StartOptions{}); err != nil {
		t.Fatalf("Restart: %v", err)
	}
	after, err := os.Stat(binary)
	if err != nil {
		t.Fatalf("stat component after restart: %v", err)
	}
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Fatalf("fresh manifest-tagged artifact was rebuilt: before=%v/%d after=%v/%d", before.ModTime(), before.Size(), after.ModTime(), after.Size())
	}
	if liveScenarioPID(t, home, "alpha") == firstPID {
		t.Fatal("explicit restart did not replace the process")
	}
}

func TestFreshnessQueryDoesNotAllocateOrClaimPorts(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	root, home := t.TempDir(), t.TempDir()
	manifest := lifecycleFixtureManifest("alpha")
	manifest.Ports["api"] = scenario.Port{EnvVar: "API_PORT", Port: &port}
	manifest.Environment = map[string]string{"GOFLAGS": "-tags=manifest_fixture"}
	writeLifecycleFixtureManifest(t, root, manifest)
	runner, err := NewRunner(root, home, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	if _, err := runner.FreshnessInputsByName("alpha", ""); err != nil {
		t.Fatalf("freshness query with occupied fixed port: %v", err)
	}
	store, err := runner.runtimeDeps().runtimeRegistry(context.Background(), home)
	if err != nil {
		t.Fatalf("open runtime registry: %v", err)
	}
	defer store.Close()
	claims, err := store.ListPortClaims(context.Background(), scenarioruntime.PortClaimFilter{})
	if err != nil {
		t.Fatalf("list port claims after freshness query: %v", err)
	}
	if len(claims) != 0 {
		t.Fatalf("read-only freshness query created runtime port claims: %+v", claims)
	}
}

func TestRunnerStartStartsRequiredDependencies(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}

	root := t.TempDir()
	home := t.TempDir()

	// Mutually exclusive variants can bind the same identity probe. A
	// recursive start must select the live profile before checking bindings.
	beta := lifecycleFixtureManifest("beta")
	beta.Profiles = map[string]scenario.ComponentProfile{
		"default": {Components: []string{"api"}, Ports: []string{"api"}},
	}
	for _, variant := range []string{"lab", "preview"} {
		name := variant + "-api"
		component := beta.Components["api"]
		component.Build.Output = "api/" + name
		component.Build.SourceIdentitySymbol = "main.Build"
		component.Run.Argv = []string{"{{bin." + name + "}}"}
		beta.Components[name] = component
		beta.Profiles[variant] = scenario.ComponentProfile{Components: []string{name}, Ports: []string{"api"}}
	}
	writeLifecycleFixtureManifest(t, root, beta)
	alpha := lifecycleFixtureManifest("alpha")
	alpha.Dependencies.Scenarios = map[string]scenario.Dependency{
		"beta": {Required: true},
	}
	writeLifecycleFixtureManifest(t, root, alpha)

	runner := newNativeFixtureRunner(t, root, home, io.Discard)

	cleanupRunner(t, runner, "alpha", StopOptions{})
	cleanupRunner(t, runner, "beta", StopOptions{})

	result, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(result.FailedDependencies) != 0 {
		t.Fatalf("unexpected failed dependencies: %#v", result.FailedDependencies)
	}

	for _, name := range []string{"alpha", "beta"} {
		records, err := process.ReadScenarioRecords(home, name)
		if err != nil {
			t.Fatalf("ReadScenarioRecords(%s): %v", name, err)
		}
		if len(process.LiveRecords(records)) != 1 {
			t.Fatalf("expected %s to be running, records=%#v", name, records)
		}
	}
}

func TestNestedStaleDependencyRestartOwnsFenceAndPreservesParentProgress(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("VROOLI_HOME", home)
	writeLifecycleFixture(t, root, "beta")
	alpha := lifecycleFixtureManifest("alpha")
	alpha.Dependencies.Scenarios = map[string]scenario.Dependency{"beta": {Required: true}}
	writeLifecycleFixtureManifest(t, root, alpha)
	runner := newNativeFixtureRunner(t, root, home, io.Discard)
	cleanupRunner(t, runner, "alpha", StopOptions{})
	cleanupRunner(t, runner, "beta", StopOptions{})
	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("Start(alpha): %v", err)
	}
	initialChild := latestStartOperation(t, home, "beta")

	// ForceSetup makes both the consumer and its running dependency stale. The
	// explicit force request authorizes replacement of required dependency beta
	// while it still serves its lifecycle maintenance provider.
	if _, err := runner.Start("alpha", StartOptions{ForceSetup: true}); err != nil {
		t.Fatalf("Start(alpha, ForceSetup): %v", err)
	}
	parent := latestStartOperation(t, home, "alpha")
	child := latestStartOperation(t, home, "beta")
	if parent.Status != scenarioruntime.StartOperationStatusSucceeded || child.Status != scenarioruntime.StartOperationStatusSucceeded {
		t.Fatalf("nested start records parent=%+v child=%+v; want both succeeded", parent, child)
	}
	if parent.OperationID == child.OperationID {
		t.Fatalf("parent and dependency operation IDs collide: %q", parent.OperationID)
	}
	if child.OperationID == initialChild.OperationID {
		t.Fatalf("nested dependency replacement reused its prior operation ID %q", child.OperationID)
	}
	if parent.FenceOperationID == "" || child.FenceOperationID == "" {
		t.Fatalf("expected both parent and nested dependency fences linked; parent=%+v child=%+v", parent, child)
	}
	if parent.FenceOperationID == child.FenceOperationID || parent.OperationID == parent.FenceOperationID || child.OperationID == child.FenceOperationID {
		t.Fatalf("operation/fence identities are not independently linked: parent=%q/%q child=%q/%q", parent.OperationID, parent.FenceOperationID, child.OperationID, child.FenceOperationID)
	}
	if got := stepStatuses(parent)[startStepDependencies]; got != scenarioruntime.StartStepDone || parent.DependencyCurrent != "" {
		t.Fatalf("parent dependency progress = status %q current %q; want completed dependency step", got, parent.DependencyCurrent)
	}
	if got := stepStatuses(child)[startStepProviderFence]; got != scenarioruntime.StartStepDone {
		t.Fatalf("child provider fence step = %q, want done (steps=%v)", got, stepStatuses(child))
	}
}

func TestRunnerStartReusesHealthyDependencyWhenOnlyCLICheckWouldBeStale(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}

	root := t.TempDir()
	home := t.TempDir()

	beta := lifecycleFixtureManifest("beta")
	beta.CLI = &scenario.CLIConfig{
		Enabled: true,
		Command: "beta",
		Adapter: scenario.CLIAdapterConfig{
			Kind:      "go_module",
			ModuleDir: "cli",
		},
		SourceBuild: &scenario.CLISourceBuildConfig{Kind: "go_module"},
		Freshness:   &scenario.CLIFreshnessCheck{Inputs: []string{"cli/**", ".vrooli/service.json"}},
	}
	writeLifecycleFixtureManifest(t, root, beta)

	alpha := lifecycleFixtureManifest("alpha")
	alpha.Dependencies.Scenarios = map[string]scenario.Dependency{
		"beta": {Required: true},
	}
	writeLifecycleFixtureManifest(t, root, alpha)

	runner := newNativeFixtureRunner(t, root, home, io.Discard)

	cleanupRunner(t, runner, "alpha", StopOptions{})
	cleanupRunner(t, runner, "beta", StopOptions{})

	startedBeta, err := runner.Start("beta", StartOptions{})
	if err != nil {
		t.Fatalf("Start(beta): %v", err)
	}
	if startedBeta.Health != "healthy" {
		t.Fatalf("beta health = %q, want healthy", startedBeta.Health)
	}

	betaRecords, err := process.ReadScenarioRecords(home, "beta")
	if err != nil {
		t.Fatalf("ReadScenarioRecords(beta): %v", err)
	}
	betaLive := process.LiveRecords(betaRecords)
	if len(betaLive) != 1 {
		t.Fatalf("expected beta to have one live process, got %#v", betaLive)
	}
	originalBetaPID := betaLive[0].PID

	startedAlpha, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("Start(alpha): %v", err)
	}
	if startedAlpha.Health != "healthy" {
		t.Fatalf("alpha health = %q, want healthy", startedAlpha.Health)
	}

	betaRecords, err = process.ReadScenarioRecords(home, "beta")
	if err != nil {
		t.Fatalf("ReadScenarioRecords(beta) after alpha start: %v", err)
	}
	betaLive = process.LiveRecords(betaRecords)
	if len(betaLive) != 1 {
		t.Fatalf("expected beta to keep one live process, got %#v", betaLive)
	}
	if betaLive[0].PID != originalBetaPID {
		t.Fatalf("expected beta dependency to be reused, pid changed from %d to %d", originalBetaPID, betaLive[0].PID)
	}
}

func TestListeningPIDsDetectsLiveListener(t *testing.T) {
	if _, err := exec.LookPath("lsof"); err != nil {
		t.Skip("lsof is not installed")
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer listener.Close()

	port := listener.Addr().(*net.TCPAddr).Port
	found := false
	for attempt := 0; attempt < 10; attempt++ {
		pids, err := listeningPIDs(port)
		if err != nil {
			t.Fatalf("listeningPIDs: %v", err)
		}
		for _, pid := range pids {
			if pid == os.Getpid() {
				found = true
				break
			}
		}
		if found {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !found {
		t.Fatalf("expected current pid %d to own listener on port %d", os.Getpid(), port)
	}
}
func TestRestartPreservesServingInstanceWhenPreparedArtifactsDrift(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}
	root, home := t.TempDir(), t.TempDir()
	manifest := lifecycleFixtureManifest("alpha")
	src := filepath.Join(root, "scenarios", "alpha", "api", "main.go")
	edit := filepath.Join(root, "editor-input")
	// The last setup step models an editor save after this component built.
	// An in-build consistency check cannot see that subsequent change.
	manifest.Lifecycle.Setup.Steps = []scenario.PhaseStep{{
		Name: "fixture-save", Exec: []string{"cp", edit, src},
	}}
	writeLifecycleFixtureManifest(t, root, manifest)
	original, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	testkitgo.WriteFile(t, edit, string(original))
	runner := newLifecycleRunnerForTest(t, root, home, nil)
	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatal(err)
	}
	cleanupRunner(t, runner, "alpha", StopOptions{})
	before := liveScenarioPID(t, home, "alpha")
	testkitgo.WriteFile(t, edit, "package main\nfunc main(){ unavailable() }\n")
	_, err = runner.Restart("alpha", StartOptions{ForceSetup: true})
	if after := liveScenarioPID(t, home, "alpha"); after != before {
		t.Fatalf("edit interrupted running instance %d -> %d (restart result %v)", before, after, err)
	}
	if err == nil || !strings.Contains(err.Error(), "was not stopped") {
		t.Fatalf("expected an actionable pre-stop rejection, got %v", err)
	}
}
