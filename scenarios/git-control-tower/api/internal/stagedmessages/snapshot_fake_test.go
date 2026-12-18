package stagedmessages

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type stagedSnapshotGitFake struct {
	oldBlob string
	newBlob string
	oldData []byte
	newData []byte
	calls   int
}

type repositorySnapshotGitFake struct {
	head         []byte
	index        []byte
	diff         []byte
	debug        []byte
	untracked    []byte
	tree         []byte
	objectFormat string
	blobs        map[string][]byte
	calls        int
	callArgs     [][]string
	files        []snapshotFixtureFile
	manifestSet  bool
}

type snapshotFixtureFile struct {
	path, oldID, newID, oldMode, newMode, status string
}

func newSingleFileSnapshotGitFake(t *testing.T, oldData, newData []byte) (*repositorySnapshotGitFake, string, string) {
	t.Helper()
	oldID, err := gitBlobID("sha1", oldData)
	if err != nil {
		t.Fatal(err)
	}
	newID, err := gitBlobID("sha1", newData)
	if err != nil {
		t.Fatal(err)
	}
	fake := &repositorySnapshotGitFake{
		head:  []byte("base-head\n"),
		blobs: map[string][]byte{oldID: append([]byte(nil), oldData...), newID: append([]byte(nil), newData...)},
	}
	fake.setManifest([]snapshotFixtureFile{{path: "file.txt", oldID: oldID, newID: newID, oldMode: "100644", newMode: "100644", status: "M"}})
	return fake, oldID, newID
}

func (f *repositorySnapshotGitFake) setManifest(files []snapshotFixtureFile) {
	f.manifestSet = true
	f.files = append([]snapshotFixtureFile(nil), files...)
	var index, diff strings.Builder
	for _, file := range files {
		fmt.Fprintf(&index, "%s %s 0\t%s\x00", file.newMode, file.newID, file.path)
		fmt.Fprintf(&diff, ":%s %s %s %s %s\x00%s\x00", file.oldMode, file.newMode, file.oldID, file.newID, file.status, file.path)
	}
	f.index, f.diff = []byte(index.String()), []byte(diff.String())
}

func snapshotIndexDebug(path string, modified time.Time, size int) []byte {
	return []byte(fmt.Sprintf("%s\x00  ctime: 0:0\n  mtime: %d:%d\n  dev: 0\n  ino: 0\n  uid: 0\n  gid: 0\n  size: %d\n", path, modified.Unix(), modified.Nanosecond(), size))
}

func (f *repositorySnapshotGitFake) Read(_ context.Context, _ string, input []byte, args ...string) ([]byte, error) {
	f.calls++
	f.callArgs = append(f.callArgs, append([]string(nil), args...))
	switch {
	case len(args) == 2 && args[0] == "rev-parse" && args[1] == "--show-object-format":
		if f.objectFormat == "" {
			return []byte("sha1\n"), nil
		}
		return []byte(f.objectFormat + "\n"), nil
	case len(args) == 3 && args[0] == "rev-parse" && args[1] == "--verify" && args[2] == "HEAD":
		return append([]byte(nil), f.head...), nil
	case len(args) >= 2 && args[0] == "ls-files" && args[1] == "--stage":
		if !f.manifestSet {
			return append([]byte(nil), f.index...), nil
		}
		return f.selectedManifestOutput(args, f.indexRecords())
	case len(args) >= 2 && args[0] == "ls-files" && args[1] == "--debug":
		return append([]byte(nil), f.debug...), nil
	case len(args) >= 2 && args[0] == "ls-files" && args[1] == "--others":
		return append([]byte(nil), f.untracked...), nil
	case len(args) >= 1 && args[0] == "ls-tree":
		return append([]byte(nil), f.tree...), nil
	case len(args) >= 2 && args[0] == "diff" && args[1] == "--cached":
		if !f.manifestSet {
			return append([]byte(nil), f.diff...), nil
		}
		return f.selectedManifestOutput(args, f.diffRecords())
	case len(args) == 2 && args[0] == "cat-file" && strings.HasPrefix(args[1], "--batch-check="):
		var checked strings.Builder
		for _, oid := range strings.Fields(string(input)) {
			blob, ok := f.blobs[oid]
			if !ok {
				return nil, fmt.Errorf("unknown blob %q", oid)
			}
			fmt.Fprintf(&checked, "%s blob %d\n", oid, len(blob))
		}
		return []byte(checked.String()), nil
	case len(args) == 2 && args[0] == "cat-file" && args[1] == "--batch":
		var output strings.Builder
		for _, oid := range strings.Fields(string(input)) {
			blob, ok := f.blobs[oid]
			if !ok {
				return nil, fmt.Errorf("unknown blob %q", oid)
			}
			fmt.Fprintf(&output, "%s blob %d\n", oid, len(blob))
			output.Write(blob)
			output.WriteByte('\n')
		}
		return []byte(output.String()), nil
	case len(args) == 3 && args[0] == "cat-file" && args[1] == "-s":
		blob, ok := f.blobs[args[2]]
		if !ok {
			return nil, fmt.Errorf("unknown blob %q", args[2])
		}
		return []byte(fmt.Sprint(len(blob))), nil
	case len(args) == 3 && args[0] == "cat-file" && args[1] == "blob":
		blob, ok := f.blobs[args[2]]
		if !ok {
			return nil, fmt.Errorf("unknown blob %q", args[2])
		}
		return append([]byte(nil), blob...), nil
	default:
		return nil, fmt.Errorf("unexpected Git read: %q", strings.Join(args, " "))
	}
}

func (f *repositorySnapshotGitFake) indexRecords() [][]byte {
	records := make([][]byte, 0, len(f.files))
	for _, file := range f.files {
		records = append(records, []byte(fmt.Sprintf("%s %s 0\t%s\x00", file.newMode, file.newID, file.path)))
	}
	return records
}

func (f *repositorySnapshotGitFake) diffRecords() [][]byte {
	records := make([][]byte, 0, len(f.files))
	for _, file := range f.files {
		records = append(records, []byte(fmt.Sprintf(":%s %s %s %s %s\x00%s\x00", file.oldMode, file.newMode, file.oldID, file.newID, file.status, file.path)))
	}
	return records
}

func (f *repositorySnapshotGitFake) selectedManifestOutput(args []string, records [][]byte) ([]byte, error) {
	selected := map[string]bool{}
	for index, arg := range args {
		if arg == "--" {
			for _, path := range args[index+1:] {
				selected[path] = true
			}
			break
		}
	}
	var output []byte
	for _, record := range records {
		if len(selected) == 0 || selected[manifestRecordPath(record)] {
			output = append(output, record...)
		}
	}
	return output, nil
}

func manifestRecordPath(record []byte) string {
	row := bytes.TrimSuffix(record, []byte{0})
	if _, path, ok := strings.Cut(string(row), "\x00"); ok {
		return path
	}
	_, path, _ := strings.Cut(string(row), "\t")
	return path
}

func (f *stagedSnapshotGitFake) Read(_ context.Context, _ string, _ []byte, args ...string) ([]byte, error) {
	f.calls++
	switch {
	case len(args) == 3 && args[0] == "rev-parse" && args[1] == "--verify" && args[2] == "HEAD":
		return []byte("base-head\n"), nil
	case len(args) == 3 && args[0] == "ls-files" && args[1] == "--stage" && args[2] == "-z":
		return []byte("100644 " + f.newBlob + " 0\tfile.txt\x00"), nil
	case len(args) >= 3 && args[0] == "diff" && args[1] == "--cached":
		return []byte(":100644 100644 " + f.oldBlob + " " + f.newBlob + " M\x00file.txt\x00"), nil
	case len(args) == 3 && args[0] == "ls-files" && args[1] == "--debug" && args[2] == "-z":
		return nil, nil
	case len(args) == 3 && args[0] == "cat-file" && args[1] == "-s":
		blob, ok := f.blob(args[2])
		if !ok {
			return nil, fmt.Errorf("unknown blob %q", args[2])
		}
		return []byte(fmt.Sprint(len(blob))), nil
	case len(args) == 3 && args[0] == "cat-file" && args[1] == "blob":
		blob, ok := f.blob(args[2])
		if !ok {
			return nil, fmt.Errorf("unknown blob %q", args[2])
		}
		return append([]byte(nil), blob...), nil
	default:
		return nil, fmt.Errorf("unexpected Git read: %q", strings.Join(args, " "))
	}
}

func (f *stagedSnapshotGitFake) blob(id string) ([]byte, bool) {
	switch id {
	case f.oldBlob:
		return f.oldData, true
	case f.newBlob:
		return f.newData, true
	default:
		return nil, false
	}
}

func TestGitSnapshotterUsesInjectedReaderAndPatchRenderer(t *testing.T) {
	fake := &stagedSnapshotGitFake{
		oldBlob: strings.Repeat("1", 40),
		newBlob: strings.Repeat("2", 40),
		oldData: []byte("old indexed content\n"),
		newData: []byte("new staged content\n"),
	}
	patchCalls := 0
	snapshotter := GitSnapshotter{
		Reader: fake,
		Patch: func(_ context.Context, path string, before, after []byte) (string, error) {
			patchCalls++
			if path != "file.txt" || string(before) != string(fake.oldData) || string(after) != string(fake.newData) {
				return "", fmt.Errorf("patch input was not the captured blob pair")
			}
			return "fake unified patch\n", nil
		},
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("unstaged worktree drift\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	captured, err := snapshotter.Capture(t.Context(), "repo", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(captured.Snapshot.Files) != 1 || !strings.Contains(captured.Snapshot.Files[0].Patch, "fake unified patch") {
		t.Fatalf("capture did not retain the fake-rendered staged patch: %+v", captured.Snapshot)
	}
	if string(captured.Bytes["file.txt"].After) != string(fake.newData) {
		t.Fatalf("capture read worktree bytes instead of staged blob: %q", captured.Bytes["file.txt"].After)
	}

	evidence, err := snapshotter.EvidenceFile(t.Context(), dir, captured.Snapshot.Files[0])
	if err != nil || !evidence.CompletePatch || evidence.Patch != "fake unified patch\n" {
		t.Fatalf("evidence did not use injected blob reader and patch renderer: %+v, %v", evidence, err)
	}
	if fake.calls == 0 || patchCalls != 2 {
		t.Fatalf("reader calls=%d patch calls=%d", fake.calls, patchCalls)
	}
}

func TestGitSnapshotterRejectsUnmergedIndexUsingInjectedReader(t *testing.T) {
	fake := &stagedSnapshotGitFake{
		oldBlob: strings.Repeat("1", 40),
		newBlob: strings.Repeat("2", 40),
		oldData: []byte("old\n"),
		newData: []byte("new\n"),
	}
	reader := unmergedSnapshotGitFake{stagedSnapshotGitFake: fake}
	_, err := (GitSnapshotter{Reader: reader}).Capture(t.Context(), "repo", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "unmerged") {
		t.Fatalf("capture error = %v, want explicit unmerged-index refusal", err)
	}
}

type unmergedSnapshotGitFake struct{ *stagedSnapshotGitFake }

func (f unmergedSnapshotGitFake) Read(ctx context.Context, dir string, input []byte, args ...string) ([]byte, error) {
	if len(args) == 3 && args[0] == "ls-files" && args[1] == "--stage" && args[2] == "-z" {
		return []byte("100644 " + f.newBlob + " 1\tfile.txt\x00100644 " + f.newBlob + " 2\tfile.txt\x00"), nil
	}
	return f.stagedSnapshotGitFake.Read(ctx, dir, input, args...)
}

var _ GitCommandReader = (*stagedSnapshotGitFake)(nil)
var _ GitCommandReader = unmergedSnapshotGitFake{}
var _ GitCommandReader = (*repositorySnapshotGitFake)(nil)

type immutableBlobGitFake map[string][]byte

func (f immutableBlobGitFake) Read(_ context.Context, _ string, _ []byte, args ...string) ([]byte, error) {
	if len(args) != 3 || args[0] != "cat-file" {
		return nil, fmt.Errorf("unexpected immutable blob read: %q", strings.Join(args, " "))
	}
	blob, ok := f[args[2]]
	if !ok {
		return nil, fmt.Errorf("unknown immutable blob %q", args[2])
	}
	switch args[1] {
	case "-s":
		return []byte(fmt.Sprint(len(blob))), nil
	case "blob":
		return append([]byte(nil), blob...), nil
	default:
		return nil, fmt.Errorf("unexpected immutable blob operation %q", args[1])
	}
}

var _ GitCommandReader = immutableBlobGitFake{}
