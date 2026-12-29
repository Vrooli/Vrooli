package nodebootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

// ExitError carries the bootstrap contract exit code after markers and the
// operator-facing failure detail have already been emitted.
type ExitError struct {
	Code int
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("node bootstrap failed (exit %d)", e.Code)
}

// Code implements the exit-code interface used by the CLI boundary.
func (e *ExitError) ExitCode() int { return e.Code }

type stepFailure struct {
	code   int
	detail string
}

func (e *stepFailure) Error() string { return e.detail }

func failf(code int, format string, args ...any) error {
	return &stepFailure{code: code, detail: fmt.Sprintf(format, args...)}
}

type stepResult struct {
	skipped bool
	detail  string
}

func ok(detail string) stepResult   { return stepResult{detail: detail} }
func skip(detail string) stepResult { return stepResult{skipped: true, detail: detail} }

// bootstrapStep is the single ordered description of one node-join step.
// Execution (Run) and the read-only plan query both consume this list, so a
// new step cannot be executed without also appearing in `vrooli node plan`.
// Skip is an optional static prediction of a step that configuration or
// platform makes inapplicable before any runtime discovery.
type bootstrapStep struct {
	ID     string
	Phase  string
	Detail string
	Skip   func(*Engine) string
	Run    func(context.Context) (stepResult, error)
}

func (e *Engine) bootstrapSteps() []bootstrapStep {
	isWindows := func(e *Engine) bool { return e.goos == platformWindows }
	notDarwinPrebuilt := func(e *Engine) bool { return !e.prebuilt || e.goos != platformDarwin }
	steps := []bootstrapStep{
		{ID: "detect-os", Phase: "preflight", Detail: "identify platform", Run: e.stepDetectOS},
		{ID: "control-plane", Phase: "preflight", Detail: "verify control-plane reachability", Run: e.stepControlPlane},
		{ID: "prebuilt-artifacts", Phase: "acquire", Detail: "verify transferred prebuilt binaries", Skip: func(e *Engine) string {
			if !e.prebuilt {
				return "no complete prebuilt bundle supplied; source-build path remains available"
			}
			return ""
		}, Run: e.stepPrebuiltArtifacts},
	}
	if e.managed != nil {
		// A signed, look-only connection has no developer or host workload
		// setup. Its only service is the separately approved Bridge agent.
		steps = append(steps, bootstrapStep{ID: "connection", Phase: "setup", Detail: "check the signed release and private account before pairing", Run: e.checkManagedConnection})
	} else {
		steps = append(steps, []bootstrapStep{
			{ID: "prereqs", Phase: "acquire", Detail: "ensure clone prerequisites", Skip: func(e *Engine) string {
				if e.prebuilt && e.opts.SourceDir != "" {
					return "pre-synced tree and prebuilt binaries need no clone prerequisites"
				}
				if e.opts.SkipPrereqs {
					return "--skip-prereqs"
				}
				return ""
			}, Run: e.stepPrereqs},
			{ID: "clone", Phase: "acquire", Detail: "clone/converge " + e.opts.RepoURL, Run: e.stepClone},
			{ID: "setup", Phase: "setup", Detail: "vrooli setup", Skip: func(e *Engine) string {
				if e.opts.SkipSetup {
					return "--skip-setup (node cannot run jobs until setup is run later)"
				}
				return ""
			}, Run: e.stepSetup},
			{ID: "toolchain", Phase: "build", Detail: "verify build toolchains resolve", Skip: func(e *Engine) string {
				if e.prebuilt && e.goos != platformDarwin {
					return "prebuilt binaries received; no node-side source build toolchain required"
				}
				return ""
			}, Run: e.stepToolchain},
			{ID: "proto-refresh", Phase: "build", Detail: "refresh the selected protobuf artifact from the shipped tree", Skip: func(e *Engine) string {
				if notDarwinPrebuilt(e) {
					return "proto refresh is only required before the Darwin native bootstrap build"
				}
				return ""
			}, Run: e.stepRefreshProto},
			{ID: "native-vrooli", Phase: "build", Detail: "build the host-native Vrooli CLI", Skip: func(e *Engine) string {
				if notDarwinPrebuilt(e) {
					return "native Vrooli build is only required for Darwin bootstrap artifacts"
				}
				return ""
			}, Run: e.stepBuildNativeVrooli},
			{ID: "native-companion", Phase: "build", Detail: "build the host-native Device Control companion", Skip: func(e *Engine) string {
				if e.goos != platformDarwin && e.goos != platformWindows {
					return "desktop companion is installed by the Linux login"
				}
				if e.opts.SetupProfile == projectsetup.ProfileMinimal && !e.desktopEnabled() {
					return "low-resource setup profile does not build the native desktop companion"
				}
				return ""
			}, Run: e.stepBuildNativeCompanion},
			{ID: "setup-finalize", Phase: "build", Detail: "complete setup with the host-native CLI", Skip: func(e *Engine) string {
				if e.opts.SkipSetup {
					return "--skip-setup (native setup deferred)"
				}
				if notDarwinPrebuilt(e) {
					return "setup completed with the received Vrooli CLI"
				}
				return ""
			}, Run: e.stepFinalizeSetup},
			{ID: "build-agent", Phase: "build", Detail: "prepare node-agent", Skip: func(e *Engine) string {
				if e.prebuilt {
					return "received prebuilt node agent; no node-side build"
				}
				return ""
			}, Run: e.stepBuildAgent},
			{ID: "stable-agent", Phase: "build", Detail: "install stable typed-helper launcher", Skip: func(e *Engine) string {
				if isWindows(e) {
					return "Windows uses the installed agent path directly"
				}
				return ""
			}, Run: e.stepInstallStableAgent},
			{ID: "build-cli", Phase: "build", Detail: "prepare vrooli-bridge CLI", Skip: func(e *Engine) string {
				if e.prebuilt {
					return "received prebuilt Bridge CLI; no node-side build"
				}
				return ""
			}, Run: e.stepBuildCLI},
		}...)
	}
	steps = append(steps, []bootstrapStep{
		{ID: "node-key", Phase: "pairing", Detail: "generate/load node keypair", Run: e.stepNodeKey},
		{ID: "pair-redeem", Phase: "pairing", Detail: "pair with the control plane + pin its key", Skip: func(e *Engine) string {
			if e.pairingMode() == pairingModeAlreadyPaired {
				return "already paired as " + readTrim(nodestate.NodeIDPath(e.stateDir))
			}
			return ""
		}, Run: e.stepPairRedeem},
		{ID: "pin-verify", Phase: "pairing", Detail: "verify pinned control-plane key", Run: e.stepPinVerify},
		{ID: "provisioner-install", Phase: "service", Detail: "install privileged provisioning helper", Skip: func(e *Engine) string {
			if isWindows(e) && e.opts.ProvisionServiceUser == "" {
				return "BRIDGE_PROVISION_SERVICE_USER is unset"
			}
			if !isWindows(e) && e.opts.ProvisionHelper == provisionHelperOff {
				return "disabled with --no-provision-helper; Bridge cannot update this node to a pushed revision"
			}
			return ""
		}, Run: e.stepProvisionerInstall},
		{ID: "service-install", Phase: "service", Detail: "install + start node-agent service", Run: e.stepServiceInstall},
		{ID: "autostart", Phase: "service", Detail: "enable native auto-start", Run: e.stepAutostart},
		{ID: "install-record", Phase: "service", Detail: "record bootstrap-owned artifacts", Run: e.stepRecordInstall},
		{ID: "verify-online", Phase: "verify", Detail: "confirm dial-out channel is live", Run: e.stepVerifyOnline},
	}...)
	if e.managed != nil {
		return steps
	}
	return append(steps, []bootstrapStep{
		{ID: "project-binaries", Phase: "finish", Detail: "build the project-level Vrooli binaries", Skip: func(e *Engine) string {
			if e.opts.SetupProfile == projectsetup.ProfileMinimal {
				return "low-resource setup profile does not build control-plane binaries"
			}
			return ""
		}, Run: e.stepBuildProjectBinaries},
		{ID: "restart-stale", Phase: "finish", Detail: "restart running scenarios left on older code", Skip: func(e *Engine) string {
			if restartBudget(e) <= 0 {
				return "deferred; set BRIDGE_RESTART_STALE_BUDGET to a positive bounded budget for an explicit maintenance window"
			}
			return ""
		}, Run: e.stepRestartStale},
		{ID: "prune-artifacts", Phase: "finish", Detail: "remove earlier onboarding artifacts", Run: e.stepPruneArtifacts}}...)

}

func restartBudget(e *Engine) int {
	raw := strings.TrimSpace(e.rt.getenv("BRIDGE_RESTART_STALE_BUDGET"))
	if raw == "" {
		return 0
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return parsed
}

// Engine executes one node bootstrap. It is single-use: construct it, call Run.
type Engine struct {
	rt   Runtime
	opts Options

	logOut    io.Writer
	markerOut io.Writer

	currentStep string

	goos   string
	goarch string
	home   string

	revisionSHA          string
	setupDigest          string
	setupIdentity        string
	setupSentinel        string
	gitBaseNote          string
	prebuilt             bool
	managed              *releaseinstall.RuntimeIdentity
	prebuiltFingerprint  string
	prebuiltSupportError string
	vrooliBin            string
	agentBin             string
	bridgeCLI            string
	runtimeCLI           string
	installedCLI         string
	companionBin         string

	nodeID        string
	nodePublicKey string
	agentUnitPath string
	stateDir      string

	extraPathDirs []string

	report       BootstrapReport
	reportActive bool
}

// New constructs an Engine over resolved options and process seams.
func New(opts Options, rt Runtime) *Engine {
	rt = rt.withDefaults()
	return &Engine{
		rt:        rt,
		opts:      opts,
		logOut:    rt.Stderr,
		markerOut: rt.Stdout,
		goos:      rt.GOOS,
		goarch:    rt.GOARCH,
		home:      rt.Home,
		stateDir:  opts.StateDir,
		vrooliBin: opts.VrooliBin,
		agentBin:  opts.AgentBin,
		bridgeCLI: opts.BridgeCLI,
	}
}

// RunOptions parses flags from the runtime environment and executes bootstrap.
func RunOptions(ctx context.Context, args []string, rt Runtime) error {
	rt = rt.withDefaults()
	env := parseEnvFor(rt)
	var found, name string
	env.Discover = func() string {
		found, name = discoverControlPlane(ctx, rt)
		return found
	}
	opts, err := ParseOptions(args, env)
	if err != nil {
		return err
	}
	if found != "" {
		if err := confirmFound(rt, opts.ControlPlaneURL, name, allowedAfterJoining(opts), args); err != nil {
			return err
		}
	}
	return New(opts, rt).Run(ctx)
}

func (e *Engine) prepare() {
	opts := &e.opts
	vrooliName, bridgeName, agentName := e.bundlePaths()
	// Prefer the canonical release bin directory, then the directory the running
	// CLI came from so a custom VROOLI_INSTALL_DIR bundle is still recognized.
	candidateDirs := []string{publicbundle.RuntimeBinDir(e.home)}
	if exeDir := filepath.Dir(e.rt.ExePath); exeDir != "" && exeDir != "." && exeDir != candidateDirs[0] {
		candidateDirs = append(candidateDirs, exeDir)
	}
	findExecutable := func(name string) string {
		for _, dir := range candidateDirs {
			candidate := filepath.Join(dir, name)
			if isExecutable(candidate, e.goos) {
				return candidate
			}
		}
		return ""
	}
	if opts.VrooliBin == "" {
		opts.VrooliBin = findExecutable(vrooliName)
	}
	// A release-installed node bundle belongs to the exact release source tree
	// installed with it. Use the bundle (and source-root) only when no explicit
	// revision, source tree, or checkout was requested; pinned/manual onboarding
	// must build from the requested commit instead of mixing an old release
	// agent/CLI with another source revision.
	useReleaseBundle := opts.SourceDir == "" && !opts.CheckoutExplicit && strings.TrimSpace(opts.Revision) == ""
	if useReleaseBundle {
		if opts.AgentBin == "" {
			opts.AgentBin = findExecutable(agentName)
		}
		if opts.BridgeCLI == "" {
			opts.BridgeCLI = findExecutable(bridgeName)
		}
		if root := readSourceRoot(e.home); root != "" {
			if info, err := os.Stat(repocontract.ContractPath(root)); err == nil && !info.IsDir() {
				opts.SourceDir = root
				opts.CheckoutDir = root
			}
		}
	}
	e.prebuilt = opts.VrooliBin != "" && opts.AgentBin != "" && opts.BridgeCLI != ""
	if opts.VrooliBin == "" && e.rt.ExePath != "" {
		opts.VrooliBin = e.rt.ExePath
	}
	e.vrooliBin = opts.VrooliBin
	e.agentBin = opts.AgentBin
	e.bridgeCLI = opts.BridgeCLI
	if opts.ProvisionHelper == "" {
		opts.ProvisionHelper = provisionHelperAuto
	}
}

func readSourceRoot(home string) string {
	data, err := os.ReadFile(repocontract.SourceRootPointerPath(home))
	if err != nil {
		return ""
	}
	root := strings.TrimSpace(string(data))
	if root == "" {
		return ""
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return ""
	}
	return root
}

func (e *Engine) marker(event, step, detail string) {
	line := fmt.Sprintf("VBOOTSTRAP v=1 event=%s", event)
	if step != "" {
		line += " step=" + step
	}
	if detail != "" {
		safe := strings.ReplaceAll(detail, "\"", "'")
		safe = strings.ReplaceAll(safe, "\r", " ")
		safe = strings.ReplaceAll(safe, "\n", " ")
		line += fmt.Sprintf(" detail=\"%s\"", safe)
	}
	_, _ = fmt.Fprintln(e.markerOut, line)
}

func (e *Engine) logf(format string, args ...any) {
	_, _ = fmt.Fprintf(e.logOut, format+"\n", args...)
}

func (e *Engine) step(ctx context.Context, id, detail string, fn func(context.Context) (stepResult, error)) error {
	e.startStep(id, detail)
	started := e.rt.Now()
	result, err := fn(ctx)
	elapsed := e.rt.Now().Sub(started).Milliseconds()
	if err != nil {
		code := 1
		failureDetail := err.Error()
		var sf *stepFailure
		if errors.As(err, &sf) {
			code = sf.code
			failureDetail = sf.detail
		}
		e.recordStepReport(id, BootstrapStepFail, failureDetail, elapsed)
		e.markReportFailed(code, id, failureDetail)
		if e.currentStep != "" {
			e.marker("step-fail", e.currentStep, failureDetail)
			e.logf("    FAIL: %s: %s", e.currentStep, failureDetail)
			e.currentStep = ""
		}
		e.marker("run-fail", "", failureDetail)
		return &ExitError{Code: code}
	}
	if result.skipped {
		e.recordStepReport(id, BootstrapStepSkip, result.detail, elapsed)
		e.marker("step-skip", e.currentStep, result.detail)
		e.logf("    skip: %s %s", e.currentStep, result.detail)
	} else {
		e.recordStepReport(id, BootstrapStepOK, result.detail, elapsed)
		e.marker("step-ok", e.currentStep, result.detail)
		e.logf("    ok: %s %s", e.currentStep, result.detail)
	}
	e.currentStep = ""
	return nil
}

func (e *Engine) startStep(id, detail string) {
	e.currentStep = id
	e.marker("step-start", id, detail)
	e.logf("==> %s: %s", id, detail)
}

// Run executes the node bootstrap state machine. Context cancellation stops
// subprocesses; the caller receives an ExitError after run-fail is emitted.
func (e *Engine) Run(ctx context.Context) error {
	if err := e.resolveInstallation(ctx); err != nil {
		return err
	}
	if e.managed != nil {
		unlock, err := releaseinstall.HoldRuntime(ctx, e.home, e.managed.Runtime.ManifestSHA256)
		if err != nil {
			return err
		}
		defer unlock()
		if err := e.checkManagedReservation(); err != nil {
			return err
		}
	}
	e.beginReport()
	e.marker("run-start", "", "vrooli-bridge node bootstrap")
	e.logf("vrooli-bridge bootstrap: node=%s cp=%s checkout=%s state=%s",
		e.opts.NodeName, e.opts.ControlPlaneURL, e.opts.CheckoutDir, e.stateDir)

	for _, item := range e.bootstrapSteps() {
		if err := ctx.Err(); err != nil {
			e.markReportFailed(1, item.ID, err.Error())
			e.finishReport(BootstrapOutcomeFailed)
			return err
		}
		if err := e.step(ctx, item.ID, item.Detail, item.Run); err != nil {
			e.finishReport(BootstrapOutcomeFailed)
			return err
		}
		if item.ID == "control-plane" {
			// Persist intent only after the endpoint is proven reachable, so a bad
			// URL never becomes the saved resume configuration.
			e.persistJoinConfig()
		}
		if item.ID == "pair-redeem" {
			e.emitNodeIDMarker()
		}
	}
	e.finishReport(BootstrapOutcomeSuccess)
	e.marker("run-ok", "", fmt.Sprintf("node %s paired and online", e.nodeID))
	e.logf("bootstrap complete: node %s is paired, online, and set to auto-start.", e.nodeID)
	return nil
}

const (
	pairingModeAlreadyPaired   = "already-paired"
	pairingModeRedeemCode      = "redeem-code"
	pairingModeRequestApproval = "request-approval"
)

// pairingMode predicts how the pairing step will obtain node identity. It
// never reveals or embeds the pairing code value.
func (e *Engine) pairingMode() string {
	pinPath := nodestate.ControlPlaneKeyPath(e.stateDir)
	nodeIDPath := nodestate.NodeIDPath(e.stateDir)
	if !e.opts.ReconcilePairing && fileNonEmpty(pinPath) && fileNonEmpty(nodeIDPath) {
		return pairingModeAlreadyPaired
	}
	if strings.TrimSpace(e.rt.getenv("BRIDGE_PAIRING_CODE")) != "" {
		return pairingModeRedeemCode
	}
	return pairingModeRequestApproval
}

func (e *Engine) emitNodeIDMarker() {
	line := fmt.Sprintf("VBOOTSTRAP event=node-id node-id=%s detail=\"\"", e.nodeID)
	_, _ = fmt.Fprintln(e.markerOut, line)
}
