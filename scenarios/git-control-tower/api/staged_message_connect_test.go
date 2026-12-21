// [REQ:GCT-OT-P1-002]
package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/internal/config"
	"git-control-tower/internal/policygate"
	"git-control-tower/internal/proposals"
	"git-control-tower/internal/reviewjobs"
	"git-control-tower/internal/stagedmessages"
	testdb "github.com/vrooli/api-core/databasetest"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory/advisory_v1connect"
)

type connectSnapshotFile struct {
	path, oldID, newID string
}

type connectSnapshotGit struct {
	head  []byte
	files []connectSnapshotFile
	blobs map[string][]byte
}

func newConnectSnapshotGit(head string) *connectSnapshotGit {
	return &connectSnapshotGit{head: []byte(head + "\n"), blobs: map[string][]byte{}}
}

func (g *connectSnapshotGit) setFiles(files []connectSnapshotFile) {
	g.files = append([]connectSnapshotFile(nil), files...)
}

func (g *connectSnapshotGit) indexBytes() []byte {
	var out strings.Builder
	for _, file := range g.files {
		fmt.Fprintf(&out, "100644 %s 0\t%s\x00", file.newID, file.path)
	}
	return []byte(out.String())
}

func (g *connectSnapshotGit) diffBytes() []byte {
	var out strings.Builder
	for _, file := range g.files {
		oldID, oldMode, status := file.oldID, "100644", "M"
		if strings.Trim(oldID, "0") == "" {
			oldID, oldMode, status = strings.Repeat("0", 40), "000000", "A"
		}
		fmt.Fprintf(&out, ":%s 100644 %s %s %s\x00%s\x00", oldMode, oldID, file.newID, status, file.path)
	}
	return []byte(out.String())
}

func (g *connectSnapshotGit) Read(_ context.Context, _ string, input []byte, args ...string) ([]byte, error) {
	switch {
	case len(args) == 2 && args[0] == "rev-parse" && args[1] == "--show-object-format":
		return []byte("sha1\n"), nil
	case len(args) >= 5 && args[0] == "ls-files" && args[1] == "--others":
		return []byte(strings.Join(args[5:], "\x00") + "\x00"), nil
	case len(args) == 3 && args[0] == "rev-parse" && args[1] == "--verify" && args[2] == "HEAD":
		return append([]byte(nil), g.head...), nil
	case len(args) >= 2 && args[0] == "ls-files" && args[1] == "--stage":
		return g.indexBytes(), nil
	case len(args) >= 2 && args[0] == "diff" && args[1] == "--cached":
		return g.diffBytes(), nil
	case len(args) == 2 && args[0] == "cat-file" && (args[1] == "--batch" || strings.HasPrefix(args[1], "--batch-check=")):
		var out strings.Builder
		for _, oid := range strings.Fields(string(input)) {
			blob, ok := g.blobs[oid]
			if !ok {
				return nil, fmt.Errorf("unknown blob %q", oid)
			}
			fmt.Fprintf(&out, "%s blob %d\n", oid, len(blob))
			if args[1] == "--batch" {
				out.Write(blob)
				out.WriteByte('\n')
			}
		}
		return []byte(out.String()), nil
	case len(args) == 3 && args[0] == "cat-file" && args[1] == "-s":
		blob, ok := g.blobs[args[2]]
		if !ok {
			return nil, fmt.Errorf("unknown blob %q", args[2])
		}
		return []byte(fmt.Sprint(len(blob))), nil
	case len(args) == 3 && args[0] == "cat-file" && args[1] == "blob":
		blob, ok := g.blobs[args[2]]
		if !ok {
			return nil, fmt.Errorf("unknown blob %q", args[2])
		}
		return append([]byte(nil), blob...), nil
	default:
		return nil, fmt.Errorf("unexpected snapshot command %q", args)
	}
}

func connectBlobID(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	_, _ = h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

type inProcessRoundTripper func(*http.Request) *http.Response

func (roundTrip inProcessRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request), nil
}

func inProcessHTTPClient(handler http.Handler) *http.Client {
	return &http.Client{Transport: inProcessRoundTripper(func(request *http.Request) *http.Response {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder.Result()
	})}
}

type messageTransportOwner struct {
	starts, cancels, gets    int
	status                   string
	readiness                stagedmessages.ProviderReadiness
	result                   *v1.StagedMessageSuggestion
	lastInput, lastReadInput stagedmessages.DraftInput
}

func (p *messageTransportOwner) Search(context.Context, *v1.StagedMessageSnapshot) ([]*v1.StagedMessageContext, []*v1.Omission, error) {
	return nil, nil, nil
}

func (p *messageTransportOwner) Readiness(context.Context) stagedmessages.ProviderReadiness {
	return p.readiness
}

func (p *messageTransportOwner) Start(_ context.Context, input stagedmessages.DraftInput, _ string) (stagedmessages.Execution, error) {
	p.starts++
	p.lastInput = input
	return stagedmessages.Execution{ID: "owner-1", Status: "running"}, nil
}

func (p *messageTransportOwner) Get(_ context.Context, _ string, input stagedmessages.DraftInput) (stagedmessages.Execution, error) {
	p.gets++
	p.lastReadInput = input
	return stagedmessages.Execution{ID: "owner-1", Status: p.status, Result: p.result}, nil
}

func TestStagedMessageStorageErrorsAreSafeInternalFailures(t *testing.T) {
	err := stagedMessageError(fmt.Errorf("%w during read: private database diagnostic", reviewjobs.ErrStorage))
	if got := connect.CodeOf(err); got != connect.CodeInternal {
		t.Fatalf("storage error code = %s, want Internal", got)
	}
	if strings.Contains(err.Error(), "private database diagnostic") || !strings.Contains(err.Error(), "storage is temporarily unavailable") {
		t.Fatalf("storage error leaked details or lost recovery guidance: %v", err)
	}
}

func TestQueueSnapshotConflictRetainsRetryClassificationOverConnect(t *testing.T) {
	queueErr := fmt.Errorf("%w: %w", reviewjobs.ErrQueueSnapshotChanged, reviewjobs.ErrQueueConflict)
	transportErr := stagedMessageError(queueErr)
	if got := connect.CodeOf(transportErr); got != connect.CodeAborted {
		t.Fatalf("queue snapshot conflict code = %s, want Aborted", got)
	}
	if !strings.Contains(strings.ToLower(transportErr.Error()), reviewjobs.ErrQueueSnapshotChanged.Error()) {
		t.Fatalf("queue snapshot retry identity was lost in transport error: %v", transportErr)
	}
}

func TestQueueConflictsExposeTypedDetailsAndPreserveMessages(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		kind    v1.WorktreeSuggestionQueueConflict_Kind
		message string
	}{
		{"snapshot changed", fmt.Errorf("%w: %w", reviewjobs.ErrQueueSnapshotChanged, reviewjobs.ErrQueueConflict), v1.WorktreeSuggestionQueueConflict_KIND_QUEUE_SNAPSHOT_CHANGED, "queue snapshot changed"},
		{"suggestion start in progress", fmt.Errorf("%w: %w", reviewjobs.ErrSuggestionStartInProgress, reviewjobs.ErrQueueConflict), v1.WorktreeSuggestionQueueConflict_KIND_SUGGESTION_START_IN_PROGRESS, "queued selection suggestion start is in progress"},
		{"saved selection mismatch", fmt.Errorf("%w: %w: selected content does not match saved snapshot", stagedmessages.ErrConflict, stagedmessages.ErrSavedSelectionMismatch), v1.WorktreeSuggestionQueueConflict_KIND_SAVED_SELECTION_MISMATCH, "selected content does not match saved snapshot"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transportErr := stagedMessageError(tt.err)
			if got := connect.CodeOf(transportErr); got != connect.CodeAborted {
				t.Fatalf("error code = %s, want Aborted", got)
			}
			if !strings.Contains(transportErr.Error(), tt.message) {
				t.Fatalf("human-readable message %q missing from %v", tt.message, transportErr)
			}
			var connectErr *connect.Error
			if !errors.As(transportErr, &connectErr) || len(connectErr.Details()) != 1 {
				t.Fatalf("typed conflict detail missing: %v", transportErr)
			}
			value, err := connectErr.Details()[0].Value()
			if err != nil {
				t.Fatal(err)
			}
			detail, ok := value.(*v1.WorktreeSuggestionQueueConflict)
			if !ok || detail.GetKind() != tt.kind {
				t.Fatalf("detail = %#v, want kind %s", value, tt.kind)
			}
		})
	}
}

func TestStagedMessageTypedTransportPreservesCompleteIndexEntriesAndResults(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	reader := newConnectSnapshotGit("head-1")
	blobData := []byte("selected staged bytes\n")
	blob := connectBlobID(blobData)
	reader.blobs[blob] = blobData
	files := make([]connectSnapshotFile, 0, stagedmessages.MaxManifestFiles+1)
	for i := 0; i < stagedmessages.MaxManifestFiles; i++ {
		files = append(files, connectSnapshotFile{path: fmt.Sprintf("scenarios/scope-%02d/%sfile-%04d.go", i%32, strings.Repeat("long-directory/", 12), i), newID: blob})
	}
	reader.setFiles(files)
	beforeIndex, beforeHead := reader.indexBytes(), string(reader.head)
	repos := newTestRepoStore(t)
	record, err := repos.Upsert(ctx, RepoRecord{Path: dir, Name: "large-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	store, err := reviewjobs.New(testdb.OpenSQLiteMemory(t))
	if err != nil {
		t.Fatal(err)
	}
	owner := &messageTransportOwner{status: "running"}
	s := &Server{repos: NewRepoService(repos, NewFakeGitRunner()), stagedMessages: stagedmessages.New(store, stagedmessages.GitSnapshotter{Reader: reader}, nil, owner)}
	path, handler := rpc.NewAdvisoryServiceHandler(advisoryConnectServer{server: s}, connect.WithInterceptors(policygate.NewInterceptor(config.PolicyConfig{AgentAccess: config.AgentAccessDeny}, nil)))
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	client := rpc.NewAdvisoryServiceClient(inProcessHTTPClient(mux), "http://gct.test")
	repoID := repositoryIDFor(&record)
	started := time.Now()
	collection, err := client.CollectStagedMessage(ctx, connect.NewRequest(&v1.CollectStagedMessageRequest{RepositoryId: repoID}))
	if err != nil {
		t.Fatal(err)
	}
	if len(collection.Msg.Snapshot.Files) != stagedmessages.MaxManifestFiles || owner.starts != 0 {
		t.Fatalf("typed full selection lost: files=%d starts=%d", len(collection.Msg.Snapshot.Files), owner.starts)
	}
	collectionTime := time.Since(started)
	job, err := client.StartStagedMessage(ctx, connect.NewRequest(&v1.StartStagedMessageRequest{RepositoryId: repoID, CollectionId: collection.Msg.Id, SnapshotDigest: collection.Msg.Snapshot.Digest, RequestKey: "full-selection"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(owner.lastInput.Snapshot.Files) != stagedmessages.MaxManifestFiles || owner.lastInput.FormatVersion != 2 || owner.starts != 1 {
		t.Fatal("explicit owner admission lost canonical input")
	}
	observed := time.Now().UTC()
	owner.readiness = stagedmessages.ProviderReadiness{Provider: "workspace-sandbox", State: "open", Known: true, ObservedAt: &observed, Message: "Workspace Sandbox is ready for agent runs."}
	readiness, err := client.GetStagedMessageProviderReadiness(ctx, connect.NewRequest(&v1.StagedMessageProviderReadinessRequest{}))
	if err != nil || !readiness.Msg.Known || readiness.Msg.State != "open" || readiness.Msg.Provider != "workspace-sandbox" || readiness.Msg.ObservedAt == "" {
		t.Fatalf("provider readiness projection = %+v, err=%v", readiness, err)
	}
	reattached, err := client.GetStagedMessageJob(ctx, connect.NewRequest(&v1.StagedMessageJobRequest{RepositoryId: repoID, RequestKey: "full-selection"}))
	if err != nil || reattached.Msg.Id != job.Msg.Id || owner.gets != 0 {
		t.Fatal("observational reattachment called execution owner or lost job identity", err)
	}
	cv := &v1.StagedMessageCoverage{TotalEdits: stagedmessages.MaxManifestFiles}
	for _, file := range collection.Msg.Snapshot.Files {
		if file.OmissionReason != "" {
			cv.UncoveredPaths = append(cv.UncoveredPaths, file.Path)
		} else {
			cv.CoveredPaths = append(cv.CoveredPaths, file.Path)
			cv.MatchedEdits++
		}
	}
	cv.Partial = len(cv.UncoveredPaths) > 0
	owner.status, owner.result = "succeeded", &v1.StagedMessageSuggestion{Title: "Update staged source groups", Coverage: cv}
	done, err := client.WaitStagedMessageJob(ctx, connect.NewRequest(&v1.StagedMessageJobRequest{RepositoryId: repoID, JobId: job.Msg.Id, TimeoutSeconds: 1}))
	if err != nil || done.Msg.Result == nil || done.Msg.Status != "succeeded" || !done.Msg.Applicable {
		t.Fatalf("typed result failed: %v %v", done, err)
	}
	coverage := done.Msg.Result.Coverage
	if len(coverage.CoveredPaths)+len(coverage.UncoveredPaths) != stagedmessages.MaxManifestFiles || len(done.Msg.Snapshot.Files) != stagedmessages.MaxManifestFiles {
		t.Fatal("typed result accounting dropped files")
	}
	if !strings.EqualFold(hex.EncodeToString(reader.indexBytes()), hex.EncodeToString(beforeIndex)) || string(reader.head) != beforeHead {
		t.Fatal("message RPCs changed fixture index")
	}
	distant := collection.Msg.Snapshot.Files[len(collection.Msg.Snapshot.Files)-2]
	if distant.OmissionReason == "" {
		t.Fatal("distant drift fixture must be omitted")
	}
	changedData := []byte("different bytes\n")
	changed := connectBlobID(changedData)
	reader.blobs[changed] = changedData
	for i := range files {
		if files[i].path == distant.Path {
			files[i].newID = changed
			break
		}
	}
	reader.setFiles(files)
	check, err := client.CheckStagedMessage(ctx, connect.NewRequest(&v1.CheckStagedMessageRequest{RepositoryId: repoID, SnapshotDigest: collection.Msg.Snapshot.Digest}))
	if err != nil || check.Msg.Applicable {
		t.Fatal("typed drift missed omitted tail identity", err)
	}
	stale, err := client.GetStagedMessageJob(ctx, connect.NewRequest(&v1.StagedMessageJobRequest{RepositoryId: repoID, JobId: job.Msg.Id}))
	if err != nil || stale.Msg.Applicable || stale.Msg.Result == nil {
		t.Fatal("typed stale result was lost", err)
	}
	files = append(files, connectSnapshotFile{path: "over-bound.go", newID: changed})
	reader.setFiles(files)
	_, err = client.CollectStagedMessage(ctx, connect.NewRequest(&v1.CollectStagedMessageRequest{RepositoryId: repoID}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), fmt.Sprintf("%d", stagedmessages.MaxManifestFiles)) {
		t.Fatalf("typed over-bound selection: %v", err)
	}
	t.Logf("synthetic index manifest=%d; collection latency=%s; typed result covered=%d uncovered=%d", len(collection.Msg.Snapshot.Files), collectionTime, len(coverage.CoveredPaths), len(coverage.UncoveredPaths))
}

func TestStagedMessageRetainedReaderUsesExactIdentitiesWithoutOpeningOmittedBytes(t *testing.T) {
	ctx := context.Background()
	store, err := proposals.NewStore(testdb.OpenSQLiteMemory(t))
	if err != nil {
		t.Fatal(err)
	}
	const perProposal = 1024
	sourceCount := stagedmessages.MaxManifestFiles / perProposal
	snapshot := &v1.StagedMessageSnapshot{RepositoryId: "repo"}
	for source := 0; source < sourceCount; source++ {
		p := proposals.Proposal{ID: fmt.Sprintf("source-%d", source), RepositoryID: "repo", State: proposals.StateOpen, Revision: 1, CreatedAt: time.Now(), UpdatedAt: time.Now(), Message: proposals.Message{Subject: "Retained scoped update"}}
		for i := 0; i < perProposal; i++ {
			path := fmt.Sprintf("scenarios/scope-%d/file-%04d.go", source, i)
			p.Files = append(p.Files, proposals.File{Path: path, BaseBlobID: "base", BlobID: "candidate", BaseMode: "100644", Mode: "100644", Captured: true})
			snapshot.Files = append(snapshot.Files, &v1.StagedMessageFile{Path: path, OldBlobId: "base", NewBlobId: "candidate", OldMode: "100644", NewMode: "100644", OmissionReason: "detail omitted"})
		}
		if err := store.Insert(ctx, p); err != nil {
			t.Fatal(err)
		}
		p.State = proposals.StateWithdrawn
		if err := store.Update(ctx, p, p.Revision, proposals.StateOpen); err != nil {
			t.Fatal(err)
		}
	}
	// No blob table entries are stored. Opening ReviewFile would fail and emit
	// unavailable-byte omissions; exact capture identities need no object read.
	reader := stagedRetainedReader{server: &Server{proposalService: proposals.NewService(store)}}
	messages, omissions, err := reader.Messages(ctx, "repo", snapshot)
	if err != nil || len(messages) != sourceCount || len(omissions) != 0 {
		t.Fatalf("exact retained metadata failed: messages=%d omissions=%v err=%v", len(messages), omissions, err)
	}
	total := 0
	for _, message := range messages {
		for _, file := range message.Files {
			if !file.Captured || file.BytesAvailable {
				t.Fatal("reader lost retained identity or claimed unavailable bytes")
			}
			total++
		}
	}
	if total != stagedmessages.MaxManifestFiles {
		t.Fatalf("retained identities truncated: %d", total)
	}
}

func (p *messageTransportOwner) Wait(ctx context.Context, id string, input stagedmessages.DraftInput, _ time.Duration) (stagedmessages.Execution, error) {
	return p.Get(ctx, id, input)
}

func (p *messageTransportOwner) Cancel(ctx context.Context, id string, input stagedmessages.DraftInput) (stagedmessages.Execution, error) {
	p.cancels++
	return p.Get(ctx, id, input)
}

func TestStagedMessageTypedTransportUsesImmutableIndexAndDurableOwner(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	reader := newConnectSnapshotGit("head-1")
	base, stagedA, workingB := []byte("base\n"), []byte("staged A\n"), []byte("working B\n")
	baseID, stagedAID, workingBID := connectBlobID(base), connectBlobID(stagedA), connectBlobID(workingB)
	reader.blobs[baseID], reader.blobs[stagedAID], reader.blobs[workingBID] = base, stagedA, workingB
	reader.setFiles([]connectSnapshotFile{{path: "file.txt", oldID: baseID, newID: stagedAID}})
	beforeIndex, beforeHead := reader.indexBytes(), string(reader.head)
	repos := newTestRepoStore(t)
	record, e := repos.Upsert(ctx, RepoRecord{Path: dir, Name: "fixture"})
	if e != nil {
		t.Fatal(e)
	}
	other, e := repos.Upsert(ctx, RepoRecord{Path: "/fake/other", Name: "other"})
	if e != nil {
		t.Fatal(e)
	}
	store, e := reviewjobs.New(testdb.OpenSQLiteMemory(t))
	if e != nil {
		t.Fatal(e)
	}
	owner := &messageTransportOwner{status: "running"}
	s := &Server{repos: NewRepoService(repos, NewFakeGitRunner()), stagedMessages: stagedmessages.New(store, stagedmessages.GitSnapshotter{Reader: reader}, nil, owner)}
	path, handler := rpc.NewAdvisoryServiceHandler(advisoryConnectServer{server: s}, connect.WithInterceptors(policygate.NewInterceptor(config.PolicyConfig{AgentAccess: config.AgentAccessDeny}, nil)))
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	client := rpc.NewAdvisoryServiceClient(inProcessHTTPClient(mux), "http://gct.test")
	repoID := repositoryIDFor(&record)
	collection, e := client.CollectStagedMessage(ctx, connect.NewRequest(&v1.CollectStagedMessageRequest{RepositoryId: repoID}))
	if e != nil {
		t.Fatal(e)
	}
	if owner.starts != 0 || collection.Msg.Status != "no_suggestions" || len(collection.Msg.Snapshot.Files) != 1 || !strings.Contains(collection.Msg.Snapshot.Files[0].Patch, "staged A") || strings.Contains(collection.Msg.Snapshot.Files[0].Patch, "working B") {
		t.Fatalf("collection %v starts=%d", collection.Msg, owner.starts)
	}
	start, e := client.StartStagedMessage(ctx, connect.NewRequest(&v1.StartStagedMessageRequest{RepositoryId: repoID, CollectionId: collection.Msg.Id, SnapshotDigest: collection.Msg.Snapshot.Digest, RequestKey: "explicit"}))
	if e != nil {
		t.Fatal(e)
	}
	recovered, e := client.GetStagedMessageJob(ctx, connect.NewRequest(&v1.StagedMessageJobRequest{RepositoryId: repoID, RequestKey: "explicit"}))
	if e != nil || recovered.Msg.Id != start.Msg.Id || owner.starts != 1 {
		t.Fatalf("recovery %v %v", recovered, e)
	}
	_, e = client.GetStagedMessageJob(ctx, connect.NewRequest(&v1.StagedMessageJobRequest{RepositoryId: repositoryIDFor(&other), JobId: start.Msg.Id}))
	if connect.CodeOf(e) != connect.CodeNotFound {
		t.Fatalf("cross-repository job disclosed %v", e)
	}
	owner.status = "succeeded"
	owner.result = &v1.StagedMessageSuggestion{Title: "Update staged behavior", Coverage: &v1.StagedMessageCoverage{CoveredPaths: []string{"file.txt"}, MatchedEdits: 1, TotalEdits: 1}}
	done, e := client.WaitStagedMessageJob(ctx, connect.NewRequest(&v1.StagedMessageJobRequest{RepositoryId: repoID, JobId: start.Msg.Id, TimeoutSeconds: 1}))
	if e != nil || done.Msg.Result == nil || !done.Msg.Applicable {
		t.Fatalf("wait %v %v", done, e)
	}
	owner.status = "running"
	second, e := client.StartStagedMessage(ctx, connect.NewRequest(&v1.StartStagedMessageRequest{RepositoryId: repoID, CollectionId: collection.Msg.Id, SnapshotDigest: collection.Msg.Snapshot.Digest, RequestKey: "cancel"}))
	if e != nil {
		t.Fatal(e)
	}
	pending, e := client.CancelStagedMessageJob(ctx, connect.NewRequest(&v1.StagedMessageJobRequest{RepositoryId: repoID, JobId: second.Msg.Id}))
	if e != nil || pending.Msg.Status != "cancelling" {
		t.Fatalf("cancel %v %v", pending, e)
	}
	owner.status = "cancelled"
	cancelled, e := client.WaitStagedMessageJob(ctx, connect.NewRequest(&v1.StagedMessageJobRequest{RepositoryId: repoID, JobId: second.Msg.Id}))
	if e != nil || cancelled.Msg.Status != "cancelled" {
		t.Fatalf("cancel confirmation %v %v", cancelled, e)
	}
	if !strings.EqualFold(hex.EncodeToString(reader.indexBytes()), hex.EncodeToString(beforeIndex)) || string(reader.head) != beforeHead {
		t.Fatal("advisory RPC mutated fixture repository")
	}
	reader.setFiles([]connectSnapshotFile{{path: "file.txt", oldID: baseID, newID: workingBID}})
	check, e := client.CheckStagedMessage(ctx, connect.NewRequest(&v1.CheckStagedMessageRequest{RepositoryId: repoID, SnapshotDigest: collection.Msg.Snapshot.Digest}))
	if e != nil || check.Msg.Applicable {
		t.Fatalf("stale input %v %v", check, e)
	}
	retained, e := client.GetStagedMessageJob(ctx, connect.NewRequest(&v1.StagedMessageJobRequest{RepositoryId: repoID, JobId: start.Msg.Id}))
	if e != nil || retained.Msg.Result == nil || retained.Msg.Applicable {
		t.Fatalf("stale result lost %v %v", retained, e)
	}
}

func TestQueueStageGrantRequiresVerifiedHumanAndDoesNotAuthorizeProvider(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "selection.go"), []byte("package fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	repos := newTestRepoStore(t)
	record, err := repos.Upsert(ctx, RepoRecord{Path: dir, Name: "stage-grant-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	store, err := reviewjobs.New(testdb.OpenSQLiteMemory(t))
	if err != nil {
		t.Fatal(err)
	}
	reader := newConnectSnapshotGit("fixture-head")
	handler := advisoryConnectServer{server: &Server{
		repos:          NewRepoService(repos, NewFakeGitRunner()),
		stagedMessages: stagedmessages.New(store, stagedmessages.GitSnapshotter{Reader: reader}, nil, nil),
	}}
	request := connect.NewRequest(&v1.QueueWorktreeSelectionRequest{
		RepositoryId: repositoryIDFor(&record), SelectionId: "operator-selection",
		Source: v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE,
		Paths:  []string{"selection.go"}, AuthorizeBackgroundStage: true,
	})
	if _, err := handler.QueueWorktreeSelection(ctx, request); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("unauthenticated queue stage: %v", err)
	}
	result, err := handler.QueueWorktreeSelection(authorizedHumanContextWithoutIntent(), request)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := store.WorktreeStageGrant(ctx, request.Msg.RepositoryId, result.Msg.SelectionId, result.Msg.SnapshotDigest)
	if err != nil || grant != "test-operator" {
		t.Fatalf("queue stage grant = %q, %v", grant, err)
	}
	queue, err := store.ListWorktreeQueue(ctx, request.Msg.RepositoryId)
	if err != nil || len(queue.Entries) != 1 || queue.Entries[0].SuggestionAuthorizedBy != "" {
		t.Fatalf("stage-only action granted provider work: %+v, %v", queue, err)
	}
	projected := func() *v1.WorktreeSuggestionQueueEntry {
		response, err := handler.ListWorktreeSuggestionQueue(ctx, connect.NewRequest(&v1.ListWorktreeSuggestionQueueRequest{RepositoryId: request.Msg.RepositoryId}))
		if err != nil || len(response.Msg.Entries) != 1 {
			t.Fatalf("queue projection: %v, %v", response, err)
		}
		return response.Msg.Entries[0]
	}()
	if !projected.GetBackgroundStageAuthorized() {
		t.Fatal("queue projection lost server stage ownership")
	}
	if err := store.SettleWorktreeStageGrant(ctx, reviewjobs.PendingWorktreeStageGrant{
		RepositoryID: request.Msg.RepositoryId, EntryID: result.Msg.SelectionId, SnapshotDigest: result.Msg.SnapshotDigest,
	}, "", nil); err != nil {
		t.Fatal(err)
	}
	// After a lost admission response, the worktree can already be different.
	// Recovery must use the immutable receipt without recapturing that path.
	if err := os.Remove(filepath.Join(dir, "selection.go")); err != nil {
		t.Fatal(err)
	}
	replay, err := handler.QueueWorktreeSelection(authorizedHumanContextWithoutIntent(), request)
	if err != nil || replay.Msg.SnapshotDigest != result.Msg.SnapshotDigest || replay.Msg.SelectionId != result.Msg.SelectionId {
		t.Fatalf("could not recover the original stage receipt: %+v, %v", replay, err)
	}
	request.Msg.Paths = []string{"another.go"}
	if _, err := handler.QueueWorktreeSelection(authorizedHumanContextWithoutIntent(), request); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("reused selection ID for a different file: %v", err)
	}
}
