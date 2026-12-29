package runtimeapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	emergencywatchdog "github.com/vrooli/vrooli/internal/safeguards/emergency-watchdog"
	runtimesupervisorsafeguard "github.com/vrooli/vrooli/internal/safeguards/runtime-supervisor"

	platform "github.com/vrooli/platform-go"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/lightingruntime"
	"github.com/vrooli/vrooli/internal/managedhost"
	"github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/internal/runtimesupervisor"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/setup"
)

type SupervisorRunOptions struct{ Takeover bool }

type SupervisorStatusOptions struct{ JSON bool }

type SupervisorServiceOptions struct {
	User bool
	JSON bool
}

// RunSupervisor starts the runtime supervisor with typed options.
func (app *Service) RunSupervisor(operationCtx context.Context, home string, opts SupervisorRunOptions) error {
	if operationCtx == nil {
		return fmt.Errorf("runtime operation context is nil")
	}

	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if err := requireNativeLightingOperator(); err != nil {
			return err
		}
		if err := resources.NewController("", home).ValidateOpenRGBNativeResourceStorage(operationCtx); err != nil {
			return err
		}
	}

	cfg := runtimesupervisor.EnvConfig()
	cfg.HomeDir = home
	// Capacity maintenance needs the source root for owner-declared resource
	// claim specs. Root resolution is best-effort here: an unavailable source
	// tree must not prevent the supervisor from maintaining its fleet leases.
	if root, err := app.resolveRoot(); err == nil {
		cfg.RootDir = root
	}
	cfg.Version = app.Version
	cfg.BuildIdentity = buildinfo.Fingerprint
	cfg.Takeover = opts.Takeover
	var updates *resources.Controller
	cfg.ManagedUpdateReconcile = func(ctx context.Context) error {
		watchdogErr := emergencywatchdog.ReconcileBinaryPublication(ctx, home)
		root, err := app.resolveRoot()
		if err != nil {
			return errors.Join(watchdogErr, fmt.Errorf("resolve managed update source root: %w", err))
		}
		if updates == nil || updates.Root != root {
			updates = resources.NewController(root, home)
		}
		return errors.Join(watchdogErr, updates.ResumeManagedServiceUpdates(ctx))
	}
	cfg.LightingReconcile = func(ctx context.Context) error {
		inert, err := lightingruntime.NewController(home, lightingruntime.Owners{})
		if err != nil {
			return err
		}
		intent, err := inert.Current()
		if err != nil {
			return err
		}
		if intent.Phase == lightingruntime.Disabled {
			return nil
		}
		root, err := app.resolveRoot()
		if err != nil {
			return err
		}
		actions, err := app.NewNativeLightingActions(root, home, EnsureNativeLightingScenario)
		if err != nil {
			return err
		}
		return actions.Control.controller.Reconcile(ctx)
	}
	if app.Lighting != nil {
		owners := *app.Lighting
		var lighting *lightingruntime.Controller
		cfg.LightingReconcile = func(ctx context.Context) error {
			if lighting == nil {
				controller, err := lightingruntime.NewController(home, owners)
				if err != nil {
					return fmt.Errorf("configure headless lighting: %w", err)
				}
				lighting = controller
			}
			return lighting.Reconcile(ctx)
		}
	}

	// The host's deferred-work queue: heavy commands submitted with `vrooli
	// capacity defer` start here when the capacity model's start rule allows.
	cfg.LongWorkers = append(cfg.LongWorkers, runtimesupervisor.LongWorker{Name: "deferred work", Run: func(ctx context.Context) error {
		_, err := capacityapp.RunDeferredQueue(ctx, capacityapp.DeferredQueueOptions{HomeDir: home})
		return err
	}}, runtimesupervisor.LongWorker{Name: "engine states", Run: func(ctx context.Context) error {
		return app.keepEngineStates(ctx, cfg, home)
	}})
	house := func(name string, run func(ctx context.Context, door *controlplane.Door) error) {
		cfg.LongWorkers = append(cfg.LongWorkers, runtimesupervisor.LongWorker{Name: name, Run: func(ctx context.Context) error {
			root, err := app.resolveRoot()
			if err != nil {
				return err
			}
			return run(ctx, controlplane.Open(root, home))
		}})
	}
	cfg.LongWorkers = append(cfg.LongWorkers, runtimesupervisor.LongWorker{Name: "vrooli api", Run: func(ctx context.Context) error {
		root, err := app.resolveRoot()
		if err != nil {
			return err
		}
		return setup.KeepProjectAPI(ctx, root, home, workerLog(cfg))
	}})
	house("start after boot", func(ctx context.Context, door *controlplane.Door) error {
		if err := controlplane.NewBoot(door, workerLog(cfg)).Run(ctx); err != nil {
			return err
		}
		<-ctx.Done() // once for each time the computer comes up
		return nil
	})
	house("sleep when unused", func(ctx context.Context, door *controlplane.Door) error {
		return controlplane.NewWatch(door, workerLog(cfg)).Run(ctx)
	})
	house("shared clock", func(ctx context.Context, door *controlplane.Door) error {
		return controlplane.NewClock(door, workerLog(cfg)).Run(ctx)
	})
	cfg.LongWorkers = append(cfg.LongWorkers, runtimesupervisor.LongWorker{Name: "managed host recovery", Run: func(ctx context.Context) error {
		root, err := app.resolveRoot()
		if err != nil {
			workerLog(cfg)("managed host recovery skipped: %v", err)
			<-ctx.Done()
			return nil
		}
		if err := managedhost.ReconcileLocal(ctx, root, home); err != nil {
			workerLog(cfg)("managed host recovery degraded: %v", err)
		}
		<-ctx.Done()
		return nil
	}})

	return runtimesupervisor.Run(operationCtx, cfg)
}

// keepEngineStates looks at every resource on an interval and records what it
// sees, so that nobody else has to ask them all.
func (app *Service) keepEngineStates(ctx context.Context, cfg runtimesupervisor.Config, home string) error {
	root, err := app.resolveRoot()
	if err != nil {
		return err
	}
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home, DBPath: cfg.DBPath})
	if err != nil {
		return err
	}
	defer store.Close()
	return resources.NewController(root, home).NewStatusSweep(store, workerLog(cfg)).Run(ctx)
}

// workerLog writes where the supervisor writes.
func workerLog(cfg runtimesupervisor.Config) func(string, ...any) {
	out := cfg.Stderr
	if out == nil {
		out = os.Stderr
	}
	return func(format string, args ...any) {
		_, _ = fmt.Fprintf(out, "%s runtime-supervisor: %s\n", time.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, args...))
	}
}

// SupervisorStatus returns and renders the current supervisor status.
func (app *Service) SupervisorStatus(operationCtx context.Context, home string, out io.Writer, opts SupervisorStatusOptions) error {
	if operationCtx == nil {
		return fmt.Errorf("runtime operation context is nil")
	}
	jsonOutput := opts.JSON
	cfg := runtimesupervisor.EnvConfig()
	cfg.HomeDir = home
	cfg.Version = app.Version
	cfg.BuildIdentity = buildinfo.Fingerprint
	svc := runtimesupervisor.New(cfg)
	defer svc.Close()
	report, err := svc.Status(operationCtx)
	if err != nil {
		return err
	}
	if jsonOutput {
		return cliout.WriteProtoJSON(out, supervisorStatusMessage(report))
	}
	_, _ = fmt.Fprintf(out, "Runtime supervisor: %s\n", report.Status)
	if report.StatusReason != "" {
		_, _ = fmt.Fprintf(out, "Reason: %s\n", report.StatusReason)
	}
	if report.SupervisorID != "" {
		_, _ = fmt.Fprintf(out, "Supervisor ID: %s\n", report.SupervisorID)
		_, _ = fmt.Fprintf(out, "Host boot/session: %s / %s\n", report.HostBootID, report.HostSessionID)
		_, _ = fmt.Fprintf(out, "Heartbeat: %s -> %s\n", report.LastHeartbeatAt.Format(time.RFC3339), report.HeartbeatDeadlineAt.Format(time.RFC3339))
	}
	_, _ = fmt.Fprintf(out, "Supervised running instances: %d\n", report.SupervisedInstanceCount)
	_, _ = fmt.Fprintf(out, "Unverified running instances: %d\n", report.UnverifiedInstanceCount)
	_, _ = fmt.Fprintf(out, "Renew interval: %s\n", report.EffectiveRenewInterval)
	_, _ = fmt.Fprintf(out, "Lease TTL: %s\n", report.EffectiveLeaseTTL)
	_, _ = fmt.Fprintf(out, "Health interval: %s\n", report.EffectiveHealthInterval)
	_, _ = fmt.Fprintf(out, "Max health concurrency: %d\n", report.EffectiveMaxHealthConcurrency)
	_, _ = fmt.Fprintf(out, "Batch size: %d\n", report.EffectiveBatchSize)
	_, _ = fmt.Fprintf(out, "Recovery quiet period: %s\n", report.EffectiveRecoveryQuietPeriod)
	_, _ = fmt.Fprintf(out, "Recovery cooldown: %s\n", report.EffectiveRecoveryCooldown)
	_, _ = fmt.Fprintf(out, "Recovery concurrency: %d\n", report.EffectiveRecoveryConcurrency)
	if report.Status != scenarioruntime.SupervisorStatusRunning {
		_, _ = io.WriteString(out, "Next steps:\n  vrooli runtime supervisor install --user\n")
		if hint := runtimesupervisor.ServiceStartHint(); hint != "" {
			_, _ = io.WriteString(out, "  "+hint+"\n")
		}
		_, _ = io.WriteString(out, "  vrooli runtime supervisor status\n")
	}
	return nil
}

// InstallSupervisor installs the runtime supervisor service.
func (app *Service) InstallSupervisor(operationCtx context.Context, home string, out io.Writer, opts SupervisorServiceOptions) error {
	if opts.User && !supervisorEffects.hasUserService() {
		return app.runSupervisorWithoutService(operationCtx, home, out, opts)
	}
	if err := resources.NewController("", home).ValidateOpenRGBNativeResourceStorage(operationCtx); err != nil {
		return err
	}
	if operationCtx == nil {
		return fmt.Errorf("runtime operation context is nil")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	root, err := app.resolveRoot()
	if err != nil {
		return err
	}
	result, err := installSupervisorService(operationCtx, home, exe, root, opts.User)
	if err != nil {
		return err
	}
	if err := cliinstall.RecordServiceInstall(home, cliinstall.ScopeRuntime, result.UnitPath, nativeServiceManager(), result.UnitName, result.Scope); err != nil {
		return fmt.Errorf("record runtime supervisor install: %w", err)
	}
	if opts.JSON {
		return cliout.WriteProtoJSON(out, supervisorServiceResultMessage(result))
	}
	_, _ = fmt.Fprintf(out, "Installed runtime supervisor service: %s\n", result.UnitPath)
	_, _ = fmt.Fprintf(out, "  Runs: %s\n", result.Executable)
	if result.LogPath != "" {
		_, _ = fmt.Fprintf(out, "  Logs: %s\n", result.LogPath)
	}
	if result.Missing != "" {
		_, _ = fmt.Fprintf(out, "  %s\n", result.Missing)
	}
	if !result.ExecutableIsCanonical {
		_, _ = fmt.Fprintln(out, "  Warning: that is not the installed CLI. Run `make install` and re-run this command so the service is not pinned to a build output.")
	}
	return nil
}

// supervisorEffects are what installing reaches outside this package.
var supervisorEffects = struct {
	hasUserService func() bool
	ensureRunning  func(context.Context, runtimesupervisor.Config) error
}{
	hasUserService: func() bool { return platform.SupportsService(true) },
	ensureRunning:  runtimesupervisor.EnsureRunning,
}

// runSupervisorWithoutService is for a system where a person has no services of
// their own, like Windows. There the supervisor runs as a program. Autoheal,
// which such a system does keep up with a scheduled task, calls this again when
// the supervisor stops.
func (app *Service) runSupervisorWithoutService(ctx context.Context, home string, out io.Writer, opts SupervisorServiceOptions) error {
	cfg := runtimesupervisor.EnvConfig()
	cfg.HomeDir = home
	if err := supervisorEffects.ensureRunning(ctx, cfg); err != nil {
		return err
	}
	if opts.JSON {
		return cliout.WriteProtoJSON(out, supervisorServiceResultMessage(runtimesupervisor.ServiceInstallResult{Scope: "process", Active: true}))
	}
	_, err := fmt.Fprintln(out, "The runtime supervisor runs. This system has no service for it, so Autoheal starts it again when it stops.")
	return err
}

func nativeServiceManager() string {
	switch runtime.GOOS {
	case string(hostreqspec.PlatformDarwin):
		return "launchd"
	case string(hostreqspec.PlatformLinux):
		return "systemd"
	default:
		return runtime.GOOS
	}
}

// UninstallSupervisor removes the runtime supervisor service.
func (app *Service) UninstallSupervisor(operationCtx context.Context, out io.Writer, opts SupervisorServiceOptions) error {
	if operationCtx == nil {
		return fmt.Errorf("runtime operation context is nil")
	}
	home, err := config.HomeDir()
	if err != nil {
		return err
	}
	if err := resources.NewController("", home).ValidateOpenRGBNativeResourceStorage(operationCtx); err != nil {
		return err
	}
	result, err := runtimesupervisor.UninstallService(operationCtx, runtimesupervisor.ServiceInstallOptions{HomeDir: home, User: opts.User})
	if err != nil {
		return err
	}
	if opts.JSON {
		return cliout.WriteProtoJSON(out, supervisorServiceResultMessage(result))
	}
	_, _ = fmt.Fprintf(out, "Uninstalled runtime supervisor service: %s\n", result.UnitPath)
	return nil
}

// installSupervisorService is the CLI's install path. A user install goes
// through the runtime_supervisor safeguard's Converge, the same code `vrooli
// setup` runs and the readiness phase re-inspects, so the CLI cannot render a
// unit setup would later call stale. System-scope installs keep the platform
// path, which refuses them until broker support exists.
func installSupervisorService(ctx context.Context, home, exe, root string, userService bool) (runtimesupervisor.ServiceInstallResult, error) {
	if !userService {
		return runtimesupervisor.InstallService(ctx, runtimesupervisor.ServiceInstallOptions{HomeDir: home, Executable: exe, SourceRoot: root, User: false})
	}
	converged, err := runtimesupervisorsafeguard.Converge(ctx, runtimesupervisorsafeguard.ConvergeOptions{OS: runtime.GOOS, Home: home, Root: root, Executable: exe, Restart: true})
	rendered := converged.Rendered
	result := runtimesupervisor.ServiceInstallResult{
		UnitName:              rendered.UnitName,
		UnitPath:              rendered.Path,
		Scope:                 converged.Place.Scope(),
		Active:                converged.Active,
		Missing:               converged.Missing,
		LogPath:               rendered.LogPath,
		Executable:            rendered.Executable,
		ExecutableIsCanonical: rendered.Canonical,
	}
	return result, err
}
