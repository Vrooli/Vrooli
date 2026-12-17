package nodebootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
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
	setupLabel           string
	setupSentinel        string
	gitBaseNote          string
	prebuilt             bool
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
	opts, err := ParseOptions(args, parseEnvFor(rt))
	if err != nil {
		return err
	}
	return New(opts, rt).Run(ctx)
}

func (e *Engine) prepare() {
	opts := &e.opts
	vrooliExt := executableName("vrooli", e.goos)
	agentExt := executableName("vrooli-bridge-agent", e.goos)
	bridgeExt := executableName("vrooli-bridge", e.goos)
	// Prefer the canonical release bin directory, then the directory the running
	// CLI came from so a custom VROOLI_INSTALL_DIR bundle is still recognized.
	candidateDirs := []string{filepath.Join(e.home, ".vrooli", "bin")}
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
		opts.VrooliBin = findExecutable(vrooliExt)
	}
	// A release-installed node bundle belongs to the exact release source tree
	// installed with it. Use the bundle (and source-root) only when no explicit
	// revision, source tree, or checkout was requested; pinned/manual onboarding
	// must build from the requested commit instead of mixing an old release
	// agent/CLI with another source revision.
	useReleaseBundle := opts.SourceDir == "" && !opts.CheckoutExplicit && strings.TrimSpace(opts.Revision) == ""
	if useReleaseBundle {
		if opts.AgentBin == "" {
			opts.AgentBin = findExecutable(agentExt)
		}
		if opts.BridgeCLI == "" {
			opts.BridgeCLI = findExecutable(bridgeExt)
		}
		if root := readSourceRoot(e.home); root != "" {
			if info, err := os.Stat(filepath.Join(root, ".vrooli", "repo-contract.json")); err == nil && !info.IsDir() {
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
		opts.ProvisionHelper = "auto"
	}
}

func readSourceRoot(home string) string {
	data, err := os.ReadFile(filepath.Join(home, ".vrooli", "source-root"))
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
	result, err := fn(ctx)
	if err != nil {
		code := 1
		failureDetail := err.Error()
		var sf *stepFailure
		if errors.As(err, &sf) {
			code = sf.code
			failureDetail = sf.detail
		}
		if e.currentStep != "" {
			e.marker("step-fail", e.currentStep, failureDetail)
			e.logf("    FAIL: %s: %s", e.currentStep, failureDetail)
			e.currentStep = ""
		}
		e.marker("run-fail", "", failureDetail)
		return &ExitError{Code: code}
	}
	if result.skipped {
		e.marker("step-skip", e.currentStep, result.detail)
		e.logf("    skip: %s %s", e.currentStep, result.detail)
	} else {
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
	e.prepare()
	e.marker("run-start", "", "vrooli-bridge node bootstrap")
	e.logf("vrooli-bridge bootstrap: node=%s cp=%s checkout=%s state=%s",
		e.opts.NodeName, e.opts.ControlPlaneURL, e.opts.CheckoutDir, e.stateDir)

	steps := []struct {
		id     string
		detail string
		fn     func(context.Context) (stepResult, error)
	}{
		{"detect-os", "identify platform", e.stepDetectOS},
		{"prebuilt-artifacts", "verify transferred prebuilt binaries", e.stepPrebuiltArtifacts},
		{"prereqs", "ensure clone prerequisites", e.stepPrereqs},
		{"clone", "clone/converge " + e.opts.RepoURL, e.stepClone},
		{"setup", "vrooli setup", e.stepSetup},
		{"toolchain", "verify build toolchains resolve", e.stepToolchain},
		{"proto-refresh", "refresh the selected protobuf artifact from the shipped tree", e.stepRefreshProto},
		{"native-vrooli", "build the host-native Vrooli CLI", e.stepBuildNativeVrooli},
		{"native-companion", "build the host-native Device Control companion", e.stepBuildNativeCompanion},
		{"setup-finalize", "complete setup with the host-native CLI", e.stepFinalizeSetup},
		{"build-agent", "prepare node-agent", e.stepBuildAgent},
		{"stable-agent", "install stable typed-helper launcher", e.stepInstallStableAgent},
		{"build-cli", "prepare vrooli-bridge CLI", e.stepBuildCLI},
		{"node-key", "generate/load node keypair", e.stepNodeKey},
		{"pair-redeem", "pair with the control plane + pin its key", e.stepPairRedeem},
		{"pin-verify", "verify pinned control-plane key", e.stepPinVerify},
		{"provisioner-install", "install privileged provisioning helper", e.stepProvisionerInstall},
		{"service-install", "install + start node-agent service", e.stepServiceInstall},
		{"autostart", "enable native auto-start", e.stepAutostart},
		{"install-record", "record bootstrap-owned artifacts", e.stepRecordInstall},
		{"verify-online", "confirm dial-out channel is live", e.stepVerifyOnline},
		{"project-binaries", "build the project-level Vrooli binaries", e.stepBuildProjectBinaries},
		{"restart-stale", "restart running scenarios left on older code", e.stepRestartStale},
		{"prune-artifacts", "remove earlier onboarding artifacts", e.stepPruneArtifacts},
	}
	for _, item := range steps {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := e.step(ctx, item.id, item.detail, item.fn); err != nil {
			return err
		}
		if item.id == "pair-redeem" {
			e.emitNodeIDMarker()
		}
	}
	e.marker("run-ok", "", fmt.Sprintf("node %s paired and online", e.nodeID))
	e.logf("bootstrap complete: node %s is paired, online, and set to auto-start.", e.nodeID)
	return nil
}

func (e *Engine) emitNodeIDMarker() {
	line := fmt.Sprintf("VBOOTSTRAP event=node-id node-id=%s detail=\"\"", e.nodeID)
	_, _ = fmt.Fprintln(e.markerOut, line)
}
