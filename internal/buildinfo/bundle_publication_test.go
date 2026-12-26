package buildinfo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/repo-contract-go/repocontracttest"

	"github.com/vrooli/vrooli/internal/shell"
)

func TestBuildDistributionReceiptPublishFailureRestoresPreviousArtifactBundle(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	output := filepath.Join(t.TempDir(), "vrooli-linux")
	if err := os.WriteFile(output, []byte("previous-binary"), 0o755); err != nil {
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
	if err := WriteExecutableBuildReceipt(output, previousReceipt); err != nil {
		t.Fatal(err)
	}
	previousFP, err := os.ReadFile(output + ".fp")
	if err != nil {
		t.Fatal(err)
	}
	previousBuildReceipt, err := os.ReadFile(VersionedBuildReceiptPath(output))
	if err != nil {
		t.Fatal(err)
	}
	originalRun, originalPublish := distributionRun, distributionPublishFile
	t.Cleanup(func() { distributionRun, distributionPublishFile = originalRun, originalPublish })
	distributionRun = func(spec shell.Spec) error {
		for i, arg := range spec.Args {
			if arg == "-o" && i+1 < len(spec.Args) {
				return os.WriteFile(spec.Args[i+1], []byte("new-binary"), 0o755)
			}
		}
		return errors.New("go build did not receive -o")
	}
	distributionPublishFile = func(source, destination string) error {
		if destination == VersionedBuildReceiptPath(output) {
			if err := os.WriteFile(destination, []byte("partial-receipt"), 0o600); err != nil {
				return err
			}
			return errors.New("synthetic receipt publication failure")
		}
		return replaceManagedFile(source, destination)
	}
	if _, err := BuildDistribution(context.Background(), DistributionBuildOptions{
		Root: root, Output: output, Target: DistributionTarget{OS: "linux", Arch: "amd64"},
	}); err == nil || !strings.Contains(err.Error(), "synthetic receipt publication failure") {
		t.Fatalf("BuildDistribution error = %v, want receipt publication failure", err)
	}
	if got, err := os.ReadFile(output); err != nil || string(got) != "previous-binary" {
		t.Fatalf("previous binary = %q (%v)", got, err)
	}
	if got, err := os.ReadFile(output + ".fp"); err != nil || string(got) != string(previousFP) {
		t.Fatalf("previous .fp = %q (%v), want %q", got, err, previousFP)
	}
	if got, err := os.ReadFile(VersionedBuildReceiptPath(output)); err != nil || string(got) != string(previousBuildReceipt) {
		t.Fatalf("previous build receipt = %q (%v), want %q", got, err, previousBuildReceipt)
	}
}

func TestPublishExecutableBuildBundleSerializesSameDestination(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	destination := filepath.Join(t.TempDir(), "vrooli")
	staged := make(map[string]string, 2)
	for label, digest := range map[string]string{"first": strings.Repeat("a", 64), "second": strings.Repeat("b", 64)} {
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
		staged[label] = path
	}
	firstEntered := make(chan struct{})
	allowFirst := make(chan struct{})
	var publishCalls atomic.Int32
	originalPublish := distributionPublishFile
	t.Cleanup(func() { distributionPublishFile = originalPublish })
	distributionPublishFile = func(source, target string) error {
		if publishCalls.Add(1) == 1 {
			close(firstEntered)
			<-allowFirst
		}
		return replaceManagedFile(source, target)
	}
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- PublishExecutableBuildBundleContext(context.Background(), staged["first"], destination)
	}()
	<-firstEntered
	secondContext, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- PublishExecutableBuildBundleContext(secondContext, staged["second"], destination)
	}()
	if err := <-secondDone; !errors.Is(err, context.DeadlineExceeded) {
		close(allowFirst)
		<-firstDone
		t.Fatalf("concurrent same-target publisher error = %v, want context deadline while first owns lock", err)
	}
	close(allowFirst)
	if err := <-firstDone; err != nil {
		t.Fatalf("first bundle publication: %v", err)
	}
	if got, err := os.ReadFile(destination); err != nil || string(got) != "first-binary" {
		t.Fatalf("first published binary = %q (%v)", got, err)
	}
	if !SidecarMatches(destination, strings.Repeat("a", 64)) {
		t.Fatal("first binary does not have its matching .fp receipt")
	}
	if err := PublishExecutableBuildBundle(staged["second"], destination); err != nil {
		t.Fatalf("second publication after lock release: %v", err)
	}
	if got, err := os.ReadFile(destination); err != nil || string(got) != "second-binary" {
		t.Fatalf("second published binary = %q (%v)", got, err)
	}
	if !SidecarMatches(destination, strings.Repeat("b", 64)) {
		t.Fatal("second binary does not have its matching .fp receipt")
	}
}

func TestPublishExecutableBuildBundleSerializesSymlinkedDestinationAliases(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	parent := t.TempDir()
	realDir := filepath.Join(parent, "real")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	aliasDir := filepath.Join(parent, "alias")
	if err := os.Symlink(realDir, aliasDir); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(realDir, "vrooli")
	aliasDestination := filepath.Join(aliasDir, "vrooli")
	first := writeStagedBundle(t, buildContext, "first", strings.Repeat("a", 64))
	second := writeStagedBundle(t, buildContext, "second", strings.Repeat("b", 64))
	firstEntered := make(chan struct{})
	allowFirst := make(chan struct{})
	secondEntered := make(chan struct{}, 1)
	var publishCalls atomic.Int32
	originalPublish := distributionPublishFile
	t.Cleanup(func() { distributionPublishFile = originalPublish })
	distributionPublishFile = func(source, target string) error {
		call := publishCalls.Add(1)
		if call == 1 {
			close(firstEntered)
			<-allowFirst
		} else {
			select {
			case secondEntered <- struct{}{}:
			default:
			}
		}
		return replaceManagedFile(source, target)
	}
	firstDone := make(chan error, 1)
	go func() { firstDone <- PublishExecutableBuildBundleContext(context.Background(), first, destination) }()
	<-firstEntered
	secondContext, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	secondDone := make(chan error, 1)
	go func() { secondDone <- PublishExecutableBuildBundleContext(secondContext, second, aliasDestination) }()
	if err := <-secondDone; !errors.Is(err, context.DeadlineExceeded) {
		close(allowFirst)
		<-firstDone
		t.Fatalf("alias-path publisher error = %v, want timeout while canonical destination lock is held", err)
	}
	select {
	case <-secondEntered:
		close(allowFirst)
		<-firstDone
		t.Fatal("symlinked destination alias entered publication while canonical target was locked")
	default:
	}
	close(allowFirst)
	if err := <-firstDone; err != nil {
		t.Fatalf("first publication: %v", err)
	}
	if err := PublishExecutableBuildBundle(second, aliasDestination); err != nil {
		t.Fatalf("publish through alias after lock release: %v", err)
	}
	if got, err := os.ReadFile(destination); err != nil || string(got) != "second-binary" {
		t.Fatalf("alias destination binary = %q (%v), want second bundle", got, err)
	}
}

func TestPublishExecutableBuildBundleFailsBeforeMutationWhenDurabilityIsUnsupported(t *testing.T) {
	directory := t.TempDir()
	destination := filepath.Join(directory, "vrooli")
	staged := []string{
		filepath.Join(directory, "staged-vrooli"),
		filepath.Join(directory, "staged-vrooli.fp"),
		VersionedBuildReceiptPath(filepath.Join(directory, "staged-vrooli")),
	}
	priorPaths := []string{destination, destination + ".fp", VersionedBuildReceiptPath(destination)}
	priorValues := [][]byte{[]byte("prior executable"), []byte("prior fingerprint"), []byte("prior receipt")}
	for index := range staged {
		if err := os.WriteFile(priorPaths[index], priorValues[index], 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(staged[index], []byte("staged replacement"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	originalSync := syncDirectory
	t.Cleanup(func() { syncDirectory = originalSync })
	syncDirectory = func(path string) error {
		return UnsupportedExecutableBundleDurabilityError{Directory: path, Cause: errors.New("directory flush unavailable")}
	}
	err := publishExecutableBundleFilesTransaction(staged, destination)
	var unsupported UnsupportedExecutableBundleDurabilityError
	if !errors.As(err, &unsupported) {
		t.Fatalf("publication durability error = %v, want typed unsupported-durability outcome", err)
	}
	for index, path := range priorPaths {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(priorValues[index]) {
			t.Fatalf("prior bundle file %s = %q (%v), want unchanged %q", path, got, err, priorValues[index])
		}
	}
	journalPath, err := executableBundleJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(journalPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("durability refusal created journal %s: %v", journalPath, err)
	}
}

func TestWindowsExecutableBundleDurabilityFailsClosed(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows directory durability boundary")
	}
	var unsupported UnsupportedExecutableBundleDurabilityError
	if err := syncExecutableBundleDirectory(t.TempDir()); !errors.As(err, &unsupported) {
		t.Fatalf("Windows directory sync error = %v, want typed unsupported-durability error", err)
	}
}

func TestPublishExecutableBuildBundleRecoversInterruptedPublication(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	destination := filepath.Join(t.TempDir(), "vrooli")
	previous := writeStagedBundle(t, buildContext, "previous", strings.Repeat("a", 64))
	interrupted := writeStagedBundle(t, buildContext, "interrupted", strings.Repeat("b", 64))
	final := writeStagedBundle(t, buildContext, "final", strings.Repeat("c", 64))
	if err := PublishExecutableBuildBundle(previous, destination); err != nil {
		t.Fatal(err)
	}
	originalCheckpoint := distributionPublishCheckpoint
	t.Cleanup(func() { distributionPublishCheckpoint = originalCheckpoint })
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "publish:0" {
			return errors.New("simulated process interruption")
		}
		return nil
	}
	if err := PublishExecutableBuildBundle(interrupted, destination); err == nil || !strings.Contains(err.Error(), "simulated process interruption") {
		t.Fatalf("interrupted publication error = %v", err)
	}
	journalPath, err := executableBundleJournalPath(destination)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(journalPath); err != nil {
		t.Fatalf("interrupted publication did not leave recovery journal: %v", err)
	}
	var recoveredPrevious bool
	distributionPublishCheckpoint = func(stage string) error {
		if stage == "backup:0" && !recoveredPrevious {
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
			if readErr != nil || string(data) != "previous-binary" {
				return fmt.Errorf("journal recovery did not preserve prior binary before new publication: %q (%v)", data, readErr)
			}
			recoveredPrevious = true
		}
		return nil
	}
	if err := PublishExecutableBuildBundle(final, destination); err != nil {
		t.Fatalf("publication after interrupted transaction: %v", err)
	}
	if !recoveredPrevious {
		t.Fatal("second invocation did not pass through recovery and backup phases")
	}
	if _, err := os.Stat(journalPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("journal remains after successful recovery and publication: %v", err)
	}
	if got, err := os.ReadFile(destination); err != nil || string(got) != "final-binary" {
		t.Fatalf("recovered final binary = %q (%v)", got, err)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
