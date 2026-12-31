package vroolicli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/cliresolve"
	contractapp "github.com/vrooli/vrooli/internal/app/contract"
	packageapp "github.com/vrooli/vrooli/internal/app/package"
	projectapp "github.com/vrooli/vrooli/internal/app/project"
	scenarioapp "github.com/vrooli/vrooli/internal/app/scenario"
	"github.com/vrooli/vrooli/internal/app/supervision"
	"github.com/vrooli/vrooli/internal/bootstrap"
	"github.com/vrooli/vrooli/internal/buildadmission"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/cli/authcli"
	"github.com/vrooli/vrooli/internal/cli/authhandlers"
	"github.com/vrooli/vrooli/internal/cli/browseraccess"
	"github.com/vrooli/vrooli/internal/cli/capabilityhandlers"
	"github.com/vrooli/vrooli/internal/cli/capacitycli"
	"github.com/vrooli/vrooli/internal/cli/capacityhandlers"
	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/clockhandlers"
	"github.com/vrooli/vrooli/internal/cli/cloudtargethandlers"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/contractcli"
	"github.com/vrooli/vrooli/internal/cli/contracthandlers"
	"github.com/vrooli/vrooli/internal/cli/credentialshandlers"
	"github.com/vrooli/vrooli/internal/cli/hosthandlers"
	"github.com/vrooli/vrooli/internal/cli/hygienehandlers"
	"github.com/vrooli/vrooli/internal/cli/metrics"
	"github.com/vrooli/vrooli/internal/cli/packagecli"
	"github.com/vrooli/vrooli/internal/cli/packagehandlers"
	"github.com/vrooli/vrooli/internal/cli/projectcli"
	"github.com/vrooli/vrooli/internal/cli/recoverycli"
	"github.com/vrooli/vrooli/internal/cli/recoveryhandlers"
	"github.com/vrooli/vrooli/internal/cli/resourcecli"
	"github.com/vrooli/vrooli/internal/cli/resourcehandlers"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cli/runtimehandlers"
	"github.com/vrooli/vrooli/internal/cli/scenariocli"
	"github.com/vrooli/vrooli/internal/cli/scenariohandlers"
	"github.com/vrooli/vrooli/internal/cli/scenarioprimitives"
	"github.com/vrooli/vrooli/internal/cli/supervisioncli"
	"github.com/vrooli/vrooli/internal/cli/topcli"
	"github.com/vrooli/vrooli/internal/cli/tuninghandlers"
	"github.com/vrooli/vrooli/internal/clifreshness"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/cliout"
	configpkg "github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/control"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/maintenance"
	"github.com/vrooli/vrooli/internal/orchestrator"
	"github.com/vrooli/vrooli/internal/project"
	"github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/structureprovider"
	"github.com/vrooli/vrooli/internal/templatevalidation"
	"github.com/vrooli/vrooli/internal/values"
)

type VersionInfo struct {
	CLIVersion      string
	PlatformVersion string
	BuildIdentity   string
	// ContractDigests computes the compiled contracts only when the version
	// protocol requests them. Metrics need only the version strings.
	ContractDigests func() (runtimeHome, persistentState string)
}

type Config struct {
	VersionInfo           VersionInfo
	ResolveSourceRootFn   func() (string, error)
	HomeDirFn             func() (string, error)
	LookPathFn            func(string) (string, error)
	NewLoggerFn           func(rootcli.GlobalOptions, io.Writer) (*slog.Logger, func())
	DebugLogFn            func(*slog.Logger, string, ...any)
	RunProjectBuildFn     func(string, string, io.Writer, io.Writer) error
	RunProjectSetupFn     func(string, string, projectsetup.Options, io.Writer, io.Writer) error
	RunProjectDevelopFn   func(string, string, projectsetup.Options, io.Writer, io.Writer) error
	EnsureScenarioCLIFn   func(string, string, string) error
	EnsureResourceCLIFn   func(string, string, string) error
	RunScenarioSubprocess func(shell.Spec) error
	ScenarioExecutableFn  func() (string, error)
	NewUninstallerFn      func(string, string) (cliinstall.Uninstaller, error)
}

type App struct {
	VersionInfo           VersionInfo
	ResolveSourceRootFn   func() (string, error)
	HomeDirFn             func() (string, error)
	LookPathFn            func(string) (string, error)
	NewLoggerFn           func(rootcli.GlobalOptions, io.Writer) (*slog.Logger, func())
	DebugLogFn            func(*slog.Logger, string, ...any)
	RunProjectBuildFn     func(string, string, io.Writer, io.Writer) error
	RunProjectSetupFn     func(string, string, projectsetup.Options, io.Writer, io.Writer) error
	RunProjectDevelopFn   func(string, string, projectsetup.Options, io.Writer, io.Writer) error
	EnsureScenarioCLIFn   func(string, string, string) error
	EnsureResourceCLIFn   func(string, string, string) error
	RunScenarioSubprocess func(shell.Spec) error
	ScenarioExecutableFn  func() (string, error)
	NewUninstallerFn      func(string, string) (cliinstall.Uninstaller, error)

	registry *rootcli.Registry[*AppContext]

	scenarioCLINamesOnce  sync.Once
	scenarioCLINamesCache []string
}

type AppContext struct {
	Root         string
	Globals      rootcli.GlobalOptions
	Context      context.Context
	Stdin        io.Reader
	Stdout       io.Writer
	Stderr       io.Writer
	Logger       *slog.Logger
	app          *App
	managed      bool
	home         string
	homeErr      error
	homeSeen     bool
	services     *bootstrap.Services
	servicesErr  error
	servicesSeen bool
}

func (ctx *AppContext) SetOperationContext(operationCtx context.Context) {
	ctx.Context = operationCtx
}

func (ctx *AppContext) OperationContext() context.Context {
	if ctx != nil && ctx.Context != nil {
		return ctx.Context
	}
	return context.Background()
}

type versionOutput struct {
	CLIVersion                string `json:"cli_version"`
	PlatformVersion           string `json:"platform_version"`
	Root                      string `json:"root"`
	BuildIdentity             string `json:"build_identity"`
	RuntimeHomeContractSHA256 string `json:"runtime_home_contract_sha256"`
	// PersistentStateContractSHA256 keeps its wire name for older readers. It
	// is the state-format manifest's self-digest, not a digest of the source.
	PersistentStateContractSHA256 string `json:"persistent_state_contract_sha256"`
}

func New(config Config) *App {
	app := &App{
		VersionInfo:           config.VersionInfo,
		ResolveSourceRootFn:   config.ResolveSourceRootFn,
		HomeDirFn:             config.HomeDirFn,
		LookPathFn:            config.LookPathFn,
		NewLoggerFn:           config.NewLoggerFn,
		DebugLogFn:            config.DebugLogFn,
		RunProjectBuildFn:     config.RunProjectBuildFn,
		RunProjectSetupFn:     config.RunProjectSetupFn,
		RunProjectDevelopFn:   config.RunProjectDevelopFn,
		EnsureScenarioCLIFn:   config.EnsureScenarioCLIFn,
		EnsureResourceCLIFn:   config.EnsureResourceCLIFn,
		RunScenarioSubprocess: config.RunScenarioSubprocess,
		ScenarioExecutableFn:  config.ScenarioExecutableFn,
		NewUninstallerFn:      config.NewUninstallerFn,
	}
	if app.HomeDirFn == nil {
		app.HomeDirFn = config.HomeDirFn
	}
	if app.HomeDirFn == nil {
		app.HomeDirFn = configpkg.HomeDir
	}
	if app.LookPathFn == nil {
		app.LookPathFn = exec.LookPath
	}
	if app.RunScenarioSubprocess == nil {
		app.RunScenarioSubprocess = func(spec shell.Spec) error { return shell.CommandWithDefaults(spec).Run() }
	}
	if app.ScenarioExecutableFn == nil {
		app.ScenarioExecutableFn = os.Executable
	}
	app.registry = rootcli.NewRegistry(app.buildTopLevelHandlerMap(), app.buildScenarioHandlerMap())
	return app
}

func (app *App) Registry() *rootcli.Registry[*AppContext] {
	if app.registry == nil {
		app.registry = rootcli.NewRegistry(app.buildTopLevelHandlerMap(), app.buildScenarioHandlerMap())
	}
	return app.registry
}

// RegisteredLeafPaths returns the invocable command vocabulary derived from
// the same specs and binding-name sets that build the live root handlers.
// Constructing the registry is name-only: command services are not dialed.
func RegisteredLeafPaths() ([]string, error) {
	app := New(Config{})
	var paths []string
	appendSpecs := func(prefix string, names []string) {
		for _, name := range names {
			paths = append(paths, strings.TrimSpace(prefix+" "+name))
		}
	}
	paths = append(paths, "agent launch", "agent list", "agent reap", "agent authorize", "agent authorization", "agent identity-binding", "agent revoke-authorization", "node join", "node status", "hygiene", "lifecycle protect")
	paths = append(paths, "agent recover", "agent recover list", "agent recover reconcile", "agent recover investigate")
	paths = append(paths, "mcp inventory", "mcp status", "mcp list", "mcp update-check", "mcp probe", "mcp show", "mcp enable", "mcp disable", "mcp add", "mcp remove")
	paths = append(paths, "resource mcp inventory", "resource mcp status", "resource mcp list", "resource mcp update-check", "resource mcp probe", "resource mcp show", "resource mcp enable", "resource mcp disable", "resource mcp add", "resource mcp remove")
	paths = append(paths,
		"cleanup orphans", "cleanup locks", "cleanup template-validation",
		"orphans list", "orphans kill", "locks list", "locks clean",
		"release-authority init", "release-authority status", "release-authority add-evidence",
		"release-authority sign", "release-authority sign-checksums", "release-authority sign-component", "release-authority sign-app-list", "release-authority regenerate",
	)
	for _, spec := range topcli.CommandSpecs() {
		if spec.Group == "Lifecycle Commands" {
			paths = append(paths, spec.Name)
		}
	}
	for _, spec := range scenariocli.CommandSpecs() {
		paths = append(paths, "scenario "+spec.Name)
	}
	appendSpecs("package", commandSpecNames(packagecli.CommandSpecs()))
	appendSpecs("auth", commandSpecNames(authcli.CommandSpecs()))
	appendSpecs("recovery", commandSpecNames(recoverycli.CommandSpecs()))
	appendSpecs("capacity", commandSpecNames(capacitycli.CommandSpecs()))
	appendSpecs("contract", commandSpecNames(contractcli.CommandSpecs()))
	appendSpecs("contract resolve", commandSpecNames(contractcli.ResolveCommandSpecs()))
	appendSpecs("resource", commandSpecNames(resourcecli.CommandSpecs()))
	appendSpecs("resource blueprint", commandSpecNames(resourcecli.BlueprintCommandSpecs()))
	appendSpecs("resource archive", commandSpecNames(resourcecli.ArchiveCommandSpecs()))
	appendSpecs("resource schema", commandSpecNames(resourcecli.SchemaCommandSpecs()))
	appendSpecs("resource acquisition", commandSpecNames(resourcecli.AcquisitionCommandSpecs()))
	appendSpecs("resource acceleration", commandSpecNames(resourcecli.AccelerationCommandSpecs()))
	paths = append(paths, credentialshandlers.RegisteredCommandPaths()...)
	paths = append(paths, "host-watchdog")
	paths = append(paths, clockhandlers.RegisteredCommandPaths()...)
	paths = append(paths, tuninghandlers.RegisteredCommandPaths()...)
	paths = append(paths, hosthandlers.RegisteredCommandPaths()...)
	paths = append(paths, runtimehandlers.RegisteredCommandPaths()...)
	paths = append(paths, capabilityhandlers.RegisteredCommandPaths()...)
	paths = append(paths, cloudtargethandlers.RegisteredCommandPaths()...)
	return rootcli.WalkCommandTree(app.Registry(), paths)
}

func commandSpecNames[ID any](specs []commandtree.Spec[ID]) []string {
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		names = append(names, spec.Name)
	}
	return names
}

func (app *App) Runner() *rootcli.Runner[*AppContext] {
	return app.runner(false)
}

func (app *App) runner(managed bool) *rootcli.Runner[*AppContext] {
	var recorder *metrics.Recorder
	if !managed {
		recorder = app.newMetricsRecorder()
	}
	return rootcli.NewRunner(rootcli.RunnerConfig[*AppContext]{
		Registry:     app.Registry(),
		NewLogger:    app.NewLoggerFn,
		ResolveRoot:  app.resolveRoot,
		PrimeRootEnv: primeRootEnv,
		NewContext: func(globals rootcli.GlobalOptions, stdout, stderr io.Writer, logger *slog.Logger) *AppContext {
			return &AppContext{
				Globals: globals,
				Stdin:   os.Stdin,
				Stdout:  stdout,
				Stderr:  stderr,
				Logger:  logger,
				app:     app,
				managed: managed,
			}
		},
		SetRoot: func(ctx *AppContext, root string) {
			ctx.Root = root
		},
		ShowMainHelp: func(ctx *AppContext) {
			if managed {
				_, _ = fmt.Fprint(ctx.Stdout, managedHelp)
				return
			}
			topcli.RenderMainHelp(ctx.Stdout, topcli.CommandSpecs(), rootcli.RetiredFlagsHelpNote())
		},
		ShowVersion: func(ctx *AppContext) error {
			return WriteVersion(ctx.Stdout, ctx.Root, ctx.Globals, app.VersionInfo)
		},
		BeforeDispatch: func(_ *AppContext, parsed rootcli.ParsedArgs) error {
			if managed {
				if err := managedCommand(parsed); err != nil {
					return err
				}
			}
			return enforceAgentCommandPolicy(parsed.Command, parsed.Args)
		},
		DebugLog:          app.DebugLogFn,
		MetricsRecorder:   recorder,
		CLIVersion:        app.VersionInfo.CLIVersion,
		PlatformVersion:   app.VersionInfo.PlatformVersion,
		ScenarioCLILister: app.installedScenarioCLINames,
	})
}

// installedScenarioCLINames is consulted on the unknown-command path to
// detect invocations like `vrooli prompt-manager ...` so we can suggest
// running the scenario CLI directly. Result is cached for the process
// lifetime; failures are swallowed (returning nil falls through to the
// existing unknown-command rendering).
func (app *App) installedScenarioCLINames() []string {
	app.scenarioCLINamesOnce.Do(func() {
		if app.HomeDirFn == nil {
			return
		}
		home, err := app.HomeDirFn()
		if err != nil || strings.TrimSpace(home) == "" {
			return
		}
		manager, err := cliinstall.NewManager("", home)
		if err != nil {
			return
		}
		names, err := manager.InstalledScenarioCLINames()
		if err != nil {
			return
		}
		app.scenarioCLINamesCache = names
	})
	return app.scenarioCLINamesCache
}

func (app *App) newMetricsRecorder() *metrics.Recorder {
	home, err := app.HomeDirFn()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil
	}
	return metrics.New(home, nil)
}

func (app *App) Run(args []string, stdout, stderr io.Writer) int {
	return app.Runner().Run(args, stdout, stderr)
}

func (app *App) NewCommandContext(root string, globals rootcli.GlobalOptions, stdout, stderr io.Writer) *AppContext {
	return &AppContext{
		Root:    root,
		Globals: globals,
		Stdout:  stdout,
		Stderr:  stderr,
		app:     app,
	}
}

func WriteVersion(w io.Writer, root string, globals rootcli.GlobalOptions, info VersionInfo) error {
	format, err := cliout.ParseFormat("", globals.JSON)
	if err != nil {
		return err
	}
	return cliout.RenderJSONOr(w, format,
		func(w io.Writer) error {
			out := versionOutput{CLIVersion: info.CLIVersion, PlatformVersion: info.PlatformVersion, Root: root, BuildIdentity: info.BuildIdentity}
			if info.ContractDigests != nil {
				out.RuntimeHomeContractSHA256, out.PersistentStateContractSHA256 = info.ContractDigests()
			}
			return cliout.WriteProtoJSON(w, cliVersionMessage(out))
		},
		func(w io.Writer) error {
			_, _ = fmt.Fprintf(w, "Vrooli CLI v%s\n", info.CLIVersion)
			_, _ = fmt.Fprintf(w, "Vrooli Platform v%s\n", info.PlatformVersion)
			_, _ = fmt.Fprintf(w, "Root: %s\n", root)
			return nil
		})
}

func (app *App) resolveRoot() (string, error) {
	root, err := app.ResolveSourceRootFn()
	if err != nil {
		return "", fmt.Errorf("resolve Vrooli root: %w", err)
	}
	return filepath.Clean(root), nil
}

func (ctx *AppContext) HomeDir() (string, error) {
	if ctx.homeSeen {
		return ctx.home, ctx.homeErr
	}
	ctx.homeSeen = true
	ctx.home, ctx.homeErr = ctx.app.HomeDirFn()
	return ctx.home, ctx.homeErr
}

func (ctx *AppContext) Services() (*bootstrap.Services, error) {
	if ctx.servicesSeen {
		return ctx.services, ctx.servicesErr
	}
	ctx.servicesSeen = true
	home, err := ctx.HomeDir()
	if err != nil {
		ctx.servicesErr = err
		return nil, err
	}
	stdout := ctx.Stdout
	if ctx.Globals.JSON {
		stdout = ctx.Stderr
	}
	ctx.services = bootstrap.New(ctx.Root, home, stdout, ctx.Stderr, ctx.Logger)
	return ctx.services, nil
}

func (app *App) CommandEnv(root string, globals rootcli.GlobalOptions) []string {
	env := os.Environ()
	env = values.SetEnv(env, buildinfo.SourceRootFallbackEnvVar, root)
	if strings.TrimSpace(os.Getenv(buildinfo.SourceRootEnvVar)) == "" {
		env = values.SetEnv(env, buildinfo.SourceRootEnvVar, root)
	}
	if globals.NoColor {
		env = values.SetEnv(env, "NO_COLOR", "1")
	}
	return env
}

func (app *App) newScenarioLifecycleRunner(ctx *AppContext) (*lifecycle.Runner, error) {
	services, err := ctx.Services()
	if err != nil {
		return nil, err
	}
	runner, err := services.LifecycleRunner()
	if err != nil {
		return nil, err
	}
	return runner.WithVerbosity(verbosityFromGlobals(ctx.Globals)), nil
}

// verbosityFromGlobals translates CLI globals into the lifecycle package's
// own Verbosity enum. The two types are intentionally not the same — the
// lifecycle package does not import rootcli — so we map them here at the
// seam between the CLI shell and the scenario runner.
func verbosityFromGlobals(g rootcli.GlobalOptions) lifecycle.Verbosity {
	switch g.Output() {
	case rootcli.VerbosityQuiet:
		return lifecycle.VerbosityQuiet
	case rootcli.VerbosityVerbose:
		return lifecycle.VerbosityVerbose
	default:
		return lifecycle.VerbosityNormal
	}
}

func (app *App) newScenarioService(ctx *AppContext) (*orchestrator.Service, error) {
	services, err := ctx.Services()
	if err != nil {
		return nil, err
	}
	return services.Orchestrator(), nil
}

func (app *App) NewScenarioService(ctx *AppContext) (*orchestrator.Service, error) {
	return app.newScenarioService(ctx)
}

func (app *App) newResourceController(ctx *AppContext) (*resources.Controller, error) {
	services, err := ctx.Services()
	if err != nil {
		return nil, err
	}
	return services.Resources(), nil
}

func (app *App) newProjectController(ctx *AppContext) (*project.Controller, error) {
	services, err := ctx.Services()
	if err != nil {
		return nil, err
	}
	return services.Project(), nil
}

func (app *App) newMaintenanceController(ctx *AppContext) (*maintenance.Controller, error) {
	services, err := ctx.Services()
	if err != nil {
		return nil, err
	}
	return services.Maintenance(), nil
}

func (app *App) newProjectCommandService(ctx *AppContext) (projectapp.Service, error) {
	projectController, err := app.newProjectController(ctx)
	if err != nil {
		return projectapp.Service{}, err
	}
	maintenanceController, err := app.newMaintenanceController(ctx)
	if err != nil {
		return projectapp.Service{}, err
	}
	return projectapp.Service{
		Project:     projectController,
		Maintenance: maintenanceController,
	}, nil
}

func (app *App) runTopLevelSetup(ctx *AppContext, opts projectsetup.Options) error {
	home, err := ctx.HomeDir()
	if err != nil {
		return err
	}
	if ctx.Globals.Verbose {
		opts.Verbose = true
	}
	opts.Context = ctx.OperationContext()
	opts.JSON = ctx.Globals.JSON
	return app.RunProjectSetupFn(ctx.Root, home, opts, ctx.Stdout, ctx.Stderr)
}

func (app *App) runTopLevelBuild(ctx *AppContext) error {
	home, err := ctx.HomeDir()
	if err != nil {
		return err
	}
	return app.RunProjectBuildFn(ctx.Root, home, ctx.Stdout, ctx.Stderr)
}

func (app *App) runTopLevelDevelop(ctx *AppContext, opts projectsetup.Options) error {
	home, err := ctx.HomeDir()
	if err != nil {
		return err
	}
	if ctx.Globals.Verbose {
		opts.Verbose = true
	}
	opts.Context = ctx.OperationContext()
	return app.RunProjectDevelopFn(ctx.Root, home, opts, ctx.Stdout, ctx.Stderr)
}

func (app *App) ensureScenarioCLI(ctx *AppContext, name string) error {
	if strings.TrimSpace(name) == "" {
		return nil
	}
	// The scenario CLI and its source tree are variant-independent: they live at
	// scenarios/<scenario> regardless of which instance (live or a shadow) is
	// being started. Resolve by the bare scenario name so `--instance shadow`
	// (name "scenario@shadow") does not look for scenarios/scenario@shadow.
	if key, parseErr := scenarioruntime.ParseInstanceKey(name, ""); parseErr == nil {
		name = key.Scenario
	}
	home, err := ctx.HomeDir()
	if err != nil {
		return err
	}
	manager, err := cliinstall.NewManager(ctx.Root, home)
	if err != nil {
		return err
	}
	preStatus, _ := manager.InspectScenarioCLIInstallLocation(name, app.LookPathFn)
	ensure := app.EnsureScenarioCLIFn
	if ensure == nil {
		ensure = func(_, _, name string) error { return manager.EnsureScenarioCLI(name) }
	}
	err = ensure(ctx.Root, home, name)
	// There is no older command either, and the app does not need one to run.
	// Every start looks again.
	if refused := (*buildadmission.RefusedError)(nil); errors.As(err, &refused) {
		_, _ = fmt.Fprintf(ctx.Stderr, "%s has no terminal command yet, a later start makes it. %s\n", name, refused)
		return nil
	}
	if err != nil {
		return err
	}
	postStatus, inspectErr := manager.InspectScenarioCLIInstallLocation(name, app.LookPathFn)
	if inspectErr == nil {
		if warning := formatScenarioCLIInstallWarning(preStatus, postStatus); warning != "" {
			_, _ = fmt.Fprint(ctx.Stderr, warning)
		}
	}
	return nil
}

func (app *App) ensureResourceCLI(ctx *AppContext, name string) error {
	if strings.TrimSpace(name) == "" {
		return nil
	}
	home, err := ctx.HomeDir()
	if err != nil {
		return err
	}
	if app.EnsureResourceCLIFn != nil {
		return app.EnsureResourceCLIFn(ctx.Root, home, name)
	}
	manager, err := cliinstall.NewManager(ctx.Root, home)
	if err != nil {
		return err
	}
	return manager.EnsureResourceCLI(name)
}

func (app *App) locateTestGenieCLI(root, home string) (string, error) {
	return app.resolveScenarioCLIExecutable(root, home, "test-genie")
}

func (app *App) LocateTestGenieCLI(root, home string) (string, error) {
	return app.locateTestGenieCLI(root, home)
}

func (app *App) locateScenarioCompletenessCLI(root, home string) (string, error) {
	return app.resolveScenarioCLIExecutable(root, home, "scenario-completeness-scoring")
}

func (app *App) resolveScenarioCLIExecutable(root, home, name string) (string, error) {
	manager, err := cliinstall.NewManager(root, home)
	if err != nil {
		return "", err
	}
	item, err := manager.DiscoverScenarioCLI(name)
	if err != nil {
		return "", err
	}
	if app.EnsureScenarioCLIFn != nil {
		if err := app.EnsureScenarioCLIFn(root, home, name); err != nil {
			return "", err
		}
	} else if err := manager.EnsureScenarioCLI(name); err != nil {
		return "", err
	}
	return cliresolve.New(home).Executable(item.BinaryName)
}

func (app *App) openScenarioURL(url string) error {
	return shell.OpenURL(app.LookPathFn, app.RunScenarioSubprocess, url)
}

func (app *App) OpenScenarioURL(url string) error {
	return app.openScenarioURL(url)
}

func (app *App) launchDetachedScenario(root string, globals rootcli.GlobalOptions, args ...string) error {
	executable, err := app.ScenarioExecutableFn()
	if err != nil {
		return err
	}
	commandArgs := append([]string{"scenario"}, args...)
	return shell.LaunchDetachedScenario(executable, root, rootcli.PassthroughFlags(globals, commandArgs), app.CommandEnv(root, globals), args...)
}

func (app *App) LaunchDetachedScenario(root string, globals rootcli.GlobalOptions, args ...string) error {
	return app.launchDetachedScenario(root, globals, args...)
}

func commandStdout(ctx *AppContext) io.Writer {
	return ctx.Stdout
}

func formatScenarioCLIInstallWarning(before, after cliinstall.InstallLocationStatus) string {
	command := strings.TrimSpace(after.Command)
	if command == "" {
		command = strings.TrimSpace(before.Command)
	}
	if command == "" {
		return ""
	}

	var lines []string
	switch {
	case before.PathMismatch() && after.CanonicalExists && after.ResolvedCanonical:
		lines = append(lines,
			fmt.Sprintf("[WARN] %s previously resolved to a non-canonical CLI path.", command),
			fmt.Sprintf("  previous: %s", before.ResolvedPath),
			fmt.Sprintf("  canonical: %s", after.CanonicalPath),
			"  The canonical CLI install has been ensured.",
			"  If your current shell continues to invoke the previous path, refresh command lookup:",
			"    hash -r",
			"",
		)
	case after.PathMismatch():
		lines = append(lines,
			fmt.Sprintf("[WARN] %s resolves to a non-canonical CLI path.", command),
			fmt.Sprintf("  resolved: %s", after.ResolvedPath),
			fmt.Sprintf("  canonical: %s", after.CanonicalPath),
			"  The command on your PATH may not match the managed install.",
			"  Recommended fixes:",
			"    hash -r",
			"    ensure ~/.vrooli/bin appears before other install directories on PATH",
			"",
		)
	case after.CanonicalExists && !after.Resolved:
		lines = append(lines,
			fmt.Sprintf("[WARN] %s is installed canonically but is not currently resolvable on PATH.", command),
			fmt.Sprintf("  canonical: %s", after.CanonicalPath),
			"  Add ~/.vrooli/bin to PATH or invoke the canonical binary directly.",
			"",
		)
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func projectOutputFormat(ctx *AppContext) (cliout.Format, error) {
	return cliout.ParseFormat("", ctx.Globals.JSON)
}

func runProjectPhaseFromContext(ctx *AppContext, phase string, args []string) error {
	controller, err := ctx.app.newProjectController(ctx)
	if err != nil {
		return err
	}
	return controller.RunProjectPhase(phase, args)
}

func (app *App) runLifecycleProtectCommand(ctx *AppContext, args []string) error {
	commandArgs, err := projectcli.ParseLifecycleProtectArgs(args)
	if err != nil {
		return err
	}
	if os.Getenv("VROOLI_LIFECYCLE_MANAGED") != "true" {
		return rootcli.ExitCodeError{Code: 1, Message: projectcli.LifecycleProtectErrorMessage()}
	}

	if err := app.RunScenarioSubprocess(shell.Spec{
		Context: ctx.OperationContext(),
		Name:    commandArgs[0],
		Args:    commandArgs[1:],
		Dir:     ".",
		Env:     os.Environ(),
		Stdin:   os.Stdin,
		Stdout:  ctx.Stdout,
		Stderr:  ctx.Stderr,
	}); err != nil {
		var exitErr *exec.ExitError
		if ok := errorAs(err, &exitErr); ok {
			return rootcli.ExitCodeError{Code: exitErr.ExitCode(), Silent_: true}
		}
		return err
	}
	return nil
}

func topLevelHandlerDefinitions() map[topcli.CommandID]rootcli.Handler[*AppContext] {
	return map[topcli.CommandID]rootcli.Handler[*AppContext]{
		topcli.CommandSetup: projectcli.SetupHandler(commandStdout, func(ctx *AppContext, opts projectsetup.Options) error { return ctx.app.runTopLevelSetup(ctx, opts) }),
		topcli.CommandDevelop: projectcli.DevelopHandler(commandStdout, func(ctx *AppContext, opts projectsetup.Options) error {
			return ctx.app.runTopLevelDevelop(ctx, opts)
		}),
		topcli.CommandBuild: projectcli.BuildHandler(commandStdout, func(ctx *AppContext) error { return ctx.app.runTopLevelBuild(ctx) }),
		topcli.CommandClean: projectcli.ProjectPhaseHandler(commandStdout, "clean", func(ctx *AppContext, args []string) error { return runProjectPhaseFromContext(ctx, "clean", args) }),
		topcli.CommandStatus: projectcli.StatusHandler(commandStdout, projectOutputFormat, func(ctx *AppContext, req projectcli.StatusRequest) (project.StatusReport, error) {
			command, err := ctx.app.newProjectCommandService(ctx)
			if err != nil {
				return project.StatusReport{}, err
			}
			if clifreshness.GivenApart(ctx.Root) {
				_, _ = fmt.Fprintf(ctx.Stderr, "This vrooli and the files in %s are of two versions. Send both again from the computer that manages this one.\n", ctx.Root)
			}
			return command.Status(req)
		}),
		topcli.CommandStop: projectcli.StopHandler(commandStdout, projectOutputFormat, func(ctx *AppContext, req projectcli.StopRequest) (control.StopReport, error) {
			if err := enforceAgentCommandPolicy("stop", req.Targets); err != nil {
				return control.StopReport{}, err
			}
			command, err := ctx.app.newProjectCommandService(ctx)
			if err != nil {
				return control.StopReport{}, err
			}
			return command.Stop(req)
		}),
		topcli.CommandBackup: projectcli.ProjectPhaseHandler(commandStdout, "backup", func(ctx *AppContext, args []string) error { return runProjectPhaseFromContext(ctx, "backup", args) }),
		topcli.CommandRestore: projectcli.ProjectPhaseHandler(commandStdout, "restore", func(ctx *AppContext, args []string) error {
			return runProjectPhaseFromContext(ctx, "restore", args)
		}),
		topcli.CommandScenario: func(ctx *AppContext, args []string) error {
			return scenariohandlers.RootHandler(commandStdout, func(ctx *AppContext) io.Writer { return ctx.Stderr }, func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals }, ctx.app.Registry().ScenarioHandler, ctx.app.Registry().SuggestScenario)(ctx, args)
		},
		topcli.CommandUX: func(ctx *AppContext, args []string) error {
			return ctx.app.runUXCommand(ctx, args)
		},
		topcli.CommandPackage: topLevelPackageHandler(),
		topcli.CommandResource: resourcehandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
			Stdout:           commandStdout,
			Stderr:           func(ctx *AppContext) io.Writer { return ctx.Stderr },
			Stdin:            func(ctx *AppContext) io.Reader { return ctx.Stdin },
			Globals:          func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals },
			OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
			OutputFormat:     projectOutputFormat,
			EnsureCLI: func(ctx *AppContext, name string) error {
				return ctx.app.ensureResourceCLI(ctx, name)
			},
			ResourceController: func(ctx *AppContext) (*resources.Controller, error) {
				return ctx.app.newResourceController(ctx)
			},
		}),
		topcli.CommandRuntime: runtimehandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
			Root:             func(ctx *AppContext) string { return ctx.Root },
			Globals:          func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals },
			OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
			Stdin:            func(ctx *AppContext) io.Reader { return ctx.Stdin },
			Stdout:           commandStdout,
			Stderr:           func(ctx *AppContext) io.Writer { return ctx.Stderr },
			HomeDir:          func(ctx *AppContext) (string, error) { return ctx.HomeDir() },
			ResolveRoot:      func(ctx *AppContext) (string, error) { return ctx.app.resolveRoot() },
			Version:          func(ctx *AppContext) string { return ctx.app.VersionInfo.CLIVersion },
		}),
		topcli.CommandDoctor: projectcli.DoctorHandler(commandStdout, projectOutputFormat, func(ctx *AppContext, req projectcli.DoctorRequest) (project.DoctorReport, error) {
			command, err := ctx.app.newProjectCommandService(ctx)
			if err != nil {
				return project.DoctorReport{}, err
			}
			return command.DoctorWithOptions(project.DoctorOptions{RepairFilePermissions: req.RepairFilePermissions})
		}),
		topcli.CommandOrphans: projectcli.OrphansHandler(commandStdout, projectOutputFormat, func(ctx *AppContext, req projectcli.OrphansRequest) (projectcli.OrphansResponse, error) {
			policyArgs := []string{"orphans"}
			if req.Kill {
				policyArgs = append(policyArgs, "kill")
			}
			if req.DryRun {
				policyArgs = append(policyArgs, "--dry-run")
			}
			if err := enforceAgentCommandPolicy(policyArgs[0], policyArgs[1:]); err != nil {
				return projectcli.OrphansResponse{}, err
			}
			command, err := ctx.app.newProjectCommandService(ctx)
			if err != nil {
				return projectcli.OrphansResponse{}, err
			}
			resp, err := command.Orphans(req)
			if err != nil {
				return projectcli.OrphansResponse{}, err
			}
			return resp, nil
		}),
		topcli.CommandLocks: projectcli.LocksHandler(commandStdout, projectOutputFormat, func(ctx *AppContext, req projectcli.LocksRequest) (projectcli.LocksResponse, error) {
			policyArgs := []string{"locks"}
			if req.Clean {
				policyArgs = append(policyArgs, "clean")
			}
			if err := enforceAgentCommandPolicy(policyArgs[0], policyArgs[1:]); err != nil {
				return projectcli.LocksResponse{}, err
			}
			command, err := ctx.app.newProjectCommandService(ctx)
			if err != nil {
				return projectcli.LocksResponse{}, err
			}
			resp, err := command.Locks(req)
			if err != nil {
				return projectcli.LocksResponse{}, err
			}
			return resp, nil
		}),
		topcli.CommandDiagnosePort: projectcli.DiagnosePortHandler(commandStdout, projectOutputFormat, func(ctx *AppContext, req projectcli.DiagnosePortRequest) (maintenance.PortDiagnostic, error) {
			command, err := ctx.app.newProjectCommandService(ctx)
			if err != nil {
				return maintenance.PortDiagnostic{}, err
			}
			return command.DiagnosePort(req)
		}),
		topcli.CommandContract: contracthandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
			Stdout:           commandStdout,
			OutputFormat:     projectOutputFormat,
			OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
			Service: func(ctx *AppContext) contractapp.Service {
				return contractapp.NewDefaultService()
			},
			Validate: func(ctx *AppContext) (contractapp.ValidationOutput, error) {
				root, err := contractapp.ResolveRoot()
				if err != nil {
					return contractapp.ValidationOutput{}, err
				}
				return structureprovider.NewDefault().Validate(ctx.OperationContext(), root)
			},
		}),
		topcli.CommandHygiene: hygienehandlers.Handler(rootcli.HandlerDeps[*AppContext]{
			Stdout:           commandStdout,
			Root:             func(ctx *AppContext) string { return ctx.Root },
			OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
			HomeDir:          func(ctx *AppContext) (string, error) { return ctx.HomeDir() },
			OutputFormat:     projectOutputFormat,
		}),
		topcli.CommandAuth: authhandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
			Stdout:       commandStdout,
			OutputFormat: projectOutputFormat,
		}),
		topcli.CommandRecovery: recoveryhandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
			Stdout:           commandStdout,
			Root:             func(ctx *AppContext) string { return ctx.Root },
			OutputFormat:     projectOutputFormat,
			OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
			HomeDir:          func(ctx *AppContext) (string, error) { return ctx.HomeDir() },
			// `recovery clean` moves an instance off an engagement's serving
			// tree (restart from the working tree) before deleting it.
			ScenarioOperations: func(ctx *AppContext) (scenarioapp.ScenarioOperations, error) {
				return ctx.app.newScenarioService(ctx)
			},
			LifecycleRunner: func(ctx *AppContext) (scenarioapp.PhaseRunner, error) {
				return ctx.app.newScenarioLifecycleRunner(ctx)
			},
		}),
		topcli.CommandHost: hosthandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{Root: func(ctx *AppContext) string { return ctx.Root }, Globals: func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals }, OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() }, Stdout: commandStdout, Stderr: func(ctx *AppContext) io.Writer { return ctx.Stderr }}),
		topcli.CommandHostWatchdog: func(ctx *AppContext, args []string) error {
			return runHostWatchdog(ctx.OperationContext(), hostWatchdogCommandContext{Stdout: ctx.Stdout, Stderr: ctx.Stderr, JSON: ctx.Globals.JSON}, args)
		},
		topcli.CommandWorkload: hosthandlers.WorkloadHandler(rootcli.HandlerDeps[*AppContext]{Root: func(ctx *AppContext) string { return ctx.Root }, Globals: func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals }, OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() }, Stdout: commandStdout, Stderr: func(ctx *AppContext) io.Writer { return ctx.Stderr }}),
		topcli.CommandAgent:    func(ctx *AppContext, args []string) error { return ctx.app.runAgentCommand(ctx, args) },
		topcli.CommandNode:     func(ctx *AppContext, args []string) error { return ctx.app.runNodeCommand(ctx, args) },
		topcli.CommandMCP:      func(ctx *AppContext, args []string) error { return ctx.app.runMCPCommand(ctx, args) },
		topcli.CommandBrowser: func(ctx *AppContext, args []string) error {
			return browseraccess.Handler(browseraccess.Config{Stdin: ctx.Stdin, Stdout: ctx.Stdout, Stderr: ctx.Stderr})(ctx.OperationContext(), args)
		},
		topcli.CommandCapacity: capacityhandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
			Stdout:           commandStdout,
			OutputFormat:     projectOutputFormat,
			OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
			Stdin:            func(ctx *AppContext) io.Reader { return ctx.Stdin },
			Stderr:           func(ctx *AppContext) io.Writer { return ctx.Stderr },
		}),
		topcli.CommandCapability: capabilityhandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
			Root:             func(ctx *AppContext) string { return ctx.Root },
			Globals:          func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals },
			OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
			Stdin:            func(ctx *AppContext) io.Reader { return ctx.Stdin },
			Stdout:           commandStdout,
			Stderr:           func(ctx *AppContext) io.Writer { return ctx.Stderr },
		}),
		topcli.CommandJobs: clockhandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
			Root:             func(ctx *AppContext) string { return ctx.Root },
			Globals:          func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals },
			HomeDir:          func(ctx *AppContext) (string, error) { return ctx.HomeDir() },
			OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
			Stdout:           commandStdout,
			Stderr:           func(ctx *AppContext) io.Writer { return ctx.Stderr },
		}),
		topcli.CommandTuning: tuninghandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
			Globals: func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals },
			Stdout:  commandStdout,
			Stderr:  func(ctx *AppContext) io.Writer { return ctx.Stderr },
		}),
		topcli.CommandCredentials: credentialshandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
			Root:             func(ctx *AppContext) string { return ctx.Root },
			Globals:          func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals },
			OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
			Stdin:            func(ctx *AppContext) io.Reader { return ctx.Stdin },
			Stdout:           commandStdout,
			Stderr:           func(ctx *AppContext) io.Writer { return ctx.Stderr },
		}),
		topcli.CommandReleaseAuthority: func(ctx *AppContext, args []string) error { return ctx.app.runReleaseAuthorityCommand(ctx, args) },
		topcli.CommandCloudTarget: cloudtargethandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
			Root:             func(ctx *AppContext) string { return ctx.Root },
			Globals:          func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals },
			OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
			Stdin:            func(ctx *AppContext) io.Reader { return ctx.Stdin },
			Stdout:           commandStdout,
			Stderr:           func(ctx *AppContext) io.Writer { return ctx.Stderr },
		}),
		topcli.CommandBreakGlass: credentialshandlers.BreakGlassHandler(rootcli.HandlerDeps[*AppContext]{
			Root:             func(ctx *AppContext) string { return ctx.Root },
			Globals:          func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals },
			OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
			Stdin:            func(ctx *AppContext) io.Reader { return ctx.Stdin },
			Stdout:           commandStdout,
			Stderr:           func(ctx *AppContext) io.Writer { return ctx.Stderr },
		}),
		topcli.CommandSupervisionSet: func(ctx *AppContext, args []string) error {
			request, err := supervisioncli.ParseRequest(ctx.Globals.JSON, args)
			if err != nil {
				return err
			}
			report, err := (supervision.Service{}).Read(ctx.Root)
			if err != nil {
				return err
			}
			format, err := cliout.ParseFormat("", request.JSON)
			if err != nil {
				return err
			}
			return supervisioncli.Render(commandStdout(ctx), format, supervisioncli.Filter(report, request.Kind))
		},
		topcli.CommandUninstall: func(ctx *AppContext, args []string) error { return ctx.app.runUninstallCommand(ctx, args) },
		topcli.CommandLifecycle: projectcli.LifecycleHandler(commandStdout, func(ctx *AppContext, args []string) error { return ctx.app.runLifecycleProtectCommand(ctx, args) }),
		topcli.CommandManagedServiceExec: func(ctx *AppContext, args []string) error {
			if len(args) != 2 {
				return fmt.Errorf("managed-service-exec requires resource and attempt")
			}
			home, err := ctx.HomeDir()
			if err != nil {
				return err
			}
			return resources.NewController(ctx.Root, home).RunManagedServiceExec(ctx.OperationContext(), args[0], args[1])
		},
		topcli.CommandManagedUpdateExec: func(ctx *AppContext, args []string) error {
			if len(args) != 3 {
				return fmt.Errorf("managed-update-exec requires resource, request and instance")
			}
			home, err := ctx.HomeDir()
			if err != nil {
				return err
			}
			return resources.NewController(ctx.Root, home).RunManagedUpdateExec(ctx.OperationContext(), args[0], args[1], args[2])
		},
		topcli.CommandManagedUpdateCandidate: func(ctx *AppContext, args []string) error {
			if len(args) != 2 {
				return fmt.Errorf("managed-update-candidate requires resource and request")
			}
			home, err := ctx.HomeDir()
			if err != nil {
				return err
			}
			result, err := resources.NewController(ctx.Root, home).AdvanceManagedUpdateCandidate(ctx.OperationContext(), args[0], args[1])
			if err != nil {
				return err
			}
			return cliout.WriteJSON(commandStdout(ctx), result)
		},
		topcli.CommandManagedUpdateRun: func(ctx *AppContext, args []string) error {
			if len(args) != 2 {
				return fmt.Errorf("managed-update-run requires resource and request")
			}
			home, err := ctx.HomeDir()
			if err != nil {
				return err
			}
			result, err := resources.NewController(ctx.Root, home).AdvanceManagedServiceUpdate(ctx.OperationContext(), args[0], args[1], false)
			if err != nil {
				return err
			}
			return cliout.WriteJSON(commandStdout(ctx), result)
		},
		topcli.CommandCLIRefresh: func(ctx *AppContext, args []string) error {
			receipt := len(args) == 4 && args[3] == "receipt-v1"
			if len(args) != 3 && !receipt {
				return fmt.Errorf("cli-refresh requires kind, name, running executable and optionally receipt-v1")
			}
			if lifecycle.InSandbox() {
				response, err := lifecycle.RunCLIRefresh(ctx.OperationContext(), lifecycle.CLIRefreshRequest{
					Kind:              args[0],
					Name:              args[1],
					RunningExecutable: args[2], Receipt: receipt,
				})
				if err != nil {
					return err
				}
				if response.Stdout != "" {
					_, _ = io.WriteString(commandStdout(ctx), response.Stdout)
				}
				if response.Stderr != "" {
					_, _ = io.WriteString(ctx.Stderr, response.Stderr)
				}
				return nil
			}
			home, err := ctx.HomeDir()
			if err != nil {
				return err
			}
			manager, err := cliinstall.NewManager(ctx.Root, home)
			if err != nil {
				return err
			}
			digest, err := manager.RefreshCLIReceipt(ctx.OperationContext(), cliinstall.Kind(args[0]), args[1], args[2])
			if err == nil && receipt {
				_, err = fmt.Fprintln(commandStdout(ctx), digest)
			}
			return err
		},
	}
}

func topLevelPackageHandler() rootcli.Handler[*AppContext] {
	return packagehandlers.RootHandler(rootcli.HandlerDeps[*AppContext]{
		Stdout:           commandStdout,
		Stderr:           func(ctx *AppContext) io.Writer { return ctx.Stderr },
		Root:             func(ctx *AppContext) string { return ctx.Root },
		OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
		HomeDir:          func(ctx *AppContext) (string, error) { return ctx.HomeDir() },
		OutputFormat:     projectOutputFormat,
		PackageScenarioOperations: func(ctx *AppContext) (packageapp.ScenarioRuntime, error) {
			return ctx.app.newScenarioService(ctx)
		},
		PackageLifecycleRunner: func(ctx *AppContext) (packageapp.ScenarioPhaseRunner, error) {
			return ctx.app.newScenarioLifecycleRunner(ctx)
		},
		TestGenieRunner: func(ctx *AppContext, target string, stdout, stderr io.Writer) error {
			home, err := ctx.HomeDir()
			if err != nil {
				return err
			}
			cliPath, err := ctx.app.locateTestGenieCLI(ctx.Root, home)
			if err != nil {
				return err
			}
			return ctx.app.RunScenarioSubprocess(shell.Spec{
				Context: ctx.OperationContext(),
				Name:    cliPath,
				Args:    []string{"--auto-start", "execute", target},
				Dir:     ctx.Root,
				Env:     ctx.app.CommandEnv(ctx.Root, ctx.Globals),
				Stdout:  stdout,
				Stderr:  stderr,
			})
		},
	})
}

func (app *App) buildTopLevelHandlerMap() map[topcli.CommandID]rootcli.Handler[*AppContext] {
	handlers := maps.Clone(topLevelHandlerDefinitions())
	templateValidationCleanupHandler := projectcli.TemplateValidationCleanupHandler(commandStdout, projectOutputFormat, func(ctx *AppContext, req projectcli.TemplateValidationCleanupRequest) (projectcli.TemplateValidationCleanupResponse, error) {
		command, err := ctx.app.newProjectCommandService(ctx)
		if err != nil {
			return projectcli.TemplateValidationCleanupResponse{}, err
		}
		opts, err := projectTemplateValidationCleanupOptions(req)
		if err != nil {
			return projectcli.TemplateValidationCleanupResponse{}, err
		}
		result, err := command.TemplateValidationCleanup(opts)
		if err != nil {
			return projectcli.TemplateValidationCleanupResponse{}, err
		}
		return projectcli.TemplateValidationCleanupResponse{Result: result}, nil
	})
	handlers[topcli.CommandCleanup] = projectcli.CleanupHandler(commandStdout, handlers[topcli.CommandOrphans], handlers[topcli.CommandLocks], templateValidationCleanupHandler)
	return handlers
}

func enforceAgentCommandPolicy(command string, args []string) error {
	argv := append([]string{"vrooli", command}, args...)
	return clipolicy.NewCommandPolicyError(clipolicy.ClassifyAgentCommand(argv, os.Environ()))
}

func projectTemplateValidationCleanupOptions(req projectcli.TemplateValidationCleanupRequest) (templatevalidation.CleanupOptions, error) {
	olderThan := templatevalidation.DefaultCleanupOlderThan
	if strings.TrimSpace(req.OlderThan) != "" {
		parsed, err := time.ParseDuration(req.OlderThan)
		if err != nil {
			return templatevalidation.CleanupOptions{}, fmt.Errorf("invalid --older-than duration %q: %w", req.OlderThan, err)
		}
		olderThan = parsed
	}
	return templatevalidation.CleanupOptions{
		OlderThan:       olderThan,
		IncludeRetained: req.IncludeRetained,
		RunID:           req.RunID,
		DryRun:          req.DryRun,
	}, nil
}

func (app *App) buildScenarioHandlerMap() map[scenariocli.CommandID]rootcli.Handler[*AppContext] {
	handlers := scenariohandlers.BuildHandlers(rootcli.HandlerDeps[*AppContext]{
		Stdout:           commandStdout,
		Stderr:           func(ctx *AppContext) io.Writer { return ctx.Stderr },
		Root:             func(ctx *AppContext) string { return ctx.Root },
		Globals:          func(ctx *AppContext) rootcli.GlobalOptions { return ctx.Globals },
		OperationContext: func(ctx *AppContext) context.Context { return ctx.OperationContext() },
		OutputFormat:     projectOutputFormat,
		HomeDir:          func(ctx *AppContext) (string, error) { return ctx.HomeDir() },
		EnsureCLI: func(ctx *AppContext, name string) error {
			return ctx.app.ensureScenarioCLI(ctx, name)
		},
		ScenarioOperations: func(ctx *AppContext) (scenarioapp.ScenarioOperations, error) {
			return ctx.app.newScenarioService(ctx)
		},
		TimingStore: func(ctx *AppContext) (*scenarioruntime.SQLiteStore, error) {
			home, err := ctx.HomeDir()
			if err != nil {
				return nil, err
			}
			return scenarioruntime.NewSQLiteStore(ctx.OperationContext(), scenarioruntime.Config{HomeDir: home, ReadOnly: true})
		},
		LifecycleRunner: func(ctx *AppContext) (scenarioapp.PhaseRunner, error) {
			return ctx.app.newScenarioLifecycleRunner(ctx)
		},
		EnvValidator: func(ctx *AppContext) (scenarioapp.EnvironmentValidator, error) {
			services, err := ctx.Services()
			if err != nil {
				return nil, err
			}
			return services.Resources(), nil
		},
		OpenURL: func(ctx *AppContext, url string) error {
			return ctx.app.openScenarioURL(url)
		},
		LaunchDetached: func(ctx *AppContext, args ...string) error {
			return ctx.app.launchDetachedScenario(ctx.Root, ctx.Globals, args...)
		},
		RunSubprocess: func(ctx *AppContext, spec shell.Spec) error {
			if spec.Context == nil {
				spec.Context = ctx.OperationContext()
			}
			return ctx.app.RunScenarioSubprocess(spec)
		},
		RemoteScenarioCall: func(ctx *AppContext, node, scenario, command string, args []string, jsonOutput bool) ([]byte, error) {
			return ctx.app.remoteScenarioCall(ctx, node, scenario, command, args, jsonOutput)
		},
		LocateTestGenieCLI: func(ctx *AppContext) (string, error) {
			home, err := ctx.HomeDir()
			if err != nil {
				return "", err
			}
			return ctx.app.locateTestGenieCLI(ctx.Root, home)
		},
		LocateBusinessHealthCLI: func(ctx *AppContext) (string, error) {
			home, err := ctx.HomeDir()
			if err != nil {
				return "", err
			}
			return ctx.app.resolveScenarioCLIExecutable(ctx.Root, home, "business-health")
		},
		LocateCompleteCLI: func(ctx *AppContext) (string, error) {
			home, err := ctx.HomeDir()
			if err != nil {
				return "", err
			}
			return ctx.app.locateScenarioCompletenessCLI(ctx.Root, home)
		},
		CommandEnv: func(ctx *AppContext) []string {
			return ctx.app.CommandEnv(ctx.Root, ctx.Globals)
		},
	})
	handlers[scenariocli.CommandList] = func(ctx *AppContext, args []string) error {
		return scenarioprimitives.Run(ctx.Root, append([]string{"list"}, args...), ctx.Globals.JSON, ctx.Stdout, ctx.Stderr)
	}
	return handlers
}

func primeRootEnv(root string) {
	_ = os.Setenv(buildinfo.SourceRootFallbackEnvVar, root)
	if strings.TrimSpace(os.Getenv(buildinfo.SourceRootEnvVar)) == "" {
		_ = os.Setenv(buildinfo.SourceRootEnvVar, root)
	}
}

func errorAs(err error, target any) bool { return errors.As(err, target) }
