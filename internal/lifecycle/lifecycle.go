package lifecycle

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/envkit-go"
	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/hostsession"

	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/network"
	"github.com/vrooli/vrooli/internal/ports"
	"github.com/vrooli/vrooli/internal/process"
	resourcecontrol "github.com/vrooli/vrooli/internal/resources/control"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	resourcemanifest "github.com/vrooli/vrooli/internal/resources/manifest"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const (
	lifecycleOperationStart       = scenarioruntime.LifecycleOperationStart
	lifecycleOperationRestart     = scenarioruntime.LifecycleOperationRestart
	lifecycleOperationStop        = scenarioruntime.LifecycleOperationStop
	runtimeEnvironmentDevelopment = "development"
	runtimeEnvironmentProduction  = "production"
)

const (
	lifecycleParameterA = 2
)

type Runner struct {
	Root        string
	Home        string
	Environment string
	Out         io.Writer
	Err         io.Writer
	Ports       *ports.Manager
	Logger      *slog.Logger
	Verbosity   Verbosity
	// Engagements resolves Baseline Modes engagement state so the lifecycle can
	// route a serving instance's run/build CWD to the frozen restore-point copy
	// while an engagement is open (see effectiveSourceDir). Nil means "no
	// engagement awareness" — every instance runs from its working tree, the
	// pre-Baseline-Modes behavior. Injected at construction by the CLI edge so
	// the lifecycle never imports internal/baselinefloor directly.
	Engagements EngagementResolver
	// AuthBindings resolves gated scenario authentication metadata through the
	// owning control plane. Nil retains the legacy direct helper behavior for
	// narrowly-scoped unit callers; NewRunner always wires the production
	// tunnel-manager resolver.
	AuthBindings AuthenticationBindingResolver
	probeCache   *hostProbeCache
	probeCacheMu sync.Mutex
	deps         lifecycleDeps
	// buildAdmissionFactory is an injectable ledger owner for stale component
	// builds. Production opens the shared capacity ledger; tests use isolated
	// temporary ledgers.
	buildAdmissionFactory buildAdmissionBrokerFactory
	// sinks are the progress-event consumers. Nil means "just the built-in
	// text renderer" (the Runner itself implements ProgressSink); populated
	// via WithProgressSink.
	sinks         []ProgressSink
	sinksMu       sync.RWMutex
	containmentMu sync.Mutex
	containment   map[int]func()
}

const lifecycleEnvironmentEnv = "VROOLI_ENVIRONMENT"

type lifecycleLogContext struct {
	Scenario  string
	Operation string
	Phase     string
	// RunID, when set, overrides the generated run identifier so a caller can
	// pin the id shared with a persisted run record.
	RunID string
}

// RunMeta is the lifecycle-run bookkeeping a phase run produces: the run-id used
// in the log markers and the wall-clock boundaries. The CLI uses it to populate
// the typed test-run result and persist the run record.
type RunMeta struct {
	RunID     string
	StartedAt time.Time
	EndedAt   time.Time
}

// Verbosity controls how much of a lifecycle run is echoed to the console.
// The scenario-wide lifecycle log file always receives the full output
// regardless of this setting.
type Verbosity int

const (
	// VerbosityQuiet discards tool stdout and suppresses [INFO] step headers.
	// Errors and warnings still surface.
	VerbosityQuiet Verbosity = iota
	// VerbosityNormal is the default: [INFO] headers and final summary reach
	// the console; raw tool stdout (vite/pnpm) is kept in the log file only.
	VerbosityNormal
	// VerbosityVerbose tees all tool stdout through to the console.
	VerbosityVerbose
)

// WithVerbosity sets the console-verbosity mode and returns the runner for
// chaining. It is intended to be called once right after NewRunner.
func (r *Runner) WithVerbosity(v Verbosity) *Runner {
	r.Verbosity = v
	return r
}

// consoleOut returns the effective stdout writer for orchestrator-level
// output (infof/warnf step headers, slog text when routed here). It is
// suppressed only at VerbosityQuiet; at normal + verbose it reaches the
// console. Note: raw tool stdout (vite/pnpm) goes through childStdoutConsole
// instead so it can be suppressed at normal mode without hiding the
// step-header flow.
func (r *Runner) consoleOut() io.Writer {
	if r.Verbosity == VerbosityQuiet {
		return io.Discard
	}
	return r.Out
}

// consoleErr is the stderr counterpart to consoleOut. Error replay from
// failing steps is routed through r.Err directly (not consoleErr) so that
// failures are always visible regardless of mode.
func (r *Runner) consoleErr() io.Writer {
	if r.Verbosity == VerbosityQuiet {
		return io.Discard
	}
	return r.Err
}

// childStdoutConsole returns the effective console writer for raw
// child-process stdout produced by foreground lifecycle steps (e.g. vite
// build, pnpm install). Only VerbosityVerbose lets the flood reach the
// console; at normal and quiet it is discarded (the lifecycle log file
// still captures it via the MultiWriter wired in runWithLifecycleLog).
func (r *Runner) childStdoutConsole() io.Writer {
	if r.Verbosity == VerbosityVerbose {
		return r.Out
	}
	return io.Discard
}

type lifecycleDeps struct {
	adoptIntoScope          func(platform.AdoptSpec) (platform.ScopeRef, string, error)
	sleep                   func(time.Duration)
	now                     func() time.Time
	signalProcessGroup      func(int, bool) error
	signalPID               func(int, bool) error
	listeningPIDs           func(int) ([]int, error)
	readScenarioRecords     func(string, string) ([]process.Record, error)
	isPIDRunning            func(int) bool
	cleanStaleLocks         func() error
	resourceStatus          func(string, bool) (resourcecontrol.Status, error)
	resourceManifest        func(string) (resourcemanifest.ResourceManifest, error)
	runResource             func(string, []string, io.Writer, io.Writer) error
	runResourceCLI          func(string, []string, io.Writer, io.Writer) error
	inspectPort             func(int) network.PortInspection
	readProcessEnv          func(int) (map[string]string, error)
	enforceHostRequirements func(vrooliruntime.Options) (hostreqkit.Report, error)
	runtimeRegistry         func(context.Context, string) (scenarioRuntimeStore, error)
	hostSession             func(context.Context, string) (hostsession.Snapshot, error)
	ensureRuntimeSupervisor func(context.Context, string, io.Writer, io.Writer) error
	captureInitiator        func() process.InitiatorInfo
	readOwnerMaintenance    func(context.Context, scenario.Scenario) (ownerMaintenanceStanding, error)
	verifyOwnerAccounting   func(context.Context, scenario.Scenario, []string) error
}

type hostProbeDeps struct {
	cache       *hostProbeCache
	stat        func(string) (os.FileInfo, error)
	readFile    func(string) ([]byte, error)
	lookPath    func(string) (string, error)
	getenv      func(string) string
	userHomeDir func() (string, error)
	walkDir     func(string, fs.WalkDirFunc) error
	// goListJSON runs `go list -deps -json .` in dir and returns the raw JSON
	// stream on stdout. It is the input-precision adapter seam: the freshness
	// engine uses it to derive the exact import closure of a Go binary (only the
	// packages it actually compiles), falling back to the static replace-dir walk
	// when it is nil or returns an error. Tests inject canned JSON.
	goListJSON func(dir string) ([]byte, error)
	// goListJSONContext is the cancellation-aware form used by a bounded
	// lifecycle start. The legacy seam above remains for callers without a
	// lifecycle context.
	goListJSONContext func(context.Context, string) ([]byte, error)
	// goEnv resolves the named `go env` determinants to their effective values
	// (toolchain defaults + overrides actually in effect), returning only keys
	// with a non-empty value. It is the build-environment seam: the freshness
	// engine keys output-determining vars (GOOS/GOARCH/CGO_ENABLED/…) so a
	// byte-identical source tree cross-compiled or built with CGO flipped reads as
	// stale. Unlike os.Getenv it reflects the value the toolchain will actually
	// use (e.g. CGO_ENABLED=1 when unset). Returns an empty map when go is absent
	// (omit-on-unknown). Tests inject canned values.
	goEnv func(keys ...string) map[string]string
	// nodeVersion returns the host Node.js major version (e.g. "20"), empty when
	// node is absent. Keyed into the ui-bundle digest because Vite/esbuild output
	// can differ across Node majors from identical source. Tests inject.
	nodeVersion      func() string
	nodeVersionExact bool
	pythonVersion    func() string
	uvVersion        func() string
	// recognizeArtifact is the OS artifact-recognition seam: given a stat'd path
	// and its FileInfo, it reports capability-flagged evidence of whether the path
	// is a runnable compiled build artifact (exec bit on Unix, executable
	// extension on Windows). The freshness decision path consumes its evidence and
	// degrades to "assume runnable" when the probe is unavailable, keeping
	// runtime.GOOS out of decision logic. Tests inject canned evidence.
	recognizeArtifact func(path string, info os.FileInfo) artifactEvidence
	// volumeCaseEvidence reports whether the volume holding a path is
	// case-insensitive, so manifest rel-path comparison can case-fold there. When
	// unavailable it degrades to case-sensitive (correctness-safe). Tests inject.
	volumeCaseEvidence func(path string) caseEvidence
}

// hostProbeCache scopes expensive toolchain probes to one Runner dependency
// graph. Keeping the cache behind the dependency seam prevents one test or
// Runner from poisoning another Runner's build-environment verdict.
type hostProbeCache struct {
	mu                   sync.Mutex
	goToolchain          string
	goToolchainOK        bool
	goEnv                map[string]string
	goEnvOK              bool
	nodeVersion          string
	nodeVersionOK        bool
	sharedPackageDigests map[string]string
}

func defaultLifecycleDeps() lifecycleDeps {
	return lifecycleDeps{
		adoptIntoScope:      platform.AdoptIntoScope,
		sleep:               time.Sleep,
		now:                 time.Now,
		signalProcessGroup:  signalProcessGroup,
		signalPID:           signalPID,
		listeningPIDs:       listeningPIDs,
		readScenarioRecords: process.ReadScenarioRecords,
		isPIDRunning:        process.IsPIDRunning,
	}
}

func defaultHostProbeDeps() hostProbeDeps {
	return hostProbeDepsForCache(&hostProbeCache{})
}

func hostProbeDepsForCache(cache *hostProbeCache) hostProbeDeps {
	return hostProbeDeps{
		cache:              cache,
		stat:               os.Stat,
		readFile:           os.ReadFile,
		lookPath:           exec.LookPath,
		getenv:             os.Getenv,
		userHomeDir:        os.UserHomeDir,
		walkDir:            filepath.WalkDir,
		goListJSON:         defaultGoListJSON,
		goListJSONContext:  defaultGoListJSONContext,
		goEnv:              func(keys ...string) map[string]string { return defaultGoEnvCached(cache, keys...) },
		nodeVersion:        func() string { return defaultNodeVersionCached(cache) },
		pythonVersion:      defaultPythonVersion,
		uvVersion:          defaultUVVersion,
		recognizeArtifact:  recognizeArtifact,
		volumeCaseEvidence: hostVolumeCaseEvidence,
	}
}

func (r *Runner) scenarioHostProbeDeps(item scenario.Scenario) hostProbeDeps {
	deps := r.hostProbeDeps()
	if version := strings.TrimSpace(item.Manifest.Runtime.Node.Version); version != "" {
		deps.nodeVersion = func() string { return version }
		deps.nodeVersionExact = true
	}
	return deps
}

// defaultGoListJSON runs the Go toolchain's dependency lister for the package in
// dir, matching how scenarios build (GOWORK=off). A bounded timeout keeps a wedged
// toolchain from stalling a scenario start; on any failure the caller falls back
// to the static input walk, so an error here is never fatal.
func defaultGoListJSON(dir string) ([]byte, error) {
	return defaultGoListJSONContext(context.Background(), dir)
}

func defaultGoListJSONContext(parent context.Context, dir string) ([]byte, error) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, tuning.LifecycleOperationTimeout())
	defer cancel()
	cmd := shell.NewCommandContext(ctx, goBin, "list", "-deps", "-json", ".")
	cmd.Dir = dir
	cmd.Env = envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, envkit.Env{"GOWORK=off"})
	return cmd.Output()
}

type StartOptions struct {
	// Context carries cancellation from the owning caller through the complete
	// recursive start graph. Nil preserves the historical background context
	// for library callers that do not need cancellation.
	Context    context.Context
	CustomPath string
	// InstanceStorageRoot redirects scenario-owned API-core storage classes
	// (config/data/cache/logs/state) for this exact instance. The lifecycle's
	// control-plane registry and global port claims remain under Runner.Home.
	// This is populated only by an owning controller that has established the
	// storage path; dependencies deliberately do not inherit it.
	InstanceStorageRoot string
	CleanStale          bool
	// RetainedReleaseID changes the durable runtime selection only when explicit.
	// "source" returns to the working tree. Empty keeps the current selection.
	// ExpectedRetainedReleaseID is the compare-and-set value; "source" means none.
	// These select a verified release, never a general skip-build switch.
	RetainedReleaseID         string
	ExpectedRetainedReleaseID string
	// DemandManaged opts this instance into demand-lease lifecycle
	// reconciliation. Only callers that also hold renewable demand leases
	// should set it; ordinary operator, core, and autoheal starts remain
	// resident until explicitly stopped.
	DemandManaged      bool
	BestEffort         bool
	ForceSetup         bool
	ForceSetupScenario string
	// ForceLifecycle is explicit operator acceptance of replacement risk. It
	// bypasses overrideable drain blockers and an unavailable provider fence, but
	// never bypasses non-authoritative process identity.
	ForceLifecycle bool
	// LifecycleOverrideReason is required when ForceLifecycle is set. It is
	// retained in the provider request and operation audit trail.
	LifecycleOverrideReason  string
	providerFence            *providerFence
	lifecycleOperationID     string
	providerFenceOperationID string
	startRecorder            *startOperationRecorder
	lifecycleLogRunID        string
	priorStartOperation      *scenarioruntime.StartOperation
	priorStartOperationErr   error
	// AcceptCredentialLoss explicitly permits a generated credential to be
	// replaced after its data-owned mint witness reports that the original was
	// lost. The lifecycle passes this as a process-scoped environment marker;
	// scenarios decide which generated credentials, if any, honor it.
	AcceptCredentialLoss bool
	Operation            string
	// VariantDependencies names the dependencies this instance resolves at its
	// own variant instead of live. It is only meaningful for a non-live
	// instance: a presentation instance whose recordings must not show the
	// operator's real data resolves the listed scenarios at its own variant,
	// and discovery fails closed rather than answering from live.
	VariantDependencies []string
	// Variant selects which instance to start ("" / "live" for the canonical
	// primary, "shadow" etc. for an alternate). It is sugar for a "name@variant"
	// argument; both are resolved through scenarioruntime.ParseInstanceKey at the
	// entry point, so passing them disagreeing is a hard error. See §1a.
	Variant string
	// stopFirst makes the start begin with an unconditional stop + settle of
	// the target instance — restart semantics. Set only by Runner.Restart;
	// unexported so external callers express restart through Restart.
	stopFirst bool
	// restartAfterStop keeps the explicit-restart dependency pass bounded to
	// already healthy owners. The old BAS process had already admitted this
	// dependency graph; rebuilding shared dependencies during its replacement
	// would extend terminal recovery without improving the restarted owner.
	restartAfterStop bool
	// reuseDependencyStateAfterStop retains the demand leases held by an
	// explicit restart. The owner was serving immediately before its stop, so
	// rechecking every shared dependency after teardown only adds latency and
	// creates a lease gap during the replacement.
	reuseDependencyStateAfterStop bool
	// hostRequirementsPreflighted contains every scenario path covered by the
	// one tree-level host-requirement pass.
	hostRequirementsPreflighted map[string]struct{}
}

type StopOptions struct {
	// Context carries cancellation through teardown. Nil preserves the
	// historical background behavior for library callers.
	Context    context.Context
	CustomPath string
	// Variant selects which instance to stop. Empty / "live" stops only the
	// canonical instance and never reaps a sibling shadow (and vice versa).
	Variant string
	// immediate is used only by explicit restart: the restart contract has
	// already crossed its interruption boundary, so waiting through graceful
	// teardown would keep accepted input live beyond the cancellation band.
	immediate bool
}

type PhaseOptions struct {
	Context                 context.Context
	CustomPath              string
	AllowSkipMissingRuntime bool
	ManageRuntime           bool
	ProjectMode             bool
	// RunID, when set, is used verbatim as the lifecycle run identifier instead
	// of generating one. It lets the CLI share a single id across the log
	// markers, the persisted test-run record, and a detached child's run (so the
	// parent that launched `--detach` and the child agree on the run-id).
	RunID string
}

type Result struct {
	Scenario                        scenario.Scenario
	AllocatedPorts                  map[string]int
	Health                          string
	RuntimeInstanceID               string
	RuntimeReleaseID                string
	RuntimeReleaseOperationID       string
	RuntimeBuildIdentity            string
	HealthBuildIdentity             string
	HealthRuntimeReleaseID          string
	HealthRuntimeReleaseOperationID string
	HealthStartOperationID          string
	FailedDependencies              []string
	FailedResources                 []string
	AlreadyRunning                  bool
	// CredentialGaps names the declared credentials that did not resolve for
	// this start. The scenario still ran; these are the resources that cannot
	// do their job until an operator acts.
	CredentialGaps []resourceenv.MissingCredential
}

func NewRunner(root, home string, stdout, stderr io.Writer, logger ...*slog.Logger) (*Runner, error) {
	return newRunnerWithDeps(root, home, stdout, stderr, defaultLifecycleDeps(), logger...)
}

func newRunnerWithDeps(root, home string, stdout, stderr io.Writer, deps lifecycleDeps, logger ...*slog.Logger) (*Runner, error) {
	manager, err := ports.NewManager(root, home)
	if err != nil {
		return nil, err
	}
	baseLogger := slog.Default()
	if len(logger) > 0 && logger[0] != nil {
		baseLogger = logger[0]
	}
	environment := strings.TrimSpace(os.Getenv(lifecycleEnvironmentEnv))
	if environment == "" {
		environment = runtimeEnvironmentDevelopment
	}
	return &Runner{
		Root:         filepath.Clean(root),
		Home:         filepath.Clean(home),
		Environment:  hostreqspec.NormalizeEnvironment(environment),
		Out:          stdout,
		Err:          stderr,
		Ports:        manager,
		Logger:       logx.WithSubsystem(baseLogger, "lifecycle"),
		Engagements:  defaultEngagementResolver,
		AuthBindings: defaultAuthenticationBindingResolver(),
		probeCache:   &hostProbeCache{},
		deps:         deps,
	}, nil
}
