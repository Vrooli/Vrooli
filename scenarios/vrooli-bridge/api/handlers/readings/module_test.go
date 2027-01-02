package readings

import (
	"context"
	"testing"
	"time"

	"vrooli-bridge/internal/auth"
	internalreadings "vrooli-bridge/internal/readings"
	"vrooli-bridge/internal/registry"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	readingsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/readings"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type fleet []registry.Node

func (f fleet) List(context.Context) ([]registry.Node, error) { return f, nil }

func TestListReadingsAnswersTheOwnerForJoinedMachines(t *testing.T) {
	store := internalreadings.NewStore(nil)
	now := time.Now()
	for _, id := range []string{"a", "gone"} {
		store.Record(id, &sharedv1.BasicReading{TakenAt: timestamppb.New(now)}, now)
	}
	h := &handler{store: store, nodes: fleet{{ID: "a"}, {ID: "quiet"}, {ID: "gone", RevokedAt: now}}}

	_, err := h.ListReadings(context.Background(), connect.NewRequest(&readingsv1.ListReadingsRequest{}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

	owner := auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"})
	resp, err := h.ListReadings(owner, connect.NewRequest(&readingsv1.ListReadingsRequest{Looking: true}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.Nodes, 2)
	require.True(t, resp.Msg.Nodes[0].Current)
	require.Len(t, resp.Msg.Nodes[0].Readings, 1)
	require.False(t, resp.Msg.Nodes[1].Current)
	require.Nil(t, resp.Msg.Nodes[1].LastSeenAt)
	require.Equal(t, internalreadings.LookingPace, store.NextPace("a"))

	resp, err = h.ListReadings(owner, connect.NewRequest(&readingsv1.ListReadingsRequest{NodeIds: []string{"quiet"}}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.Nodes, 1)
}
