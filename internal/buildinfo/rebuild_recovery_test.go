//nolint:goconst // test data deliberately reuses stable path fixtures.
package buildinfo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/coreactivation"
	"github.com/vrooli/vrooli/internal/shell"
)

func TestRebuildAndReexecReceiptPublishFailureRestoresPriorBundle(t *testing.T) {
	root, executable := rebuildTestEnv(t)
	originalFingerprint, originalBuildContextFingerprint := Fingerprint, BuildContextFingerprint
	Fingerprint, BuildContextFingerprint = "stale-source", "stale-context"
	t.Cleanup(func() { Fingerprint, BuildContextFingerprint = originalFingerprint, originalBuildContextFingerprint })
	if err := os.WriteFile(executable, []byte("previous-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	previousSource, err := NewExecutableFingerprintReceipt("vrooli", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	previousContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	previousReceipt, err := NewExecutableBuildReceipt(previousSource, previousContext)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteExecutableBuildReceipt(executable, previousReceipt); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n// changed after prior receipt\n")
	previousBinary, _ := os.ReadFile(executable)
	previousFP, _ := os.ReadFile(executable + ".fp")
	previousBuild, _ := os.ReadFile(VersionedBuildReceiptPath(executable))
	goBuildFn = func(spec shell.Spec) error {
		for index, arg := range spec.Args {
			if arg == "-o" && index+1 < len(spec.Args) {
				return os.WriteFile(spec.Args[index+1], []byte("next-binary"), 0o755)
			}
		}
		return errors.New("build omitted output path")
	}
	execFn = func(string, []string, []string) error { return nil }
	originalPublish := distributionPublishFile
	t.Cleanup(func() { distributionPublishFile = originalPublish })
	distributionPublishFile = func(source, destination string) error {
		if destination == VersionedBuildReceiptPath(executable) {
			if err := os.WriteFile(destination, []byte("partial-next-receipt"), 0o600); err != nil {
				return err
			}
			return errors.New("injected self-rebuild receipt publication failure")
		}
		return replaceManagedFile(source, destination)
	}
	if err := RebuildAndReexec([]string{"scenario", "list"}); err == nil || !strings.Contains(err.Error(), "injected self-rebuild receipt publication failure") {
		t.Fatalf("RebuildAndReexec error = %v", err)
	}
	for path, want := range map[string][]byte{
		executable: previousBinary, executable + ".fp": previousFP,
		VersionedBuildReceiptPath(executable): previousBuild,
	} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(want) {
			t.Fatalf("prior bundle file %s = %q (%v), want %q", path, got, err, want)
		}
	}
}

func TestRebuildAndReexecEnrolledReceiptPublishFailureRestoresPriorBundle(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("enrolled root updates are Linux-only")
	}
	home := useTestRebuildHome(t)
	binDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := coreactivation.NewStore(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConfigureEnrollment(context.Background(), true, func(context.Context) (func(), error) { return func() {}, nil }); err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(binDir, "vrooli")
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")
	t.Setenv(BuildTargetEnvVar, "./cmd/vrooli")
	t.Setenv(ArtifactModeEnvVar, "")
	t.Setenv(RebuildLoopEnvVar, "")
	originalFingerprint, originalContext := Fingerprint, BuildContextFingerprint
	originalBuild, originalExec, originalExecutable := goBuildFn, execFn, executablePathFn
	originalVerifier := verifyEnrolledRootUpdateFn
	originalRequest, originalRollback, originalPublish := requestRootUpdateDetailedFn, requestVerifiedRootRollbackFn, distributionPublishFile
	t.Cleanup(func() {
		Fingerprint, BuildContextFingerprint = originalFingerprint, originalContext
		goBuildFn, execFn, executablePathFn = originalBuild, originalExec, originalExecutable
		requestRootUpdateDetailedFn, requestVerifiedRootRollbackFn, distributionPublishFile = originalRequest, originalRollback, originalPublish
		verifyEnrolledRootUpdateFn = originalVerifier
	})
	Fingerprint, BuildContextFingerprint = "stale-source", "stale-context"
	if err := os.WriteFile(executable, []byte("prior-root-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	previousSource, err := NewExecutableFingerprintReceipt("vrooli", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	previousContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	previousReceipt, err := NewExecutableBuildReceipt(previousSource, previousContext)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteExecutableBuildReceipt(executable, previousReceipt); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n// source changed after prior receipt\nfunc main() {}\n")
	previousBinary, _ := os.ReadFile(executable)
	previousFP, _ := os.ReadFile(executable + ".fp")
	previousBuildReceipt, _ := os.ReadFile(VersionedBuildReceiptPath(executable))
	executablePathFn = func() (string, error) { return executable, nil }
	buildCalled := false
	goBuildFn = func(spec shell.Spec) error {
		buildCalled = true
		for index, arg := range spec.Args {
			if arg == "-o" && index+1 < len(spec.Args) {
				candidate := spec.Args[index+1]
				if err := os.WriteFile(candidate, []byte("next-root-binary"), 0o755); err != nil {
					return err
				}
				return WriteSidecarFingerprint(candidate, strings.Repeat("b", 64))
			}
		}
		return errors.New("missing build output path")
	}
	coordinatorCalled := false
	updateID := strings.Repeat("c", 32)
	var coordinatorCandidateSHA string
	requestRootUpdateDetailedFn = func(_ context.Context, candidate, _ string) (RootUpdateResult, error) {
		coordinatorCalled = true
		data, err := os.ReadFile(candidate)
		if err != nil {
			return RootUpdateResult{}, err
		}
		coordinatorCandidateSHA, err = fileSHA256(candidate)
		if err != nil {
			return RootUpdateResult{}, err
		}
		if err := os.WriteFile(executable, data, 0o755); err != nil {
			return RootUpdateResult{}, err
		}
		return RootUpdateResult{ID: updateID, CandidateSHA: coordinatorCandidateSHA}, nil
	}
	verifyEnrolledRootUpdateFn = func(_ context.Context, _, currentExecutable string, update RootUpdateResult) error {
		if update.ID != updateID || update.CandidateSHA != coordinatorCandidateSHA {
			return fmt.Errorf("workflow update identity = %+v, want %s/%s", update, updateID, coordinatorCandidateSHA)
		}
		digest, err := fileSHA256(currentExecutable)
		if err != nil || digest != coordinatorCandidateSHA {
			return fmt.Errorf("workflow candidate digest = %s (%v), want %s", digest, err, coordinatorCandidateSHA)
		}
		return nil
	}
	rollbackCalled := false
	coordinatorRestoredPrior := false
	requestVerifiedRootRollbackFn = func(_ context.Context, update RootUpdateResult) error {
		rollbackCalled = true
		if update.ID != updateID || update.CandidateSHA != coordinatorCandidateSHA {
			return fmt.Errorf("rollback identity = %+v, want ID %s and candidate %s", update, updateID, coordinatorCandidateSHA)
		}
		if err := os.WriteFile(executable, previousBinary, 0o755); err != nil {
			return err
		}
		coordinatorRestoredPrior = true
		return nil
	}
	injectedReceiptFailure := false
	distributionPublishFile = func(source, destination string) error {
		if injectedReceiptFailure && !coordinatorRestoredPrior {
			return errors.New("caller attempted receipt restore before coordinator rollback")
		}
		if !injectedReceiptFailure && filepath.Base(destination) == filepath.Base(VersionedBuildReceiptPath(executable)) {
			injectedReceiptFailure = true
			if err := os.WriteFile(destination, []byte("partial-receipt"), 0o600); err != nil {
				return err
			}
			return errors.New("injected enrolled receipt publication failure")
		}
		return replaceManagedFile(source, destination)
	}
	execCalled := false
	execFn = func(string, []string, []string) error {
		execCalled = true
		return errors.New("unexpected candidate exec")
	}
	if currentHome, err := homeDirFn(); err != nil || currentHome != home {
		t.Fatalf("home resolver changed: home=%q err=%v want %q", currentHome, err, home)
	}
	if enrolled, err := EnrolledRootUpdate(executable); err != nil || !enrolled {
		t.Fatalf("canonical root did not observe enrollment before rebuild: enrolled=%t err=%v home=%s executable=%s", enrolled, err, home, executable)
	}
	if currentFingerprint, err := CurrentFingerprint(); err != nil || currentFingerprint == strings.Repeat("a", 64) || currentFingerprint == Fingerprint {
		t.Fatalf("fixture is unexpectedly fresh: fingerprint=%q err=%v embedded=%q", currentFingerprint, err, Fingerprint)
	}
	err = RebuildAndReexec([]string{"scenario", "list"})
	if err == nil || !strings.Contains(err.Error(), "restored prior executable bundle") || execCalled || !rollbackCalled || !coordinatorRestoredPrior {
		t.Fatalf("enrolled RebuildAndReexec error = %v (build=%t, coordinator=%t, rollback=%t, restored=%t, exec=%t), want coordinator-restored bundle failure before exec", err, buildCalled, coordinatorCalled, rollbackCalled, coordinatorRestoredPrior, execCalled)
	}
	for path, want := range map[string][]byte{
		executable: previousBinary, executable + ".fp": previousFP,
		VersionedBuildReceiptPath(executable): previousBuildReceipt,
	} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(want) {
			t.Fatalf("prior bundle file %s = %q (%v), want %q", path, got, err, want)
		}
	}
}

func TestFailedRootUpdateHandoffReconcilesUnsubmittedRestoreIntent(t *testing.T) {
	home := useTestRebuildHome(t)
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(bin, "vrooli")
	if err := os.WriteFile(destination, []byte("prior-root"), 0o755); err != nil {
		t.Fatal(err)
	}
	snapshotDir, snapshotFiles, err := captureExecutableBuildBundle(destination)
	if err != nil {
		t.Fatal(err)
	}
	candidateSHA := strings.Repeat("9", 64)
	if err := BeginEnrolledBundleRestoreCandidateIntent(context.Background(), destination, snapshotDir, snapshotFiles, candidateSHA); err != nil {
		t.Fatal(err)
	}
	if err := reconcileFailedRootUpdateHandoff(context.Background(), destination); err != nil {
		t.Fatalf("reconcile a coordinator request rejected before admission: %v", err)
	}
	journalPath, err := enrolledBundleRestoreJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(journalPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsubmitted restore journal remains after handoff failure reconciliation: %v", err)
	}
	if _, err := os.Stat(snapshotDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsubmitted prior bundle snapshot remains after handoff failure reconciliation: %v", err)
	}
}

func TestPreserveRootBinaryFallbackCopiesPriorExecutable(t *testing.T) {
	home := t.TempDir()
	executable := filepath.Join(home, ".vrooli", "bin", "vrooli")
	if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
		t.Fatal(err)
	}
	prior := []byte("prior control plane")
	if err := os.WriteFile(executable, prior, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := PreserveRootBinaryFallback(executable); err != nil {
		t.Fatalf("PreserveRootBinaryFallback: %v", err)
	}
	fallback := filepath.Join(home, ".vrooli", "libexec", "vrooli.previous")
	got, err := os.ReadFile(fallback)
	if err != nil {
		t.Fatalf("read fallback: %v", err)
	}
	if string(got) != string(prior) {
		t.Fatalf("fallback = %q, want %q", got, prior)
	}
	info, err := os.Stat(fallback)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("fallback mode = %o, want 755", info.Mode().Perm())
	}

	updated := []byte("updated control plane")
	if err := os.WriteFile(executable, updated, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := PreserveRootBinaryFallback(executable); err != nil {
		t.Fatalf("PreserveRootBinaryFallback update: %v", err)
	}
	got, err = os.ReadFile(fallback)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(updated) {
		t.Fatalf("updated fallback = %q, want %q", got, updated)
	}
}
