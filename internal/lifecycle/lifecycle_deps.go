package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/hostsession"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/maintenance"
	"github.com/vrooli/vrooli/internal/network"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/resources"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"

	resourcecontrol "github.com/vrooli/vrooli/internal/resources/control"

	resourcemanifest "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/runtimesupervisor"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func (r *Runner) environmentProfile() string {
	return hostreqspec.NormalizeEnvironment(r.Environment)
}

func (r *Runner) hostProbeDeps() hostProbeDeps {
	r.probeCacheMu.Lock()
	defer r.probeCacheMu.Unlock()
	if r.probeCache == nil {
		r.probeCache = &hostProbeCache{}
	}
	deps := hostProbeDepsForCache(r.probeCache)
	deps.computeFreshnessManifest = r.deps.computeFreshnessManifest
	deps.writeFreshnessManifest = r.deps.writeFreshnessManifest
	return deps
}

//nolint:gocyclo // runtime dependency assembly retains optional-resource and compatibility fallbacks.
func (r *Runner) runtimeDeps() lifecycleDeps {
	deps := r.deps
	defaults := defaultLifecycleDeps()
	if deps.appMode == nil {
		deps.appMode = r.storedAppMode
	}
	if deps.adoptIntoScope == nil {
		deps.adoptIntoScope = defaults.adoptIntoScope
	}
	if deps.sleep == nil {
		deps.sleep = defaults.sleep
	}
	if deps.now == nil {
		deps.now = defaults.now
	}
	if deps.signalProcessGroup == nil {
		deps.signalProcessGroup = defaults.signalProcessGroup
	}
	if deps.signalPID == nil {
		deps.signalPID = defaults.signalPID
	}
	if deps.listeningPIDs == nil {
		deps.listeningPIDs = defaults.listeningPIDs
	}
	if deps.readScenarioRecords == nil {
		deps.readScenarioRecords = defaults.readScenarioRecords
	}
	if deps.isPIDRunning == nil {
		deps.isPIDRunning = defaults.isPIDRunning
	}
	if deps.resourceStatus == nil {
		deps.resourceStatus = func(ctx context.Context, name string, fast bool) (resourcecontrol.Status, error) {
			return resources.NewController(r.Root, r.Home).StatusContext(ctx, name, fast)
		}
	}
	if deps.runResource == nil {
		deps.runResource = func(ctx context.Context, name string, args []string, stdout, stderr io.Writer) error {
			return resources.NewController(r.Root, r.Home).RunContext(ctx, name, args, stdout, stderr)
		}
	}
	if deps.resourceManifest == nil {
		deps.resourceManifest = func(name string) (resourcemanifest.ResourceManifest, error) {
			return resources.NewController(r.Root, r.Home).ResourceManifest(name)
		}
	}
	if deps.runResourceCLI == nil {
		deps.runResourceCLI = func(ctx context.Context, name string, args []string, stdout, stderr io.Writer) error {
			manager, err := cliinstall.NewManager(r.Root, r.Home)
			if err != nil {
				return fmt.Errorf("ensure resource CLI %s: %w", name, err)
			}
			if err := manager.EnsureResourceCLIContext(ctx, name); err != nil {
				return fmt.Errorf("ensure resource CLI %s: %w", name, err)
			}
			return resources.NewController(r.Root, r.Home).RunResourceCLIContext(ctx, name, args, stdout, stderr)
		}
	}
	if deps.cleanStaleLocks == nil {
		deps.cleanStaleLocks = func() error {
			_, err := maintenance.NewController(r.Root, r.Home).CleanStaleLocks()
			return err
		}
	}
	if deps.inspectPort == nil {
		deps.inspectPort = network.InspectPortListeners
	}
	if deps.readProcessEnv == nil {
		deps.readProcessEnv = process.ReadEnvironment
	}
	if deps.enforceHostRequirements == nil {
		deps.enforceHostRequirements = vrooliruntime.EnforceContext
	}
	if deps.runtimeRegistry == nil {
		deps.runtimeRegistry = func(ctx context.Context, home string) (scenarioRuntimeStore, error) {
			return scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
		}
	}
	if deps.hostSession == nil {
		deps.hostSession = hostsession.DefaultProvider{}.Current
	}
	if deps.captureInitiator == nil {
		deps.captureInitiator = process.Initiator
	}
	if deps.ensureRuntimeSupervisor == nil {
		deps.ensureRuntimeSupervisor = func(ctx context.Context, home string, stdout io.Writer, stderr io.Writer) error {
			cfg := runtimesupervisor.EnvConfig()
			cfg.HomeDir = home
			cfg.Stdout = stdout
			cfg.Stderr = stderr
			return runtimesupervisor.EnsureRunning(ctx, cfg)
		}
	}
	return deps
}

// recordSlug returns the on-disk record/log/lock directory name for an
// instance: the bare scenario slug for the live instance, "scenario@variant"
// for any non-live variant. Record, log, and advisory-lock paths use it so two
// variants of the same scenario never clobber each other's files. "@" is
// filename-safe on ext4 and Windows, so it is used directly. See §1a.
func recordSlug(item scenario.Scenario) string {
	return scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Slug()
}

func (r *Runner) Start(name string, opts StartOptions) (Result, error) {
	key, err := scenarioruntime.ParseInstanceKey(name, opts.Variant)
	if err != nil {
		return Result{}, err
	}
	return r.startOrAttach(key, opts)
}

func (r *Runner) startOrAttach(key scenarioruntime.InstanceKey, opts StartOptions) (Result, error) {
	ctx := ctxOrBackground(opts.Context)
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	opts.Variant = key.Variant
	if err := r.normalizeStartVariantDependencies(key.Scenario, &opts); err != nil {
		return Result{}, err
	}
	ticket, err := r.startTicket(key, opts)
	if err != nil {
		return Result{}, err
	}
	// Attach-then-take-over loop: a busy lock held by a live in-flight start
	// is awaited (same verdict, no ErrScenarioBusy); a busy lock whose owner
	// dies mid-flight is retried so this caller resumes the start. Bounded so
	// a pathological churn of dying owners cannot spin forever.
	const maxTakeoverAttempts = 3
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		contendedAt := r.runtimeDeps().now()
		release, err := r.acquireScenarioLockWithMode(key.Slug(), false, ticket)
		if err == nil {
			defer release()
			opts.lifecycleOperationID = ticket.id
			return r.startLocked(key.Scenario, opts, newStartSession(ctx))
		}
		if !errors.Is(err, ErrScenarioBusy) {
			r.logError("Scenario start blocked by concurrent invocation", err, logx.AttrScenario, key.Slug())
			return Result{}, err
		}
		item, loadErr := r.loadScenarioVariant(key.Scenario, opts.CustomPath, key.Variant)
		if loadErr != nil {
			return Result{}, loadErr
		}
		attach := r.attachToInFlightStart(ctx, item, ticket, contendedAt, err)
		if attach.takeOver {
			if attempt+1 >= maxTakeoverAttempts {
				// Name the holder: "abandoned" alone sent operators hunting for a
				// dead process when a live one was holding the lock the whole time.
				var busy *ScenarioBusyError
				if errors.As(err, &busy) && busy.HolderPID > 0 {
					return Result{}, fmt.Errorf("start %q: %d successive takeover attempts failed; lock still held by pid %d", key.Slug(), maxTakeoverAttempts, busy.HolderPID)
				}
				return Result{}, fmt.Errorf("start %q: %d successive in-flight starts were abandoned; giving up takeover", key.Slug(), maxTakeoverAttempts)
			}
			continue
		}
		if attach.err != nil {
			r.logError("Scenario start blocked by concurrent invocation", attach.err, logx.AttrScenario, key.Slug())
			return attach.result, attach.err
		}
		return attach.result, nil
	}
}
