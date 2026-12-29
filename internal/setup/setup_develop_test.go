//nolint:goconst // test data deliberately reuses stable command fixtures.
package setup

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostreqkit"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/onboardinghandoff"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/shell/shelltest"
	"github.com/vrooli/vrooli/internal/tuning"
)

func TestRunDevelopRunsSetupWhenNeededAndStartsNativeServices(t *testing.T) {
	svc := stubSetupDeps(t)

	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)
	testresource.WritePortRegistry(t, root, nil)
	testkitgo.WriteExecutable(t, filepath.Join(root, ".vrooli", "build", "vrooli-api"), shelltest.BashShebang()+"exit 0\n")
	t.Setenv("VROOLI_API_PORT", "18095")

	svc.deps.currentHost = func() hostreqkit.Host { return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts hostreqkit.EnsureOptions, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{Environment: opts.Environment}, nil
	}

	setupCalls := 0
	svc.deps.markComplete = func(gotHome, gotRoot, environment string) error {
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
	if got := developHealthTimeout(apiLaunchSpec{Command: "/tmp/vrooli-api"}); got != tuning.ProjectAPIStartupTimeout() {
		t.Fatalf("prebuilt API timeout = %s, want configured API startup timeout %s", got, tuning.ProjectAPIStartupTimeout())
	}
	if got := developHealthTimeout(apiLaunchSpec{Command: "/tmp/other-service"}); got != 30*time.Second {
		t.Fatalf("unrelated prebuilt timeout = %s, want 30s", got)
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

	svc.deps.currentHost = func() hostreqkit.Host { return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts hostreqkit.EnsureOptions, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{Environment: opts.Environment}, nil
	}

	setupCalls := 0
	svc.deps.markComplete = func(string, string, string) error {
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

	svc.deps.currentHost = func() hostreqkit.Host { return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true} }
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
	svc.deps.currentHost = func() hostreqkit.Host { return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.askAPI = func(port int) apiState {
		if port != 18095 {
			t.Fatalf("health probe port = %d, want 18095", port)
		}
		return apiServes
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
	var healthTimeout time.Duration
	svc.deps.healthCheck = func(port int, timeout time.Duration) error {
		healthTimeout = timeout
		if port != 18095 {
			t.Fatalf("health check port = %d, want 18095", port)
		}
		// The live cold start became healthy only after about 44 seconds.
		// Simulate that readiness transition without sleeping in the test.
		if timeout < 44*time.Second {
			return errors.New("API remained critical through the health deadline")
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
	if healthTimeout != tuning.ProjectAPIStartupTimeout() {
		t.Fatalf("API health timeout = %s, want measured startup grace %s", healthTimeout, tuning.ProjectAPIStartupTimeout())
	}
	if !strings.Contains(stdout.String(), "Stopped managed vrooli-api") || !strings.Contains(stdout.String(), "orchestrator skipped") {
		t.Fatalf("stdout = %q, want scoped API restart and skipped orchestrator", stdout.String())
	}
}

func TestRunDevelopAPIStartupStillUnhealthyReturnsBoundedFailure(t *testing.T) {
	svc := stubSetupDeps(t)
	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)
	testresource.WritePortRegistry(t, root, nil)
	testkitgo.WriteExecutable(t, filepath.Join(root, ".vrooli", "build", "vrooli-api"), shelltest.BashShebang()+"exit 0\n")
	if err := writeSetupCompleteMarker(t, home, root); err != nil {
		t.Fatal(err)
	}
	svc.deps.currentHost = func() hostreqkit.Host { return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.askAPI = func(int) apiState { return apiServes }
	stopCalls, startCalls := 0, 0
	svc.deps.stopProjectAPI = func(int) []int { stopCalls++; return []int{34567} }
	svc.deps.startProjectAPI = func(string, apiLaunchSpec, io.Writer, io.Writer) error { startCalls++; return nil }
	svc.deps.healthCheck = func(_ int, timeout time.Duration) error {
		if timeout != tuning.ProjectAPIStartupTimeout() {
			t.Fatalf("health deadline = %s, want %s", timeout, tuning.ProjectAPIStartupTimeout())
		}
		return errors.New("last response HTTP 503: process_health=critical")
	}
	err := svc.RunDevelopWithOptions(root, home, Options{RestartAPI: true, Scenarios: "none"}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("restart error = %v, want actionable critical health failure", err)
	}
	if stopCalls != 1 || startCalls != 1 {
		t.Fatalf("stop/start calls = %d/%d, want exactly one API-only replacement", stopCalls, startCalls)
	}
}

func TestDevelopHealthTimeoutBoundsProjectAPIRecoveryGrace(t *testing.T) {
	api := apiLaunchSpec{Command: "/tmp/vrooli-api"}
	if got := developHealthTimeout(api); got != tuning.ProjectAPIStartupTimeout() || got <= tuning.SetupOperationTimeout() {
		t.Fatalf("project API health timeout = %s, want API-specific bounded grace above generic %s", got, tuning.SetupOperationTimeout())
	}
	other := apiLaunchSpec{Command: "/tmp/other-service"}
	if got := developHealthTimeout(other); got != tuning.SetupOperationTimeout() {
		t.Fatalf("other service health timeout = %s, want generic %s", got, tuning.SetupOperationTimeout())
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
	svc.deps.currentHost = func() hostreqkit.Host { return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.askAPI = func(int) apiState { return apiServes }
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

func TestDevelopDryRunChangesNothing(t *testing.T) {
	for _, restart := range []bool{false, true} {
		svc := stubSetupDeps(t)
		root, home := t.TempDir(), t.TempDir()
		projectScenario := writeProjectFixture(t, root)
		testresource.WritePortRegistry(t, root, nil)
		writeAPIProgram(t, root)
		if err := writeSetupCompleteMarker(t, home, root); err != nil {
			t.Fatal(err)
		}
		t.Setenv("VROOLI_API_PORT", "18095")
		svc.deps.currentHost = func() hostreqkit.Host { return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true} }
		svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
		svc.deps.stopProjectAPI = func(int) []int { t.Error("it stopped the API"); return nil }
		svc.deps.startProjectAPI = func(string, apiLaunchSpec, io.Writer, io.Writer) error { t.Error("it started the API"); return nil }
		svc.deps.startOrchestrator = func(string, string, io.Writer, io.Writer) error { t.Error("it started apps"); return nil }
		var stdout strings.Builder
		if err := svc.RunDevelopWithOptions(root, home, Options{DryRun: true, RestartAPI: restart}, &stdout, io.Discard); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(stdout.String(), "[dry-run]") || !strings.Contains(stdout.String(), "18095") {
			t.Errorf("restart %v: it said %q", restart, stdout.String())
		}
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

	svc.deps.currentHost = func() hostreqkit.Host { return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true} }
	svc.deps.loadProject = func(root string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(environment string, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{Environment: environment}, nil
	}
	svc.deps.ensureRequirements = func(opts hostreqkit.EnsureOptions, resolution hostreq.Resolution) (hostreqkit.Report, error) {
		return hostreqkit.Report{Environment: opts.Environment}, nil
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

func TestProjectAPIPortSelection(t *testing.T) {
	const key = "VROOLI_API_PORT"
	for _, tc := range []struct {
		file, env, manifest string
		want                int
	}{
		{" 65535 ", "123", "456", 65535},
		{"", "123", "456", 123},
		{"", "", "456", 456},
		{"65536", "123", "456", 0},
		{"", "0", "456", 0},
		{"", "", "invalid", 0},
	} {
		t.Setenv(key, tc.env)
		got, err := resolveAPIPort(map[string]string{key: tc.file}, map[string]string{key: tc.manifest})
		if got != tc.want || (err != nil) != (tc.want == 0) {
			t.Errorf("selection %+v gave %d, %v", tc, got, err)
		}
	}
}
