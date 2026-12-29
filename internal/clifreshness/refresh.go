package clifreshness

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/coreactivation"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	"github.com/vrooli/vrooli/internal/setup"
)

const (
	// EnvDisable turns local refresh off for one process tree.
	// It is an explicit operator opt-out and permits dispatch without a source
	// freshness proof; it is not a safe default for mutating commands.
	EnvDisable = "VROOLI_LOCAL_REFRESH"
	// EnvDepth carries the compiler-context fingerprint that the parent process
	// freshly built and launched. Only a child whose embedded context matches
	// this token may skip the re-exec loop.
	EnvDepth = "VROOLI_LOCAL_REFRESH_DEPTH"
	// BlockedMutationExitCode is returned when a command outside the read-only
	// allowlist cannot establish that the executing CLI matches the checkout.
	BlockedMutationExitCode = 2
	// EnvTrace opts into refresh lock wait and build/reuse timing diagnostics.
	// It is intentionally off by default so normal startup stays quiet.
	EnvTrace = "VROOLI_LOCAL_REFRESH_TRACE"
)

const defaultBuildLockTimeout = 3 * time.Minute

// Keep a stalled compiler from holding the checkout lock indefinitely.
// Cold builds get a separate budget from waiting for another publisher.
const localBuildTimeout = 10 * time.Minute
const refreshTraceThreshold = 100 * time.Millisecond

// RefreshDisposition describes whether command dispatch may continue after
// the startup recovery and freshness gates.
type RefreshDisposition string

const (
	RefreshContinue      RefreshDisposition = "continue"
	RefreshReexecuted    RefreshDisposition = "reexecuted"
	RefreshBlocked       RefreshDisposition = "blocked"
	RefreshRetryRequired RefreshDisposition = "retry_required"
)

// RefreshFailureReason classifies why freshness could not be established.
type RefreshFailureReason string

const (
	FailureSourceReceiptUnavailable RefreshFailureReason = "source_receipt_unavailable"
	FailureBuildFailed              RefreshFailureReason = "build_failed"
	FailureLockTimeout              RefreshFailureReason = "lock_timeout"
	FailureOutputReceiptMismatch    RefreshFailureReason = "output_receipt_mismatch"
	FailureSourceChangedDuringBuild RefreshFailureReason = "source_changed_during_build"
	FailureLaunchFailed             RefreshFailureReason = "refreshed_executable_launch_failed"
	FailureActivationInProgress     RefreshFailureReason = "root_activation_in_progress"
	FailureRootBundleRecovery       RefreshFailureReason = "root_bundle_recovery_failed"
	FailureRootBundleRecoveredRetry RefreshFailureReason = "root_bundle_recovered_retry_required"
	FailureManagedRelease           RefreshFailureReason = "managed_release_verification_failed"
)

// RefreshResult makes the stale-command decision explicit to the dispatcher.
// Only commands listed by isReadOnlyCommand may continue after a freshness
// failure; all other invocations fail closed before dispatch.
type RefreshResult struct {
	Disposition RefreshDisposition
	ExitCode    int
	Failure     RefreshFailureReason
}

// LocalCLIPath is the repository's own CLI build. It is deliberately separate
// from the managed image in the runtime home, which root activation owns.
func LocalCLIPath(root string) string {
	return filepath.Join(root, ".vrooli", "build", "vrooli")
}

// Seams keep the decision testable without compiling a CLI or replacing a
// process during a test.
var (
	buildContextFn               = setup.ResolveLocalCLIContext
	embeddedContextFingerprintFn = func() string { return strings.TrimSpace(buildinfo.BuildContextFingerprint) }
	buildLocalCLI                = setup.BuildLocalCLI
	activationActive             = activationInProgress
	runRefreshedCLI              = reexec
	executablePath               = os.Executable
	recoverRootBundleAtStartup   = buildinfo.RecoverPendingEnrolledRootBundleAtStartup
	runningRuntime               = releaseinstall.RunningRuntime
	aheadOfInstall               = installedCLIToStepAsideFor
	runInstalledCLI              = runWithoutRefresh
	currentProcessVerified       atomic.Bool
)

// CurrentProcessVerified reports whether the latest freshness gate proved this
// process matches its checkout. Trusted in-process callers may propagate that
// proof to child root-CLI operations instead of repeating a full Go input scan.
func CurrentProcessVerified() bool { return currentProcessVerified.Load() }

// MaybeReexec refreshes the checkout's CLI when its resolved compiler context
// differs from the running or published executable. The returned disposition
// tells dispatch whether to continue, exit after re-execution, block a stale
// command, or ask for one retry after restoring a prior root bundle.
func MaybeReexec(ctx context.Context, root string, args []string, stderr io.Writer) RefreshResult {
	return maybeReexec(ctx, root, args, stderr, nil)
}

// MaybeReexecUserCommand prepares the user's tools after startup recovery
// has established the installed runtime paths and before locating Go. Native
// and privileged helpers must keep their own search paths.
func MaybeReexecUserCommand(ctx context.Context, root string, args []string, stderr io.Writer, prepareTools func()) RefreshResult {
	return maybeReexec(ctx, root, args, stderr, prepareTools)
}

func maybeReexec(ctx context.Context, root string, args []string, stderr io.Writer, prepareTools func()) RefreshResult {
	currentProcessVerified.Store(false)
	// Recover a durable enrolled bundle restore before command exemptions,
	// service shortcuts, or explicit refresh opt-outs. The helper is one stat on
	// the normal path and prevents dispatch from candidate bytes still mapped by
	// this process after a prior invocation restored the on-disk executable.
	recovered, recoveryErr := recoverRootBundleAtStartup(ctx)
	if recoveryErr != nil {
		_, _ = fmt.Fprintf(stderr, "vrooli: pending root CLI bundle recovery failed (%v); retry after recovery succeeds.\n", firstLine(recoveryErr))
		return RefreshResult{Disposition: RefreshBlocked, ExitCode: BlockedMutationExitCode, Failure: FailureRootBundleRecovery}
	}
	if recovered {
		_, _ = fmt.Fprintln(stderr, "vrooli: restored the previous root CLI bundle; rerun this command to continue.")
		return RefreshResult{Disposition: RefreshRetryRequired, ExitCode: BlockedMutationExitCode, Failure: FailureRootBundleRecoveredRetry}
	}
	// A selected release owns its entire command set and public contracts.
	// Its signature, binding and activation guard still apply to service
	// contexts, read-only requests and local refresh opt-outs. Leave the
	// checkout-only CurrentProcessVerified proof unset.
	managed, err := runningRuntime(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "vrooli: managed release check failed (%v).\n", firstLine(err))
		return RefreshResult{Disposition: RefreshBlocked, ExitCode: BlockedMutationExitCode, Failure: FailureManagedRelease}
	}
	if managed != "" {
		if activationActive() {
			_, _ = fmt.Fprintln(stderr, "vrooli: wait for the current activation to finish before running this release.")
			return RefreshResult{Disposition: RefreshBlocked, ExitCode: BlockedMutationExitCode, Failure: FailureActivationInProgress}
		}
		for _, name := range []string{buildinfo.SourceRootEnvVar, buildinfo.SourceRootFallbackEnvVar} {
			if err := os.Setenv(name, managed); err != nil {
				_, _ = fmt.Fprintln(stderr, "vrooli: cannot select the verified runtime contracts.")
				return RefreshResult{Disposition: RefreshBlocked, ExitCode: BlockedMutationExitCode, Failure: FailureManagedRelease}
			}
		}
		return RefreshResult{Disposition: RefreshContinue}
	}
	if prepareTools != nil {
		prepareTools()
	}
	if disabled() || serviceContext() {
		return RefreshResult{Disposition: RefreshContinue}
	}
	if skipForCommand(args) {
		return RefreshResult{Disposition: RefreshContinue}
	}
	// Read-only queries must remain available while a checkout is changing or
	// the local CLI artifact is being refreshed. Their dispatch uses the
	// currently running image and does not publish or mutate artifacts.
	if isReadOnlyCommand(args) {
		return RefreshResult{Disposition: RefreshContinue}
	}
	// The staged installer supplies the first checkout. Its own release
	// fingerprint is available before that checkout exists. Keep startup
	// recovery, activation and the installer's signature checks in force.
	firstInstall := strings.TrimSpace(root) == "" && stagedReleaseInstaller(args)
	if strings.TrimSpace(root) == "" && !firstInstall {
		return freshnessFailure(args, stderr, FailureSourceReceiptUnavailable)
	}
	if activationActive() {
		_, _ = fmt.Fprintln(stderr, "vrooli: root activation is in progress; this command cannot run until activation recovery completes.")
		return freshnessFailure(args, stderr, FailureActivationInProgress)
	}
	if firstInstall {
		return RefreshResult{Disposition: RefreshContinue}
	}
	if token := strings.TrimSpace(os.Getenv(EnvDepth)); isContextFingerprint(token) && embeddedContextFingerprintFn() == token {
		// This is the child that was started from a receipt-verified build.
		// Source edits after its build snapshot belong to the next invocation;
		// resolving them here would reject the exact image we just selected.
		// Consume the one-shot token before dispatch so subprocesses cannot
		// mistake their own executable for this verified child.
		_ = os.Unsetenv(EnvDepth)
		if installedCLI, ahead := aheadOfInstall(ctx, root); ahead {
			return stepAside(installedCLI, args, stderr)
		}
		currentProcessVerified.Store(true)
		return RefreshResult{Disposition: RefreshContinue}
	}
	buildContext, err := buildContextFn(ctx, root)
	if runsAsGiven(err, root, stderr) {
		return RefreshResult{Disposition: RefreshContinue}
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "vrooli: source receipt unavailable (%v).\n", firstLine(err))
		return freshnessFailure(args, stderr, FailureSourceReceiptUnavailable)
	}
	wanted, err := buildContext.Fingerprint()
	if err != nil || buildContext.Target != "./cmd/vrooli" {
		_, _ = fmt.Fprintln(stderr, "vrooli: source receipt unavailable (invalid root CLI compiler context).")
		return freshnessFailure(args, stderr, FailureSourceReceiptUnavailable)
	}
	local := LocalCLIPath(root)
	running, _ := executablePath()
	runningLocal := isCheckoutImage(local, running)
	if token := strings.TrimSpace(os.Getenv(EnvDepth)); token != "" {
		if token == wanted && embeddedContextFingerprintFn() == wanted {
			_ = os.Unsetenv(EnvDepth)
			currentProcessVerified.Store(true)
			return RefreshResult{Disposition: RefreshContinue}
		}
		// The depth token authorizes only the local executable this process
		// launched. A stale `vrooli` found on PATH can inherit the token from
		// that process; it must verify and refresh itself rather than treating
		// its parent's token as evidence about its own embedded build context.
		if isContextFingerprint(token) && runningLocal {
			reason := FailureSourceChangedDuringBuild
			if token == wanted {
				reason = FailureOutputReceiptMismatch
			}
			_, _ = fmt.Fprintf(stderr, "vrooli: refreshed CLI context token does not match this process and checkout (%s).\n", reason)
			return freshnessFailure(args, stderr, reason)
		}
	}
	// A current installed image needs no checkout publication. A mapped
	// checkout image also requires its own publication to be intact.
	current := embeddedContextFingerprintFn() == wanted
	if current && !runningLocal {
		currentProcessVerified.Store(true)
		return RefreshResult{Disposition: RefreshContinue}
	}
	local, observed := selectPublication(local, buildContext.GoEnvironmentDigest)
	if current && observed == wanted {
		currentProcessVerified.Store(true)
		return RefreshResult{Disposition: RefreshContinue}
	}
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		_, _ = fmt.Fprintf(stderr, "vrooli: cannot prepare the local CLI refresh directory (%v).\n", firstLine(err))
		return freshnessFailure(args, stderr, FailureBuildFailed)
	}
	refreshedFingerprint, releaseBuildLock, err := buildUnderLock(ctx, root, local, observed, wanted, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "vrooli: local refresh failed (%v).\n", firstLine(err))
		return freshnessFailure(args, stderr, refreshFailureFor(err))
	}
	return runVerifiedRefreshedCLI(ctx, root, local, args, stderr, refreshedFingerprint, releaseBuildLock)
}

// ErrOutputReceiptMismatch means a completed local build did not publish the
// exact source receipt the freshness gate requested.
var ErrOutputReceiptMismatch = errors.New("local CLI output receipt mismatch")
var ErrBuildLockTimeout = errors.New("local CLI refresh lock timed out")

func refreshFailureFor(err error) RefreshFailureReason {
	switch {
	case errors.Is(err, ErrOutputReceiptMismatch):
		return FailureOutputReceiptMismatch
	case errors.Is(err, ErrBuildLockTimeout):
		return FailureLockTimeout
	default:
		return FailureBuildFailed
	}
}

func runVerifiedRefreshedCLI(ctx context.Context, root, local string, args []string, stderr io.Writer, expectedFingerprint string, releaseBuildLock func()) RefreshResult {
	// buildUnderLock transferred the verified publication and its lock.
	defer releaseBuildLock()
	if err := ctx.Err(); err != nil {
		_, _ = fmt.Fprintf(stderr, "vrooli: local refresh canceled before launch (%v).\n", firstLine(err))
		return freshnessFailure(args, stderr, FailureBuildFailed)
	}
	code, started, launchErr := runRefreshedCLI(local, args, stderr, expectedFingerprint, releaseBuildLock)
	if started {
		return RefreshResult{Disposition: RefreshReexecuted, ExitCode: code}
	}
	// Another owner may have removed the published image after receipt
	// verification but before exec.Start. Since we still hold the refresh lock,
	// repair that narrow TOCTOU case once and verify the replacement before
	// dispatch. Other launch failures remain visible and fail closed.
	repairBuildFailed := false
	if errors.Is(launchErr, os.ErrNotExist) {
		if err := buildWithDeadline(ctx, root, local); err == nil {
			if publishedFingerprint(local) == expectedFingerprint {
				code, started, launchErr = runRefreshedCLI(local, args, stderr, expectedFingerprint, releaseBuildLock)
				if started {
					return RefreshResult{Disposition: RefreshReexecuted, ExitCode: code}
				}
			} else {
				launchErr = ErrOutputReceiptMismatch
			}
		} else {
			launchErr = fmt.Errorf("rebuild missing local CLI: %w", err)
			repairBuildFailed = true
		}
	}
	if launchErr != nil {
		_, _ = fmt.Fprintf(stderr, "vrooli: refreshed CLI launch failed (%v).\n", firstLine(launchErr))
	}
	failure := FailureLaunchFailed
	if repairBuildFailed {
		failure = FailureBuildFailed
	} else if errors.Is(launchErr, ErrOutputReceiptMismatch) {
		failure = FailureOutputReceiptMismatch
	}
	return freshnessFailure(args, stderr, failure)
}

func stagedReleaseInstaller(args []string) bool {
	if len(args) < 2 || args[0] != "node" || (args[1] != "install-release" && args[1] != "recover-runtime") {
		return false
	}
	target, supported := buildinfo.HostDistributionTarget()
	asset, err := executablePath()
	return supported && err == nil && filepath.Base(asset) == buildinfo.DistributionAssetName(target) &&
		isContextFingerprint(buildinfo.Fingerprint) && buildinfo.SidecarMatches(asset, buildinfo.Fingerprint)
}

func freshnessFailure(args []string, stderr io.Writer, reason RefreshFailureReason) RefreshResult {
	words := commandWords(args, 3)
	command := strings.Join(words, " ")
	if isReadOnlyCommand(args) {
		_, _ = fmt.Fprintf(stderr, "vrooli: allowing read-only command %s to continue without verified freshness; commands outside the read-only allowlist remain blocked until freshness succeeds.\n", command)
		return RefreshResult{Disposition: RefreshContinue, Failure: reason}
	}
	_, _ = fmt.Fprintf(stderr, "vrooli: blocked command %s because freshness failed (%s); no command was dispatched. Only documented read-only queries may continue.\n", command, reason)
	return RefreshResult{Disposition: RefreshBlocked, ExitCode: BlockedMutationExitCode, Failure: reason}
}

func isContextFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// isReadOnlyCommand is deliberately an allowlist. Commands missing here,
// including unknown future commands, cannot dispatch from a stale executable.
func isReadOnlyCommand(args []string) bool {
	if isMCPUpdateReceiptMutation(args) {
		return false
	}
	words := commandWords(args, 3)
	if len(words) == 1 && words[0] == "status" {
		return true
	}
	if len(words) < 2 {
		return false
	}
	switch words[0] {
	case "mcp":
		return isReadOnlyMCPCommand(words, 1)
	case "guard-mode":
		return words[1] == "list" || words[1] == "audit"
	case "scenario":
		switch words[1] {
		case "status", "list", "freshness", "inspect", "show", "wait", "logs", "port", "ports":
			return true
		}
	case "resource":
		switch words[1] {
		case "mcp":
			return isReadOnlyMCPCommand(words, 2)
		case "list", "status", "logs", "info", "upstream-check", "update-check", "list-deprecated", "list-blueprint-archived":
			return true
		case "blueprint":
			return len(words) >= 3 && (words[2] == "list" || words[2] == "info")
		}
	case "ux":
		// Region discovery parses TSX and prints source. The preview argument
		// only sets the import base. Other UX checks can start live captures.
		return len(words) == 3 && words[1] == "check" && words[2] == "regions"
	case "runtime":
		// Agent Manager uses this owner command for a bounded, read-only
		// executor inventory. Refreshing the CLI here can re-exec a child
		// process that outlives the caller's inventory deadline.
		return words[1] == "executor-scope"
	}
	return false
}

func isReadOnlyMCPCommand(words []string, commandIndex int) bool {
	if len(words) <= commandIndex {
		return false
	}
	switch words[commandIndex] {
	case "inventory", "status", "list", "show":
		return true
	default:
		// probe starts a configured process; add/enable/disable change state.
		return false
	}
}

// Package update checks persist a receipt so inventory can retain attention
// state. They therefore pass through the same freshness gate as other writes.
func isMCPUpdateReceiptMutation(args []string) bool {
	words := commandWords(args, 4)
	commandIndex := 1
	if len(words) > 0 && words[0] == "resource" {
		if len(words) < 3 || words[1] != "mcp" {
			return false
		}
		commandIndex = 2
	} else if len(words) == 0 || words[0] != "mcp" {
		return false
	}
	if len(words) <= commandIndex {
		return false
	}
	command := words[commandIndex]
	if command == "update-check" {
		return true
	}
	if command != "inventory" && command != "status" && command != "list" {
		return false
	}
	for _, arg := range args {
		if arg == "--check-updates" {
			return true
		}
	}
	return false
}

func commandWords(args []string, limit int) []string {
	words := make([]string, 0, limit)
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		words = append(words, strings.ToLower(strings.TrimSpace(arg)))
		if len(words) == limit {
			break
		}
	}
	return words
}

// Keep the project build path stable for setup and older callers. A different
// Go environment may need different bytes for the same checkout. Bound storage
// independently of source edits and environment churn. Slot collisions only
// affect reuse: buildUnderLock always verifies the full compiler fingerprint.
const alternateSlots = 3

func alternateCLIPath(primary string, slot int) string {
	return filepath.Join(filepath.Dir(primary), fmt.Sprintf(".cli-env-%d", slot), "vrooli")
}

func isCheckoutImage(primary, running string) bool {
	running = filepath.Clean(running)
	if running == primary {
		return true
	}
	for i := range alternateSlots {
		if running == alternateCLIPath(primary, i) {
			return true
		}
	}
	return false
}

func selectPublication(primary, environment string) (string, string) {
	receipt, err := buildinfo.ReadPublishedBuildReceipt(primary, "vrooli")
	if err != nil || receipt.Context.Target != "./cmd/vrooli" {
		return primary, ""
	}
	if receipt.Context.GoEnvironmentDigest == environment {
		return primary, receipt.ContextFingerprint
	}

	// Prefer an existing match even if an earlier slot was removed. These reads
	// are hints only. Each destination owns its own publication lock.
	empty := ""
	for i := range alternateSlots {
		path := alternateCLIPath(primary, i)
		r, err := buildinfo.ReadPublishedBuildReceipt(path, "vrooli")
		if err != nil || r.Context.Target != "./cmd/vrooli" {
			if empty == "" {
				empty = path
			}
		} else if r.Context.GoEnvironmentDigest == environment {
			return path, r.ContextFingerprint
		}
	}
	if empty != "" {
		return empty, ""
	}
	// The environment is a SHA-256 hex digest from a validated context.
	path := alternateCLIPath(primary, int(environment[0])%alternateSlots)
	return path, publishedFingerprint(path)
}

// publishedFingerprint returns an empty string for any unusable publication.
func publishedFingerprint(local string) string {
	receipt, err := buildinfo.ReadPublishedBuildReceipt(local, "vrooli")
	if err != nil || receipt.Context.Target != "./cmd/vrooli" {
		return ""
	}
	return receipt.ContextFingerprint
}

func buildWithDeadline(ctx context.Context, root, local string) error {
	// The compiler runs in its own process group. Forward termination through
	// its context only while building, leaving command signal handling intact.
	signals, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	buildCtx, cancel := context.WithTimeout(signals, localBuildTimeout)
	defer cancel()
	err := buildLocalCLI(buildCtx, root, local)
	if errors.Is(buildCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		return fmt.Errorf("local CLI compilation exceeded %s: %w", localBuildTimeout, context.DeadlineExceeded)
	}
	if err == nil {
		return buildCtx.Err()
	}
	return err
}

// buildUnderLock serializes refreshes across concurrent agents. A sibling that
// already published a fresh build makes this cheap: the surface is rechecked
// inside the lock.
func buildUnderLock(ctx context.Context, root, local, observed, wanted string, stderr io.Writer) (string, func(), error) {
	release, wait, err := acquireBuildLock(ctx, local)
	if err != nil {
		traceRefresh(stderr, "build-lock", traceOutcome(err, "acquired"), wait, 0)
		return "", nil, fmt.Errorf("another refresh holds the build lock: %w", err)
	}
	var releaseOnce sync.Once
	releaseLock := func() { releaseOnce.Do(release) }
	workStarted := time.Now()
	if err := ctx.Err(); err != nil {
		traceRefresh(stderr, "build-lock", "canceled", wait, time.Since(workStarted))
		releaseLock()
		return "", nil, err
	}
	// An exact match already proves the caller’s snapshot. Re-resolve the
	// checkout only for a different winner before deciding to reuse it. Otherwise
	// the builder itself selects the authoritative snapshot under this lock,
	// so a second full compiler scan would be discarded.
	published := publishedFingerprint(local)
	if published != "" && published != observed && published != wanted {
		buildContext, err := buildContextFn(ctx, root)
		if err != nil {
			traceRefresh(stderr, "build-lock", "context-failed", wait, time.Since(workStarted))
			releaseLock()
			return "", nil, fmt.Errorf("resolve source context under refresh lock: %w", err)
		}
		wanted, err = buildContext.Fingerprint()
		if err != nil {
			traceRefresh(stderr, "build-lock", "fingerprint-failed", wait, time.Since(workStarted))
			releaseLock()
			return "", nil, fmt.Errorf("fingerprint source context under refresh lock: %w", err)
		}
	}
	if published == wanted {
		traceRefresh(stderr, "build-lock", "reused", wait, time.Since(workStarted))
		return wanted, releaseLock, nil
	}
	if err := buildWithDeadline(ctx, root, local); err != nil {
		traceRefresh(stderr, "build-lock", "build-failed", wait, time.Since(workStarted))
		releaseLock()
		return "", nil, err
	}
	built := publishedFingerprint(local)
	if built == "" {
		traceRefresh(stderr, "build-lock", "receipt-failed", wait, time.Since(workStarted))
		releaseLock()
		return "", nil, fmt.Errorf("%w: local CLI build completed without a valid published compiler context", ErrOutputReceiptMismatch)
	}
	if err := ctx.Err(); err != nil {
		traceRefresh(stderr, "build-lock", "canceled", wait, time.Since(workStarted))
		releaseLock()
		return "", nil, err
	}
	traceRefresh(stderr, "build-lock", "built", wait, time.Since(workStarted))
	return built, releaseLock, nil
}

func acquireBuildLock(ctx context.Context, local string) (func(), time.Duration, error) {
	return acquireBuildLockWithTimeout(ctx, local, defaultBuildLockTimeout)
}

func acquireBuildLockWithTimeout(ctx context.Context, local string, timeout time.Duration) (func(), time.Duration, error) {
	started := time.Now()
	lockCtx, cancel := context.WithTimeout(ctx, timeout)
	release, err := platform.AcquireFileLockContext(lockCtx, local+".lock")
	cancel()
	wait := time.Since(started)
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return nil, wait, fmt.Errorf("%w after %s: %v", ErrBuildLockTimeout, wait.Round(time.Millisecond), err)
		}
		return nil, wait, err
	}
	return release, wait, nil
}

func traceOutcome(err error, success string) string {
	if err != nil {
		if errors.Is(err, ErrBuildLockTimeout) {
			return "timeout"
		}
		if errors.Is(err, context.Canceled) {
			return "canceled"
		}
		return "failed"
	}
	return success
}

func traceRefresh(stderr io.Writer, stage, outcome string, wait, work time.Duration) {
	if !truthy(os.Getenv(EnvTrace)) || (outcome == "acquired" && wait < refreshTraceThreshold) {
		return
	}
	_, _ = fmt.Fprintf(stderr, "vrooli: local refresh trace stage=%s outcome=%s wait_ms=%d work_ms=%d\n", stage, outcome, wait.Milliseconds(), work.Milliseconds())
}

func truthy(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

func reexec(local string, args []string, _ io.Writer, expectedFingerprint string, onStarted func()) (int, bool, error) {
	return runInPlace(local, args, withRefreshDepth(os.Environ(), expectedFingerprint), onStarted)
}

// runInPlace runs another image of this CLI with this process's terminal and
// reports its exit code.
func runInPlace(image string, args, env []string, onStarted func()) (int, bool, error) {
	command := exec.Command(image, args...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	command.Env = env
	if err := command.Start(); err != nil {
		return 0, false, err
	}
	if onStarted != nil {
		onStarted()
	}
	err := command.Wait()
	if err == nil {
		return 0, true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), true, nil
	}
	return 0, false, err
}

func disabled() bool {
	// Release artifacts and explicit process-tree opt-outs are outside the
	// developer-checkout refresh contract.
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvDisable))) {
	case "0", "false", "off", "no":
		return true
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv(buildinfo.ArtifactModeEnvVar)), "1") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv(buildinfo.ArtifactModeEnvVar)), "true")
}

// serviceContext reports whether this process was started by a service manager
// rather than by a person or an agent.
//
// A service must never re-exec a different image. The supervisor's identity is
// its unit's MainPID and the image that PID runs; the lease it renews must name
// the same build the transition installed. A child process running a
// development build satisfies neither, and the transition's own verification
// then refuses the image it just installed. systemd and launchd both leave
// unambiguous markers, and the supervisor marks its own environment.
func serviceContext() bool {
	// Scenario lifecycle processes are already launched from an admitted and
	// identified runtime. Refreshing the root CLI from inside one of their
	// startup steps can exceed the caller's startup budget and can also re-exec
	// a different image than the lifecycle manager selected.
	if strings.EqualFold(strings.TrimSpace(os.Getenv("VROOLI_LIFECYCLE_MANAGED")), "true") {
		return true
	}
	for _, key := range []string{
		"INVOCATION_ID",  // systemd unit
		"NOTIFY_SOCKET",  // systemd readiness protocol
		"JOURNAL_STREAM", // systemd log forwarding
		"VROOLI_RUNTIME_SUPERVISOR",
		"LAUNCH_JOB_NAME",  // launchd
		"XPC_SERVICE_NAME", // launchd
	} {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			return true
		}
	}
	return false
}

// activationInProgress reports whether a root activation owns the serving
// image. Replacing what this process runs during the window between activation
// and verification would make the running executable unlike either the prior or
// the candidate image, which the entrypoint guard must refuse.
func activationInProgress() bool {
	home, err := config.HomeDir()
	if err != nil {
		return true
	}
	store, err := coreactivation.NewStore(home)
	if err != nil {
		return true
	}
	record, exists, err := store.Current()
	if err != nil {
		// An initialized store whose record cannot be read is the owner's
		// problem to recover; a refresh must not add a second moving part.
		return true
	}
	return exists && !record.Terminal()
}

// skipForCommand contains only commands that can safely answer without
// dispatching source-dependent work. Mutating commands, including commands
// that build or install artifacts themselves, still pass through freshness.
func skipForCommand(args []string) bool {
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			return true
		}
	}
	words := make([]string, 0, 2)
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		words = append(words, arg)
		if len(words) == 2 {
			break
		}
	}
	command := ""
	if len(words) > 0 {
		command = words[0]
	}
	switch command {
	case "", "version", "completion", "help":
		return true
	case "scenario":
		// Moving the settings to a new form, and back, is for the installed
		// program. A refresh would hand it to a build that is refused.
		return len(words) == 2 && words[1] == "mode" && slices.Contains(args, "--move-over")
	}
	return false
}

func withRefreshDepth(env []string, fingerprint string) []string {
	prefix := EnvDepth + "="
	filtered := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			filtered = append(filtered, entry)
		}
	}
	return append(filtered, prefix+fingerprint)
}

func firstLine(err error) string {
	line, _, _ := strings.Cut(err.Error(), "\n")
	return strings.TrimSpace(line)
}
