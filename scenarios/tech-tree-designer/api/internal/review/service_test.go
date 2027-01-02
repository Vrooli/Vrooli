package review

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	atlas "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	"google.golang.org/protobuf/proto"
	domain "tech-tree-designer/internal/atlas"
)

func setup(t *testing.T) (*Service, *pb.ReviseProposalRequest) {
	t.Helper()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(domain.Schema), database.SchemaProviderFunc(Schema)))
	workspace := domain.NewService(db)
	world, err := workspace.CreateWorld(t.Context(), &atlas.CreateWorldRequest{Name: "Learning systems", RequestId: "make-world"})
	require.NoError(t, err)
	svc := newServiceAt(db, workspace, t.TempDir())
	return svc, &pb.ReviseProposalRequest{Id: "seat-handoff", RequestId: "draft", Title: "Return control to the learner", WorldId: world.World.Id, WorldRevision: world.World.Revision}
}

func item(name, text string) *pb.EntryInput { return &pb.EntryInput{Path: name, Text: &text} }

func freeze(t *testing.T, s *Service, r *pb.ReviseProposalRequest) *pb.Proposal {
	t.Helper()
	p, err := s.ReviseProposal(t.Context(), r)
	require.NoError(t, err)
	paths := []string{}
	for _, entry := range p.Entries {
		paths = append(paths, entry.Path)
	}
	selected, err := s.ReviewSelection(t.Context(), &pb.ReviewSelectionRequest{RequestId: "review", Id: r.Id, Revision: p.Summary.Revision, ManifestDigest: p.Summary.ManifestDigest, Paths: paths})
	require.NoError(t, err)
	return selected
}

func applyRequest(p *pb.Proposal, action pb.ApplicationAction) *pb.ApplySelectionRequest {
	return &pb.ApplySelectionRequest{Id: p.Summary.Id, Revision: p.Summary.Revision, SelectionDigest: p.Selection.Digest, RequestId: "accept", Action: action}
}

func TestMultiTargetWorkspaceSurvivesAmendment(t *testing.T) {
	s, r := setup(t)
	ctx := t.Context()
	basePath := "scenarios/classroom/PRD.md"
	require.NoError(t, os.MkdirAll(filepath.Join(s.root, "scenarios/classroom"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(s.root, basePath), []byte("before"), 0644))
	base, err := s.ReadContent(ctx, &pb.ReadContentRequest{Path: basePath})
	require.NoError(t, err)
	r.Entries = []*pb.EntryInput{
		item(basePath, "after"),
		item("scenarios/new-room/requirements/index.json", `{"requirements":[]}`),
		item("scenarios/new-room/experience/review.json", "{}"),
		item("resources/screen/README.md", "Screen handoff"),
		item("packages/control/README.md", "Control"),
		item("docs/handoff.md", "Shared steps"),
		item("scenarios/new-room/skills/handoff/SKILL.md", "Draft skill"),
		item("scenarios/new-room/.vrooli/program-runtime/offline.json", "{}"),
		item("atlas/decision/proposal", `{"id":"proposal","status":"accepted"}`),
	}
	r.Entries[0].BaseDigest = base.Digest
	r.Entries[0].BaseMode = base.Mode
	r.Entries[1].Requires = []string{basePath}
	v1 := freeze(t, s, r)
	require.Equal(t, "reviewed", v1.Summary.State)
	require.Len(t, v1.Selection.Paths, 9)
	// Duplicate retries tolerate lost replies. Reusing a request key with
	// changed input must never create or overwrite a revision.
	replay, err := s.ReviseProposal(ctx, r)
	require.NoError(t, err)
	require.Equal(t, v1.Summary.ManifestDigest, replay.Summary.ManifestDigest)
	r.Entries[0].Text = proto.String("amended")
	_, err = s.ReviseProposal(ctx, r)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	r.ExpectedRevision = 1
	r.RequestId = "amend"
	v2, err := s.ReviseProposal(ctx, r)
	require.NoError(t, err)
	require.Equal(t, uint32(1), v2.ParentRevision)
	require.Nil(t, v2.Selection)
	require.NotEqual(t, v1.Summary.ManifestDigest, v2.Summary.ManifestDigest)
	dir, err := s.ListProposals(ctx, &pb.ListProposalsRequest{WorldId: r.WorldId})
	require.NoError(t, err)
	require.Len(t, dir.Proposals, 1)
	require.Equal(t, uint32(2), dir.Proposals[0].Revision)
	require.NoFileExists(t, filepath.Join(s.root, r.Entries[6].Path))
	original, err := os.ReadFile(filepath.Join(s.root, basePath))
	require.NoError(t, err)
	require.Equal(t, "before", string(original))
	// Source loss cannot retarget historical references.
	require.NoError(t, os.Remove(filepath.Join(s.root, basePath)))
	reopened := NewService(s.db, s.world)
	for _, test := range []struct {
		revision uint32
		base     bool
		text     string
	}{{1, true, "before"}, {1, false, "after"}, {2, false, "amended"}} {
		got, err := reopened.ReadContent(ctx, &pb.ReadContentRequest{Id: r.Id, Revision: test.revision, Base: test.base, Path: basePath})
		require.NoError(t, err)
		require.Equal(t, test.text, got.Text)
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM review_content WHERE digest=?", v1.Entries[0].Digest)
	require.NoError(t, err)
	_, err = reopened.ReadContent(ctx, &pb.ReadContentRequest{Id: r.Id, Revision: 1, Path: basePath})
	require.Equal(t, connect.CodeDataLoss, connect.CodeOf(err))
}

func TestUnsafeAndUnsupportedEffectsRefused(t *testing.T) {
	s, r := setup(t)
	ctx := t.Context()
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(s.root, "docs")))
	for _, path := range []string{"/README.md", "docs/link.md", "scenarios/../README.md", "scenarios/foo/.env", "scenarios/foo/.vrooli/program-runtime/secrets.json", "scenarios/foo/.vrooli/program-runtime/entry.py", "scenarios/foo/.vrooli/program-runtime/../private.json", "scenarios/foo/.vrooli/service.json", "scenarios/foo/credentials.md", "packages/proto/gen/script.md", "README.md/", "config.json", "atlas/receipt/abc", "resources/demo/README.md\\x"} {
		r.Entries = []*pb.EntryInput{item(path, "body")}
		_, err := s.ReviseProposal(ctx, r)
		require.Error(t, err, path)
	}
	for _, entries := range [][]*pb.EntryInput{
		{item("README.md", "body"), item("readme.md", "other")},
		{{Path: "README.md", Remove: true}},
		{item("README.md", "api_key = testfakevalue")},
		{item("README.md", strings.Repeat("a", 2<<20+1))},
		{{Path: "README.md", Text: proto.String("text"), Requires: []string{"missing"}}},
	} {
		r.Entries = entries
		_, err := s.ReviseProposal(ctx, r)
		require.Error(t, err)
	}
	r.Entries = []*pb.EntryInput{item("README.md", "Design")}
	p := freeze(t, s, r)
	for _, action := range []pb.ApplicationAction{accept, dispatch} {
		in := applyRequest(p, action)
		in.GrantRef = "caller-asserted-grant"
		_, err := s.ApplySelection(ctx, in)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	}
	require.NoFileExists(t, filepath.Join(s.root, "README.md"))
}

func TestSelectionRejectsInvalidContractOrMissingDependency(t *testing.T) {
	s, r := setup(t)
	ctx := t.Context()
	require.NoError(t, os.MkdirAll(filepath.Join(s.root, schemas), 0755))
	r.Entries = []*pb.EntryInput{item("README.md", "Design"), item("PRD.md", "Requirements"), item(schemas+"demo/v1/control.proto", "message Bad {")}
	r.Entries[1].Requires = []string{"README.md"}
	draft, err := s.ReviseProposal(ctx, r)
	require.NoError(t, err)
	require.NotEmpty(t, draft.Entries[2].Findings)
	for _, entry := range r.Entries[1:] {
		_, err = s.ReviewSelection(ctx, &pb.ReviewSelectionRequest{RequestId: "review", Id: r.Id, Revision: 1, ManifestDigest: draft.Summary.ManifestDigest, Paths: []string{entry.Path}})
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	}
	selected, err := s.ReviewSelection(ctx, &pb.ReviewSelectionRequest{RequestId: "review", Id: r.Id, Revision: 1, ManifestDigest: draft.Summary.ManifestDigest, Paths: []string{"README.md"}})
	require.NoError(t, err)
	require.Equal(t, []string{"README.md"}, selected.Selection.Paths)
	require.NoFileExists(t, filepath.Join(s.root, r.Entries[2].Path))
}

type interrupted struct {
	WorldOwner
	calls int
}

func (w *interrupted) CommitReviewed(ctx context.Context, req *atlas.CommitWorldRequest) (*atlas.CommitWorldResponse, error) {
	w.calls++
	if _, err := w.WorldOwner.CommitReviewed(ctx, req); err != nil {
		return nil, err
	}
	return nil, errors.New("lost reply")
}

func TestRecoverRealWorldCommitAfterLostAcknowledgement(t *testing.T) {
	s, r := setup(t)
	ctx := t.Context()
	interrupted := &interrupted{WorldOwner: s.world}
	s.world = interrupted
	mappingFixture(t, s, r, false)
	p := freeze(t, s, r)
	req := applyRequest(p, accept)
	first, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "recovering", first.Summary.State)
	restarted := NewService(s.db, s.world)
	retry, err := restarted.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "recovering", retry.Summary.State)
	req.RequestId = "lookup"
	req.Action = reconcile
	got, err := restarted.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "applied", got.Summary.State)
	require.Equal(t, 1, interrupted.calls)
	require.Len(t, got.Receipts, 2)
	require.Contains(t, got.Receipts[0].ReceiptRef, "@3")
	loaded, err := s.world.LoadWorld(ctx, &atlas.LoadWorldRequest{WorldId: r.WorldId})
	require.NoError(t, err)
	require.Equal(t, uint32(3), loaded.World.Revision)
	require.Len(t, loaded.Documents, 3)
}

func TestWorldConflictsDoNotOverwriteNewerWork(t *testing.T) {
	s, r := setup(t)
	ctx := t.Context()
	r.Entries = []*pb.EntryInput{item("atlas/decision/work", `{"id":"work","mode":"one"}`)}
	p := freeze(t, s, r)
	_, err := s.world.CommitWorld(ctx, &atlas.CommitWorldRequest{WorldId: r.WorldId, ExpectedRevision: 1, RequestId: "other", Message: "Other work", Changes: []*atlas.Change{{Kind: "decision", Id: "work", Json: `{"id":"work","mode":"two"}`}}})
	require.NoError(t, err)
	req := applyRequest(p, accept)
	result, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "conflicted", result.Summary.State)
	loaded, err := s.world.LoadWorld(ctx, &atlas.LoadWorldRequest{WorldId: r.WorldId})
	require.NoError(t, err)
	require.Contains(t, loaded.Documents[0].Json, "two")
}

func TestContentOffsetsAndDigest(t *testing.T) {
	s, r := setup(t)
	ctx := t.Context()
	text := strings.Repeat("x", 128*1024-1) + "🔒"
	r.Entries = []*pb.EntryInput{item("README.md", text)}
	freeze(t, s, r)
	read := &pb.ReadContentRequest{Id: r.Id, Revision: 1, Path: "README.md"}
	first, err := s.ReadContent(ctx, read)
	require.NoError(t, err)
	require.NotZero(t, first.NextOffset)
	read.Offset = first.NextOffset
	_, err = s.ReadContent(ctx, read)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	read.ExpectedDigest = first.Digest
	rest, err := s.ReadContent(ctx, read)
	require.NoError(t, err)
	require.Equal(t, text, first.Text+rest.Text)
}

// Test-only fault injection. Production has no fixture grant resolver.
type testAuthority struct{ remaining int }

func (g *testAuthority) Check(_ context.Context, ref string, _ *pb.Proposal, _ *pb.Entry) error {
	if ref != "scope" || g.remaining == 0 {
		return denied("grant revoked")
	}
	g.remaining--
	return nil
}

type testOwner struct {
	root        string
	receipts    map[string]string
	writes      map[string]int
	lose        string
	unavailable bool
}

func (a *testOwner) Lookup(_ context.Context, key string) (string, error) {
	if a.unavailable {
		return "", errors.New("offline")
	}
	return a.receipts[key], nil
}
func (a *testOwner) Apply(_ context.Context, key, _ string, _ *pb.Proposal, e *pb.Entry, text string) (string, error) {
	a.writes[e.Path]++
	if err := os.WriteFile(filepath.Join(a.root, e.Path), []byte(text), 0644); err != nil {
		return "", err
	}
	a.receipts[key] = "test-receipt/" + key
	if a.lose == e.Path {
		return "", errors.New("interrupted")
	}
	return a.receipts[key], nil
}

func TestOwnerRecoveryHoldsDependenciesAndRechecksGrant(t *testing.T) {
	s, r := setup(t)
	ctx := t.Context()
	first := &testOwner{root: s.root, receipts: map[string]string{}, writes: map[string]int{}, lose: "PRD.md"}
	grant := &testAuthority{remaining: 5} // Three preflight checks and two writes.
	s.authority = grant
	s.owners = map[string]Owner{"Project": first}
	r.Entries = []*pb.EntryInput{item("README.md", "a"), item("PRD.md", "b"), item("DESIGN.md", "c")}
	r.Entries[2].Requires = []string{"PRD.md"}
	p := freeze(t, s, r)
	req := applyRequest(p, dispatch)
	req.GrantRef = "scope"
	initial, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "recovering", initial.Summary.State)
	require.NoFileExists(t, filepath.Join(s.root, "DESIGN.md"))
	req.Action = reconcile
	req.RequestId = "read"
	first.unavailable = true
	offline, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "recovering", offline.Summary.State)
	req.RequestId = "lookup"
	first.unavailable = false
	recovered, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "partial", recovered.Summary.State)
	require.NoFileExists(t, filepath.Join(s.root, "DESIGN.md"))
	req.Action = dispatch
	req.RequestId = "expired"
	_, err = s.ApplySelection(ctx, req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.NoFileExists(t, filepath.Join(s.root, "DESIGN.md"))
	grant.remaining = 3 // Revocation between preflight and the remaining write.
	req.RequestId = "during-write"
	expired, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "partial", expired.Summary.State)
	require.NoFileExists(t, filepath.Join(s.root, "DESIGN.md"))
	grant.remaining = 4
	req.RequestId = "renewed"
	completed, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "applied", completed.Summary.State)
	require.Equal(t, map[string]int{"README.md": 1, "PRD.md": 1, "DESIGN.md": 1}, first.writes)
}

func TestOwnerChecksChangedPermissionsAndPreservesAdjacentFiles(t *testing.T) {
	s, r := setup(t)
	ctx := t.Context()
	first := &testOwner{root: s.root, receipts: map[string]string{}, writes: map[string]int{}}
	s.authority = &testAuthority{remaining: 4}
	s.owners = map[string]Owner{"Project": first}
	r.Entries = []*pb.EntryInput{item("README.md", "a"), item("PRD.md", "after")}
	require.NoError(t, os.WriteFile(filepath.Join(s.root, "PRD.md"), []byte("before"), 0644))
	base, err := s.ReadContent(ctx, &pb.ReadContentRequest{Path: "PRD.md"})
	require.NoError(t, err)
	r.Entries[1].BaseMode = base.Mode
	r.Entries[1].BaseDigest = base.Digest
	p := freeze(t, s, r)
	require.NoError(t, os.Chmod(filepath.Join(s.root, "PRD.md"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(s.root, "DESIGN.md"), []byte("other"), 0644))
	req := applyRequest(p, dispatch)
	req.GrantRef = "scope"
	result, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "partial", result.Summary.State)
	require.Equal(t, "conflicted", result.Receipts[1].State)
	req.Action = cancel
	req.RequestId = "stop"
	stopped, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "cancelled", stopped.Summary.State)
	require.NotEmpty(t, stopped.Receipts[0].ReceiptRef)
	for name, want := range map[string]string{"DESIGN.md": "other", "PRD.md": "before", "README.md": "a"} {
		raw, err := os.ReadFile(filepath.Join(s.root, name))
		require.NoError(t, err)
		require.Equal(t, want, string(raw))
	}
}

func TestInvalidOrStaleWorldBlocksMixedPublicationBeforeSourceWrite(t *testing.T) {
	s, r := setup(t)
	ctx := t.Context()
	r.Entries = []*pb.EntryInput{item("docs/change.md", "Change"), item("atlas/tile/course", `{"id":"course","name":"Course","kind":"domain","parent":"missing"}`)}
	p, err := s.ReviseProposal(ctx, r)
	require.NoError(t, err)
	_, err = s.ReviewSelection(ctx, &pb.ReviewSelectionRequest{RequestId: "invalid", Id: r.Id, Revision: 1, ManifestDigest: p.Summary.ManifestDigest, Paths: []string{"docs/change.md", "atlas/tile/course"}})
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	r.ExpectedRevision = 1
	r.RequestId = "child"
	r.Entries[1] = item("atlas/tile/course", `{"id":"course","name":"Course","kind":"sector","parent":""}`)
	p = freeze(t, s, r)
	before, err := s.world.LoadWorld(ctx, &atlas.LoadWorldRequest{WorldId: r.WorldId})
	require.NoError(t, err)
	require.Equal(t, uint32(1), before.World.Revision)
	require.Empty(t, before.Documents)
	_, err = s.world.CommitWorld(ctx, &atlas.CommitWorldRequest{WorldId: r.WorldId, ExpectedRevision: 1, RequestId: "other", Message: "Other work", Changes: []*atlas.Change{{Kind: "decision", Id: "other", Json: `{"id":"other"}`}}})
	require.NoError(t, err)
	req := applyRequest(p, dispatch)
	req.GrantRef = "owner@" + p.Selection.Digest
	_, err = s.ApplySelection(operator(ctx), req)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.NoFileExists(t, filepath.Join(s.root, "docs/change.md"))
}
