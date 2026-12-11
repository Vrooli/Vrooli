//nolint:goconst // test data deliberately reuses stable command fixtures.
package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	hostreqspec "github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/onboardinghandoff"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	"github.com/vrooli/vrooli/internal/projectstate"
	"github.com/vrooli/vrooli/internal/resources"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	setupassets "github.com/vrooli/vrooli/internal/setup/assets"
	"github.com/vrooli/vrooli/internal/setupprivilege"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/shell/shelltest"
	"github.com/vrooli/vrooli/internal/testenv"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/setup/v1"
)

func TestRunSetupReportsFailureInsteadOfCompletion(t *testing.T) {
	svc := stubSetupDeps(t)
	svc.deps.currentHost = func() vrooliruntime.Host {
		return vrooliruntime.Host{OS: "test", SupportsSetup: false}
	}

	var progress bytes.Buffer
	err := svc.RunSetupWithOptions(t.TempDir(), t.TempDir(), Options{}, &progress, &progress)
	if err == nil {
		t.Fatal("RunSetupWithOptions succeeded on an unsupported host")
	}
	output := progress.String()
	if !strings.Contains(output, "stopped after") {
		t.Fatalf("progress = %q, want failed phase event", output)
	}
	if strings.Contains(output, "SETUP  · Complete") {
		t.Fatalf("progress = %q, must not report complete after failure", output)
	}
}

func TestPlanScenarioAssetsSkipsScenariosWithoutAssetPlans(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scenarios", "alpha", ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	previewCalls := 0
	flow := setupFlow{
		service: &setupService{deps: setupDeps{ensureRequirements: func(vrooliruntime.EnsureOptions, hostreq.Resolution) (vrooliruntime.Report, error) {
			previewCalls++
			return vrooliruntime.Report{}, nil
		}}},
		root:   root,
		opts:   Options{Scenarios: "alpha"},
		stdout: io.Discard,
	}
	plans, err := flow.planScenarioAssets(hostreq.Resolution{}, vrooliruntime.EnsureOptions{})
	if err != nil {
		t.Fatalf("planScenarioAssets: %v", err)
	}
	if len(plans) != 0 || previewCalls != 0 {
		t.Fatalf("plans=%d preview calls=%d; scenarios without declared asset plans must not add setup work", len(plans), previewCalls)
	}
}

func TestPlanScenarioAssetsUsesSelectedScenarioManifestAndToolPreview(t *testing.T) {
	root := t.TempDir()
	plan, _, found, err := setupassets.LoadScenarioPlan(filepath.Clean(filepath.Join("..", "..")), "compute-manager")
	if err != nil || !found {
		t.Fatalf("load source fixture plan: found=%v err=%v", found, err)
	}
	planPath := filepath.Join(root, "scenarios", "compute-manager", ".vrooli", "setup-assets.json")
	if err := os.MkdirAll(filepath.Dir(planPath), 0o755); err != nil {
		t.Fatal(err)
	}
	planBytes, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, planBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	previewCalls, inspectCalls := 0, 0
	toolPackages := []hostreqkit.ToolStatus{
		{Name: "qemu", PackageName: "qemu-system-x86"},
		{Name: "qemu-arm", PackageName: "qemu-system-arm"},
		{Name: "cloud-localds", PackageName: "cloud-image-utils"},
	}
	flow := setupFlow{
		service: &setupService{deps: setupDeps{
			ensureRequirements: func(opts vrooliruntime.EnsureOptions, _ hostreq.Resolution) (vrooliruntime.Report, error) {
				previewCalls++
				if !opts.DryRun {
					t.Fatal("asset tool validation must use a read-only host-tool preview")
				}
				return vrooliruntime.Report{Host: hostreqkit.Host{OS: "linux", PackageManager: "apt"}, Tools: toolPackages}, nil
			},
			inspectSetupAssetPlan: func(_ context.Context, gotRoot string, gotPlan setupassets.Plan, gotPath string) (setupassets.Inspection, error) {
				inspectCalls++
				if gotRoot != root || gotPath != planPath || len(gotPlan.Images) != 2 {
					t.Fatalf("inspected wrong selected asset plan: root=%q path=%q images=%d", gotRoot, gotPath, len(gotPlan.Images))
				}
				return setupassets.Inspection{DestinationFreeBytes: 120_000_000_000, GrowthHeadroomBytes: 25_000_000_000}, nil
			},
		}},
		root:   root,
		opts:   Options{Context: context.Background(), Scenarios: "compute-manager"},
		stdout: io.Discard,
	}
	plans, err := flow.planScenarioAssets(hostreq.Resolution{}, vrooliruntime.EnsureOptions{})
	if err != nil {
		t.Fatalf("planScenarioAssets: %v", err)
	}
	if len(plans) != 1 || plans[0].name != "compute-manager" || previewCalls != 1 || inspectCalls != 1 {
		t.Fatalf("plans=%+v previewCalls=%d inspectCalls=%d", plans, previewCalls, inspectCalls)
	}
}

func TestApplyAssetPlansUsesTheActiveSetupPrivilegeSession(t *testing.T) {
	session := &setupAssetSessionStub{}
	called := false
	service := &setupService{deps: setupDeps{
		applySetupAssetPlan: func(_ context.Context, _, name, _ string, _ setupassets.Inspection, _, _ io.Writer, got setupprivilege.A2AssetCommitSession) error {
			called = true
			if name != "compute-manager" || got != session {
				t.Fatalf("asset apply name/session = %q/%T, want compute-manager/%T", name, got, session)
			}
			if session.closed {
				t.Fatal("setup privilege session closed before asset commit")
			}
			return nil
		},
	}}
	flow := setupFlow{service: service, opts: Options{Context: context.Background(), SudoMode: "ask"}, stdout: io.Discard, stderr: io.Discard}
	resolved := resolvedSetup{
		ensure:     vrooliruntime.EnsureOptions{SetupPrivilegeSession: session},
		assetPlans: []scenarioAssetPlan{{name: "compute-manager"}},
	}
	if err := flow.applyAssetPlans(resolved); err != nil {
		t.Fatalf("applyAssetPlans: %v", err)
	}
	if !called {
		t.Fatal("asset plan was not applied")
	}
}

type setupAssetSessionStub struct{ closed bool }

func (*setupAssetSessionStub) InstallPackage(string, string) error                  { return nil }
func (*setupAssetSessionStub) InstallAptRepository(string, []byte, string) error    { return nil }
func (*setupAssetSessionStub) InstallOnboardingApplyGrant([]string, []string) error { return nil }
func (*setupAssetSessionStub) InstallAppArmorProfile(string) error                  { return nil }
func (s *setupAssetSessionStub) CommitA2Assets(context.Context, string, setupprivilege.A2AssetReceipt) error {
	return nil
}
func (s *setupAssetSessionStub) Close() error { s.closed = true; return nil }

func TestScenarioSetupKeepsPrivilegeSessionThroughAssetCommit(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	plan, _, found, err := setupassets.LoadScenarioPlan(filepath.Clean(filepath.Join("..", "..")), "compute-manager")
	if err != nil || !found {
		t.Fatalf("load A2 fixture plan: found=%v err=%v", found, err)
	}
	planPath := filepath.Join(root, "scenarios", "compute-manager", ".vrooli", "setup-assets.json")
	if err := os.MkdirAll(filepath.Dir(planPath), 0o755); err != nil {
		t.Fatal(err)
	}
	planBytes, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, planBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	session := &setupAssetSessionStub{}
	svc := stubSetupDeps(t)
	svc.deps.resolveHostRequirements = func(string, string, hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{Tools: []hostreqspec.ResolvedRequirement{{Name: "qemu"}}}, nil
	}
	svc.deps.elevationFacts = func() hostreqkit.ElevationFacts {
		return hostreqkit.ElevationFacts{Platform: "linux", Elevated: false, CanElevate: true, Mechanism: "sudo"}
	}
	svc.deps.osExecutable = func() (string, error) { return "/reviewed/vrooli", nil }
	svc.deps.newSetupPrivilegeSession = func(_ context.Context, executable string, _, _ io.Writer) setupPrivilegeSession {
		if executable != "/reviewed/vrooli" {
			t.Fatalf("session executable = %q", executable)
		}
		return session
	}
	toolReport := vrooliruntime.Report{Host: hostreqkit.Host{OS: "linux", PackageManager: "apt"}, Tools: []hostreqkit.ToolStatus{
		{Name: "qemu", PackageName: "qemu-system-x86"},
		{Name: "qemu-arm", PackageName: "qemu-system-arm"},
		{Name: "cloud-localds", PackageName: "cloud-image-utils"},
	}}
	ensureCalls := 0
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, _ hostreq.Resolution) (vrooliruntime.Report, error) {
		ensureCalls++
		if ensureCalls == 1 {
			if !opts.DryRun || opts.SetupPrivilegeSession != nil {
				t.Fatal("asset package preview must remain read-only and outside the worker")
			}
			return toolReport, nil
		}
		if opts.DryRun || opts.SetupPrivilegeSession != session || session.closed {
			t.Fatal("scenario requirements must use the open setup session")
		}
		return toolReport, nil
	}
	svc.deps.inspectSetupAssetPlan = func(context.Context, string, setupassets.Plan, string) (setupassets.Inspection, error) {
		return setupassets.Inspection{DestinationFreeBytes: 120_000_000_000, GrowthHeadroomBytes: 25_000_000_000}, nil
	}
	assetCalled := false
	svc.deps.applySetupAssetPlan = func(_ context.Context, _, scenario, _ string, _ setupassets.Inspection, _, _ io.Writer, got setupprivilege.A2AssetCommitSession) error {
		assetCalled = true
		if scenario != "compute-manager" || got != session || session.closed {
			t.Fatal("scenario asset commit did not receive the active session")
		}
		return nil
	}
	if err := svc.runScenarioHostSetup(root, home, Options{Context: context.Background(), ScenarioName: "compute-manager", SudoMode: "ask"}, io.Discard, io.Discard); err != nil {
		t.Fatalf("runScenarioHostSetup: %v", err)
	}
	if ensureCalls != 2 || !assetCalled || !session.closed {
		t.Fatalf("ensure calls=%d asset called=%v session closed=%v", ensureCalls, assetCalled, session.closed)
	}
}

// AI_CHECK: GO_MIGRATION_TEST_QUALITY=4 | LAST: 2026-04-16

func TestMarkCompleteWritesSetupMarker(t *testing.T) {
	root := t.TempDir()
	home := testenv.RuntimeHome(t)

	if err := markComplete(home, root); err != nil {
		t.Fatalf("markComplete: %v", err)
	}

	locator, err := projectstate.NewLocator(home, root)
	if err != nil {
		t.Fatalf("NewLocator: %v", err)
	}
	setupMarker := locator.BootstrapCompletePath()
	payload := testkitgo.ReadJSONFile(t, setupMarker)
	if payload["setup_version"] != "2.0.0" {
		t.Fatalf("setup_version = %v", payload["setup_version"])
	}
	if payload["project_key"] != locator.ProjectKey() {
		t.Fatalf("project_key = %v, want %q", payload["project_key"], locator.ProjectKey())
	}
	if _, err := os.Stat(locator.ResourcesPopulatedPath()); !os.IsNotExist(err) {
		t.Fatalf("expected no resources marker, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".vrooli", "state")); !os.IsNotExist(err) {
		t.Fatalf("expected no repo-local setup state, got %v", err)
	}
}

func TestEnsureBootstrapPackageManagerInstallsHomebrewOnFreshDarwin(t *testing.T) {
	brewReady := false
	lookPath := func(name string) (string, error) {
		switch name {
		case "curl":
			return "/usr/bin/curl", nil
		case "brew":
			if brewReady {
				return "/opt/homebrew/bin/brew", nil
			}
		}
		return "", exec.ErrNotFound
	}
	var calls []shell.Spec
	run := func(spec shell.Spec) error {
		calls = append(calls, spec)
		switch spec.Name {
		case "curl":
			for index, arg := range spec.Args {
				if arg == "-o" && index+1 < len(spec.Args) {
					return os.WriteFile(spec.Args[index+1], []byte(shelltest.BashShebang()+""), 0o700)
				}
			}
			t.Fatal("curl did not receive an output path")
		case "/bin/bash":
			brewReady = true
			if !strings.Contains(strings.Join(spec.Env, "\n"), "NONINTERACTIVE=1") {
				t.Fatal("Homebrew installer was not made non-interactive")
			}
		}
		return nil
	}
	err := ensureBootstrapPackageManager(
		vrooliruntime.Host{OS: "darwin"}, t.TempDir(), vrooliruntime.EnsureOptions{}, lookPath, run,
	)
	if err != nil {
		t.Fatalf("ensureBootstrapPackageManager: %v", err)
	}
	if len(calls) != 2 || calls[0].Name != "curl" || calls[1].Name != "/bin/bash" {
		t.Fatalf("calls = %#v, want curl then /bin/bash", calls)
	}
}

func TestEnsureBootstrapPackageManagerLeavesLinuxPackageManagerAlone(t *testing.T) {
	calls := 0
	err := ensureBootstrapPackageManager(
		vrooliruntime.Host{OS: "linux", PackageManager: "apt-get"}, t.TempDir(), vrooliruntime.EnsureOptions{},
		func(string) (string, error) { calls++; return "", exec.ErrNotFound },
		func(shell.Spec) error { calls++; return nil },
	)
	if err != nil {
		t.Fatalf("ensureBootstrapPackageManager: %v", err)
	}
	if calls != 0 {
		t.Fatalf("linux package-manager bootstrap made %d calls, want none", calls)
	}
}

func TestRepoMaintainsCanonicalInstallContract(t *testing.T) {
	repoRoot := testkitgo.ProjectRoot(t)

	makefileData, err := os.ReadFile(filepath.Join(repoRoot, "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	makefileContents := string(makefileData)
	if !strings.Contains(makefileContents, "install: build verify-supervisory-build ##") {
		t.Fatalf("Makefile missing build and supervisory qualification install contract")
	}
	if !strings.Contains(makefileContents, `--install-project-bundle "$(BUILD_DIR)" "$(INSTALL_DIR)" "$(SOURCE_ROOT_POINTER)" "$(CURDIR)"`) {
		t.Fatal("Makefile must route installation through the project bundle transaction")
	}
	if !strings.Contains(makefileContents, `rebaseline: build verify-supervisory-build ##`) || !strings.Contains(makefileContents, `runtime update rebaseline "$$bundle/vrooli"`) {
		t.Fatal("Makefile must expose operator-gated rebaseline from a prepared project bundle")
	}
}

func TestRunSetupUsesNativeRuntimeAndMarksComplete(t *testing.T) {
	svc := stubSetupDeps(t)
	svc.deps.elevationFacts = func() hostreqkit.ElevationFacts {
		return hostreqkit.ElevationFacts{Platform: "linux", Elevated: true, CanElevate: true, Mechanism: "root"}
	}

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}

	sequence := []string{}
	brokerInstallCalls := 0
	svc.deps.installPrivilegeBroker = func(_ context.Context, _ string, opts Options, _, _ io.Writer) (privilegebroker.SetupStatus, error) {
		brokerInstallCalls++
		if opts.setupPrivilegeSession != nil {
			t.Fatal("already-elevated setup must not create a sudo session")
		}
		sequence = append(sequence, "broker")
		return privilegebroker.SetupStatus{Supported: true, Available: true}, nil
	}
	svc.deps.ensureBootstrapTools = func(gotHome string, opts vrooliruntime.EnsureOptions) error {
		sequence = append(sequence, "bootstrap")
		if gotHome != home {
			t.Fatalf("bootstrap home = %q, want %q", gotHome, home)
		}
		return nil
	}
	runtimeCalls := 0
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		sequence = append(sequence, "requirements")
		runtimeCalls++
		if opts.DryRun {
			t.Fatal("expected non-dry-run setup to execute real install/apply path")
		}
		if !opts.AutoInstall {
			t.Fatal("expected AutoInstall to remain enabled during setup execution")
		}
		if opts.SetupPrivilegeSession != nil {
			t.Fatal("already-elevated setup must apply requirements directly")
		}
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}
	markCompleteCalled := false
	svc.deps.markComplete = func(gotHome, gotRoot string) error {
		markCompleteCalled = true
		if gotHome != home || gotRoot != root {
			t.Fatalf("markComplete inputs = (%q, %q), want (%q, %q)", gotHome, gotRoot, home, root)
		}
		return nil
	}
	schemaSyncCalled := false
	svc.deps.syncResourceSchema = func(root string) error {
		schemaSyncCalled = true
		return nil
	}
	manager := &stubCLIInstallManager{}
	svc.deps.newCLIInstallManager = func(root, home string) (cliInstallManager, error) {
		manager.root = root
		manager.home = home
		return manager, nil
	}

	stdout := &strings.Builder{}
	if err := svc.RunSetupWithOptions(root, home, Options{Resources: "none", SudoMode: "ask"}, stdout, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	for _, expected := range []string{
		"[INFO]    Checking bootstrap tools (git, go)...",
		"[INFO]    Applying selected host requirements...",
		"[INFO]    Generating repository packages needed by the control plane...",
		"[INFO]    Configuring the credential backend...",
		"[INFO]    Refreshing the bootstrap and selected scenario CLIs...",
		// The completion phase states a verified verdict. The configuration
		// marker is absent in this fixture, so the honest last word is that
		// configuration is still pending, not an unconditional success.
		"[INFO]    Bootstrap setup completed; configuration remains pending until onboarding reports completion.",
	} {
		if !strings.Contains(stdout.String(), expected) {
			t.Fatalf("setup output missing %q:\n%s", expected, stdout.String())
		}
	}
	if strings.Contains(stdout.String(), "Setup completed successfully.") {
		t.Fatalf("setup still prints an unconditional success line:\n%s", stdout.String())
	}
	if runtimeCalls != 1 {
		t.Fatalf("ensureRequirements calls = %d, want 1", runtimeCalls)
	}
	if brokerInstallCalls != 1 {
		t.Fatalf("privilege broker install calls = %d, want one setup-scoped install", brokerInstallCalls)
	}
	if got := strings.Join(sequence, ","); got != "bootstrap,broker,requirements" {
		t.Fatalf("setup order = %q, want bootstrap,broker,requirements", got)
	}
	if !markCompleteCalled {
		t.Fatal("expected markCompleteFn to be called")
	}
	if schemaSyncCalled {
		t.Fatal("did not expect syncResourceSchemaFn for resources=none")
	}
	if manager.installEnabledResourceCalls != 0 {
		t.Fatalf("InstallEnabledResourceCLIs calls = %d, want 0 for resources=none", manager.installEnabledResourceCalls)
	}
	if manager.installAllScenarioCalls != 0 {
		t.Fatalf("InstallAllScenarioCLIs calls = %d, want 0 for scenarios=none", manager.installAllScenarioCalls)
	}
	if manager.root != root || manager.home != home {
		t.Fatalf("manager inputs = (%q, %q), want (%q, %q)", manager.root, manager.home, root, home)
	}
	if _, err := os.Stat(filepath.Join(root, "data")); err != nil {
		t.Fatalf("expected data dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".vrooli", "logs")); !os.IsNotExist(err) {
		t.Fatalf("expected no repo-local logs dir, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".vrooli", "state")); !os.IsNotExist(err) {
		t.Fatalf("expected no repo-local state dir, got %v", err)
	}
	locator, err := projectstate.NewLocator(home, root)
	if err != nil {
		t.Fatalf("NewLocator: %v", err)
	}
	if _, err := os.Stat(locator.SetupStateDir()); err != nil {
		t.Fatalf("expected user-home setup state dir: %v", err)
	}
}

func TestRunSetupWritesConfigurationPendingResultForQueuedInput(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	resultPath := filepath.Join(t.TempDir(), "setup-result.json")
	projectScenario := writeProjectFixture(t, root)
	testenv.SetIdentityEnv(t, map[string]string{"HOME": home})
	t.Cleanup(func() { _ = operatorcapability.Replace(nil) })
	if err := operatorcapability.Replace(nil); err != nil {
		t.Fatalf("clear operator-input queue: %v", err)
	}

	svc.deps.currentHost = func() vrooliruntime.Host {
		return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(string, string, hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}
	svc.deps.discoverCapabilities = func(context.Context, string, string) ([]operatorcapability.Status, error) {
		return nil, nil
	}
	svc.deps.configureCredentialBackend = func(context.Context, io.Writer, io.Writer, string) error {
		return operatorcapability.Enqueue(operatorcapability.Request{
			ID:       "credential-store-passphrase",
			Kind:     operatorcapability.KindSecret,
			Title:    "Protect the encrypted credential store",
			Required: true,
		})
	}
	svc.deps.newCLIInstallManager = func(root, home string) (cliInstallManager, error) {
		return &stubCLIInstallManager{}, nil
	}

	if err := svc.RunSetupWithOptions(root, home, Options{Resources: "none", ResultPath: resultPath}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}

	var result SetupResult
	data, err := os.ReadFile(resultPath)
	if err != nil {
		t.Fatalf("read setup result: %v", err)
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("decode setup result: %v", err)
	}
	if result.Status != SetupStatusSuccess || result.Category != SetupCategoryConfigurationPending || !result.ConfigurationPending || result.Stage != "complete" {
		t.Fatalf("setup result = %#v, want successful configuration-pending result", result)
	}
	queue, err := operatorcapability.Load()
	if err != nil {
		t.Fatalf("load operator-input queue: %v", err)
	}
	if len(queue.Requests) != 1 || queue.Requests[0].ID != "credential-store-passphrase" {
		t.Fatalf("operator-input queue = %#v, want one credential-store request", queue.Requests)
	}
}

func TestSetupPassphraseUsesSharedCredentialBackendDependency(t *testing.T) {
	testenv.SetIdentityEnv(t, map[string]string{"HOME": t.TempDir()})
	if err := operatorcapability.Replace(nil); err != nil {
		t.Fatalf("clear operator-input queue: %v", err)
	}
	t.Cleanup(func() { _ = operatorcapability.Replace(nil) })

	stdin, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(writer, "test passphrase\n"); err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	previousStdin := os.Stdin
	os.Stdin = stdin
	t.Cleanup(func() { os.Stdin = previousStdin; _ = stdin.Close() })

	var received string
	service := stubSetupDeps(t)
	service.deps.configureCredentialBackend = func(_ context.Context, _, _ io.Writer, passphrase string) error {
		received = passphrase
		return nil
	}
	service.deps.discoverCapabilities = func(context.Context, string, string) ([]operatorcapability.Status, error) {
		return nil, nil
	}
	flow := setupFlow{
		service:  service,
		opts:     Options{Context: context.Background(), CredentialPassphraseStdin: true},
		stdout:   io.Discard,
		stderr:   io.Discard,
		progress: newProgressCoordinator(io.Discard, progressOptions{}),
	}
	if err := flow.configureCredentialsAndReportBroker(&privilegebroker.SetupStatus{Available: true}); err != nil {
		t.Fatalf("configureCredentialsAndReportBroker: %v", err)
	}
	if received != "test passphrase" {
		t.Fatalf("credential backend passphrase = %q, want supplied stdin value", received)
	}
}

func TestSetupPreparesScenarioAuthenticatorBeforeCapabilityDiscovery(t *testing.T) {
	service := stubSetupDeps(t)
	var order []string
	manager := &stubCLIInstallManager{}
	manager.onEnsure = func(name string) { order = append(order, "ensure:"+name) }
	service.deps.configureCredentialBackend = func(context.Context, io.Writer, io.Writer, string) error {
		order = append(order, "credentials")
		return nil
	}
	service.deps.newCLIInstallManager = func(string, string) (cliInstallManager, error) { return manager, nil }
	service.deps.discoverCapabilities = func(context.Context, string, string) ([]operatorcapability.Status, error) {
		order = append(order, "discover")
		return nil, nil
	}
	flow := setupFlow{
		service:  service,
		opts:     Options{Context: context.Background()},
		stdout:   io.Discard,
		stderr:   io.Discard,
		progress: newProgressCoordinator(io.Discard, progressOptions{}),
	}
	if err := flow.configureCredentialsAndReportBroker(&privilegebroker.SetupStatus{Available: true}); err != nil {
		t.Fatalf("configureCredentialsAndReportBroker: %v", err)
	}
	if got, want := strings.Join(order, ","), "credentials,ensure:scenario-authenticator,discover"; got != want {
		t.Fatalf("setup order = %q, want %q", got, want)
	}
	if got := strings.Join(manager.ensuredScenarios, ","); got != "scenario-authenticator" {
		t.Fatalf("ensured scenario CLIs = %q", got)
	}
}

func TestInstallSelectedCLIsHonorsExplicitSelections(t *testing.T) {
	manager := &stubCLIInstallManager{}
	if err := installSelectedCLIs(manager, " postgres,redis ", "alpha, beta"); err != nil {
		t.Fatalf("installSelectedCLIs: %v", err)
	}
	if got := strings.Join(manager.installedResources, ","); got != "postgres,redis" {
		t.Fatalf("installed resources = %q", got)
	}
	if got := strings.Join(manager.installedScenarios, ","); got != "alpha,beta" {
		t.Fatalf("installed scenarios = %q", got)
	}
	if manager.installEnabledResourceCalls != 0 || manager.installAllScenarioCalls != 0 {
		t.Fatalf("bulk installers unexpectedly called: %#v", manager)
	}
}

func TestInstallSelectedCLIsPreservesEnabledAndAllSelectors(t *testing.T) {
	manager := &stubCLIInstallManager{}
	if err := installSelectedCLIs(manager, "enabled", "all"); err != nil {
		t.Fatalf("installSelectedCLIs: %v", err)
	}
	if manager.installEnabledResourceCalls != 1 || manager.installAllScenarioCalls != 1 {
		t.Fatalf("bulk installer calls = resources:%d scenarios:%d", manager.installEnabledResourceCalls, manager.installAllScenarioCalls)
	}
}

func TestBootstrapAwareRequirementsRequiresGitAndGoButNotDocker(t *testing.T) {
	resolution := bootstrapAwareRequirements(hostreq.Resolution{Tools: []hostreqspec.ResolvedRequirement{
		{Name: "docker", Kind: hostreqspec.KindTool, Required: true},
		{Name: "tmux", Kind: hostreqspec.KindTool, Required: true},
		{Name: "go", Kind: hostreqspec.KindTool, Required: false, Environments: []string{"development"}},
	}})
	if got := len(resolution.Tools); got != 3 {
		t.Fatalf("tool count = %d, want git/go/tmux", got)
	}
	if resolution.Tools[0].Name != "git" || resolution.Tools[1].Name != "go" {
		t.Fatalf("bootstrap tools are not first: %#v", resolution.Tools)
	}
	for _, name := range []string{"git", "go"} {
		item := findResolvedRequirement(resolution.Tools, name)
		if item == nil || !item.Required {
			t.Fatalf("%s is not required: %#v", name, item)
		}
		if got := strings.Join(item.Environments, ","); got != "development,production,minimal" {
			t.Fatalf("%s environments = %q", name, got)
		}
	}
	if findResolvedRequirement(resolution.Tools, "docker") != nil {
		t.Fatal("Docker remained a global bootstrap requirement")
	}
}

func TestBootstrapOnlyRequirementsExcludeFinalSetupToolsAndSafeguards(t *testing.T) {
	resolution := bootstrapOnlyRequirements(hostreq.Resolution{
		Tools: []hostreqspec.ResolvedRequirement{
			{Name: "k6", Required: true},
			{Name: "go", Required: false},
			{Name: "git", Required: false},
		},
		Safeguards: []hostreqspec.ResolvedRequirement{{Name: "onboarding_apply_privileges", Required: true}},
	})
	if len(resolution.Safeguards) != 0 {
		t.Fatalf("safeguards = %v, want none", resolution.Safeguards)
	}
	if len(resolution.Tools) != 2 || resolution.Tools[0].Name != "go" || resolution.Tools[1].Name != "git" {
		t.Fatalf("tools = %v, want only go and git", resolution.Tools)
	}
	for _, requirement := range resolution.Tools {
		if !requirement.Required {
			t.Errorf("%s is not required in bootstrap-only mode", requirement.Name)
		}
	}
}

func TestBootstrapAwareRequirementsOrdersRasdaemonBeforeMcelog(t *testing.T) {
	resolution := bootstrapAwareRequirements(hostreq.Resolution{Tools: []hostreqspec.ResolvedRequirement{
		{Name: "mcelog", Kind: hostreqspec.KindTool, Required: true},
		{Name: "rasdaemon", Kind: hostreqspec.KindTool, Required: true},
	}})

	rasdaemonIndex := -1
	mcelogIndex := -1
	for i, requirement := range resolution.Tools {
		switch requirement.Name {
		case "rasdaemon":
			rasdaemonIndex = i
		case "mcelog":
			mcelogIndex = i
		}
	}
	if rasdaemonIndex == -1 || mcelogIndex == -1 {
		t.Fatalf("requirements missing from ordered result: %#v", resolution.Tools)
	}
	if rasdaemonIndex >= mcelogIndex {
		t.Fatalf("rasdaemon index %d must precede mcelog index %d: %#v", rasdaemonIndex, mcelogIndex, resolution.Tools)
	}
}

func TestRecoverHostToolPATHFindsOffPathGo(t *testing.T) {
	home := t.TempDir()
	goBin := filepath.Join(home, "go", "bin")
	if err := os.MkdirAll(goBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goBin, "go"), []byte(shelltest.POSIXShebang()+"exit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	recoverHostToolPATH(home)
	resolved, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("go remains off PATH: %v", err)
	}
	if resolved == "" {
		t.Fatal("go resolved to an empty path")
	}
	if !strings.Contains(os.Getenv("PATH"), goBin) {
		t.Fatalf("recovered PATH does not include %q: %s", goBin, os.Getenv("PATH"))
	}
}

func TestRecoverHostToolPATHDoesNotDuplicateVrooliBin(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, ".vrooli", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(home, "go", "bin"))

	recoverHostToolPATH(home)
	first := os.Getenv("PATH")
	recoverHostToolPATH(home)
	second := os.Getenv("PATH")
	if first != second {
		t.Fatalf("repeated PATH recovery changed PATH: first=%q second=%q", first, second)
	}
	if got := strings.Count(second, bin); got != 1 {
		t.Fatalf("~/.vrooli/bin appears %d times in PATH %q, want once", got, second)
	}
}

func TestRunSetupTriggersOnboardingAfterSuccessfulSetup(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}

	markCompleteCalled := false
	svc.deps.markComplete = func(gotHome, gotRoot string) error {
		markCompleteCalled = true
		if gotHome != home || gotRoot != root {
			t.Fatalf("markComplete inputs = (%q, %q), want (%q, %q)", gotHome, gotRoot, home, root)
		}
		return nil
	}

	onboardingCalls := 0
	svc.deps.openOnboardingURL = func(url string) error {
		onboardingCalls++
		return nil
	}
	svc.deps.osExecutable = func() (string, error) { return "/bin/true", nil }
	svc.deps.onboardingPortCommandRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("41234\n"), nil
	}
	writeOnboardingScenarioFixture(t, root)

	if err := svc.RunSetupWithOptions(root, home, Options{Resources: "none", Onboarding: onboardinghandoff.ModeBrowser}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if !markCompleteCalled {
		t.Fatal("expected markCompleteFn to be called")
	}
	if onboardingCalls != 1 {
		t.Fatalf("onboarding calls = %d, want 1", onboardingCalls)
	}
}

func TestRunSetupCompletesWithDegradedOptionalResource(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	testenv.SetIdentityEnv(t, map[string]string{"HOME": home})
	projectScenario := writeProjectFixtureWithServiceManifest(t, root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"reranker": {Enabled: true},
		}}),
	))

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}
	svc.deps.resourceController = func(root, home string) resourceRunner {
		return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
			return errors.New("unsupported host target")
		})
	}

	resultPath := filepath.Join(t.TempDir(), "setup-result.json")
	var stdout strings.Builder
	if err := svc.RunSetupWithOptions(root, home, Options{Resources: "reranker", ResultPath: resultPath}, &stdout, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	resultData := testkitgo.ReadJSONFile(t, resultPath)
	if resultData["status"] != SetupStatusDegraded || resultData["category"] != SetupCategoryDegraded {
		t.Fatalf("setup result = %#v, want degraded result", resultData)
	}
	if !strings.Contains(stdout.String(), "Setup completed with degraded optional resources: reranker") {
		t.Fatalf("stdout = %q, want degraded completion", stdout.String())
	}
}

func TestRunSetupDryRunUsesApplyPlanningAndSkipsMutations(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() vrooliruntime.Host {
		return vrooliruntime.Host{OS: "linux", PackageManager: "apt-get", SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{
			Tools: []hostreqspec.ResolvedRequirement{
				{Name: "tmux", Kind: hostreqspec.KindTool, Required: true},
			},
		}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return reportFromResolution(environment, resolution, false), nil
	}

	ensureCalls := 0
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		ensureCalls++
		if !opts.DryRun {
			t.Fatal("expected dry-run setup to preserve DryRun=true")
		}
		if !opts.AutoInstall {
			t.Fatal("expected dry-run setup to use runtime apply planning")
		}
		return reportFromResolution(opts.Environment, resolution, true), nil
	}

	markCompleteCalled := false
	svc.deps.markComplete = func(string, string) error {
		markCompleteCalled = true
		return nil
	}

	resourceInstallCalls := 0
	svc.deps.resourceController = func(root, home string) resourceRunner {
		return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
			resourceInstallCalls++
			return nil
		})
	}

	stdout := &strings.Builder{}
	if err := svc.RunSetupWithOptions(root, home, Options{DryRun: true, Resources: "redis", Scenarios: "alpha"}, stdout, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if ensureCalls != 1 {
		t.Fatalf("ensureRequirements calls = %d, want 1", ensureCalls)
	}
	if markCompleteCalled {
		t.Fatal("did not expect markCompleteFn during dry-run")
	}
	if resourceInstallCalls != 0 {
		t.Fatalf("resource install calls = %d, want 0", resourceInstallCalls)
	}
	if _, err := os.Stat(filepath.Join(root, "data")); !os.IsNotExist(err) {
		t.Fatalf("expected dry-run to avoid creating data dir, err=%v", err)
	}
	if !strings.Contains(stdout.String(), "Needs operator input") {
		t.Fatalf("stdout missing pending group:\n%s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "tmux") {
		t.Fatalf("stdout missing tmux line:\n%s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "Dry-run mode skips git configuration, resource installation, and setup completion markers") {
		t.Fatalf("stdout missing dry-run skip note:\n%s", stdout.String())
	}
}

func TestRunSetupDryRunSkipsOnboarding(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}

	onboardingCalls := 0
	svc.deps.openOnboardingURL = func(url string) error {
		onboardingCalls++
		return nil
	}
	svc.deps.osExecutable = func() (string, error) { return "/bin/true", nil }
	svc.deps.onboardingPortCommandRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("41234\n"), nil
	}
	writeOnboardingScenarioFixture(t, root)

	if err := svc.RunSetupWithOptions(root, home, Options{DryRun: true, Resources: "none"}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if onboardingCalls != 0 {
		t.Fatalf("onboarding calls = %d, want 0", onboardingCalls)
	}
}

func TestRunSetupPassesScenarioSelectionToResolver(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }

	var captured hostreq.ResolveOptions
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		captured = opts
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}
	svc.deps.markComplete = func(string, string) error { return nil }

	if err := svc.RunSetupWithOptions(root, home, Options{Scenarios: "alpha,beta", Resources: "none", DryRun: true}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if captured.Scenarios != "alpha,beta" {
		t.Fatalf("captured.Scenarios = %q", captured.Scenarios)
	}
}

func TestRunSetupSelectionHandoffSuppliesResolverSelectors(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	var captured hostreq.ResolveOptions
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		captured = opts
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}
	svc.deps.markComplete = func(string, string) error { return nil }

	selection := &setupv1.Selection{SchemaVersion: "v1", Scenarios: []string{"alpha", "beta"}, OptionalResources: []string{"redis"}}
	if err := svc.RunSetupWithOptions(root, home, Options{Selection: selection, DryRun: true}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if captured.Scenarios != "alpha,beta" || captured.Resources != "redis" {
		t.Fatalf("captured resolver selectors = scenarios %q resources %q", captured.Scenarios, captured.Resources)
	}
}

func TestRunSetupCleanDefaultResolvesOnlyRequiredResources(t *testing.T) {
	testenv.IsolateStorage(t)
	root := t.TempDir()
	home := testenv.RuntimeHome(t)
	projectScenario := writeProjectFixtureWithServiceManifest(t, root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"optional-a": {Enabled: true},
			"required-a": {Enabled: true, Required: true},
		}}),
	))

	svc := stubSetupDeps(t)
	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	var captured hostreq.ResolveOptions
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		captured = opts
		return hostreq.Resolution{}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}

	if err := svc.RunSetupWithOptions(root, home, Options{DryRun: true}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if captured.Resources != "required-a" {
		t.Fatalf("default resource selector = %q, want required-a", captured.Resources)
	}
}

func TestRunSetupDryRunPrintsSingleGroupedResult(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() vrooliruntime.Host {
		return vrooliruntime.Host{OS: "linux", PackageManager: "apt-get", SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{
			Environment: environment,
			Host:        vrooliruntime.Host{OS: "linux", PackageManager: "apt-get"},
			Tools: []vrooliruntime.ToolStatus{
				{
					Name:           "git",
					Kind:           hostreqspec.KindTool,
					Required:       true,
					ExecutionState: vrooliruntime.ExecutionAlreadyPresent,
					Reasons:        []string{"repo operations"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "root", Name: "vrooli", Source: ".vrooli/service.json"},
					},
				},
				{
					Name:           "tmux",
					Kind:           hostreqspec.KindTool,
					Required:       true,
					ExecutionState: vrooliruntime.ExecutionPending,
					Reasons:        []string{"scenario shell tooling"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "scenario", Name: "alpha", Source: "scenarios/alpha/.vrooli/service.json"},
					},
				},
			},
			Safeguards: []vrooliruntime.SafeguardStatus{
				{
					Name:           "remote_session_protection",
					Kind:           hostreqspec.KindSafeguard,
					Required:       false,
					ExecutionState: vrooliruntime.ExecutionNotApplicable,
					Notes:          []string{"host does not expose sysctl hooks"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "root", Name: "vrooli", Source: ".vrooli/service.json"},
					},
				},
			},
		}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{
			Environment: opts.Environment,
			Host:        vrooliruntime.Host{OS: "linux", PackageManager: "apt-get"},
			Tools: []vrooliruntime.ToolStatus{
				{
					Name:           "git",
					Kind:           hostreqspec.KindTool,
					Required:       true,
					ExecutionState: vrooliruntime.ExecutionAlreadyPresent,
					Reasons:        []string{"repo operations"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "root", Name: "vrooli", Source: ".vrooli/service.json"},
					},
				},
				{
					Name:           "tmux",
					Kind:           hostreqspec.KindTool,
					Required:       true,
					ExecutionState: vrooliruntime.ExecutionWouldInstall,
					Notes:          []string{"dry-run: would run apt-get install -y tmux"},
					Reasons:        []string{"scenario shell tooling"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "scenario", Name: "alpha", Source: "scenarios/alpha/.vrooli/service.json"},
					},
				},
			},
			Safeguards: []vrooliruntime.SafeguardStatus{
				{
					Name:           "remote_session_protection",
					Kind:           hostreqspec.KindSafeguard,
					Required:       false,
					ExecutionState: vrooliruntime.ExecutionNotApplicable,
					Notes:          []string{"host does not expose sysctl hooks"},
					Provenance: []hostreqspec.Provenance{
						{Kind: "root", Name: "vrooli", Source: ".vrooli/service.json"},
					},
				},
			},
		}, nil
	}
	svc.deps.markComplete = func(string, string) error { return nil }

	stdout := &strings.Builder{}
	if err := svc.RunSetupWithOptions(root, home, Options{Resources: "none", Scenarios: "alpha", DryRun: true}, stdout, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}

	output := stdout.String()
	// We now render exactly one block (dry-run result), grouped.
	if strings.Contains(output, "Host requirements plan") {
		t.Fatalf("expected no plan block on dry-run; got:\n%s", output)
	}
	if strings.Count(output, "Host requirements") != 1 {
		t.Fatalf("expected one Host requirements heading, got %d:\n%s",
			strings.Count(output, "Host requirements"), output)
	}
	for _, expected := range []string{
		"Host requirements dry-run result",
		"Already present (1): git",
		"Needs operator input",
		"tmux",
		"Not applicable (1):",
		"remote_session_protection",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("stdout missing %q:\n%s", expected, output)
		}
	}
}

func TestRunSetupDryRunResolvesRootScenarioAndResourceDeclarations(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectManifest := testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{
			Resources: map[string]scenario.Dependency{"redis": {Enabled: false}},
		}),
	)
	projectManifest.HostTools = []hostreqspec.Declaration{
		{Name: "git", Required: true, Reason: "repo operations"},
		{Name: "docker", Required: true, Reason: "container runtime"},
	}
	projectScenario := writeProjectFixtureWithServiceManifest(t, root, projectManifest)
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithLifecycle(scenario.Lifecycle{}),
	))
	alphaPath := scenario.ServicePath(root, "alpha")
	alphaManifest, err := scenario.ReadService(alphaPath)
	if err != nil {
		t.Fatalf("ReadService(%s): %v", alphaPath, err)
	}
	alphaManifest.HostTools = []hostreqspec.Declaration{
		{Name: "tmux", Required: true, Reason: "scenario shell tooling"},
	}
	alphaManifest.HostSafeguards = []hostreqspec.Declaration{
		{Name: "remote_session_protection", Required: true, Reason: "protect remote sessions"},
	}
	testkitgo.WriteJSON(t, alphaPath, alphaManifest)
	testresource.WriteResourceManifest(t, root, "redis", testresource.ResourceManifest(
		"redis",
		testresource.WithResourceDriver("external-cli"),
		testresource.WithResourceBinary("redis-server"),
		testresource.WithResourcePlatforms(manifestpkg.ResourcePlatforms{
			Linux:   "supported",
			MacOS:   "partial",
			Windows: "unsupported",
		}),
		testresource.WithResourceHostTools(
			hostreqspec.Declaration{Name: "sqlite", Required: false, Reason: "resource cache introspection", Manual: true},
		),
	))

	svc.deps.currentHost = func() vrooliruntime.Host {
		return vrooliruntime.Host{OS: "linux", PackageManager: "apt-get", SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }

	var plannedResolution hostreq.Resolution
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return reportFromResolution(environment, resolution, false), nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		plannedResolution = resolution
		return reportFromResolution(opts.Environment, resolution, true), nil
	}

	stdout := &strings.Builder{}
	if err := svc.RunSetupWithOptions(root, home, Options{Resources: "redis", Scenarios: "alpha", DryRun: true}, stdout, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}

	if len(plannedResolution.Tools) != 4 {
		t.Fatalf("tool count = %d, want 4", len(plannedResolution.Tools))
	}
	if findResolvedRequirement(plannedResolution.Tools, "git") == nil {
		t.Fatal("expected root git declaration")
	}
	if findResolvedRequirement(plannedResolution.Tools, "docker") != nil {
		t.Fatal("did not expect Docker in global setup requirements")
	}
	if findResolvedRequirement(plannedResolution.Tools, "go") == nil {
		t.Fatal("expected bootstrap Go declaration")
	}
	if findResolvedRequirement(plannedResolution.Tools, "tmux") == nil {
		t.Fatal("expected scenario tmux declaration")
	}
	if findResolvedRequirement(plannedResolution.Tools, "sqlite") == nil {
		t.Fatal("expected resource sqlite declaration")
	}
	if findResolvedRequirement(plannedResolution.Safeguards, "remote_session_protection") == nil {
		t.Fatal("expected scenario safeguard declaration")
	}

	output := stdout.String()
	for _, expected := range []string{
		"Already present",
		"git",
		"go",
		"tmux",
		"remote_session_protection",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("stdout missing %q:\n%s", expected, output)
		}
	}
}

func TestRunSetupDryRunSkipsResourceInstallEvenWhenResourcesSelected(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}

	resourceInstallCalls := 0
	svc.deps.resourceController = func(root, home string) resourceRunner {
		return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
			resourceInstallCalls++
			return nil
		})
	}

	if err := svc.RunSetupWithOptions(root, home, Options{Resources: "redis,postgres", DryRun: true}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions: %v", err)
	}
	if resourceInstallCalls != 0 {
		t.Fatalf("resource install calls = %d, want 0", resourceInstallCalls)
	}
}

func TestDockerIsDemandedOnlyBySelectedContainerResources(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WriteResourceManifest(t, root, "native", testresource.ResourceManifest(
		"native",
		testresource.WithResourceDriver("external-cli"),
		testresource.WithResourceBinary("native-server"),
	))
	testresource.WriteResourceManifest(t, root, "containerized", testresource.ResourceManifest(
		"containerized",
		testresource.WithResourceDriver("managed-service"),
		testresource.WithResourceComposeFile("docker-compose.yml"),
		testresource.WithResourceRuntime(manifestpkg.ResourceRuntime{Image: "fixture:1.0.0"}),
	))
	manifest, err := resources.NewController(root, home).ResourceManifest("containerized")
	if err != nil {
		t.Fatalf("load container fixture: %v", err)
	}
	if manifest.Driver != "managed-service" {
		t.Fatalf("container fixture driver = %q", manifest.Driver)
	}

	originalEnsure := ensureContainerRuntimeFn
	t.Cleanup(func() { ensureContainerRuntimeFn = originalEnsure })
	ensures := 0
	ensureContainerRuntimeFn = func(string, vrooliruntime.EnsureOptions) (vrooliruntime.ItemStatus, error) {
		ensures++
		return vrooliruntime.ItemStatus{}, errors.New("daemon unavailable")
	}
	if err := preflightDockerResources(root, home, nil, Options{}); err != nil {
		t.Fatalf("empty selection: %v", err)
	}
	if err := preflightDockerResources(root, home, []string{"native"}, Options{}); err != nil {
		t.Fatalf("native resource: %v", err)
	}
	if ensures != 0 {
		t.Fatalf("container runtime ensured %d times without a container resource", ensures)
	}
	err = preflightDockerResources(root, home, []string{"containerized"}, Options{})
	if err == nil || !strings.Contains(err.Error(), "selected resources require Docker (containerized)") {
		t.Fatalf("container resource error = %v", err)
	}
	if ensures != 1 {
		t.Fatalf("container runtime ensures = %d, want 1", ensures)
	}
}

func TestMaybeInstallResourcesContinuesAfterOptionalFailure(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testkitgo.WriteRepoContract(t, root, "scenarios")
	testscenario.WriteProjectService(t, root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"optional-a": {Enabled: true},
			"required-a": {Enabled: true, Required: true},
		}}),
	))

	var calls []string
	svc := stubSetupDeps(t)
	svc.deps.resourceController = func(root, home string) resourceRunner {
		return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
			calls = append(calls, name)
			if name == "optional-a" {
				return errors.New("unsupported host target")
			}
			return nil
		})
	}

	degraded, err := svc.maybeInstallResources(root, home, Options{Resources: "optional-a,required-a"}, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("maybeInstallResources: %v", err)
	}
	if !reflect.DeepEqual(degraded, []string{"optional-a"}) {
		t.Fatalf("degraded resources = %#v, want [optional-a]", degraded)
	}
	if !reflect.DeepEqual(calls, []string{"optional-a", "required-a"}) {
		t.Fatalf("resource calls = %#v, want both resources", calls)
	}
}

func TestDefaultSetupDefersEnabledOptionalResources(t *testing.T) {
	testenv.IsolateStorage(t)
	root := t.TempDir()
	home := testenv.RuntimeHome(t)
	testenv.SetIdentityEnv(t, map[string]string{"HOME": home})
	testkitgo.WriteRepoContract(t, root, "scenarios")
	testscenario.WriteProjectService(t, root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"optional-a": {Enabled: true},
			"required-a": {Enabled: true, Required: true},
		}}),
	))

	var calls []string
	svc := stubSetupDeps(t)
	svc.deps.resourceController = func(root, home string) resourceRunner {
		return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
			calls = append(calls, name)
			return nil
		})
	}

	if _, err := svc.maybeInstallResources(root, home, Options{}, io.Discard, io.Discard); err != nil {
		t.Fatalf("default resource setup: %v", err)
	}
	if !reflect.DeepEqual(calls, []string{"required-a"}) {
		t.Fatalf("default setup installed %v, want required resources only", calls)
	}
	state, err := operatorstate.New(operatorstate.Config{RepoRoot: root}).Load(context.Background())
	if err != nil {
		t.Fatalf("read operator state after clean default: %v", err)
	}
	if len(state.Resources) != 0 {
		t.Fatalf("clean default materialized resource defaults into operator state: %#v", state.Resources)
	}

	calls = nil
	if _, err := svc.maybeInstallResources(root, home, Options{Resources: resourcesEnabled}, io.Discard, io.Discard); err != nil {
		t.Fatalf("explicit enabled resource setup: %v", err)
	}
	if !slices.Contains(calls, "optional-a") || !slices.Contains(calls, "required-a") {
		t.Fatalf("explicit enabled setup installed %v, want both fixture resources", calls)
	}
}

func TestDefaultSetupIncludesOnlyExplicitOptionalResourceChoices(t *testing.T) {
	testenv.IsolateStorage(t)
	root := t.TempDir()
	home := testenv.RuntimeHome(t)
	testenv.SetIdentityEnv(t, map[string]string{"HOME": home})
	testkitgo.WriteRepoContract(t, root, "scenarios")
	testscenario.WriteProjectService(t, root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"default-optional":    {Enabled: true},
			"explicit-optional":   {Enabled: true},
			"disabled-optional":   {Enabled: true},
			"required-by-default": {Enabled: true, Required: true},
		}}),
	))

	controller := resources.NewController(root, home)
	if err := controller.SetEnabled("explicit-optional", true); err != nil {
		t.Fatalf("enable explicit optional resource: %v", err)
	}
	if err := controller.SetEnabled("disabled-optional", false); err != nil {
		t.Fatalf("disable optional resource: %v", err)
	}

	want := []string{"explicit-optional", "required-by-default"}
	svc := stubSetupDeps(t)
	for attempt := 1; attempt <= 2; attempt++ {
		var calls []string
		svc.deps.resourceController = func(root, home string) resourceRunner {
			return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
				calls = append(calls, name)
				return nil
			})
		}
		if _, err := svc.maybeInstallResources(root, home, Options{}, io.Discard, io.Discard); err != nil {
			t.Fatalf("default setup attempt %d: %v", attempt, err)
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("default setup attempt %d installed %v, want %v", attempt, calls, want)
		}
	}
}

func TestMaybeInstallResourcesStillBlocksRequiredFailure(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testkitgo.WriteRepoContract(t, root, "scenarios")
	testscenario.WriteProjectService(t, root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"required-a": {Enabled: true, Required: true},
			"optional-a": {Enabled: true},
		}}),
	))

	svc := stubSetupDeps(t)
	svc.deps.resourceController = func(root, home string) resourceRunner {
		return resourceRunnerFunc(func(name string, args []string, stdout, stderr io.Writer) error {
			if name == "required-a" {
				return errors.New("required resource failed")
			}
			return nil
		})
	}

	if _, err := svc.maybeInstallResources(root, home, Options{Resources: "required-a,optional-a"}, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "required resource failed") {
		t.Fatalf("maybeInstallResources error = %v, want required failure", err)
	}
}

func TestPreflightSelectedContainerResourceUsesRuntimeProviderLadder(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testresource.WriteResourceManifest(t, root, "containerized", testresource.ResourceManifest(
		"containerized",
		testresource.WithResourceDriver("managed-service"),
		testresource.WithResourceRuntime(manifestpkg.ResourceRuntime{Image: "fixture:1.0.0"}),
	))

	original := ensureContainerRuntimeFn
	t.Cleanup(func() { ensureContainerRuntimeFn = original })
	calls := 0
	ensureContainerRuntimeFn = func(name string, opts vrooliruntime.EnsureOptions) (vrooliruntime.ItemStatus, error) {
		calls++
		if name != "docker" || !opts.AutoInstall {
			t.Fatalf("provider ensure call = name %q opts %#v", name, opts)
		}
		return vrooliruntime.ItemStatus{Installed: true, SelectedProvider: "colima", ExecutionState: "applied"}, nil
	}
	if err := preflightDockerResources(root, home, []string{"containerized"}, Options{SudoMode: "ask"}); err != nil {
		t.Fatalf("preflightDockerResources: %v", err)
	}
	if calls != 1 {
		t.Fatalf("provider ensure calls = %d, want 1", calls)
	}
}

func TestRunDevelopRunsSetupWhenNeededAndStartsNativeServices(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)
	testresource.WritePortRegistry(t, root, nil)
	testkitgo.WriteExecutable(t, filepath.Join(root, ".vrooli", "build", "vrooli-api"), shelltest.BashShebang()+"exit 0\n")
	t.Setenv("VROOLI_API_PORT", "18096")
	t.Setenv("VROOLI_API_PORT", "18095")

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}

	setupCalls := 0
	svc.deps.markComplete = func(gotHome, gotRoot string) error {
		setupCalls++
		return writeSetupCompleteMarker(t, gotHome, gotRoot)
	}

	apiStarted := false
	svc.deps.startProjectAPI = func(root string, spec apiLaunchSpec, stdout, stderr io.Writer) error {
		apiStarted = true
		if spec.Command == "" || spec.Port != 18095 {
			t.Fatalf("spec = %+v", spec)
		}
		if !slices.Contains(spec.Env, "VROOLI_API_PORT=18095") {
			t.Fatalf("spec environment does not carry resolved API port: %q", spec.Env)
		}
		return nil
	}
	healthCalls := 0
	svc.deps.healthCheck = func(port int, timeout time.Duration) error {
		healthCalls++
		if port != 18095 {
			t.Fatalf("port = %d", port)
		}
		return nil
	}
	orchestratorStarted := false
	svc.deps.startOrchestrator = func(root, home string, stdout, stderr io.Writer) error {
		orchestratorStarted = true
		return nil
	}

	stdout := &strings.Builder{}
	if err := svc.RunDevelopWithOptions(root, home, Options{}, stdout, io.Discard); err != nil {
		t.Fatalf("RunDevelopWithOptions: %v", err)
	}
	if setupCalls != 1 {
		t.Fatalf("setup calls = %d, want 1", setupCalls)
	}
	if !apiStarted {
		t.Fatal("expected project API to start")
	}
	if healthCalls != 1 {
		t.Fatalf("health calls = %d, want 1", healthCalls)
	}
	if !orchestratorStarted {
		t.Fatal("expected orchestrator startup")
	}
	if !strings.Contains(stdout.String(), "Running setup before develop") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestDevelopHealthTimeoutAllowsColdGoRun(t *testing.T) {
	if got := developHealthTimeout(apiLaunchSpec{Command: "go", Args: []string{"run", "./cmd/vrooli-api"}}); got != 5*time.Minute {
		t.Fatalf("cold go-run timeout = %s, want 5m", got)
	}
	if got := developHealthTimeout(apiLaunchSpec{Command: "/tmp/vrooli-api"}); got != 30*time.Second {
		t.Fatalf("prebuilt timeout = %s, want 30s", got)
	}
}

func TestRunDevelopSkipsSetupWhenMarkerExists(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)
	testresource.WritePortRegistry(t, root, nil)
	testkitgo.WriteExecutable(t, filepath.Join(root, ".vrooli", "build", "vrooli-api"), shelltest.BashShebang()+"exit 0\n")
	if err := writeSetupCompleteMarker(t, home, root); err != nil {
		t.Fatalf("write setup marker: %v", err)
	}

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}

	setupCalls := 0
	svc.deps.markComplete = func(string, string) error {
		setupCalls++
		return nil
	}
	svc.deps.startProjectAPI = func(root string, spec apiLaunchSpec, stdout, stderr io.Writer) error { return nil }
	svc.deps.healthCheck = func(port int, timeout time.Duration) error { return nil }
	svc.deps.startOrchestrator = func(root, home string, stdout, stderr io.Writer) error { return nil }

	if err := svc.RunDevelopWithOptions(root, home, Options{Onboarding: onboardinghandoff.ModeBrowser}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunDevelopWithOptions: %v", err)
	}
	if setupCalls != 0 {
		t.Fatalf("setup calls = %d, want 0", setupCalls)
	}
}

func TestRunDevelopSkipsOrchestratorWhenScenariosAreNone(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)
	testresource.WritePortRegistry(t, root, nil)
	testkitgo.WriteExecutable(t, filepath.Join(root, ".vrooli", "build", "vrooli-api"), shelltest.BashShebang()+"exit 0\n")
	if err := writeSetupCompleteMarker(t, home, root); err != nil {
		t.Fatalf("write setup marker: %v", err)
	}

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.startProjectAPI = func(root string, spec apiLaunchSpec, stdout, stderr io.Writer) error { return nil }
	svc.deps.healthCheck = func(port int, timeout time.Duration) error { return nil }
	orchestratorCalls := 0
	svc.deps.startOrchestrator = func(root, home string, stdout, stderr io.Writer) error {
		orchestratorCalls++
		return nil
	}

	stdout := &strings.Builder{}
	if err := svc.RunDevelopWithOptions(root, home, Options{Scenarios: "none"}, stdout, io.Discard); err != nil {
		t.Fatalf("RunDevelopWithOptions: %v", err)
	}
	if orchestratorCalls != 0 {
		t.Fatalf("orchestrator calls = %d, want 0", orchestratorCalls)
	}
	if !strings.Contains(stdout.String(), "orchestrator skipped") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRunDevelopRestartAPIOnlyRestartsManagedAPIOwner(t *testing.T) {
	svc := stubSetupDeps(t)
	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)
	testresource.WritePortRegistry(t, root, nil)
	testkitgo.WriteExecutable(t, filepath.Join(root, ".vrooli", "build", "vrooli-api"), shelltest.BashShebang()+"exit 0\n")
	if err := writeSetupCompleteMarker(t, home, root); err != nil {
		t.Fatalf("write setup marker: %v", err)
	}
	t.Setenv("VROOLI_API_PORT", "18095")
	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.apiAlreadyHealthy = func(port int) (bool, error) {
		if port != 18095 {
			t.Fatalf("health probe port = %d, want 18095", port)
		}
		return true, nil
	}
	stopCalls := 0
	svc.deps.stopProjectAPI = func(port int) []int {
		stopCalls++
		if port != 18095 {
			t.Fatalf("stop port = %d, want 18095", port)
		}
		return []int{12345}
	}
	startCalls := 0
	svc.deps.startProjectAPI = func(_ string, spec apiLaunchSpec, _, _ io.Writer) error {
		startCalls++
		if spec.Port != 18095 || filepath.Base(spec.Command) != "vrooli-api" {
			t.Fatalf("launch spec = %+v, want managed API on port 18095", spec)
		}
		return nil
	}
	svc.deps.healthCheck = func(port int, _ time.Duration) error {
		if port != 18095 {
			t.Fatalf("health check port = %d, want 18095", port)
		}
		return nil
	}
	svc.deps.startOrchestrator = func(string, string, io.Writer, io.Writer) error {
		t.Fatal("--scenarios none must leave the orchestrator and scenarios untouched")
		return nil
	}
	var stdout strings.Builder
	if err := svc.RunDevelopWithOptions(root, home, Options{RestartAPI: true, Resources: "none", Scenarios: "none"}, &stdout, io.Discard); err != nil {
		t.Fatalf("RunDevelopWithOptions: %v", err)
	}
	if stopCalls != 1 || startCalls != 1 {
		t.Fatalf("stop calls=%d start calls=%d, want one API-only stop and start", stopCalls, startCalls)
	}
	if !strings.Contains(stdout.String(), "Stopped managed vrooli-api") || !strings.Contains(stdout.String(), "orchestrator skipped") {
		t.Fatalf("stdout = %q, want scoped API restart and skipped orchestrator", stdout.String())
	}
}

func TestRunDevelopAPIOnlyRestartFailsClosedForUnownedHealthyListener(t *testing.T) {
	svc := stubSetupDeps(t)
	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)
	testresource.WritePortRegistry(t, root, nil)
	if err := writeSetupCompleteMarker(t, home, root); err != nil {
		t.Fatalf("write setup marker: %v", err)
	}
	t.Setenv("VROOLI_API_PORT", "18095")
	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.apiAlreadyHealthy = func(int) (bool, error) { return true, nil }
	svc.deps.stopProjectAPI = func(int) []int { return nil }
	startCalls := 0
	svc.deps.startProjectAPI = func(string, apiLaunchSpec, io.Writer, io.Writer) error { startCalls++; return nil }
	err := svc.RunDevelopWithOptions(root, home, Options{RestartAPI: true, Scenarios: "none"}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "no managed vrooli-api process owns port 18095") {
		t.Fatalf("RunDevelopWithOptions error = %v, want fail-closed unowned listener error", err)
	}
	if startCalls != 0 {
		t.Fatalf("API start calls = %d, want 0 when the healthy listener is not owned", startCalls)
	}
}

func TestRunDevelopTriggersOnboardingFallback(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)
	testresource.WritePortRegistry(t, root, nil)
	testkitgo.WriteExecutable(t, filepath.Join(root, ".vrooli", "build", "vrooli-api"), shelltest.BashShebang()+"exit 0\n")
	if err := writeSetupCompleteMarker(t, home, root); err != nil {
		t.Fatalf("write setup marker: %v", err)
	}

	svc.deps.currentHost = func() vrooliruntime.Host { return vrooliruntime.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error) {
		return vrooliruntime.Report{Environment: opts.Environment}, nil
	}
	svc.deps.startProjectAPI = func(root string, spec apiLaunchSpec, stdout, stderr io.Writer) error { return nil }
	svc.deps.healthCheck = func(port int, timeout time.Duration) error { return nil }
	svc.deps.startOrchestrator = func(root, home string, stdout, stderr io.Writer) error { return nil }

	onboardingCalls := 0
	svc.deps.openOnboardingURL = func(url string) error {
		onboardingCalls++
		return nil
	}
	svc.deps.osExecutable = func() (string, error) { return "/bin/true", nil }
	svc.deps.onboardingPortCommandRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("41234\n"), nil
	}
	writeOnboardingScenarioFixture(t, root)

	if err := svc.RunDevelopWithOptions(root, home, Options{Onboarding: onboardinghandoff.ModeBrowser}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunDevelopWithOptions: %v", err)
	}
	if onboardingCalls != 1 {
		t.Fatalf("onboarding calls = %d, want 1", onboardingCalls)
	}
}

func TestRunSetupRejectsUnsupportedHost(t *testing.T) {
	svc := stubSetupDeps(t)

	svc.deps.currentHost = func() vrooliruntime.Host {
		return vrooliruntime.Host{OS: "darwin", SupportsSetup: false, Notes: []string{"unsupported in test"}}
	}

	err := svc.RunSetupWithOptions(t.TempDir(), t.TempDir(), Options{}, io.Discard, io.Discard)
	if err == nil {
		t.Fatal("expected unsupported host error")
	}
	if !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadDotEnvParsesCommonForms(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".env")
	if err := os.WriteFile(path, []byte("FOO=bar\nexport BAZ=\"two\"\n# comment\n"), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	values, err := loadDotEnv(path)
	if err != nil {
		t.Fatalf("loadDotEnv: %v", err)
	}
	if values["FOO"] != "bar" || values["BAZ"] != "two" {
		t.Fatalf("values = %#v", values)
	}
}

func TestConfigurationMarkerIsTheOnlyCompletionAuthority(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	if configurationAlreadyComplete(home, root) {
		t.Fatal("configuration must be pending before its marker exists")
	}
	if err := writeSetupCompleteMarker(t, home, root); err != nil {
		t.Fatalf("write bootstrap marker: %v", err)
	}
	if err := projectstate.MarkConfigurationComplete(home, root, "selection-digest"); err != nil {
		t.Fatalf("mark configuration complete: %v", err)
	}
	if !configurationAlreadyComplete(home, root) {
		t.Fatal("configuration marker was not recognized")
	}
}

type resourceRunnerFunc func(name string, args []string, stdout, stderr io.Writer) error

func (fn resourceRunnerFunc) Run(name string, args []string, stdout, stderr io.Writer) error {
	return fn(name, args, stdout, stderr)
}

func reportFromResolution(environment string, resolution hostreq.Resolution, executed bool) vrooliruntime.Report {
	report := vrooliruntime.Report{
		Environment: environment,
		Host:        vrooliruntime.Host{OS: "linux", PackageManager: "apt-get"},
		Tools:       make([]vrooliruntime.ToolStatus, 0, len(resolution.Tools)),
		Safeguards:  make([]vrooliruntime.SafeguardStatus, 0, len(resolution.Safeguards)),
	}
	for _, requirement := range resolution.Tools {
		state := vrooliruntime.ExecutionPending
		notes := append([]string(nil), requirement.Notes...)
		if executed {
			if requirement.Manual {
				state = vrooliruntime.ExecutionManualActionRequired
			} else {
				state = vrooliruntime.ExecutionWouldInstall
				notes = append(notes, "dry-run: would run apt-get install -y "+requirement.Name)
			}
		}
		if requirement.Name == "git" {
			state = vrooliruntime.ExecutionAlreadyPresent
		}
		report.Tools = append(report.Tools, vrooliruntime.ToolStatus{
			Name:           requirement.Name,
			Kind:           requirement.Kind,
			Required:       requirement.Required,
			ExecutionState: state,
			Reasons:        append([]string(nil), requirement.Reasons...),
			Notes:          notes,
			Provenance:     append([]hostreqspec.Provenance(nil), requirement.Provenance...),
		})
	}
	for _, requirement := range resolution.Safeguards {
		state := vrooliruntime.ExecutionPending
		notes := append([]string(nil), requirement.Notes...)
		if requirement.Manual {
			state = vrooliruntime.ExecutionManualActionRequired
		} else if executed {
			state = vrooliruntime.ExecutionWouldApply
			notes = append(notes, "dry-run: would apply "+requirement.Name)
		}
		report.Safeguards = append(report.Safeguards, vrooliruntime.SafeguardStatus{
			Name:           requirement.Name,
			Kind:           requirement.Kind,
			Required:       requirement.Required,
			ExecutionState: state,
			Reasons:        append([]string(nil), requirement.Reasons...),
			Notes:          notes,
			Provenance:     append([]hostreqspec.Provenance(nil), requirement.Provenance...),
		})
	}
	return report
}

func stubSetupDeps(t *testing.T) *setupService {
	t.Helper()
	deps := defaultSetupDeps()
	deps.syncResourceSchema = func(root string) error { return nil }
	deps.ensureBootstrapTools = func(string, vrooliruntime.EnsureOptions) error { return nil }
	deps.newCLIInstallManager = func(root, home string) (cliInstallManager, error) { return &stubCLIInstallManager{}, nil }
	deps.recordProjectInstall = func(string, string) error { return nil }
	// These tests exercise setup orchestration with isolated temporary homes;
	// credential backend readiness is covered by the securestore tests and is
	// deliberately not allowed to probe the developer's real keyring here.
	deps.configureCredentialBackend = func(context.Context, io.Writer, io.Writer, string) error { return nil }
	// Setup orchestration fixtures must never install real resources or probe
	// operator capability owners. Individual boundary tests replace these seams.
	deps.resourceController = func(string, string) resourceRunner {
		return resourceRunnerFunc(func(string, []string, io.Writer, io.Writer) error { return nil })
	}
	deps.discoverCapabilities = func(context.Context, string, string) ([]operatorcapability.Status, error) { return nil, nil }
	return newSetupService(deps)
}

type stubCLIInstallManager struct {
	root                        string
	home                        string
	installAllScenarioCalls     int
	installEnabledResourceCalls int
	installedScenarios          []string
	installedResources          []string
	ensuredScenarios            []string
	onEnsure                    func(string)
}

func (s *stubCLIInstallManager) InstallScenarioCLI(name string) error {
	s.installedScenarios = append(s.installedScenarios, name)
	return nil
}

func (s *stubCLIInstallManager) EnsureScenarioCLI(name string) error {
	s.ensuredScenarios = append(s.ensuredScenarios, name)
	if s.onEnsure != nil {
		s.onEnsure(name)
	}
	return nil
}

func (s *stubCLIInstallManager) InstallResourceCLI(name string) error {
	s.installedResources = append(s.installedResources, name)
	return nil
}

func (s *stubCLIInstallManager) InstallAllScenarioCLIs() error {
	s.installAllScenarioCalls++
	return nil
}

func (s *stubCLIInstallManager) InstallEnabledResourceCLIs() error {
	s.installEnabledResourceCalls++
	return nil
}

func findResolvedRequirement(items []hostreqspec.ResolvedRequirement, name string) *hostreqspec.ResolvedRequirement {
	for i := range items {
		if items[i].Name == name {
			return &items[i]
		}
	}
	return nil
}

var _ resourceRunner = (*resources.Controller)(nil)

func intPtr(value int) *int {
	return &value
}
