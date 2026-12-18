//nolint:goconst // test data deliberately reuses stable path fixtures.
package buildinfo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/values"
)

func TestRebuildAndReexec_SerializesConcurrentRebuilds(t *testing.T) {
	_, _ = rebuildTestEnv(t)

	var (
		mu       sync.Mutex
		inFlight int
		maxSeen  int
		calls    int
	)
	goBuildFn = func(spec shell.Spec) error {
		args := spec.Args
		mu.Lock()
		inFlight++
		if inFlight > maxSeen {
			maxSeen = inFlight
		}
		calls++
		mu.Unlock()
		// Hold the rebuild long enough for a sibling to contend on the lock.
		time.Sleep(40 * time.Millisecond)
		writeStubBinaryAt(args)
		mu.Lock()
		inFlight--
		mu.Unlock()
		return nil
	}
	execFn = func(argv0 string, argv []string, envv []string) error { return nil }

	const goroutines = 4
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			if err := RebuildAndReexec([]string{"scenario", "list"}); err != nil {
				t.Errorf("RebuildAndReexec: %v", err)
			}
		}()
	}
	wg.Wait()

	if maxSeen != 1 {
		t.Fatalf("flock failed to serialize: max concurrent rebuilds = %d, want 1", maxSeen)
	}
	if calls < 1 {
		t.Fatalf("expected at least one rebuild, got %d", calls)
	}
}

func TestRebuildAndReexecRepairsReceiptBundleWhenEmbeddedImageIsFresh(t *testing.T) {
	root, executable := rebuildTestEnv(t)
	temporaryRoot := t.TempDir()
	t.Setenv("TMPDIR", temporaryRoot)
	if err := os.WriteFile(executable, []byte("fresh embedded executable"), 0o755); err != nil {
		t.Fatal(err)
	}

	originalFingerprint := Fingerprint
	originalContextFingerprint := BuildContextFingerprint
	t.Cleanup(func() {
		Fingerprint = originalFingerprint
		BuildContextFingerprint = originalContextFingerprint
	})

	current, err := CurrentFingerprint()
	if err != nil {
		t.Fatalf("CurrentFingerprint: %v", err)
	}
	currentSource, err := NewExecutableFingerprintReceipt("vrooli", current)
	if err != nil {
		t.Fatal(err)
	}
	expectedReceipt, err := NewExecutableBuildReceipt(currentSource, testResolvedBuildContext(t, root, "./cmd/vrooli"))
	if err != nil {
		t.Fatal(err)
	}

	var buildCalls int
	goBuildFn = func(spec shell.Spec) error {
		args := spec.Args
		buildCalls++
		writeStubBinaryAt(args)
		return nil
	}
	execFn = func(argv0 string, argv []string, envv []string) error {
		entries, err := os.ReadDir(temporaryRoot)
		if err != nil {
			return err
		}
		if len(entries) != 0 {
			t.Fatalf("fresh self-rebuild left compiler temp inputs before exec: %v", entries)
		}
		return nil
	}

	// Simulate a coordinator having installed the exact fresh binary before
	// either sidecar was published. Fresh embedded identity repairs the bundle
	// atomically without compiling or dispatching with mismatched companions.
	Fingerprint = current
	BuildContextFingerprint = expectedReceipt.ContextFingerprint
	if err := RebuildAndReexec([]string{"scenario", "list"}); err != nil {
		t.Fatalf("RebuildAndReexec: %v", err)
	}
	if buildCalls != 0 {
		t.Fatalf("goBuildFn should not run when embedded matches current; calls=%d", buildCalls)
	}
	if !SidecarMatches(executable, current) {
		t.Fatal("fresh embedded executable did not receive its matching legacy sidecar")
	}
	if !SidecarMatchesExecutableBuildReceipt(executable, expectedReceipt) {
		t.Fatal("fresh embedded executable did not receive its matching v8 context receipt")
	}
	_ = executable
}

func TestRebuildAndReexecRecoversInterruptedBundleBeforeFreshnessFastPath(t *testing.T) {
	root, executable := rebuildTestEnv(t)
	current, err := CurrentFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	context := testResolvedBuildContext(t, root, "./cmd/vrooli")
	currentSource, err := NewExecutableFingerprintReceipt("vrooli", current)
	if err != nil {
		t.Fatal(err)
	}
	currentReceipt, err := NewExecutableBuildReceipt(currentSource, context)
	if err != nil {
		t.Fatal(err)
	}
	oldSource, err := NewExecutableFingerprintReceipt("vrooli", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	oldReceipt, err := NewExecutableBuildReceipt(oldSource, context)
	if err != nil {
		t.Fatal(err)
	}
	previous := writeStagedBundle(t, context, "previous", oldReceipt.SourceFingerprint)
	candidate := writeStagedBundle(t, context, "candidate", currentReceipt.SourceFingerprint)
	if err := WriteExecutableBuildReceipt(previous, oldReceipt); err != nil {
		t.Fatal(err)
	}
	if err := WriteExecutableBuildReceipt(candidate, currentReceipt); err != nil {
		t.Fatal(err)
	}
	if err := PublishExecutableBuildBundle(previous, executable); err != nil {
		t.Fatal(err)
	}
	previousBinary, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	previousFP, err := os.ReadFile(executable + ".fp")
	if err != nil {
		t.Fatal(err)
	}
	previousReceipt, err := os.ReadFile(VersionedBuildReceiptPath(executable))
	if err != nil {
		t.Fatal(err)
	}
	originalCheckpoint := distributionPublishCheckpoint
	t.Cleanup(func() { distributionPublishCheckpoint = originalCheckpoint })
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "publish:0" {
			return errors.New("simulated root publication process interruption")
		}
		return nil
	}
	if err := PublishExecutableBuildBundle(candidate, executable); err == nil || !strings.Contains(err.Error(), "simulated root publication process interruption") {
		t.Fatalf("interrupted candidate publication = %v", err)
	}
	distributionPublishCheckpoint = func(string) error { return nil }

	originalFingerprint, originalContext := Fingerprint, BuildContextFingerprint
	t.Cleanup(func() { Fingerprint, BuildContextFingerprint = originalFingerprint, originalContext })
	Fingerprint, BuildContextFingerprint = current, context.mustFingerprint(t)
	var buildCalls, execCalls int
	goBuildFn = func(shell.Spec) error { buildCalls++; return nil }
	execFn = func(string, []string, []string) error { execCalls++; return nil }
	err = RebuildAndReexec([]string{"scenario", "list"})
	if err == nil || !strings.Contains(err.Error(), "recovered an interrupted root executable bundle") {
		t.Fatalf("RebuildAndReexec after interrupted fresh candidate = %v, want explicit recovery disposition", err)
	}
	if buildCalls != 0 || execCalls != 0 {
		t.Fatalf("compiler/exec calls after rollback recovery = %d/%d, want both blocked", buildCalls, execCalls)
	}
	for path, want := range map[string][]byte{
		executable: previousBinary, executable + ".fp": previousFP,
		VersionedBuildReceiptPath(executable): previousReceipt,
	} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(want) {
			t.Fatalf("recovered prior bundle file %s = %q (%v), want %q", path, got, err, want)
		}
	}
	journalPath, err := executableBundleJournalPath(executable)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(journalPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("recovery journal remains after rollback: %v", err)
	}
}

func TestRebuildAndReexecSkipsWhenSiblingInstalledSidecar(t *testing.T) {
	root, executable := rebuildTestEnv(t)
	if err := os.WriteFile(executable, []byte("sibling executable"), 0o755); err != nil {
		t.Fatal(err)
	}

	originalFingerprint := Fingerprint
	originalContextFingerprint := BuildContextFingerprint
	t.Cleanup(func() {
		Fingerprint = originalFingerprint
		BuildContextFingerprint = originalContextFingerprint
	})

	current, err := CurrentFingerprint()
	if err != nil {
		t.Fatalf("CurrentFingerprint: %v", err)
	}
	source, err := NewExecutableFingerprintReceipt("vrooli", current)
	if err != nil {
		t.Fatal(err)
	}
	context := testResolvedBuildContext(t, root, "./cmd/vrooli")
	receipt, err := NewExecutableBuildReceipt(source, context)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteExecutableBuildReceipt(executable, receipt); err != nil {
		t.Fatalf("WriteExecutableBuildReceipt: %v", err)
	}

	var buildCalls int
	goBuildFn = func(spec shell.Spec) error {
		args := spec.Args
		buildCalls++
		writeStubBinaryAt(args)
		return nil
	}
	execFn = func(argv0 string, argv []string, envv []string) error { return nil }
	Fingerprint = "stale-sibling-process"

	if err := RebuildAndReexec([]string{"scenario", "list"}); err != nil {
		t.Fatalf("RebuildAndReexec: %v", err)
	}
	if buildCalls != 0 {
		t.Fatalf("goBuildFn should not run when a sibling installed a fresh binary; calls=%d", buildCalls)
	}
}

func testResolvedBuildContext(t *testing.T, root, target string) GoBuildContext {
	t.Helper()
	goCommand, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	environment := shell.ToolchainEnvironment(goCommand, os.Environ())
	invocation, err := ResolveGoToolchainInvocation(goCommand, environment)
	if err != nil {
		t.Fatal(err)
	}
	goCommand, environment = invocation.Command, invocation.Environment
	goEnvDir := t.TempDir()
	environment, err = PinGoEnvironmentConfig(context.Background(), root, goCommand, goEnvDir, environment)
	if err != nil {
		t.Fatal(err)
	}
	goRoot := invocation.GOROOT
	if goRoot == "" {
		settings, settingsErr := effectiveGoSettings(context.Background(), root, goCommand, environment, true)
		if settingsErr != nil {
			t.Fatal(settingsErr)
		}
		goRoot = settings["GOROOT"]
	}
	snapshot, err := CaptureExecutableCompilerInputSnapshot(context.Background(), root, "vrooli", GoCompilerInputOptions{
		Root: root, GoCommand: goCommand, GoCommandAuthorityPath: invocation.AuthorityPath, Environment: environment,
		Target: target, BuildFlags: []string{"-trimpath"}, IncludeRuntimeHomeAuthority: true,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	goCommand = CompilerSnapshotGoCommand(snapshot.Dir)
	environment = values.SetEnv(environment, "GOROOT", filepath.Join(snapshot.Dir, CapturedGoRootDir))
	environment = values.SetEnv(environment, "GOMODCACHE", filepath.Join(snapshot.Dir, CapturedModuleCacheDir))
	environment = RebindGoToolchainEnvironment(environment, goRoot, snapshot.Dir)
	goCommandAuthorityPath := ""
	if invocation.AuthorityPath != "" {
		goCommandAuthorityPath = CapturedGoLauncherPath(snapshot.Dir)
	}
	environment = shell.ToolchainEnvironment(goCommand, environment)
	buildContext, err := ResolveGoBuildContext(GoBuildContextOptions{
		Root: snapshot.Dir, GoCommand: goCommand, GoCommandAuthorityPath: goCommandAuthorityPath, Environment: environment,
		Target: target, BuildFlags: []string{"-trimpath"}, IncludeRuntimeHomeAuthority: true,
	})
	removeErr := snapshot.Remove(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if removeErr != nil {
		t.Fatal(removeErr)
	}
	return buildContext
}

func (c GoBuildContext) mustFingerprint(t *testing.T) string {
	t.Helper()
	fingerprint, err := c.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	return fingerprint
}

func TestRebuildAndReexec_AtomicRename(t *testing.T) {
	_, executable := rebuildTestEnv(t)

	buildDir := testRuntimeBuildDir(t)
	var tempPath string
	goBuildFn = func(spec shell.Spec) error {
		args := spec.Args
		writeStubBinaryAt(args)
		// Confirm `go build -o <args[i+1]>` targets runtime-home build space.
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-o" {
				tempPath = args[i+1]
				if filepath.Dir(tempPath) != buildDir || !strings.HasPrefix(filepath.Base(tempPath), rebuildTempPrefix) {
					t.Errorf("go build -o = %q, want %s/%s*", tempPath, buildDir, rebuildTempPrefix)
				}
			}
		}
		return nil
	}
	execFn = func(argv0 string, argv []string, envv []string) error { return nil }

	if err := RebuildAndReexec([]string{"scenario", "list"}); err != nil {
		t.Fatalf("RebuildAndReexec: %v", err)
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("temp file %s should be gone after rename, stat err=%v", tempPath, err)
	}
	contents, err := os.ReadFile(executable)
	if err != nil {
		t.Fatalf("read executable: %v", err)
	}
	if string(contents) != "stub-binary" {
		t.Fatalf("executable contents = %q, want stub-binary", contents)
	}
}

func TestRebuildAndReexecSweepsInterruptedBuildOrphan(t *testing.T) {
	_, _ = rebuildTestEnv(t)
	buildDir := testRuntimeBuildDir(t)
	orphan := filepath.Join(buildDir, rebuildTempPrefix+"interrupted")
	if err := os.WriteFile(orphan, []byte("partial"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * rebuildOrphanHorizon)
	if err := os.Chtimes(orphan, old, old); err != nil {
		t.Fatal(err)
	}
	goBuildFn = func(spec shell.Spec) error {
		args := spec.Args
		writeStubBinaryAt(args)
		return nil
	}
	execFn = func(argv0 string, argv []string, envv []string) error { return nil }

	if err := RebuildAndReexec([]string{"scenario", "list"}); err != nil {
		t.Fatalf("RebuildAndReexec: %v", err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("interrupted orphan survived next rebuild: %v", err)
	}
}

func TestSweepRebuildOrphansKeepsYoungFile(t *testing.T) {
	buildDir := t.TempDir()
	executable := filepath.Join(t.TempDir(), "vrooli")
	young := filepath.Join(buildDir, rebuildTempPrefix+"young")
	if err := os.WriteFile(young, []byte("active"), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Chtimes(young, now.Add(-rebuildOrphanHorizon/2), now.Add(-rebuildOrphanHorizon/2)); err != nil {
		t.Fatal(err)
	}
	if err := sweepRebuildOrphans(buildDir, executable, now); err != nil {
		t.Fatalf("sweepRebuildOrphans: %v", err)
	}
	if _, err := os.Stat(young); err != nil {
		t.Fatalf("young rebuild output removed: %v", err)
	}
}

func TestSweepRebuildOrphansProtectsLiveExecutableAndSidecar(t *testing.T) {
	buildDir := t.TempDir()
	executable := filepath.Join(t.TempDir(), "vrooli")
	for _, path := range []string{executable, executable + ".fp"} {
		if err := os.WriteFile(path, []byte("live"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	legacy := executable + ".tmp.12345"
	if err := os.WriteFile(legacy, []byte("orphan"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := sweepRebuildOrphans(buildDir, executable, time.Now()); err != nil {
		t.Fatalf("sweepRebuildOrphans: %v", err)
	}
	for _, path := range []string{executable, executable + ".fp"} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("protected path %s removed: %v", path, err)
		}
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy rebuild orphan survived sweep: %v", err)
	}
}

func TestRebuildAndReexec_LockReleasedOnBuildFailure(t *testing.T) {
	_, _ = rebuildTestEnv(t)

	goBuildFn = func(spec shell.Spec) error {
		return errors.New("synthetic build failure")
	}
	execFn = func(argv0 string, argv []string, envv []string) error { return nil }

	if err := RebuildAndReexec([]string{"scenario", "list"}); err == nil {
		t.Fatalf("expected build failure")
	}

	// A second caller must be able to acquire the lock immediately. If the
	// first caller leaked the flock, this would block forever; guard with a
	// timeout via channel.
	done := make(chan error, 1)
	goBuildFn = func(spec shell.Spec) error {
		return errors.New("synthetic build failure 2")
	}
	go func() { done <- RebuildAndReexec([]string{"scenario", "list"}) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("expected second build failure")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("second RebuildAndReexec blocked — lock not released on build failure")
	}
}

// =============================================================================
// Phase 4: sidecar fingerprint cache tests
// =============================================================================
