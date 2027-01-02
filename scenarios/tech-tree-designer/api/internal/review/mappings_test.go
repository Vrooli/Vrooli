package review

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	atlas "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	graph "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/graph"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	"google.golang.org/protobuf/proto"
)

type providerList struct{ items []*graph.SystemItem }

func (d providerList) ListSystems(ctx context.Context) (*graph.ListSystemsResponse, error) {
	return &graph.ListSystemsResponse{Systems: d.items}, nil
}

const draftDecision = `{"id":"decision","type":"assignment","status":"draft","target":"home","targetName":"Classroom","relation":"reuse","providers":["control"],"successors":[],"versions":{"control":"v1"},"rationale":"One owner","worldRevision":1,"author":"Ada","createdAt":"2026-12-31T19:00:00Z"}`
const reviewedLink = `{"id":"link","target":"home","system":"control","relation":"reuse","status":"accepted","revision":"v1","decision":"decision","rationale":"One owner","evidence":["scenarios/control/.vrooli/service.json"]}`

func mappingFixture(t *testing.T, s *Service, r *pb.ReviseProposalRequest, existing bool) *graph.SystemItem {
	t.Helper()
	owner := &graph.SystemItem{Id: "control", Kind: "scenario", Manifest: "scenarios/control/.vrooli/service.json", Revision: "v1"}
	s.inventory = providerList{items: []*graph.SystemItem{owner}}
	changes := []*atlas.Change{
		{Kind: "tile", Id: "home", Json: `{"id":"home","name":"Classroom","parent":"","kind":"sector"}`},
		{Kind: "decision", Id: "decision", Json: draftDecision},
	}
	if existing {
		changes = append(changes, &atlas.Change{Kind: "connection", Id: "link", Json: `{"id":"link","target":"home","system":"control","relation":"compose","status":"proposed"}`})
	}
	seed, err := s.world.CommitWorld(t.Context(), &atlas.CommitWorldRequest{WorldId: r.WorldId, ExpectedRevision: 1, RequestId: "seed", Message: "Draft choice", Changes: changes})
	require.NoError(t, err)
	r.WorldRevision = seed.World.Revision
	r.Entries = []*pb.EntryInput{item("atlas/connection/link", reviewedLink), item("atlas/decision/decision", strings.Replace(draftDecision, "draft", "accepted", 1))}
	return owner
}

func TestMappingRefusesUnboundOrFabricatedProviderChanges(t *testing.T) {
	for _, test := range []struct {
		name  string
		alter func(*pb.ReviseProposalRequest, *graph.SystemItem)
	}{
		{"bare accepted link", func(r *pb.ReviseProposalRequest, _ *graph.SystemItem) { r.Entries = r.Entries[:1] }},
		{"unknown owner", func(r *pb.ReviseProposalRequest, _ *graph.SystemItem) {
			r.Entries[0].Text = proto.String(strings.Replace(reviewedLink, "control", "unknown-owner", 1))
		}},
		{"missing manifest", func(_ *pb.ReviseProposalRequest, o *graph.SystemItem) { o.Missing = true }},
		{"changed provider", func(_ *pb.ReviseProposalRequest, o *graph.SystemItem) { o.Revision = "v2" }},
		{"unreviewed reason", func(r *pb.ReviseProposalRequest, _ *graph.SystemItem) {
			r.Entries[1].Text = proto.String(strings.Replace(r.Entries[1].GetText(), "One owner", "Altered", 1))
		}},
		{"forged evidence", func(r *pb.ReviseProposalRequest, _ *graph.SystemItem) {
			r.Entries[0].Text = proto.String(strings.Replace(reviewedLink, "service.json", "other.json", 1))
		}},
		{"wrong decision", func(r *pb.ReviseProposalRequest, _ *graph.SystemItem) {
			r.Entries[0].Text = proto.String(strings.Replace(reviewedLink, `:"decision"`, `:"fake"`, 1))
		}},
		{"unrelated removal", func(r *pb.ReviseProposalRequest, _ *graph.SystemItem) {
			r.Entries[0].Text = nil
			r.Entries[0].Remove = true
		}},
		{"missing link", func(r *pb.ReviseProposalRequest, _ *graph.SystemItem) { r.Entries = r.Entries[1:] }},
		{"unbound relation", func(r *pb.ReviseProposalRequest, _ *graph.SystemItem) {
			r.Entries[0].Text = proto.String(strings.Replace(reviewedLink, "reuse", "merge", 1))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, r := setup(t)
			owner := mappingFixture(t, s, r, true)
			test.alter(r, owner)
			p, err := s.ReviseProposal(t.Context(), r)
			require.NoError(t, err)
			var paths []string
			for _, e := range r.Entries {
				paths = append(paths, e.Path)
			}
			_, err = s.ReviewSelection(t.Context(), &pb.ReviewSelectionRequest{RequestId: "review", Id: r.Id, Revision: p.Summary.Revision, ManifestDigest: p.Summary.ManifestDigest, Paths: paths})
			require.Contains(t, []connect.Code{connect.CodePermissionDenied, connect.CodeFailedPrecondition}, connect.CodeOf(err))
			unchanged, err := s.world.LoadWorld(t.Context(), &atlas.LoadWorldRequest{WorldId: r.WorldId, Kind: "connection"})
			require.NoError(t, err)
			require.Equal(t, uint32(2), unchanged.World.Revision)
			require.Contains(t, unchanged.Documents[0].Json, "proposed")
		})
	}
}

func TestDirectAcceptanceRechecksInventoryAfterReview(t *testing.T) {
	s, r := setup(t)
	owner := mappingFixture(t, s, r, true)
	p := freeze(t, s, r)
	owner.Revision = "new"
	req := applyRequest(p, accept)
	_, err := s.ApplySelection(t.Context(), req)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	unchanged, err := s.world.LoadWorld(t.Context(), &atlas.LoadWorldRequest{WorldId: r.WorldId, Kind: "connection"})
	require.NoError(t, err)
	require.Equal(t, uint32(2), unchanged.World.Revision)
	require.Contains(t, unchanged.Documents[0].Json, "proposed")
	owner.Revision = "v1"
	applied, err := s.ApplySelection(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "applied", applied.Summary.State)
	updated, err := s.world.LoadWorld(t.Context(), &atlas.LoadWorldRequest{WorldId: r.WorldId, Kind: "connection"})
	require.NoError(t, err)
	require.Equal(t, reviewedLink, updated.Documents[0].Json)
}

// A review made by an earlier server can carry valid hashes for an invalid
// promotion. Applying it must still check the proposed effect independently.
func TestDirectApplyCannotUseLegacyReviewedBareAcceptance(t *testing.T) {
	s, r := setup(t)
	mappingFixture(t, s, r, false)
	r.Entries = []*pb.EntryInput{item("atlas/connection/link", strings.Replace(reviewedLink, "control", "unknown-owner", 1))}
	p, err := s.ReviseProposal(t.Context(), r)
	require.NoError(t, err)
	p.Selection = &pb.Selection{Paths: []string{"atlas/connection/link"}, Reviewer: "Earlier client", ReviewedAt: stamp()}
	p.Selection.Digest = selectionDigest(p)
	_, err = s.db.ExecContext(t.Context(), "INSERT INTO review_selection(id,revision,selection) VALUES(?,?,?)", p.Summary.Id, p.Summary.Revision, marshal(p.Selection))
	require.NoError(t, err)
	_, err = s.ApplySelection(t.Context(), applyRequest(p, accept))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	current, err := s.world.LoadWorld(t.Context(), &atlas.LoadWorldRequest{WorldId: r.WorldId, Kind: "connection"})
	require.NoError(t, err)
	require.Equal(t, uint32(2), current.World.Revision)
	require.Empty(t, current.Documents)
}

func TestReviewedReplacementRetiresOnlyChosenOwner(t *testing.T) {
	s, r := setup(t)
	first := mappingFixture(t, s, r, true)
	_, err := s.ApplySelection(t.Context(), applyRequest(freeze(t, s, r), accept))
	require.NoError(t, err)
	s.inventory = providerList{items: []*graph.SystemItem{first, {Id: "next", Kind: "scenario", Manifest: "scenarios/next/.vrooli/service.json", Revision: "v2"}}}
	const replacement = `{"id":"replace","type":"assignment","status":"draft","target":"home","targetName":"Classroom","relation":"replace","providers":["control"],"successors":["next"],"versions":{"control":"v1","next":"v2"},"rationale":"Switch owner","worldRevision":3,"author":"Ada","createdAt":"2026-12-31T19:01:00Z"}`
	const adjacent = `{"id":"adjacent","target":"home","system":"other","status":"proposed","relation":"compose"}`
	_, err = s.world.CommitWorld(t.Context(), &atlas.CommitWorldRequest{WorldId: r.WorldId, ExpectedRevision: 3, RequestId: "replace-draft", Message: "Plan successor", Changes: []*atlas.Change{
		{Kind: "decision", Id: "replace", Json: replacement},
		{Kind: "connection", Id: "adjacent", Json: adjacent},
	}})
	require.NoError(t, err)
	r.Id = "successor"
	r.RequestId = "successor-revise"
	r.WorldRevision = 4
	const successor = `{"id":"successor","target":"home","system":"next","relation":"reuse","status":"accepted","revision":"v2","decision":"replace","rationale":"Switch owner","evidence":["scenarios/next/.vrooli/service.json"]}`
	r.Entries = []*pb.EntryInput{
		{Path: "atlas/connection/link", Remove: true},
		item("atlas/connection/successor", successor),
		item("atlas/decision/replace", strings.Replace(replacement, "draft", "accepted", 1)),
	}
	draft, err := s.ReviseProposal(t.Context(), r)
	require.NoError(t, err)
	selection, err := s.ReviewSelection(t.Context(), &pb.ReviewSelectionRequest{Id: r.Id, Revision: 1, RequestId: "review-successor", ManifestDigest: draft.Summary.ManifestDigest, Paths: []string{r.Entries[0].Path, r.Entries[1].Path, r.Entries[2].Path}})
	require.NoError(t, err)
	req := applyRequest(selection, accept)
	req.RequestId = "accept-successor"
	result, err := s.ApplySelection(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "applied", result.Summary.State)
	current, err := s.world.LoadWorld(t.Context(), &atlas.LoadWorldRequest{WorldId: r.WorldId, Kind: "connection", Target: "home"})
	require.NoError(t, err)
	require.Len(t, current.Documents, 2)
	require.Equal(t, adjacent, current.Documents[0].Json)
	require.Equal(t, successor, current.Documents[1].Json)
}
