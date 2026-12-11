package stagedmessages

import (
	"context"
	"testing"

	"git-control-tower/internal/reviewjobs"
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
	paths, err := service.CommitCandidatePaths(ctx, "repo", []string{"head.go", "next.go"})
	if err != nil || len(paths) != 1 || paths[0] != "head.go" {
		t.Fatalf("candidate paths = %v, err = %v", paths, err)
	}
	paths, err = service.CommitCandidatePaths(ctx, "repo", []string{"next.go"})
	if err != nil || len(paths) != 0 {
		t.Fatalf("partial head candidate = %v, err = %v", paths, err)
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
