package stagedmessages

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git-control-tower/internal/reviewjobs"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func TestSamePathSetRequiresExactUniqueMembership(t *testing.T) {
	tests := []struct {
		name     string
		paths    []string
		included map[string]struct{}
		want     bool
	}{
		{name: "exact", paths: []string{"a.go", "b.go"}, included: map[string]struct{}{"a.go": {}, "b.go": {}}, want: true},
		{name: "extra staged path", paths: []string{"a.go"}, included: map[string]struct{}{"a.go": {}, "other.go": {}}},
		{name: "missing staged path", paths: []string{"a.go", "b.go"}, included: map[string]struct{}{"a.go": {}}},
		{name: "duplicate selection path", paths: []string{"a.go", "a.go"}, included: map[string]struct{}{"a.go": {}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := samePathSet(test.paths, test.included); got != test.want {
				t.Fatalf("samePathSet(%v, %v) = %t, want %t", test.paths, test.included, got, test.want)
			}
		})
	}
}

func TestCommitCandidatePathsStayBoundToQueueHead(t *testing.T) {
	service, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	entry := reviewjobs.WorktreeQueueEntry{
		ID: "head", RepositoryID: "repo", JobID: "job-head", SnapshotDigest: "head-digest",
		Paths: []string{"head.go"}, RequestKey: "head-request", State: reviewjobs.WorktreeQueueQueued,
	}
	if _, _, err := store.EnqueueWorktreeQueue(ctx, entry); err != nil {
		t.Fatal(err)
	}
	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.UpdateWorktreeQueueEntry(ctx, "repo", "head", "head", queue.Revision, reviewjobs.WorktreeQueueCommitPending, ""); err != nil {
		t.Fatal(err)
	}
	candidate, err := service.CommitCandidate(ctx, "repo", []string{"head.go", "next.go"})
	if err != nil || len(candidate.Paths) != 1 || candidate.Paths[0] != "head.go" {
		t.Fatalf("candidate paths = %v, err = %v", candidate.Paths, err)
	}
	candidate, err = service.CommitCandidate(ctx, "repo", []string{"next.go"})
	if err != nil || len(candidate.Paths) != 0 {
		t.Fatalf("partial head candidate = %v, err = %v", candidate.Paths, err)
	}
}

func TestQueueCommitRevalidationRejectsReplacementEvenWithSameStagedBytes(t *testing.T) {
	ctx := t.Context()
	service, store, _, _ := serviceFixture(t)
	dir := t.TempDir()
	content := []byte("reviewed staged bytes\n")
	blob, err := gitBlobID("sha1", content)
	if err != nil {
		t.Fatal(err)
	}
	reader := &repositorySnapshotGitFake{head: []byte("base-head\n"), blobs: map[string][]byte{blob: content}}
	headFile := snapshotFixtureFile{
		path: "head.go", oldID: strings.Repeat("0", 40), newID: blob, oldMode: "000000", newMode: "100644", status: "A",
	}
	reader.setManifest([]snapshotFixtureFile{headFile})
	service.snapshots = GitSnapshotter{Reader: reader}
	paths := []string{"head.go"}
	reserve := func(id string) reviewjobs.WorktreeQueue {
		t.Helper()
		if _, err := service.QueueWorktreeSelection(ctx, "repo", dir, &v1.QueueWorktreeSelectionRequest{
			SelectionId: id, Source: v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_HEAD_TO_INDEX,
			Paths: paths, PreserveStagedCommitHead: true,
		}); err != nil {
			t.Fatal(err)
		}
		queue, err := store.ListWorktreeQueue(ctx, "repo")
		if err != nil {
			t.Fatal(err)
		}
		queue, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", id, id, queue.Revision, reviewjobs.WorktreeQueueCommitPending, "")
		if err != nil {
			t.Fatal(err)
		}
		return queue
	}
	reserved := reserve("original")
	admitted, err := service.AdmitQueueCommit(ctx, "repo", dir, paths)
	if err != nil || admitted.EntryID != "original" || !sameWorktreePathSet(admitted.Paths, paths) {
		t.Fatalf("original admission = %+v, %v", admitted, err)
	}
	if err := service.RevalidateQueueCommit(ctx, "repo", dir, paths, admitted); err != nil {
		t.Fatalf("unchanged admission should revalidate: %v", err)
	}
	restored, _, err := store.UpdateWorktreeQueueEntry(ctx, "repo", "original", "original", reserved.Revision, reviewjobs.WorktreeQueueStaged, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RemoveWorktreeQueueEntry(ctx, "repo", "original", restored.Revision); err != nil {
		t.Fatal(err)
	}
	reserve("replacement")
	current, err := service.AdmitQueueCommit(ctx, "repo", dir, paths)
	if err != nil || current.SnapshotDigest != admitted.SnapshotDigest {
		t.Fatalf("replacement must be valid with the same immutable bytes: %+v, %v", current, err)
	}
	if err := service.RevalidateQueueCommit(ctx, "repo", dir, paths, admitted); !errors.Is(err, ErrConflict) {
		t.Fatalf("original checked reservation admitted its replacement: %v", err)
	}

	writeFixture(t, dir, "tail.go", string(content))
	reader.untracked = []byte("tail.go\x00")
	if _, err := service.QueueWorktreeSelection(ctx, "repo", dir, &v1.QueueWorktreeSelectionRequest{
		SelectionId: "tail", Source: v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE,
		Paths: []string{"tail.go"},
	}); err != nil {
		t.Fatal(err)
	}
	tailFile := headFile
	tailFile.path = "tail.go"
	reader.setManifest([]snapshotFixtureFile{headFile, tailFile})
	reader.untracked = nil
	if err := service.RevalidateQueueCommit(ctx, "repo", dir, []string{"head.go", "tail.go"}, current); err != nil {
		t.Fatalf("independent captured tail must not invalidate the checked head: %v", err)
	}
	if err := service.CompleteQueueCommit(ctx, "repo", admitted.EntryID, admitted.SnapshotDigest); err != nil {
		t.Fatalf("completion of an already retired reservation should be harmless: %v", err)
	}
	wrong := current
	wrong.SnapshotDigest = "different-snapshot"
	if err := service.CompleteQueueCommit(ctx, "repo", wrong.EntryID, wrong.SnapshotDigest); !errors.Is(err, ErrConflict) {
		t.Fatalf("queue settlement accepted a different snapshot: %v", err)
	}
	for range 2 {
		if err := service.CompleteQueueCommit(ctx, "repo", current.EntryID, current.SnapshotDigest); err != nil {
			t.Fatal(err)
		}
	}
	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil || len(queue.Entries) != 1 || queue.Entries[0].ID != "tail" || queue.StageDispatchEntryID != "tail" {
		t.Fatalf("settlement did not advance exactly once to the captured tail: %+v, %v", queue, err)
	}
}

func TestRecordStagedQueueSelectionsChecksCompleteImmutableSubjects(t *testing.T) {
	ctx := t.Context()
	service, store, _, _ := serviceFixture(t)
	dir := t.TempDir()
	content := []byte("saved selection\n")
	wanted, err := gitBlobID("sha1", content)
	if err != nil {
		t.Fatal(err)
	}
	drifted, err := gitBlobID("sha1", []byte("newer file\n"))
	if err != nil {
		t.Fatal(err)
	}
	reader := &repositorySnapshotGitFake{
		head:      []byte("base-head\n"),
		untracked: []byte("exact.go\x00changed.go\x00a.go\x00b.go\x00unrelated.go\x00"),
	}
	service.snapshots = GitSnapshotter{Reader: reader}
	for id, paths := range map[string][]string{
		"exact": {"exact.go"}, "changed": {"changed.go"}, "partial": {"a.go", "b.go"}, "unrelated": {"unrelated.go"},
	} {
		for _, path := range paths {
			writeFixture(t, dir, path, string(content))
		}
		if _, err := service.QueueWorktreeSelection(ctx, "repo", dir, &v1.QueueWorktreeSelectionRequest{
			SelectionId: id, Source: v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE, Paths: paths,
		}); err != nil {
			t.Fatal(err)
		}
	}
	var manifest []snapshotFixtureFile
	for path, blob := range map[string]string{"exact.go": wanted, "changed.go": drifted, "a.go": wanted, "unrelated.go": wanted} {
		manifest = append(manifest, snapshotFixtureFile{path: path, oldID: strings.Repeat("0", 40), newID: blob, oldMode: "000000", newMode: "100644", status: "A"})
	}
	reader.setManifest(manifest)
	for range 2 {
		if err := service.RecordStagedQueueSelections(ctx, "repo", dir, []string{"exact.go", "changed.go", "a.go"}); err != nil {
			t.Fatal(err)
		}
	}
	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]reviewjobs.WorktreeQueueState{
		"exact": reviewjobs.WorktreeQueueStaged, "changed": reviewjobs.WorktreeQueueStale,
		"partial": reviewjobs.WorktreeQueueQueued, "unrelated": reviewjobs.WorktreeQueueQueued,
	}
	if len(queue.Entries) != len(states) {
		t.Fatalf("unexpected queue entries: %+v", queue.Entries)
	}
	for _, entry := range queue.Entries {
		if entry.State != states[entry.ID] {
			t.Errorf("selection %s: got state %v, want %v", entry.ID, entry.State, states[entry.ID])
		}
	}
	receipt, err := service.UpdateWorktreeQueue(ctx, "repo", dir, &v1.UpdateWorktreeSuggestionQueueEntryRequest{
		RepositoryId: "repo", EntryId: "exact", ExpectedHeadEntryId: queue.Entries[0].ID,
		ExpectedRevision: queue.Revision, State: v1.WorktreeSuggestionQueueState_WORKTREE_SUGGESTION_QUEUE_STATE_QUEUED,
	})
	if err != nil || receipt.GetChangedEntry().GetState() != v1.WorktreeSuggestionQueueState_WORKTREE_SUGGESTION_QUEUE_STATE_STAGED || receipt.GetQueue().GetRevision() != queue.Revision {
		t.Fatalf("stale client status overwrote the staged receipt: %+v, %v", receipt, err)
	}
}

func TestCommitPendingQueueTailAllowsOnlyCompleteDisjointQueuedSelections(t *testing.T) {
	head := []string{"head.go"}
	tests := []struct {
		name    string
		tail    []reviewjobs.WorktreeQueueEntry
		staged  map[string]struct{}
		wantErr bool
	}{
		{
			name:   "complete later selection",
			tail:   []reviewjobs.WorktreeQueueEntry{{ID: "next", State: reviewjobs.WorktreeQueueQueued, Paths: []string{"next.go", "next_test.go"}}},
			staged: map[string]struct{}{"head.go": {}, "next.go": {}, "next_test.go": {}},
		},
		{
			name:   "partial later selection",
			tail:   []reviewjobs.WorktreeQueueEntry{{ID: "next", State: reviewjobs.WorktreeQueueStaged, Paths: []string{"next.go", "next_test.go"}}},
			staged: map[string]struct{}{"head.go": {}, "next.go": {}}, wantErr: true,
		},
		{
			name:   "unowned extra",
			tail:   []reviewjobs.WorktreeQueueEntry{{ID: "next", State: reviewjobs.WorktreeQueueQueued, Paths: []string{"next.go"}}},
			staged: map[string]struct{}{"head.go": {}, "next.go": {}, "manual.go": {}}, wantErr: true,
		},
		{
			name:   "overlapping queued selection",
			tail:   []reviewjobs.WorktreeQueueEntry{{ID: "next", State: reviewjobs.WorktreeQueueQueued, Paths: []string{"head.go"}}},
			staged: map[string]struct{}{"head.go": {}}, wantErr: true,
		},
		{
			name:   "later failed selection",
			tail:   []reviewjobs.WorktreeQueueEntry{{ID: "next", State: reviewjobs.WorktreeQueueFailed, Paths: []string{"next.go"}}},
			staged: map[string]struct{}{"head.go": {}, "next.go": {}}, wantErr: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			selected, err := stagedCommitPendingTail(test.tail, head, test.staged)
			if (err != nil) != test.wantErr {
				t.Fatalf("validation error = %v, want error %t", err, test.wantErr)
			}
			if !test.wantErr && len(selected) != len(test.tail) {
				t.Fatalf("selected tail = %#v, want %d entries", selected, len(test.tail))
			}
		})
	}
}
