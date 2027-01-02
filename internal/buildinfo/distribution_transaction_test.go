package buildinfo

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"
)

func TestPublishExecutableBuildBundlePersistsPublishingPhaseBeforeDestinationMutation(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	destination := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(destination, []byte("previous-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	candidate := writeStagedBundle(t, buildContext, "candidate", strings.Repeat("a", 64))
	originalCheckpoint := distributionPublishCheckpoint
	t.Cleanup(func() { distributionPublishCheckpoint = originalCheckpoint })
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "publishing-phase-durable" {
			journalPath, err := executableBundleJournalPath(destination)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(journalPath)
			if err != nil {
				return err
			}
			var journal executableBundleJournal
			if err := json.Unmarshal(data, &journal); err != nil {
				return err
			}
			if journal.Phase != "publishing" {
				return fmt.Errorf("durable phase = %q, want publishing", journal.Phase)
			}
			if got, err := os.ReadFile(destination); err != nil || string(got) != "previous-binary" {
				return fmt.Errorf("destination mutated before publishing phase was durable: %q (%v)", got, err)
			}
			if _, err := os.Stat(destination + ".fp"); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("sidecar appeared before publishing phase was durable: %v", err)
			}
			return errors.New("simulated interruption after durable publishing phase")
		}
		return nil
	}
	if err := PublishExecutableBuildBundle(candidate, destination); err == nil || !strings.Contains(err.Error(), "durable publication phase") {
		t.Fatalf("interrupted publication error = %v", err)
	}
	final := writeStagedBundle(t, buildContext, "final", strings.Repeat("b", 64))
	distributionPublishCheckpoint = func(string) error { return nil }
	if err := PublishExecutableBuildBundle(final, destination); err != nil {
		t.Fatalf("publication after durable-phase recovery: %v", err)
	}
	if got, err := os.ReadFile(destination); err != nil || string(got) != "final-binary" {
		t.Fatalf("final artifact after recovery = %q (%v)", got, err)
	}
}

func TestPublishExecutableBuildBundleRecoversDurableCommitBeforeBackupCleanup(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	destination := filepath.Join(t.TempDir(), "vrooli")
	previous := writeStagedBundle(t, buildContext, "previous", strings.Repeat("a", 64))
	committed := writeStagedBundle(t, buildContext, "committed", strings.Repeat("b", 64))
	final := writeStagedBundle(t, buildContext, "final", strings.Repeat("c", 64))
	if err := PublishExecutableBuildBundle(previous, destination); err != nil {
		t.Fatal(err)
	}
	originalCheckpoint := distributionPublishCheckpoint
	t.Cleanup(func() { distributionPublishCheckpoint = originalCheckpoint })
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "commit-durable" {
			return errors.New("simulated exit after durable commit marker")
		}
		return nil
	}
	if err := PublishExecutableBuildBundle(committed, destination); err == nil || !strings.Contains(err.Error(), "durable commit marker") {
		t.Fatalf("post-commit interruption error = %v", err)
	}
	journalPath, err := executableBundleJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(journalPath); err != nil {
		t.Fatalf("durable committed journal missing: %v", err)
	}
	var recoveredCommitted bool
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "backup:0" && !recoveredCommitted {
			journalBytes, readErr := os.ReadFile(journalPath)
			var current executableBundleJournal
			if readErr == nil {
				readErr = json.Unmarshal(journalBytes, &current)
			}
			var data []byte
			if readErr == nil && len(current.Files) > 0 {
				data, readErr = os.ReadFile(current.Files[0].Backup)
			} else if readErr == nil {
				readErr = errors.New("journal has no binary entry")
			}
			if readErr != nil || string(data) != "committed-binary" {
				return fmt.Errorf("recovery did not preserve committed bundle before next publish: %q (%v)", data, readErr)
			}
			recoveredCommitted = true
		}
		return nil
	}
	if err := PublishExecutableBuildBundle(final, destination); err != nil {
		t.Fatalf("publication after committed interruption: %v", err)
	}
	if !recoveredCommitted {
		t.Fatal("second invocation did not preserve the committed bundle during recovery")
	}
	if _, err := os.Stat(journalPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("journal remains after committed recovery: %v", err)
	}
	if got, err := os.ReadFile(destination); err != nil || string(got) != "final-binary" {
		t.Fatalf("final artifact after committed recovery = %q (%v)", got, err)
	}
}

func TestPublishExecutableBuildBundlePreservesBackupsWhenRollbackFails(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	destination := filepath.Join(t.TempDir(), "vrooli")
	previous := writeStagedBundle(t, buildContext, "previous", strings.Repeat("a", 64))
	next := writeStagedBundle(t, buildContext, "next", strings.Repeat("b", 64))
	if err := PublishExecutableBuildBundle(previous, destination); err != nil {
		t.Fatal(err)
	}
	originalPublish := distributionPublishFile
	t.Cleanup(func() { distributionPublishFile = originalPublish })
	distributionPublishFile = func(source, target string) error {
		if target == destination {
			if err := os.Mkdir(target, 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(target, "child"), []byte("block restore"), 0o600); err != nil {
				return err
			}
			return errors.New("injected partial binary publish")
		}
		return replaceManagedFile(source, target)
	}
	err := PublishExecutableBuildBundle(next, destination)
	if err == nil || !strings.Contains(err.Error(), "rollback also failed") || !strings.Contains(err.Error(), "retained prior artifacts:") {
		t.Fatalf("publication error = %v, want failed rollback with retained backup path", err)
	}
	var journal executableBundleJournal
	data, readErr := os.ReadFile(func() string { path, _ := executableBundleJournalPath(destination); return path }())
	if readErr != nil || json.Unmarshal(data, &journal) != nil {
		t.Fatalf("recovery journal = %q (%v)", data, readErr)
	}
	backup := journal.Files[0].Backup
	if got, readErr := os.ReadFile(backup); readErr != nil || string(got) != "previous-binary" {
		t.Fatalf("retained prior binary backup %s = %q (%v)", backup, got, readErr)
	}
	if !strings.Contains(err.Error(), backup) {
		t.Fatalf("error does not report recoverable backup %s: %v", backup, err)
	}
}

func writeStagedBundle(t *testing.T, buildContext GoBuildContext, label, digest string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(path, []byte(label+"-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	source, err := NewExecutableFingerprintReceipt("vrooli", digest)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := NewExecutableBuildReceipt(source, buildContext)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteExecutableBuildReceipt(path, receipt); err != nil {
		t.Fatal(err)
	}
	return path
}
