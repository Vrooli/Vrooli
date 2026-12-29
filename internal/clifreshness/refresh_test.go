package clifreshness

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/setup"
)

type refreshCalls struct {
	built      int
	execd      int
	activation bool
	execPath   string
}

// stubRefresh replaces the refresh seams for one test. checkout is the digest
// the checkout declares; embedded is the digest this build carries.
func stubRefresh(t testing.TB, checkout, embedded string, buildErr error) *refreshCalls {
	t.Helper()
	calls := &refreshCalls{}
	previousContextFn, previousContext := buildContextFn, embeddedContextFingerprintFn
	previousBuild, previousActivation, previousExec, previousExe, previousRecovery := buildLocalCLI, activationActive, runRefreshedCLI, executablePath, recoverRootBundleAtStartup
	t.Cleanup(func() {
		buildContextFn, embeddedContextFingerprintFn = previousContextFn, previousContext
		buildLocalCLI, activationActive, runRefreshedCLI, executablePath = previousBuild, previousActivation, previousExec, previousExe
		recoverRootBundleAtStartup = previousRecovery
	})
	recoverRootBundleAtStartup = func(context.Context) (bool, error) { return false, nil }
	checkoutSource, err := buildinfo.NewExecutableFingerprintReceipt("vrooli", testFingerprint(checkout))
	if err != nil {
		t.Fatal(err)
	}
	checkoutReceipt, err := buildinfo.NewExecutableBuildReceipt(checkoutSource, testGoBuildContext(checkoutSource.Fingerprint()))
	if err != nil {
		t.Fatal(err)
	}
	checkoutContext := checkoutReceipt.Context
	buildContextFn = func(context.Context, string) (buildinfo.GoBuildContext, error) { return checkoutContext, nil }
	embeddedContextFingerprintFn = func() string {
		source, err := buildinfo.NewExecutableFingerprintReceipt("vrooli", testFingerprint(embedded))
		if err != nil {
			return ""
		}
		receipt, err := buildinfo.NewExecutableBuildReceipt(source, testGoBuildContext(source.Fingerprint()))
		if err != nil {
			return ""
		}
		return receipt.ContextFingerprint
	}
	buildLocalCLI = func(_ context.Context, _, output string) error {
		calls.built++
		if buildErr == nil {
			if err := os.WriteFile(output, []byte("fixture executable"), 0o755); err != nil {
				return err
			}
			if err := buildinfo.WriteExecutableBuildReceipt(output, checkoutReceipt); err != nil {
				return err
			}
		}
		return buildErr
	}
	activationActive = func() bool { return calls.activation }
	executablePath = func() (string, error) { return calls.execPath, nil }
	aheadOfInstall = func(context.Context, string) (string, bool) { return "", false }
	t.Cleanup(func() { aheadOfInstall = installedCLIToStepAsideFor })
	runRefreshedCLI = func(local string, _ []string, _ io.Writer, _ string, _ func()) (int, bool, error) {
		calls.execd++
		_ = local
		return 0, true, nil
	}
	t.Setenv(EnvDepth, "")
	t.Setenv(EnvDisable, "")
	for _, key := range []string{"INVOCATION_ID", "NOTIFY_SOCKET", "JOURNAL_STREAM", "VROOLI_RUNTIME_SUPERVISOR", "LAUNCH_JOB_NAME", "XPC_SERVICE_NAME"} {
		t.Setenv(key, "")
	}
	return calls
}

func TestUserToolsFollowRecoveryAndPrecedeCompilerResolution(t *testing.T) {
	calls := stubRefresh(t, "same", "same", nil)
	installedProcess(calls)
	var steps []string
	recoverRootBundleAtStartup = func(context.Context) (bool, error) {
		steps = append(steps, "recovery")
		return false, nil
	}
	prepare := func() { steps = append(steps, "tools") }
	resolve := buildContextFn
	buildContextFn = func(ctx context.Context, root string) (buildinfo.GoBuildContext, error) {
		steps = append(steps, "compiler")
		return resolve(ctx, root)
	}
	args := []string{"credentials", "store", "status", "--format", "json"}
	got := MaybeReexecUserCommand(t.Context(), t.TempDir(), args, io.Discard, prepare)
	if got.Disposition != RefreshContinue || strings.Join(steps, ",") != "recovery,tools,compiler" {
		t.Fatalf("user command = %+v, steps %v", got, steps)
	}
	steps = nil
	recoverRootBundleAtStartup = func(context.Context) (bool, error) { return true, nil }
	got = MaybeReexecUserCommand(t.Context(), t.TempDir(), args, io.Discard, prepare)
	if got.Disposition != RefreshRetryRequired || len(steps) != 0 {
		t.Fatalf("recovery retry executed user preparation: %+v, steps %v", got, steps)
	}
}

func TestMaybeReexecRecoversRootBundleBeforeHelpExemptionAndRetriesOnce(t *testing.T) {
	calls := stubRefresh(t, "same", "same", nil)
	installedProcess(calls)
	t.Setenv(EnvDisable, "off")
	recoveries := 0
	recoverRootBundleAtStartup = func(context.Context) (bool, error) {
		recoveries++
		return recoveries == 1, nil
	}
	var stderr bytes.Buffer
	first := MaybeReexec(context.Background(), t.TempDir(), []string{"--help"}, &stderr)
	if first.Disposition != RefreshRetryRequired || first.ExitCode != BlockedMutationExitCode || first.Failure != FailureRootBundleRecoveredRetry {
		t.Fatalf("startup after root bundle recovery = %+v, want one-time retry", first)
	}
	if calls.built != 0 || calls.execd != 0 || recoveries != 1 {
		t.Fatalf("recovery retry dispatched or built unexpectedly: calls=%+v recoveries=%d", calls, recoveries)
	}
	if !strings.Contains(stderr.String(), "restored the previous root CLI bundle") || !strings.Contains(stderr.String(), "rerun this command") {
		t.Fatalf("startup recovery did not give an actionable retry: %q", stderr.String())
	}

	// The next invocation sees no pending journal. Even a command that normally
	// skips freshness can now proceed because the durable fence was cleared.
	stderr.Reset()
	second := MaybeReexec(context.Background(), t.TempDir(), []string{"--help"}, &stderr)
	if second.Disposition != RefreshContinue || recoveries != 2 || stderr.Len() != 0 {
		t.Fatalf("startup retry after recovery = %+v recoveries=%d stderr=%q", second, recoveries, stderr.String())
	}
}

func TestMaybeReexecBlocksWhenRootBundleRecoveryRemainsPending(t *testing.T) {
	calls := stubRefresh(t, "same", "same", nil)
	installedProcess(calls)
	recoverRootBundleAtStartup = func(context.Context) (bool, error) {
		return false, errors.New("coordinator record does not match restore journal")
	}
	var stderr bytes.Buffer
	result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "status"}, &stderr)
	if result.Disposition != RefreshBlocked || result.Failure != FailureRootBundleRecovery || result.ExitCode != BlockedMutationExitCode {
		t.Fatalf("read-only startup with unresolved bundle recovery = %+v, want recovery block", result)
	}
	if calls.built != 0 || calls.execd != 0 || !strings.Contains(stderr.String(), "coordinator record does not match restore journal") {
		t.Fatalf("unresolved recovery continued into freshness/dispatch: calls=%+v stderr=%q", calls, stderr.String())
	}
}

func testFingerprint(label string) string {
	sum := sha256.Sum256([]byte(label))
	return fmt.Sprintf("%x", sum)
}

func testGoBuildContext(inputFingerprint string) buildinfo.GoBuildContext {
	digest := testFingerprint("context")
	return buildinfo.GoBuildContext{
		Target:                    "./cmd/vrooli",
		GOOS:                      "linux",
		GOARCH:                    "amd64",
		CGOEnabled:                "0",
		GoVersion:                 "go-test",
		BuildFlagsDigest:          digest,
		GoEnvironmentDigest:       digest,
		OverlayDigest:             digest,
		ModuleAuthorityDigest:     digest,
		RuntimeHomeSnapshotDigest: digest,
		CompilerInputsFingerprint: inputFingerprint,
		CompilerInputTargets:      []string{"example.test/root/cmd/vrooli"},
		CompilerInputFileCount:    1,
	}
}

func testExecutableBuildReceipt(t testing.TB, label string) buildinfo.ExecutableBuildReceipt {
	t.Helper()
	source, err := buildinfo.NewExecutableFingerprintReceipt("vrooli", testFingerprint(label))
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := buildinfo.NewExecutableBuildReceipt(source, testGoBuildContext(source.Fingerprint()))
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

// installedProcess makes the running executable look like the installed image,
// not the repository build.
func installedProcess(calls *refreshCalls) { calls.execPath = "/usr/local/bin/vrooli" }

func TestFirstInstallUsesOnlyTheStagedReleaseImage(t *testing.T) {
	target, ok := buildinfo.HostDistributionTarget()
	if !ok {
		t.Skip("no release artifact for this target")
	}
	calls := stubRefresh(t, "checkout", "staged", errors.New("stale build"))
	previous := buildinfo.Fingerprint
	t.Cleanup(func() { buildinfo.Fingerprint = previous })
	buildinfo.Fingerprint = testFingerprint("staged")
	dir := t.TempDir()
	asset := filepath.Join(dir, buildinfo.DistributionAssetName(target))
	if err := os.WriteFile(asset, []byte("staged"), 0o700); err != nil {
		t.Fatal(err)
	}
	calls.execPath = asset
	args := []string{"node", "install-release", "--binary", asset}
	check := func(root string, argv []string, want RefreshDisposition) {
		t.Helper()
		got := MaybeReexec(t.Context(), root, argv, io.Discard)
		if got.Disposition != want {
			t.Fatalf("root=%q command=%v: %+v, want %v", root, argv, got, want)
		}
	}
	check("", args, RefreshBlocked)
	if err := buildinfo.WriteSidecarFingerprint(asset, testFingerprint("different")); err != nil {
		t.Fatal(err)
	}
	check("", args, RefreshBlocked)
	if err := buildinfo.WriteSidecarFingerprint(asset, buildinfo.Fingerprint); err != nil {
		t.Fatal(err)
	}
	check("", args, RefreshContinue)
	check("", []string{"node", "join"}, RefreshBlocked)
	check("", []string{"node", "install-release-other"}, RefreshBlocked)
	check("", []string{"setup"}, RefreshBlocked)
	calls.activation = true
	check("", args, RefreshBlocked)
	calls.activation = false
	check(t.TempDir(), args, RefreshBlocked)
	installedProcess(calls)
	check("", args, RefreshBlocked)
}

func TestMaybeReexecDoesNothingWhenTheBuildServesTheCheckout(t *testing.T) {
	calls := stubRefresh(t, "same", "same", nil)
	installedProcess(calls)
	var stderr bytes.Buffer
	if result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "restart", "demo"}, &stderr); result.Disposition == RefreshReexecuted {
		t.Fatal("a current build was refreshed")
	}
	if calls.built != 0 || calls.execd != 0 || stderr.Len() != 0 {
		t.Fatalf("a current build did work: %+v stderr=%q", calls, stderr.String())
	}
}

func TestMaybeReexecBlocksScenarioRestartWhenBuildFails(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", errors.New("build local CLI: exit status 1; compiler output: undefined: missingSymbol"))
	installedProcess(calls)
	var stderr bytes.Buffer
	result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "restart", "web-console"}, &stderr)
	if result.Disposition != RefreshBlocked || result.ExitCode != BlockedMutationExitCode || result.Failure != FailureBuildFailed {
		t.Fatalf("restart after failed build = %+v, want blocked build failure", result)
	}
	if calls.built != 1 || calls.execd != 0 {
		t.Fatalf("stale restart dispatched after build failure: %+v", calls)
	}
	if !strings.Contains(stderr.String(), "undefined: missingSymbol") || !strings.Contains(stderr.String(), "blocked command scenario restart") {
		t.Fatalf("blocked restart omitted operator-readable cause: %q", stderr.String())
	}
}

func TestFreshnessFailureBlocksResourceLifecycleCommands(t *testing.T) {
	commands := [][]string{
		{"resource", "start", "postgres"}, {"resource", "start", "help"},
		{"resource", "restart", "postgres"},
		{"resource", "stop", "postgres"},
		{"resource", "start-all"},
		{"resource", "stop-all"},
		{"--json", "resource", "stop", "postgres"},
	}
	for _, args := range commands {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			var stderr bytes.Buffer
			result := freshnessFailure(args, &stderr, FailureBuildFailed)
			if result.Disposition != RefreshBlocked || result.ExitCode != BlockedMutationExitCode {
				t.Fatalf("resource lifecycle failure result = %+v, want blocked", result)
			}
			if !strings.Contains(stderr.String(), "no command was dispatched") || !strings.Contains(stderr.String(), "build_failed") {
				t.Fatalf("failure diagnostic = %q", stderr.String())
			}
		})
	}
}

func TestFreshnessFailureDispositionCoversEveryFailureCategory(t *testing.T) {
	reasons := []RefreshFailureReason{
		FailureSourceReceiptUnavailable,
		FailureBuildFailed,
		FailureLockTimeout,
		FailureOutputReceiptMismatch,
		FailureSourceChangedDuringBuild,
		FailureLaunchFailed,
		FailureActivationInProgress,
	}
	for _, reason := range reasons {
		t.Run(string(reason), func(t *testing.T) {
			var stderr bytes.Buffer
			result := freshnessFailure([]string{"resource", "stop", "postgres"}, &stderr, reason)
			if result.Disposition != RefreshBlocked || result.Failure != reason || result.ExitCode != BlockedMutationExitCode {
				t.Fatalf("failure result = %+v, want blocked %s", result, reason)
			}
			if !strings.Contains(stderr.String(), string(reason)) {
				t.Fatalf("failure category missing from diagnostic: %q", stderr.String())
			}
		})
	}
}

func TestBuildLockTimeoutIsClassifiedAndMeasured(t *testing.T) {
	root := t.TempDir()
	local := LocalCLIPath(root)
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	heldRelease, err := platform.AcquireFileLockContext(context.Background(), local+".lock")
	if err != nil {
		t.Fatalf("hold refresh lock: %v", err)
	}
	defer heldRelease()

	started := time.Now()
	_, wait, err := acquireBuildLockWithTimeout(context.Background(), local, 40*time.Millisecond)
	elapsed := time.Since(started)
	if !errors.Is(err, ErrBuildLockTimeout) {
		t.Fatalf("lock error = %v, want classified timeout", err)
	}
	if elapsed < 30*time.Millisecond || !strings.Contains(err.Error(), "timed out after") {
		t.Fatalf("lock timeout did not report its bounded wait: elapsed=%s error=%v", elapsed, err)
	}
	if wait < 30*time.Millisecond {
		t.Fatalf("lock wait metric = %s, want the bounded wait duration", wait)
	}
	if got := refreshFailureFor(err); got != FailureLockTimeout {
		t.Fatalf("refresh failure = %q, want %q", got, FailureLockTimeout)
	}
}

func TestBuildLockSuccessfulWaitReportsContentionDuration(t *testing.T) {
	root := t.TempDir()
	local := LocalCLIPath(root)
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	heldRelease, err := platform.AcquireFileLockContext(context.Background(), local+".lock")
	if err != nil {
		t.Fatalf("hold refresh lock: %v", err)
	}
	releaseDone := make(chan struct{})
	go func() {
		time.Sleep(80 * time.Millisecond)
		heldRelease()
		close(releaseDone)
	}()

	_, wait, err := acquireBuildLockWithTimeout(context.Background(), local, time.Second)
	<-releaseDone
	if err != nil {
		t.Fatalf("acquire after contention: %v", err)
	}
	if wait < 60*time.Millisecond {
		t.Fatalf("successful lock wait = %s, want to observe contention", wait)
	}
}

func TestBuildLockCancellationIsNotClassifiedAsTimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, wait, err := acquireBuildLockWithTimeout(ctx, LocalCLIPath(t.TempDir()), time.Minute)
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrBuildLockTimeout) {
		t.Fatalf("canceled acquisition error = %v, wait=%s; want cancellation without timeout classification", err, wait)
	}
}

func TestRefreshLockTraceIsOptInAndOnlyReportsContentionOrWork(t *testing.T) {
	t.Setenv(EnvTrace, "")
	var stderr bytes.Buffer
	traceRefresh(&stderr, "build-lock", "acquired", time.Millisecond, 0)
	if stderr.Len() != 0 {
		t.Fatalf("uncontended startup emitted trace without opt-in: %q", stderr.String())
	}
	t.Setenv(EnvTrace, "1")
	traceRefresh(&stderr, "build-lock", "acquired", time.Millisecond, 0)
	if stderr.Len() != 0 {
		t.Fatalf("uncontended startup emitted trace with opt-in: %q", stderr.String())
	}
	traceRefresh(&stderr, "build-lock", "built", 125*time.Millisecond, 3*time.Second)
	if got := stderr.String(); !strings.Contains(got, "stage=build-lock outcome=built wait_ms=125 work_ms=3000") {
		t.Fatalf("contended build trace = %q, want timing and outcome", got)
	}
}

func TestRefreshContenderReusesWinnerAcrossProcessesAndHoldsLockUntilStart(t *testing.T) {
	root := t.TempDir()
	local := LocalCLIPath(root)
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	release, err := platform.AcquireFileLockContext(context.Background(), local+".lock")
	if err != nil {
		t.Fatal(err)
	}
	locked := true
	defer func() {
		if locked {
			release()
		}
	}()

	cmd := exec.Command(os.Args[0], "-test.run=^TestRefreshLockHelperProcess$")
	cmd.Env = append(os.Environ(), "VROOLI_REFRESH_LOCK_HELPER_ROOT="+root)
	for _, key := range []string{EnvDepth, EnvDisable, buildinfo.ArtifactModeEnvVar, "INVOCATION_ID", "NOTIFY_SOCKET", "JOURNAL_STREAM", "VROOLI_RUNTIME_SUPERVISOR", "VROOLI_LIFECYCLE_MANAGED", "LAUNCH_JOB_NAME", "XPC_SERVICE_NAME"} {
		cmd.Env = append(cmd.Env, key+"=")
	}
	var childOutput bytes.Buffer
	cmd.Stdout, cmd.Stderr = &childOutput, &childOutput
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)

	// Publish the winning receipt while the child is either waiting for the
	// lock or has just entered the published-receipt path. Both routes must
	// recheck under the lock and start the winner without rebuilding.
	winner := testExecutableBuildReceipt(t, "checkout")
	if err := os.WriteFile(local, []byte("winning CLI image"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := buildinfo.WriteExecutableBuildReceipt(local, winner); err != nil {
		t.Fatal(err)
	}
	release()
	locked = false
	if err := cmd.Wait(); err != nil {
		t.Fatalf("refresh contender failed: %v\n%s", err, childOutput.String())
	}

	result, err := os.ReadFile(filepath.Join(root, "refresh-helper-result"))
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != "reused-and-started" {
		t.Fatalf("cross-process refresh result = %q, want winner reuse with lock-held start", result)
	}
}

func TestRefreshLockHelperProcess(t *testing.T) {
	root := os.Getenv("VROOLI_REFRESH_LOCK_HELPER_ROOT")
	if root == "" {
		return
	}
	local := LocalCLIPath(root)
	requested := testExecutableBuildReceipt(t, "checkout")
	buildContextFn = func(context.Context, string) (buildinfo.GoBuildContext, error) { return requested.Context, nil }
	embeddedContextFingerprintFn = func() string { return testExecutableBuildReceipt(t, "old image").ContextFingerprint }
	activationActive = func() bool { return false }
	recoverRootBundleAtStartup = func(context.Context) (bool, error) { return false, nil }
	executablePath = func() (string, error) { return "/usr/local/bin/vrooli", nil }
	buildLocalCLI = func(context.Context, string, string) error {
		_ = os.WriteFile(filepath.Join(root, "refresh-helper-result"), []byte("unexpected rebuild"), 0o600)
		return errors.New("winner should have been reused")
	}
	runRefreshedCLI = func(_ string, _ []string, _ io.Writer, _ string, onStarted func()) (int, bool, error) {
		probeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		_, err := platform.AcquireFileLockContext(probeCtx, local+".lock")
		cancel()
		if err == nil {
			return 0, false, errors.New("refresh lock was released before child start")
		}
		if onStarted != nil {
			onStarted()
		}
		probeCtx, cancel = context.WithTimeout(context.Background(), time.Second)
		unlock, err := platform.AcquireFileLockContext(probeCtx, local+".lock")
		cancel()
		if err != nil {
			return 0, false, fmt.Errorf("refresh lock remained held after child start: %w", err)
		}
		unlock()
		if err := os.WriteFile(filepath.Join(root, "refresh-helper-result"), []byte("reused-and-started"), 0o600); err != nil {
			return 0, false, err
		}
		return 0, true, nil
	}
	result := MaybeReexec(context.Background(), root, []string{"scenario", "start", "web-console"}, io.Discard)
	if result.Disposition != RefreshReexecuted {
		t.Fatalf("helper refresh result = %+v", result)
	}
}

func TestMaybeReexecLaunchesCapturedBuildWhenCheckoutChangesAfterSnapshot(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	installedProcess(calls)
	root := t.TempDir()
	wantedReceipt := testExecutableBuildReceipt(t, "checkout")
	changedContext := testExecutableBuildReceipt(t, "changed").Context
	changed := false
	buildContextFn = func(context.Context, string) (buildinfo.GoBuildContext, error) {
		if changed {
			return changedContext, nil
		}
		return wantedReceipt.Context, nil
	}
	buildLocalCLI = func(_ context.Context, _, output string) error {
		calls.built++
		if err := os.WriteFile(output, []byte("fixture executable"), 0o755); err != nil {
			return err
		}
		if err := buildinfo.WriteExecutableBuildReceipt(output, wantedReceipt); err != nil {
			return err
		}
		changed = true
		return nil
	}
	var stderr bytes.Buffer
	result := MaybeReexec(context.Background(), root, []string{"scenario", "restart", "web-console"}, &stderr)
	if result.Disposition != RefreshReexecuted {
		t.Fatalf("restart after live source mutation = %+v, want captured build re-execution", result)
	}
	if calls.built != 1 || calls.execd != 1 {
		t.Fatalf("captured build was not dispatched once: %+v", calls)
	}
	if stderr.Len() != 0 {
		t.Fatalf("post-snapshot workspace edit produced a refresh warning: %q", stderr.String())
	}
}

func TestMaybeReexecLeavesUnpublishedSnapshotSelectionToBuilder(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	installedProcess(calls)
	wanted := testExecutableBuildReceipt(t, "checkout").Context
	contextResolutions := 0
	buildContextFn = func(context.Context, string) (buildinfo.GoBuildContext, error) {
		contextResolutions++
		return wanted, nil
	}
	var stderr bytes.Buffer
	startedAt := time.Now()
	result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "restart", "web-console"}, &stderr)
	elapsed := time.Since(startedAt)
	if result.Disposition != RefreshReexecuted || calls.built != 1 || calls.execd != 1 {
		t.Fatalf("stable-context refresh = %+v calls=%+v", result, calls)
	}
	if contextResolutions != 1 {
		t.Fatalf("compiler context resolutions = %d, want only the initial check before the builder captures its own snapshot", contextResolutions)
	}
	t.Logf("fake-build refresh elapsed=%s compiler-context-resolutions=%d", elapsed, contextResolutions)
}

func TestFreshnessFailureAllowsOnlyExplicitReadOnlyQueries(t *testing.T) {
	allowed := [][]string{
		{"status"}, {"guard-mode", "list"}, {"guard-mode", "audit"},
		{"scenario", "status"}, {"--json", "scenario", "list"}, {"scenario", "freshness"},
		{"scenario", "port", "research-desk", "API_PORT"},
		{"scenario", "inspect", "web-console"}, {"resource", "list"}, {"resource", "status", "postgres"},
		{"resource", "logs", "postgres"}, {"resource", "info", "postgres"}, {"resource", "blueprint", "list"},
		{"mcp", "inventory"}, {"--json", "mcp", "show", "gsc"}, {"resource", "mcp", "status"},
	}
	for _, args := range allowed {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			result := freshnessFailure(args, io.Discard, FailureBuildFailed)
			if result.Disposition != RefreshContinue || result.Failure != FailureBuildFailed {
				t.Fatalf("read-only fallback result = %+v", result)
			}
		})
	}
	blocked := [][]string{
		{"ux", "capture"}, {"ux", "check", "live-contract"}, {"ux", "corrections", "ack"},
		{"ux", "check", "regions-write"}, {"ux", "check", "packet", "regions"},
		{"guard-mode", "enable"}, {"guard-mode", "disable"}, {"guard-mode", "apply-answer"},
		{"resource", "install", "postgres"}, {"resource", "unknown-future-command"}, {"future", "read-only"},
		{"mcp", "update-check", "gsc"}, {"mcp", "status", "--check-updates"},
		{"--json", "mcp", "inventory", "--check-updates"}, {"resource", "mcp", "update-check", "gsc"},
		{"resource", "mcp", "status", "--check-updates"},
	}
	for _, args := range blocked {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			result := freshnessFailure(args, io.Discard, FailureBuildFailed)
			if result.Disposition != RefreshBlocked {
				t.Fatalf("non-allowlisted command continued: %+v", result)
			}
		})
	}
}

func TestMaybeReexecBlocksLifecycleMutationWhenBuiltReceiptMismatches(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	installedProcess(calls)
	previousBuild := buildLocalCLI
	buildLocalCLI = func(_ context.Context, _, output string) error {
		calls.built++
		if err := os.WriteFile(output, []byte("fixture executable"), 0o755); err != nil {
			return err
		}
		return os.WriteFile(output+".fp", []byte(testFingerprint("wrong")+"\n"), 0o644)
	}
	t.Cleanup(func() { buildLocalCLI = previousBuild })
	var stderr bytes.Buffer
	result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "restart", "web-console"}, &stderr)
	if result.Disposition != RefreshBlocked || result.Failure != FailureOutputReceiptMismatch {
		t.Fatalf("restart after receipt mismatch = %+v, want receipt mismatch block", result)
	}
	if calls.built != 1 || calls.execd != 0 {
		t.Fatalf("mismatched build was dispatched: %+v", calls)
	}
	if !strings.Contains(stderr.String(), "output_receipt_mismatch") {
		t.Fatalf("receipt mismatch was not classified for the operator: %q", stderr.String())
	}
}

func TestMaybeReexecBlocksLifecycleMutationWhenRefreshedCLIWillNotLaunch(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	installedProcess(calls)
	previous := runRefreshedCLI
	runRefreshedCLI = func(string, []string, io.Writer, string, func()) (int, bool, error) {
		calls.execd++
		return 0, false, nil
	}
	t.Cleanup(func() { runRefreshedCLI = previous })
	var stderr bytes.Buffer
	result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "restart", "web-console"}, &stderr)
	if result.Disposition != RefreshBlocked || result.Failure != FailureLaunchFailed {
		t.Fatalf("restart after launch failure = %+v, want launch failure block", result)
	}
	if calls.execd != 1 {
		t.Fatalf("refreshed executable launch attempts = %d, want 1", calls.execd)
	}
}

func TestMaybeReexecRefreshesSilently(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	installedProcess(calls)
	root := t.TempDir()
	var stderr bytes.Buffer
	if result := MaybeReexec(context.Background(), root, []string{"scenario", "restart", "web-console"}, &stderr); result.Disposition != RefreshReexecuted {
		t.Fatal("a stale build was not refreshed")
	}
	if calls.built != 1 || calls.execd != 1 {
		t.Fatalf("refresh did not build and exec once: %+v", calls)
	}
	if stderr.Len() != 0 {
		t.Fatalf("successful automatic refresh printed freshness output: %q", stderr.String())
	}
}

func TestMaybeReexecSkipsCompilerRefreshForReadOnlyQueries(t *testing.T) {
	for _, args := range [][]string{
		{"scenario", "port", "research-desk", "API_PORT"},
		{"runtime", "executor-scope", "--json"},
		{"ux", "check", "regions", "View.tsx", "--all", "--json"},
		{"ux", "check", "regions", "View.tsx", "Reader", "preview.tsx", "readOnly"},
	} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			calls := stubRefresh(t, "checkout", "embedded", nil)
			installedProcess(calls)
			buildContextFn = func(context.Context, string) (buildinfo.GoBuildContext, error) {
				t.Fatal("read-only query scanned compiler inputs")
				return buildinfo.GoBuildContext{}, nil
			}
			result := MaybeReexec(context.Background(), t.TempDir(), args, io.Discard)
			if result.Disposition != RefreshContinue || calls.built != 0 || calls.execd != 0 {
				t.Fatalf("unexpected compiler refresh: result=%+v calls=%+v", result, calls)
			}
		})
	}
}

func TestReadOnlyMCPInventorySkipsFreshnessScanButWritesDoNot(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{name: "root inventory", args: []string{"mcp", "inventory"}, want: true},
		{name: "root status with update receipts", args: []string{"mcp", "status", "--check-updates"}, want: false},
		{name: "resource alias", args: []string{"resource", "mcp", "inventory"}, want: true},
		{name: "root update check writes receipt", args: []string{"mcp", "update-check", "gsc"}, want: false},
		{name: "resource update check writes receipt", args: []string{"resource", "mcp", "update-check", "gsc"}, want: false},
		{name: "protocol probe starts process", args: []string{"mcp", "probe", "gsc"}, want: false},
		{name: "enable mutates catalog", args: []string{"mcp", "enable", "gsc"}, want: false},
		{name: "resource disable mutates catalog", args: []string{"resource", "mcp", "disable", "gsc"}, want: false},
		{name: "remove mutates catalog", args: []string{"mcp", "remove", "custom"}, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isReadOnlyCommand(test.args); got != test.want {
				t.Fatalf("isReadOnlyCommand(%v) = %t, want %t", test.args, got, test.want)
			}
		})
	}
}

// A published build for the same surface must not be rebuilt again; otherwise
// every invocation of the installed image would pay for a build.
func TestMaybeReexecReusesAPublishedBuildWithoutBuilding(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	installedProcess(calls)
	root := t.TempDir()
	local := LocalCLIPath(root)
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte("fixture executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := buildinfo.WriteExecutableBuildReceipt(local, testExecutableBuildReceipt(t, "checkout")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(local + ".fp"); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if result := MaybeReexec(context.Background(), root, []string{"scenario", "restart", "web-console"}, &stderr); result.Disposition != RefreshReexecuted {
		t.Fatal("a published build was not used")
	}
	if calls.built != 0 || calls.execd != 1 {
		t.Fatalf("a published build was rebuilt: %+v", calls)
	}
	if stderr.Len() != 0 {
		t.Fatalf("reusing a published build was noisy: %q", stderr.String())
	}
}

func TestMaybeReexecMigratesLegacySourceOnlySidecarOnce(t *testing.T) {
	calls := stubRefresh(t, "checkout", "older-build", nil)
	installedProcess(calls)
	root := t.TempDir()
	local := LocalCLIPath(root)
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte("legacy executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local+".fp", []byte(testFingerprint("checkout")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	result := MaybeReexec(context.Background(), root, []string{"scenario", "restart", "web-console"}, &stderr)
	if result.Disposition != RefreshReexecuted || calls.built != 1 || calls.execd != 1 {
		t.Fatalf("legacy sidecar migration result=%+v calls=%+v", result, calls)
	}
	wanted := testExecutableBuildReceipt(t, "checkout")
	if !buildinfo.SidecarMatchesExecutableBuildReceipt(local, wanted) {
		t.Fatal("legacy sidecar was not replaced by the current context receipt")
	}
}

func TestPublishedReceiptMustMatchExecutableFreshness(t *testing.T) {
	local := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(local, []byte("fixture executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	wanted := testExecutableBuildReceipt(t, "wanted")
	older := testExecutableBuildReceipt(t, "older")
	if err := buildinfo.WriteExecutableBuildReceipt(local, wanted); err != nil {
		t.Fatal(err)
	}
	if publishedFingerprint(local) != wanted.ContextFingerprint {
		t.Fatal("matching source receipt was not accepted")
	}
	if publishedFingerprint(local) == older.ContextFingerprint {
		t.Fatal("a stale source receipt was accepted")
	}
}

func TestMaybeReexecNeverRefreshesDuringActivation(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	installedProcess(calls)
	calls.activation = true
	var stderr bytes.Buffer
	if result := MaybeReexec(context.Background(), t.TempDir(), []string{"status"}, &stderr); result.Disposition == RefreshReexecuted {
		t.Fatal("a refresh ran during a root activation")
	}
	if calls.built != 0 {
		t.Fatal("a refresh built during a root activation")
	}
	result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "restart", "demo"}, &stderr)
	if result.Disposition != RefreshBlocked || result.Failure != FailureActivationInProgress || calls.execd != 0 {
		t.Fatalf("mutating command escaped the active-root guard: result=%+v calls=%+v stderr=%q", result, calls, stderr.String())
	}
}

func TestMaybeReexecRejectsLegacyDepthAndHonoursKillSwitch(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	installedProcess(calls)
	t.Setenv(EnvDepth, "1")
	if result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "restart", "demo"}, &bytes.Buffer{}); result.Disposition != RefreshReexecuted {
		t.Fatalf("legacy depth value bypassed freshness: %+v", result)
	}
	t.Setenv(EnvDepth, "")
	t.Setenv(EnvDisable, "0")
	if result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "restart", "demo"}, &bytes.Buffer{}); result.Disposition == RefreshReexecuted {
		t.Fatal("the kill switch was ignored")
	}
	if calls.built != 1 {
		t.Fatalf("legacy depth did not refresh exactly once before the opt-out: %+v", calls)
	}
}

func TestSkipForCommandAllowsOnlySafeQueriesAndHelp(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"version"},
		{"--version"},
		{"--help"},
		{"-h"},
		{"help"},
		{"completion"},
		{"scenario", "list", "--help"},
	} {
		if !skipForCommand(args) {
			t.Fatalf("refused to skip %v", args)
		}
	}
	for _, args := range [][]string{
		{"status"}, {"agent", "list"}, {"--json", "status"}, {"scenario", "list"}, {"hygiene", "report"},
		{"build"}, {"install"}, {"develop"}, {"setup"}, {"__privilege-broker"},
		{"runtime", "supervisor", "run"}, {"runtime", "watchdog"},
		{"runtime", "update", "apply"}, {"runtime", "update", "retry"}, {"runtime", "update", "enroll"},
		{"runtime", "update", "disable"}, {"runtime", "update", "reconcile"}, {"runtime", "update", "rebaseline"},
		{"agent", "launch", "opencode"}, {"agent", "exec", "run"}, {"agent", "review"}, {"watchdog", "run"},
		{"resource", "start", "postgres"},
	} {
		if skipForCommand(args) {
			t.Fatalf("skipped %v", args)
		}
	}
}

func TestStaleMutatingAndSelfBuildingCommandsCannotBypassFreshness(t *testing.T) {
	commands := [][]string{
		{"build"}, {"develop"}, {"setup"}, {"install"},
		{"runtime", "update", "apply"}, {"runtime", "update", "retry"},
		{"runtime", "update", "enroll"}, {"runtime", "update", "disable"},
		{"runtime", "update", "reconcile"}, {"runtime", "update", "rebaseline"},
		{"__setup-privilege-session"}, {"__vrooli-openrgb-native-capsule", "/tmp/capsule"},
		{"--native-supervisor-definition", "/tmp/home", "/tmp/source", "/tmp/vrooli", "/tmp/log"},
		{platform.NativeSystemSupervisorVerb, "/tmp/native-system-supervisor.json"},
	}
	for _, args := range commands {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			calls := stubRefresh(t, "checkout", "embedded", errors.New("compiler: undefined: missingSymbol"))
			installedProcess(calls)
			t.Setenv(EnvDepth, "1") // An untrusted legacy token must not bypass the gate.
			var stderr bytes.Buffer
			result := MaybeReexec(context.Background(), t.TempDir(), args, &stderr)
			if result.Disposition != RefreshBlocked || result.Failure != FailureBuildFailed {
				t.Fatalf("stale mutation %v = %+v, want blocked build failure", args, result)
			}
			if calls.built != 1 || calls.execd != 0 {
				t.Fatalf("stale mutation %v bypassed freshness: %+v", args, calls)
			}
		})
	}
}

func TestMaybeReexecRepairsMissingPublishedCLIAndRetriesLaunchOnce(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	installedProcess(calls)
	previous := runRefreshedCLI
	attempts := 0
	runRefreshedCLI = func(local string, args []string, stderr io.Writer, fingerprint string, onStarted func()) (int, bool, error) {
		attempts++
		if attempts == 1 {
			if err := os.Remove(local); err != nil {
				return 0, false, err
			}
			return reexec(local, args, stderr, fingerprint, onStarted)
		}
		return 0, true, nil
	}
	t.Cleanup(func() { runRefreshedCLI = previous })
	var stderr bytes.Buffer
	result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "start", "web-console"}, &stderr)
	if result.Disposition != RefreshReexecuted || calls.built != 2 || attempts != 2 {
		t.Fatalf("missing refreshed executable was not repaired and retried once: result=%+v calls=%+v attempts=%d", result, calls, attempts)
	}
	if strings.Contains(stderr.String(), "freshness") || strings.Contains(stderr.String(), "refresh") {
		t.Fatalf("recovered transient failure leaked normal-path diagnostics: %q", stderr.String())
	}
}

func TestRefreshDepthRequiresMatchingContextTokenAndEmbeddedIdentity(t *testing.T) {
	t.Run("spoofed legacy token still refreshes stale executable", func(t *testing.T) {
		calls := stubRefresh(t, "checkout", "embedded", nil)
		installedProcess(calls)
		t.Setenv(EnvDepth, "1")
		result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "start", "demo"}, &bytes.Buffer{})
		if result.Disposition != RefreshReexecuted || calls.built != 1 || calls.execd != 1 {
			t.Fatalf("legacy depth token bypassed refresh: result=%+v calls=%+v", result, calls)
		}
	})
	t.Run("matching context token prevents recursive refresh", func(t *testing.T) {
		calls := stubRefresh(t, "checkout", "checkout", nil)
		installedProcess(calls)
		receipt := testExecutableBuildReceipt(t, "checkout")
		t.Setenv(EnvDepth, receipt.ContextFingerprint)
		result := MaybeReexec(context.Background(), t.TempDir(), []string{"runtime", "update", "apply"}, &bytes.Buffer{})
		if result.Disposition != RefreshContinue || calls.built != 0 || calls.execd != 0 {
			t.Fatalf("matching reexec token triggered another refresh: result=%+v calls=%+v", result, calls)
		}
	})
	t.Run("valid but stale inherited token triggers a verified refresh", func(t *testing.T) {
		calls := stubRefresh(t, "checkout", "embedded", nil)
		installedProcess(calls)
		stale := testExecutableBuildReceipt(t, "older checkout")
		t.Setenv(EnvDepth, stale.ContextFingerprint)
		result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "start", "demo"}, &bytes.Buffer{})
		if result.Disposition != RefreshReexecuted || calls.built != 1 || calls.execd != 1 {
			t.Fatalf("stale inherited context token did not self-heal through a verified refresh: result=%+v calls=%+v", result, calls)
		}
	})
	t.Run("matching token with mismatched inherited image triggers a verified refresh", func(t *testing.T) {
		calls := stubRefresh(t, "checkout", "embedded", nil)
		installedProcess(calls)
		wanted := testExecutableBuildReceipt(t, "checkout")
		t.Setenv(EnvDepth, wanted.ContextFingerprint)
		result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "start", "demo"}, &bytes.Buffer{})
		if result.Disposition != RefreshReexecuted || calls.built != 1 || calls.execd != 1 {
			t.Fatalf("inherited token without matching embedded image did not trigger a verified refresh: result=%+v calls=%+v", result, calls)
		}
	})
}

func TestReexecDepthTokenCarriesRequestedContextFingerprint(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	installedProcess(calls)
	wanted := testExecutableBuildReceipt(t, "checkout").ContextFingerprint
	var launchedToken string
	previous := runRefreshedCLI
	runRefreshedCLI = func(_ string, _ []string, _ io.Writer, fingerprint string, _ func()) (int, bool, error) {
		launchedToken = fingerprint
		return 0, true, nil
	}
	t.Cleanup(func() { runRefreshedCLI = previous })
	result := MaybeReexec(context.Background(), t.TempDir(), []string{"scenario", "start", "demo"}, &bytes.Buffer{})
	if result.Disposition != RefreshReexecuted || launchedToken != wanted {
		t.Fatalf("reexec token = %q, result=%+v; want requested context %q", launchedToken, result, wanted)
	}
}

func TestWithRefreshDepthReplacesCallerSuppliedToken(t *testing.T) {
	got := withRefreshDepth([]string{"A=1", EnvDepth + "=caller", "B=2", EnvDepth + "=legacy"}, "context-fingerprint")
	count := 0
	for _, entry := range got {
		if strings.HasPrefix(entry, EnvDepth+"=") {
			count++
			if entry != EnvDepth+"=context-fingerprint" {
				t.Fatalf("refresh depth entry = %q", entry)
			}
		}
	}
	if count != 1 {
		t.Fatalf("refresh depth entry count = %d, environment = %v", count, got)
	}
}

func TestCurrentLocalPathWithStaleMappedCodeReexecutesFreshPublishedImage(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	root := t.TempDir()
	local := LocalCLIPath(root)
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte("fresh image"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := buildinfo.WriteExecutableBuildReceipt(local, testExecutableBuildReceipt(t, "checkout")); err != nil {
		t.Fatal(err)
	}
	calls.execPath = local
	var stderr bytes.Buffer
	result := MaybeReexec(context.Background(), root, []string{"scenario", "start", "demo"}, &stderr)
	if result.Disposition != RefreshReexecuted || calls.built != 0 || calls.execd != 1 {
		t.Fatalf("fresh receipt with old mapped code result=%+v calls=%+v stderr=%q", result, calls, stderr.String())
	}
}

// A service manager marks its children. Re-executing one replaces the image its
// unit identifies as the MainPID's image, which is exactly the condition a root
// transition's verification refuses.
func TestServiceContextIsNeverRefreshed(t *testing.T) {
	calls := stubRefresh(t, "checkout", "embedded", nil)
	calls.execPath = "/usr/local/bin/vrooli"
	for _, key := range []string{"INVOCATION_ID", "NOTIFY_SOCKET", "JOURNAL_STREAM", "VROOLI_RUNTIME_SUPERVISOR", "VROOLI_LIFECYCLE_MANAGED", "LAUNCH_JOB_NAME", "XPC_SERVICE_NAME"} {
		t.Run(key, func(t *testing.T) {
			value := "set"
			if key == "VROOLI_LIFECYCLE_MANAGED" {
				value = "true"
			}
			t.Setenv(key, value)
			var stderr bytes.Buffer
			if result := MaybeReexec(context.Background(), t.TempDir(), []string{"status"}, &stderr); result.Disposition == RefreshReexecuted {
				t.Fatalf("%s: a service process re-executed", key)
			}
			if calls.built != 0 {
				t.Fatalf("%s: a service process built a new CLI", key)
			}
		})
	}
}

// BenchmarkPublishedRefresh isolates real filesystem, receipt and lock costs
// from compiler input discovery and child process startup.
func BenchmarkPublishedRefresh(b *testing.B) {
	for _, embedded := range []string{"current", "old"} {
		b.Run(embedded, func(b *testing.B) {
			calls := stubRefresh(b, "current", embedded, nil)
			root := b.TempDir()
			local := LocalCLIPath(root)
			if err := os.MkdirAll(filepath.Dir(local), 0755); err != nil {
				b.Fatal(err)
			}
			if err := buildLocalCLI(b.Context(), root, local); err != nil {
				b.Fatal(err)
			}
			calls.execPath = local
			fingerprint := embeddedContextFingerprintFn()
			embeddedContextFingerprintFn = func() string { return fingerprint }
			expected := RefreshContinue
			if embedded == "old" {
				expected = RefreshReexecuted
			}
			b.ReportAllocs()
			for b.Loop() {
				if result := MaybeReexec(b.Context(), root, []string{"scenario", "restart", "demo"}, io.Discard); result.Disposition != expected {
					b.Fatal(result)
				}
			}
			if calls.built != 1 {
				b.Fatal("unexpected rebuild")
			}
		})
	}
}

func TestChangedPublicationRechecksCheckoutBeforeReuse(t *testing.T) {
	calls := stubRefresh(t, "winner", "old", nil)
	root := t.TempDir()
	local := LocalCLIPath(root)
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := buildLocalCLI(t.Context(), root, local); err != nil {
		t.Fatal(err)
	}
	initial := testExecutableBuildReceipt(t, "initial").ContextFingerprint
	winner := testExecutableBuildReceipt(t, "winner").ContextFingerprint
	got, release, err := buildUnderLock(t.Context(), root, local, "", initial, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if got != winner || calls.built != 1 {
		t.Fatalf("wanted winner reuse, got %q, builds %d", got, calls.built)
	}
}

func TestCurrentInstalledImageNeedsNoReexecWithMatchingPublication(t *testing.T) {
	calls := stubRefresh(t, "current", "current", nil)
	installedProcess(calls)
	root := t.TempDir()
	local := LocalCLIPath(root)
	if err := os.MkdirAll(filepath.Dir(local), 0755); err != nil {
		t.Fatal(err)
	}
	if err := buildLocalCLI(t.Context(), root, local); err != nil {
		t.Fatal(err)
	}
	result := MaybeReexec(t.Context(), root, []string{"scenario", "restart", "demo"}, io.Discard)
	if result.Disposition != RefreshContinue || !CurrentProcessVerified() || calls.execd != 0 || calls.built != 1 {
		t.Fatalf("current installed image did unnecessary work: %+v calls=%+v", result, calls)
	}
}

func TestWrongTargetPublicationCannotLaunch(t *testing.T) {
	calls := stubRefresh(t, "current", "old", nil)
	installedProcess(calls)
	receipt := testExecutableBuildReceipt(t, "current")
	receipt.Context.Target = "./cmd/other"
	var err error
	receipt.ContextFingerprint, err = receipt.Context.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	buildLocalCLI = func(_ context.Context, _, local string) error {
		if err := os.WriteFile(local, []byte("fixture"), 0755); err != nil {
			return err
		}
		return buildinfo.WriteExecutableBuildReceipt(local, receipt)
	}
	result := MaybeReexec(t.Context(), t.TempDir(), []string{"scenario", "restart", "demo"}, io.Discard)
	if result.Failure != FailureOutputReceiptMismatch || calls.execd != 0 {
		t.Fatalf("wrong-target receipt escaped verification: %+v calls=%+v", result, calls)
	}
}

// BenchmarkUnpublishedRefresh measures checkout discovery before compilation.
// Resolve real inputs but isolate the fake builder and its output in a temp dir.

func BenchmarkUnpublishedRefresh(b *testing.B) {
	calls := stubRefresh(b, "current", "old", nil)
	installedProcess(calls)
	root, err := filepath.Abs("../..")
	if err != nil {
		b.Fatal(err)
	}
	buildContextFn = func(context.Context, string) (buildinfo.GoBuildContext, error) {
		return setup.ComputeLocalCLIContext(root)
	}
	fakeRoot := b.TempDir()
	for b.Loop() {
		result := MaybeReexec(b.Context(), fakeRoot, []string{"scenario", "restart", "demo"}, os.Stderr)
		if result.Disposition != RefreshReexecuted {
			b.Fatal(result)
		}
		if err := os.Remove(LocalCLIPath(fakeRoot)); err != nil {
			b.Fatal(err)
		}
	}
}

func TestWaitingCallersReuseExactPublicationWithoutSerialSourceScans(t *testing.T) {
	calls := stubRefresh(t, "checkout", "old", nil)
	root := t.TempDir()
	local := LocalCLIPath(root)
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := buildLocalCLI(t.Context(), root, local); err != nil {
		t.Fatal(err)
	}
	wanted := testExecutableBuildReceipt(t, "checkout").ContextFingerprint
	buildContextFn = func(context.Context, string) (buildinfo.GoBuildContext, error) {
		t.Fatal("matching verified winner caused another source scan inside the lock")
		return buildinfo.GoBuildContext{}, nil
	}
	for range 8 {
		got, release, err := buildUnderLock(t.Context(), root, local, "", wanted, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		release()
		if got != wanted || calls.built != 1 {
			t.Fatalf("winner %q, builds %d", got, calls.built)
		}
	}
}

func TestCanceledCompilerReleasesBuildLockWithoutDispatch(t *testing.T) {
	calls := stubRefresh(t, "current", "old", nil)
	root := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	buildLocalCLI = func(buildCtx context.Context, _, _ string) error {
		if _, ok := buildCtx.Deadline(); !ok {
			t.Fatal("missing compiler deadline")
		}
		cancel()
		<-buildCtx.Done()
		return nil
	}
	result := MaybeReexec(ctx, root, []string{"scenario", "restart", "demo"}, io.Discard)
	if result.Disposition != RefreshBlocked || calls.execd != 0 {
		t.Fatalf("dispatch after cancellation: %+v", result)
	}
	release, _, err := acquireBuildLockWithTimeout(t.Context(), LocalCLIPath(root), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func TestAlternatingCompilerEnvironmentsRetainVerifiedWinners(t *testing.T) {
	calls := stubRefresh(t, "checkout", "old", nil)
	installedProcess(calls)
	root := t.TempDir()
	receipt := testExecutableBuildReceipt(t, "checkout")
	buildContextFn = func(context.Context, string) (buildinfo.GoBuildContext, error) { return receipt.Context, nil }
	buildLocalCLI = func(_ context.Context, _, path string) error {
		calls.built++
		if err := os.WriteFile(path, []byte("fixture"), 0755); err != nil {
			return err
		}
		return buildinfo.WriteExecutableBuildReceipt(path, receipt)
	}
	runRefreshedCLI = func(path string, _ []string, _ io.Writer, expected string, _ func()) (int, bool, error) {
		if !isCheckoutImage(LocalCLIPath(root), path) || expected != receipt.ContextFingerprint || publishedFingerprint(path) != expected {
			t.Fatalf("wrong environment at launch: %s", path)
		}
		return 0, true, nil
	}
	for i, env := range []string{"a", "b", "c", "d", "b", "a", "d", "c", "e", "e"} {
		receipt.Context.GoEnvironmentDigest = testFingerprint(env)
		var err error
		receipt.ContextFingerprint, err = receipt.Context.Fingerprint()
		if err != nil {
			t.Fatal(err)
		}
		result := MaybeReexec(t.Context(), root, []string{"scenario", "restart", "demo"}, io.Discard)
		if result.Disposition != RefreshReexecuted {
			t.Fatal(result)
		}
		if i == 7 && calls.built != 4 {
			t.Fatalf("repeated environments needed %d builds", calls.built)
		}
	}
	if calls.built != 5 {
		t.Fatalf("got %d builds for five environments", calls.built)
	}
	matches, err := filepath.Glob(filepath.Join(root, ".vrooli", "build", ".cli-env-*"))
	if err != nil || len(matches) != alternateSlots {
		t.Fatalf("unbounded slots %v: %v", matches, err)
	}
}
