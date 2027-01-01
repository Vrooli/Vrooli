package atlas

import (
	"testing"

	"github.com/stretchr/testify/require"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
)

func TestBriefEvidenceRefersToTheOriginalRequirements(t *testing.T) {
	s, _ := fixture(t)
	ctx := t.Context()
	id := newWorld(t, s, "handoff")
	plan := edit("brief", "lab", `{"id":"lab","steps":[{"id":"one","checks":["One session"]}]}`)
	event := edit("brief-event", "event", `{"id":"event","brief":"lab","sequence":1,"action":{"type":"claim"}}`)
	_, err := s.CommitWorld(ctx, mutation(id, 1, "issue", event, plan))
	require.NoError(t, err)

	replaced := edit("brief", "lab", `{"id":"lab","steps":[{"id":"one","checks":["Two sessions"]}]}`)
	forged := edit("brief-event", "event", `{"id":"event","brief":"lab","sequence":1,"action":{"type":"accept"}}`)
	for _, change := range []*pb.Change{replaced, forged, remove("brief", "lab")} {
		req := mutation(id, 2, "replace", edit("thought", "also", `{"id":"also"}`), change)
		require.ErrorIs(t, s.ValidateCommit(ctx, req), ErrInvalid)
		_, err = s.CommitWorld(ctx, req)
		require.ErrorIs(t, err, ErrInvalid)
	}
	head := load(t, s, &pb.LoadWorldRequest{WorldId: id})
	require.Equal(t, uint32(2), head.World.Revision)
	require.Equal(t, uint32(2), head.Total)

	// Undo and redo are valid. Reissuing changed work under an old identity is not.
	_, err = s.CommitWorld(ctx, mutation(id, 2, "undo", remove("brief", "lab"), remove("brief-event", "event")))
	require.NoError(t, err)
	_, err = s.CommitWorld(ctx, mutation(id, 3, "swap", replaced, event))
	require.ErrorIs(t, err, ErrInvalid)
	_, err = s.CommitWorld(ctx, mutation(id, 3, "redo", edit("brief", "lab", `{ "steps": [{"checks":["One session"],"id":"one"}],"id":"lab" }`), event))
	require.NoError(t, err)
}

func TestRetiredTicketCannotBeIssuedToAnotherPlan(t *testing.T) {
	s, _ := fixture(t)
	id := newWorld(t, s, "study")
	ctx := t.Context()
	claim := edit("brief-event", "first", `{"id":"first","brief":"a","action":{"type":"claim","ticket":"original"}}`)
	_, err := s.CommitWorld(ctx, mutation(id, 1, "create", edit("brief", "a", `{"id":"a"}`), claim))
	require.NoError(t, err)
	_, err = s.CommitWorld(ctx, mutation(id, 2, "undo", remove("brief-event", "first")))
	require.NoError(t, err)
	_, err = s.CommitWorld(ctx, mutation(id, 3, "issue", edit("brief", "b", `{"id":"b"}`),
		edit("brief-event", "second", `{"id":"second","brief":"b","action":{"type":"claim","ticket":"original"}}`)))
	require.ErrorIs(t, err, ErrInvalid)
	require.ErrorContains(t, err, "fresh ticket")
	_, err = s.CommitWorld(ctx, mutation(id, 3, "redo", claim))
	require.NoError(t, err)
}
