package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/internal/reviewjobs"
	"git-control-tower/internal/stagedmessages"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory/advisory_v1connect"
)

func TestStageWorkerReopensAndApplies75FileGrantWithFakeGit(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	repoDir := filepath.Join(dir, "worktree")
	if err := os.Mkdir(repoDir, 0700); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for i := 0; i < 75; i++ {
		name := fmt.Sprintf("file-%02d.go", i)
		paths = append(paths, name)
		if err := os.WriteFile(filepath.Join(repoDir, name), []byte(fmt.Sprintf("package fixture\n// File %d\n", i)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	repos := newTestRepoStore(t)
	record, err := repos.Upsert(ctx, RepoRecord{Path: repoDir, Name: "stage-worker-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	open := func() (*sql.DB, *reviewjobs.Store) {
		t.Helper()
		db, err := sql.Open("sqlite", filepath.Join(dir, "queue.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		store, err := reviewjobs.New(db)
		if err != nil {
			t.Fatal(err)
		}
		return db, store
	}
	db, store := open()
	reader := newConnectSnapshotGit("fixture-head")
	server := &Server{
		repos:          NewRepoService(repos, NewFakeGitRunner()),
		stagedMessages: stagedmessages.New(store, stagedmessages.GitSnapshotter{Reader: reader}, nil, nil),
	}
	_, admissionEndpoint := rpc.NewAdvisoryServiceHandler(advisoryConnectServer{server: server})
	admissionClient := rpc.NewAdvisoryServiceClient(inProcessHTTPClient(admissionEndpoint), "http://gct.test")
	repo := repositoryIDFor(&record)
	admit := func(client rpc.AdvisoryServiceClient, paths []string) (*connect.Response[v1.QueuedWorktreeSelection], error) {
		return client.QueueWorktreeSelection(authorizedHumanContextWithoutIntent(), connect.NewRequest(&v1.QueueWorktreeSelectionRequest{
			RepositoryId: repo, SelectionId: "fixture-stage-75",
			Source: v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE,
			Paths:  paths, AuthorizeBackgroundStage: true,
			StartSuggestionMode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK,
		}))
	}
	admissionStarted := time.Now()
	response, err := admit(admissionClient, paths)
	acknowledged := time.Now()
	if err != nil {
		t.Fatal(err)
	}
	serverTiming := response.Header().Get("Server-Timing")
	if !strings.HasPrefix(serverTiming, "rigel-queue;dur=") {
		t.Fatalf("Connect response missing admission timing: %q", serverTiming)
	}
	t.Logf("fake fixture Connect admission: %s (%s)", acknowledged.Sub(admissionStarted), serverTiming)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen the queue in a fresh service, with changed worktree bytes and no
	// client involved in stage dispatch.
	db, store = open()
	var expected bytes.Buffer
	for i, path := range paths {
		original := []byte(fmt.Sprintf("package fixture\n// File %d\n", i))
		fmt.Fprintf(&expected, "100644 %s 0\t%s\x00", connectBlobID(original), path)
		if err := os.WriteFile(filepath.Join(repoDir, path), []byte("different worktree version"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	index := filepath.Join(dir, "fixture.index")
	unrelated := []byte("100644 da39a3ee5e6b4b0d3255bfef95601890afd80709 0\toutside.go\x00")
	if err := os.WriteFile(index, unrelated, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FIXTURE_INDEX_PATH", index)
	t.Setenv("FIXTURE_OBJECT_CALLS", filepath.Join(dir, "object-writes"))
	t.Setenv("FIXTURE_INDEX_READS", filepath.Join(dir, "index-reads"))
	script := filepath.Join(dir, "fake-git")
	const body = `#!/usr/bin/env python3
import hashlib, os, sys
from pathlib import Path
args = sys.argv[1:]
if args[0] == "--no-optional-locks":
    args = args[1:]
args = args[2:]
if args[0] == "rev-parse":
    print("sha1" if args[1] == "--show-object-format" else os.environ["FIXTURE_INDEX_PATH"])
elif args[0] == "hash-object":
    assert args[1:] == ["-w", "--stdin-paths", "--no-filters"]
    names = sys.stdin.read().splitlines()
    with open(os.environ["FIXTURE_OBJECT_CALLS"], "a") as log:
        log.write(str(len(names)) + "\n")
    for name in names:
        blob = Path(name).read_bytes()
        print(hashlib.sha1(("blob %d\0" % len(blob)).encode() + blob).hexdigest())
elif args[0] == "update-index":
    index = Path(os.environ["GIT_INDEX_FILE"])
    updates = sys.stdin.buffer.read().split(b"\0")
    index.write_bytes(b"".join(x.replace(b"\t", b" 0\t", 1) + b"\0" for x in updates if x) + index.read_bytes())
else:
    assert args == ["ls-files", "--stage", "-z"]
    with open(os.environ["FIXTURE_INDEX_READS"], "a") as log:
        log.write("read\n")
    sys.stdout.buffer.write(Path(os.environ["GIT_INDEX_FILE"]).read_bytes())
`
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	writer := &ExecGitRunner{GitPath: script}
	reopened := &Server{git: writer, repoLock: NewRepoLock(), repos: NewRepoService(repos, writer), stagedMessages: stagedmessages.New(store, nil, nil, nil)}
	started := time.Now()
	reopened.advanceQueuedStages(ctx, writer, "")
	t.Logf("fake fixture worker apply and settlement: %s", time.Since(started))
	reopened.advanceQueuedStages(ctx, writer, "")
	after, err := os.ReadFile(index)
	if err != nil || !bytes.Equal(after, append(expected.Bytes(), unrelated...)) {
		t.Fatalf("index does not match captured selection and unrelated content: %v", err)
	}
	calls, err := os.ReadFile(os.Getenv("FIXTURE_OBJECT_CALLS"))
	if err != nil || strings.TrimSpace(string(calls)) != "75" {
		t.Fatalf("blob writes were not a single batch: %q, %v", calls, err)
	}
	reads, err := os.ReadFile(os.Getenv("FIXTURE_INDEX_READS"))
	if err != nil || string(reads) != "read\nread\n" {
		t.Fatalf("expected one index read before and one after applying: %q, %v", reads, err)
	}
	queue, err := store.ListWorktreeQueue(ctx, repo)
	if err != nil || len(queue.Entries) != 1 || queue.Entries[0].State != reviewjobs.WorktreeQueueStaged || queue.Entries[0].SnapshotDigest != response.Msg.SnapshotDigest {
		t.Fatalf("worker did not settle exact capture: %+v, %v", queue, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, receiptStore := open()
	receiptServer := &Server{repos: NewRepoService(repos, NewFakeGitRunner()), stagedMessages: stagedmessages.New(receiptStore, nil, nil, nil)}
	mux := http.NewServeMux()
	route, endpoint := rpc.NewAdvisoryServiceHandler(advisoryConnectServer{server: receiptServer})
	mux.Handle(route, endpoint)
	client := rpc.NewAdvisoryServiceClient(inProcessHTTPClient(mux), "http://gct.test")
	request := &v1.GetWorktreeSelectionTimelineRequest{RepositoryId: repo, SelectionId: response.Msg.SelectionId}
	timeline, err := client.GetWorktreeSelectionTimeline(ctx, connect.NewRequest(request))
	if err != nil {
		t.Fatal(err)
	}
	receipt := timeline.Msg
	if receipt.GetSelectionId() != response.Msg.SelectionId || receipt.GetEntryId() != queue.Entries[0].ID ||
		receipt.StageApplyStartedAt == nil || receipt.StageApplyReturnedAt == nil || receipt.FirstStagedAt == nil ||
		receipt.SuggestionAuthorizedAt == nil {
		t.Fatalf("reopened endpoint did not return the exact apply timing: %+v", receipt)
	}
	stamps := []string{receipt.QueueAcceptedAt, *receipt.StageApplyStartedAt, *receipt.StageApplyReturnedAt, *receipt.FirstStagedAt}
	accepted, err := time.Parse(time.RFC3339Nano, receipt.QueueAcceptedAt)
	if err != nil || accepted.Before(admissionStarted) || accepted.After(acknowledged) {
		t.Fatalf("reopened acceptance stamp %q is outside the original Connect attempt: %v", receipt.QueueAcceptedAt, err)
	}
	var previous time.Time
	for _, stamp := range stamps {
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil || at.Before(previous) {
			t.Fatalf("invalid receipt timing order: %v, %v", stamps, err)
		}
		previous = at
	}
	// A lost acknowledgement can outlive the visible group. Replay the same
	// request after retirement without resurrecting a row or capturing new bytes.
	if _, _, err = receiptStore.RemoveWorktreeQueueEntry(ctx, repo, receipt.EntryId, queue.Revision); err != nil {
		t.Fatalf("retire staged selection: %v", err)
	}
	replayed, err := admit(client, paths)
	if err != nil || replayed.Msg.GetSnapshotDigest() != response.Msg.GetSnapshotDigest() || replayed.Msg.GetSelectionId() != response.Msg.GetSelectionId() {
		t.Fatalf("retired selection did not replay the original receipt: %v, %v", replayed, err)
	}
	if _, err = admit(client, paths[:74]); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("same request ID with a different file set was not rejected: %v", err)
	}
	retained, err := client.GetWorktreeSelectionTimeline(ctx, connect.NewRequest(request))
	if err != nil || retained.Msg.GetSuggestionAuthorizedAt() != receipt.GetSuggestionAuthorizedAt() ||
		retained.Msg.GetQueueAcceptedAt() != receipt.GetQueueAcceptedAt() {
		t.Fatalf("retired selection did not retain its original authorization and admission timestamps: %v, %v", retained, err)
	}
	afterReplay, err := receiptStore.ListWorktreeQueue(ctx, repo)
	if err != nil || len(afterReplay.Entries) != 0 || afterReplay.Revision != queue.Revision+1 {
		t.Fatalf("replaying retired admission changed queue membership or revision: %+v, %v", afterReplay, err)
	}

	other, err := repos.Upsert(ctx, RepoRecord{Path: t.TempDir(), Name: "other-repo"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.GetWorktreeSelectionTimeline(ctx, connect.NewRequest(&v1.GetWorktreeSelectionTimelineRequest{
		RepositoryId: repositoryIDFor(&other), SelectionId: response.Msg.SelectionId,
	}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("request for a different repository returned %v", err)
	}
}

type recordingStageWriter struct {
	applied []string
}

func (w *recordingStageWriter) applyCapturedWorktreeToIndex(_ context.Context, _ string, entry reviewjobs.WorktreeQueueEntry) error {
	w.applied = append(w.applied, entry.ID)
	return nil
}

func TestStageWorkerSkipsBusyRepositoryAndRetriesItsGrant(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	repos := newTestRepoStore(t)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "queue.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := reviewjobs.New(db)
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{
		repoLock: NewRepoLock(), repos: NewRepoService(repos, NewFakeGitRunner()),
		stagedMessages: stagedmessages.New(store, nil, nil, nil),
	}
	busyDir := t.TempDir()
	readyDir := t.TempDir()
	for _, fixture := range []struct {
		dir string
		ids []string
	}{
		{busyDir, []string{"a-busy", "a-backlog"}},
		{readyDir, []string{"b-ready"}},
	} {
		record, err := repos.Upsert(ctx, RepoRecord{Path: fixture.dir, Name: fixture.ids[0]})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range fixture.ids {
			entry := reviewjobs.WorktreeQueueEntry{
				ID: id, RepositoryID: repositoryIDFor(&record), RequestKey: id, SelectionID: id,
				SnapshotDigest: "digest-" + id, SelectionPayload: "captured",
				State: reviewjobs.WorktreeQueueQueued, Paths: []string{id + ".go"},
				SelectionSource:   int32(v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE),
				StageAuthorizedBy: "operator",
			}
			if _, _, err := store.EnqueueCapturedSelection(ctx, entry); err != nil {
				t.Fatal(err)
			}
		}
	}
	page, err := server.stagedMessages.PendingWorktreeStages(ctx, "", 2)
	if err != nil || len(page) != 2 || page[0].EntryID != "a-busy" || page[1].EntryID != "b-ready" {
		t.Fatalf("busy repository occupied an independent discovery slot: %+v, %v", page, err)
	}
	unlock, err := server.repoLock.Acquire(ctx, busyDir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	writer := &recordingStageWriter{}
	cursor := server.advanceQueuedStages(ctx, writer, "")
	if got := strings.Join(writer.applied, ","); got != "b-ready" {
		t.Fatalf("busy repository affected a disjoint stage: %q", got)
	}
	unlock()
	server.advanceQueuedStages(ctx, writer, cursor)
	if got := strings.Join(writer.applied, ","); got != "b-ready,a-busy" {
		t.Fatalf("skipped grant did not resume exactly once: %q", got)
	}
	server.advanceQueuedStages(ctx, writer, "")
	if got := strings.Join(writer.applied, ","); got != "b-ready,a-busy,a-backlog" {
		t.Fatalf("remaining grant did not become discoverable in queue order: %q", got)
	}
}
