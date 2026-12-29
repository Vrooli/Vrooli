//nolint:goconst // test data deliberately reuses stable scenario fixtures.
package lifecycle

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostreqkit"

	"github.com/vrooli/cli-core/cliutil"
	platform "github.com/vrooli/platform-go"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	credentialauthority "github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/hostsession"
	"github.com/vrooli/vrooli/internal/network"
	testpackage "github.com/vrooli/vrooli/internal/packagegov/packagegovtest"
	"github.com/vrooli/vrooli/internal/ports"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/projectstate"
	"github.com/vrooli/vrooli/internal/resources"
	resourcecontrol "github.com/vrooli/vrooli/internal/resources/control"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	resourcemanifest "github.com/vrooli/vrooli/internal/resources/manifest"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/runtimesupervisor"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/values"
)

// AI_CHECK: GO_MIGRATION_TEST_QUALITY=9 | LAST: 2026-04-13

// newNativeFixtureRunner keeps production process management, supervision,
// containment and compiler checks. Only build capacity comes from the fixture.
func newNativeFixtureRunner(t *testing.T, root, home string, stdout io.Writer, logger ...*slog.Logger) *Runner {
	t.Helper()
	runner, err := NewRunner(root, home, stdout, io.Discard, logger...)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.buildAdmissionFactory = fixtureBuildAdmission
	return runner
}

func newLifecycleRunnerForTest(t *testing.T, root, home string, mutate func(*lifecycleDeps), logger ...*slog.Logger) *Runner {
	t.Helper()
	deps := defaultLifecycleDeps()
	// Unit fixtures own process/log behavior, not a real native service scope.
	// Native probes construct their production runner explicitly.
	deps.adoptIntoScope = func(platform.AdoptSpec) (platform.ScopeRef, string, error) {
		return platform.ScopeRef{}, platform.MethodNone, nil
	}
	// Stub host-requirement enforcement by default so tests don't need a root
	// manifest on disk. Tests exercising the enforcement hook override this.
	deps.enforceHostRequirements = func(context.Context, vrooliruntime.Options) (hostreqkit.Report, error) {
		return hostreqkit.Report{}, nil
	}
	if mutate != nil {
		mutate(&deps)
	}
	runner, err := newRunnerWithDeps(root, home, io.Discard, io.Discard, deps, logger...)
	if err != nil {
		t.Fatalf("newRunnerWithDeps: %v", err)
	}
	runner.buildAdmissionFactory = fixtureBuildAdmission
	return runner
}

func newRunnerForEnsureResourceFailure(t *testing.T, root, home, failure string) *Runner {
	t.Helper()
	return newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.resourceStatus = func(_ context.Context, name string, _ bool) (resourcecontrol.Status, error) {
			healthy := true
			return resourcecontrol.Status{Resource: resources.Resource{Name: name}, Running: true, Healthy: &healthy}, nil
		}
		deps.resourceManifest = func(_ string) (resourcemanifest.ResourceManifest, error) {
			return resourcemanifest.ResourceManifest{
				Capabilities: resourcemanifest.ResourceManifestCapabilities{SupportsEnsure: true},
			}, nil
		}
		deps.runResourceCLI = func(_ context.Context, _ string, _ []string, _, _ io.Writer) error {
			return errors.New(failure)
		}
	})
}

func newRunnerForUnavailableResource(t *testing.T, root, home string, now *time.Time) *Runner {
	t.Helper()
	return newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.resourceStatus = func(_ context.Context, name string, fast bool) (resourcecontrol.Status, error) {
			return resourcecontrol.Status{Resource: resources.Resource{Name: name}, Running: false, StatusCode: resourcecontrol.StatusCodeUnavailable}, nil
		}
		deps.runResource = func(_ context.Context, name string, args []string, stdout, stderr io.Writer) error {
			return nil
		}
		deps.now = func() time.Time { return *now }
		deps.sleep = func(d time.Duration) { *now = now.Add(resourceReadyPolicy.Timeout) }
	})
}

func intPtr(value int) *int {
	return &value
}

type fakeHostNode struct {
	modTime time.Time
	mode    os.FileMode
	data    []byte
}

type fakeHostProbe struct {
	nodes    map[string]fakeHostNode
	lookPath map[string]string
	env      map[string]string
	home     string
}

func newFakeHostProbe() *fakeHostProbe {
	return &fakeHostProbe{
		nodes:    map[string]fakeHostNode{},
		lookPath: map[string]string{},
		env:      map[string]string{},
		home:     "/home/tester",
	}
}

func (p *fakeHostProbe) addDir(path string, modTime time.Time) {
	p.nodes[filepath.Clean(path)] = fakeHostNode{modTime: modTime, mode: os.ModeDir | 0o755}
}

func (p *fakeHostProbe) addFile(path string, modTime time.Time, mode os.FileMode, data []byte) {
	p.nodes[filepath.Clean(path)] = fakeHostNode{modTime: modTime, mode: mode, data: append([]byte(nil), data...)}
}

func (p *fakeHostProbe) deps() hostProbeDeps {
	return hostProbeDeps{
		stat:        p.stat,
		readFile:    p.readFile,
		lookPath:    p.lookup,
		getenv:      p.getenv,
		userHomeDir: p.userHomeDir,
		walkDir:     p.walkDir,
	}
}

func (p *fakeHostProbe) stat(path string) (os.FileInfo, error) {
	node, ok := p.nodes[filepath.Clean(path)]
	if !ok {
		return nil, os.ErrNotExist
	}
	return fakeFileInfo{name: filepath.Base(path), node: node}, nil
}

func (p *fakeHostProbe) readFile(path string) ([]byte, error) {
	node, ok := p.nodes[filepath.Clean(path)]
	if !ok || node.mode.IsDir() {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), node.data...), nil
}

func (p *fakeHostProbe) lookup(name string) (string, error) {
	path, ok := p.lookPath[name]
	if !ok {
		return "", exec.ErrNotFound
	}
	return path, nil
}

func (p *fakeHostProbe) getenv(key string) string {
	return p.env[key]
}

func (p *fakeHostProbe) userHomeDir() (string, error) {
	return p.home, nil
}

func (p *fakeHostProbe) walkDir(root string, walkFn fs.WalkDirFunc) error {
	root = filepath.Clean(root)
	if _, ok := p.nodes[root]; !ok {
		return os.ErrNotExist
	}
	paths := make([]string, 0, len(p.nodes))
	for path := range p.nodes {
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	for _, path := range paths {
		node := p.nodes[path]
		entry := fakeDirEntry{name: filepath.Base(path), node: node}
		if err := walkFn(path, entry, nil); err != nil {
			return err
		}
	}
	return nil
}

type fakeFileInfo struct {
	name string
	node fakeHostNode
}

func (f fakeFileInfo) Name() string       { return f.name }
func (f fakeFileInfo) Size() int64        { return int64(len(f.node.data)) }
func (f fakeFileInfo) Mode() os.FileMode  { return f.node.mode }
func (f fakeFileInfo) ModTime() time.Time { return f.node.modTime }
func (f fakeFileInfo) IsDir() bool        { return f.node.mode.IsDir() }
func (f fakeFileInfo) Sys() any           { return nil }

type fakeDirEntry struct {
	name string
	node fakeHostNode
}

func (d fakeDirEntry) Name() string      { return d.name }
func (d fakeDirEntry) IsDir() bool       { return d.node.mode.IsDir() }
func (d fakeDirEntry) Type() fs.FileMode { return fs.FileMode(d.node.mode) }
func (d fakeDirEntry) Info() (fs.FileInfo, error) {
	return fakeFileInfo(d), nil
}

func TestRunPhaseDetailedReportsUndefinedPhase(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WritePortRegistry(t, root, nil)
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
	})

	runner, err := NewRunner(root, home, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	result, err := runner.RunPhaseDetailed("alpha", "setup", PhaseOptions{})
	if err != nil {
		t.Fatalf("RunPhaseDetailed: %v", err)
	}
	if result.Defined {
		t.Fatalf("result.Defined = %v, want false", result.Defined)
	}
	if result.Status != PhaseExecutionUndefined {
		t.Fatalf("result.Status = %q, want %q", result.Status, PhaseExecutionUndefined)
	}
}

func TestRunPhaseSetupPreservesServingOwnerAndDoesNotCleanupFixedPort(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	apiPort, uiPort := 15452, 20453
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
		Ports: map[string]scenario.Port{
			"api": {EnvVar: "API_PORT", Port: &apiPort},
			"ui":  {EnvVar: "UI_PORT", Port: &uiPort},
		},
		Lifecycle: scenario.Lifecycle{Setup: scenario.Phase{Steps: []scenario.PhaseStep{{
			Name: "setup-marker", Exec: []string{"bash", "-c", "printf setup > setup.txt"},
		}}}},
	})

	ctx := context.Background()
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	instance, err := store.CreateInstance(ctx, scenarioruntime.Instance{
		InstanceID: "alpha-live", Scenario: "alpha", Variant: "live", Status: scenarioruntime.StatusRunning,
	})
	if err != nil {
		store.Close()
		t.Fatalf("CreateInstance: %v", err)
	}
	for _, ref := range []scenarioruntime.ProcessRef{
		{RefID: "api-ref", InstanceID: instance.InstanceID, PID: intPtr(5101), ProcessID: "vrooli.develop.alpha.start-api", Step: "start-api", Status: WaitVerdictRunning},
		{RefID: "ui-ref", InstanceID: instance.InstanceID, PID: intPtr(5102), ProcessID: "vrooli.develop.alpha.start-ui", Step: "start-ui", Status: WaitVerdictRunning},
	} {
		if _, err := store.AddProcessRef(ctx, ref); err != nil {
			store.Close()
			t.Fatalf("AddProcessRef(%s): %v", ref.RefID, err)
		}
	}
	for _, claim := range []scenarioruntime.PortClaim{
		{ClaimID: "api-claim", InstanceID: instance.InstanceID, Scenario: "alpha", Variant: "live", PortName: "api", EnvVar: "API_PORT", Port: apiPort},
		{ClaimID: "ui-claim", InstanceID: instance.InstanceID, Scenario: "alpha", Variant: "live", PortName: "ui", EnvVar: "UI_PORT", Port: uiPort},
	} {
		if _, err := store.AcquirePortClaim(ctx, claim); err != nil {
			store.Close()
			t.Fatalf("AcquirePortClaim(%s): %v", claim.ClaimID, err)
		}
		if _, err := store.BindPortClaim(ctx, claim.ClaimID); err != nil {
			store.Close()
			t.Fatalf("BindPortClaim(%s): %v", claim.ClaimID, err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close seed registry: %v", err)
	}

	inspectCalls := 0
	var signaled []int
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.inspectPort = func(port int) network.PortInspection {
			inspectCalls++
			if port != apiPort && port != uiPort {
				t.Fatalf("inspectPort(%d), want one of fixed ports %d or %d", port, apiPort, uiPort)
			}
			if port == apiPort {
				return network.PortInspection{Inspection: network.ListenerInspection{Available: true, Tool: "fixture"}}
			}
			return network.PortInspection{
				Inspection: network.ListenerInspection{Available: true, Tool: "fixture"},
				Listeners:  []network.PortListener{{PID: 5102}},
			}
		}
		deps.readProcessEnv = func(int) (map[string]string, error) {
			return map[string]string{
				"VROOLI_LIFECYCLE_MANAGED": "true",
				"VROOLI_SCENARIO":          "alpha",
				"VROOLI_VARIANT":           "live",
			}, nil
		}
		deps.signalPID = func(pid int, _ bool) error {
			signaled = append(signaled, pid)
			return nil
		}
		deps.isPIDRunning = func(int) bool { return false }
	})
	if _, err := runner.RunPhaseDetailed("alpha", "setup", PhaseOptions{}); err != nil {
		t.Fatalf("RunPhaseDetailed(setup): %v", err)
	}
	if inspectCalls != 0 || len(signaled) != 0 {
		t.Fatalf("standalone setup inspected/signaled fixed-port listener: inspect calls=%d signaled=%v", inspectCalls, signaled)
	}

	store, err = scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("reopen registry: %v", err)
	}
	defer store.Close()
	instances, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{Scenario: "alpha"})
	if err != nil {
		t.Fatalf("ListInstances: %v", err)
	}
	refs, err := store.ListProcessRefs(ctx, instance.InstanceID)
	if err != nil {
		t.Fatalf("ListProcessRefs: %v", err)
	}
	claims, err := store.ListPortClaims(ctx, scenarioruntime.PortClaimFilter{InstanceID: instance.InstanceID})
	if err != nil {
		t.Fatalf("ListPortClaims: %v", err)
	}
	if len(instances) != 1 || instances[0].InstanceID != instance.InstanceID || instances[0].Status != scenarioruntime.StatusRunning {
		t.Fatalf("serving runtime instance changed during setup: %#v", instances)
	}
	if len(refs) != 2 || len(claims) != 2 {
		t.Fatalf("serving owner references changed during setup: process refs=%#v port claims=%#v", refs, claims)
	}
	refPIDs := make(map[string]int, len(refs))
	for _, ref := range refs {
		if ref.PID != nil {
			refPIDs[ref.RefID] = *ref.PID
		}
	}
	if refPIDs["api-ref"] != 5101 || refPIDs["ui-ref"] != 5102 {
		t.Fatalf("serving process refs changed during setup: %#v", refs)
	}
	claimPorts := make(map[string]int, len(claims))
	for _, claim := range claims {
		if claim.Status != scenarioruntime.ClaimStatusBound {
			t.Fatalf("serving port claim %q status changed to %q", claim.ClaimID, claim.Status)
		}
		claimPorts[claim.ClaimID] = claim.Port
	}
	if claimPorts["api-claim"] != apiPort || claimPorts["ui-claim"] != uiPort {
		t.Fatalf("serving port claims changed during setup: %#v", claims)
	}
}

func TestStartStillCleansStaleFixedPortListenerAfterArbitration(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	uiPort := 20454
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
		Ports:   map[string]scenario.Port{"ui": {EnvVar: "UI_PORT", Port: &uiPort}},
	})
	var signaled []int
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.inspectPort = func(port int) network.PortInspection {
			if port != uiPort {
				t.Fatalf("inspectPort(%d), want fixed UI port %d", port, uiPort)
			}
			return network.PortInspection{
				Inspection: network.ListenerInspection{Available: true, Tool: "fixture"},
				Listeners:  []network.PortListener{{PID: 5301}},
			}
		}
		deps.readProcessEnv = func(int) (map[string]string, error) {
			return map[string]string{
				"VROOLI_LIFECYCLE_MANAGED": "true",
				"VROOLI_SCENARIO":          "alpha",
				"VROOLI_VARIANT":           "live",
			}, nil
		}
		deps.signalPID = func(pid int, _ bool) error {
			signaled = append(signaled, pid)
			return nil
		}
		deps.isPIDRunning = func(int) bool { return false }
	})
	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("Start(alpha): %v", err)
	}
	if len(signaled) != 1 || signaled[0] != 5301 {
		t.Fatalf("start path did not clean stale fixed-port listener: signaled=%v", signaled)
	}
}

func TestExecutePhaseDetailedReplaysTailToErrOnFailure(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WritePortRegistry(t, root, nil)
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
		Lifecycle: scenario.Lifecycle{
			Setup: scenario.Phase{
				Steps: []scenario.PhaseStep{
					{Name: "noisy-fail", Exec: []string{"bash", "-c", "echo 'alpha line'; echo 'beta line'; echo 'gamma line'; exit 3"}},
				},
			},
		},
	})

	var stderr bytes.Buffer
	runner, err := NewRunner(root, home, io.Discard, &stderr)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner = runner.WithVerbosity(VerbosityNormal)

	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	_, err = runner.ExecutePhaseDetailed(item, "setup", map[string]string{}, io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected phase to fail")
	}
	replay := stderr.String()
	for _, line := range []string{"alpha line", "beta line", "gamma line"} {
		if !strings.Contains(replay, line) {
			t.Errorf("stderr missing replay line %q: %q", line, replay)
		}
	}
	if !strings.Contains(replay, "full log:") {
		t.Errorf("stderr missing log pointer: %q", replay)
	}
}

func TestExecutePhaseDetailedSkipsReplayAtVerbose(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WritePortRegistry(t, root, nil)
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
		Lifecycle: scenario.Lifecycle{
			Setup: scenario.Phase{
				Steps: []scenario.PhaseStep{
					{Name: "noisy-fail", Exec: []string{"bash", "-c", "echo 'zeta line'; exit 3"}},
				},
			},
		},
	})

	var stderr bytes.Buffer
	runner, err := NewRunner(root, home, io.Discard, &stderr)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner = runner.WithVerbosity(VerbosityVerbose)

	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	_, err = runner.ExecutePhaseDetailed(item, "setup", map[string]string{}, io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected phase to fail")
	}
	if strings.Contains(stderr.String(), "full log:") {
		t.Errorf("verbose mode should not replay (tool stdout already teed): %q", stderr.String())
	}
}

func TestExecutePhaseDetailedWrapsStepFailuresWithContext(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WritePortRegistry(t, root, nil)
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
		Lifecycle: scenario.Lifecycle{
			Setup: scenario.Phase{
				Steps: []scenario.PhaseStep{
					{Name: "explode", Exec: []string{"bash", "-c", "exit 7"}},
				},
			},
		},
	})

	runner, err := NewRunner(root, home, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	result, err := runner.ExecutePhaseDetailed(item, "setup", map[string]string{}, io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected wrapped phase error")
	}
	if result.Defined != true {
		t.Fatalf("result = %+v", result)
	}
	var phaseErr *PhaseStepError
	if !errors.As(err, &phaseErr) {
		t.Fatalf("expected PhaseStepError, got %T", err)
	}
	if phaseErr.Scenario != "alpha" || phaseErr.Phase != "setup" || phaseErr.Step != "explode" {
		t.Fatalf("phaseErr = %+v", phaseErr)
	}
	if phaseErr.ExitCode() != 7 {
		t.Fatalf("phaseErr.ExitCode() = %d, want 7", phaseErr.ExitCode())
	}
	logPath, logErr := process.ScenarioLifecycleLogPath(home, "alpha")
	if logErr != nil {
		t.Fatalf("ScenarioLifecycleLogPath: %v", logErr)
	}
	if !strings.Contains(phaseErr.Error(), logPath) {
		t.Fatalf("phaseErr.Error() = %q", phaseErr.Error())
	}
}

func TestStartTrackedProcessImmediateExitIncludesCauseAndLogTail(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
		Lifecycle: scenario.Lifecycle{Develop: scenario.Phase{Steps: []scenario.PhaseStep{
			{Name: "start-api", Exec: []string{"bash", "-c", "echo 'bind failed: address already in use'; exit 1"}, Background: true},
		}}},
	})
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.sleep = func(duration time.Duration) { time.Sleep(duration) }
	})
	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	err = runner.startTrackedProcess(item, "develop", item.Manifest.Lifecycle.Develop.Steps[0], map[string]string{})
	if err == nil {
		t.Fatal("expected immediate background exit")
	}
	if strings.Contains(err.Error(), "%!w(<nil>)") {
		t.Fatalf("error retained nil wrapping artifact: %v", err)
	}
	if !strings.Contains(err.Error(), "exit status 1") || !strings.Contains(err.Error(), "bind failed: address already in use") {
		t.Fatalf("error = %q, want exit cause and log tail", err)
	}
}

func TestStartTrackedProcessRejectsHeldPortBeforeStart(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	port := 22888
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
		Ports:   map[string]scenario.Port{"api": {EnvVar: "API_PORT", Port: &port}},
		Components: map[string]scenario.Component{
			"api": {
				Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api"},
				Run:   scenario.ComponentRun{Argv: []string{"echo", "should-not-run"}, Port: "api"},
			},
		},
		Lifecycle: scenario.Lifecycle{Develop: scenario.Phase{Steps: []scenario.PhaseStep{
			{Name: "start-api", Exec: []string{"echo", "should-not-run"}, Background: true},
		}}},
	})
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.inspectPort = func(got int) network.PortInspection {
			if got != port {
				t.Fatalf("inspectPort(%d), want %d", got, port)
			}
			return network.PortInspection{
				Inspection: network.ListenerInspection{Available: true, Tool: "test"},
				Listeners:  []network.PortListener{{PID: 4321, Command: "dictation-api"}},
			}
		}
	})
	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	err = runner.startTrackedProcess(item, "develop", item.Manifest.Lifecycle.Develop.Steps[0], map[string]string{"API_PORT": fmt.Sprint(port)})
	if err == nil {
		t.Fatal("expected held-port conflict")
	}
	if !strings.Contains(err.Error(), "port 22888 is already in use") || !strings.Contains(err.Error(), "pid 4321 (dictation-api)") {
		t.Fatalf("error = %q, want named holder", err)
	}
}

func TestRunPhaseDetailedWritesLifecycleRunBoundaries(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WritePortRegistry(t, root, nil)
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
		Lifecycle: scenario.Lifecycle{
			Setup: scenario.Phase{
				Steps: []scenario.PhaseStep{
					{Name: "ok", Exec: []string{"echo", "setup ok"}},
				},
			},
		},
	})

	runner, err := NewRunner(root, home, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	if _, err := runner.RunPhaseDetailed("alpha", "setup", PhaseOptions{}); err != nil {
		t.Fatalf("RunPhaseDetailed: %v", err)
	}

	logPath, err := process.ScenarioLifecycleLogPath(home, "alpha")
	if err != nil {
		t.Fatalf("ScenarioLifecycleLogPath: %v", err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read lifecycle log: %v", err)
	}
	log := string(data)
	for _, want := range []string{
		"=== VROOLI LIFECYCLE RUN START ===",
		"scenario: alpha",
		"operation: phase",
		"phase: setup",
		"setup ok",
		"=== VROOLI LIFECYCLE RUN END ===",
		"status: completed",
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("lifecycle log missing %q:\n%s", want, log)
		}
	}
}

func TestRunPhaseDetailedWritesFailureBoundaryDetails(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WritePortRegistry(t, root, nil)
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
		Lifecycle: scenario.Lifecycle{
			Setup: scenario.Phase{
				Steps: []scenario.PhaseStep{
					{Name: "explode", Exec: []string{"bash", "-c", "echo 'before fail'; exit 7"}},
				},
			},
		},
	})

	runner, err := NewRunner(root, home, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	if _, err := runner.RunPhaseDetailed("alpha", "setup", PhaseOptions{}); err == nil {
		t.Fatal("expected RunPhaseDetailed to fail")
	}

	logPath, err := process.ScenarioLifecycleLogPath(home, "alpha")
	if err != nil {
		t.Fatalf("ScenarioLifecycleLogPath: %v", err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read lifecycle log: %v", err)
	}
	log := string(data)
	for _, want := range []string{
		"before fail",
		"status: failed",
		"step: explode",
		"exit_code: 7",
		"error: scenario \"alpha\" phase \"setup\" step \"explode\" failed with exit code 7",
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("lifecycle log missing %q:\n%s", want, log)
		}
	}
}

func TestEnsureDependenciesBestEffortMarksMissingRequiredDependencyAsFailed(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDependencies(scenario.Dependencies{
			Scenarios: map[string]scenario.Dependency{
				"missing-beta": {Required: true},
			},
		}),
	))

	runner := newLifecycleRunnerForTest(t, root, home, nil)
	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}

	failed, err := runner.ensureDependencies(item, StartOptions{BestEffort: true}, newStartSession(context.Background()))
	if err != nil {
		t.Fatalf("ensureDependencies(best-effort): %v", err)
	}
	if len(failed) != 1 || failed[0] != "missing-beta" {
		t.Fatalf("failed dependencies = %#v, want [missing-beta]", failed)
	}
}

func TestEnsureDependenciesTryStartMarksMissingOptionalDependencyAsFailed(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDependencies(scenario.Dependencies{
			Scenarios: map[string]scenario.Dependency{
				"missing-beta": {Required: false, StartupPolicy: "try_start"},
			},
		}),
	))

	runner := newLifecycleRunnerForTest(t, root, home, nil)
	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}

	failed, err := runner.ensureDependencies(item, StartOptions{}, newStartSession(context.Background()))
	if err != nil {
		t.Fatalf("ensureDependencies(try-start): %v", err)
	}
	if len(failed) != 1 || failed[0] != "missing-beta" {
		t.Fatalf("failed dependencies = %#v, want [missing-beta]", failed)
	}
}

func TestEnsureDependenciesIgnoreSkipsMissingOptionalDependency(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDependencies(scenario.Dependencies{
			Scenarios: map[string]scenario.Dependency{
				"missing-beta": {Required: false, StartupPolicy: "ignore"},
			},
		}),
	))

	runner := newLifecycleRunnerForTest(t, root, home, nil)
	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}

	failed, err := runner.ensureDependencies(item, StartOptions{}, newStartSession(context.Background()))
	if err != nil {
		t.Fatalf("ensureDependencies(ignore): %v", err)
	}
	if len(failed) != 0 {
		t.Fatalf("failed dependencies = %#v, want none", failed)
	}
}

func TestEnsureDependenciesCancellationIsDistinctForRequiredAndOptional(t *testing.T) {
	for _, required := range []bool{true, false} {
		name, policy := "optional", scenario.DependencyStartupPolicyTryStart
		if required {
			name, policy = "required", scenario.DependencyStartupPolicyMustStart
		}
		t.Run(name, func(t *testing.T) {
			root, home := t.TempDir(), t.TempDir()
			writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest("beta"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
				deps.runtimeRegistry = func(context.Context, string) (scenarioRuntimeStore, error) {
					cancel()
					return nil, errors.New("registry lookup interrupted")
				}
			})
			item := scenario.Scenario{Slug: "alpha", Manifest: scenario.ServiceManifest{Dependencies: scenario.Dependencies{
				Scenarios: map[string]scenario.Dependency{"beta": {Enabled: true, Required: required, StartupPolicy: policy}},
			}}}
			capture := &captureSink{}
			runner.WithProgressSink(capture)
			_, err := runner.ensureDependencies(item, StartOptions{}, newStartSession(ctx))
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("ensureDependencies error = %v, want context.Canceled", err)
			}
			if len(capture.events) != 1 {
				t.Fatalf("dependency events = %#v, want one cancellation outcome", capture.events)
			}
			event := capture.events[0]
			if event.Kind != EventDependencyCancelled || event.Dependency != "beta" || event.DependencyKind != DependencyKindScenario || event.DependencyPolicy != policy {
				t.Fatalf("cancellation event = %+v, want named %s scenario dependency", event, name)
			}
		})
	}
}

func TestEnsureDependenciesOptionalDeadlineDegradesWithoutCancellationOutcome(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest("beta"))
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.runtimeRegistry = func(context.Context, string) (scenarioRuntimeStore, error) {
			return nil, fmt.Errorf("optional dependency budget expired: %w", context.DeadlineExceeded)
		}
	})
	item := scenario.Scenario{Slug: "alpha", Manifest: scenario.ServiceManifest{Dependencies: scenario.Dependencies{
		Scenarios: map[string]scenario.Dependency{"beta": {Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyTryStart}},
	}}}
	capture := &captureSink{}
	runner.WithProgressSink(capture)

	failed, err := runner.ensureDependencies(item, StartOptions{}, newStartSession(context.Background()))
	if err != nil {
		t.Fatalf("optional dependency timeout error = %v, want degraded success", err)
	}
	if len(failed) != 1 || failed[0] != "beta" {
		t.Fatalf("failed dependencies = %#v, want degraded [beta]", failed)
	}
	for _, event := range capture.events {
		if event.Kind == EventDependencyCancelled {
			t.Fatalf("optional dependency budget expiry emitted cancellation outcome: %+v", event)
		}
	}
}

func TestDependencyCancellationOwnedByRequiresCallerContextTermination(t *testing.T) {
	wrappedDeadline := fmt.Errorf("dependency-local timeout: %w", context.DeadlineExceeded)
	active := context.Background()
	if dependencyCancellationOwnedBy(active, wrappedDeadline) {
		t.Fatal("a dependency-local deadline was classified as caller cancellation")
	}
	deadline, cancelDeadline := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelDeadline()
	if !dependencyCancellationOwnedBy(deadline, wrappedDeadline) {
		t.Fatal("caller-owned deadline was not classified as cancellation")
	}
	caller, cancelCaller := context.WithCancel(context.Background())
	cancelCaller()
	if !dependencyCancellationOwnedBy(caller, fmt.Errorf("dependency cancelled: %w", context.Canceled)) {
		t.Fatal("caller cancellation was not classified as cancellation")
	}
	localBudget, cancelLocalBudget := withDependencyBestEffortTimeout(context.Background(), -time.Second)
	defer cancelLocalBudget()
	if !errors.Is(localBudget.Err(), context.DeadlineExceeded) {
		t.Fatalf("local budget error = %v, want deadline exceeded", localBudget.Err())
	}
	if dependencyCancellationOwnedBy(localBudget, localBudget.Err()) {
		t.Fatal("dependency-local budget was classified as caller cancellation")
	}
}

func TestEnsureDependenciesLocalBestEffortDeadlineDoesNotEmitCancellationOutcome(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest("beta"))
	runner := newLifecycleRunnerForTest(t, root, home, nil)
	localBudget, cancel := withDependencyBestEffortTimeout(context.Background(), -time.Second)
	defer cancel()
	item := scenario.Scenario{Slug: "alpha", Manifest: scenario.ServiceManifest{Dependencies: scenario.Dependencies{
		Scenarios: map[string]scenario.Dependency{"beta": {Enabled: true}},
	}}}
	capture := &captureSink{}
	runner.WithProgressSink(capture)

	_, err := runner.ensureDependencies(item, StartOptions{}, newStartSession(localBudget))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("ensureDependencies error = %v, want local budget deadline", err)
	}
	for _, event := range capture.events {
		if event.Kind == EventDependencyCancelled {
			t.Fatalf("local best-effort deadline emitted cancellation outcome: %+v", event)
		}
	}
}

func TestEnsureResourceDependencyCancellationIsDistinctForRequiredAndOptional(t *testing.T) {
	for _, required := range []bool{true, false} {
		name, policy := "optional", scenario.DependencyStartupPolicyTryStart
		if required {
			name, policy = "required", scenario.DependencyStartupPolicyMustStart
		}
		t.Run(name, func(t *testing.T) {
			root, home := t.TempDir(), t.TempDir()
			writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest("alpha", testscenario.WithDependencies(scenario.Dependencies{
				Resources: map[string]scenario.Dependency{"ollama": {Enabled: true, Required: required, StartupPolicy: policy}},
			})))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			now := time.Unix(0, 0)
			runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
				deps.resourceStatus = func(_ context.Context, name string, _ bool) (resourcecontrol.Status, error) {
					return resourcecontrol.Status{Resource: resources.Resource{Name: name, Enabled: true}, StatusCode: resourcecontrol.StatusCodeUnavailable}, nil
				}
				deps.runResource = func(context.Context, string, []string, io.Writer, io.Writer) error { return nil }
				deps.now = func() time.Time { return now }
				deps.sleep = func(d time.Duration) { now = now.Add(d); cancel() }
			})
			capture := &captureSink{}
			runner.WithProgressSink(capture)
			item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
			if err != nil {
				t.Fatalf("Load(alpha): %v", err)
			}
			_, err = runner.ensureResourceDependencies(item, StartOptions{Context: ctx})
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("ensureResourceDependencies error = %v, want context.Canceled", err)
			}
			found := false
			for _, event := range capture.events {
				if event.Kind == EventDependencyCancelled && event.Dependency == "ollama" {
					found = event.DependencyKind == DependencyKindResource && event.DependencyPolicy == policy
				}
			}
			if !found {
				t.Fatalf("events = %+v, want cancellation outcome for %s resource dependency", capture.events, name)
			}
		})
	}
}

func TestStartAndRestartCancelBlockedHostRequirementEnforcement(t *testing.T) {
	for _, operation := range []string{"start", "restart"} {
		t.Run(operation, func(t *testing.T) {
			root, home := t.TempDir(), t.TempDir()
			manifest := testscenario.ScenarioServiceManifest("alpha")
			manifest.HostTools = []hostreqspec.Declaration{{Name: "fixture-tool", Required: true, Reason: "cancellation fixture", When: []string{"develop"}}}
			writeLifecycleFixtureManifest(t, root, manifest)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			entered := make(chan struct{})
			runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
				deps.enforceHostRequirements = func(ctx context.Context, _ vrooliruntime.Options) (hostreqkit.Report, error) {
					close(entered)
					<-ctx.Done()
					return hostreqkit.Report{}, ctx.Err()
				}
			})
			capture := &captureSink{}
			runner.WithProgressSink(capture)
			done := make(chan error, 1)
			go func() {
				var err error
				if operation == "restart" {
					_, err = runner.Restart("alpha", StartOptions{Context: ctx})
				} else {
					_, err = runner.Start("alpha", StartOptions{Context: ctx})
				}
				done <- err
			}()
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("host requirement enforcement did not start")
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("%s error = %v, want context.Canceled", operation, err)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("%s did not return after host requirement cancellation", operation)
			}
			for _, event := range capture.events {
				if event.Kind == EventStopStarted {
					t.Fatalf("%s crossed the stop boundary before preflight cancellation: %+v", operation, event)
				}
			}
		})
	}
}

func TestResourceDependencyCancelsBlockedStatusAndHostRequirementCalls(t *testing.T) {
	for _, blockedCall := range []string{"status", "host_requirements"} {
		t.Run(blockedCall, func(t *testing.T) {
			root, home := t.TempDir(), t.TempDir()
			writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest("alpha", testscenario.WithDependencies(scenario.Dependencies{
				Resources: map[string]scenario.Dependency{"ollama": {Enabled: true, Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart}},
			})))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			entered := make(chan struct{})
			runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
				deps.resourceStatus = func(ctx context.Context, name string, _ bool) (resourcecontrol.Status, error) {
					if blockedCall == "status" {
						close(entered)
						<-ctx.Done()
						return resourcecontrol.Status{}, ctx.Err()
					}
					return resourcecontrol.Status{Resource: resources.Resource{Name: name, Enabled: true}, StatusCode: resourcecontrol.StatusCodeUnavailable}, nil
				}
				deps.enforceHostRequirements = func(ctx context.Context, _ vrooliruntime.Options) (hostreqkit.Report, error) {
					if blockedCall == "host_requirements" {
						close(entered)
						<-ctx.Done()
						return hostreqkit.Report{}, ctx.Err()
					}
					return hostreqkit.Report{}, nil
				}
				deps.runResource = func(context.Context, string, []string, io.Writer, io.Writer) error {
					return errors.New("resource start ran before blocked preflight cancellation")
				}
			})
			capture := &captureSink{}
			runner.WithProgressSink(capture)
			item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
			if err != nil {
				t.Fatalf("Load(alpha): %v", err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := runner.ensureResourceDependencies(item, StartOptions{Context: ctx})
				done <- err
			}()
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatalf("%s did not start", blockedCall)
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("ensureResourceDependencies error = %v, want context.Canceled", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("%s did not return after cancellation", blockedCall)
			}
			foundCancellation := false
			for _, event := range capture.events {
				if event.Kind == EventDependencyCancelled && event.Dependency == "ollama" {
					foundCancellation = event.DependencyKind == DependencyKindResource
				}
			}
			if !foundCancellation {
				t.Fatalf("events = %+v, want resource cancellation outcome", capture.events)
			}
		})
	}
}

func TestResourceDependencyCommandsHonorCallerCancellationAndComplete(t *testing.T) {
	for _, command := range []string{"start", "ensure"} {
		for _, cancelCommand := range []bool{true, false} {
			name := "completes"
			if cancelCommand {
				name = "cancels"
			}
			t.Run(command+"/"+name, func(t *testing.T) {
				root, home := t.TempDir(), t.TempDir()
				dependency := scenario.Dependency{Enabled: true, Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart}
				if command == "ensure" {
					dependency.Config = []byte(`{"models":["qwen3:4b"]}`)
				}
				writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest("alpha", testscenario.WithDependencies(scenario.Dependencies{
					Resources: map[string]scenario.Dependency{"ollama": dependency},
				})))
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				entered := make(chan struct{})
				var enteredOnce sync.Once
				statusCalls := 0
				runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
					deps.resourceStatus = func(_ context.Context, name string, _ bool) (resourcecontrol.Status, error) {
						statusCalls++
						if command == "ensure" || statusCalls > 1 {
							serving := true
							return resourcecontrol.Status{Resource: resources.Resource{Name: name, Enabled: true}, Running: true, Serving: &serving}, nil
						}
						return resourcecontrol.Status{Resource: resources.Resource{Name: name, Enabled: true}, StatusCode: resourcecontrol.StatusCodeUnavailable}, nil
					}
					deps.runResource = func(callCtx context.Context, _ string, _ []string, _, _ io.Writer) error {
						enteredOnce.Do(func() { close(entered) })
						if cancelCommand {
							<-callCtx.Done()
							return callCtx.Err()
						}
						return nil
					}
					deps.resourceManifest = func(string) (resourcemanifest.ResourceManifest, error) {
						return resourcemanifest.ResourceManifest{Capabilities: resourcemanifest.ResourceManifestCapabilities{SupportsEnsure: true}}, nil
					}
					deps.runResourceCLI = func(callCtx context.Context, _ string, _ []string, _, _ io.Writer) error {
						enteredOnce.Do(func() { close(entered) })
						if cancelCommand {
							<-callCtx.Done()
							return callCtx.Err()
						}
						return nil
					}
				})
				capture := &captureSink{}
				runner.WithProgressSink(capture)
				item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
				if err != nil {
					t.Fatalf("Load(alpha): %v", err)
				}
				done := make(chan error, 1)
				go func() {
					_, err := runner.ensureResourceDependencies(item, StartOptions{Context: ctx})
					done <- err
				}()
				if cancelCommand {
					select {
					case <-entered:
					case <-time.After(2 * time.Second):
						t.Fatal("resource command did not start")
					}
					cancel()
				}
				select {
				case err := <-done:
					if cancelCommand && !errors.Is(err, context.Canceled) {
						t.Fatalf("ensureResourceDependencies error = %v, want context.Canceled", err)
					}
					if !cancelCommand && err != nil {
						t.Fatalf("ensureResourceDependencies error = %v, want nil", err)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("resource dependency command did not return")
				}
				if cancelCommand {
					found := false
					for _, event := range capture.events {
						if event.Kind == EventDependencyCancelled && event.Dependency == "ollama" {
							found = event.DependencyKind == DependencyKindResource
						}
					}
					if !found {
						t.Fatalf("events = %+v, want resource cancellation outcome", capture.events)
					}
				} else {
					for _, event := range capture.events {
						if event.Kind == EventDependencyCancelled {
							t.Fatalf("normal command completion emitted cancellation: %+v", event)
						}
					}
				}
			})
		}
	}
}

func TestResolveDependencyDecisionUsesNormalizedContract(t *testing.T) {
	required := resolveDependencyDecision(scenario.Dependency{Enabled: true, Required: true}, false)
	if required.policy != scenario.DependencyStartupPolicyMustStart || required.continueOnFailure {
		t.Fatalf("required decision = %+v", required)
	}

	tryStart := resolveDependencyDecision(scenario.Dependency{
		Enabled:       true,
		Required:      false,
		StartupPolicy: scenario.DependencyStartupPolicyTryStart,
	}, false)
	if tryStart.policy != scenario.DependencyStartupPolicyTryStart || !tryStart.continueOnFailure {
		t.Fatalf("try-start decision = %+v", tryStart)
	}

	disabled := resolveDependencyDecision(scenario.Dependency{
		Enabled:       false,
		Required:      true,
		StartupPolicy: scenario.DependencyStartupPolicyMustStart,
	}, false)
	if disabled.policy != scenario.DependencyStartupPolicyIgnore || disabled.continueOnFailure {
		t.Fatalf("disabled decision = %+v", disabled)
	}

	bestEffort := resolveDependencyDecision(scenario.Dependency{Enabled: true, Required: true}, true)
	if !bestEffort.continueOnFailure {
		t.Fatalf("best-effort decision = %+v", bestEffort)
	}
}

func TestDecideResourceDependencyActionCoversPolicyMatrix(t *testing.T) {
	expected := map[string]resourceDependencyAction{
		"enabled/ready/strict/immediate":        resourceDependencyReuse,
		"enabled/ready/strict/deferred":         resourceDependencyReuse,
		"enabled/ready/continue/immediate":      resourceDependencyReuse,
		"enabled/ready/continue/deferred":       resourceDependencyReuse,
		"enabled/not-ready/strict/immediate":    resourceDependencyStart,
		"enabled/not-ready/strict/deferred":     resourceDependencyStart,
		"enabled/not-ready/continue/immediate":  resourceDependencyStart,
		"enabled/not-ready/continue/deferred":   resourceDependencyDegrade,
		"disabled/ready/strict/immediate":       resourceDependencyFail,
		"disabled/ready/strict/deferred":        resourceDependencyFail,
		"disabled/ready/continue/immediate":     resourceDependencyDegrade,
		"disabled/ready/continue/deferred":      resourceDependencyDegrade,
		"disabled/not-ready/strict/immediate":   resourceDependencyFail,
		"disabled/not-ready/strict/deferred":    resourceDependencyFail,
		"disabled/not-ready/continue/immediate": resourceDependencyDegrade,
		"disabled/not-ready/continue/deferred":  resourceDependencyDegrade,
		"missing/not-ready/strict/immediate":    resourceDependencyStart,
		"missing/not-ready/strict/deferred":     resourceDependencyStart,
		"missing/not-ready/continue/immediate":  resourceDependencyStart,
		"missing/not-ready/continue/deferred":   resourceDependencyDegrade,
	}

	for _, state := range []string{"enabled", "disabled", "missing"} {
		for _, readiness := range []string{"ready", "not-ready"} {
			for _, failure := range []string{"strict", "continue"} {
				for _, timing := range []string{"immediate", "deferred"} {
					key := strings.Join([]string{state, readiness, failure, timing}, "/")
					want, reachable := expected[key]
					if !reachable {
						if state == "missing" && readiness == "ready" {
							continue
						}
						t.Fatalf("policy matrix has no expected action for %s", key)
					}
					t.Run(key, func(t *testing.T) {
						exists, enabled, serving := true, true, readiness == "ready"
						switch state {
						case "disabled":
							enabled = false
						case "missing":
							exists = false
						}
						status := resourcecontrol.Status{
							Resource: resources.Resource{Enabled: enabled, Exists: exists},
							Running:  true,
							Serving:  &serving,
						}
						decision := dependencyDecision{continueOnFailure: failure == "continue"}
						got := decideResourceDependencyAction(decision, status, timing == "deferred")
						if got != want {
							t.Fatalf("resource dependency action = %v, want %v", got, want)
						}
					})
				}
			}
		}
	}
}

func TestResourceDependencyFailureLogsCauseWhenDegraded(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	runner := &Runner{Logger: logger}
	item := scenario.Scenario{Slug: "alpha"}
	failed := []string{}
	err := errors.New("resource status probe timed out")

	if gotErr := runner.resourceDependencyFailure(&failed, item, "ollama", dependencyDecision{continueOnFailure: true},
		"Resource dependency status failed; continuing in best-effort mode", "status_resource_dependency", err); gotErr != nil {
		t.Fatalf("resourceDependencyFailure() error = %v, want nil for degraded dependency", gotErr)
	}
	if len(failed) != 1 || failed[0] != "ollama" {
		t.Fatalf("failed dependencies = %#v, want [ollama]", failed)
	}
	for _, want := range []string{"status_resource_dependency", "ollama", "resource status probe timed out"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("warning log %q does not contain %q", logs.String(), want)
		}
	}
}

func TestEnsureResourceDependenciesPolicyOutcomes(t *testing.T) {
	cases := []struct {
		name       string
		resource   string
		dependency scenario.Dependency
		state      string
		wantError  string
		wantFailed bool
		wantStarts int
		wantStatus int
	}{
		{name: "required unavailable resource blocks start", resource: "postgres", dependency: scenario.Dependency{Enabled: true, Required: true}, state: "unavailable", wantError: "not ready after start", wantStarts: 1, wantStatus: 3},
		{name: "required disabled resource fails", resource: "sherpa-onnx", dependency: scenario.Dependency{Enabled: true, Required: true}, state: "disabled", wantError: "disabled by operator state", wantStatus: 1},
		{name: "try-start disabled resource degrades", resource: "sherpa-onnx", dependency: scenario.Dependency{Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyTryStart}, state: "disabled", wantFailed: true, wantStatus: 1},
		{name: "try-start unavailable resource degrades", resource: "qdrant", dependency: scenario.Dependency{Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyTryStart}, state: "unavailable", wantFailed: true, wantStarts: 1, wantStatus: 3},
		{name: "ignored resource is untouched", resource: "redis", dependency: scenario.Dependency{Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyIgnore}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, home := t.TempDir(), t.TempDir()
			writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest(
				"alpha",
				testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{tc.resource: tc.dependency}}),
			))

			statusCalls, starts := 0, 0
			now := time.Unix(0, 0)
			runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
				deps.resourceStatus = func(_ context.Context, name string, _ bool) (resourcecontrol.Status, error) {
					statusCalls++
					if tc.state == "" {
						t.Fatalf("ignored resource %s was checked", name)
					}
					resource := resources.Resource{Name: name, Enabled: true}
					if tc.state == "disabled" {
						resource.Exists, resource.Enabled = true, false
						return resourcecontrol.Status{Resource: resource, StatusCode: "unsupported_platform"}, nil
					}
					return resourcecontrol.Status{Resource: resource, StatusCode: resourcecontrol.StatusCodeUnavailable}, nil
				}
				deps.runResource = func(context.Context, string, []string, io.Writer, io.Writer) error {
					starts++
					return nil
				}
				deps.now = func() time.Time { return now }
				deps.sleep = func(time.Duration) { now = now.Add(resourceReadyPolicy.Timeout) }
			})
			item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
			if err != nil {
				t.Fatalf("Load(alpha): %v", err)
			}

			failed, err := runner.ensureResourceDependencies(item, StartOptions{})
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("ensureResourceDependencies error = %v, want %q", err, tc.wantError)
				}
			} else if err != nil || (len(failed) == 1) != tc.wantFailed {
				t.Fatalf("ensureResourceDependencies = failed:%#v err:%v, want degraded=%t", failed, err, tc.wantFailed)
			}
			if starts != tc.wantStarts || statusCalls != tc.wantStatus {
				t.Fatalf("resource operations = starts:%d status:%d, want starts:%d status:%d", starts, statusCalls, tc.wantStarts, tc.wantStatus)
			}
		})
	}
}

func TestEnsureResourceDependenciesConfigContract(t *testing.T) {
	cases := []struct {
		name           string
		resource       string
		dependency     scenario.Dependency
		supportsEnsure bool
		manifestError  string
		ensureError    string
		wantManifest   bool
		wantEnsure     bool
		wantFailed     bool
		wantError      string
		wantDatabase   string
		wantModel      string
	}{
		{
			name: "custom config is sent to capable resource", resource: "ollama",
			dependency:     scenario.Dependency{Enabled: true, Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart, Config: []byte(`{"models":["qwen3:4b"]}`)},
			supportsEnsure: true, wantManifest: true, wantEnsure: true, wantModel: "qwen3:4b",
		},
		{
			name: "database config is preserved", resource: "postgres",
			dependency:     scenario.Dependency{Enabled: true, Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart, Config: []byte(`{"database":"vrooli_alpha"}`)},
			supportsEnsure: true, wantManifest: true, wantEnsure: true, wantDatabase: "vrooli_alpha",
		},
		{
			name: "unsupported ensure capability is skipped", resource: "postgres",
			dependency:   scenario.Dependency{Enabled: true, Required: true, Config: []byte(`{"database":"alpha"}`)},
			wantManifest: true,
		},
		{
			name: "empty config does not load manifest", resource: "ollama",
			dependency: scenario.Dependency{Enabled: true, Required: true},
		},
		{
			name: "required manifest failure blocks start", resource: "postgres",
			dependency:    scenario.Dependency{Enabled: true, Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart, Config: []byte(`{"database":"alpha"}`)},
			manifestError: "manifest unavailable", wantManifest: true, wantError: "load resource manifest postgres",
		},
		{
			name: "try-start manifest failure degrades", resource: "postgres",
			dependency:    scenario.Dependency{Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyTryStart, DegradedBehavior: "fallback to cloud", Config: []byte(`{"database":"alpha"}`)},
			manifestError: "manifest unavailable", wantManifest: true, wantFailed: true,
		},
		{
			name: "required ensure failure blocks start", resource: "ollama",
			dependency:     scenario.Dependency{Enabled: true, Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart, Config: []byte(`{"models":["qwen3:4b"]}`)},
			supportsEnsure: true, ensureError: "pull failed", wantManifest: true, wantEnsure: true, wantError: "ensure resource dependency ollama",
		},
		{
			name: "try-start ensure failure degrades", resource: "ollama",
			dependency:     scenario.Dependency{Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyTryStart, DegradedBehavior: "fallback to cloud", Config: []byte(`{"models":["qwen3:4b"]}`)},
			supportsEnsure: true, ensureError: "transient pull failure", wantManifest: true, wantEnsure: true, wantFailed: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, home := t.TempDir(), t.TempDir()
			writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest(
				"alpha", testscenario.WithDependencies(scenario.Dependencies{
					Resources: map[string]scenario.Dependency{tc.resource: tc.dependency},
				}),
			))

			manifestCalls, ensureCalls := 0, 0
			var ensureArgs []string
			runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
				serving := true
				deps.resourceStatus = func(_ context.Context, name string, _ bool) (resourcecontrol.Status, error) {
					return resourcecontrol.Status{Resource: resources.Resource{Name: name, Enabled: true, Exists: true}, Running: true, Serving: &serving}, nil
				}
				deps.resourceManifest = func(string) (resourcemanifest.ResourceManifest, error) {
					manifestCalls++
					if tc.manifestError != "" {
						return resourcemanifest.ResourceManifest{}, errors.New(tc.manifestError)
					}
					return resourcemanifest.ResourceManifest{
						Capabilities: resourcemanifest.ResourceManifestCapabilities{SupportsEnsure: tc.supportsEnsure},
					}, nil
				}
				deps.runResourceCLI = func(_ context.Context, _ string, args []string, _, _ io.Writer) error {
					ensureCalls++
					ensureArgs = append([]string(nil), args...)
					if tc.ensureError != "" {
						return errors.New(tc.ensureError)
					}
					return nil
				}
			})
			item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
			if err != nil {
				t.Fatalf("Load(alpha): %v", err)
			}

			failed, err := runner.ensureResourceDependencies(item, StartOptions{})
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("ensureResourceDependencies error = %v, want %q", err, tc.wantError)
				}
			} else if err != nil || (len(failed) == 1) != tc.wantFailed {
				t.Fatalf("ensureResourceDependencies = failed:%#v err:%v, want degraded=%t", failed, err, tc.wantFailed)
			}
			if (manifestCalls > 0) != tc.wantManifest || (ensureCalls > 0) != tc.wantEnsure {
				t.Fatalf("ensure calls = manifest:%d ensure:%d, want manifest:%t ensure:%t", manifestCalls, ensureCalls, tc.wantManifest, tc.wantEnsure)
			}
			if tc.wantEnsure {
				if len(ensureArgs) != 3 || ensureArgs[0] != "ensure" || ensureArgs[1] != "--config-base64" {
					t.Fatalf("ensure argv = %#v, want [ensure --config-base64 <payload>]", ensureArgs)
				}
				raw, err := base64.StdEncoding.DecodeString(ensureArgs[2])
				if err != nil {
					t.Fatalf("decode config: %v", err)
				}
				var payload map[string]any
				if err := json.Unmarshal(raw, &payload); err != nil {
					t.Fatalf("decode config object: %v", err)
				}
				if tc.wantDatabase != "" && payload["database"] != tc.wantDatabase {
					t.Errorf("database config = %#v, want %q", payload["database"], tc.wantDatabase)
				}
				if tc.wantModel != "" && !strings.Contains(string(raw), tc.wantModel) {
					t.Errorf("model config = %s, want %q", raw, tc.wantModel)
				}
			}
		})
	}
}

func TestRunnerStartContinuesWithTryStartResourceDependency(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDependencies(scenario.Dependencies{
			Resources: map[string]scenario.Dependency{
				"qdrant": {Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyTryStart},
			},
		}),
	))

	now := time.Unix(0, 0)
	runner := newRunnerForUnavailableResource(t, root, home, &now)

	result, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("Start(alpha): %v", err)
	}
	if len(result.FailedResources) != 1 || result.FailedResources[0] != "qdrant" {
		t.Fatalf("FailedResources = %#v, want [qdrant]", result.FailedResources)
	}
}

func TestRunnerStartBestEffortAllowsRecoveryWhenRequiredResourceLaunchFails(t *testing.T) {
	for _, bestEffort := range []bool{false, true} {
		t.Run(fmt.Sprintf("best_effort_%t", bestEffort), func(t *testing.T) {
			root, home := t.TempDir(), t.TempDir()
			writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest(
				"alpha", testscenario.WithDependencies(scenario.Dependencies{
					Resources: map[string]scenario.Dependency{
						"cloudflared": {Enabled: true, Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart},
					},
				}),
			))
			runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
				deps.resourceStatus = func(_ context.Context, name string, _ bool) (resourcecontrol.Status, error) {
					return resourcecontrol.Status{Resource: resources.Resource{Name: name}, StatusCode: resourcecontrol.StatusCodeUnavailable}, nil
				}
				deps.runResource = func(context.Context, string, []string, io.Writer, io.Writer) error {
					return errors.New("connector rotation is pending")
				}
			})
			result, err := runner.Start("alpha", StartOptions{BestEffort: bestEffort})
			if !bestEffort {
				if err == nil || !strings.Contains(err.Error(), "connector rotation is pending") {
					t.Fatalf("normal start should reject the failed required resource: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("recovery start: %v", err)
			}
			if len(result.FailedResources) != 1 || result.FailedResources[0] != "cloudflared" {
				t.Fatalf("failed resources = %v, want cloudflared", result.FailedResources)
			}
		})
	}
}

func TestRunnerStartRollsBackBackgroundProcessRecordsAndLocksOnHealthFailure(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}
	item.Manifest.Lifecycle.Health = &scenario.HealthConfig{
		Checks: []scenario.HealthCheck{{
			Name:     "api",
			Type:     "unsupported",
			Critical: true,
		}},
		Timeout:  25,
		Interval: 1,
	}
	writeLifecycleFixtureManifest(t, root, item.Manifest)

	runner := newLifecycleRunnerForTest(t, root, home, nil)
	_, err = runner.Start("alpha", StartOptions{})
	if err == nil {
		t.Fatal("expected health failure")
	}

	records, readErr := process.ReadScenarioRecords(home, "alpha")
	if readErr != nil {
		t.Fatalf("ReadScenarioRecords(alpha): %v", readErr)
	}
	if len(records) != 0 {
		t.Fatalf("records after failed start = %#v, want none", records)
	}
}

func TestRunnerStartRollsBackLocksOnSetupFailure(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}
	item.Manifest.Lifecycle.Setup = scenario.Phase{
		Steps: []scenario.PhaseStep{
			{Name: "explode", Exec: []string{"bash", "-c", "exit 9"}},
		},
	}
	writeLifecycleFixtureManifest(t, root, item.Manifest)

	runner := newLifecycleRunnerForTest(t, root, home, nil)
	_, err = runner.Start("alpha", StartOptions{})
	if err == nil {
		t.Fatal("expected setup failure")
	}

	records, readErr := process.ReadScenarioRecords(home, "alpha")
	if readErr != nil {
		t.Fatalf("ReadScenarioRecords(alpha): %v", readErr)
	}
	if len(records) != 0 {
		t.Fatalf("records after failed setup = %#v, want none", records)
	}
}

// TestRunnerStartCleanStaleReconcilesBeforeStart pins the --clean-stale
// contract: the flag triggers exactly one stale-runtime-state reconcile before
// the top-level start (external callers — test-genie's target runtime and
// workspace-sandbox's host handler — pass it to recover from registry state a
// crashed previous run left behind), a reconcile failure aborts the start, and
// without the flag no reconcile runs.
func TestRunnerStartCleanStaleReconcilesBeforeStart(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}
	// Fail setup fast so neither case actually launches processes; the
	// clean-stale gate runs before setup.
	item.Manifest.Lifecycle.Setup = scenario.Phase{
		Steps: []scenario.PhaseStep{
			{Name: "explode", Exec: []string{"bash", "-c", "exit 9"}},
		},
	}
	writeLifecycleFixtureManifest(t, root, item.Manifest)

	calls := 0
	reconcileErr := errors.New("stale reconcile boom")
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.cleanStaleLocks = func() error {
			calls++
			return reconcileErr
		}
	})

	if _, err := runner.Start("alpha", StartOptions{CleanStale: true}); err == nil || !errors.Is(err, reconcileErr) {
		t.Fatalf("Start with --clean-stale: err = %v, want reconcile failure to abort the start", err)
	}
	if calls != 1 {
		t.Fatalf("reconcile calls = %d, want exactly 1", calls)
	}

	calls = 0
	if _, err := runner.Start("alpha", StartOptions{}); err == nil {
		t.Fatal("expected setup failure")
	}
	if calls != 0 {
		t.Fatalf("reconcile calls without --clean-stale = %d, want 0", calls)
	}
}

func TestRunnerStartWritesScenarioRuntimeRegistry(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	runner := newLifecycleRunnerForTest(t, root, home, nil)
	result, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("Start(alpha): %v", err)
	}
	defer func() {
		if err := runner.Stop("alpha", StopOptions{}); err != nil {
			t.Fatalf("Stop(alpha): %v", err)
		}
	}()
	if result.AlreadyRunning {
		t.Fatal("result.AlreadyRunning = true, want fresh start")
	}

	store, err := scenarioruntime.NewSQLiteStore(context.Background(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	instances, err := store.ListInstances(context.Background(), scenarioruntime.InstanceFilter{
		Scenario: "alpha",
		Statuses: []string{scenarioruntime.StatusRunning},
	})
	if err != nil {
		t.Fatalf("ListInstances(running): %v", err)
	}
	if len(instances) != 1 {
		t.Fatalf("running instances = %#v, want one", instances)
	}
	instance := instances[0]
	if instance.WorkingDir == "" || instance.ScopePath == "" || instance.OwnerPID == nil || instance.HostBootID == "" || instance.HostSessionID == "" {
		t.Fatalf("instance missing lifecycle metadata: %#v", instance)
	}

	claims, err := store.ListPortClaims(context.Background(), scenarioruntime.PortClaimFilter{InstanceID: instance.InstanceID})
	if err != nil {
		t.Fatalf("ListPortClaims: %v", err)
	}
	if len(claims) != 1 {
		t.Fatalf("claims = %#v, want one", claims)
	}
	if claims[0].Status != scenarioruntime.ClaimStatusBound || claims[0].PortName != "api" || claims[0].EnvVar != "API_PORT" {
		t.Fatalf("claim = %#v, want bound api/API_PORT claim", claims[0])
	}
	if result.AllocatedPorts["api"] != claims[0].Port {
		t.Fatalf("claim port = %d, result api port = %d", claims[0].Port, result.AllocatedPorts["api"])
	}

	refs, err := store.ListProcessRefs(context.Background(), instance.InstanceID)
	if err != nil {
		t.Fatalf("ListProcessRefs: %v", err)
	}
	if len(refs) != 1 || refs[0].Step != "start-api" || refs[0].PID == nil || refs[0].HostBootID == "" {
		t.Fatalf("process refs = %#v, want start-api with pid", refs)
	}

	health, err := store.GetHealthSnapshot(context.Background(), instance.InstanceID)
	if err != nil {
		t.Fatalf("GetHealthSnapshot: %v", err)
	}
	if health.Status != scenarioruntime.HealthStatusHealthy || health.Readiness == nil || !*health.Readiness {
		t.Fatalf("health = %#v, want healthy and ready", health)
	}
}

func TestRunnerStartEnsuresRuntimeSupervisorWhenAuto(t *testing.T) {
	t.Setenv(runtimesupervisor.ModeEnv, runtimesupervisor.ModeAuto)
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	var ensured []string
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.ensureRuntimeSupervisor = func(_ context.Context, gotHome string, _, _ io.Writer) error {
			ensured = append(ensured, gotHome)
			return nil
		}
	})
	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("Start(alpha): %v", err)
	}
	defer func() {
		if err := runner.Stop("alpha", StopOptions{}); err != nil {
			t.Fatalf("Stop(alpha): %v", err)
		}
	}()
	if len(ensured) != 1 || ensured[0] != home {
		t.Fatalf("ensureRuntimeSupervisor calls = %#v, want one call with home", ensured)
	}
}

func TestRunnerStopWritesStoppedRuntimeRegistry(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	runner := newLifecycleRunnerForTest(t, root, home, nil)
	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("Start(alpha): %v", err)
	}
	if err := runner.Stop("alpha", StopOptions{}); err != nil {
		t.Fatalf("Stop(alpha): %v", err)
	}

	store, err := scenarioruntime.NewSQLiteStore(context.Background(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	instances, err := store.ListInstances(context.Background(), scenarioruntime.InstanceFilter{Scenario: "alpha"})
	if err != nil {
		t.Fatalf("ListInstances: %v", err)
	}
	if len(instances) != 1 {
		t.Fatalf("instances = %#v, want one", instances)
	}
	if instances[0].Status != scenarioruntime.StatusStopped || instances[0].StoppedAt == nil {
		t.Fatalf("instance = %#v, want stopped with stopped_at", instances[0])
	}

	claims, err := store.ListPortClaims(context.Background(), scenarioruntime.PortClaimFilter{InstanceID: instances[0].InstanceID})
	if err != nil {
		t.Fatalf("ListPortClaims: %v", err)
	}
	if len(claims) != 1 || claims[0].Status != scenarioruntime.ClaimStatusReleased {
		t.Fatalf("claims = %#v, want released claim", claims)
	}
}

func TestBeginRuntimeRegistryStopRecoversLiveRefFromStoppedInstance(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	ctx := context.Background()
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	instance, err := store.CreateLease(ctx, scenarioruntime.Instance{
		Scenario:   "alpha",
		Variant:    "live",
		Status:     scenarioruntime.StatusStarting,
		HostBootID: "boot-test",
	}, scenarioruntime.DefaultHeartbeatTTL)
	if err != nil {
		store.Close()
		t.Fatalf("CreateLease: %v", err)
	}
	pid, pgid := 4242, 4242
	if _, err := store.AddProcessRef(ctx, scenarioruntime.ProcessRef{
		InstanceID: instance.InstanceID,
		PID:        &pid,
		PGID:       &pgid,
		ProcessID:  "vrooli.develop.alpha.start-api",
		Step:       "start-api",
		Status:     WaitVerdictRunning,
		StartedAt:  time.Now().UTC(),
		HostBootID: "boot-test",
	}); err != nil {
		store.Close()
		t.Fatalf("AddProcessRef: %v", err)
	}
	if _, err := store.StopLease(ctx, instance.InstanceID, instance.Generation, "simulated stale stop"); err != nil {
		store.Close()
		t.Fatalf("StopLease: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.hostSession = func(context.Context, string) (hostsession.Snapshot, error) {
			return hostsession.Snapshot{BootID: "boot-test", SessionID: "session-test"}, nil
		}
		deps.isPIDRunning = func(got int) bool { return got == pid }
		deps.readProcessEnv = func(got int) (map[string]string, error) {
			if got != pid {
				return nil, fmt.Errorf("unexpected pid %d", got)
			}
			return map[string]string{
				runtimeRegistryInstanceEnv: instance.InstanceID,
				"VROOLI_SCENARIO":          "alpha",
				"VROOLI_VARIANT":           "live",
			}, nil
		}
	})
	stop, err := runner.beginRuntimeRegistryStop(ctx, "alpha", "")
	if err != nil {
		t.Fatalf("beginRuntimeRegistryStop: %v", err)
	}
	defer stop.close()
	if len(stop.processRecords) != 1 || stop.processRecords[0].PID != pid {
		t.Fatalf("recovered process records = %#v, want pid %d", stop.processRecords, pid)
	}
}

func TestRunnerStartHealthFailureWritesFailedRuntimeRegistry(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}
	item.Manifest.Lifecycle.Health = &scenario.HealthConfig{
		Checks: []scenario.HealthCheck{{
			Name:     "api",
			Type:     "unsupported",
			Critical: true,
		}},
		Timeout:  25,
		Interval: 1,
	}
	writeLifecycleFixtureManifest(t, root, item.Manifest)

	runner := newLifecycleRunnerForTest(t, root, home, nil)
	_, err = runner.Start("alpha", StartOptions{})
	if err == nil {
		t.Fatal("expected health failure")
	}

	store, openErr := scenarioruntime.NewSQLiteStore(context.Background(), scenarioruntime.Config{HomeDir: home})
	if openErr != nil {
		t.Fatalf("NewSQLiteStore: %v", openErr)
	}
	defer store.Close()

	instances, listErr := store.ListInstances(context.Background(), scenarioruntime.InstanceFilter{Scenario: "alpha"})
	if listErr != nil {
		t.Fatalf("ListInstances: %v", listErr)
	}
	if len(instances) != 1 || instances[0].Status != scenarioruntime.StatusFailed {
		t.Fatalf("instances = %#v, want one failed instance", instances)
	}
	claims, claimErr := store.ListPortClaims(context.Background(), scenarioruntime.PortClaimFilter{InstanceID: instances[0].InstanceID})
	if claimErr != nil {
		t.Fatalf("ListPortClaims: %v", claimErr)
	}
	if len(claims) != 1 || claims[0].Status != scenarioruntime.ClaimStatusReleased {
		t.Fatalf("claims = %#v, want released claim after failed start", claims)
	}
}

func TestRunPhaseDetailedBootstrapsResourceDependencies(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDependencies(scenario.Dependencies{
			Resources: map[string]scenario.Dependency{
				"postgres": {Enabled: true, Required: true},
			},
		}),
	))

	statusCalls := 0
	runCalls := 0
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.resourceStatus = func(_ context.Context, name string, fast bool) (resourcecontrol.Status, error) {
			statusCalls++
			if statusCalls == 1 {
				return resourcecontrol.Status{Resource: resources.Resource{Name: name}, Running: false, StatusCode: resourcecontrol.StatusCodeUnavailable}, nil
			}
			healthy := true
			return resourcecontrol.Status{Resource: resources.Resource{Name: name}, Running: true, Healthy: &healthy, StatusCode: resourcecontrol.StatusCodeOK}, nil
		}
		deps.runResource = func(_ context.Context, name string, args []string, stdout, stderr io.Writer) error {
			runCalls++
			return nil
		}
	})

	result, err := runner.RunPhaseDetailed("alpha", "develop", PhaseOptions{})
	if err != nil {
		t.Fatalf("RunPhaseDetailed(develop): %v", err)
	}
	if result.Status != PhaseExecutionUndefined {
		t.Fatalf("result.Status = %q, want %q", result.Status, PhaseExecutionUndefined)
	}
	if runCalls != 1 {
		t.Fatalf("runCalls = %d, want 1", runCalls)
	}
	if statusCalls < 2 {
		t.Fatalf("statusCalls = %d, want at least 2", statusCalls)
	}
}

func TestEnsureResourceDependenciesWaitsForStartedResourceReadiness(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDependencies(scenario.Dependencies{
			Resources: map[string]scenario.Dependency{
				"postgres": {Enabled: true, Required: true},
			},
		}),
	))

	statusCalls := 0
	now := time.Unix(0, 0)
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.resourceStatus = func(_ context.Context, name string, fast bool) (resourcecontrol.Status, error) {
			statusCalls++
			if statusCalls < 3 {
				healthy := false
				return resourcecontrol.Status{
					Resource:   resources.Resource{Name: name},
					Running:    true,
					Healthy:    &healthy,
					StatusCode: resourcecontrol.StatusCodeUnavailable,
					Health:     "starting",
				}, nil
			}
			healthy := true
			return resourcecontrol.Status{
				Resource:   resources.Resource{Name: name},
				Running:    true,
				Healthy:    &healthy,
				StatusCode: resourcecontrol.StatusCodeOK,
				Health:     "healthy",
			}, nil
		}
		deps.runResource = func(_ context.Context, name string, args []string, stdout, stderr io.Writer) error {
			return nil
		}
		deps.now = func() time.Time { return now }
		deps.sleep = func(d time.Duration) { now = now.Add(d) }
	})
	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}

	failed, err := runner.ensureResourceDependencies(item, StartOptions{})
	if err != nil {
		t.Fatalf("ensureResourceDependencies: %v", err)
	}
	if len(failed) != 0 {
		t.Fatalf("failed resources = %#v, want none", failed)
	}
	if statusCalls != 3 {
		t.Fatalf("statusCalls = %d, want 3", statusCalls)
	}
}

func TestEnsureResourceDependenciesTryStartWaitsThenDegradesOnTimeout(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDependencies(scenario.Dependencies{
			Resources: map[string]scenario.Dependency{
				"qdrant": {Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyTryStart},
			},
		}),
	))

	statusCalls := 0
	now := time.Unix(0, 0)
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.resourceStatus = func(_ context.Context, name string, fast bool) (resourcecontrol.Status, error) {
			statusCalls++
			healthy := false
			return resourcecontrol.Status{
				Resource:   resources.Resource{Name: name},
				Running:    true,
				Healthy:    &healthy,
				StatusCode: resourcecontrol.StatusCodeUnavailable,
				Health:     "starting",
			}, nil
		}
		deps.runResource = func(_ context.Context, name string, args []string, stdout, stderr io.Writer) error {
			return nil
		}
		deps.now = func() time.Time { return now }
		deps.sleep = func(d time.Duration) { now = now.Add(resourceReadyPolicy.Timeout) }
	})
	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}

	failed, err := runner.ensureResourceDependencies(item, StartOptions{})
	if err != nil {
		t.Fatalf("ensureResourceDependencies: %v", err)
	}
	if len(failed) != 1 || failed[0] != "qdrant" {
		t.Fatalf("failed resources = %#v, want [qdrant]", failed)
	}
	if statusCalls < 2 {
		t.Fatalf("statusCalls = %d, want at least 2", statusCalls)
	}
}

func TestFileDependencySpecsIgnoresNonDependencyTopLevelFields(t *testing.T) {
	packageJSON := filepath.Join(t.TempDir(), "package.json")
	testpackage.WriteNodePackageManifest(t, packageJSON, testpackage.NodePackageManifest{
		Name: "fixture",
		Scripts: map[string]string{
			"build": "vite build",
		},
		Dependencies: map[string]string{
			"@local/pkg-a": "file:../pkg-a",
			"react":        "^18.0.0",
		},
		DevDependencies: map[string]string{
			"@local/pkg-b": "file:../pkg-b",
		},
		OptionalDependencies: map[string]string{
			"@local/pkg-c": "file:../pkg-c",
		},
	})

	specs, err := fileDependencySpecsWithDeps(packageJSON, defaultHostProbeDeps())
	if err != nil {
		t.Fatalf("fileDependencySpecs: %v", err)
	}

	want := []string{"file:../pkg-a", "file:../pkg-b", "file:../pkg-c"}
	if len(specs) != len(want) {
		t.Fatalf("spec count = %d, want %d (%v)", len(specs), len(want), specs)
	}
	for i, spec := range specs {
		if spec != want[i] {
			t.Fatalf("spec[%d] = %q, want %q", i, spec, want[i])
		}
	}
}

func TestRunnerStartRejectsCircularDependencies(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()

	alpha := lifecycleFixtureManifest("alpha")
	alpha.Dependencies.Scenarios = map[string]scenario.Dependency{
		"beta": {Required: true},
	}
	writeLifecycleFixtureManifest(t, root, alpha)

	beta := lifecycleFixtureManifest("beta")
	beta.Dependencies.Scenarios = map[string]scenario.Dependency{
		"alpha": {Required: true},
	}
	writeLifecycleFixtureManifest(t, root, beta)

	runner, err := NewRunner(root, home, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	_, err = runner.Start("alpha", StartOptions{})
	if err == nil {
		t.Fatalf("expected circular dependency to fail start")
	}
	if !strings.Contains(err.Error(), "circular scenario dependency detected") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunnerStartBootstrapsTransitiveResourceDependencies(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WritePortRegistry(t, root, nil)

	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDependencies(scenario.Dependencies{
			Scenarios: map[string]scenario.Dependency{
				"beta": {Required: true},
			},
		}),
	))
	testscenario.WriteScenarioService(t, root, "beta", testscenario.ScenarioServiceManifest(
		"beta",
		testscenario.WithDependencies(scenario.Dependencies{
			Resources: map[string]scenario.Dependency{
				"postgres": {Enabled: true, Required: true},
			},
		}),
	))

	var startedResources []string
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.resourceStatus = func(_ context.Context, name string, fast bool) (resourcecontrol.Status, error) {
			for _, started := range startedResources {
				if started == name {
					healthy := true
					return resourcecontrol.Status{
						Resource:   resources.Resource{Name: name},
						Running:    true,
						Healthy:    &healthy,
						StatusCode: resourcecontrol.StatusCodeOK,
						Health:     "healthy",
					}, nil
				}
			}
			return resourcecontrol.Status{
				Resource:   resources.Resource{Name: name},
				Running:    false,
				StatusCode: resourcecontrol.StatusCodeUnavailable,
			}, nil
		}
		deps.runResource = func(_ context.Context, name string, args []string, stdout, stderr io.Writer) error {
			startedResources = append(startedResources, name)
			return nil
		}
	})

	result, err := runner.Start("alpha", StartOptions{})
	if err != nil {
		t.Fatalf("Start(alpha): %v", err)
	}
	if result.Health != "running" {
		t.Fatalf("result.Health = %q, want running", result.Health)
	}
	if got := strings.Join(startedResources, ","); got != "postgres" {
		t.Fatalf("startedResources = %q, want postgres", got)
	}
}

func TestStepConditionsMetSupportsFilesystemEnvAndJSONChecks(t *testing.T) {
	root := "/fixture"
	probe := newFakeHostProbe()
	probe.addDir(root, time.Unix(10, 0))
	probe.addDir(filepath.Join(root, "data"), time.Unix(10, 0))
	probe.addFile(filepath.Join(root, "config.json"), time.Unix(10, 0), 0o644, []byte("{\"services\":[{\"name\":\"api\"}]}\n"))
	probe.lookPath["sh"] = "/bin/sh"
	probe.env["EXTERNAL_ONLY"] = "set"

	item := scenario.Scenario{
		Slug: "alpha",
		Path: root,
		Manifest: scenario.ServiceManifest{
			Dependencies: scenario.Dependencies{
				Resources: map[string]scenario.Dependency{
					"postgres": {Enabled: true},
				},
			},
		},
	}

	condition := &scenario.Condition{
		FileExists:      "config.json",
		DirectoryExists: "data",
		JSONPathExists:  "config.json:services.0.name",
		ResourceEnabled: "postgres",
		CommandExists:   "sh",
		BinaryExists:    "sh",
		EnvVarSet:       "EXTERNAL_ONLY",
	}

	ok, reason, err := stepConditionsMetWithDeps(item, condition, nil, probe.deps())
	if err != nil {
		t.Fatalf("stepConditionsMet: %v", err)
	}
	if !ok || reason != "" {
		t.Fatalf("expected condition to pass, ok=%v reason=%q", ok, reason)
	}

	ok, reason, err = stepConditionsMetWithDeps(item, &scenario.Condition{Always: "false"}, nil, probe.deps())
	if err != nil {
		t.Fatalf("stepConditionsMet(always=false): %v", err)
	}
	if ok || reason != "step disabled by always=false" {
		t.Fatalf("always=false => ok=%v reason=%q", ok, reason)
	}

	ok, reason, err = stepConditionsMetWithDeps(item, &scenario.Condition{FileNotExists: "config.json"}, nil, probe.deps())
	if err != nil {
		t.Fatalf("stepConditionsMet(file_not_exists): %v", err)
	}
	if ok || !strings.Contains(reason, "must not exist") {
		t.Fatalf("file_not_exists => ok=%v reason=%q", ok, reason)
	}

	found, err := jsonPathExistsWithDeps(filepath.Join(root, "config.json"), "config.json:services.0.name", probe.deps())
	if err != nil {
		t.Fatalf("jsonPathExists: %v", err)
	}
	if !found {
		t.Fatalf("expected JSON path to exist")
	}

	found, err = jsonPathExistsWithDeps(filepath.Join(root, "config.json"), "config.json:services.1.name", probe.deps())
	if err != nil {
		t.Fatalf("jsonPathExists missing path: %v", err)
	}
	if found {
		t.Fatalf("expected missing JSON path to return false")
	}
}

func TestStepConditionsMetRejectsDisabledResourceAndInvalidJSON(t *testing.T) {
	root := "/fixture"
	probe := newFakeHostProbe()
	probe.addDir(root, time.Unix(10, 0))
	probe.addFile(filepath.Join(root, "broken.json"), time.Unix(10, 0), 0o644, []byte("{broken"))

	item := scenario.Scenario{
		Slug: "alpha",
		Path: root,
		Manifest: scenario.ServiceManifest{
			Dependencies: scenario.Dependencies{
				Resources: map[string]scenario.Dependency{
					"postgres": {Enabled: false},
				},
			},
		},
	}

	ok, reason, err := stepConditionsMetWithDeps(item, &scenario.Condition{ResourceEnabled: "postgres"}, nil, probe.deps())
	if err != nil {
		t.Fatalf("stepConditionsMet(disabled resource): %v", err)
	}
	if ok || !strings.Contains(reason, `resource "postgres" is disabled`) {
		t.Fatalf("disabled resource => ok=%v reason=%q", ok, reason)
	}

	if _, _, err := stepConditionsMetWithDeps(item, &scenario.Condition{JSONPathExists: "broken.json:services.0.name"}, nil, probe.deps()); err == nil {
		t.Fatalf("expected invalid JSON path source to fail")
	}
}

// TestUIBundleFreshnessTracksBundleFreshness exercises the live ui-bundle
// freshness engine over the bootstrap mtime path (no recorded manifest yet): a
// bundle newer than its source is fresh; a source edit newer than the bundle is
// stale. Replaces the deleted fake-probe test of uiBundleNeedsSetupWithDeps.
func TestUIBundleFreshnessTracksBundleFreshness(t *testing.T) {
	repoRoot := t.TempDir()
	appPath := filepath.Join(repoRoot, "scenarios", "alpha")
	sourceDir := filepath.Join(appPath, "ui", "src")
	uiDir := filepath.Join(appPath, "ui")
	bundlePath := filepath.Join(uiDir, "dist", "index.html")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(bundlePath), 0o755); err != nil {
		t.Fatalf("mkdir dist: %v", err)
	}
	if err := os.WriteFile(filepath.Join(uiDir, "package.json"), []byte("{\"name\":\"fixture-ui\",\"dependencies\":{}}\n"), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	sourcePath := filepath.Join(sourceDir, "main.tsx")
	if err := os.WriteFile(sourcePath, []byte("export default 'hi';\n"), 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}
	if err := os.WriteFile(bundlePath, []byte("<html></html>\n"), 0o644); err != nil {
		t.Fatalf("write bundle: %v", err)
	}

	old := time.Now().Add(-2 * time.Hour)
	chtimes(t, sourcePath, old)
	chtimes(t, bundlePath, time.Now()) // bundle newer than source -> fresh

	r := &Runner{Root: repoRoot}
	component := scenario.Component{Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui"}}
	checkFreshness := func() (bool, string, error) {
		artifacts, err := componentFreshnessArtifacts(appPath, repoRoot, component, defaultHostProbeDeps())
		if err != nil {
			return false, "", err
		}
		verdict, err := r.evaluateArtifactFreshness(artifacts[0], defaultHostProbeDeps())
		return verdict.Stale, verdict.HumanReason, err
	}

	stale, reason, err := checkFreshness()
	if err != nil {
		t.Fatalf("uiBundleFreshness fresh: %v", err)
	}
	if !stale {
		t.Fatalf("missing manifest must require one build, reason=%q", reason)
	}
	artifacts, err := componentFreshnessArtifacts(appPath, repoRoot, component, defaultHostProbeDeps())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.stampArtifactFreshness(artifacts[0]); err != nil {
		t.Fatal(err)
	}
	stale, _, err = checkFreshness()
	if err != nil || stale {
		t.Fatalf("stamped bundle should be fresh: stale=%v err=%v", stale, err)
	}

	// Remove the manifest; the next check must require a build regardless of mtime.
	_ = os.Remove(cliutil.FreshnessManifestPath(bundlePath))

	stale, reason, err = checkFreshness()
	if err != nil {
		t.Fatalf("uiBundleFreshness stale: %v", err)
	}
	if !stale {
		t.Fatalf("stale bundle => stale=%v reason=%q", stale, reason)
	}
}

func TestUIBundleFreshnessNarrowsProtoTypesFileDependencyToImportedFiles(t *testing.T) {
	repoRoot := t.TempDir()
	appPath := filepath.Join(repoRoot, "scenarios", "alpha")
	uiDir := filepath.Join(appPath, "ui")
	sourceDir := filepath.Join(uiDir, "src")
	protoRoot := filepath.Join(repoRoot, "packages", "proto", "gen", "typescript")
	testkitgo.WriteFile(t, filepath.Join(repoRoot, "packages", "proto", ".vrooli", "package.json"), `{
  "$schema": "schemas/package.schema.json",
  "version": "1.0.0",
  "package": {
    "name": "proto",
    "display_name": "Proto",
    "kind": "schema_or_contract",
    "language": "proto",
    "module_identifiers": ["@vrooli/proto-types"],
    "generated_outputs": [{"name": "proto-types", "identifiers": ["@vrooli/proto-types"]}],
    "adoption": {"scenario_adoptable": true, "allowed_consumers": ["scenario_ui"], "adoption_modes": ["file_dependency"]},
    "lifecycle": {},
    "refresh": {"strategy": "none", "restart_running_consumers": false}
  }
}
`)
	testkitgo.WriteFile(t, filepath.Join(uiDir, "package.json"), `{
  "dependencies": {
    "@vrooli/proto-types": "file:../../../packages/proto/gen/typescript"
  }
}
`)
	testkitgo.WriteFile(t, filepath.Join(sourceDir, "App.tsx"), `import { FocusService } from "@vrooli/proto-types/meta-optimization-manager/v1/focus/focus_pb";
export const App = FocusService;
`)
	testkitgo.WriteFile(t, filepath.Join(protoRoot, "meta-optimization-manager", "v1", "focus", "focus_pb.ts"), `import type { CellStatus } from "../shared/model_pb";
export const FocusService = {};
`)
	testkitgo.WriteFile(t, filepath.Join(protoRoot, "meta-optimization-manager", "v1", "shared", "model_pb.ts"), `export enum CellStatus { NOW = 1 }
`)
	testkitgo.WriteFile(t, filepath.Join(protoRoot, "image-tools", "v1", "models", "models_pb.ts"), `export const ImageModel = {};
`)

	artifacts, err := componentFreshnessArtifacts(appPath, repoRoot, scenario.Component{Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui"}}, defaultHostProbeDeps())
	if err != nil {
		t.Fatalf("componentFreshnessArtifacts: %v", err)
	}
	art := artifacts[0]
	inputs := strings.Join(art.Spec.Inputs, "\n")

	if !strings.Contains(inputs, "packages/proto/gen/typescript/meta-optimization-manager/v1/focus/focus_pb.ts") {
		t.Fatalf("inputs missing imported proto file:\n%s", inputs)
	}
	if !strings.Contains(inputs, "packages/proto/gen/typescript/meta-optimization-manager/v1/shared/model_pb.ts") {
		t.Fatalf("inputs missing generated relative proto dependency:\n%s", inputs)
	}
	if strings.Contains(inputs, "packages/proto/gen/typescript/image-tools") {
		t.Fatalf("inputs include unrelated image-tools proto files:\n%s", inputs)
	}
	if strings.Contains(inputs, "packages/proto/gen/typescript\n") {
		t.Fatalf("inputs include whole proto-types package instead of precise files:\n%s", inputs)
	}
}

func TestUIBundleFreshnessFallsBackToWholeProtoTypesPackageWhenImportUnresolved(t *testing.T) {
	repoRoot := t.TempDir()
	appPath := filepath.Join(repoRoot, "scenarios", "alpha")
	uiDir := filepath.Join(appPath, "ui")
	sourceDir := filepath.Join(uiDir, "src")
	protoRoot := filepath.Join(repoRoot, "packages", "proto", "gen", "typescript")
	testkitgo.WriteFile(t, filepath.Join(repoRoot, "packages", "proto", ".vrooli", "package.json"), `{
  "$schema": "schemas/package.schema.json",
  "version": "1.0.0",
  "package": {
    "name": "proto",
    "display_name": "Proto",
    "kind": "schema_or_contract",
    "language": "proto",
    "module_identifiers": ["@vrooli/proto-types"],
    "generated_outputs": [{"name": "proto-types", "identifiers": ["@vrooli/proto-types"]}],
    "adoption": {"scenario_adoptable": true, "allowed_consumers": ["scenario_ui"], "adoption_modes": ["file_dependency"]},
    "lifecycle": {},
    "refresh": {"strategy": "none", "restart_running_consumers": false}
  }
}
`)
	testkitgo.WriteFile(t, filepath.Join(uiDir, "package.json"), `{
  "dependencies": {
    "@vrooli/proto-types": "file:../../../packages/proto/gen/typescript"
  }
}
`)
	testkitgo.WriteFile(t, filepath.Join(sourceDir, "App.tsx"), `import { Missing } from "@vrooli/proto-types/missing/v1/missing_pb";
export const App = Missing;
`)
	testkitgo.WriteFile(t, filepath.Join(protoRoot, "package.json"), `{"name":"@vrooli/proto-types"}
`)

	artifacts, err := componentFreshnessArtifacts(appPath, repoRoot, scenario.Component{Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui"}}, defaultHostProbeDeps())
	if err != nil {
		t.Fatalf("componentFreshnessArtifacts: %v", err)
	}
	art := artifacts[0]
	inputs := strings.Join(art.Spec.Inputs, "\n")

	if !strings.Contains(inputs, "packages/proto/gen/typescript") {
		t.Fatalf("inputs = %q, want whole proto-types fallback", inputs)
	}
}

func TestRunnerLoadScenarioSupportsCustomPathAndMissingScenario(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WritePortRegistry(t, root, nil)

	runner, err := NewRunner(root, home, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	customPath := t.TempDir()
	servicePath := filepath.Join(customPath, ".vrooli", "service.json")
	testscenario.WriteScenarioServiceAtPath(t, customPath, scenario.ServiceManifest{
		Version: "1.0.0",
		Service: scenario.ServiceMetadata{
			DisplayName: "Custom fixture",
		},
	})

	item, err := runner.loadScenario("", customPath)
	if err != nil {
		t.Fatalf("loadScenario(custom): %v", err)
	}
	if item.Slug != filepath.Base(customPath) {
		t.Fatalf("slug = %q, want %q", item.Slug, filepath.Base(customPath))
	}
	if item.Path != customPath {
		t.Fatalf("path = %q, want %q", item.Path, customPath)
	}
	if item.ServicePath != servicePath {
		t.Fatalf("service path = %q, want %q", item.ServicePath, servicePath)
	}

	if _, err := runner.loadScenario("missing", ""); err == nil || !strings.Contains(err.Error(), `scenario "missing" not found`) {
		t.Fatalf("missing scenario error = %v", err)
	}
}

func TestLoadScenarioVariantAppliesManifestProfileAndRejectsUndeclaredVariant(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WritePortRegistry(t, root, nil)
	runner, err := NewRunner(root, home, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	customPath := t.TempDir()
	testscenario.WriteScenarioServiceAtPath(t, customPath, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "profile-fixture"},
		Ports: map[string]scenario.Port{
			"api": {EnvVar: "API_PORT", Range: "15000-19999"},
			"ui":  {EnvVar: "UI_PORT", Range: "20000-24999"},
		},
		Components: map[string]scenario.Component{
			"product-api": {Role: "api", Run: scenario.ComponentRun{Port: "api"}},
			"product-ui":  {Role: "ui", Run: scenario.ComponentRun{Port: "ui"}},
			"lab-api":     {Role: "api", Run: scenario.ComponentRun{Port: "api", Env: map[string]string{"AUDIO_ENABLE_LAB_API": "true"}}},
		},
		Profiles: map[string]scenario.ComponentProfile{
			"default": {Components: []string{"product-api", "product-ui"}, Ports: []string{"api", "ui"}},
			"lab":     {Components: []string{"lab-api"}, Ports: []string{"api"}},
		},
	})

	product, err := runner.loadScenarioVariant("profile-fixture", customPath, "live")
	if err != nil {
		t.Fatalf("load live profile: %v", err)
	}
	if product.Profile != "default" || len(product.Manifest.Components) != 2 || len(product.Manifest.Ports) != 2 {
		t.Fatalf("live selection profile=%q components=%d ports=%d", product.Profile, len(product.Manifest.Components), len(product.Manifest.Ports))
	}
	lab, err := runner.loadScenarioVariant("profile-fixture", customPath, "lab")
	if err != nil {
		t.Fatalf("load lab profile: %v", err)
	}
	if lab.Profile != "lab" || len(lab.Manifest.Components) != 1 || len(lab.Manifest.Ports) != 1 || lab.Manifest.Components["lab-api"].Run.Env["AUDIO_ENABLE_LAB_API"] != "true" {
		t.Fatalf("lab selection profile=%q components=%v ports=%v", lab.Profile, lab.Manifest.Components, lab.Manifest.Ports)
	}
	if _, err := runner.loadScenarioVariant("profile-fixture", customPath, "shadow"); err == nil {
		t.Fatal("undeclared variant profile must not start")
	}
}

func TestWaitForHealthHonorsExplicitTimeoutAndDegradedState(t *testing.T) {
	runner := &Runner{}

	status, err := runner.WaitForHealth(scenario.Scenario{Slug: "alpha"}, nil)
	if err != nil {
		t.Fatalf("WaitForHealth(no checks): %v", err)
	}
	if status != "running" {
		t.Fatalf("status = %q, want running", status)
	}

	degradedItem := scenario.Scenario{
		Slug: "beta",
		Manifest: scenario.ServiceManifest{
			Ports: map[string]scenario.Port{
				"api": {EnvVar: "API_PORT"},
			},
			Lifecycle: scenario.Lifecycle{
				Health: &scenario.HealthConfig{
					Checks: []scenario.HealthCheck{
						{
							Name:     "api",
							Type:     "http",
							Target:   "http://127.0.0.1:${API_PORT}/health",
							Critical: false,
							Timeout:  25,
						},
					},
					Timeout:  25,
					Interval: 1,
				},
			},
		},
	}

	start := time.Now()
	status, err = runner.WaitForHealth(degradedItem, map[string]string{"API_PORT": "1"})
	if err != nil {
		t.Fatalf("WaitForHealth(degraded): %v", err)
	}
	if status != "degraded" {
		t.Fatalf("status = %q, want degraded", status)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("WaitForHealth ignored explicit timeout, elapsed=%s", elapsed)
	}

	unhealthyItem := scenario.Scenario{
		Slug: "gamma",
		Manifest: scenario.ServiceManifest{
			Lifecycle: scenario.Lifecycle{
				Health: &scenario.HealthConfig{
					Checks: []scenario.HealthCheck{
						{
							Name:     "api",
							Type:     "unsupported",
							Critical: true,
						},
					},
					Timeout:  25,
					Interval: 1,
				},
			},
		},
	}

	start = time.Now()
	status, err = runner.WaitForHealth(unhealthyItem, nil)
	if err == nil {
		t.Fatalf("expected unhealthy health checks to fail")
	}
	if status != "unhealthy" {
		t.Fatalf("status = %q, want unhealthy", status)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("WaitForHealth unhealthy timeout took too long: %s", elapsed)
	}
}

func TestWaitForHealthUsesInjectedClockAndSleep(t *testing.T) {
	base := time.Date(2026, 4, 13, 12, 0, 0, 0, time.UTC)
	now := base
	sleepCalls := 0
	runner := &Runner{
		deps: lifecycleDeps{
			now:   func() time.Time { return now },
			sleep: func(duration time.Duration) { sleepCalls++; now = now.Add(duration) },
		},
	}

	item := scenario.Scenario{
		Slug: "delta",
		Manifest: scenario.ServiceManifest{
			Lifecycle: scenario.Lifecycle{
				Health: &scenario.HealthConfig{
					Checks: []scenario.HealthCheck{{
						Name:     "api",
						Type:     "unsupported",
						Critical: true,
					}},
					StartupGracePeriod: 25,
					Timeout:            50,
					Interval:           10,
				},
			},
		},
	}

	status, err := runner.WaitForHealth(item, nil)
	if err == nil {
		t.Fatal("expected unhealthy health checks to fail")
	}
	if status != "unhealthy" {
		t.Fatalf("status = %q, want unhealthy", status)
	}
	if sleepCalls == 0 {
		t.Fatal("expected WaitForHealth to use injected sleep")
	}
	if !now.After(base) {
		t.Fatalf("expected injected clock to advance, now=%s base=%s", now, base)
	}
}

// orphanScenarioItem builds a fixture with two fixed ports and the three
// shared listener PIDs used by the start-time cleanup tests below.
func orphanScenarioItem() scenario.Scenario {
	return scenario.Scenario{
		Slug: "alpha",
		Manifest: scenario.ServiceManifest{
			Ports: map[string]scenario.Port{
				"ui":  {EnvVar: "UI_PORT", Port: intPtr(36235)},
				"api": {EnvVar: "API_PORT", Port: intPtr(18800)},
			},
		},
	}
}

func orphanLifecycleDeps(signaled *[]string) lifecycleDeps {
	return lifecycleDeps{
		inspectPort: func(port int) network.PortInspection {
			switch port {
			case 36235:
				return network.PortInspection{
					Inspection: network.ListenerInspection{Available: true, Tool: "stub"},
					Listeners: []network.PortListener{
						{PID: 101},
						{PID: 202},
					},
				}
			case 18800:
				return network.PortInspection{
					Inspection: network.ListenerInspection{Available: true, Tool: "stub"},
					Listeners:  []network.PortListener{{PID: 303}},
				}
			default:
				return network.PortInspection{}
			}
		},
		readProcessEnv: func(pid int) (map[string]string, error) {
			switch pid {
			case 101:
				return map[string]string{
					"VROOLI_LIFECYCLE_MANAGED": "true",
					"VROOLI_SCENARIO":          "alpha",
				}, nil
			case 202:
				return map[string]string{
					"VROOLI_LIFECYCLE_MANAGED": "true",
					"VROOLI_SCENARIO":          "beta",
				}, nil
			case 303:
				return map[string]string{}, nil
			default:
				return map[string]string{}, nil
			}
		},
		signalPID: func(pid int, force bool) error {
			*signaled = append(*signaled, fmt.Sprintf("%d:%t", pid, force))
			return nil
		},
		isPIDRunning: func(int) bool { return false },
		sleep:        func(time.Duration) {},
	}
}

func TestCleanupFixedPortOrphansRequiresManagedIdentity(t *testing.T) {
	item := orphanScenarioItem()
	var signaled []string
	runner := &Runner{deps: orphanLifecycleDeps(&signaled)}

	if err := runner.cleanupFixedPortOrphans(item); err != nil {
		t.Fatalf("cleanupFixedPortOrphans: %v", err)
	}

	want := []string{"101:false"}
	if len(signaled) != len(want) {
		t.Fatalf("signaled = %v, want %v", signaled, want)
	}
	for i := range want {
		if signaled[i] != want[i] {
			t.Fatalf("signaled[%d] = %q, want %q", i, signaled[i], want[i])
		}
	}
}

func TestVerifyPortsReleased_HappyPath(t *testing.T) {
	calls := 0
	runner := &Runner{
		deps: lifecycleDeps{
			listeningPIDs: func(port int) ([]int, error) {
				calls++
				return nil, nil
			},
			sleep: func(time.Duration) {},
		},
	}
	if err := runner.verifyPortsReleased(scenarioruntime.InstanceKey{Scenario: "alpha"}, map[int]struct{}{21234: {}}); err != nil {
		t.Fatalf("verifyPortsReleased: %v", err)
	}
	if calls != 1 {
		t.Errorf("listeningPIDs called %d times, want 1 (single poll, empty result)", calls)
	}
}

func TestVerifyPortsReleased_StillBoundFails(t *testing.T) {
	runner := &Runner{
		deps: lifecycleDeps{
			listeningPIDs: func(port int) ([]int, error) {
				return []int{99}, nil
			},
			sleep: func(time.Duration) {},
		},
	}
	err := runner.verifyPortsReleased(scenarioruntime.InstanceKey{Scenario: "alpha"}, map[int]struct{}{21234: {}})
	if err == nil {
		t.Fatal("expected error when port stays bound")
	}
	if !strings.Contains(err.Error(), "still bound") {
		t.Errorf("error missing 'still bound': %v", err)
	}
}

func TestVerifyPortsReleased_EventuallyFreesSucceeds(t *testing.T) {
	polls := 0
	runner := &Runner{
		deps: lifecycleDeps{
			listeningPIDs: func(port int) ([]int, error) {
				polls++
				if polls < 3 {
					return []int{99}, nil
				}
				return nil, nil
			},
			sleep: func(time.Duration) {},
		},
	}
	if err := runner.verifyPortsReleased(scenarioruntime.InstanceKey{Scenario: "alpha"}, map[int]struct{}{21234: {}}); err != nil {
		t.Fatalf("verifyPortsReleased: %v", err)
	}
	if polls < 3 {
		t.Errorf("expected at least 3 polls, got %d", polls)
	}
}

func TestVerifyPortsReleased_EmptyPortSetSkips(t *testing.T) {
	runner := &Runner{deps: lifecycleDeps{}}
	if err := runner.verifyPortsReleased(scenarioruntime.InstanceKey{Scenario: "alpha"}, nil); err != nil {
		t.Errorf("empty portsToCheck should be no-op: %v", err)
	}
}

func TestRegistryRuntimeHealthCheckUsesBoundPorts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	port := server.Listener.Addr().(*net.TCPAddr).Port
	item := scenario.Scenario{
		Slug: "alpha",
		Manifest: scenario.ServiceManifest{
			Ports: map[string]scenario.Port{
				"api": {EnvVar: "API_PORT"},
			},
			Lifecycle: scenario.Lifecycle{
				Health: &scenario.HealthConfig{
					Checks: []scenario.HealthCheck{
						{
							Name:     "api",
							Type:     "http",
							Target:   "http://127.0.0.1:${API_PORT}/",
							Critical: true,
							Timeout:  1000,
						},
					},
				},
			},
		},
	}

	runner := &Runner{}
	authorityView := registryRuntimeView{
		Authoritative: true,
		Ports:         map[string]int{"API_PORT": port},
	}
	if !runner.isRegistryRuntimeServingHealthy(item, authorityView) {
		t.Fatalf("expected authoritative registry runtime with bound API_PORT to pass strict health")
	}
	if runner.isRegistryRuntimeServingHealthy(item, registryRuntimeView{}) {
		t.Fatalf("expected non-authoritative view to fail strict health")
	}
	if runner.isRegistryRuntimeServingHealthy(item, registryRuntimeView{Authoritative: true, Ports: map[string]int{"API_PORT": port + 1}}) {
		t.Fatalf("expected authoritative view with wrong port to fail health check")
	}

	// Orphan-squat guard (test-genie resolveURLs parity): a recorded owner PID
	// that is known-dead fails health even though a process answers the bound
	// port — the data plane belongs to an orphan, not this instance.
	deadPID := 99999999
	deadOwnerView := authorityView
	deadOwnerView.Instance.OwnerPID = &deadPID
	deadOwnerView.Instance.OwnerKind = scenarioruntime.OwnerKindLifecycle
	if runner.isRegistryRuntimeServingHealthy(item, deadOwnerView) {
		t.Fatalf("expected dead owner pid to fail health (orphan squat)")
	}
	supervisedOwnerView := authorityView
	supervisedOwnerView.Instance.OwnerPID = &deadPID
	supervisedOwnerView.Instance.OwnerKind = scenarioruntime.OwnerKindSupervisor
	if !runner.isRegistryRuntimeServingHealthy(item, supervisedOwnerView) {
		t.Fatalf("expected supervised runtime with stale launcher pid + healthy probe to pass")
	}
	// A live owner PID still passes once the probe succeeds.
	livePID := os.Getpid()
	liveOwnerView := authorityView
	liveOwnerView.Instance.OwnerPID = &livePID
	liveOwnerView.Instance.OwnerKind = scenarioruntime.OwnerKindLifecycle
	if !runner.isRegistryRuntimeServingHealthy(item, liveOwnerView) {
		t.Fatalf("expected live owner pid + healthy probe to pass")
	}
}

func TestExecuteStopPhaseWarnsOnFailure(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WritePortRegistry(t, root, nil)

	runner, err := NewRunner(root, home, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	item := scenario.Scenario{
		Slug: "alpha",
		Path: root,
		Manifest: scenario.ServiceManifest{
			Lifecycle: scenario.Lifecycle{
				Stop: scenario.Phase{
					Steps: []scenario.PhaseStep{
						{
							Name: "failing-stop",
							Exec: []string{"bash", "-c", "exit 7"},
						},
					},
				},
			},
		},
	}

	var stopLog bytes.Buffer
	if _, err := runner.ExecutePhaseDetailed(item, "stop", nil, &stopLog, &stopLog); err != nil {
		t.Fatalf("ExecutePhaseDetailed(stop): %v", err)
	}
	if !strings.Contains(stopLog.String(), "[WARNING] Stop step completed with non-zero exit: failing-stop") {
		t.Fatalf("expected stop warning log, got %q", stopLog.String())
	}
}

func TestLocalReplacePathsSupportsInlineAndBlockForms(t *testing.T) {
	goModPath := filepath.Join(t.TempDir(), "go.mod")
	data := `module fixture

go 1.23.0

replace github.com/example/alpha => ../alpha

replace (
	github.com/example/beta => ../beta
	github.com/example/gamma => ../gamma
)
`
	testkitgo.WriteFile(t, goModPath, data)

	paths, err := localReplaceDirs(goModPath)
	if err != nil {
		t.Fatalf("localReplacePaths: %v", err)
	}
	if got := strings.Join(paths, ","); got != "../alpha,../beta,../gamma" {
		t.Fatalf("paths = %q", got)
	}
}

func TestRunnerStartEnforcesScenarioHostRequirements(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	var captured vrooliruntime.Options
	calls := 0
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.enforceHostRequirements = func(_ context.Context, opts vrooliruntime.Options) (hostreqkit.Report, error) {
			captured = opts
			calls++
			return hostreqkit.Report{}, nil
		}
		// Short-circuit the actual phase execution by forcing a "healthy" early
		// return path is not possible here; instead keep the runResource/status
		// defaults — phases will try to execute the fixture's steps. Since this
		// test cares only about whether enforcement fires BEFORE phase work, we
		// override the phase runner via the condition: the fixture declares an
		// api binary build that runs bash. To avoid actually booting, we stub
		// resource status/runResource (no resource deps exist for alpha, so
		// these are effectively unused).
		deps.resourceStatus = func(_ context.Context, name string, fast bool) (resourcecontrol.Status, error) {
			return resourcecontrol.Status{Resource: resources.Resource{Name: name}, Running: true, StatusCode: resourcecontrol.StatusCodeOK}, nil
		}
		deps.runResource = func(_ context.Context, name string, args []string, stdout, stderr io.Writer) error {
			return nil
		}
	})

	// Trigger enforcement by invoking the scenario start path indirectly:
	// loadScenario + call the unexported enforcer. This keeps the test
	// hermetic — we do not need to bring up the full phase runtime, but we
	// still verify the scope passed to the hook.
	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}
	if err := runner.enforceScenarioHostRequirements(context.Background(), item); err != nil {
		t.Fatalf("enforceScenarioHostRequirements: %v", err)
	}
	if calls != 1 {
		t.Fatalf("enforce calls = %d, want 1", calls)
	}
	if captured.Scenarios != "" {
		t.Fatalf("Scenarios = %q, want empty when scenario path is provided", captured.Scenarios)
	}
	if len(captured.ScenarioPaths) != 1 || captured.ScenarioPaths[0] != item.Path {
		t.Fatalf("ScenarioPaths = %#v, want [%q]", captured.ScenarioPaths, item.Path)
	}
	if captured.Resources != "none" {
		t.Fatalf("Resources = %q, want none", captured.Resources)
	}
	if captured.Environment != "development" {
		t.Fatalf("Environment = %q, want development", captured.Environment)
	}
	if captured.When != "develop" {
		t.Fatalf("When = %q, want develop", captured.When)
	}
	if !captured.AutoInstall {
		t.Fatal("AutoInstall must be true")
	}
	if captured.Label != "scenario-tree:alpha" {
		t.Fatalf("Label = %q, want scenario-tree:alpha", captured.Label)
	}
}

func TestScenarioTreeHasRequiredHostRequirementsIsConservative(t *testing.T) {
	item := scenario.Scenario{
		Path: "/tmp/alpha",
		Manifest: scenario.ServiceManifest{
			HostTools: []hostreqspec.Declaration{{Name: "ffmpeg", Required: false}},
		},
	}
	if scenarioTreeHasRequiredHostRequirements(item, []string{item.Path}) {
		t.Fatal("optional-only host tree requires no restart preflight")
	}
	item.Manifest.HostTools[0].Required = true
	if !scenarioTreeHasRequiredHostRequirements(item, []string{item.Path}) {
		t.Fatal("required host declaration must retain restart preflight")
	}
}

func TestRunnerStartPropagatesHostRequirementErrors(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.enforceHostRequirements = func(context.Context, vrooliruntime.Options) (hostreqkit.Report, error) {
			return hostreqkit.Report{}, errors.New("docker missing")
		}
	})
	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}
	if err := runner.enforceScenarioHostRequirements(context.Background(), item); err == nil || !strings.Contains(err.Error(), "docker missing") {
		t.Fatalf("expected docker missing error, got %v", err)
	}
}

func TestRunnerEnforcesResourceHostRequirementsBeforeStart(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixtureManifest(t, root, testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDependencies(scenario.Dependencies{
			Resources: map[string]scenario.Dependency{
				"postgres": {Enabled: true, Required: true},
			},
		}),
	))

	callOrder := []string{}
	var capturedResource vrooliruntime.Options
	statusCalls := 0
	now := time.Unix(0, 0)
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.enforceHostRequirements = func(_ context.Context, opts vrooliruntime.Options) (hostreqkit.Report, error) {
			callOrder = append(callOrder, "enforce:"+opts.Label)
			if opts.Resources == "postgres" {
				capturedResource = opts
			}
			return hostreqkit.Report{}, nil
		}
		deps.resourceStatus = func(_ context.Context, name string, fast bool) (resourcecontrol.Status, error) {
			statusCalls++
			// First call (before start) reports unavailable so start runs; the
			// wait-for-ready loop then sees a ready resource on subsequent polls.
			if statusCalls == 1 {
				return resourcecontrol.Status{Resource: resources.Resource{Name: name}, Running: false, StatusCode: resourcecontrol.StatusCodeUnavailable}, nil
			}
			return resourcecontrol.Status{Resource: resources.Resource{Name: name}, Running: true, StatusCode: resourcecontrol.StatusCodeOK}, nil
		}
		deps.runResource = func(_ context.Context, name string, args []string, stdout, stderr io.Writer) error {
			callOrder = append(callOrder, "run:"+name+":"+strings.Join(args, ","))
			return nil
		}
		deps.now = func() time.Time { return now }
		deps.sleep = func(d time.Duration) { now = now.Add(d) }
	})

	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}

	_, err = runner.ensureResourceDependencies(item, StartOptions{})
	if err != nil {
		t.Fatalf("ensureResourceDependencies: %v", err)
	}

	if capturedResource.Resources != "postgres" {
		t.Fatalf("expected enforce call for postgres, got %+v", capturedResource)
	}
	if capturedResource.Environment != "development" {
		t.Fatalf("Environment = %q, want development", capturedResource.Environment)
	}
	if capturedResource.Scenarios != "none" {
		t.Fatalf("Scenarios = %q, want none", capturedResource.Scenarios)
	}
	if capturedResource.Label != "resource:postgres" {
		t.Fatalf("Label = %q, want resource:postgres", capturedResource.Label)
	}

	// Enforcement must happen BEFORE the run:postgres:start call.
	enforceIdx, runIdx := -1, -1
	for i, entry := range callOrder {
		if entry == "enforce:resource:postgres" && enforceIdx == -1 {
			enforceIdx = i
		}
		if entry == "run:postgres:start" && runIdx == -1 {
			runIdx = i
		}
	}
	if enforceIdx == -1 || runIdx == -1 {
		t.Fatalf("missing expected calls in order: %v", callOrder)
	}
	if enforceIdx >= runIdx {
		t.Fatalf("enforce (idx=%d) must precede run (idx=%d) in %v", enforceIdx, runIdx, callOrder)
	}
}

func TestRunnerHostRequirementEnforcementUsesRunnerEnvironment(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")

	var captured vrooliruntime.Options
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.enforceHostRequirements = func(_ context.Context, opts vrooliruntime.Options) (hostreqkit.Report, error) {
			captured = opts
			return hostreqkit.Report{}, nil
		}
	})
	runner.Environment = "production"

	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatalf("Load(alpha): %v", err)
	}
	if err := runner.enforceScenarioHostRequirements(context.Background(), item); err != nil {
		t.Fatalf("enforceScenarioHostRequirements: %v", err)
	}
	if captured.Environment != "production" {
		t.Fatalf("Environment = %q, want production", captured.Environment)
	}
}

func TestNewRunnerUsesEnvironmentOverrideForScenarioPreflight(t *testing.T) {
	t.Setenv(lifecycleEnvironmentEnv, "production")
	runner, err := NewRunner(t.TempDir(), t.TempDir(), io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	if runner.Environment != "production" {
		t.Fatalf("Environment = %q, want production", runner.Environment)
	}
}

func TestNewRunnerUsesLastCompletedSetupEnvironment(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv(lifecycleEnvironmentEnv, "")
	check := func(root, want string) {
		t.Helper()
		runner, err := NewRunner(root, home, io.Discard, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if runner.Environment != want {
			t.Fatalf("environment = %q, want %q", runner.Environment, want)
		}
	}
	check(root, "development")
	if err := projectstate.MarkBootstrapComplete(home, root, "production"); err != nil {
		t.Fatal(err)
	}
	check(root, "production")
	check(t.TempDir(), "development")
	t.Setenv(lifecycleEnvironmentEnv, "development")
	check(root, "development")
	t.Setenv(lifecycleEnvironmentEnv, "")
	if err := projectstate.MarkBootstrapComplete(home, root, "minimal"); err != nil {
		t.Fatal(err)
	}
	check(root, "minimal")
}

func TestLifecycleStepEnvAugmentsUserToolPath(t *testing.T) {
	home := t.TempDir()
	for _, relative := range []string{"go/bin", ".local/bin", "bin", ".vrooli/bin"} {
		if err := os.MkdirAll(filepath.Join(home, relative), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	existing := strings.Join([]string{"/opt/homebrew/bin", "/usr/local/go/bin", "/usr/local/bin"}, string(os.PathListSeparator))
	env := lifecycleStepEnv("setup", map[string]string{
		"HOME": home,
		"PATH": existing,
	})
	pathEntries := strings.Split(values.EnvValue(env, "PATH"), string(os.PathListSeparator))
	wantPrefix := []string{
		filepath.Join(home, "go", "bin"),
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, "bin"),
		filepath.Join(home, ".vrooli", "bin"),
	}
	if len(pathEntries) < len(wantPrefix) || !strings.EqualFold(strings.Join(pathEntries[:len(wantPrefix)], "\x00"), strings.Join(wantPrefix, "\x00")) {
		t.Fatalf("PATH prefix = %v, want %v", pathEntries, wantPrefix)
	}
	if got := values.EnvValue(env, "CI"); got != "true" {
		t.Fatalf("CI = %q, want true", got)
	}
}

func TestCredentialGapSummaryTreatsOptionalGapsAsAdvisory(t *testing.T) {
	var output bytes.Buffer
	runner := &Runner{Err: &output}
	runner.printCredentialGapSummary(ports.Environment{
		CredentialProvider: credentialauthority.ProviderAvailable,
		CredentialGaps: []resourceenv.MissingCredential{{
			Resource:    "opencode",
			Env:         "CLOUDFLARE_API_TOKEN",
			Required:    false,
			Remediation: "provision it",
		}},
	})

	text := output.String()
	if !strings.Contains(text, "running normally") {
		t.Fatalf("summary = %q, want normal-running wording", text)
	}
	if strings.Contains(text, "degraded resources") {
		t.Fatalf("summary = %q, optional-only gaps must not be called degraded", text)
	}
}

func TestCredentialGapLoggingEscalatesRequiredOrProviderGaps(t *testing.T) {
	tests := []struct {
		name      string
		env       ports.Environment
		wantLevel string
	}{
		{
			name: "optional and available",
			env: ports.Environment{
				CredentialProvider: credentialauthority.ProviderAvailable,
				CredentialGaps:     []resourceenv.MissingCredential{{Env: "OPTIONAL_KEY"}},
			},
			wantLevel: "level=INFO",
		},
		{
			name: "required and available",
			env: ports.Environment{
				CredentialProvider: credentialauthority.ProviderAvailable,
				CredentialGaps:     []resourceenv.MissingCredential{{Env: "REQUIRED_KEY", Required: true}},
			},
			wantLevel: "level=WARN",
		},
		{
			name: "optional and provider unavailable",
			env: ports.Environment{
				CredentialProvider: credentialauthority.ProviderUnavailable,
				CredentialGaps:     []resourceenv.MissingCredential{{Env: "OPTIONAL_KEY"}},
			},
			wantLevel: "level=WARN",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			runner := &Runner{Logger: logger}
			runner.logCredentialGaps("demo", test.env)
			if !strings.Contains(logs.String(), test.wantLevel) {
				t.Fatalf("logs = %q, want %s", logs.String(), test.wantLevel)
			}
		})
	}
}
