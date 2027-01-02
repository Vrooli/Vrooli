package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/internal/config"
	"git-control-tower/internal/policygate"
	"git-control-tower/internal/releasedesk"
	"git-control-tower/internal/reviewjobs"
	"git-control-tower/internal/worktree"
	worktreemocks "git-control-tower/internal/worktree/mocks"
	"github.com/vrooli/cli-core/cliutil"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release"
	releaseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release/release_v1connect"
)

// releaseTransport serves ReleaseDeskService behind the production policy
// interceptor over immutable Git records and filesystem-only write targets.
type releaseTransport struct {
	t      *testing.T
	dir    string
	repoID string
	server *Server
	client releaseconnect.ReleaseDeskServiceClient
	reader *releaseRecordReader
	runner *releaseTransportGit
}

type releaseTransportGit struct{ *FakeGitRunner }

func (g *releaseTransportGit) Diff(ctx context.Context, repoDir, path string, staged bool) ([]byte, error) {
	g.recordCall("Diff", repoDir, path, fmt.Sprintf("staged=%v", staged))
	files := g.Unstaged
	if staged {
		files = g.Staged
	}
	var diffs []string
	for name, content := range files {
		if path != "" && path != name {
			continue
		}
		diffs = append(diffs, fmt.Sprintf("diff --git a/%s b/%s\nindex 1234567..abcdef0 100644\n--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n-old content\n+%s", name, name, name, name, strings.TrimSuffix(content, "\n")))
	}
	sort.Strings(diffs)
	return []byte(strings.Join(diffs, "\n")), nil
}

type releaseRecordReader struct {
	baseOID string
	headOID string
	oldBlob string
	alphaID string
	betaID  string
	blobs   map[string][]byte
}

func newReleaseRecordReader() *releaseRecordReader {
	r := &releaseRecordReader{
		baseOID: strings.Repeat("1", 40),
		headOID: strings.Repeat("2", 40),
		oldBlob: strings.Repeat("a", 40),
		alphaID: strings.Repeat("b", 40),
		betaID:  strings.Repeat("c", 40),
		blobs: map[string][]byte{
			strings.Repeat("a", 40): []byte("# Alpha\n\nAlpha tracks deliveries.\n"),
			strings.Repeat("b", 40): []byte("# Alpha\n\nAlpha tracks deliveries and drafts releases.\n"),
			strings.Repeat("c", 40): []byte("# Beta\n\nBeta writes release notes.\n"),
		},
	}
	return r
}

func (r *releaseRecordReader) Read(_ context.Context, _ string, stdin []byte, _ int, args ...string) ([]byte, error) {
	if err := releasedesk.ReadOnly(args); err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, errors.New("empty release-reader command")
	}
	joined := strings.Join(args, " ")
	switch args[0] {
	case "rev-parse":
		if strings.Contains(joined, "master") && r.baseOID != "" {
			return []byte(r.baseOID + "\n"), nil
		}
		if strings.Contains(joined, "agi") && r.headOID != "" {
			return []byte(r.headOID + "\n"), nil
		}
	case "merge-base":
		return []byte(r.baseOID + "\n"), nil
	case "rev-list":
		if strings.HasSuffix(args[len(args)-1], ".."+r.headOID) {
			return []byte("1\n"), nil
		}
		return []byte("0\n"), nil
	case "describe":
		return []byte("v0.1.0\n"), nil
	case "diff":
		if strings.Contains(joined, "--raw") {
			zero := strings.Repeat("0", 40)
			return []byte(fmt.Sprintf(":100644 100644 %s %s M\x00scenarios/alpha/README.md\x00:000000 100644 %s %s A\x00scenarios/beta/README.md\x00", r.oldBlob, r.alphaID, zero, r.betaID)), nil
		}
		return []byte("1\t1\tscenarios/alpha/README.md\x002\t0\tscenarios/beta/README.md\x00"), nil
	case "ls-tree":
		if args[len(args)-1] == r.baseOID {
			return []byte(fmt.Sprintf("100644 blob %s %d\tscenarios/alpha/README.md\x00", r.oldBlob, len(r.blobs[r.oldBlob]))), nil
		}
		return []byte(fmt.Sprintf("100644 blob %s %d\tscenarios/alpha/README.md\x00100644 blob %s %d\tscenarios/beta/README.md\x00", r.alphaID, len(r.blobs[r.alphaID]), r.betaID, len(r.blobs[r.betaID]))), nil
	case "log":
		if strings.Contains(joined, "--name-only") {
			return []byte("\x1e" + r.headOID + "\x00scenarios/alpha/README.md\x00scenarios/beta/README.md\x00"), nil
		}
		return []byte("\x1e" + r.headOID + "\x1f" + r.baseOID + "\x1fFixture Author\x1f2026-12-01T12:00:00Z\x1fRelease desk\x1fAdds release notes.\n"), nil
	case "cat-file":
		var out strings.Builder
		for _, oid := range strings.Fields(string(stdin)) {
			blob, ok := r.blobs[oid]
			if !ok {
				fmt.Fprintf(&out, "%s missing\n", oid)
				continue
			}
			fmt.Fprintf(&out, "%s blob %d\n", oid, len(blob))
			out.Write(blob)
			out.WriteByte('\n')
		}
		return []byte(out.String()), nil
	}
	return nil, fmt.Errorf("unexpected release-reader command %q", args)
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
	if r.runner != nil && r.runner.Staged[path] != "" {
		r.runner.Unstaged[path] = content
	}
}

// git applies only the two explicit in-memory index/ref setup operations used
// by the repository surface transport test. It never launches a process.
func (r *releaseTransport) git(args ...string) string {
	r.t.Helper()
	if r.runner == nil {
		r.t.Fatal("fake Git runner is not initialized")
	}
	switch {
	case len(args) == 3 && args[0] == "add" && args[1] == "--":
		path := args[2]
		data, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(path)))
		if err != nil {
			r.t.Fatal(err)
		}
		r.runner.Staged[path] = string(data)
		delete(r.runner.Unstaged, path)
	case len(args) == 3 && args[0] == "update-ref" && args[1] == "refs/remotes/origin/master":
		ref := r.runner.LocalBranches["master"]
		ref.Name, ref.OID = "origin/master", r.reader.baseOID
		r.runner.RemoteBranches["origin/master"] = ref
	default:
		r.t.Fatalf("unsupported fake Git fixture mutation %q", args)
	}
	return ""
}

// state hashes the simulated refs/index and all fixture files outside
// docs/releases, which is the only path the desk may create.
func (r *releaseTransport) state() string {
	r.t.Helper()
	h := sha256.New()
	var files []string
	if err := filepath.WalkDir(r.dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(r.dir, path)
		if err != nil {
			return err
		}
		if rel == "go.mod" {
			return nil // the repository-surface test adds a contract fixture module.
		}
		if entry.IsDir() && rel == ".vrooli" {
			return filepath.SkipDir // the repository-surface test adds a contract input later.
		}
		if entry.IsDir() && (rel == filepath.Join("docs", "releases") || strings.HasPrefix(rel, filepath.Join("docs", "releases")+string(filepath.Separator))) {
			return filepath.SkipDir
		}
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files = append(files, fmt.Sprintf("%s %x", filepath.ToSlash(rel), sha256.Sum256(data)))
		return nil
	}); err != nil {
		r.t.Fatal(err)
	}
	sort.Strings(files)
	fmt.Fprintln(h, strings.Join(files, "\n"))
	if r.runner != nil {
		fmt.Fprintf(h, "branch %s %s %s\n", r.runner.Branch.Head, r.runner.Branch.OID, r.runner.Branch.Upstream)
		for _, labelAndFiles := range []struct {
			label string
			files map[string]string
		}{{"staged", r.runner.Staged}, {"unstaged", r.runner.Unstaged}} {
			paths := make([]string, 0, len(labelAndFiles.files))
			for path := range labelAndFiles.files {
				paths = append(paths, path)
			}
			sort.Strings(paths)
			for _, path := range paths {
				fmt.Fprintf(h, "%s %s %x\n", labelAndFiles.label, path, sha256.Sum256([]byte(labelAndFiles.files[path])))
			}
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func newReleaseTransport(t *testing.T) *releaseTransport {
	t.Helper()
	r := &releaseTransport{t: t, dir: t.TempDir(), reader: newReleaseRecordReader()}
	r.write("scenarios/alpha/README.md", "# Alpha\n\nAlpha tracks deliveries.\n")
	r.write("scenarios/alpha/README.md", "# Alpha\n\nAlpha tracks deliveries and drafts releases.\n")
	r.write("scenarios/beta/README.md", "# Beta\n\nBeta writes release notes.\n")
	remoteURL := "git@github.com:example-org/example-repo.git"

	ctx := context.Background()
	store := newTestRepoStore(t)
	record, err := store.Upsert(ctx, RepoRecord{Path: r.dir, Name: "fixture", RemoteURL: remoteURL})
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

	gitRunner := &releaseTransportGit{FakeGitRunner: NewFakeGitRunner().WithRepoRoot(r.dir).WithRemoteURL(remoteURL)}
	r.runner = gitRunner
	gitRunner.Branch.Head = "master"
	gitRunner.Branch.OID = r.reader.baseOID
	gitRunner.Branch.Upstream = "origin/master"
	gitRunner.LocalBranches = map[string]FakeBranchRef{
		"master": {Name: "master", Upstream: "origin/master", OID: r.reader.baseOID},
		"agi":    {Name: "agi", OID: r.reader.headOID},
	}
	gitRunner.RemoteBranches = map[string]FakeBranchRef{
		"origin/master": {Name: "origin/master", OID: r.reader.baseOID},
	}
	clock := time.Now().UTC()
	r.server = &Server{
		git: gitRunner, repos: NewRepoService(store, gitRunner), repoLock: NewRepoLock(), audit: &NoOpAuditLogger{},
		worktrees:     &worktreemocks.FakeInspector{IdentifyResult: worktree.Identity{CommonRepoRoot: r.dir, Branch: "master", WorktreeHead: r.reader.baseOID}},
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
		Git: r.reader, Repos: r.server.releaseRepo, Publisher: releasedesk.LockedPublisher{},
	}
	path, handler := releaseconnect.NewReleaseDeskServiceHandler(releaseDeskConnectServer{server: r.server}, connect.WithInterceptors(policygate.NewInterceptor(config.PolicyConfig{}, nil)))
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	transport := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		if kind := req.Header.Get("X-Test-Principal"); kind != "" {
			principal := policygate.Principal{Subject: "test-" + kind, Kind: cliutil.CallerKindHuman, Verified: true}
			if kind == "agent" {
				principal.Kind = cliutil.CallerKindVrooliAgent
			}
			ctx = policygate.WithPrincipal(ctx, principal)
		}
		mux.ServeHTTP(w, req.WithContext(ctx))
	})
	r.client = releaseconnect.NewReleaseDeskServiceClient(inProcessHTTPClient(transport), "http://gct.test")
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

func TestReleaseDeskHandoffRequiresLocalBranchesToMatchPins(t *testing.T) {
	r := newReleaseTransport(t)
	ctx := context.Background()
	opened, err := r.client.OpenDesk(ctx, as(&pb.OpenDeskRequest{RepositoryId: r.repoID, BaseRef: "master", HeadRef: "agi"}, "human"))
	if err != nil {
		t.Fatal(err)
	}
	deskID := opened.Msg.GetId()
	r.reviewedDraft(deskID, "Reviewed draft of the pinned branches.")
	read := func() *pb.ReleaseHandoff {
		t.Helper()
		resp, err := r.client.GetHandoff(ctx, as(&pb.GetDeskRequest{RepositoryId: r.repoID, DeskId: deskID}, "human"))
		if err != nil {
			t.Fatal(err)
		}
		return resp.Msg
	}
	pinned := read()
	if pinned.GetCompareUrl() == "" || !pinned.GetCopyUnlocked() {
		t.Fatalf("pinned handoff = %+v", pinned)
	}
	base, head := r.reader.baseOID, r.reader.headOID
	for _, test := range []struct{ name, base, head string }{
		{"head moved", base, strings.Repeat("3", 40)},
		{"base moved", strings.Repeat("4", 40), head},
		{"head missing", base, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			r.reader.baseOID, r.reader.headOID = test.base, test.head
			changed := read()
			if changed.GetCompareUrl() != "" || changed.GetBodyDigest() != pinned.GetBodyDigest() || !changed.GetCopyUnlocked() {
				t.Fatalf("handoff after movement = %+v", changed)
			}
		})
	}
	r.reader.baseOID, r.reader.headOID = base, head
	if again := read(); again.GetCompareUrl() != pinned.GetCompareUrl() {
		t.Fatalf("matching refs did not restore comparison: %+v", again)
	}
}

func TestReleaseDeskHandoffWithholdsComparisonForChangedDraftEvidence(t *testing.T) {
	r := newReleaseTransport(t)
	ctx := context.Background()
	opened, err := r.client.OpenDesk(ctx, as(&pb.OpenDeskRequest{RepositoryId: r.repoID, BaseRef: "master", HeadRef: "agi"}, "human"))
	if err != nil {
		t.Fatal(err)
	}
	deskID := opened.Msg.GetId()
	r.reviewedDraft(deskID, "Release notes from the reviewed source.")
	desk, snapshot, err := r.server.releaseDesk.LoadDesk(ctx, r.repoID, deskID)
	if err != nil {
		t.Fatal(err)
	}
	area, ok := snapshot.AreaByKey("scenarios/alpha")
	if !ok {
		t.Fatal("fixture is missing Alpha evidence")
	}
	section := &desk.Draft.Sections[0]
	section.Basis = map[string]string{area.Key: "older-evidence"}
	read := func() *pb.ReleaseHandoff {
		t.Helper()
		if err := r.server.releaseDesk.Store.SaveDesk(ctx, desk, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		handoff, err := r.client.GetHandoff(ctx, as(&pb.GetDeskRequest{RepositoryId: r.repoID, DeskId: deskID}, "human"))
		if err != nil {
			t.Fatal(err)
		}
		return handoff.Msg
	}
	old := read()
	if old.GetCompareUrl() != "" || !old.GetCopyUnlocked() || old.GetBodyDigest() == "" {
		t.Fatalf("handoff with outdated evidence = %+v", old)
	}
	section.Basis[area.Key] = area.Fingerprint
	current := read()
	if current.GetCompareUrl() == "" || current.GetBodyDigest() != old.GetBodyDigest() {
		t.Fatalf("handoff with current evidence = %+v", current)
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
	if status, err := r.server.git.StatusPorcelainV2(ctx, r.dir); err != nil || strings.Contains(string(status), "docs/releases/v0.2.0.md") {
		t.Fatalf("release write altered the injected index/status: %q err=%v", status, err)
	}
	if _, err := r.client.SaveReleaseFile(ctx, request(r.intent(releaseSaveOperation), "v0.2.0", digest)); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("second save = %v, want refusal to overwrite", err)
	}
	if again, _ := os.ReadFile(filepath.Join(r.dir, "docs", "releases", "v0.2.0.md")); string(again) != string(content) {
		t.Fatal("the release file was overwritten")
	}
}

type releaseIntentStore struct {
	policygate.IntentStore
	afterConsume func()
}

func (s releaseIntentStore) Consume(ctx context.Context, id, principal, repo, op, revision, digest string, now time.Time) (policygate.Intent, error) {
	intent, err := s.IntentStore.Consume(ctx, id, principal, repo, op, revision, digest, now)
	if err == nil {
		s.afterConsume()
	}
	return intent, err
}

func TestReleaseDeskRejectsDraftChangedDuringWriteAdmission(t *testing.T) {
	r := newReleaseTransport(t)
	ctx := context.Background()
	opened, err := r.client.OpenDesk(ctx, as(&pb.OpenDeskRequest{RepositoryId: r.repoID, BaseRef: "master", HeadRef: "agi"}, "human"))
	if err != nil {
		t.Fatal(err)
	}
	deskID := opened.Msg.GetId()
	r.reviewedDraft(deskID, "First reviewed draft.")
	handoff, err := r.client.GetHandoff(ctx, as(&pb.GetDeskRequest{RepositoryId: r.repoID, DeskId: deskID}, "human"))
	if err != nil {
		t.Fatal(err)
	}
	r.server.intentService = policygate.NewIntentService(releaseIntentStore{
		IntentStore:  policygate.NewMemoryIntentStore(),
		afterConsume: func() { r.reviewedDraft(deskID, "Changed during admission.") },
	})
	_, err = r.client.SaveReleaseFile(ctx, as(&pb.SaveReleaseFileRequest{
		RepositoryId: r.repoID, DeskId: deskID, Version: "v0.2.0",
		ExpectedBodyDigest: handoff.Msg.GetBodyDigest(), IntentId: r.intent(releaseSaveOperation),
	}, "human"))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "review the body again") {
		t.Fatalf("save after an intervening draft edit = %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "docs", "releases", "v0.2.0.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale admission created a file: %v", err)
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
