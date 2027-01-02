package setup

import (
	"context"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/onboardinghandoff"
	"github.com/vrooli/vrooli/internal/ports"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	"github.com/vrooli/vrooli/internal/project"
	"github.com/vrooli/vrooli/internal/projectapi"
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
	defaultEnvironment = EnvironmentDevelopment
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
	// Profile names a canonical setup posture (development|production|minimal).
	// It fills unset selectors and carries phase policy such as whether
	// generated packages or scenario CLIs are built.
	Profile string
	profile *Profile
}

// onboardingApplyGrantRequired reports whether this setup invocation needs the
// privileged onboarding-apply sudoers grant. A node/profile that disables the
// onboarding handoff has no UI or API consumer for that grant, so requiring it
// would add a privileged host mutation for an unused capability.
func onboardingApplyGrantRequired(opts Options) bool {
	return opts.Onboarding != onboardinghandoff.ModeNone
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
	currentHost                 func() hostreqkit.Host
	loadProject                 func(string) (scenario.Scenario, error)
	markComplete                func(string, string, string) error
	syncResourceSchema          func(string) error
	newCLIInstallManager        func(root, home string) (cliInstallManager, error)
	recordProjectInstall        func(root, home string) error
	resolveHostRequirements     func(root, home string, opts hostreq.ResolveOptions) (hostreq.Resolution, error)
	inspectRequirements         func(environment string, resolution hostreq.Resolution) (hostreqkit.Report, error)
	ensureRequirements          func(opts hostreqkit.EnsureOptions, resolution hostreq.Resolution) (hostreqkit.Report, error)
	inspectSetupAssetPlan       func(context.Context, string, setupassets.Plan, string) (setupassets.Inspection, error)
	applySetupAssetPlan         func(context.Context, string, string, string, setupassets.Inspection, io.Writer, io.Writer, setupprivilege.A2AssetCommitSession) error
	newSetupPrivilegeSession    func(context.Context, string, io.Writer, io.Writer) setupPrivilegeSession
	ensureBootstrapTools        func(home string, opts hostreqkit.EnsureOptions, tools []string) error
	checkAccountTools           func(ctx context.Context, home string, tools []string, stdout io.Writer) error
	elevationFacts              func() hostreqkit.ElevationFacts
	newPortsManager             func(root, home string) (*ports.Manager, error)
	startProjectAPI             func(root string, spec apiLaunchSpec, stdout, stderr io.Writer) error
	stopProjectAPI              func(port int) []int
	askAPI                      func(port int) apiState
	outdatedAPI                 func(port int, root, home string) string
	sleep                       func(context.Context, time.Duration) error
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
	// bootRecoveryStatus reads the autoheal API's boot-recovery projection
	// for `setup status`; nil means the live fetch.
	bootRecoveryStatus func(context.Context) (BootRecoveryStatus, error)
}

type setupService struct {
	deps setupDeps
}

func runOnboardingCLICommand(ctx context.Context, executable, root string, stdin io.Reader, stdout, stderr io.Writer) error {
	return shell.CommandWithDefaults(shell.Spec{Context: ctx, Name: executable, Args: onboardinghandoff.TerminalCommand, Dir: root, Stdin: stdin, Stdout: stdout, Stderr: stderr}).Run()
}

func defaultSetupDeps(repoRoots ...string) setupDeps {
	repoRoot := ""
	if len(repoRoots) > 0 {
		repoRoot = repoRoots[0]
	}
	return setupDeps{
		currentHost:        vrooliruntime.Current,
		loadProject:        project.LoadProject,
		markComplete:       projectstate.MarkBootstrapComplete,
		syncResourceSchema: syncResourceSchemaArtifacts,
		newCLIInstallManager: func(root, home string) (cliInstallManager, error) {
			return cliinstall.NewManager(root, home)
		},
		recordProjectInstall:    cliinstall.RecordProjectSetup,
		resolveHostRequirements: hostreq.Resolve,
		inspectRequirements:     vrooliruntime.InspectRequirements,
		ensureRequirements:      vrooliruntime.EnsureRequirements,
		ensureBootstrapTools:    ensureBootstrapHostTools,
		checkAccountTools:       checkAccountTools,
		elevationFacts:          hostreqkit.ElevationFactsFn,
		newPortsManager: func(root, home string) (*ports.Manager, error) {
			return ports.NewManager(root, home)
		},
		startProjectAPI:   startProjectAPI,
		stopProjectAPI:    projectapi.ThisComputer().StopAll,
		askAPI:            askAPI,
		outdatedAPI:       projectapi.ThisComputer().Outdated,
		sleep:             sleepFor,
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
	}
}

func newSetupService(deps setupDeps) *setupService {
	if deps.elevationFacts == nil {
		deps.elevationFacts = hostreqkit.ElevationFactsFn
	}
	if deps.configureCredentialBackend == nil {
		deps.configureCredentialBackend = func(context.Context, io.Writer, io.Writer, string) error { return nil }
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
