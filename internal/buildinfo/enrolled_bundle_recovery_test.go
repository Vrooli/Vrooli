package buildinfo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"

	"github.com/vrooli/vrooli/internal/coreactivation"
)

func TestFailedRestoredAutoRollbackReplaysPriorBundleReceiptsAfterRestart(t *testing.T) {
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
	expectedPrior := make([][]byte, len(snapshotFiles))
	for index, file := range snapshotFiles {
		if file == "" {
			continue
		}
		expectedPrior[index], err = os.ReadFile(file)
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
	if err := os.WriteFile(destination, expectedPrior[0], 0o755); err != nil {
		t.Fatal(err)
	}
	priorSHA, err := fileSHA256(snapshotFiles[0])
	if err != nil {
		t.Fatal(err)
	}
	failedTrial := coreactivation.Record{
		ID: update.ID, CandidateSHA: update.CandidateSHA, PriorSHA: priorSHA,
		Phase: coreactivation.FailedRestored, Fence: coreactivation.Revoked,
		RestorationRequired: true, FailureClass: "verification",
	}
	recovered, err := RecoverExecutableBuildBundleContext(context.Background(), destination, update)
	if err != nil || !recovered {
		t.Fatalf("recover durable auto-restored coordinator intent = %t (%v), want replay", recovered, err)
	}
	journalPath, err := enrolledBundleRestoreJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	originalCheckpoint := distributionPublishCheckpoint
	t.Cleanup(func() { distributionPublishCheckpoint = originalCheckpoint })
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "prior-bundle-restored:1" {
			return errors.New("simulated process exit after restoring binary and legacy receipt")
		}
		return nil
	}
	requestCalls := 0
	request := func(context.Context, RootUpdateResult) error {
		requestCalls++
		return errors.New("automatic FailedRestored replay must not request another rollback")
	}
	if err := resumeEnrolledBundleRestore(context.Background(), destination, update, failedTrial, request); err == nil || !strings.Contains(err.Error(), "simulated process exit") {
		t.Fatalf("failure-trial receipt replay = %v, want injected restart boundary", err)
	}
	journal, err := readEnrolledBundleRestoreJournal(journalPath, destination)
	if err != nil || journal.Phase != "restoring" {
		t.Fatalf("partial auto-rollback journal = %+v (%v), want durable restoring phase", journal, err)
	}
	if journal.Files[0].Digest != failedTrial.PriorSHA {
		t.Fatalf("saved prior executable digest = %s, coordinator prior = %s", journal.Files[0].Digest, failedTrial.PriorSHA)
	}
	if _, err := os.Stat(snapshotDir); err != nil {
		t.Fatalf("saved prior receipts were removed before replay: %v", err)
	}

	// Simulate the next CLI invocation after process restart. The durable
	// FailedRestored record and restoring journal make the same prior bundle
	// replayable without asking the coordinator to roll back a second time.
	distributionPublishCheckpoint = func(string) error { return nil }
	if err := resumeEnrolledBundleRestore(context.Background(), destination, update, failedTrial, request); err != nil {
		t.Fatalf("replay auto-restored bundle after restart: %v", err)
	}
	if requestCalls != 0 {
		t.Fatalf("coordinator rollback requests = %d, want zero for already FailedRestored trial", requestCalls)
	}
	if _, err := os.Stat(journalPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restore journal remains after replay commit: %v", err)
	}
	if _, err := os.Stat(snapshotDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("prior bundle snapshot remains after replay commit: %v", err)
	}
	for index, file := range expectedPrior {
		if file == nil {
			continue
		}
		got, err := os.ReadFile(destination + []string{"", ".fp", ".build.json"}[index])
		if err != nil || string(got) != string(file) {
			t.Fatalf("restored prior bundle slot %d = %q (%v), want %q", index, got, err, file)
		}
	}
}
