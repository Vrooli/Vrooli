package buildinfo

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/coreactivation"
)

func TestStartupRecoveryReplaysFailedRestoredBundleAndClearsMutationFence(t *testing.T) {
	testStartupBundleReplay(t, false)
}

func TestInstalledStartupRecoveryFromLoginDirectory(t *testing.T) {
	// Runtime-home pinning is intentionally irreversible for the lifetime
	// of the process. Keep ordinary source-bound tests in the parent.
	const child = "VROOLI_TEST_INSTALLED_STARTUP_RECOVERY"
	if os.Getenv(child) == "1" {
		testStartupBundleReplay(t, true)
		return
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestInstalledStartupRecoveryFromLoginDirectory$")
	cmd.Env = append(os.Environ(), child+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("installed startup recovery: %v\n%s", err, out)
	}
}

func TestStartupRecoveryRefusesInvalidCompiledAuthorityEvenWithSource(t *testing.T) {
	_ = useTestRebuildHome(t)
	old := RuntimeHomeSnapshotBase64
	t.Cleanup(func() { RuntimeHomeSnapshotBase64 = old })
	RuntimeHomeSnapshotBase64 = "corrupted-build-authority"
	recovered, err := RecoverPendingEnrolledRootBundleAtStartup(t.Context())
	if recovered || err == nil || !strings.Contains(err.Error(), "compiled runtime-home authority") {
		t.Fatalf("invalid authority returned (%t, %v), want refusal before dispatch", recovered, err)
	}
}

func testStartupBundleReplay(t *testing.T, installed bool) {
	t.Helper()
	home := useTestRebuildHome(t)
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(bin, "vrooli")
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	prior := writeStagedBundle(t, buildContext, "prior", strings.Repeat("a", 64))
	candidate := writeStagedBundle(t, buildContext, "candidate", strings.Repeat("b", 64))
	if err := PublishExecutableBuildBundle(prior, destination); err != nil {
		t.Fatal(err)
	}
	snapshotDir, snapshotFiles, err := captureExecutableBuildBundle(destination)
	if err != nil {
		t.Fatal(err)
	}
	priorBytes := make([][]byte, len(snapshotFiles))
	for i, path := range snapshotFiles {
		if path == "" {
			continue
		}
		priorBytes[i], err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	update := RootUpdateResult{ID: strings.Repeat("c", 32)}
	update.CandidateSHA, err = fileSHA256(candidate)
	if err != nil {
		t.Fatal(err)
	}
	if err := BeginEnrolledBundleRestoreIntent(context.Background(), destination, snapshotDir, snapshotFiles, update); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", ".fp", ".build.json"} {
		if err := replaceManagedFile(candidate+suffix, destination+suffix); err != nil {
			t.Fatalf("install candidate slot %q: %v", suffix, err)
		}
	}
	if err := os.WriteFile(destination, priorBytes[0], 0o755); err != nil {
		t.Fatal(err)
	}
	priorSHA, err := fileSHA256(snapshotFiles[0])
	if err != nil {
		t.Fatal(err)
	}
	writeFailedRestoredActivationRecord(t, home, root, update.CandidateSHA, priorSHA)

	if installed {
		// A non-login SSH command starts in $HOME with neither source
		// variable. It must replay the complete journal before dispatch.
		_, encoded, ok := strings.Cut(mustRuntimeHomeBuildFlag(t, root), "=")
		if !ok {
			t.Fatal("governed build omitted runtime-home authority")
		}
		RuntimeHomeSnapshotBase64 = encoded
		t.Setenv(SourceRootEnvVar, "")
		t.Setenv(SourceRootFallbackEnvVar, "")
		t.Chdir(home)
	}
	recovered, err := RecoverPendingEnrolledRootBundleAtStartup(context.Background())
	if err != nil || !recovered {
		t.Fatalf("startup bundle recovery = %t (%v), want exact FailedRestored replay", recovered, err)
	}
	for i, suffix := range []string{"", ".fp", ".build.json"} {
		got, err := os.ReadFile(destination + suffix)
		if err != nil || string(got) != string(priorBytes[i]) {
			t.Fatalf("restored bundle slot %q = %q (%v), want %q", suffix, got, err, priorBytes[i])
		}
	}
	if err := GuardRootBundleRestoreWorkflow(context.Background(), destination); err != nil {
		t.Fatalf("successful startup replay left a permanent mutation fence: %v", err)
	}
	if _, err := os.Stat(snapshotDir); !os.IsNotExist(err) {
		t.Fatalf("saved prior snapshot remains after startup recovery: %v", err)
	}
	if recovered, err := RecoverPendingEnrolledRootBundleAtStartup(context.Background()); err != nil || recovered {
		t.Fatalf("ordinary retry still recovered a journal: %t (%v), want no pending recovery", recovered, err)
	}
}

func TestStartupRecoveryHasNoFailureForHomeWithoutRootBin(t *testing.T) {
	_ = useTestRebuildHome(t)
	recovered, err := RecoverPendingEnrolledRootBundleAtStartup(context.Background())
	if err != nil || recovered {
		t.Fatalf("startup recovery without a root bin = %t (%v), want ordinary no-op", recovered, err)
	}
}

func writeFailedRestoredActivationRecord(t *testing.T, home, sourceRoot, candidateSHA, priorSHA string) {
	t.Helper()
	store, err := coreactivation.NewStore(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store.Directory(), 0o700); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("c", 32)
	spec := platform.OperationSpec{
		Path: filepath.Join(home, "vrooli-watchdog"), Dir: home,
		Args: []string{"--core-update-execute", id}, Env: []string{},
		Limits: platform.OperationLimits{MemoryMaxBytes: 128 << 20, TasksMax: 16, CPUWeight: 10, WallTime: time.Minute},
	}
	intent, err := platform.NewOperationIntent("core-activation", id, spec)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	candidateBuild := strings.Repeat("d", 64)
	nativeOverrides, err := coreactivation.NativeOverridesDigest(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	record := coreactivation.Record{
		SchemaVersion: 1, ID: id, Home: home, SourceRoot: sourceRoot, Revision: 1,
		Phase: coreactivation.FailedRestored, Fence: coreactivation.Revoked,
		CandidateSHA: candidateSHA, CandidateBuild: candidateBuild,
		CandidateStateContract: strings.Repeat("e", 64), CandidateUnitSHA: strings.Repeat("f", 64),
		LayoutSHA: strings.Repeat("1", 64), WorkerSHA: strings.Repeat("2", 64),
		PriorSHA: priorSHA, PriorBuild: strings.Repeat("3", 64),
		PriorStateContract: strings.Repeat("4", 64), PriorUnitSHA: strings.Repeat("5", 64),
		PriorPID: 123, PriorIncarnation: "01234567-89ab-cdef-0123-456789abcdef:12345",
		PriorNativeInvocation: strings.Repeat("6", 32), NativeOverridesDigest: nativeOverrides,
		CreatedUnixNano: now.UnixNano(), DeadlineUnixNano: now.Add(time.Minute).UnixNano(),
		WorkerIntent: intent, FailureClass: "verification", RestorationRequired: true,
		FailedReleases: []string{candidateSHA}, FailedBuilds: []string{candidateBuild},
	}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.Directory(), "initialized"), []byte("vrooli-core-activation-store-v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.Directory(), "current.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, exists, err := store.Current(); err != nil || !exists {
		t.Fatalf("FailedRestored activation fixture invalid: exists=%t err=%v", exists, err)
	}
}
