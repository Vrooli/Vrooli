package buildinfo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/repocontracttest"

	"github.com/vrooli/vrooli/internal/coreactivation"
)

func TestGenericBundleJournalCannotStandInForEnrolledPriorRestore(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	destination := filepath.Join(t.TempDir(), "vrooli")
	previous := writeStagedBundle(t, buildContext, "previous", strings.Repeat("a", 64))
	interrupted := writeStagedBundle(t, buildContext, "candidate", strings.Repeat("b", 64))
	if err := PublishExecutableBuildBundle(previous, destination); err != nil {
		t.Fatal(err)
	}
	update := RootUpdateResult{ID: strings.Repeat("c", 32), CandidateSHA: strings.Repeat("d", 64)}
	originalCheckpoint := distributionPublishCheckpoint
	t.Cleanup(func() { distributionPublishCheckpoint = originalCheckpoint })
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "publish:0" {
			return errors.New("simulated publication interruption")
		}
		return nil
	}
	if err := PublishExecutableBuildBundle(interrupted, destination); err == nil {
		t.Fatal("interrupted candidate publication unexpectedly succeeded")
	}

	journalPath, err := executableBundleJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverExecutableBuildBundleContext(context.Background(), destination, update); err == nil {
		t.Fatal("generic transaction was treated as enrolled prior-bundle authority")
	} else {
		var unbound UnboundEnrolledBundleTransactionError
		if !errors.As(err, &unbound) {
			t.Fatalf("generic journal recovery error = %v, want typed unbound-enrolled outcome", err)
		}
	}
	if _, err := os.Stat(journalPath); err != nil {
		t.Fatalf("unsafe generic journal was erased instead of preserved: %v", err)
	}
	if got, err := os.ReadFile(destination); err != nil || string(got) != "candidate-binary" {
		t.Fatalf("unbound journal unexpectedly mutated candidate image: %q (%v)", got, err)
	}
}

func TestEnrolledPriorBundleRestoreIntentReplaysEveryCrashBoundary(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	destination := filepath.Join(t.TempDir(), "vrooli")
	previous := writeStagedBundle(t, buildContext, "previous", strings.Repeat("a", 64))
	candidate := writeStagedBundle(t, buildContext, "candidate", strings.Repeat("b", 64))
	if err := PublishExecutableBuildBundle(previous, destination); err != nil {
		t.Fatal(err)
	}
	snapshotDir, snapshotFiles, err := captureExecutableBuildBundle(destination)
	if err != nil {
		t.Fatal(err)
	}
	update := RootUpdateResult{ID: strings.Repeat("c", 32)}
	update.CandidateSHA, err = fileSHA256(candidate)
	if err != nil {
		t.Fatal(err)
	}
	if err := PublishExecutableBuildBundle(candidate, destination); err != nil {
		t.Fatal(err)
	}
	if err := BeginEnrolledBundleRestoreIntent(context.Background(), destination, snapshotDir, snapshotFiles, update); err != nil {
		t.Fatal(err)
	}
	if err := publishEnrolledCandidateReceipts(context.Background(), candidate, destination, update); err != nil {
		t.Fatal(err)
	}
	wrong := RootUpdateResult{ID: strings.Repeat("d", 32), CandidateSHA: update.CandidateSHA}
	if _, err := RecoverExecutableBuildBundleContext(context.Background(), destination, wrong); err == nil {
		t.Fatal("restore journal accepted a mismatched coordinator identity")
	}
	if recovered, err := RecoverExecutableBuildBundleContext(context.Background(), destination, update); err != nil || !recovered {
		t.Fatalf("matching enrolled recovery probe = %t, %v; want pending restore disposition", recovered, err)
	}
	if err := PublishExecutableBuildBundle(candidate, destination); err == nil || !strings.Contains(err.Error(), "pending prior-bundle restoration") {
		t.Fatalf("generic publisher bypassed enrolled restore journal: %v", err)
	}
	journalPath, err := enrolledBundleRestoreJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	readJournal := func() enrolledBundleRestoreJournal {
		t.Helper()
		journal, err := readEnrolledBundleRestoreJournal(journalPath, destination)
		if err != nil {
			t.Fatal(err)
		}
		return journal
	}
	var requests int
	request := func(_ context.Context, got RootUpdateResult) error {
		requests++
		if got != update {
			return fmt.Errorf("rollback request identity = %+v, want %+v", got, update)
		}
		if requests == 1 {
			return errors.New("simulated lost coordinator acknowledgement")
		}
		return nil
	}
	if err := completeEnrolledBundleRestore(context.Background(), destination, update, request); err == nil || !strings.Contains(err.Error(), "lost coordinator acknowledgement") {
		t.Fatalf("lost coordinator acknowledgement result = %v", err)
	}
	if readJournal().Phase != "awaiting_receipts" {
		t.Fatalf("lost ack journal phase = %q, want awaiting_receipts", readJournal().Phase)
	}
	originalCheckpoint := distributionPublishCheckpoint
	t.Cleanup(func() { distributionPublishCheckpoint = originalCheckpoint })
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "prior-bundle-coordinator-confirmed" {
			return errors.New("simulated interruption after coordinator confirmation")
		}
		return nil
	}
	if err := completeEnrolledBundleRestore(context.Background(), destination, update, request); err == nil || !strings.Contains(err.Error(), "after coordinator confirmation") {
		t.Fatalf("coordinator-confirmation interruption = %v", err)
	}
	if readJournal().Phase != "coordinator_confirmed" {
		t.Fatalf("coordinator-confirmed journal phase = %q", readJournal().Phase)
	}
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "prior-bundle-restored:0" {
			return errors.New("simulated interruption after prior binary restore")
		}
		return nil
	}
	if err := completeEnrolledBundleRestore(context.Background(), destination, update, request); err == nil || !strings.Contains(err.Error(), "after file 0") {
		t.Fatalf("partial prior-bundle restore interruption = %v", err)
	}
	if got, err := os.ReadFile(destination); err != nil || string(got) != "previous-binary" {
		t.Fatalf("binary after first restore stage = %q (%v), want saved prior bytes", got, err)
	}
	if readJournal().Phase != "restoring" {
		t.Fatalf("partial restore journal phase = %q", readJournal().Phase)
	}
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "prior-bundle-restored-commit-durable" {
			return errors.New("simulated interruption after prior bundle commit")
		}
		return nil
	}
	if err := completeEnrolledBundleRestore(context.Background(), destination, update, request); err == nil || !strings.Contains(err.Error(), "after prior bundle commit") {
		t.Fatalf("post-restore commit interruption = %v", err)
	}
	if readJournal().Phase != "committed" {
		t.Fatalf("committed restore journal phase = %q", readJournal().Phase)
	}
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "enrolled-bundle-restore-finalized" {
			return errors.New("simulated interruption after restore journal removal")
		}
		return nil
	}
	if _, err := RecoverExecutableBuildBundleContext(context.Background(), destination, update); err == nil || !strings.Contains(err.Error(), "after restore journal removal") {
		t.Fatalf("post-finalization recovery result = %v", err)
	}
	if _, err := os.Stat(journalPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restore journal remains after durable restoration: %v", err)
	}
	if requests != 4 {
		t.Fatalf("coordinator rollback calls = %d, want idempotent retries across all pre-commit boundaries", requests)
	}
	for path, want := range map[string]string{destination: "previous-binary", destination + ".fp": strings.Repeat("a", 64) + "\n"} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("restored prior file %s = %q (%v), want %q", path, got, err, want)
		}
	}
}

func TestPreHandoffRestoreIntentReconcilesCoordinatorSuccessBeforeBinding(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	destination := filepath.Join(t.TempDir(), "vrooli")
	previous := writeStagedBundle(t, buildContext, "previous", strings.Repeat("a", 64))
	candidate := writeStagedBundle(t, buildContext, "candidate", strings.Repeat("b", 64))
	if err := PublishExecutableBuildBundle(previous, destination); err != nil {
		t.Fatal(err)
	}
	snapshotDir, snapshotFiles, err := captureExecutableBuildBundle(destination)
	if err != nil {
		t.Fatal(err)
	}
	candidateSHA, err := fileSHA256(candidate)
	if err != nil {
		t.Fatal(err)
	}
	if err := BeginEnrolledBundleRestoreCandidateIntent(context.Background(), destination, snapshotDir, snapshotFiles, candidateSHA); err != nil {
		t.Fatal(err)
	}

	checkpointError := errors.New("simulated interruption after verified coordinator receipt")
	originalCheckpoint := distributionPublishCheckpoint
	checkpointSeen := false
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "enrolled-root-update-verified-before-restore-bind" {
			checkpointSeen = true
			return checkpointError
		}
		return nil
	}
	t.Cleanup(func() { distributionPublishCheckpoint = originalCheckpoint })
	if err := distributionPublishCheckpoint("enrolled-root-update-verified-before-restore-bind"); !errors.Is(err, checkpointError) || !checkpointSeen {
		t.Fatalf("crash boundary was not injectable: %v", err)
	}

	journalPath, err := enrolledBundleRestoreJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := readEnrolledBundleRestoreJournal(journalPath, destination)
	if err != nil {
		t.Fatal(err)
	}
	if journal.Phase != "awaiting_coordinator" || journal.CoordinatorID != "" || journal.CandidateSHA != candidateSHA {
		t.Fatalf("pre-handoff journal lost its bound candidate/snapshot before coordinator binding: %+v", journal)
	}
	if _, err := os.Stat(snapshotDir); err != nil {
		t.Fatalf("saved prior bundle is unavailable after simulated interruption: %v", err)
	}

	update := RootUpdateResult{ID: strings.Repeat("c", 32), CandidateSHA: candidateSHA}
	if err := reconcileUnboundEnrolledBundleRestoreIntent(context.Background(), destination, enrolledRestoreCoordinatorObservation{
		Update: update, Phase: coreactivation.Verified, Exists: true,
	}); err != nil {
		t.Fatal(err)
	}
	journal, err = readEnrolledBundleRestoreJournal(journalPath, destination)
	if err != nil || journal.CoordinatorID != update.ID || journal.Phase != "awaiting_receipts" {
		t.Fatalf("verified coordinator identity was not attached on re-entry: %+v (%v)", journal, err)
	}
	if recovered, err := RecoverExecutableBuildBundleContext(context.Background(), destination, update); err != nil || !recovered {
		t.Fatalf("reconciled recovery disposition = %t, %v; want exact update rollback path", recovered, err)
	}
}

func TestUnsubmittedPreHandoffRestoreIntentCanBeSafelyAbandoned(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(destination, []byte("serving"), 0o755); err != nil {
		t.Fatal(err)
	}
	snapshotDir, snapshotFiles, err := captureExecutableBuildBundle(destination)
	if err != nil {
		t.Fatal(err)
	}
	candidateSHA := strings.Repeat("d", 64)
	if err := BeginEnrolledBundleRestoreCandidateIntent(context.Background(), destination, snapshotDir, snapshotFiles, candidateSHA); err != nil {
		t.Fatal(err)
	}
	if err := reconcileUnboundEnrolledBundleRestoreIntent(context.Background(), destination, enrolledRestoreCoordinatorObservation{}); err != nil {
		t.Fatal(err)
	}
	path, err := enrolledBundleRestoreJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsubmitted restore journal remains after safe reconciliation: %v", err)
	}
	if _, err := os.Stat(snapshotDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsubmitted saved prior bundle remains after safe reconciliation: %v", err)
	}
}

func TestPreHandoffIntentAdmitsOnlyItsExactCoordinatorCandidate(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(destination, []byte("serving"), 0o755); err != nil {
		t.Fatal(err)
	}
	snapshotDir, snapshotFiles, err := captureExecutableBuildBundle(destination)
	if err != nil {
		t.Fatal(err)
	}
	candidateSHA := strings.Repeat("e", 64)
	if err := BeginEnrolledBundleRestoreCandidateIntent(context.Background(), destination, snapshotDir, snapshotFiles, candidateSHA); err != nil {
		t.Fatal(err)
	}
	if err := GuardRootBundleRestoreWorkflowForCandidate(context.Background(), destination, candidateSHA); err != nil {
		t.Fatalf("exact coordinator candidate was refused: %v", err)
	}
	for _, other := range []string{"", strings.Repeat("f", 64)} {
		if err := GuardRootBundleRestoreWorkflowForCandidate(context.Background(), destination, other); err == nil {
			t.Fatalf("candidate %q was admitted through another operation's restore intent", other)
		}
	}
	journalPath, err := enrolledBundleRestoreJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := readEnrolledBundleRestoreJournal(journalPath, destination)
	if err != nil || journal.Phase != "awaiting_coordinator" || journal.CandidateSHA != candidateSHA {
		t.Fatalf("candidate admission changed the pending intent: %+v (%v)", journal, err)
	}
}

func TestPreHandoffIntentDoesNotAbandonForDifferentActiveCoordinator(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(destination, []byte("serving"), 0o755); err != nil {
		t.Fatal(err)
	}
	snapshotDir, snapshotFiles, err := captureExecutableBuildBundle(destination)
	if err != nil {
		t.Fatal(err)
	}
	candidateSHA := strings.Repeat("1", 64)
	if err := BeginEnrolledBundleRestoreCandidateIntent(context.Background(), destination, snapshotDir, snapshotFiles, candidateSHA); err != nil {
		t.Fatal(err)
	}
	err = reconcileUnboundEnrolledBundleRestoreIntent(context.Background(), destination, enrolledRestoreCoordinatorObservation{
		Update: RootUpdateResult{ID: strings.Repeat("2", 32), CandidateSHA: strings.Repeat("3", 64)},
		Phase:  coreactivation.Publishing,
		Exists: true,
	})
	if err == nil {
		t.Fatal("different active coordinator was accepted while a pre-handoff snapshot was pending")
	}
	journalPath, err := enrolledBundleRestoreJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := readEnrolledBundleRestoreJournal(journalPath, destination)
	if err != nil || journal.Phase != "awaiting_coordinator" || journal.CandidateSHA != candidateSHA {
		t.Fatalf("active coordinator mismatch discarded the saved intent: %+v (%v)", journal, err)
	}
	if _, err := os.Stat(snapshotDir); err != nil {
		t.Fatalf("active coordinator mismatch discarded saved snapshot: %v", err)
	}
}

func TestEnrolledBundleIntentCommitsOnlyMatchingCandidateAndReceipts(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	destination := filepath.Join(t.TempDir(), "vrooli")
	previous := writeStagedBundle(t, buildContext, "previous", strings.Repeat("a", 64))
	candidate := writeStagedBundle(t, buildContext, "candidate", strings.Repeat("b", 64))
	if err := PublishExecutableBuildBundle(previous, destination); err != nil {
		t.Fatal(err)
	}
	snapshotDir, snapshotFiles, err := captureExecutableBuildBundle(destination)
	if err != nil {
		t.Fatal(err)
	}
	update := RootUpdateResult{ID: strings.Repeat("c", 32)}
	update.CandidateSHA, err = fileSHA256(candidate)
	if err != nil {
		t.Fatal(err)
	}
	if err := BeginEnrolledBundleRestoreIntent(context.Background(), destination, snapshotDir, snapshotFiles, update); err != nil {
		t.Fatal(err)
	}
	if err := PublishExecutableBuildBundle(candidate, destination); err == nil {
		t.Fatal("generic publisher should not bypass active restore intent")
	}
	if err := publishEnrolledCandidateReceipts(context.Background(), candidate, destination, update); err == nil {
		t.Fatal("candidate receipt publication must not proceed before coordinator candidate install")
	}
	if err := os.WriteFile(destination, mustReadFile(t, candidate), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := publishEnrolledCandidateReceipts(context.Background(), candidate, destination, update); err != nil {
		t.Fatal(err)
	}
	if err := commitEnrolledBundleRestoreIntent(context.Background(), destination, update, candidate); err != nil {
		t.Fatal(err)
	}
	journalPath, err := enrolledBundleRestoreJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(journalPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("committed candidate restore intent remains: %v", err)
	}
	if got, err := os.ReadFile(destination); err != nil || string(got) != "candidate-binary" {
		t.Fatalf("committed candidate image = %q (%v)", got, err)
	}
}

func TestEnrolledRootWorkflowRechecksCandidateAfterWaitingForCompetingUpdate(t *testing.T) {
	home := useTestRebuildHome(t)
	binDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(binDir, "vrooli")
	if err := os.WriteFile(executable, []byte("image-B"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable+".fp", []byte("receipt-B"), 0o600); err != nil {
		t.Fatal(err)
	}
	updateA := RootUpdateResult{ID: strings.Repeat("a", 32), CandidateSHA: strings.Repeat("1", 64)}
	updateB := RootUpdateResult{ID: strings.Repeat("b", 32), CandidateSHA: strings.Repeat("2", 64)}
	current := atomic.Value{}
	current.Store(updateA)
	releaseCompeting, err := AcquireRootBundleWorkflow(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseCompeting()
	started := make(chan struct{})
	done := make(chan error, 1)
	var aPublished atomic.Bool
	go func() {
		close(started)
		release, err := acquireRootBundleWorkflowForUpdate(context.Background(), home, executable, updateA, func(_ context.Context, _, _ string, expected RootUpdateResult) error {
			observed := current.Load().(RootUpdateResult)
			if observed != expected {
				return fmt.Errorf("current update changed while waiting: observed %+v, expected %+v", observed, expected)
			}
			return nil
		})
		if err != nil {
			done <- err
			return
		}
		defer release()
		aPublished.Store(true)
		done <- os.WriteFile(executable+".fp", []byte("receipt-A"), 0o600)
	}()
	<-started
	// Simulate update B installing while it owns the workflow lock. A must
	// re-read the durable current identity after waiting and decline publication.
	current.Store(updateB)
	if err := os.WriteFile(executable, []byte("image-B"), 0o755); err != nil {
		t.Fatal(err)
	}
	releaseCompeting()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "current update changed while waiting") {
		t.Fatalf("waiting update A result = %v, want a stale identity refusal", err)
	}
	if aPublished.Load() {
		t.Fatal("update A published its receipts after update B became current")
	}
	if got, err := os.ReadFile(executable); err != nil || string(got) != "image-B" {
		t.Fatalf("root executable after competing update = %q (%v), want B", got, err)
	}
	if got, err := os.ReadFile(executable + ".fp"); err != nil || string(got) != "receipt-B" {
		t.Fatalf("root receipt after competing update = %q (%v), want B", got, err)
	}
}

func TestCheckWorkflowPreservesRetiredRestoreFiles(t *testing.T) {
	home := t.TempDir()
	dst := filepath.Join(home, ".vrooli", "bin", "vrooli")
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("serving"), 0755); err != nil {
		t.Fatal(err)
	}
	dir, files, err := captureExecutableBuildBundle(dst)
	if err != nil {
		t.Fatal(err)
	}
	if err := BeginEnrolledBundleRestoreCandidateIntent(t.Context(), dst, dir, files, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if release, err := AcquireRootBundleCheckWorkflow(t.Context(), home); err == nil {
		release()
		t.Fatal("accepted unfinished restore")
	}
	path, err := enrolledBundleRestoreJournalPath(dst)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := readEnrolledBundleRestoreJournal(path, dst)
	if err != nil {
		t.Fatal(err)
	}
	journal.Phase = "abandoned"
	if err := writeEnrolledBundleRestoreJournal(path, journal); err != nil {
		t.Fatal(err)
	}
	release, err := AcquireRootBundleCheckWorkflow(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	release()
	for _, item := range []string{dir, path} {
		if _, err := os.Stat(item); err != nil {
			t.Fatal(err)
		}
	}
}
