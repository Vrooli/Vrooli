//nolint:goconst // test data deliberately reuses stable command fixtures.
package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/onboardinghandoff"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	"github.com/vrooli/vrooli/internal/projectstate"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	"github.com/vrooli/vrooli/internal/testenv"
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

func TestRunSetupUsesNativeRuntimeAndMarksComplete(t *testing.T) {
	svc := stubSetupDeps(t)
	session := &setupAssetSessionStub{}
	svc.deps.elevationFacts = func() hostreqkit.ElevationFacts {
		return hostreqkit.ElevationFacts{Platform: "linux", Elevated: false, CanElevate: true, Mechanism: "sudo"}
	}
	svc.deps.newSetupPrivilegeSession = func(context.Context, string, io.Writer, io.Writer) setupPrivilegeSession { return session }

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
	svc.deps.installPrivilegeBroker = func(ctx context.Context, executable string, opts Options, _, _ io.Writer) (privilegebroker.SetupStatus, error) {
		brokerInstallCalls++
		if opts.setupPrivilegeSession != session || session.closed {
			t.Fatal("broker installation did not receive the active setup privilege session")
		}
		sequence = append(sequence, "broker")
		return opts.setupPrivilegeSession.InstallPrivilegeBroker(ctx, executable)
	}
	svc.deps.ensureBootstrapTools = func(gotHome string, opts vrooliruntime.EnsureOptions, _ []string) error {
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
		if opts.SetupPrivilegeSession != session || session.closed {
			t.Fatal("requirements did not receive the active setup privilege session")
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
	if session.brokerCalls != 1 || !session.closed {
		t.Fatalf("session broker calls=%d closed=%v, want one broker call and closed session", session.brokerCalls, session.closed)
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
