package stagedmessages

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git-control-tower/internal/reviewjobs"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func TestQueueQuickAuthorizationResumesAfterServiceRecreationAndReusesOneJob(t *testing.T) {
	service, _, _, provider, db := serviceFixtureWithDB(t)
	dir := t.TempDir()
	path := "src/queued.go"
	content := []byte("exact captured bytes\n")
	writeQueueReproductionFixture(t, dir, path, string(content))
	blobID, err := gitBlobID("sha1", content)
	if err != nil {
		t.Fatal(err)
	}
	reader := &repositorySnapshotGitFake{head: []byte("base-head\n"), blobs: map[string][]byte{blobID: content}, untracked: []byte(path + "\x00")}
	service.snapshots = GitSnapshotter{Reader: reader}

	selection, err := service.QueueWorktreeSelectionAuthorized(t.Context(), "repo", dir, &v1.QueueWorktreeSelectionRequest{
		SelectionId: "queue-quick-restart", Source: v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE,
		Paths: []string{path}, StartSuggestionMode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK,
	}, "operator-17")
	if err != nil {
		t.Fatalf("persist Queue + Quick: %v", err)
	}
	if provider.starts != 0 {
		t.Fatalf("queue request dispatched provider work before the server progression owner ran: starts=%d", provider.starts)
	}

	// Reopen the durable store and service as if the browser and the original
	// request process disappeared after queue acceptance.
	restartedStore, err := reviewjobs.New(db)
	if err != nil {
		t.Fatal(err)
	}
	restarted := New(restartedStore, GitSnapshotter{Reader: reader}, nil, provider)
	started, err := restarted.StartAuthorizedSuggestionAdmissions(t.Context(), func(context.Context, string) (string, error) { return dir, nil })
	if err != nil || started != 1 {
		t.Fatalf("server recovery started=%d err=%v", started, err)
	}

	queue, err := restartedStore.ListWorktreeQueue(t.Context(), "repo")
	if err != nil || len(queue.Entries) != 1 {
		t.Fatalf("durable queue after recovery=%+v err=%v", queue.Entries, err)
	}
	entry := queue.Entries[0]
	if entry.SelectionID != selection.GetSelectionId() || entry.SnapshotDigest != selection.GetSnapshotDigest() || entry.SuggestionAuthorizedBy != "operator-17" || entry.SuggestionAuthorizedAt == "" || entry.JobID == "" {
		t.Fatalf("server did not bind the recovered job to the exact human-authorized subject: %+v", entry)
	}
	input, decodeErr := decodeDraftInput([]byte(entry.SelectionPayload))
	if decodeErr != nil {
		t.Fatal(decodeErr)
	}
	applicable, applicabilityErr := worktreeSelectionApplicableWithReader(t.Context(), dir, input.Snapshot, true, reader)
	if applicabilityErr != nil || !applicable {
		t.Fatalf("captured subject fails recovery applicability: applicable=%v err=%v snapshot=%+v bytes=%q", applicable, applicabilityErr, input.Snapshot.Files, content)
	}

	requestKey := authorizedQuickRequestKey("repo", entry.SelectionID, entry.SnapshotDigest)
	for i := 0; i < 2; i++ {
		if _, err = restarted.StartQueuedSelection(t.Context(), "repo", dir, &v1.StartQueuedSelectionRequest{
			RepositoryId: "repo", SelectionId: entry.SelectionID, SnapshotDigest: entry.SnapshotDigest,
			RequestKey: requestKey, Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK,
		}); err != nil {
			t.Fatalf("idempotent retry %d: %v", i+1, err)
		}
	}
	jobs, err := restartedStore.List(t.Context())
	if err != nil || len(jobs) != 1 || jobs[0].ID != entry.JobID || jobs[0].IdempotencyKey != "worktree-staged-message:repo:"+requestKey || provider.starts != 1 {
		t.Fatalf("retry created duplicate logical work: jobs=%+v provider_starts=%d err=%v", jobs, provider.starts, err)
	}
}

func TestQueueOnlyCannotPersistSuggestionAuthorization(t *testing.T) {
	service, store, _, provider := serviceFixture(t)
	_, err := service.QueueWorktreeSelection(t.Context(), "repo", t.TempDir(), &v1.QueueWorktreeSelectionRequest{
		SelectionId: "queue-only-cannot-start", Source: v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE,
		Paths: []string{"src/queue-only.go"}, StartSuggestionMode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK,
	})
	if err == nil {
		t.Fatal("Queue-only service route accepted provider-start authorization without a verified human identity")
	}
	queue, listErr := store.ListWorktreeQueue(t.Context(), "repo")
	if listErr == nil && len(queue.Entries) != 0 {
		t.Fatalf("rejected authorization persisted queue entry: %+v", queue.Entries)
	}
	if provider.starts != 0 || provider.searches != 0 {
		t.Fatalf("rejected Queue-only request started provider work: starts=%d searches=%d", provider.starts, provider.searches)
	}
}

func TestQuickAuthorizationCannotBeReusedAfterSelectionChanges(t *testing.T) {
	service, store, _, provider := serviceFixture(t)
	dir := t.TempDir()
	firstPath, addedPath := "src/first.go", "src/added.go"
	firstContent, addedContent := []byte("first immutable bytes\n"), []byte("added immutable bytes\n")
	writeQueueReproductionFixture(t, dir, firstPath, string(firstContent))
	writeQueueReproductionFixture(t, dir, addedPath, string(addedContent))
	firstBlob, err := gitBlobID("sha1", firstContent)
	if err != nil {
		t.Fatal(err)
	}
	addedBlob, err := gitBlobID("sha1", addedContent)
	if err != nil {
		t.Fatal(err)
	}
	reader := &repositorySnapshotGitFake{
		head: []byte("base-head\n"), blobs: map[string][]byte{firstBlob: firstContent, addedBlob: addedContent},
		untracked: []byte(firstPath + "\x00" + addedPath + "\x00"),
	}
	service.snapshots = GitSnapshotter{Reader: reader}
	selection, err := service.QueueWorktreeSelectionAuthorized(t.Context(), "repo", dir, &v1.QueueWorktreeSelectionRequest{
		SelectionId: "quick-subject-change", Source: v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE,
		Paths: []string{firstPath}, StartSuggestionMode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK,
	}, "operator-17")
	if err != nil {
		t.Fatalf("capture authorized Quick selection: %v", err)
	}
	_, err = service.ExtendQueuedSelection(t.Context(), "repo", dir, &v1.ExtendQueuedSelectionRequest{
		SelectionId: selection.SelectionId, ExpectedSnapshotDigest: selection.SnapshotDigest, Paths: []string{addedPath},
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("Queue-only extension reused stale Quick authorization: %v", err)
	}
	unchanged, err := store.ListWorktreeQueue(t.Context(), "repo")
	if err != nil || len(unchanged.Entries) != 1 || !sameWorktreePathSet(unchanged.Entries[0].Paths, []string{firstPath}) || unchanged.Entries[0].SnapshotDigest != selection.SnapshotDigest {
		t.Fatalf("rejected extension changed its previously authorized subject: entries=%+v err=%v", unchanged.Entries, err)
	}
	updated, err := service.ExtendQueuedSelectionAuthorized(t.Context(), "repo", dir, &v1.ExtendQueuedSelectionRequest{
		SelectionId: selection.SelectionId, ExpectedSnapshotDigest: selection.SnapshotDigest,
		Paths: []string{addedPath}, StartSuggestionMode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK,
	}, "operator-18")
	if err != nil || !sameWorktreePathSet(updated.Paths, []string{firstPath, addedPath}) || updated.SnapshotDigest == selection.SnapshotDigest {
		t.Fatalf("fresh Quick authorization did not bind the new exact subject: selection=%+v err=%v", updated, err)
	}
	restarted := New(store, GitSnapshotter{Reader: reader}, nil, provider)
	started, err := restarted.StartAuthorizedSuggestionAdmissions(t.Context(), func(context.Context, string) (string, error) { return dir, nil })
	if err != nil || started != 1 {
		t.Fatalf("freshly authorized immutable selection did not resume: started=%d err=%v", started, err)
	}
	queue, err := store.ListWorktreeQueue(t.Context(), "repo")
	if err != nil || len(queue.Entries) != 1 || !sameWorktreePathSet(queue.Entries[0].Paths, []string{firstPath, addedPath}) || queue.Entries[0].SnapshotDigest != updated.SnapshotDigest || queue.Entries[0].SuggestionAuthorizedBy != "operator-18" || provider.starts != 1 {
		t.Fatalf("progression escaped the freshly authorized subject: entries=%+v starts=%d err=%v", queue.Entries, provider.starts, err)
	}
}

func TestAuthorizedQuickRequestKeyBindsRepositorySelectionAndDigest(t *testing.T) {
	base := authorizedQuickRequestKey("repo", "selection", "sha256:one")
	if len(base) > 200 || base == authorizedQuickRequestKey("repo", "selection", "sha256:two") || base == authorizedQuickRequestKey("other", "selection", "sha256:one") {
		t.Fatalf("idempotency request key is not bounded and subject-bound: %q", base)
	}
	if !strings.HasPrefix(base, "queue-quick:") {
		t.Fatalf("unexpected request key format %q", base)
	}
}
