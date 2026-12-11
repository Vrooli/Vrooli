package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/onboardinghandoff"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/ports"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	"github.com/vrooli/vrooli/internal/project"
	"github.com/vrooli/vrooli/internal/projectstate"
	"github.com/vrooli/vrooli/internal/resources"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
	setupassets "github.com/vrooli/vrooli/internal/setup/assets"
	"github.com/vrooli/vrooli/internal/setupprivilege"
	"github.com/vrooli/vrooli/internal/shell"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/setup/v1"
)

const (
	setupNone = "none"
)

const (
	defaultEnvironment = "development"
	defaultAPIPort     = 8092
	onboardingSlug     = "vrooli-onboarding"
	onboardingSkipEnv  = "VROOLI_SKIP_ONBOARDING"
)

var ensureContainerRuntimeFn = vrooliruntime.EnsureTool

var (
	launchOnboardingAsOperatorFn = launchOnboardingAsOperator
	invokingUIDFn                = os.Geteuid
	startOnboardingScenarioFn    = startOnboardingScenario
)

type Options struct {
	// Context carries CLI cancellation through host requirement and privileged setup work.
	Context context.Context
	DryRun  bool
	// BootstrapOnly applies host requirements needed to make the native Vrooli
	// CLI build possible, then returns before credential, resource, and
	// completion side effects. It is used only by cross-platform bootstrap
	// flows whose temporary CLI cannot yet link the host credential backend.
	BootstrapOnly bool
	// CredentialPassphraseStdin reads one credential-store passphrase from
	// standard input instead of opening /dev/tty. It is intended for the
	// Bridge's secret-safe bootstrap channel; the passphrase is never logged or
	// written to the setup result.
	CredentialPassphraseStdin bool
	SudoMode                  string
	setupPrivilegeSession     privilegebroker.SetupPrivilegeSession
	// MaintenanceWindow acknowledges that a setup safeguard may interrupt
	// an active graphical or remote-desktop session.
	MaintenanceWindow bool
	Environment       string
	Resources         string
	resolvedResources *resourceSelection
	Scenarios         string
	RestartAPI        bool
	Yes               string
	Verbose           bool
	IncludeOptional   bool
	// ResultPath writes the versioned terminal result to a separate JSON file.
	// It never changes human setup output streams.
	ResultPath string
	// Onboarding selects the post-bootstrap configuration surface. Empty uses
	// auto classification; the CLI parser supplies the explicit five modes.
	Onboarding onboardinghandoff.Mode
	// Subcommand selects an alternate setup mode. Empty string runs the
	// default apply flow. Recognized values: "status", "explain", "broker",
	// and "scenario".
	Subcommand string
	// ScenarioName selects the focused `vrooli setup scenario <name>` mode.
	// It applies only that scenario's declared host requirements and skips
	// project bootstrap, onboarding, resources, and unrelated root requirements.
	ScenarioName string
	// Phase selects which declared safeguard phase `setup status` inspects.
	// Empty means "setup" (everything setup would converge). "readiness"
	// runs Inspect for the safeguards that declare it: the boot-path
	// preconditions a healthy host re-verifies on a schedule.
	Phase string
	// JSON switches `setup status` to a machine-readable report on stdout.
	JSON bool
	// ExplainName is the requirement name to look up when Subcommand is
	// "explain". Ignored otherwise.
	ExplainName string
	// SelectionB64 is an argv-safe setup/v1 Selection payload supplied by a
	// target owner. It is decoded and validated before requirement resolution.
	SelectionB64 string
	// Selection is the validated structured handoff retained by the setup flow.
	Selection *setupv1.Selection
}

type apiLaunchSpec struct {
	Command string
	Args    []string
	LogFile string
	Env     []string
	Port    int
}

type cliInstallManager interface {
	InstallScenarioCLI(name string) error
	EnsureScenarioCLI(name string) error
	InstallResourceCLI(name string) error
	InstallAllScenarioCLIs() error
	InstallEnabledResourceCLIs() error
}

type setupPrivilegeSession interface {
	hostreqkit.SetupPrivilegeSession
	setupprivilege.A2AssetCommitSession
	Close() error
}

type setupDeps struct {
	currentHost                 func() vrooliruntime.Host
	loadProject                 func(string) (scenario.Scenario, error)
	markComplete                func(string, string) error
	syncResourceSchema          func(string) error
	newCLIInstallManager        func(root, home string) (cliInstallManager, error)
	recordProjectInstall        func(root, home string) error
	resolveHostRequirements     func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error)
	inspectRequirements         func(environment string, resolution hostreq.Resolution) (vrooliruntime.Report, error)
	ensureRequirements          func(opts vrooliruntime.EnsureOptions, resolution hostreq.Resolution) (vrooliruntime.Report, error)
	inspectSetupAssetPlan       func(context.Context, string, setupassets.Plan, string) (setupassets.Inspection, error)
	applySetupAssetPlan         func(context.Context, string, string, string, setupassets.Inspection, io.Writer, io.Writer, setupprivilege.A2AssetCommitSession) error
	newSetupPrivilegeSession    func(context.Context, string, io.Writer, io.Writer) setupPrivilegeSession
	ensureBootstrapTools        func(home string, opts vrooliruntime.EnsureOptions) error
	elevationFacts              func() hostreqkit.ElevationFacts
	newPortsManager             func(root, home string) (*ports.Manager, error)
	startProjectAPI             func(root string, spec apiLaunchSpec, stdout, stderr io.Writer) error
	stopProjectAPI              func(port int) []int
	apiAlreadyHealthy           func(port int) (bool, error)
	startOrchestrator           func(root, home string, stdout, stderr io.Writer) error
	healthCheck                 func(port int, timeout time.Duration) error
	loadDotEnv                  func(path string) (map[string]string, error)
	now                         func() time.Time
	osExecutable                func() (string, error)
	onboardingPortCommandRunner func(ctx context.Context, name string, args ...string) ([]byte, error)
	openOnboardingURL           func(url string) error
	onboardingCLIExecutable     func() (string, error)
	runOnboardingCLI            func(context.Context, string, string, io.Reader, io.Writer, io.Writer) error
	detectPresentation          func(context.Context) hostinventory.Capability
	resourceController          func(root, home string) resourceRunner
	installPrivilegeBroker      func(context.Context, string, Options, io.Writer, io.Writer) (privilegebroker.SetupStatus, error)
	inspectPrivilegeBroker      func() privilegebroker.SetupStatus
	configureCredentialBackend  func(context.Context, io.Writer, io.Writer, string) error
	discoverCapabilities        func(context.Context, string, string) ([]operatorcapability.Status, error)
	// bootRecoveryStatus reads the autoheal API's boot-recovery projection
	// for `setup status`; nil means the live fetch.
	bootRecoveryStatus func(context.Context) (BootRecoveryStatus, error)
}

type setupService struct {
	deps setupDeps
}

func runOnboardingCLICommand(ctx context.Context, executable, root string, stdin io.Reader, stdout, stderr io.Writer) error {
	return shell.CommandWithDefaults(shell.Spec{Context: ctx, Name: executable, Args: []string{"wizard", "run", "--interactive"}, Dir: root, Stdin: stdin, Stdout: stdout, Stderr: stderr}).Run()
}

func defaultSetupDeps(repoRoots ...string) setupDeps {
	repoRoot := ""
	if len(repoRoots) > 0 {
		repoRoot = repoRoots[0]
	}
	return setupDeps{
		currentHost:        vrooliruntime.Current,
		loadProject:        project.LoadProject,
		markComplete:       markComplete,
		syncResourceSchema: syncResourceSchemaArtifacts,
		newCLIInstallManager: func(root, home string) (cliInstallManager, error) {
			return cliinstall.NewManager(root, home)
		},
		recordProjectInstall:    cliinstall.RecordProjectSetup,
		resolveHostRequirements: hostreq.Resolve,
		inspectRequirements:     vrooliruntime.InspectRequirements,
		ensureRequirements:      vrooliruntime.EnsureRequirements,
		ensureBootstrapTools:    ensureBootstrapHostTools,
		elevationFacts:          hostreqkit.ElevationFactsFn,
		newPortsManager: func(root, home string) (*ports.Manager, error) {
			return ports.NewManager(root, home)
		},
		startProjectAPI:   startProjectAPI,
		stopProjectAPI:    func(port int) []int { return stopManagedProjectAPI(port, defaultAPIProcessOps()) },
		apiAlreadyHealthy: apiAlreadyHealthy,
		startOrchestrator: startOrchestrator,
		healthCheck:       waitForHTTPHealth,
		loadDotEnv:        loadDotEnv,
		now:               time.Now,
		osExecutable:      os.Executable,
		onboardingPortCommandRunner: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return shell.NewCommandContext(ctx, name, args...).CombinedOutput()
		},
		openOnboardingURL: func(url string) error {
			return shell.OpenURL(shell.LookPath, func(spec shell.Spec) error { return shell.CommandWithDefaults(spec).Run() }, url)
		},
		onboardingCLIExecutable: func() (string, error) { return exec.LookPath(onboardingSlug) },
		runOnboardingCLI:        runOnboardingCLICommand,
		detectPresentation:      hostinventory.Detect,
		resourceController: func(root, home string) resourceRunner {
			return resources.NewController(root, home)
		},
		installPrivilegeBroker: func(ctx context.Context, executable string, opts Options, stdout, stderr io.Writer) (privilegebroker.SetupStatus, error) {
			installer := privilegebroker.DefaultInstallerForRepo(executable, repoRoot)
			installer.SetupSession = opts.setupPrivilegeSession
			return installer.InstallForSetup(ctx, opts.SudoMode, stdout, stderr)
		},
		inspectPrivilegeBroker:     privilegebroker.Inspect,
		configureCredentialBackend: configureCredentialBackend,
		discoverCapabilities:       DiscoverCapabilities,
	}
}

func newSetupService(deps setupDeps) *setupService {
	if deps.elevationFacts == nil {
		deps.elevationFacts = hostreqkit.ElevationFactsFn
	}
	if deps.configureCredentialBackend == nil {
		deps.configureCredentialBackend = func(context.Context, io.Writer, io.Writer, string) error { return nil }
	}
	if deps.discoverCapabilities == nil {
		deps.discoverCapabilities = func(context.Context, string, string) ([]operatorcapability.Status, error) { return nil, nil }
	}
	if deps.onboardingCLIExecutable == nil {
		deps.onboardingCLIExecutable = func() (string, error) { return exec.LookPath(onboardingSlug) }
	}
	if deps.runOnboardingCLI == nil {
		deps.runOnboardingCLI = runOnboardingCLICommand
	}
	if deps.detectPresentation == nil {
		deps.detectPresentation = hostinventory.Detect
	}
	if deps.bootRecoveryStatus == nil {
		deps.bootRecoveryStatus = fetchBootRecovery
	}
	return &setupService{deps: deps}
}

func RunSetupWithOptions(root, home string, opts Options, stdout, stderr io.Writer) error {
	return newSetupService(defaultSetupDeps(root)).RunSetupWithOptions(root, home, opts, stdout, stderr)
}

func (s *setupService) RunSetupWithOptions(root, home string, opts Options, stdout, stderr io.Writer) (err error) {
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	if opts.Subcommand == "broker" {
		return s.runSetupBroker(root, opts, stdout, stderr)
	}
	if opts.Subcommand == "scenario" {
		return s.runScenarioHostSetup(root, home, opts, stdout, stderr)
	}
	if opts.Selection == nil && strings.TrimSpace(opts.SelectionB64) != "" {
		selection, decodeErr := DecodeSelectionB64(opts.SelectionB64)
		if decodeErr != nil {
			return decodeErr
		}
		opts.Selection = selection
	}
	if opts.Selection != nil {
		if selectionErr := ValidateSelectionContract(opts.Selection); selectionErr != nil {
			return selectionErr
		}
		// Explicit argv selectors remain available for the target's complete
		// closure projection and are not silently overwritten.
		if strings.TrimSpace(opts.Scenarios) == "" {
			opts.Scenarios = strings.Join(opts.Selection.GetScenarios(), ",")
			if opts.Scenarios == "" {
				opts.Scenarios = setupNone
			}
		}
		if strings.TrimSpace(opts.Resources) == "" {
			opts.Resources = strings.Join(opts.Selection.GetOptionalResources(), ",")
			if opts.Resources == "" {
				opts.Resources = setupNone
			}
		}
	}
	if strings.TrimSpace(opts.Resources) == "" {
		defaultResources, selectionErr := defaultSetupResourceSelection(opts.Context, root, home)
		if selectionErr != nil {
			return fmt.Errorf("resolve default setup resources: %w", selectionErr)
		}
		opts.resolvedResources = &defaultResources
		opts.Resources = strings.Join(defaultResources.names, ",")
		if opts.Resources == "" {
			opts.Resources = setupNone
		}
	}
	var terminalReport vrooliruntime.Report
	var terminalReportErr error
	var degradedResources []string
	var onboardingResult *OnboardingResult
	var readinessVerdict *SetupReadiness
	statePath := ""
	if locator, locatorErr := projectstate.NewLocator(home, root); locatorErr == nil {
		statePath = locator.ActiveSetupPath()
	}
	progress := newProgressCoordinator(progressWriter(stderr, stdout), progressOptions{DryRun: opts.DryRun, StatePath: statePath})
	defer func() {
		// Every terminal path carries the verdict, including a dry run and an
		// early return. Computing it only on the happy path would leave the
		// most common inspection without the one fact it exists to report.
		if readinessVerdict == nil && err == nil {
			verdict := verifySetupReadiness(root, terminalReport, terminalReportErr)
			readinessVerdict = &verdict
		}
		result := finalizeSetupResultConfiguration(setupTerminalResult(progress.CurrentPhase(), terminalReport, err, degradedResources), home, root, err, readinessVerdict)
		result.Onboarding = onboardingResult
		if writeErr := writeSetupResult(opts.ResultPath, result); writeErr != nil && err == nil {
			err = writeErr
		}
	}()
	if err := opts.Context.Err(); err != nil {
		return err
	}
	switch opts.Subcommand {
	case "status":
		return s.runSetupStatus(root, home, opts, stdout)
	case "explain":
		return s.runSetupExplain(root, home, opts, stdout)
	}
	progress.Start()
	// Evaluate the named return value when setup exits. Passing err directly to
	// defer would capture its initial nil value, causing a failed setup (for
	// example, an incomplete ownership migration) to render as "Complete".
	defer func() { progress.Finish(err) }()
	flow := setupFlow{service: s, root: root, home: home, opts: opts, stdout: stdout, stderr: stderr, progress: progress}
	if err := flow.prepareProject(); err != nil {
		return err
	}
	resolved, err := flow.resolveRequirements()
	if err != nil {
		return err
	}
	closer, _ := resolved.ensure.SetupPrivilegeSession.(interface{ Close() error })
	if closer != nil {
		defer func() { err = errors.Join(err, closer.Close()) }()
	}
	report, stop, err := flow.applyRequirements(&resolved)
	terminalReport = report
	resolved.report = report
	if err != nil || stop {
		return err
	}
	completion, err := flow.completeSetup(resolved)
	degradedResources = completion.degradedResources
	onboardingResult = completion.onboardingResult
	readinessVerdict = completion.readinessVerdict
	return err
}

func (s *setupService) runScenarioHostSetup(root, home string, opts Options, stdout, stderr io.Writer) (resultErr error) {
	if err := opts.Context.Err(); err != nil {
		return err
	}
	name := strings.TrimSpace(opts.ScenarioName)
	if name == "" {
		return fmt.Errorf("setup scenario requires a scenario name")
	}
	resolution, err := s.deps.resolveHostRequirements(root, home, hostreq.ResolveOptions{
		ExcludeRoot: true, Environment: "minimal", When: "setup", Resources: setupNone,
		Scenarios: name, Platform: hostreqspec.CurrentPlatform(),
	})
	if err != nil {
		return fmt.Errorf("resolve host requirements for scenario %q: %w", name, err)
	}
	if len(resolution.Tools)+len(resolution.Safeguards) == 0 {
		return fmt.Errorf("scenario %q declares no setup host requirements", name)
	}
	assetPlan, assetPlanPath, hasAssetPlan, err := setupassets.LoadScenarioPlan(root, name)
	if err != nil {
		return err
	}
	var assetBaseline setupassets.Inspection
	opts.Environment, opts.Resources, opts.Scenarios = "minimal", setupNone, name
	ensure := vrooliruntime.EnsureOptions{
		Context: opts.Context, Environment: "minimal", SudoMode: opts.SudoMode, DryRun: opts.DryRun,
		AutoInstall: true, IncludeOptional: opts.IncludeOptional, Stdout: stdout, Stderr: stderr,
	}
	if opts.DryRun {
		_, _ = fmt.Fprintf(stdout, "[INFO]    Previewing only scenario %q host requirements; no project bootstrap or unrelated requirements are included.\n", name)
	} else {
		_, _ = fmt.Fprintf(stdout, "[INFO]    Applying only scenario %q host requirements.\n", name)
	}
	if hasAssetPlan {
		// The scenario-owned asset plan pins the host tool package list too.
		// Inspect it before any package apply so changed declarations fail closed.
		previewOptions := ensure
		previewOptions.DryRun = true
		preview, previewErr := s.deps.ensureRequirements(previewOptions, resolution)
		previewRender := opts
		previewRender.DryRun = true
		renderSetupRequirementResult(stdout, previewRender, preview)
		if previewErr != nil {
			return fmt.Errorf("preview A2 host tools: %w", previewErr)
		}
		if err := setupassets.ValidateToolPreview(assetPlan, preview); err != nil {
			return err
		}
		inspect := s.deps.inspectSetupAssetPlan
		if inspect == nil {
			inspect = setupassets.Inspect
		}
		assetPreview, inspectErr := inspect(opts.Context, root, assetPlan, assetPlanPath)
		if inspectErr != nil {
			return inspectErr
		}
		assetBaseline = assetPreview
		inspectionBytes, _ := json.MarshalIndent(assetPreview, "", "  ")
		_, _ = fmt.Fprintf(stdout, "[INFO]    Scenario asset plan (review only):\n%s\n", inspectionBytes)
		if len(assetPreview.Stops) > 0 {
			return fmt.Errorf("asset plan stop condition: %s", strings.Join(assetPreview.Stops, "; "))
		}
		if err := setupassets.ValidateInitialHeadroom(assetPlan, assetPreview); err != nil {
			return err
		}
		if opts.DryRun {
			_, _ = fmt.Fprintln(stdout, "[INFO]    Dry-run complete; no host changes or image downloads were made.")
			return nil
		}
	}
	var ownedSession setupPrivilegeSession
	if ensure.SetupPrivilegeSession == nil && shouldCreateSetupPrivilegeSession(opts.SudoMode, s.deps.elevationFacts()) {
		executable, executableErr := s.deps.osExecutable()
		if executableErr != nil {
			return fmt.Errorf("resolve executable for scenario setup privilege session: %w", executableErr)
		}
		flow := setupFlow{service: s, opts: opts, stdout: stdout, stderr: stderr}
		ownedSession = flow.newSetupPrivilegeSession(executable)
		ensure.SetupPrivilegeSession = ownedSession
		defer func() { resultErr = errors.Join(resultErr, ownedSession.Close()) }()
	}
	report, err := s.deps.ensureRequirements(ensure, resolution)
	renderSetupRequirementResult(stdout, opts, report)
	if err != nil {
		return fmt.Errorf("apply host requirements for scenario %q: %w", name, err)
	}
	if hasAssetPlan {
		// The first capacity snapshot is intentionally taken before package
		// installation; asset apply compares that baseline with live capacity
		// again after packages and verified staging have consumed disk.
		apply := s.deps.applySetupAssetPlan
		if apply == nil {
			apply = setupassets.ApplyScenarioPlanWithSession
		}
		assetSession, _ := ensure.SetupPrivilegeSession.(setupprivilege.A2AssetCommitSession)
		if err := apply(opts.Context, root, name, opts.SudoMode, assetBaseline, stdout, stderr, assetSession); err != nil {
			return fmt.Errorf("apply declared scenario assets: %w", err)
		}
	}
	if opts.DryRun {
		_, _ = fmt.Fprintln(stdout, "[INFO]    Dry-run complete; no host changes were made.")
	}
	return nil
}

type setupFlow struct {
	service  *setupService
	root     string
	home     string
	opts     Options
	stdout   io.Writer
	stderr   io.Writer
	progress *progressCoordinator
}

type resolvedSetup struct {
	requirements hostreq.Resolution
	executable   string
	ensure       vrooliruntime.EnsureOptions
	report       vrooliruntime.Report
	brokerStatus *privilegebroker.SetupStatus
	assetPlans   []scenarioAssetPlan
}

type scenarioAssetPlan struct {
	name     string
	baseline setupassets.Inspection
}

type setupCompletion struct {
	degradedResources []string
	onboardingResult  *OnboardingResult
	readinessVerdict  *SetupReadiness
}

func (f setupFlow) prepareProject() error {
	if err := f.opts.Context.Err(); err != nil {
		return err
	}
	f.progress.StartPhase(PhaseValidation)
	if err := f.service.deps.currentHost().ValidateSetup(); err != nil {
		return err
	}
	f.progress.CompletePhase()
	f.progress.StartPhase(PhaseProject)
	if _, err := f.service.deps.loadProject(f.root); err != nil {
		return err
	}
	f.progress.CompletePhase()
	if f.opts.DryRun {
		return nil
	}
	f.progress.StartPhase(PhaseFilesystem)
	if err := ensureProjectFilesystemWithRecovery(f.opts.Context, f.root, f.home); err != nil {
		return err
	}
	locator, err := projectstate.NewLocator(f.home, f.root)
	if err != nil {
		return err
	}
	if err := runOwnershipMigration(f.opts.Context, locator, f.stdout, f.stderr); err != nil {
		return err
	}
	f.progress.CompletePhase()
	return nil
}

func (f setupFlow) resolveRequirements() (resolvedSetup, error) {
	if err := f.opts.Context.Err(); err != nil {
		return resolvedSetup{}, err
	}
	f.progress.StartPhase(PhaseResolution)
	requirements, err := f.service.deps.resolveHostRequirements(f.root, f.home, hostreq.ResolveOptions{Environment: f.opts.Environment, When: "setup", Resources: f.opts.Resources, Scenarios: f.opts.Scenarios, Platform: hostreqspec.CurrentPlatform()})
	if err != nil {
		return resolvedSetup{}, err
	}
	if err := f.opts.Context.Err(); err != nil {
		return resolvedSetup{}, err
	}
	f.progress.CompletePhase()
	requirements = bootstrapAwareRequirements(requirements)
	if f.opts.BootstrapOnly {
		requirements = bootstrapOnlyRequirements(requirements)
	}
	executable, err := f.service.deps.osExecutable()
	if err != nil {
		return resolvedSetup{}, fmt.Errorf("resolve executable for onboarding apply grant: %w", err)
	}
	if !f.opts.BootstrapOnly {
		requirements = addOnboardingApplyPrivilegeRequirement(requirements, executable)
	}
	ensure := vrooliruntime.EnsureOptions{Context: f.opts.Context, Environment: f.opts.Environment, SudoMode: f.opts.SudoMode, DryRun: f.opts.DryRun, AutoInstall: true, IncludeOptional: f.opts.IncludeOptional, MaintenanceWindow: f.opts.MaintenanceWindow, Stdout: f.stdout, Stderr: f.stderr, OnOperation: f.progress.Operation}
	assetPlans, err := f.planScenarioAssets(requirements, ensure)
	if err != nil {
		return resolvedSetup{}, err
	}
	if shouldCreateSetupPrivilegeSession(f.opts.SudoMode, f.service.deps.elevationFacts()) {
		ensure.SetupPrivilegeSession = f.newSetupPrivilegeSession(executable)
	}
	return resolvedSetup{requirements: requirements, executable: executable, ensure: ensure, assetPlans: assetPlans}, nil
}

func (f setupFlow) newSetupPrivilegeSession(executable string) setupPrivilegeSession {
	if create := f.service.deps.newSetupPrivilegeSession; create != nil {
		return create(f.opts.Context, executable, f.stdout, f.stderr)
	}
	return setupprivilege.NewSession(f.opts.Context, executable, f.stdout, f.stderr)
}

// planScenarioAssets inspects signed asset plans declared by the selected
// scenarios before setup mutates the host. Generic setup leaves unselected
// scenarios untouched; a selected scenario's host tools and assets therefore
// converge through the same setup invocation.
func (f setupFlow) planScenarioAssets(requirements hostreq.Resolution, ensure vrooliruntime.EnsureOptions) ([]scenarioAssetPlan, error) {
	selector := strings.TrimSpace(f.opts.Scenarios)
	if selector == "" || strings.EqualFold(selector, setupNone) {
		return nil, nil
	}
	var names []string
	if strings.EqualFold(selector, "all") {
		report, err := scenario.DiscoverReport(f.root, scenario.SandboxEnv{})
		if err != nil {
			return nil, fmt.Errorf("discover selected scenarios for setup assets: %w", err)
		}
		for _, item := range report.Items {
			names = append(names, item.Slug)
		}
	} else {
		for _, name := range strings.Split(selector, ",") {
			if name = strings.TrimSpace(name); name != "" {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	type candidate struct {
		name string
		plan setupassets.Plan
		path string
	}
	candidates := make([]candidate, 0, 1)
	for _, name := range names {
		plan, path, found, err := setupassets.LoadScenarioPlan(f.root, name)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		if len(candidates) > 0 {
			return nil, fmt.Errorf("selected scenarios declare multiple setup asset plans; select one asset-owning scenario per setup invocation")
		}
		candidates = append(candidates, candidate{name: name, plan: plan, path: path})
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	previewOptions := ensure
	previewOptions.DryRun = true
	preview, err := f.service.deps.ensureRequirements(previewOptions, requirements)
	if err != nil {
		return nil, fmt.Errorf("preview selected scenario host tools for asset plans: %w", err)
	}
	plans := make([]scenarioAssetPlan, 0, len(candidates))
	for _, candidate := range candidates {
		if err := setupassets.ValidateToolPreview(candidate.plan, preview); err != nil {
			return nil, err
		}
		inspect := f.service.deps.inspectSetupAssetPlan
		if inspect == nil {
			inspect = setupassets.Inspect
		}
		inspection, err := inspect(f.opts.Context, f.root, candidate.plan, candidate.path)
		if err != nil {
			return nil, err
		}
		inspectionJSON, _ := json.MarshalIndent(inspection, "", "  ")
		_, _ = fmt.Fprintf(f.stdout, "[INFO]    Scenario asset plan for %s (review only):\n%s\n", candidate.name, inspectionJSON)
		if len(inspection.Stops) > 0 {
			return nil, fmt.Errorf("asset plan stop condition for scenario %s: %s", candidate.name, strings.Join(inspection.Stops, "; "))
		}
		if err := setupassets.ValidateInitialHeadroom(candidate.plan, inspection); err != nil {
			return nil, err
		}
		plans = append(plans, scenarioAssetPlan{name: candidate.name, baseline: inspection})
	}
	return plans, nil
}

func shouldCreateSetupPrivilegeSession(sudoMode string, elevation hostreqkit.ElevationFacts) bool {
	return strings.EqualFold(strings.TrimSpace(sudoMode), "ask") &&
		elevation.Platform == string(hostreqspec.PlatformLinux) && !elevation.Elevated
}

func (f setupFlow) applyRequirements(resolved *resolvedSetup) (vrooliruntime.Report, bool, error) {
	if !f.opts.DryRun {
		f.progress.StartPhase(PhaseBootstrap)
		f.progress.Operation("Checking bootstrap tools (git, go)")
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Checking bootstrap tools (git, go)...")
		if err := f.service.deps.ensureBootstrapTools(f.home, resolved.ensure); err != nil {
			return vrooliruntime.Report{}, false, err
		}
		if err := f.opts.Context.Err(); err != nil {
			return vrooliruntime.Report{}, false, err
		}
		f.progress.CompletePhase()
		// The remote deployment owner uses the privilege broker to apply the
		// remaining host requirements. Install it as soon as the native CLI is
		// available so a first setup cannot deadlock behind a later safeguard
		// that needs source or services delivered by the deployment itself.
		brokerOptions := f.opts
		if session, ok := resolved.ensure.SetupPrivilegeSession.(privilegebroker.SetupPrivilegeSession); ok {
			brokerOptions.setupPrivilegeSession = session
		}
		status, err := f.service.deps.installPrivilegeBroker(f.opts.Context, resolved.executable, brokerOptions, f.stdout, f.stderr)
		if err != nil {
			return vrooliruntime.Report{}, false, fmt.Errorf("install privilege broker before host requirements: %w", err)
		}
		resolved.brokerStatus = &status
	}
	f.progress.StartPhase(PhaseRequirements)
	f.progress.Operation("Applying selected host requirements")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Applying selected host requirements...")
	report, err := f.service.deps.ensureRequirements(resolved.ensure, resolved.requirements)
	renderSetupRequirementResult(f.stdout, f.opts, report)
	if err != nil && !f.opts.DryRun {
		return report, false, err
	}
	f.progress.CompletePhase()
	if f.opts.DryRun {
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Dry-run mode skips git configuration, resource installation, and setup completion markers")
		return report, true, nil
	}
	return report, false, nil
}

func (f setupFlow) completeSetup(resolved resolvedSetup) (setupCompletion, error) {
	var completion setupCompletion
	if err := f.opts.Context.Err(); err != nil {
		return completion, err
	}
	if f.opts.BootstrapOnly {
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Bootstrap-only setup applied host requirements; native CLI finalization is still required")
		return completion, nil
	}
	if err := f.applyAssetPlans(resolved); err != nil {
		return completion, err
	}
	f.progress.StartPhase(PhaseGeneratedPackages)
	f.progress.Operation("Generating repository packages")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Generating repository packages needed by the control plane...")
	if err := lifecycle.ProvisionGeneratedPackages(f.root, f.home, f.stdout, f.stdout); err != nil {
		return completion, fmt.Errorf("provision generated packages: %w", err)
	}
	f.progress.CompletePhase()
	if err := f.configureCredentialsAndReportBroker(resolved.brokerStatus); err != nil {
		return completion, err
	}
	degraded, err := f.reconcileResourcesAndCLI()
	if err != nil {
		return completion, err
	}
	completion.degradedResources = degraded
	onboarding, err := f.finalizeInstall()
	if err != nil {
		return completion, err
	}
	completion.onboardingResult = onboarding
	verdict := verifySetupReadiness(f.root, resolved.report, nil)
	completion.readinessVerdict = &verdict
	f.progress.CompletePhase()
	f.progress.StartPhase(PhaseCompletion)
	if len(degraded) > 0 {
		_, _ = fmt.Fprintf(f.stdout, "[WARN]    Setup completed with degraded optional resources: %s\n", strings.Join(degraded, ", "))
	}
	renderSetupReadinessVerdict(f.stdout, verdict, configurationAlreadyComplete(f.home, f.root))
	f.progress.CompletePhase()
	return completion, nil
}

func (f setupFlow) applyAssetPlans(resolved resolvedSetup) error {
	for _, plan := range resolved.assetPlans {
		apply := f.service.deps.applySetupAssetPlan
		if apply == nil {
			apply = setupassets.ApplyScenarioPlanWithSession
		}
		session, _ := resolved.ensure.SetupPrivilegeSession.(setupprivilege.A2AssetCommitSession)
		if err := apply(f.opts.Context, f.root, plan.name, f.opts.SudoMode, plan.baseline, f.stdout, f.stderr, session); err != nil {
			return fmt.Errorf("apply declared assets for scenario %s: %w", plan.name, err)
		}
	}
	return nil
}

func (f setupFlow) configureCredentialsAndReportBroker(brokerStatus *privilegebroker.SetupStatus) error {
	f.progress.StartPhase(PhaseCredentials)
	f.progress.Operation("Configuring the credential backend")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Configuring the credential backend...")
	passphrase := ""
	if f.opts.CredentialPassphraseStdin {
		var err error
		passphrase, err = readCredentialPassphraseStdin()
		if err != nil {
			return err
		}
	}
	if err := f.service.deps.configureCredentialBackend(f.opts.Context, f.stdout, f.stderr, passphrase); err != nil {
		return err
	}
	f.progress.CompletePhase()
	f.progress.StartPhase(PhaseCredentialCapabilities)
	f.progress.Operation("Preparing the Scenario Authenticator setup owner")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Preparing the Scenario Authenticator setup owner...")
	manager, err := f.service.deps.newCLIInstallManager(f.root, f.home)
	if err != nil {
		return err
	}
	if err := manager.EnsureScenarioCLI("scenario-authenticator"); err != nil {
		return fmt.Errorf("prepare Scenario Authenticator CLI for operator-consented principal setup: %w", err)
	}
	f.progress.Operation("Discovering operator capabilities")
	if err := discoverAndQueueCapabilities(f.opts.Context, f.service.deps.discoverCapabilities, f.root, f.home, f.stdout); err != nil {
		return err
	}
	f.progress.CompletePhase()
	f.progress.StartPhase(PhasePrivilegeBroker)
	f.progress.Operation("Reporting privilege broker status")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Reporting privilege broker status...")
	if brokerStatus == nil {
		return fmt.Errorf("privilege broker status missing after setup installation phase")
	}
	renderPrivilegeBrokerStatus(f.stdout, *brokerStatus)
	f.progress.CompletePhase()
	return nil
}

func (f setupFlow) reconcileResourcesAndCLI() ([]string, error) {
	f.progress.StartPhase(PhaseGit)
	f.progress.Operation("Configuring Git defaults")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Configuring Git defaults...")
	if err := configureGit(f.root); err != nil {
		return nil, err
	}
	f.progress.CompletePhase()
	f.progress.StartPhase(PhaseResources)
	f.progress.Operation("Reconciling selected resources")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Reconciling selected resources...")
	degraded, err := f.service.maybeInstallResources(f.root, f.home, f.opts, f.stdout, f.stderr, f.progress.Operation)
	if err != nil {
		return nil, err
	}
	f.progress.CompletePhase()
	f.progress.StartPhase(PhaseCLI)
	if strings.TrimSpace(f.opts.Resources) == setupNone {
		f.progress.Operation("Skipping resource CLI synchronization")
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Skipping resource CLI schema synchronization (resources=none)")
	} else {
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Synchronizing resource CLI schemas...")
		if err := f.service.deps.syncResourceSchema(f.root); err != nil {
			return nil, err
		}
	}
	f.progress.CompletePhase()
	return degraded, nil
}

func (f setupFlow) finalizeInstall() (*OnboardingResult, error) {
	f.progress.StartPhase(PhaseFinalize)
	f.progress.Operation("Refreshing selected scenario and resource CLIs")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Refreshing the bootstrap and selected scenario CLIs...")
	manager, err := f.service.deps.newCLIInstallManager(f.root, f.home)
	if err != nil {
		return nil, err
	}
	if err := manager.EnsureScenarioCLI("secrets-manager"); err != nil {
		return nil, fmt.Errorf("refresh secrets-manager bootstrap CLI: %w", err)
	}
	if err := installSelectedCLIs(manager, f.opts.Resources, f.opts.Scenarios, f.progress.Operation); err != nil {
		return nil, err
	}
	if err := f.service.deps.recordProjectInstall(f.root, f.home); err != nil {
		return nil, fmt.Errorf("record project install inventory: %w", err)
	}
	if err := f.service.deps.markComplete(f.home, f.root); err != nil {
		return nil, err
	}
	result, handoffErr := f.service.runOnboardingHandoff(f.root, f.home, f.opts, f.stdout, f.stderr)
	if handoffErr != nil {
		_, _ = fmt.Fprintf(f.stderr, "[WARN]    Onboarding handoff unavailable: %v\n", handoffErr)
	}
	return result, nil
}

func renderSetupReadinessVerdict(stdout io.Writer, verdict SetupReadiness, markerPresent bool) {
	switch {
	case verdict.Source == ReadinessSourceUnavailable:
		_, _ = fmt.Fprintf(stdout, "[WARN]    Setup finished; configuration could not be verified: %s\n", verdict.Reason)
	case !markerPresent:
		// Without the marker, normal remediation can claim completion even
		// though configuration is pending.
		_, _ = fmt.Fprintln(stdout, "[INFO]    Bootstrap setup completed; configuration remains pending until onboarding reports completion.")
		action := "Finish configuration in onboarding"
		if len(verdict.Blockers) > 0 {
			action = fmt.Sprintf("Unresolved: %s. %s", strings.Join(verdict.Blockers, ", "), action)
		}
		_, _ = fmt.Fprintf(stdout, "[ACTION]  %s: `%s wizard run --interactive`\n", action, onboardingSlug)
		return
	case verdict.Status == ReadinessStatusReady:
		_, _ = fmt.Fprintln(stdout, "[INFO]    Setup completed; configuration verified ready.")
	case verdict.Status == ReadinessStatusDegraded:
		_, _ = fmt.Fprintln(stdout, "[INFO]    Setup completed; configuration verified with optional items unresolved.")
	default:
		_, _ = fmt.Fprintf(stdout, "[WARN]    Setup completed, but configuration is not verified: %s\n", strings.Join(verdict.Blockers, ", "))
	}
	if verdict.Status != ReadinessStatusReady {
		_, _ = fmt.Fprintf(stdout, "[ACTION]  %s\n", readinessRemediation(verdict))
	}
}

// finalizeSetupResultConfiguration decides setup's last word.
//
// A present marker is no longer sufficient on its own. The marker is written by
// onboarding, and trusting it alone is how a run reported success over a host
// with a required credential absent and a required safeguard unapplied. When
// the verdict contradicts the marker, the honest answer is that configuration
// is pending, and the remediation names the one command that resolves it.
func finalizeSetupResultConfiguration(result SetupResult, home, root string, runErr error, verdict *SetupReadiness) SetupResult {
	if runErr != nil {
		return result
	}
	result.Readiness = verdict
	if configurationAlreadyComplete(home, root) {
		result.ConfigurationPending = false
		if result.Status != SetupStatusSuccess {
			return result
		}
		if verdict == nil {
			result.Category = SetupCategorySuccess
			result.Remediation = "Setup and onboarding configuration are complete."
			return result
		}
		result.Remediation = readinessRemediation(*verdict)
		if verdict.Status == ReadinessStatusMissing || verdict.Status == ReadinessStatusUnsupported {
			result.Category = SetupCategoryConfigurationPending
			result.ConfigurationPending = true
		} else {
			result.Category = SetupCategorySuccess
		}
		return result
	}
	if result.Status == SetupStatusSuccess || result.Status == SetupStatusDegraded {
		result.ConfigurationPending = true
		if result.Status == SetupStatusSuccess {
			result.Category = SetupCategoryConfigurationPending
			result.Remediation = "Bootstrap completed. Continue in vrooli-onboarding to finish configuration."
			if verdict != nil && len(verdict.Blockers) > 0 {
				result.Remediation = readinessRemediation(*verdict)
			}
		}
	}
	return result
}

func installSelectedCLIs(manager cliInstallManager, resourceSelector, scenarioSelector string, onOperation ...func(string)) error {
	operation := func(label string) {}
	if len(onOperation) > 0 && onOperation[0] != nil {
		operation = onOperation[0]
	}
	resources := strings.TrimSpace(resourceSelector)
	switch resources {
	case setupNone:
	case "", "enabled":
		operation("Refreshing enabled resource CLIs")
		if err := manager.InstallEnabledResourceCLIs(); err != nil {
			return err
		}
	default:
		for _, name := range splitSelection(resources) {
			operation("Refreshing resource CLI " + name)
			if err := manager.InstallResourceCLI(name); err != nil {
				return err
			}
		}
	}

	scenarios := strings.TrimSpace(scenarioSelector)
	switch scenarios {
	case "", setupNone:
	case "all":
		operation("Refreshing all scenario CLIs")
		if err := manager.InstallAllScenarioCLIs(); err != nil {
			return err
		}
	default:
		for _, name := range splitSelection(scenarios) {
			operation("Refreshing scenario CLI " + name)
			if err := manager.InstallScenarioCLI(name); err != nil {
				return err
			}
		}
	}
	return nil
}

func splitSelection(value string) []string {
	items := make([]string, 0)
	for _, raw := range strings.Split(value, ",") {
		if name := strings.TrimSpace(raw); name != "" {
			items = append(items, name)
		}
	}
	return items
}

// bootstrapAwareRequirements makes the bootstrap contract explicit without
// coupling it to the root manifest's environment filters. git and Go are always
// required, ordered first, and installed by ensureBootstrapHostTools before any
// other requirement can invoke them. When present, rasdaemon is ordered before
// mcelog because mcelog's modern-distribution fallback can only recognize that
// it is superseded after rasdaemon is active. Docker is deliberately removed
// from the global set; selected container resources demand it later via
// preflightDockerResources.
func setupNeeded(home, root, slug string) bool {
	if forceSetupApplies(slug) {
		return true
	}
	locator, err := projectstate.NewLocator(home, root)
	if err != nil {
		return true
	}
	return !locator.HasBootstrapComplete()
}
