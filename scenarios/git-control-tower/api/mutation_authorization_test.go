package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"git-control-tower/internal/policygate"
	"git-control-tower/internal/reviewjobs"
	"git-control-tower/internal/stagedmessages"
	"github.com/vrooli/cli-core/cliutil"
	advisoryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
	repov1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo"
)

type settlementStageRunner struct {
	*FakeGitRunner
	reader *connectSnapshotGit
	entry  connectSnapshotFile
}

func (r *settlementStageRunner) Stage(ctx context.Context, repo string, paths []string) ([]string, error) {
	warnings, err := r.FakeGitRunner.Stage(ctx, repo, paths)
	if err == nil {
		r.reader.setFiles([]connectSnapshotFile{r.entry})
	}
	return warnings, err
}

func TestAuthorizedStageSettlesQueueBeforeReply(t *testing.T) {
	ctx := authorizedHumanContextWithoutIntent()
	dir := t.TempDir()
	reader := newConnectSnapshotGit("head")
	body := []byte("saved file\n")
	oid := connectBlobID(body)
	reader.blobs[oid] = body
	file := connectSnapshotFile{path: "file.go", oldID: strings.Repeat("0", 40), newID: oid}
	reader.setFiles([]connectSnapshotFile{file})
	git := &settlementStageRunner{FakeGitRunner: NewFakeGitRunner().AddUntrackedFile("file.go"), reader: reader, entry: file}
	repos := newTestRepoStore(t)
	repo, err := repos.Upsert(ctx, RepoRecord{Path: dir, Name: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	id := repositoryIDFor(&repo)
	jobs, err := reviewjobs.New(testCommitAttemptStore(t).db)
	if err != nil {
		t.Fatal(err)
	}
	service := stagedmessages.New(jobs, stagedmessages.GitSnapshotter{Reader: reader}, nil, nil)
	if _, err := service.QueueWorktreeSelection(ctx, id, dir, &advisoryv1.QueueWorktreeSelectionRequest{
		SelectionId: "fixture", Source: advisoryv1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_HEAD_TO_INDEX,
		Paths: []string{file.path}, PreserveStagedCommitHead: true,
	}); err != nil {
		t.Fatal(err)
	}
	q, err := jobs.ListWorktreeQueue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := jobs.UpdateWorktreeQueueEntry(ctx, id, "fixture", "fixture", q.Revision, reviewjobs.WorktreeQueueQueued, ""); err != nil {
		t.Fatal(err)
	}
	reader.setFiles(nil)
	server := &Server{
		git: git, repos: NewRepoService(repos, git), stagedMessages: service,
		repoLock: NewRepoLock(), audit: &NoOpAuditLogger{},
		intentService: policygate.NewIntentService(policygate.NewMemoryIntentStore()),
	}
	preview, err := server.prepareMutation(ctx, id, "repo.stage")
	if err != nil {
		t.Fatal(err)
	}
	operator, _ := policygate.PrincipalFromContext(ctx)
	intent, err := server.intentService.Issue(ctx, operator, policygate.IntentRequest{
		RepositoryID: id, Operation: "repo.stage", ExpectedRevision: preview.ExpectedRevision, SubjectDigest: preview.SubjectDigest,
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.stageFilesConnect(ctx, &repov1.StageFilesRequest{
		RepositoryId: id, IntentId: intent.ID, Paths: []string{file.path},
	})
	if err != nil || !response.GetSuccess() || git.CallCount("Stage") != 1 {
		t.Fatalf("authorized stage = %+v, %v", response, err)
	}
	q, err = jobs.ListWorktreeQueue(ctx, id)
	if err != nil || len(q.Entries) != 1 || q.Entries[0].State != reviewjobs.WorktreeQueueStaged {
		t.Fatalf("stage response preceded queue settlement: %+v, %v", q, err)
	}
}

func TestQueuedCommitPreviewBindsOneExactManifestAndExcludesStagedTail(t *testing.T) {
	ctx := t.Context()
	fake := NewFakeGitRunner()
	fake.Branch.OID = strings.Repeat("a", 40)
	paths := make([]string, 75)
	for i := range paths {
		paths[i] = fmt.Sprintf("src/file-%02d.go", i)
		fake.Staged[paths[i]] = fmt.Sprintf("snapshot %d", i)
	}
	repos := newTestRepoStore(t)
	record, err := repos.Upsert(ctx, RepoRecord{Path: t.TempDir(), Name: "preview"})
	if err != nil {
		t.Fatal(err)
	}
	repoID := repositoryIDFor(&record)
	jobs, err := reviewjobs.New(testCommitAttemptStore(t).db)
	if err != nil {
		t.Fatal(err)
	}
	queueHead := func(id string) reviewjobs.WorktreeQueue {
		t.Helper()
		_, revision, err := jobs.EnqueueWorktreeQueue(ctx, reviewjobs.WorktreeQueueEntry{
			ID: id, RepositoryID: repoID, JobID: "job-" + id, SnapshotDigest: "reviewed-snapshot",
			Paths: paths, RequestKey: "request-" + id, State: reviewjobs.WorktreeQueueQueued,
		})
		if err != nil {
			t.Fatal(err)
		}
		queue, _, err := jobs.UpdateWorktreeQueueEntry(ctx, repoID, id, id, revision, reviewjobs.WorktreeQueueStaged, "")
		if err != nil {
			t.Fatal(err)
		}
		return queue
	}
	head := queueHead("head")
	server := &Server{git: fake, repos: NewRepoService(repos, fake), stagedMessages: stagedmessages.New(jobs, nil, nil, nil)}
	preview := func() MutationPreviewResponse {
		t.Helper()
		result, err := server.prepareMutation(ctx, repoID, mutationOperationCommit)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := preview()
	if first.FileCount != 75 || !slices.Equal(first.StagedFiles, paths) || fake.CallCount("ReadStagedSelection") != 1 || fake.CallCount("Diff") != 0 {
		t.Fatalf("75-file review did not use one manifest read: %+v, calls=%+v", first, fake.Calls)
	}
	fake.Staged["src/tail.go"] = "independent tail"
	if next := preview(); next.SubjectDigest != first.SubjectDigest || !slices.Equal(next.StagedFiles, paths) {
		t.Fatalf("independent tail changed the reviewed subject: %+v", next)
	}
	fake.Staged[paths[32]] = "different staged bytes"
	if preview().SubjectDigest == first.SubjectDigest {
		t.Fatal("replacement bytes retained the original authorization digest")
	}
	fake.Staged[paths[32]] = "snapshot 32"
	if _, _, err := jobs.RemoveWorktreeQueueEntry(ctx, repoID, "head", head.Revision); err != nil {
		t.Fatal(err)
	}
	queueHead("replacement")
	if preview().SubjectDigest == first.SubjectDigest {
		t.Fatal("a replacement reservation with identical paths and bytes inherited authorization")
	}
}

func TestRequireHumanMutationFailsClosedForDirectServiceCalls(t *testing.T) {
	cases := []struct {
		name string
		ctx  context.Context
		want bool
	}{
		{name: "missing principal", ctx: context.Background(), want: false},
		{
			name: "verified agent is not human authority",
			ctx: policygate.WithPrincipal(context.Background(), policygate.Principal{
				Kind: cliutil.CallerKindVrooliAgent, Subject: "agent-1", Verified: true,
			}),
			want: false,
		},
		{
			name: "verified human without consumed intent",
			ctx: policygate.WithPrincipal(context.Background(), policygate.Principal{
				Kind: cliutil.CallerKindHuman, Subject: "operator-1", Verified: true,
			}),
			want: false,
		},
		{name: "verified human with consumed intent", ctx: authorizedHumanContext(), want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := requireHumanMutation(tc.ctx, "test writer")
			if (err == nil) != tc.want {
				t.Fatalf("requireHumanMutation error=%v, want authorized=%v", err, tc.want)
			}
		})
	}
}

func TestStageFilesDoesNotReachGitWithoutHumanPrincipal(t *testing.T) {
	fake := NewFakeGitRunner()
	_, err := StageFiles(context.Background(), StagingDeps{Git: fake, RepoDir: "/fake/repo"}, StageRequest{Paths: []string{"file.txt"}})
	if err == nil {
		t.Fatal("direct stage service call without a verified human must fail")
	}
	if fake.AssertCalled("Stage") {
		t.Fatal("denied direct service call reached the Git writer")
	}
}

func TestWriterIntentCannotAuthorizeDifferentOperation(t *testing.T) {
	issuedAt := time.Now().UTC()
	ctx := policygate.WithPrincipal(context.Background(), policygate.Principal{Kind: cliutil.CallerKindHuman, Subject: "operator-1", Verified: true})
	consumedAt := issuedAt
	ctx = policygate.WithIntent(ctx, policygate.HumanIntent{ID: "commit-intent", PrincipalID: "operator-1", Operation: mutationOperationCommit, ExpiresAt: issuedAt.Add(time.Minute), ConsumedAt: &consumedAt, Consumed: true})
	if err := requireHumanMutation(ctx, "stage files"); err == nil {
		t.Fatal("expected a commit intent to be rejected for stage")
	}
}

func TestCredentialAndRemoteWritersFailClosedWithoutHumanPrincipal(t *testing.T) {
	if _, err := SaveCredential(context.Background(), CredentialsDeps{}, CredentialSaveRequest{}); err == nil {
		t.Fatal("credential save without a verified human must fail")
	}
	if _, err := DeleteCredential(context.Background(), CredentialsDeps{}, CredentialDeleteRequest{ID: "credential-1"}); err == nil {
		t.Fatal("credential delete without a verified human must fail")
	}
	if _, err := UpdateRemoteURL(context.Background(), CredentialsDeps{}, RemoteURLUpdateRequest{}); err == nil {
		t.Fatal("remote URL update without a verified human must fail")
	}
}

func TestUntrackBinaryFailsClosedWithoutHumanPrincipal(t *testing.T) {
	_, err := UntrackBinary(context.Background(), HealthDeps{}, NewFakeGitRunner(), UntrackBinaryRequest{Path: "dist/app.bin"})
	if err == nil {
		t.Fatal("binary untrack without a verified human must fail before writing ignore state")
	}
}

func TestMutationPreviewSkipsPresentationWorkAndBindsFreshIndex(t *testing.T) {
	ctx := context.Background()
	fake := NewFakeGitRunner()
	fake.Branch.OID = strings.Repeat("a", 40)
	fake.Staged["source.go"] = "first staged content"
	fake.Unstaged["unrelated.go"] = "unrelated work"
	store := newTestRepoStore(t)
	record, err := store.Upsert(ctx, RepoRecord{Path: t.TempDir(), Name: "preview"})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{git: fake, repos: NewRepoService(store, fake)}
	preview, err := s.prepareMutation(ctx, repositoryIDFor(&record), "repo.stage")
	if err != nil {
		t.Fatal(err)
	}
	if preview.ExpectedRevision != fake.Branch.OID || preview.FileCount != 1 || preview.StagedFiles[0] != "source.go" {
		t.Fatalf("lost authority subject: %+v", preview)
	}
	for _, method := range []string{"DiffNumstat", "ConfigGet", "LogFileFrequency"} {
		if fake.AssertCalled(method) {
			t.Errorf("authorization performed presentation-only work: %s", method)
		}
	}
	diff, err := fake.Diff(ctx, record.Path, "", true)
	if err != nil {
		t.Fatal(err)
	}
	expected := fmt.Sprintf("%x", sha256.Sum256(append([]byte(fake.Branch.OID+"\x00\x00"), diff...)))
	if preview.SubjectDigest != expected {
		t.Fatal("authorization digest changed")
	}
	fake.Staged["source.go"] = "new staged content"
	changed, err := s.prepareMutation(ctx, repositoryIDFor(&record), "repo.stage")
	if err != nil {
		t.Fatal(err)
	}
	if preview.SubjectDigest == changed.SubjectDigest {
		t.Fatal("stale index was accepted")
	}
	fake.StatusError = fmt.Errorf("status unavailable")
	if _, err := s.prepareMutation(ctx, repositoryIDFor(&record), "repo.stage"); err == nil {
		t.Fatal("failed status became a preview")
	}
}

// BenchmarkMutationStatusSnapshotSynthetic measures status projection and
// authorization snapshot cost without depending on a Git repository.
func BenchmarkMutationStatusSnapshotSynthetic(b *testing.B) {
	const repo = "/synthetic/repo"
	git := NewFakeGitRunner().AddUnstagedFile("src/example.go")
	b.Run("presentation-status", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := GetRepoStatus(context.Background(), RepoStatusDeps{Git: git, RepoDir: repo, StatusCache: NewRepoStatusCache(0)}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("authorization-snapshot", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := readRepoStatusSnapshot(context.Background(), git, repo); err != nil {
				b.Fatal(err)
			}
		}
	})
}
