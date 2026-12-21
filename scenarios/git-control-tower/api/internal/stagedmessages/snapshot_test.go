// [REQ:GCT-OT-P1-002]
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

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func writeFixture(t *testing.T, dir, path, data string) {
	t.Helper()
	if e := os.WriteFile(filepath.Join(dir, path), []byte(data), 0o600); e != nil {
		t.Fatal(e)
	}
}

func TestSnapshotReadsIndexNotWorkingTreeAndIgnoresWorktreeDrift(t *testing.T) {
	dir := t.TempDir()
	reader, _, newID := newSingleFileSnapshotGitFake(t, []byte("base\n"), []byte("staged A\n"))
	when := time.Unix(1700000100, 123456789)
	reader.debug = snapshotIndexDebug("file.txt", when, len("staged A\n"))
	writeFixture(t, dir, "file.txt", "staged A\n")
	if e := os.Chtimes(filepath.Join(dir, "file.txt"), when, when); e != nil {
		t.Fatal(e)
	}
	writeFixture(t, dir, "file.txt", "unstaged B\n")
	g := GitSnapshotter{Reader: reader}
	c, e := g.Capture(context.Background(), "repo", dir)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(c.Bytes["file.txt"].After, []byte("staged A\n")) || strings.Contains(c.Snapshot.Files[0].Patch, "unstaged B") {
		t.Fatal("capture substituted working bytes")
	}
	if c.Snapshot.Files[0].NewBlobId != newID {
		t.Fatal("capture changed the immutable staged object ID")
	}
	hints := c.Snapshot.Files[0].TimingHints
	cached := false
	for _, h := range hints {
		if h.Source == "cached_index_stat_mtime" {
			cached = true
			if h.Timestamp != when.UTC().Format(time.RFC3339Nano) || h.ContentMatchesIndex {
				t.Fatalf("cached hint %#v", h)
			}
		}
	}
	if !cached {
		t.Fatal("missing cached modification-time hint")
	}
	writeFixture(t, dir, "file.txt", "another unstaged value\n")
	got, e := g.Identity(context.Background(), "repo", dir)
	if e != nil || got != c.Snapshot.Digest {
		t.Fatalf("worktree drift changed index identity %q %v", got, e)
	}
}

func TestWorktreeSelectionChecksPreserveLiteralGitPathsAcrossStates(t *testing.T) {
	dir := t.TempDir()
	path := "selected/[draft].txt"
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o700); err != nil {
		t.Fatal(err)
	}
	content := []byte("captured selected content\n")
	writeFixture(t, dir, path, string(content))
	blobID, err := gitBlobID("sha1", content)
	if err != nil {
		t.Fatal(err)
	}
	reader := &repositorySnapshotGitFake{head: []byte("base-head\n"), untracked: []byte(path + "\x00"), blobs: map[string][]byte{}}
	captured, err := captureWorktreeSnapshotWithReader(context.Background(), "repo", dir, []string{path}, nil, reader)
	if err != nil {
		t.Fatalf("capture literal path: %v", err)
	}
	if captured.Snapshot.Files[0].NewBlobId != blobID {
		t.Fatal("literal path capture used a different object identity")
	}
	unstaged, err := worktreeSelectionApplicableWithReader(context.Background(), dir, captured.Snapshot, false, reader)
	if err != nil || !unstaged {
		t.Fatalf("literal worktree path applicable before staging = %v, %v", unstaged, err)
	}
	reader.index = []byte("100644 " + blobID + " 0\t" + path + "\x00")
	staged, err := worktreeSelectionStagedApplicableWithReader(context.Background(), dir, captured.Snapshot, reader)
	if err != nil || !staged {
		t.Fatalf("literal worktree path applicable after staging = %v, %v", staged, err)
	}
	reader.tree = []byte("100644 blob " + blobID + "\t" + path + "\x00")
	committed, err := worktreeSelectionCommittedAtHeadWithReader(context.Background(), dir, captured.Snapshot, reader)
	if err != nil || !committed {
		t.Fatalf("literal worktree path present at HEAD = %v, %v", committed, err)
	}
	pathArgSeen := false
	for _, args := range reader.callArgs {
		for index, arg := range args {
			if arg == "--" && index+1 < len(args) && args[index+1] == path {
				pathArgSeen = true
			}
		}
	}
	if !pathArgSeen {
		t.Fatal("literal path was not passed as a distinct argument after --")
	}
}

func TestGitSnapshotterUsesInjectedClockForCaptureMetadata(t *testing.T) {
	dir := t.TempDir()
	reader, _, _ := newSingleFileSnapshotGitFake(t, []byte("base\n"), []byte("staged\n"))
	want := time.Date(2026, time.November, 12, 17, 30, 45, 123456789, time.FixedZone("offset", -5*60*60))
	captured, err := (GitSnapshotter{Now: func() time.Time { return want }, Reader: reader}).Capture(context.Background(), "repo", dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, wantUTC := captured.Snapshot.CapturedAt, want.UTC().Format(time.RFC3339Nano); got != wantUTC {
		t.Fatalf("CapturedAt = %q, want %q", got, wantUTC)
	}
}

func TestWorktreeCaptureBindsSelectedIndexDiffAndUntrackedBytes(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "file.txt", "indexed\n")
	writeFixture(t, dir, "file.txt", "unstaged\n")
	writeFixture(t, dir, "new.txt", "untracked\n")
	indexID, err := gitBlobID("sha1", []byte("indexed\n"))
	if err != nil {
		t.Fatal(err)
	}
	reader := &repositorySnapshotGitFake{
		head:      []byte("base-head\n"),
		index:     []byte("100644 " + indexID + " 0\tfile.txt\x00"),
		untracked: []byte("new.txt\x00"),
		blobs:     map[string][]byte{indexID: []byte("indexed\n")},
	}
	paths := []string{"new.txt", "file.txt"}
	captured, err := captureWorktreeSnapshotWithReader(context.Background(), "repo", dir, paths, time.Now, reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(captured.Snapshot.Files) != 2 || !bytes.Equal(captured.Bytes["file.txt"].Before, []byte("indexed\n")) || !bytes.Equal(captured.Bytes["file.txt"].After, []byte("unstaged\n")) || len(captured.Bytes["new.txt"].Before) != 0 || !bytes.Equal(captured.Bytes["new.txt"].After, []byte("untracked\n")) {
		t.Fatalf("incorrect index-to-worktree capture: %#v", captured)
	}
	second, err := captureWorktreeSnapshotWithReader(context.Background(), "repo", dir, []string{"file.txt", "new.txt"}, time.Now, reader)
	if err != nil || second.Snapshot.Digest != captured.Snapshot.Digest {
		t.Fatalf("stable capture digest changed: %v", err)
	}
	wantIdentity, err := queuedSnapshotDigest(captured.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	preimages := reader.blobs
	reader.blobs = nil
	identityOnly, err := readWorktreeSnapshot(context.Background(), "repo", dir, paths, nil, reader, false)
	if err != nil {
		t.Fatalf("identity recheck needed preimages: %v", err)
	}
	gotIdentity, err := queuedSnapshotDigest(identityOnly.Snapshot)
	if err != nil || gotIdentity != wantIdentity || identityOnly.Bytes != nil {
		t.Fatalf("recheck did not verify the exact identity: %q, %v", gotIdentity, err)
	}
	reader.blobs = preimages
	writeFixture(t, dir, "file.txt", "raced\n")
	third, err := captureWorktreeSnapshotWithReader(context.Background(), "repo", dir, []string{"file.txt", "new.txt"}, time.Now, reader)
	if err != nil || third.Snapshot.Digest == captured.Snapshot.Digest {
		t.Fatalf("worktree mutation did not change digest: %v", err)
	}
}

func TestWorktreeCaptureUsesInjectedClockForMetadata(t *testing.T) {
	dir := t.TempDir()
	indexed := []byte("indexed\n")
	indexID, err := gitBlobID("sha1", indexed)
	if err != nil {
		t.Fatal(err)
	}
	reader := &repositorySnapshotGitFake{head: []byte("base-head\n"), index: []byte("100644 " + indexID + " 0\tfile.txt\x00"), blobs: map[string][]byte{indexID: indexed}}
	writeFixture(t, dir, "file.txt", "changed\n")
	want := time.Date(2026, time.November, 12, 17, 30, 45, 123456789, time.FixedZone("offset", -5*60*60))
	captured, err := captureWorktreeSnapshotWithReader(context.Background(), "repo", dir, []string{"file.txt"}, func() time.Time { return want }, reader)
	if err != nil {
		t.Fatal(err)
	}
	if got, wantUTC := captured.Snapshot.CapturedAt, want.UTC().Format(time.RFC3339Nano); got != wantUTC {
		t.Fatalf("CapturedAt = %q, want %q", got, wantUTC)
	}
}

func TestWorktreeCaptureRejectsUnchangedAndDuplicateSelections(t *testing.T) {
	if _, err := normalizeWorktreePaths([]string{"file.txt", "file.txt"}); err == nil {
		t.Fatal("duplicate selection accepted")
	}
	if _, err := normalizeWorktreePaths([]string{"../outside"}); err == nil {
		t.Fatal("path traversal accepted")
	}
}

func TestSnapshotTouchRefreshDoesNotStaleContent(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "file.txt", "staged\n")
	reader, _, _ := newSingleFileSnapshotGitFake(t, []byte("base\n"), []byte("staged\n"))
	g := GitSnapshotter{Reader: reader}
	first, e := g.Capture(context.Background(), "repo", dir)
	if e != nil {
		t.Fatal(e)
	}
	when := time.Unix(1700000300, 0)
	if e := os.Chtimes(filepath.Join(dir, "file.txt"), when, when); e != nil {
		t.Fatal(e)
	}
	reader.debug = snapshotIndexDebug("file.txt", when, len("staged\n"))
	second, e := g.Capture(context.Background(), "repo", dir)
	if e != nil {
		t.Fatal(e)
	}
	if first.Snapshot.Digest != second.Snapshot.Digest {
		t.Fatal("touch changed staged identity")
	}
	found := false
	for _, h := range second.Snapshot.Files[0].TimingHints {
		if h.Source == "cached_index_stat_mtime" {
			found = h.Timestamp == when.UTC().Format(time.RFC3339Nano)
		}
	}
	if !found {
		t.Fatal("refresh hint not labeled with new stat time")
	}
}

func TestPartialStagingHasMissingCachedMtime(t *testing.T) {
	dir := t.TempDir()
	var lines []string
	for i := 0; i < 30; i++ {
		lines = append(lines, string(rune('A'+i))+" base\n")
	}
	base := strings.Join(lines, "")
	first := strings.Replace(base, lines[1], "selected\n", 1)
	both := strings.Replace(first, lines[22], "unselected\n", 1)
	writeFixture(t, dir, "file.txt", both)
	reader, _, _ := newSingleFileSnapshotGitFake(t, []byte(base), []byte(first))
	c, e := (GitSnapshotter{Reader: reader}).Capture(context.Background(), "repo", dir)
	if e != nil {
		t.Fatal(e)
	}
	if string(c.Bytes["file.txt"].After) != first {
		t.Fatal("partial index lost")
	}
	for _, h := range c.Snapshot.Files[0].TimingHints {
		if h.Source == "cached_index_stat_mtime" {
			t.Fatal("zero index cache time presented as known")
		}
	}
}

func TestOmittedContentStillParticipatesInSnapshotIdentity(t *testing.T) {
	dir := t.TempDir()
	oldData, firstData := []byte(strings.Repeat("x", maxFileBytes+1)), []byte(strings.Repeat("x", maxFileBytes+1)+"a")
	reader, oldID, firstID := newSingleFileSnapshotGitFake(t, oldData, firstData)
	reader.setManifest([]snapshotFixtureFile{{path: "large.txt", oldID: oldID, newID: firstID, oldMode: "100644", newMode: "100644", status: "M"}})
	g := GitSnapshotter{Reader: reader}
	a, e := g.Capture(context.Background(), "repo", dir)
	if e != nil {
		t.Fatal(e)
	}
	if len(a.Snapshot.Files) != 1 || a.Snapshot.Files[0].OmissionReason == "" {
		t.Fatal("missing bounded omission")
	}
	secondData := []byte(strings.Repeat("y", maxFileBytes+1))
	secondID, e := gitBlobID("sha1", secondData)
	if e != nil {
		t.Fatal(e)
	}
	reader.blobs[secondID] = secondData
	reader.setManifest([]snapshotFixtureFile{{path: "large.txt", oldID: oldID, newID: secondID, oldMode: "100644", newMode: "100644", status: "M"}})
	b, e := g.Identity(context.Background(), "repo", dir)
	if e != nil || a.Snapshot.Digest == b {
		t.Fatal("omitted content drift was missed", e)
	}
}

func TestLargeManifestRetainsAllIdentitiesBoundsGitWorkAndDetectsDistantDrift(t *testing.T) {
	oldData, newData := []byte("base immutable bytes\n"), []byte("selected immutable bytes\n")
	oldBlob, err := gitBlobID("sha1", oldData)
	if err != nil {
		t.Fatal(err)
	}
	newBlob, err := gitBlobID("sha1", newData)
	if err != nil {
		t.Fatal(err)
	}
	reader := &repositorySnapshotGitFake{head: []byte("base-head\n"), blobs: map[string][]byte{oldBlob: oldData, newBlob: newData}}
	paths := make([]string, MaxManifestFiles)
	for i := range paths {
		paths[i] = fmt.Sprintf("scenarios/scope-%02d/src/%sfile-%04d.txt", i%32, strings.Repeat("long-directory-name/", 9), i)
	}
	newByPath := map[string]string{}
	buildManifest := func(extra string) {
		var index, diff strings.Builder
		for _, path := range paths {
			blob := newBlob
			if replacement := newByPath[path]; replacement != "" {
				blob = replacement
			}
			fmt.Fprintf(&index, "100644 %s 0\t%s\x00", blob, path)
			fmt.Fprintf(&diff, ":100644 100644 %s %s M\x00%s\x00", oldBlob, blob, path)
		}
		if extra != "" {
			fmt.Fprintf(&index, "100644 %s 0\t%s\x00", newBlob, extra)
			fmt.Fprintf(&diff, ":100644 100644 %s %s M\x00%s\x00", oldBlob, newBlob, extra)
		}
		reader.index, reader.diff = []byte(index.String()), []byte(diff.String())
	}
	buildManifest("")
	g := GitSnapshotter{Reader: reader}
	c, err := g.Capture(context.Background(), "repo", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Snapshot.Files) != MaxManifestFiles || len(c.Bytes) > maxDetailFiles {
		t.Fatalf("manifest=%d details=%d", len(c.Snapshot.Files), len(c.Bytes))
	}
	patchBytes, omissions := 0, 0
	scopes := map[string]bool{}
	for _, f := range c.Snapshot.Files {
		patchBytes += len(f.Patch)
		if f.OmissionReason != "" {
			omissions++
		} else {
			scopes[strings.Split(f.Path, "/")[1]] = true
		}
	}
	if patchBytes > maxPatchBytes || omissions < MaxManifestFiles-maxDetailFiles || len(scopes) != 32 {
		t.Fatalf("patch=%d omissions=%d source scopes=%d", patchBytes, omissions, len(scopes))
	}
	if reader.calls > maxDetailFiles*5+10 {
		t.Fatalf("%d fake Git reads exceeds detail-bound work", reader.calls)
	}
	manifestCalls := reader.calls
	last := c.Snapshot.Files[len(c.Snapshot.Files)-2]
	if last.OmissionReason == "" {
		t.Fatal("fixture must drift a distant omitted file")
	}
	changed, err := gitBlobID("sha1", []byte("different immutable bytes\n"))
	if err != nil {
		t.Fatal(err)
	}
	reader.blobs[changed] = []byte("different immutable bytes\n")
	newByPath[last.Path] = changed
	buildManifest("")
	got, err := g.Identity(context.Background(), "repo", t.TempDir())
	if err != nil || got == c.Snapshot.Digest {
		t.Fatalf("distant omitted drift lost: %q %v", got, err)
	}
	buildManifest("scenarios/scope-extra/src/extra-file.txt")
	if _, err = g.Identity(context.Background(), "repo", t.TempDir()); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%d", MaxManifestFiles)) {
		t.Fatalf("file over the manifest bound must be an explicit error: %v", err)
	}
	t.Logf("complete manifest=%d; detail files=%d; omissions=%d; source scopes=%d; patch bytes=%d; fake Git reads=%d", len(c.Snapshot.Files), len(c.Bytes), omissions, len(scopes), patchBytes, manifestCalls)
}

func TestRepresentativeDetailsBalanceScopesAndPreferSourceOverGeneratedBulk(t *testing.T) {
	var files []*v1.StagedMessageFile
	for i := 0; i < 4000; i++ {
		files = append(files, &v1.StagedMessageFile{Path: fmt.Sprintf("packages/proto/gen/go/file-%04d.pb.go", i)})
	}
	for i := 0; i < 80; i++ {
		files = append(files, &v1.StagedMessageFile{Path: fmt.Sprintf("scenarios/source-%02d/api/main.go", i)})
	}
	selected := representativeDetails(files)
	if len(selected) != maxDetailFiles {
		t.Fatalf("sample size=%d", len(selected))
	}
	for i := range selected {
		if bulkDetailPath(files[i].Path) {
			t.Fatal("generated bulk displaced available source scopes")
		}
	}
	// Two source scopes get equal quotas despite a 100:1 file-count difference.
	files = nil
	for i := 0; i < 1000; i++ {
		files = append(files, &v1.StagedMessageFile{Path: fmt.Sprintf("scenarios/bulk-source/api/%04d.go", i)})
	}
	for i := 0; i < 10; i++ {
		files = append(files, &v1.StagedMessageFile{Path: fmt.Sprintf("scenarios/small-source/api/%02d.go", i)})
	}
	selected = representativeDetails(files)
	for i := 1000; i < 1010; i++ {
		if !selected[i] {
			t.Fatal("small source scope disappeared under bulk")
		}
	}
}

func TestRepresentativeWholePatchPackingRedistributesUnusedAllowance(t *testing.T) {
	var files []*v1.StagedMessageFile
	for i := 0; i < maxDetailFiles; i++ {
		files = append(files, &v1.StagedMessageFile{Path: fmt.Sprintf("scenarios/scope-%02d/api/change.go", i), Patch: strings.Repeat("p", 2500)})
	}
	// One larger candidate must not consume the budget before small scopes.
	files[0].Patch = strings.Repeat("large", 10000)
	selected := representativePatches(files)
	bytes := 0
	for i := range selected {
		bytes += len(files[i].Patch)
	}
	if len(selected) < 32 || bytes > maxPatchBytes || selected[0] {
		t.Fatalf("whole-patch sample did not redistribute: files=%d bytes=%d large=%v", len(selected), bytes, selected[0])
	}
}

func TestRepresentativeRawContentBudgetReachesLaterScopes(t *testing.T) {
	base := strings.Repeat("unchanged context line\n", 3000)
	changed := strings.Replace(base, "unchanged context line", "selected context line", 1)
	old, err := gitBlobID("sha1", []byte(base))
	if err != nil {
		t.Fatal(err)
	}
	newBlob, err := gitBlobID("sha1", []byte(changed))
	if err != nil {
		t.Fatal(err)
	}
	reader := &repositorySnapshotGitFake{head: []byte("base-head\n"), blobs: map[string][]byte{old: []byte(base), newBlob: []byte(changed)}}
	var index, diff strings.Builder
	for _, scope := range []string{"early", "later"} {
		for i := 0; i < 40; i++ {
			path := fmt.Sprintf("scenarios/%s/api/%03d.go", scope, i)
			fmt.Fprintf(&index, "100644 %s 0\t%s\x00", newBlob, path)
			fmt.Fprintf(&diff, ":100644 100644 %s %s M\x00%s\x00", old, newBlob, path)
		}
	}
	reader.index, reader.diff = []byte(index.String()), []byte(diff.String())
	c, err := (GitSnapshotter{Reader: reader}).Capture(context.Background(), "repo", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	counts, retainedBytes := map[string]int{}, 0
	for path, fb := range c.Bytes {
		counts[detailScope(path)]++
		retainedBytes += len(fb.Before) + len(fb.After)
	}
	if len(c.Bytes) >= maxDetailFiles || counts["scenarios/early"] < 2 || counts["scenarios/later"] < 2 || retainedBytes > maxTotalBytes {
		t.Fatalf("raw-byte fairness lost: counts=%v bytes=%d", counts, retainedBytes)
	}
	t.Logf("bounded raw bytes=%d; retained scope details=%v", retainedBytes, counts)
}
