package channel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strconv"
	"testing"
	"time"

	internalartifacts "vrooli-bridge/internal/artifacts"
	auditmocks "vrooli-bridge/internal/audit/mocks"
	"vrooli-bridge/internal/nodeauth"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/readings"
	"vrooli-bridge/internal/relay"
	"vrooli-bridge/internal/runs"

	"github.com/vrooli/api-core/scheduletest"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
)

type fakeLastSeen struct {
	ids []string
	err error
}

type fakeDeliveryAckRecorder struct{ acks []runs.DeliveryAck }

type fakeArtifactReceiptRecorder struct {
	receipts []internalartifacts.DeliveryReceipt
}

type fakeClosureReceiptRecorder struct {
	receipts []internalartifacts.ClosureNodeReceipt
	err      error
}

func (f *fakeClosureReceiptRecorder) RecordNodeReceipt(_ context.Context, r internalartifacts.ClosureNodeReceipt) error {
	f.receipts = append(f.receipts, r)
	return f.err
}

type fakeRelayResponseSink struct {
	responses []relay.Response
}

func (f *fakeRelayResponseSink) Deliver(_ context.Context, _ string, response relay.Response) error {
	f.responses = append(f.responses, response)
	return nil
}

func (f *fakeDeliveryAckRecorder) RecordDeliveryAck(_ context.Context, ack runs.DeliveryAck) error {
	f.acks = append(f.acks, ack)
	return nil
}

func (f *fakeArtifactReceiptRecorder) RecordDeliveryReceipt(_ context.Context, receipt internalartifacts.DeliveryReceipt) error {
	f.receipts = append(f.receipts, receipt)
	return nil
}

func (f *fakeLastSeen) TouchLastSeen(_ context.Context, id string, _ time.Time) error {
	f.ids = append(f.ids, id)
	return f.err
}

func newHub() *presence.Hub {
	return presence.NewHub(scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)))
}

// [REQ:BRG-P0-003] A heartbeat records the node's health in the hub and
// persists its last-seen; the response carries the compatibility verdict.
func TestReportHeartbeat_StoresHealthAndTouchesLastSeen(t *testing.T) {
	hub := newHub()
	ls := &fakeLastSeen{}
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: hub, LastSeen: ls})

	resp, err := h.ReportHeartbeat(context.Background(), connect.NewRequest(&presencev1.ReportHeartbeatRequest{
		Heartbeat: &sharedv1.Heartbeat{
			NodeId: "n1",
			Health: &sharedv1.HealthSnapshot{ToolchainPresent: true, DiskHeadroomBytes: 5 << 30},
		},
	}))
	require.NoError(t, err)
	require.Equal(t, sharedv1.CompatibilityStatus_COMPATIBILITY_STATUS_OK, resp.Msg.Compatibility)

	snap, ok := hub.Health("n1")
	require.True(t, ok)
	require.True(t, snap.Ready())
	require.Equal(t, int64(5<<30), snap.DiskHeadroomBytes)
	require.Equal(t, []string{"n1"}, ls.ids)
}

func TestReportHeartbeat_MissingNodeIDRejected(t *testing.T) {
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: newHub(), LastSeen: &fakeLastSeen{}})
	_, err := h.ReportHeartbeat(context.Background(), connect.NewRequest(&presencev1.ReportHeartbeatRequest{
		Heartbeat: &sharedv1.Heartbeat{Health: &sharedv1.HealthSnapshot{ToolchainPresent: true}},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// fakeCredStore satisfies nodeauth.CredentialStore for enforcement tests.
type fakeCredStore struct {
	keys    map[string]ed25519.PublicKey
	revoked map[string]bool
}

func (f fakeCredStore) ActivePublicKey(_ context.Context, nodeID string) (ed25519.PublicKey, bool, error) {
	if f.revoked[nodeID] {
		return nil, false, nil
	}
	pub, ok := f.keys[nodeID]
	return pub, ok, nil
}

func signedHeartbeatReq(nodeID string, priv ed25519.PrivateKey, ts time.Time) *connect.Request[presencev1.ReportHeartbeatRequest] {
	req := connect.NewRequest(&presencev1.ReportHeartbeatRequest{
		Heartbeat: &sharedv1.Heartbeat{NodeId: nodeID, Health: &sharedv1.HealthSnapshot{ToolchainPresent: true}},
	})
	req.Header().Set(nodeauth.HeaderNode, nodeID)
	req.Header().Set(nodeauth.HeaderTS, strconv.FormatInt(ts.Unix(), 10))
	req.Header().Set(nodeauth.HeaderSig, base64.StdEncoding.EncodeToString(ed25519.Sign(priv, nodeauth.SigningPayload(nodeID, ts))))
	return req
}

// [REQ:BRG-P0-002] With a verifier wired, a heartbeat carrying a valid signature
// from the node's stored credential is accepted.
func TestReportHeartbeat_EnforcesMutualAuth_Accepts(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Unix(1_700_000_000, 0)
	v := nodeauth.NewVerifier(fakeCredStore{keys: map[string]ed25519.PublicKey{"n1": pub}},
		nodeauth.WithClock(func() time.Time { return now }))
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: newHub(), LastSeen: &fakeLastSeen{}, Verifier: v})

	_, err := h.ReportHeartbeat(context.Background(), signedHeartbeatReq("n1", priv, now))
	require.NoError(t, err)
}

// [REQ:BRG-P0-002] An unsigned heartbeat is rejected when enforcement is on.
func TestReportHeartbeat_EnforcesMutualAuth_RejectsUnsigned(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	v := nodeauth.NewVerifier(fakeCredStore{keys: map[string]ed25519.PublicKey{"n1": pub}})
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: newHub(), LastSeen: &fakeLastSeen{}, Verifier: v})

	_, err := h.ReportHeartbeat(context.Background(), connect.NewRequest(&presencev1.ReportHeartbeatRequest{
		Heartbeat: &sharedv1.Heartbeat{NodeId: "n1", Health: &sharedv1.HealthSnapshot{ToolchainPresent: true}},
	}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

// [REQ:BRG-P0-002] A heartbeat signed by a DIFFERENT node's key (impostor) is
// rejected — the signature does not verify against n1's stored key.
func TestReportHeartbeat_EnforcesMutualAuth_RejectsImpostor(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	_, impostorPriv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Unix(1_700_000_000, 0)
	v := nodeauth.NewVerifier(fakeCredStore{keys: map[string]ed25519.PublicKey{"n1": pub}},
		nodeauth.WithClock(func() time.Time { return now }))
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: newHub(), LastSeen: &fakeLastSeen{}, Verifier: v})

	_, err := h.ReportHeartbeat(context.Background(), signedHeartbeatReq("n1", impostorPriv, now))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

// A failure to persist last-seen must not drop the heartbeat (presence is
// already updated in memory).
func TestReportHeartbeat_LastSeenErrorSwallowed(t *testing.T) {
	hub := newHub()
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: hub, LastSeen: &fakeLastSeen{err: errors.New("db down")}})
	_, err := h.ReportHeartbeat(context.Background(), connect.NewRequest(&presencev1.ReportHeartbeatRequest{
		Heartbeat: &sharedv1.Heartbeat{NodeId: "n1", Health: &sharedv1.HealthSnapshot{ToolchainPresent: true}},
	}))
	require.NoError(t, err)
	_, ok := hub.Health("n1")
	require.True(t, ok, "health stored despite last-seen failure")
}

func TestReportDeliveryAckAcceptsFrameSentToSameNode(t *testing.T) {
	hub := newHub()
	conn := hub.Connect("n1")
	defer conn.Close()
	delivered := hub.PushFrame("n1", "frame-1", []byte("payload"))
	require.Equal(t, 1, delivered)

	recorder := &fakeDeliveryAckRecorder{}
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: hub, DeliveryAckRecorder: recorder})
	req := connect.NewRequest(&presencev1.ReportDeliveryAckRequest{Ack: &sharedv1.DeliveryAck{
		FrameId: "frame-1", RunId: "run-1", ReceivedAt: timestamppb.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)),
	}})
	req.Header().Set(nodeauth.HeaderNode, "n1")
	resp, err := h.ReportDeliveryAck(context.Background(), req)
	require.NoError(t, err)
	require.True(t, resp.Msg.Accepted)
	require.Equal(t, "n1", hub.DeliveryAcks()[0].NodeID)
	require.Equal(t, "frame-1", recorder.acks[0].FrameID)
}

func TestReportDeliveryAckRejectsCrossNodeForge(t *testing.T) {
	hub := newHub()
	conn := hub.Connect("n1")
	defer conn.Close()
	require.Equal(t, 1, hub.PushFrame("n1", "frame-1", []byte("payload")))

	auditSink := &auditmocks.FakeSink{}
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: hub, Audit: auditSink})
	req := connect.NewRequest(&presencev1.ReportDeliveryAckRequest{Ack: &sharedv1.DeliveryAck{FrameId: "frame-1"}})
	req.Header().Set(nodeauth.HeaderNode, "n2")
	_, err := h.ReportDeliveryAck(context.Background(), req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.Empty(t, hub.DeliveryAcks())
	require.Len(t, auditSink.Appended(), 1)
}

func TestReportArtifactReceiptBindsToAuthenticatedNode(t *testing.T) {
	recorder := &fakeArtifactReceiptRecorder{}
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: newHub(), ArtifactReceipts: recorder})
	req := connect.NewRequest(&presencev1.ReportArtifactReceiptRequest{Receipt: &sharedv1.ArtifactReceipt{
		DistributionId: "dist-1", NodeId: "n1", ItemId: "item-1", DestinationPath: "/opt/app/setup.exe",
		Accepted: true, Sha256: "abc123", SizeBytes: 42,
	}})
	req.Header().Set(nodeauth.HeaderNode, "n1")
	resp, err := h.ReportArtifactReceipt(context.Background(), req)
	require.NoError(t, err)
	require.True(t, resp.Msg.Accepted)
	require.Len(t, recorder.receipts, 1)
	require.Equal(t, "dist-1", recorder.receipts[0].DistributionID)
	require.Equal(t, "n1", recorder.receipts[0].NodeID)
	require.True(t, recorder.receipts[0].Accepted)
}

func TestReportClosureShipmentReceiptBindsTargetAndPersistsTypedReceipt(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	now := time.Unix(1_700_000_000, 0)
	recorder := &fakeClosureReceiptRecorder{}
	var validated internalartifacts.ClosureNodeReceipt
	h := NewHeartbeatHandler(HeartbeatDeps{
		Hub: newHub(), ClosureShipmentReceipts: recorder,
		Verifier: nodeauth.NewVerifier(fakeCredStore{keys: map[string]ed25519.PublicKey{"node-1": pub}}, nodeauth.WithClock(func() time.Time { return now })),
		ClosureShipmentReceiptTargetValidator: func(_ context.Context, receipt internalartifacts.ClosureNodeReceipt) error {
			validated = receipt
			return nil
		},
	})
	receipt := &channelv1.ClosureShipmentReceipt{
		ShipmentId: "ship-1", IdempotencyKey: "key-1", TargetId: "node-1", SourceRef: "source", Destination: "app",
		ClosureDigest: "sha256:graph", InventoryDigest: "sha256:files", ActualInventoryDigest: "sha256:files",
		PriorRevision: "r0", NewRevision: "r1", ActiveRevision: "r1", StageRef: "stage",
		MachineId: "machine-1", NodeId: "node-1", EnrollmentGeneration: 7, DeploymentId: "deployment-1", DesiredRevision: 1,
		State: channelv1.ClosureShipmentReceiptState_CLOSURE_SHIPMENT_RECEIPT_STATE_ACTIVATED, Result: "activated",
		ActualFiles: []*channelv1.ClosureFile{{Path: "app/main", Sha256: "hash", Mode: 0o644, SizeBytes: 7}},
	}
	req := connect.NewRequest(&presencev1.ReportClosureShipmentReceiptRequest{Receipt: receipt})
	req.Header().Set(nodeauth.HeaderNode, "node-1")
	req.Header().Set(nodeauth.HeaderTS, strconv.FormatInt(now.Unix(), 10))
	req.Header().Set(nodeauth.HeaderSig, base64.StdEncoding.EncodeToString(ed25519.Sign(priv, nodeauth.SigningPayload("node-1", now))))
	resp, err := h.ReportClosureShipmentReceipt(context.Background(), req)
	require.NoError(t, err)
	require.True(t, resp.Msg.GetAccepted())
	require.Equal(t, uint64(7), validated.EnrollmentGeneration)
	require.Equal(t, "machine-1", validated.MachineID)
	require.Len(t, recorder.receipts, 1)
	require.Equal(t, "node-1", recorder.receipts[0].TargetID)
	require.Equal(t, internalartifacts.ShipmentActivated, recorder.receipts[0].State)
	require.Len(t, recorder.receipts[0].ActualFiles, 1)
}

func TestReportClosureShipmentReceiptRefusesStaleCurrentTarget(t *testing.T) {
	recorder := &fakeClosureReceiptRecorder{}
	h := NewHeartbeatHandler(HeartbeatDeps{
		Hub: newHub(), ClosureShipmentReceipts: recorder,
		ClosureShipmentReceiptTargetValidator: func(context.Context, internalartifacts.ClosureNodeReceipt) error {
			return errors.New("current enrollment generation changed")
		},
	})
	receipt := &channelv1.ClosureShipmentReceipt{ShipmentId: "ship-1", IdempotencyKey: "key", TargetId: "node-1", SourceRef: "source", Destination: "app", MachineId: "machine-1", NodeId: "node-1", EnrollmentGeneration: 7, State: channelv1.ClosureShipmentReceiptState_CLOSURE_SHIPMENT_RECEIPT_STATE_STAGED}
	req := connect.NewRequest(&presencev1.ReportClosureShipmentReceiptRequest{Receipt: receipt})
	req.Header().Set(nodeauth.HeaderNode, "node-1")
	_, err := h.ReportClosureShipmentReceipt(context.Background(), req)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Empty(t, recorder.receipts)
}

func TestReportClosureShipmentReceiptFailsClosedWithoutTargetValidator(t *testing.T) {
	recorder := &fakeClosureReceiptRecorder{}
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: newHub(), ClosureShipmentReceipts: recorder})
	req := connect.NewRequest(&presencev1.ReportClosureShipmentReceiptRequest{Receipt: &channelv1.ClosureShipmentReceipt{
		ShipmentId: "ship-1", IdempotencyKey: "key", TargetId: "node-1", SourceRef: "source", Destination: "app",
	}})
	req.Header().Set(nodeauth.HeaderNode, "node-1")
	_, err := h.ReportClosureShipmentReceipt(context.Background(), req)
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	require.Empty(t, recorder.receipts)
}

func TestReportClosureShipmentReceiptRejectsTargetMismatch(t *testing.T) {
	recorder := &fakeClosureReceiptRecorder{}
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: newHub(), ClosureShipmentReceipts: recorder})
	req := connect.NewRequest(&presencev1.ReportClosureShipmentReceiptRequest{Receipt: &channelv1.ClosureShipmentReceipt{ShipmentId: "ship-1", IdempotencyKey: "key", TargetId: "node-other", SourceRef: "src", Destination: "dest"}})
	req.Header().Set(nodeauth.HeaderNode, "node-1")
	_, err := h.ReportClosureShipmentReceipt(context.Background(), req)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	require.Empty(t, recorder.receipts)
}

// [REQ:BRG-P1-004] A relay response signed before revocation is still refused
// after the node credential is revoked. A delayed frame therefore cannot
// replace an existing result in the relay broker.
func TestReportRelayResponse_RevokedNodeCannotDeliverDelayedResult(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	now := time.Unix(1_700_000_000, 0)
	store := &fakeCredStore{keys: map[string]ed25519.PublicKey{"n1": pub}}
	verifier := nodeauth.NewVerifier(store, nodeauth.WithClock(func() time.Time { return now }))
	sink := &fakeRelayResponseSink{}
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: newHub(), Verifier: verifier, RelayResponses: sink})

	// The signature is valid when created, but the frame is delayed until after
	// the durable credential is revoked.
	req := connect.NewRequest(&presencev1.ReportRelayResponseRequest{Response: &sharedv1.RelayResponse{
		CorrelationId: "relay-1",
		Kind:          sharedv1.RelayResponseKind_RELAY_RESPONSE_KIND_COMPLETED,
	}})
	req.Header().Set(nodeauth.HeaderNode, "n1")
	req.Header().Set(nodeauth.HeaderTS, strconv.FormatInt(now.Unix(), 10))
	req.Header().Set(nodeauth.HeaderSig, base64.StdEncoding.EncodeToString(ed25519.Sign(priv, nodeauth.SigningPayload("n1", now))))
	store.revoked = map[string]bool{"n1": true}

	_, err = h.ReportRelayResponse(context.Background(), req)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	require.Empty(t, sink.responses, "revocation must prevent a delayed result from reaching the broker")
}

func TestReportHeartbeat_KeepsTheReadingAndAsksForThePace(t *testing.T) {
	store := readings.NewStore(nil)
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: newHub(), Readings: store})
	now := time.Now()
	beat := func() int32 {
		resp, err := h.ReportHeartbeat(context.Background(), connect.NewRequest(&presencev1.ReportHeartbeatRequest{Heartbeat: &sharedv1.Heartbeat{
			NodeId: "n1", SentAt: timestamppb.New(now), Reading: &sharedv1.BasicReading{TakenAt: timestamppb.New(now)},
		}}))
		require.NoError(t, err)
		return resp.Msg.GetNextReadingSeconds()
	}
	require.EqualValues(t, 60, beat())
	require.True(t, store.Read("n1", true).Current)
	store.Look(nil)
	require.EqualValues(t, 10, beat())
}
