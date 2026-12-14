package stagedmessages

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git-control-tower/internal/reviewjobs"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

type queueReproductionReader struct {
	inner *repositorySnapshotGitFake
	calls map[string]int
}

func (r *queueReproductionReader) Read(ctx context.Context, dir string, input []byte, args ...string) ([]byte, error) {
	command := "other"
	if len(args) > 0 {
		command = args[0]
	}
	r.calls[command]++
	return r.inner.Read(ctx, dir, input, args...)
}

// This is the bounded offline reproduction of the reported large-head case.
// It measures one correlated queue attempt through immutable capture and
// durable acceptance without launching Git or mutating a repository.
func TestQueueReproduction75FileSelectionPersistsExactSubject(t *testing.T) {
	const selectionID = "repro-75-file-head"
	service, store, _, provider := serviceFixture(t)
	dir := t.TempDir()
	paths := make([]string, 75)
	files := make([]snapshotFixtureFile, 0, len(paths))
	blobs := make(map[string][]byte, len(paths))
	payloadBytes := 0
	for i := range paths {
		paths[i] = fmt.Sprintf("src/group-%02d/file-%03d.txt", i%5, i)
		// Give every path different bytes so blob deduplication cannot make
		// a 75-file capture equivalent to reading one small file.
		line := fmt.Sprintf("synthetic staged selection for file %03d\n", i)
		content := []byte(strings.Repeat(line, 32+i%32))
		blobID, err := gitBlobID("sha1", content)
		if err != nil {
			t.Fatal(err)
		}
		blobs[blobID] = content
		payloadBytes += len(content)
		files = append(files, snapshotFixtureFile{
			path: paths[i], oldID: strings.Repeat("0", 40), newID: blobID,
			oldMode: "000000", newMode: "100644", status: "A",
		})
	}
	git := &repositorySnapshotGitFake{head: []byte("base-head\n"), blobs: blobs}
	git.setManifest(files)
	reader := &queueReproductionReader{inner: git, calls: make(map[string]int)}
	service.snapshots = GitSnapshotter{Reader: reader}

	started := time.Now()
	queued, err := service.QueueWorktreeSelection(context.Background(), "repo", dir, &v1.QueueWorktreeSelectionRequest{
		SelectionId: selectionID, Source: v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_HEAD_TO_INDEX,
		Paths: paths, PreserveStagedCommitHead: true,
	})
	acceptedAt := time.Now()
	if err != nil {
		t.Fatalf("queue correlated 75-file selection: %v", err)
	}
	if queued.GetSelectionId() != selectionID || len(queued.GetPaths()) != len(paths) {
		t.Fatalf("accepted selection identity/paths = %q/%d, want %q/%d", queued.GetSelectionId(), len(queued.GetPaths()), selectionID, len(paths))
	}
	queue, err := store.ListWorktreeQueue(context.Background(), "repo")
	if err != nil {
		t.Fatal(err)
	}
	if len(queue.Entries) != 1 || queue.Entries[0].SelectionID != selectionID || queue.Entries[0].SnapshotDigest != queued.GetSnapshotDigest() {
		t.Fatalf("durable queue does not match accepted immutable subject: %+v", queue.Entries)
	}
	if !sameWorktreePathSet(queue.Entries[0].Paths, paths) {
		t.Fatal("persisted selection does not match the requested path set")
	}
	if provider.starts != 0 || provider.searches != 0 {
		t.Fatalf("queue acceptance unexpectedly started suggestion work: starts=%d searches=%d", provider.starts, provider.searches)
	}
	if reader.calls["diff"] != 2 || reader.calls["ls-files"] != 2 || reader.calls["cat-file"] != 2 {
		t.Fatalf("capture did not use bounded batched reads: calls=%v", reader.calls)
	}
	t.Logf("attempt=%s files=75 payload_bytes=%d capture_and_durable_acceptance=%s git_read_calls=%v accepted_at=%s", selectionID, payloadBytes, acceptedAt.Sub(started), reader.calls, acceptedAt.UTC().Format(time.RFC3339Nano))
}

// Reproduce the reported 75-file staged head followed by a 19-file worktree
// tail. The fixture captures both exact path sets, changes one tail file after
// capture, and proves the stale transition keeps the original 19 paths and
// immutable digest. The fake Git reader prevents any repository mutation.
func TestQueueReproduction75Plus19StaleTailKeepsExactPaths(t *testing.T) {
	const headID = "repro-75-file-head"
	const tailID = "repro-19-file-tail"
	service, store, _, provider := serviceFixture(t)
	dir := t.TempDir()
	headPaths := make([]string, 75)
	tailPaths := make([]string, 19)
	content := []byte("fixture captured bytes\n")
	blobID, err := gitBlobID("sha1", content)
	if err != nil {
		t.Fatal(err)
	}
	files := make([]snapshotFixtureFile, 0, len(headPaths))
	blobs := map[string][]byte{blobID: content}
	for i := range headPaths {
		headPaths[i] = fmt.Sprintf("src/group-%02d/file-%03d.txt", i%5, i)
		files = append(files, snapshotFixtureFile{path: headPaths[i], oldID: strings.Repeat("0", 40), newID: blobID, oldMode: "000000", newMode: "100644", status: "A"})
		writeQueueReproductionFixture(t, dir, headPaths[i], string(content))
	}
	var untracked strings.Builder
	for i := range tailPaths {
		tailPaths[i] = fmt.Sprintf("src/tail/tail-%02d.txt", i)
		writeQueueReproductionFixture(t, dir, tailPaths[i], string(content))
		fmt.Fprintf(&untracked, "%s\x00", tailPaths[i])
	}
	git := &repositorySnapshotGitFake{head: []byte("base-head\n"), blobs: blobs}
	git.setManifest(files)
	git.untracked = []byte(untracked.String())
	service.snapshots = GitSnapshotter{Reader: git}

	head, err := service.QueueWorktreeSelection(context.Background(), "repo", dir, &v1.QueueWorktreeSelectionRequest{
		SelectionId: headID, Source: v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_HEAD_TO_INDEX,
		Paths: headPaths, PreserveStagedCommitHead: true,
	})
	if err != nil {
		t.Fatalf("capture 75-file staged head: %v", err)
	}
	tail, err := service.QueueWorktreeSelection(context.Background(), "repo", dir, &v1.QueueWorktreeSelectionRequest{
		SelectionId: tailID, Source: v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE,
		Paths: tailPaths,
	})
	if err != nil {
		t.Fatalf("capture 19-file worktree tail: %v", err)
	}
	writeQueueReproductionFixture(t, dir, tailPaths[7], "changed after immutable capture\n")
	if _, err = service.FinalizeQueuedSelection(context.Background(), "repo", dir, &v1.FinalizeQueuedSelectionRequest{SelectionId: tailID, ExpectedSnapshotDigest: tail.SnapshotDigest}); err == nil || !strings.Contains(err.Error(), "selected content does not match saved snapshot") {
		t.Fatalf("stale tail mismatch was not detected: %v", err)
	}

	before, err := store.ListWorktreeQueue(context.Background(), "repo")
	if err != nil || len(before.Entries) != 2 {
		t.Fatalf("queue before stale transition=%+v err=%v", before.Entries, err)
	}
	var persistedHead, persistedTail *reviewjobs.WorktreeQueueEntry
	for i := range before.Entries {
		switch before.Entries[i].SelectionID {
		case headID:
			persistedHead = &before.Entries[i]
		case tailID:
			persistedTail = &before.Entries[i]
		}
	}
	if persistedHead == nil || persistedTail == nil || !sameWorktreePathSet(persistedHead.Paths, headPaths) || !sameWorktreePathSet(persistedTail.Paths, tailPaths) || persistedTail.SnapshotDigest != tail.SnapshotDigest {
		t.Fatalf("capture did not preserve exact 75+19 subjects: head=%+v tail=%+v", persistedHead, persistedTail)
	}
	stale, err := service.UpdateWorktreeQueue(context.Background(), "repo", dir, &v1.UpdateWorktreeSuggestionQueueEntryRequest{
		RepositoryId: "repo", EntryId: tailID, ExpectedHeadEntryId: headID, ExpectedRevision: before.Revision,
		State:         v1.WorktreeSuggestionQueueState_WORKTREE_SUGGESTION_QUEUE_STATE_STALE,
		FailureReason: "The saved file versions no longer match the Git index. Review the files and stage the current versions or remove this selection.",
	})
	if err != nil {
		t.Fatalf("persist stale classification: %v", err)
	}
	if stale.GetChangedEntry().GetState() != v1.WorktreeSuggestionQueueState_WORKTREE_SUGGESTION_QUEUE_STATE_STALE || stale.GetChangedEntry().GetSnapshotDigest() != tail.SnapshotDigest {
		t.Fatalf("stale transition changed immutable tail digest/state: %+v", stale.GetChangedEntry())
	}
	queue, err := store.ListWorktreeQueue(context.Background(), "repo")
	if err != nil || len(queue.Entries) != 2 || provider.starts != 0 || provider.searches != 0 {
		t.Fatalf("fixture was not isolated from provider/repository writes: queue=%+v starts=%d searches=%d err=%v", queue.Entries, provider.starts, provider.searches, err)
	}
	if err := validateReproductionPathSets(queue.Entries, headID, headPaths, tailID, tailPaths); err != nil {
		t.Fatal(err)
	}
	for _, entry := range queue.Entries {
		if entry.SelectionID == tailID && (entry.State != reviewjobs.WorktreeQueueStale || entry.SnapshotDigest != tail.SnapshotDigest) {
			t.Fatalf("durable stale tail identity changed: %+v", entry)
		}
	}
	t.Logf("fixture=offline-fake-git head_files=75 tail_files=19 stale_path=%s head_digest=%s tail_digest=%s", tailPaths[7], head.SnapshotDigest, tail.SnapshotDigest)
}

func validateReproductionPathSets(entries []reviewjobs.WorktreeQueueEntry, headID string, headPaths []string, tailID string, tailPaths []string) error {
	for _, entry := range entries {
		want := headPaths
		if entry.SelectionID == tailID {
			want = tailPaths
		} else if entry.SelectionID != headID {
			return fmt.Errorf("unexpected selection %q", entry.SelectionID)
		}
		if !sameWorktreePathSet(entry.Paths, want) {
			return fmt.Errorf("selection %q path set drifted after stale classification: got=%v want=%v", entry.SelectionID, entry.Paths, want)
		}
	}
	return nil
}

func writeQueueReproductionFixture(t *testing.T, dir, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, path, data)
}
