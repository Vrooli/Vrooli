package channel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"testing"
	"time"

	"vrooli-bridge/internal/companion"
	"vrooli-bridge/internal/interactive"
	"vrooli-bridge/internal/nodeauth"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	interactivev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/interactive"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	"google.golang.org/protobuf/proto"
)

// The node channel and the presence RPCs carry the same typed replies. Run
// through the actual broker and manager using an in-memory node on each side.
func nodeReplies(t *testing.T, deps HeartbeatDeps) (*heartbeatHandler, http.Header) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	now := time.Unix(1700000000, 0)
	deps.Verifier = nodeauth.NewVerifier(
		fakeCredStore{keys: map[string]ed25519.PublicKey{"node-1": pub}},
		nodeauth.WithClock(func() time.Time { return now }),
	)
	return NewHeartbeatHandler(deps), signedHeartbeatReq("node-1", priv, now).Header()
}

func roundTripNodeReply(t *testing.T, frame *channelv1.NodeFrame) *channelv1.NodeFrame {
	t.Helper()
	wire, err := proto.Marshal(frame)
	require.NoError(t, err)
	var received channelv1.NodeFrame
	require.NoError(t, proto.Unmarshal(wire, &received))
	return &received
}

type inspectNode struct{ command *companionv1.CompanionCommand }

func (n *inspectNode) PushCompanionCommand(_ context.Context, _ string, command *companionv1.CompanionCommand) error {
	n.command = command
	return nil
}

func TestCompanionResponseReachesOnlyItsPendingInspection(t *testing.T) {
	ctx := t.Context()
	node := &inspectNode{}
	manager := companion.NewManager(func(id string) bool { return id == "node-1" }, node)
	handler, proof := nodeReplies(t, HeartbeatDeps{CompanionResponses: manager})
	inspect := companion.Request{Node: "node-1", Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT}
	op, err := manager.Do(ctx, inspect)
	require.NoError(t, err)
	require.NotEmpty(t, op.GetOperationId())
	require.Equal(t, op.GetOperationId(), node.command.GetOperationId())
	observed := &companionv1.CompanionResponse{
		OperationId: node.command.GetOperationId(), NodeId: node.command.GetNodeId(),
		State: companionv1.CompanionState_COMPANION_STATE_DEGRADED, ReasonCode: "launch_agent_not_running",
	}
	frame := roundTripNodeReply(t, &channelv1.NodeFrame{Payload: &channelv1.NodeFrame_CompanionResponse{CompanionResponse: observed}})
	req := connect.NewRequest(&presencev1.ReportCompanionResponseRequest{Response: frame.GetCompanionResponse()})
	_, err = handler.ReportCompanionResponse(ctx, req)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	req.Header().Set(nodeauth.HeaderNode, "other-node")
	_, err = handler.ReportCompanionResponse(ctx, req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	for key, values := range proof {
		req.Header()[key] = values
	}
	result, err := handler.ReportCompanionResponse(ctx, req)
	require.NoError(t, err)
	require.True(t, result.Msg.GetAccepted())
	current, err := manager.Do(ctx, inspect)
	require.NoError(t, err)
	require.Equal(t, observed.GetState(), current.GetState())
	require.Equal(t, observed.GetReasonCode(), current.GetReasonCode())
	_, err = handler.ReportCompanionResponse(ctx, req)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

type signalNode func(*channelv1.InteractiveSignal)

func (n signalNode) PushInteractiveSignal(_ context.Context, _ string, signal *channelv1.InteractiveSignal) error {
	n(signal)
	return nil
}

func TestInteractiveSignalCarriesGrantedRoutesAndReturnsOnlyThePendingReply(t *testing.T) {
	ctx := t.Context()
	route := &interactivev1.RouteCandidate{Kind: interactivev1.RouteKind_ROUTE_KIND_DIRECT, Priority: 3}
	grant := &interactivev1.ChannelGrant{ChannelId: "channel-1", NodeId: "node-1", LeaseEpoch: 8, Routes: []*interactivev1.RouteCandidate{route}}
	var handler *heartbeatHandler
	var proof http.Header
	var report *connect.Request[presencev1.ReportInteractiveSignalResponseRequest]
	broker := interactive.NewSignalBroker(signalNode(func(signal *channelv1.InteractiveSignal) {
		require.Len(t, signal.GetRoutes(), 1)
		require.True(t, proto.Equal(route, signal.GetRoutes()[0]))
		require.NotSame(t, route, signal.GetRoutes()[0])
		reply := &channelv1.InteractiveSignalResponse{
			NodeId: signal.GetNodeId(), ChannelId: signal.GetChannelId(), LeaseEpoch: signal.GetLeaseEpoch(),
			RequestId: signal.GetRequestId(), Generation: signal.GetGeneration(), Accepted: true,
			Kind: uint32(interactivev1.SignalKind_SIGNAL_KIND_ANSWER), Payload: []byte("answer"),
		}
		frame := roundTripNodeReply(t, &channelv1.NodeFrame{Payload: &channelv1.NodeFrame_InteractiveSignalResponse{InteractiveSignalResponse: reply}})
		report = connect.NewRequest(&presencev1.ReportInteractiveSignalResponseRequest{Response: frame.GetInteractiveSignalResponse()})
		report.Header().Set(nodeauth.HeaderNode, grant.NodeId)
		_, err := handler.ReportInteractiveSignalResponse(ctx, report)
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		for key, values := range proof {
			report.Header()[key] = values
		}
		result, err := handler.ReportInteractiveSignalResponse(ctx, report)
		require.NoError(t, err)
		require.True(t, result.Msg.GetAccepted())
	}))
	handler, proof = nodeReplies(t, HeartbeatDeps{InteractiveSignals: broker})
	answer, err := broker.Submit(ctx, &interactivev1.SignalRequest{
		Grant: grant, Kind: interactivev1.SignalKind_SIGNAL_KIND_OFFER, Generation: "session-1",
		RequestId: "request-1", Payload: []byte("offer"),
	})
	require.NoError(t, err)
	require.True(t, answer.GetAccepted())
	require.Equal(t, "request-1", answer.GetRequestId())
	require.Equal(t, []byte("answer"), answer.GetPayload())
	_, err = handler.ReportInteractiveSignalResponse(ctx, report)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}
