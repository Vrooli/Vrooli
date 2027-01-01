package atlas

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	"google.golang.org/protobuf/proto"
)

func TestDirectCommitCannotApproveProvider(t *testing.T) {
	s, _ := fixture(t)
	ctx := t.Context()
	id := newWorld(t, s, "classroom")
	_, err := s.CommitWorld(ctx, mutation(id, 1, "plan",
		edit("tile", "home", `{"id":"home","name":"Classroom","kind":"sector","parent":""}`)))
	require.NoError(t, err)

	// A caller can copy review metadata and even the request ID convention.
	// Neither is evidence that a reviewer selected this mapping.
	key := "atlas-review-" + strings.Repeat("a", 64)
	for _, forged := range []*pb.Change{
		edit("connection", "link", `{"id":"link","system":"unknown-owner","target":"home","relation":"reuse","status":"accepted"}`),
		edit("connection", "link", `{"id":"link","system":"agent-manager","target":"home","relation":"compose","st\u0061tus":"\u0061ccepted","decision":"claim","reviewed":true}`),
		edit("decision", "claim", `{"id":"claim","type":"assignment","target":"home","providers":["unknown-owner"],"status":"accepted"}`),
	} {
		r := mutation(id, 2, key, edit("thought", "other", `{"id":"other","body":"must roll back"}`), forged)
		r.Message = "Undo · Accept selected changes"
		require.ErrorIs(t, s.ValidateCommit(ctx, r), ErrInvalid)
		_, err = s.CommitWorld(ctx, r)
		require.ErrorIs(t, err, ErrInvalid)
		require.ErrorContains(t, err, "reviewed selection")
		receipt, err := s.LookupCommit(ctx, r)
		require.NoError(t, err)
		require.Nil(t, receipt)
		head := load(t, s, &pb.LoadWorldRequest{WorldId: id})
		require.Equal(t, uint32(2), head.World.Revision)
		require.Equal(t, uint32(1), head.Total)
	}

	// A draft, a hypothesis, a different decision type and their inverses
	// remain ordinary authored edits.
	draft := edit("decision", "draft", `{"id":"draft","type":"assignment","status":"draft","target":"home"}`)
	proposal := edit("connection", "link", `{"id":"link","system":"unknown-owner","target":"home","relation":"reuse","status":"proposed"}`)
	note := edit("decision", "note", `{"id":"note","type":"research","status":"accepted"}`)
	_, err = s.CommitWorld(ctx, mutation(id, 2, "save", draft, proposal, note))
	require.NoError(t, err)
	_, err = s.CommitWorld(ctx, mutation(id, 3, "undo", remove("decision", "draft"), remove("connection", "link"), remove("decision", "note")))
	require.NoError(t, err)
	_, err = s.CommitWorld(ctx, mutation(id, 4, "redo", draft, proposal, note))
	require.NoError(t, err)
}

func TestReviewedProviderPreservesHistoryAndRequiresReviewForRetirement(t *testing.T) {
	s, db := fixture(t)
	ctx := t.Context()
	id := newWorld(t, s, "plan")
	draft := edit("decision", "assign", `{"id":"assign","type":"assignment","status":"draft","target":"home","providers":["agent-manager"]}`)
	proposal := edit("connection", "owner", `{"id":"owner","system":"agent-manager","target":"home","relation":"reuse","status":"proposed","decision":"assign"}`)
	_, err := s.CommitWorld(ctx, mutation(id, 1, "draft", draft, proposal,
		edit("tile", "home", `{"id":"home","kind":"sector","name":"Classroom","parent":""}`)))
	require.NoError(t, err)
	mapping := edit("connection", "owner", strings.Replace(proposal.Json, "proposed", "accepted", 1))
	assignment := edit("decision", "assign", strings.Replace(draft.Json, "draft", "accepted", 1))
	review := mutation(id, 2, "approval", mapping, assignment)
	require.NoError(t, s.ValidateReviewedCommit(ctx, review))
	require.Equal(t, uint32(2), load(t, s, &pb.LoadWorldRequest{WorldId: id}).World.Revision)
	_, err = s.CommitWorld(ctx, review)
	require.ErrorIs(t, err, ErrInvalid, "review preflight never authorizes the next ordinary write")
	ack, err := s.CommitReviewed(ctx, review)
	require.NoError(t, err)
	require.Equal(t, uint32(3), ack.World.Revision)
	s = NewService(db)
	again, err := s.CommitReviewed(ctx, review)
	require.NoError(t, err)
	require.True(t, again.Replayed)
	require.True(t, proto.Equal(again.Commit, ack.Commit))
	_, err = s.CommitReviewed(ctx, mutation(id, 2, "stale", mapping))
	require.ErrorIs(t, err, ErrConflict)

	fork, err := s.CreateWorld(ctx, &pb.CreateWorldRequest{RequestId: "branch", Name: "An alternative", SourceWorldId: id, SourceRevision: 3})
	require.NoError(t, err)
	for world, revision := range map[string]uint32{id: 3, fork.World.Id: 1} {
		for _, bad := range []*pb.Change{
			proposal, draft, remove("connection", "owner"), remove("decision", "assign"),
			edit("connection", "owner", strings.Replace(mapping.Json, "agent-manager", "unknown-owner", 1)),
			edit("decision", "assign", `{"id":"assign","type":"comparison"}`),
		} {
			_, err = s.CommitWorld(ctx, mutation(world, revision, "undo", bad))
			require.ErrorIs(t, err, ErrInvalid)
		}
		saved := load(t, s, &pb.LoadWorldRequest{WorldId: world, Kind: "connection"})
		require.Equal(t, revision, saved.World.Revision)
		require.Equal(t, mapping.Json, saved.Documents[0].Json)
	}

	_, err = s.CommitReviewed(ctx, mutation(id, 3, "retire", remove("connection", "owner")))
	require.NoError(t, err)
	_, err = s.CommitWorld(ctx, mutation(id, 4, "undo-retirement", mapping))
	require.ErrorIs(t, err, ErrInvalid, "a historical acceptance cannot be copied back into a newer revision")
	require.Zero(t, load(t, s, &pb.LoadWorldRequest{WorldId: id, Kind: "connection"}).Total)
	require.Equal(t, mapping.Json, load(t, s, &pb.LoadWorldRequest{WorldId: id, Revision: 3, Kind: "connection"}).Documents[0].Json)
	require.Equal(t, proposal.Json, load(t, s, &pb.LoadWorldRequest{WorldId: id, Revision: 2, Kind: "connection"}).Documents[0].Json)
	require.Equal(t, mapping.Json, load(t, s, &pb.LoadWorldRequest{WorldId: fork.World.Id, Kind: "connection"}).Documents[0].Json)
}
