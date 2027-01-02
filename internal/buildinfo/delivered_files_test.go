package buildinfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A computer that was given a source tree holds work of its own beside it: a
// generated file its setup made, a stale artifact of an older version, something
// somebody wrote there. The program it runs was not built from that work, so a
// check that reads the whole folder reports a mismatch that is not one and can
// never pass. This is that shape, taken from the real one: a node kept 18
// generated protos for scenarios the checkout no longer has, and a faithful
// delivery of 93,841 files was called wrong on every attempt.
func TestBuiltFromFilesJudgesOnlyTheFilesThatWereSent(t *testing.T) {
	sent := t.TempDir()
	writeTestFile(t, sent, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, sent, "internal/logx/logx.go", "package logx\n")
	writeTestFile(t, sent, "go.mod", "module example.test\n\ngo 1.26.0\n")

	files := treeFiles(t, sent)
	fingerprint := executableFingerprintFor(t, sent)
	restore := setFingerprint(t, fingerprint)

	// The destination is the delivered tree plus what the node made itself.
	destination := t.TempDir()
	copyTree(t, sent, destination)
	writeTestFile(t, destination, "packages/proto/gen/go/agent-inbox/v1/domain/manifest.pb.go", "package domain\n")

	// Reading everything the folder holds cannot tell a faithful delivery.
	together, err := BuiltFrom(destination)
	if err != nil {
		t.Fatalf("BuiltFrom: %v", err)
	}
	if together {
		t.Fatal("the whole-folder check accepted a tree with work of the node's own")
	}

	together, missing, err := BuiltFromFiles(destination, files)
	if err != nil {
		t.Fatalf("BuiltFromFiles: %v", err)
	}
	if !together || len(missing) != 0 {
		t.Fatalf("BuiltFromFiles = %t, missing %v; want the delivered files to verify", together, missing)
	}

	// A sent file that changed over there is a real mismatch.
	writeTestFile(t, destination, "internal/logx/logx.go", "package logx\n// changed\n")
	if together, _, err = BuiltFromFiles(destination, files); err != nil || together {
		t.Fatalf("BuiltFromFiles = %t, %v; want a changed sent file to fail", together, err)
	}

	// A sent file that is gone over there is a mismatch, and it is named so the
	// mismatch can be read rather than guessed at.
	if err := os.Remove(filepath.Join(destination, "internal", "logx", "logx.go")); err != nil {
		t.Fatal(err)
	}
	together, missing, err = BuiltFromFiles(destination, files)
	if err != nil || together {
		t.Fatalf("BuiltFromFiles = %t, %v; want a missing sent file to fail", together, err)
	}
	if len(missing) != 1 || missing[0] != "internal/logx/logx.go" {
		t.Fatalf("missing = %v, want the file that did not arrive", missing)
	}

	// A file the sender named that the fingerprint would not read explains
	// nothing, so it is not named among the missing.
	if _, missing, err = BuiltFromFiles(destination, append(files, "packages/proto/gen/go/agent-inbox/v1/domain/manifest.pb.go")); err != nil {
		t.Fatalf("BuiltFromFiles: %v", err)
	}
	if len(missing) != 1 || missing[0] != "internal/logx/logx.go" {
		t.Fatalf("missing = %v, want only the file the fingerprint reads", missing)
	}

	restore()
}

// Naming nothing must never fall back to judging the whole folder: that is the
// defect, and a sender that names nothing has sent nothing to judge.
func TestBuiltFromFilesRefusesAnEmptyList(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	restore := setFingerprint(t, executableFingerprintFor(t, root))
	defer restore()

	together, missing, err := BuiltFromFiles(root, []string{"", "  "})
	if err == nil {
		t.Fatalf("BuiltFromFiles with no files named = %t, %v; want a refusal", together, missing)
	}
	if !strings.Contains(err.Error(), "no Go files matched") {
		t.Fatalf("refusal = %v, want it to say nothing was named", err)
	}
}

// The files a sender names are the same set the fingerprint reads, so a sender
// that lists its whole delivery cannot change the answer.
func TestOnlyFilesNamesCannotWidenOrNarrowTheFingerprint(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/logx/logx.go", "package logx\n")
	writeTestFile(t, root, "internal/logx/notes.txt", "not read by the fingerprint\n")
	writeTestFile(t, root, "docs/guide.md", "not a fingerprint target\n")

	targets := FingerprintTargetsForExecutable("vrooli")
	want, err := ComputeSourceFingerprintForPaths(root, targets...)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}

	named := treeFiles(t, root)
	got, err := ComputeSourceFingerprintReport(root, FingerprintOptions{OnlyFiles: named}, targets...)
	if err != nil {
		t.Fatalf("fingerprint with named files: %v", err)
	}
	if got.Fingerprint != want {
		t.Fatalf("naming every file changed the fingerprint: %s, want %s", got.Fingerprint, want)
	}

	// A file the fingerprint reads that the sender did not name is not read:
	// that is how a delivery that left a source behind is caught.
	fewer := without(named, "internal/logx/logx.go")
	got, err = ComputeSourceFingerprintReport(root, FingerprintOptions{OnlyFiles: fewer}, targets...)
	if err != nil {
		t.Fatalf("fingerprint with a short list: %v", err)
	}
	if got.Fingerprint == want {
		t.Fatal("a source that was not sent still counted")
	}
}

func executableFingerprintFor(t *testing.T, root string) string {
	t.Helper()
	receipt, err := ComputeExecutableFingerprintReceipt(root, "vrooli")
	if err != nil {
		t.Fatalf("executable fingerprint: %v", err)
	}
	return receipt.Fingerprint()
}

func setFingerprint(t *testing.T, fingerprint string) func() {
	t.Helper()
	previous := Fingerprint
	Fingerprint = fingerprint
	return func() { Fingerprint = previous }
}

func treeFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("list %s: %v", root, err)
	}
	return files
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	for _, rel := range treeFiles(t, from) {
		data, err := os.ReadFile(filepath.Join(from, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, to, rel, string(data))
	}
}

func without(files []string, drop string) []string {
	var kept []string
	for _, file := range files {
		if file != drop {
			kept = append(kept, file)
		}
	}
	return kept
}
