package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/internal/config"
	"git-control-tower/internal/policygate"
	"git-control-tower/internal/releasedesk"
	"git-control-tower/internal/reviewjobs"
	"git-control-tower/internal/testutil"
	"github.com/vrooli/cli-core/cliutil"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release"
	releaseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release/release_v1connect"
)

// releaseTransport serves ReleaseDeskService behind the production policy
// interceptor over a throwaway fixture repository. Only the fixture builder
// runs mutating git commands, and only inside t.TempDir().
type releaseTransport struct {
	t      *testing.T
	dir    string
	repoID string
	server *Server
	client releaseconnect.ReleaseDeskServiceClient
}

func (r *releaseTransport) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	cmd.Env = testutil.FixtureGitEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("fixture git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *releaseTransport) write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// state hashes refs, HEAD, the index and every tracked or untracked file
// outside docs/releases, which is the only path the desk may create.
func (r *releaseTransport) state() string {
	r.t.Helper()
	h := sha256.New()
	fmt.Fprintln(h, r.git("for-each-ref", "--format=%(refname) %(objectname)"))
	fmt.Fprintln(h, r.git("symbolic-ref", "HEAD"), r.git("rev-parse", "HEAD"))
	if index, err := os.ReadFile(filepath.Join(r.dir, ".git", "index")); err == nil {
		fmt.Fprintf(h, "%x\n", sha256.Sum256(index))
	}
	fmt.Fprintln(h, r.git("ls-files", "-s"))
	return fmt.Sprintf("%x", h.Sum(nil))
}

func newReleaseTransport(t *testing.T) *releaseTransport {
	t.Helper()
	r := &releaseTransport{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "master")
	r.git("config", "user.name", "Fixture Author")
	r.git("config", "user.email", "fixture@example.invalid")
	r.write("scenarios/alpha/README.md", "# Alpha\n\nAlpha tracks deliveries.\n")
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "Initial import")
	r.git("tag", "v0.1.0")
	r.git("checkout", "-q", "-b", "agi")
	r.write("scenarios/alpha/README.md", "# Alpha\n\nAlpha tracks deliveries and drafts releases.\n")
	r.write("scenarios/beta/README.md", "# Beta\n\nBeta writes release notes.\n")
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "Release desk")
	r.git("checkout", "-q", "master")
	r.git("remote", "add", "origin", "git@github.com:example-org/example-repo.git")

	ctx := context.Background()
	store := newTestRepoStore(t)
	record, err := store.Upsert(ctx, RepoRecord{Path: r.dir, Name: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetActive(ctx, record.ID); err != nil {
		t.Fatal(err)
	}
	r.repoID = strconv.FormatInt(record.ID, 10)
	db, err := sql.Open("sqlite", "file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	gitRunner := &ExecGitRunner{}
	clock := time.Now().UTC()
	r.server = &Server{
		git: gitRunner, repos: NewRepoService(store, gitRunner), repoLock: NewRepoLock(), audit: &NoOpAuditLogger{},
		intentService: policygate.NewIntentService(policygate.NewMemoryIntentStore()).WithClock(func() time.Time { return clock }),
	}
	deskStore, err := releasedesk.NewStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := reviewjobs.New(db)
	if err != nil {
		t.Fatal(err)
	}
	// No provider: this transport proves authorization and the write path.
	// The AI stages are covered with a fake model in internal/releasedesk.
	r.server.releaseDesk = &releasedesk.Service{
		Store: deskStore, Runner: &releasedesk.Runner{Jobs: jobs, Validate: releasedesk.ValidateResult, NewID: releasedesk.NewID},
		Git: releasedesk.ExecReader{GitPath: "git"}, Repos: r.server.releaseRepo, Publisher: releasedesk.LockedPublisher{},
	}
	path, handler := releaseconnect.NewReleaseDeskServiceHandler(releaseDeskConnectServer{server: r.server}, connect.WithInterceptors(policygate.NewInterceptor(config.PolicyConfig{}, nil)))
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		if kind := req.Header.Get("X-Test-Principal"); kind != "" {
			principal := policygate.Principal{Subject: "test-" + kind, Kind: cliutil.CallerKindHuman, Verified: true}
			if kind == "agent" {
				principal.Kind = cliutil.CallerKindVrooliAgent
			}
			ctx = policygate.WithPrincipal(ctx, principal)
		}
		mux.ServeHTTP(w, req.WithContext(ctx))
	}))
	t.Cleanup(httpServer.Close)
	r.client = releaseconnect.NewReleaseDeskServiceClient(httpServer.Client(), httpServer.URL)
	return r
}

// reviewedDraft stands in for the AI stages: it stores a cited draft with a
// chosen version so the handoff can unlock.
func (r *releaseTransport) reviewedDraft(deskID, body string) {
	r.t.Helper()
	ctx := context.Background()
	desk, err := r.server.releaseDesk.Store.GetDesk(ctx, r.repoID, deskID)
	if err != nil {
		r.t.Fatal(err)
	}
	desk.Version = "v0.2.0"
	desk.Draft = releasedesk.Draft{Title: "Fixture v0.2.0: release desk", WrittenAt: time.Now().UTC(), Sections: []releasedesk.Section{{
		ID: "overview", Kind: "overview", Heading: "Overview", Markdown: body,
		Blocks: []releasedesk.Block{{ID: "b1", Kind: "paragraph", Text: body, Sources: []string{"scenarios/alpha"}}},
	}}}
	if err := r.server.releaseDesk.Store.SaveDesk(ctx, desk, time.Now().UTC()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *releaseTransport) intent(operation string) string {
	r.t.Helper()
	human := policygate.WithPrincipal(context.Background(), policygate.Principal{Subject: "test-human", Kind: cliutil.CallerKindHuman, Verified: true})
	preview, err := r.server.prepareMutationWithContext(human, r.repoID, operation, "")
	if err != nil {
		r.t.Fatal(err)
	}
	principal, _ := policygate.PrincipalFromContext(human)
	intent, err := r.server.intentService.Issue(human, principal, policygate.IntentRequest{RepositoryID: preview.RepositoryID, Operation: operation, ExpectedRevision: preview.ExpectedRevision, SubjectDigest: preview.SubjectDigest})
	if err != nil {
		r.t.Fatal(err)
	}
	return intent.ID
}

func as[T any](msg *T, kind string) *connect.Request[T] {
	req := connect.NewRequest(msg)
	if kind != "" {
		req.Header().Set("X-Test-Principal", kind)
	}
	return req
}

func TestReleaseDeskAgentsCanDraftButNeverSave(t *testing.T) {
	r := newReleaseTransport(t)
	before := r.state()
	ctx := context.Background()
	opened, err := r.client.OpenDesk(ctx, as(&pb.OpenDeskRequest{RepositoryId: r.repoID, BaseRef: "master", HeadRef: "agi"}, "agent"))
	if err != nil {
		t.Fatalf("agent open: %v", err)
	}
	desk := opened.Msg
	if desk.GetTotals().GetAreas() != 2 || desk.GetHead().GetRef() != "agi" {
		t.Fatalf("snapshot = %+v", desk.GetTotals())
	}
	r.reviewedDraft(desk.GetId(), "This release adds a desk that drafts release notes.")
	handoff, err := r.client.GetHandoff(ctx, as(&pb.GetDeskRequest{RepositoryId: r.repoID, DeskId: desk.GetId()}, "agent"))
	if err != nil {
		t.Fatal(err)
	}
	h := handoff.Msg
	if !h.GetCopyUnlocked() || h.GetGithubPublish().GetAvailable() || h.GetCompareUrl() != "https://github.com/example-org/example-repo/compare/master...agi?expand=1" {
		t.Fatalf("handoff = copy %v publish %+v compare %q", h.GetCopyUnlocked(), h.GetGithubPublish(), h.GetCompareUrl())
	}
	_, err = r.client.ResolvePrivacyFinding(ctx, as(&pb.ResolvePrivacyFindingRequest{RepositoryId: r.repoID, DeskId: desk.GetId(), FindingId: "flag", Action: "keep"}, "agent"))
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("agent privacy override = %v, want permission denied", err)
	}
	save := &pb.SaveReleaseFileRequest{RepositoryId: r.repoID, DeskId: desk.GetId(), Version: "v0.2.0", ExpectedBodyDigest: h.GetBodyDigest(), IntentId: r.intent(releaseSaveOperation)}
	for _, kind := range []string{"agent", ""} {
		_, err := r.client.SaveReleaseFile(ctx, as(save, kind))
		if code := connect.CodeOf(err); code != connect.CodePermissionDenied && code != connect.CodeUnauthenticated {
			t.Fatalf("caller %q save = %v, want refusal", kind, err)
		}
	}
	if _, err := os.Stat(filepath.Join(r.dir, "docs", "releases")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused save created files: %v", err)
	}
	if after := r.state(); after != before {
		t.Fatal("desk reads or refused saves changed repository state")
	}
}

func TestReleaseDeskSaveNeedsItsOwnIntentAndArrivesUnstaged(t *testing.T) {
	r := newReleaseTransport(t)
	ctx := context.Background()
	opened, err := r.client.OpenDesk(ctx, as(&pb.OpenDeskRequest{RepositoryId: r.repoID, BaseRef: "master", HeadRef: "agi"}, "human"))
	if err != nil {
		t.Fatal(err)
	}
	deskID := opened.Msg.GetId()
	r.reviewedDraft(deskID, "This release adds a desk that drafts release notes.")
	handoff, err := r.client.GetHandoff(ctx, as(&pb.GetDeskRequest{RepositoryId: r.repoID, DeskId: deskID}, "human"))
	if err != nil {
		t.Fatal(err)
	}
	digest := handoff.Msg.GetBodyDigest()
	before := r.state()
	request := func(intent, version, body string) *connect.Request[pb.SaveReleaseFileRequest] {
		return as(&pb.SaveReleaseFileRequest{RepositoryId: r.repoID, DeskId: deskID, Version: version, ExpectedBodyDigest: body, IntentId: intent}, "human")
	}

	if _, err := r.client.SaveReleaseFile(ctx, request("", "v0.2.0", digest)); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("save without intent = %v", err)
	}
	if _, err := r.client.SaveReleaseFile(ctx, request(r.intent("repo.files.content"), "v0.2.0", digest)); err == nil {
		t.Fatal("an intent for another writer authorized the release save")
	}
	if _, err := r.client.SaveReleaseFile(ctx, request(r.intent(releaseSaveOperation), "v0.2.0", "sha256:stale")); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("save of an unreviewed body = %v", err)
	}
	if _, err := r.client.SaveReleaseFile(ctx, request(r.intent(releaseSaveOperation), "v9.9.9", digest)); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("save under another version = %v", err)
	}

	saved, err := r.client.SaveReleaseFile(ctx, request(r.intent(releaseSaveOperation), "v0.2.0", digest))
	if err != nil {
		t.Fatalf("human save: %v", err)
	}
	if saved.Msg.GetPath() != "docs/releases/v0.2.0.md" || saved.Msg.GetStaged() {
		t.Fatalf("saved = %+v", saved.Msg)
	}
	content, err := os.ReadFile(filepath.Join(r.dir, "docs", "releases", "v0.2.0.md"))
	if err != nil || !strings.Contains(string(content), "This release adds a desk") {
		t.Fatalf("release file = %q %v", content, err)
	}
	if after := r.state(); after != before {
		t.Fatal("saving changed refs, HEAD or the index; the file must arrive unstaged")
	}
	if status := r.git("status", "--porcelain", "--untracked-files=all"); status != "?? docs/releases/v0.2.0.md" {
		t.Fatalf("git status after save = %q", status)
	}
	if _, err := r.client.SaveReleaseFile(ctx, request(r.intent(releaseSaveOperation), "v0.2.0", digest)); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("second save = %v, want refusal to overwrite", err)
	}
	if again, _ := os.ReadFile(filepath.Join(r.dir, "docs", "releases", "v0.2.0.md")); string(again) != string(content) {
		t.Fatal("the release file was overwritten")
	}
}

func TestReleaseProviderActsOnlyWithTheCallersOwnCredentials(t *testing.T) {
	agent := &releaseDeskAgent{}
	if agent.CanStart(context.Background()) {
		t.Fatal("a background context must not start Agent Manager work")
	}
	if !agent.CanStart(stagedAgentOwnerContext()) {
		t.Fatal("a signed-in owner's request must be able to start work")
	}
	expired, cancel := context.WithCancel(stagedAgentOwnerContext())
	cancel()
	if agent.CanStart(expired) {
		t.Fatal("a finished request's proof must not be reused")
	}
}
