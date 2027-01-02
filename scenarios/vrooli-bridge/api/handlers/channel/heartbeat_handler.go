package channel

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	internalartifacts "vrooli-bridge/internal/artifacts"
	"vrooli-bridge/internal/audit"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/nodeauth"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/registry"
	"vrooli-bridge/internal/relay"
	"vrooli-bridge/internal/runs"
	"vrooli-bridge/internal/session"

	"connectrpc.com/connect"

	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	sessionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/session"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
)

// LastSeenRecorder is the narrow registry seam the heartbeat handler uses to
// persist a node's last-seen timestamp (so "last seen 2h ago" survives a
// control-plane restart). The registry sqlite repository satisfies it; tests
// substitute a fake. A heartbeat from an unknown node is a no-op there.
type LastSeenRecorder interface {
	TouchLastSeen(ctx context.Context, nodeID string, t time.Time) error
}

type CapabilityInventoryRecorder interface {
	UpdateCapabilityInventory(context.Context, string, []registry.CapabilityObservation, time.Time) error
}

// HeartbeatDeps wires the seams the PresenceService handler needs.
type HeartbeatDeps struct {
	Hub                 *presence.Hub
	LastSeen            LastSeenRecorder
	CapabilityInventory CapabilityInventoryRecorder
	DeliveryAckRecorder interface {
		RecordDeliveryAck(context.Context, runs.DeliveryAck) error
	}
	Audit audit.Sink
	// Readings keeps the four basics a heartbeat carries and says how soon the
	// next one is wanted.
	Readings interface {
		Record(string, *sharedv1.BasicReading, time.Time)
		NextPace(string) time.Duration
	}
	// Verifier, when set, enforces mutual auth: every heartbeat must carry a
	// valid X-Bridge-* signature from the node, verified against its stored
	// credential. Nil disables enforcement (pre-pairing / Phase-1 stub).
	Verifier         *nodeauth.Verifier
	presenceVerifier *nodeauth.Verifier
	Logger           *log.Logger
	SessionManager   *session.Manager
	SessionAuth      auth.Validator
	SessionRegistry  registry.Service
	// SessionPush is the signed, node-facing session transport. It is kept as
	// a callback so the channel handler does not own presence or signing state.
	SessionPush    func(context.Context, string, string, *sessionv1.Frame) error
	RelayResponses interface {
		Deliver(context.Context, string, relay.Response) error
	}
	CredentialReceipts interface {
		RecordCredentialReceipt(context.Context, string, string, int64, bool, string) error
	}
	ArtifactReceipts interface {
		RecordDeliveryReceipt(context.Context, internalartifacts.DeliveryReceipt) error
	}
	ClosureShipmentReceipts interface {
		RecordNodeReceipt(context.Context, internalartifacts.ClosureNodeReceipt) error
	}
	ClosureShipmentReceiptTargetValidator func(context.Context, internalartifacts.ClosureNodeReceipt) error
	CompanionArtifactReceipts             interface {
		DeliverArtifactReceipt(context.Context, string, string, bool, string) bool
	}
	ScenarioResponses interface {
		Deliver(string, []byte, string, bool, bool, string) error
	}
	InteractiveSignals interface {
		Deliver(*channelv1.InteractiveSignalResponse) bool
	}
	CompanionResponses CompanionSink
}

// CompanionSink takes a node's lifecycle receipts and hands it the program a
// pending command named.
type CompanionSink interface {
	Deliver(*companionv1.CompanionResponse) bool
	ReadBinary(node, operation string, offset int64) ([]byte, error)
}

// HeartbeatOption adds a production side effect without forcing focused
// channel tests to construct the complete runs and audit stack.
type HeartbeatOption func(*HeartbeatDeps)

// WithPresenceVerifier scopes controller credentials to dial-out and heartbeats.
// Delivery receipts, work and interactive sessions retain the worker verifier.
func WithPresenceVerifier(v *nodeauth.Verifier) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.presenceVerifier = v }
}

func (d HeartbeatDeps) presenceAuth() *nodeauth.Verifier {
	if d.presenceVerifier != nil {
		return d.presenceVerifier
	}
	return d.Verifier
}

func WithReadings(readings interface {
	Record(string, *sharedv1.BasicReading, time.Time)
	NextPace(string) time.Duration
},
) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.Readings = readings }
}

func WithDeliveryAckRecorder(recorder interface {
	RecordDeliveryAck(context.Context, runs.DeliveryAck) error
},
) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.DeliveryAckRecorder = recorder }
}

func WithAuditSink(sink audit.Sink) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.Audit = sink }
}

func WithSessionPush(push func(context.Context, string, string, *sessionv1.Frame) error) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.SessionPush = push }
}

func WithRelayResponseSink(sink interface {
	Deliver(context.Context, string, relay.Response) error
},
) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.RelayResponses = sink }
}

func WithCredentialReceiptRecorder(recorder interface {
	RecordCredentialReceipt(context.Context, string, string, int64, bool, string) error
},
) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.CredentialReceipts = recorder }
}

func WithArtifactReceiptRecorder(recorder interface {
	RecordDeliveryReceipt(context.Context, internalartifacts.DeliveryReceipt) error
},
) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.ArtifactReceipts = recorder }
}

func WithClosureShipmentReceiptRecorder(recorder interface {
	RecordNodeReceipt(context.Context, internalartifacts.ClosureNodeReceipt) error
}) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.ClosureShipmentReceipts = recorder }
}

func WithClosureShipmentReceiptTargetValidator(validate func(context.Context, internalartifacts.ClosureNodeReceipt) error) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.ClosureShipmentReceiptTargetValidator = validate }
}

func WithCompanionArtifactReceiptSink(sink interface {
	DeliverArtifactReceipt(context.Context, string, string, bool, string) bool
}) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.CompanionArtifactReceipts = sink }
}

func WithScenarioResponseSink(sink interface {
	Deliver(string, []byte, string, bool, bool, string) error
},
) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.ScenarioResponses = sink }
}

func WithInteractiveSignalSink(sink interface {
	Deliver(*channelv1.InteractiveSignalResponse) bool
}) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.InteractiveSignals = sink }
}

func WithCompanionResponseSink(sink CompanionSink) HeartbeatOption {
	return func(d *HeartbeatDeps) { d.CompanionResponses = sink }
}

type heartbeatHandler struct {
	deps HeartbeatDeps
}

// NewHeartbeatHandler constructs the PresenceService Connect handler.
func NewHeartbeatHandler(d HeartbeatDeps) *heartbeatHandler {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	return &heartbeatHandler{deps: d}
}

// ReportHeartbeat records the node's liveness + self-reported readiness in the
// presence hub and persists its last-seen timestamp. It returns the
// compatibility verdict (OK in Phase 1; the handshake negotiation in Phase 2
// flips it to NEEDS_UPDATE for a stale agent).
func (h *heartbeatHandler) ReportHeartbeat(ctx context.Context, req *connect.Request[presencev1.ReportHeartbeatRequest]) (*connect.Response[presencev1.ReportHeartbeatResponse], error) {
	hb := req.Msg.GetHeartbeat()
	nodeID := hb.GetNodeId()
	if nodeID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errMissingNodeID)
	}

	// Mutual auth: verify the node's signature over (node_id, timestamp) against
	// its stored credential. A failure (missing/forged/stale proof, unknown or
	// revoked node) is Unauthenticated, so a revoked node's heartbeats stop
	// being accepted immediately.
	if verifier := h.deps.presenceAuth(); verifier != nil {
		proof, err := nodeauth.ParseHeaders(
			req.Header().Get(nodeauth.HeaderNode),
			req.Header().Get(nodeauth.HeaderTS),
			req.Header().Get(nodeauth.HeaderSig),
		)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
		if proof.NodeID != nodeID {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("auth node id does not match heartbeat node id"))
		}
		if err := verifier.VerifyProof(ctx, proof); err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
	}

	snap := protoHealthToDomain(hb.GetHealth())
	h.deps.Hub.Heartbeat(nodeID, snap)
	if h.deps.CapabilityInventory != nil {
		inventory := make([]registry.CapabilityObservation, 0, len(snap.Capabilities))
		for _, item := range snap.Capabilities {
			inventory = append(inventory, registry.CapabilityObservation{Capability: item.Capability, ID: item.ID, Label: item.Label, State: item.State, Path: item.Path, Version: item.Version, ProbedAt: item.ProbedAt, Detail: item.Detail})
		}
		if err := h.deps.CapabilityInventory.UpdateCapabilityInventory(ctx, nodeID, inventory, snap.ReportedAt); err != nil {
			h.deps.Logger.Printf("heartbeat capability inventory for %q: %v", nodeID, err)
		}
	}

	if h.deps.LastSeen != nil {
		seenAt := snap.ReportedAt
		if seenAt.IsZero() {
			seenAt = time.Now()
		}
		if err := h.deps.LastSeen.TouchLastSeen(ctx, nodeID, seenAt); err != nil {
			// Persisting last-seen is best-effort; a failure must not drop the
			// heartbeat (presence is already updated in memory).
			h.deps.Logger.Printf("channel.ReportHeartbeat: touch last_seen for %q: %v", nodeID, err)
		}
	}

	resp := &presencev1.ReportHeartbeatResponse{Compatibility: compatToProto(h.deps.Hub.Compatibility(nodeID))}
	if h.deps.Readings != nil {
		h.deps.Readings.Record(nodeID, hb.GetReading(), hb.GetSentAt().AsTime())
		resp.NextReadingSeconds = int32(h.deps.Readings.NextPace(nodeID) / time.Second)
	}
	return connect.NewResponse(resp), nil
}

// ReportDeliveryAck records a node receipt after authenticating the node and
// checking that the frame was actually enqueued for that same node. The ack
// happens before the agent starts the represented operation, so it is a
// transport fact rather than a proxy for job completion.
func (h *heartbeatHandler) ReportDeliveryAck(ctx context.Context, req *connect.Request[presencev1.ReportDeliveryAckRequest]) (*connect.Response[presencev1.ReportDeliveryAckResponse], error) {
	ack := req.Msg.GetAck()
	if ack == nil || ack.GetFrameId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("delivery acknowledgement requires frame_id"))
	}
	nodeID := req.Header().Get(nodeauth.HeaderNode)
	if nodeID == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nodeauth.ErrMissingProof)
	}
	if h.deps.Verifier != nil {
		proof, err := nodeauth.ParseHeaders(
			nodeID,
			req.Header().Get(nodeauth.HeaderTS),
			req.Header().Get(nodeauth.HeaderSig),
		)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
		if err := h.deps.Verifier.VerifyProof(ctx, proof); err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
	}
	receivedAt := time.Time{}
	if ts := ack.GetReceivedAt(); ts != nil {
		receivedAt = ts.AsTime()
	}
	deliveryAck := presence.DeliveryAck{
		NodeID: nodeID, FrameID: ack.GetFrameId(), RunID: ack.GetRunId(),
		OpID: ack.GetOpId(), ReceivedAt: receivedAt,
	}
	if err := h.deps.Hub.RecordDeliveryAck(deliveryAck); err != nil {
		h.auditRejectedDeliveryAck(ctx, nodeID, ack, err)
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	if h.deps.DeliveryAckRecorder != nil {
		if err := h.deps.DeliveryAckRecorder.RecordDeliveryAck(ctx, runs.DeliveryAck{
			NodeID: deliveryAck.NodeID, FrameID: deliveryAck.FrameID, RunID: deliveryAck.RunID,
			OpID: deliveryAck.OpID, ReceivedAt: deliveryAck.ReceivedAt,
		}); err != nil {
			h.deps.Logger.Printf("channel.ReportDeliveryAck: persist %q: %v", deliveryAck.FrameID, err)
			return nil, connect.NewError(connect.CodeUnavailable, err)
		}
	}
	return connect.NewResponse(&presencev1.ReportDeliveryAckResponse{Accepted: true}), nil
}

// ReportRelayResponse accepts only a response authenticated by the node that
// owns the correlation. The broker then performs the second binding check
// (correlation -> node) before waking the waiting relay call.
func (h *heartbeatHandler) ReportRelayResponse(ctx context.Context, req *connect.Request[presencev1.ReportRelayResponseRequest]) (*connect.Response[presencev1.ReportRelayResponseResponse], error) {
	response := req.Msg.GetResponse()
	if response == nil || response.GetCorrelationId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("relay response requires correlation_id"))
	}
	nodeID := req.Header().Get(nodeauth.HeaderNode)
	if nodeID == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nodeauth.ErrMissingProof)
	}
	if h.deps.Verifier != nil {
		proof, err := nodeauth.ParseHeaders(nodeID, req.Header().Get(nodeauth.HeaderTS), req.Header().Get(nodeauth.HeaderSig))
		if err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
		if err := h.deps.Verifier.VerifyProof(ctx, proof); err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
	}
	kind := relayResponseKind(response.GetKind())
	if kind == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("relay response kind is required"))
	}
	if h.deps.RelayResponses == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("relay response transport unavailable"))
	}
	if err := h.deps.RelayResponses.Deliver(ctx, nodeID, relay.Response{
		CorrelationID: response.GetCorrelationId(),
		Kind:          kind,
		Sequence:      response.GetSequence(),
		Data:          append([]byte(nil), response.GetData()...),
		Reason:        response.GetReason(),
		ExitCode:      response.GetExitCode(),
		TotalBytes:    response.GetTotalBytes(),
	}); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	return connect.NewResponse(&presencev1.ReportRelayResponseResponse{Accepted: true}), nil
}

// ReportCredentialReceipt records only metadata from a node-side credential
// ingest. Authentication is the same node proof used by every other
// node-facing RPC; the receipt deliberately contains no credential value.
func (h *heartbeatHandler) ReportCredentialReceipt(ctx context.Context, req *connect.Request[presencev1.ReportCredentialReceiptRequest]) (*connect.Response[presencev1.ReportCredentialReceiptResponse], error) {
	receipt := req.Msg.GetReceipt()
	if receipt == nil || receipt.GetGrantId() == "" || receipt.GetNodeId() == "" || receipt.GetLogicalId() == "" || receipt.GetField() == "" || receipt.GetGeneration() <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("credential receipt requires grant, node, address, and positive generation"))
	}
	nodeID := req.Header().Get(nodeauth.HeaderNode)
	if nodeID == "" || nodeID != receipt.GetNodeId() {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("credential receipt node proof mismatch"))
	}
	if h.deps.Verifier != nil {
		proof, err := nodeauth.ParseHeaders(nodeID, req.Header().Get(nodeauth.HeaderTS), req.Header().Get(nodeauth.HeaderSig))
		if err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
		if err := h.deps.Verifier.VerifyProof(ctx, proof); err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
	}
	if h.deps.CredentialReceipts == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("credential receipt recorder unavailable"))
	}
	var recordErr error
	if receipt.GetOperation() == "purge" {
		recorder, ok := h.deps.CredentialReceipts.(interface {
			RecordPurgeReceipt(context.Context, string, string, int64, bool, string) error
		})
		if !ok {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("credential purge receipt recorder unavailable"))
		}
		recordErr = recorder.RecordPurgeReceipt(ctx, receipt.GetGrantId(), nodeID, receipt.GetGeneration(), receipt.GetAccepted(), receipt.GetReason())
	} else {
		recordErr = h.deps.CredentialReceipts.RecordCredentialReceipt(ctx, receipt.GetGrantId(), nodeID, receipt.GetGeneration(), receipt.GetAccepted(), receipt.GetReason())
	}
	if recordErr != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, recordErr)
	}
	return connect.NewResponse(&presencev1.ReportCredentialReceiptResponse{Accepted: true}), nil
}

// ReportArtifactReceipt records the authenticated target-node result after an
// agent has pulled and atomically placed a directed artifact. Only placement
// metadata crosses this RPC; artifact bytes remain on the target and hub.
func (h *heartbeatHandler) ReportArtifactReceipt(ctx context.Context, req *connect.Request[presencev1.ReportArtifactReceiptRequest]) (*connect.Response[presencev1.ReportArtifactReceiptResponse], error) {
	receipt := req.Msg.GetReceipt()
	if receipt == nil || receipt.GetDistributionId() == "" || receipt.GetNodeId() == "" || receipt.GetItemId() == "" || receipt.GetDestinationPath() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("artifact receipt requires distribution, node, item, and destination path"))
	}
	nodeID := req.Header().Get(nodeauth.HeaderNode)
	if nodeID == "" || nodeID != receipt.GetNodeId() {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("artifact receipt node proof mismatch"))
	}
	if h.deps.Verifier != nil {
		proof, err := nodeauth.ParseHeaders(nodeID, req.Header().Get(nodeauth.HeaderTS), req.Header().Get(nodeauth.HeaderSig))
		if err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
		if err := h.deps.Verifier.VerifyProof(ctx, proof); err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
	}
	if h.deps.ArtifactReceipts == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("artifact receipt recorder unavailable"))
	}
	err := h.deps.ArtifactReceipts.RecordDeliveryReceipt(ctx, internalartifacts.DeliveryReceipt{
		DistributionID: receipt.GetDistributionId(), NodeID: nodeID, ItemID: receipt.GetItemId(),
		DestinationPath: receipt.GetDestinationPath(), Accepted: receipt.GetAccepted(), Reason: receipt.GetReason(),
		SHA256: receipt.GetSha256(), SizeBytes: receipt.GetSizeBytes(),
	})
	if err != nil {
		var invalid internalartifacts.ErrInvalidDistribution
		if errors.As(err, &invalid) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		var notFound internalartifacts.ErrDistributionNotFound
		if errors.As(err, &notFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	if h.deps.CompanionArtifactReceipts != nil {
		h.deps.CompanionArtifactReceipts.DeliverArtifactReceipt(ctx, receipt.GetDistributionId(), nodeID, receipt.GetAccepted(), receipt.GetReason())
	}
	return connect.NewResponse(&presencev1.ReportArtifactReceiptResponse{Accepted: true}), nil
}

// ReportScenarioResponse accepts one bounded response from the node-side
// scenario proxy and binds delivery to the authenticated node through the
// scenario broker. The request body is opaque to Bridge.
func (h *heartbeatHandler) ReportScenarioResponse(ctx context.Context, req *connect.Request[presencev1.ReportScenarioResponseRequest]) (*connect.Response[presencev1.ReportScenarioResponseResponse], error) {
	response := req.Msg.GetResponse()
	if response == nil || response.GetCorrelationId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("scenario response requires correlation_id"))
	}
	nodeID := req.Header().Get(nodeauth.HeaderNode)
	if nodeID == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nodeauth.ErrMissingProof)
	}
	if h.deps.Verifier != nil {
		proof, err := nodeauth.ParseHeaders(nodeID, req.Header().Get(nodeauth.HeaderTS), req.Header().Get(nodeauth.HeaderSig))
		if err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
		if err := h.deps.Verifier.VerifyProof(ctx, proof); err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
	}
	if h.deps.ScenarioResponses == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("scenario response transport unavailable"))
	}
	if err := h.deps.ScenarioResponses.Deliver(response.GetCorrelationId(), response.GetResponse(), response.GetError(), response.GetTimedOut(), response.GetTruncated(), nodeID); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	return connect.NewResponse(&presencev1.ReportScenarioResponseResponse{Accepted: true}), nil
}

func relayResponseKind(kind sharedv1.RelayResponseKind) string {
	switch kind {
	case sharedv1.RelayResponseKind_RELAY_RESPONSE_KIND_ACCEPTED:
		return relay.KindAccepted
	case sharedv1.RelayResponseKind_RELAY_RESPONSE_KIND_DATA:
		return relay.KindData
	case sharedv1.RelayResponseKind_RELAY_RESPONSE_KIND_COMPLETED:
		return relay.KindCompleted
	case sharedv1.RelayResponseKind_RELAY_RESPONSE_KIND_FAILED:
		return relay.KindFailed
	case sharedv1.RelayResponseKind_RELAY_RESPONSE_KIND_TERMINATED:
		return relay.KindTerminated
	default:
		return ""
	}
}

// ReportSessionFrame is the node-to-control-plane half of the interactive
// session transport. It is authenticated with the same per-node proof as
// heartbeats and is bound to the Bridge session's registered node before a
// byte is delivered to the owner WebSocket.
func (h *heartbeatHandler) ReportSessionFrame(ctx context.Context, req *connect.Request[presencev1.ReportSessionFrameRequest]) (*connect.Response[presencev1.ReportSessionFrameResponse], error) {
	envelope := req.Msg.GetFrame()
	if envelope == nil || envelope.GetSessionId() == "" || envelope.GetFrame() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("session frame requires session_id and frame"))
	}
	nodeID := req.Header().Get(nodeauth.HeaderNode)
	if nodeID == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nodeauth.ErrMissingProof)
	}
	if h.deps.Verifier != nil {
		proof, err := nodeauth.ParseHeaders(nodeID, req.Header().Get(nodeauth.HeaderTS), req.Header().Get(nodeauth.HeaderSig))
		if err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
		if err := h.deps.Verifier.VerifyProof(ctx, proof); err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
	}
	if h.deps.SessionManager == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("session transport unavailable"))
	}
	state, err := h.deps.SessionManager.Get(envelope.GetSessionId())
	if err != nil || state.NodeID != nodeID {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("session is not owned by this node"))
	}
	frame := envelope.GetFrame()
	switch payload := frame.Payload.(type) {
	case *sessionv1.Frame_Data:
		if err := h.deps.SessionManager.DeliverOutput(ctx, state.ID, payload.Data.GetSequence(), payload.Data.GetData()); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		h.recordSessionOutput(ctx, state, payload.Data.GetData())
	case *sessionv1.Frame_Close:
		if err := h.deps.SessionManager.Close(ctx, state.ID, payload.Close.GetReason()); err != nil && !errors.Is(err, session.ErrUnknown) {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	case *sessionv1.Frame_Evidence:
		if evidenceErr := recordSessionEvidence(ctx, h.deps.Audit, state, payload.Evidence); evidenceErr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, evidenceErr)
		}
	case *sessionv1.Frame_Revoke:
		if payload.Revoke == nil || !state.BindingHasLease(payload.Revoke.GetLeaseId(), payload.Revoke.GetLeaseEpoch()) {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("session revoke does not match its lease binding"))
		}
		if err := h.deps.SessionManager.Close(ctx, state.ID, payload.Revoke.GetReason()); err != nil && !errors.Is(err, session.ErrUnknown) {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("node session frame must be data or close"))
	}
	return connect.NewResponse(&presencev1.ReportSessionFrameResponse{Accepted: true}), nil
}

func (h *heartbeatHandler) recordSessionOutput(ctx context.Context, state session.State, data []byte) {
	if h.deps.Audit == nil || len(data) == 0 {
		return
	}
	// Bound typed transports (desktop/media) carry pixels or large media
	// payloads and report their own digest-only Evidence frames. Recording raw
	// base64 chunks here would contradict that privacy boundary and turn every
	// frame into an oversized audit row.
	if strings.TrimSpace(state.Binding.Transport) != "" {
		return
	}
	const maxAuditBytes = 64 * 1024
	truncated := len(data) > maxAuditBytes
	if truncated {
		data = data[:maxAuditBytes]
	}
	detail := base64.StdEncoding.EncodeToString(data)
	if truncated {
		detail += ":truncated"
	}
	if _, err := h.deps.Audit.Append(ctx, audit.Record{
		Action: audit.ActionSessionDataOut, Outcome: audit.OutcomeCompleted,
		Actor: "node:" + state.NodeID, NodeID: state.NodeID, RunID: state.ID,
		Detail: fmt.Sprintf("out:%s", detail),
	}); err != nil && h.deps.Logger != nil {
		h.deps.Logger.Printf("channel.ReportSessionFrame: audit output: %v", err)
	}
}

// ReportInteractiveSignalResponse accepts only a node-authenticated response
// for a currently pending owner signal. SDP/ICE bytes remain opaque here.
func (h *heartbeatHandler) ReportInteractiveSignalResponse(ctx context.Context, req *connect.Request[presencev1.ReportInteractiveSignalResponseRequest]) (*connect.Response[presencev1.ReportInteractiveSignalResponseResponse], error) {
	response := req.Msg.GetResponse()
	if response == nil || response.GetChannelId() == "" || response.GetNodeId() == "" || response.GetRequestId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("interactive signal response requires channel_id, node_id, and request_id"))
	}
	nodeID := req.Header().Get(nodeauth.HeaderNode)
	if nodeID == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nodeauth.ErrMissingProof)
	}
	if nodeID != response.GetNodeId() {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("interactive signal response node mismatch"))
	}
	if h.deps.Verifier != nil {
		proof, err := nodeauth.ParseHeaders(nodeID, req.Header().Get(nodeauth.HeaderTS), req.Header().Get(nodeauth.HeaderSig))
		if err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
		if err := h.deps.Verifier.VerifyProof(ctx, proof); err != nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, err)
		}
	}
	if h.deps.InteractiveSignals == nil || !h.deps.InteractiveSignals.Deliver(response) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("interactive signal response is not pending"))
	}
	return connect.NewResponse(&presencev1.ReportInteractiveSignalResponseResponse{Accepted: true}), nil
}

// ReportCompanionResponse accepts only a node-authenticated lifecycle receipt.
func (h *heartbeatHandler) ReportCompanionResponse(ctx context.Context, req *connect.Request[presencev1.ReportCompanionResponseRequest]) (*connect.Response[presencev1.ReportCompanionResponseResponse], error) {
	response := req.Msg.GetResponse()
	if response == nil || response.GetOperationId() == "" || response.GetNodeId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("companion response requires operation_id and node_id"))
	}
	if err := h.provenNode(ctx, req.Header(), response.GetNodeId()); err != nil {
		return nil, err
	}
	if h.deps.CompanionResponses == nil || !h.deps.CompanionResponses.Deliver(response) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("companion response is not pending"))
	}
	return connect.NewResponse(&presencev1.ReportCompanionResponseResponse{Accepted: true}), nil
}

// ReadServiceBinary gives a node the program its own pending command named.
func (h *heartbeatHandler) ReadServiceBinary(ctx context.Context, req *connect.Request[presencev1.ReadServiceBinaryRequest]) (*connect.Response[presencev1.ReadServiceBinaryResponse], error) {
	m := req.Msg
	if m.GetNodeId() == "" || m.GetOperationId() == "" || m.GetOffset() < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("operation_id, node_id and a positive offset are required"))
	}
	if err := h.provenNode(ctx, req.Header(), m.GetNodeId()); err != nil {
		return nil, err
	}
	if h.deps.Verifier == nil || h.deps.CompanionResponses == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("programs are not served here"))
	}
	data, err := h.deps.CompanionResponses.ReadBinary(m.GetNodeId(), m.GetOperationId(), m.GetOffset())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no program is waiting for this node"))
	}
	return connect.NewResponse(&presencev1.ReadServiceBinaryResponse{Data: data}), nil
}

// provenNode checks that the caller is the node it speaks for.
func (h *heartbeatHandler) provenNode(ctx context.Context, header http.Header, claimed string) error {
	nodeID := header.Get(nodeauth.HeaderNode)
	if nodeID == "" {
		return connect.NewError(connect.CodeUnauthenticated, nodeauth.ErrMissingProof)
	}
	if nodeID != claimed {
		return connect.NewError(connect.CodePermissionDenied, errors.New("the node in the request is not the one that signed it"))
	}
	if h.deps.Verifier == nil {
		return nil
	}
	proof, err := nodeauth.ParseHeaders(nodeID, header.Get(nodeauth.HeaderTS), header.Get(nodeauth.HeaderSig))
	if err != nil {
		return connect.NewError(connect.CodeUnauthenticated, err)
	}
	if err := h.deps.Verifier.VerifyProof(ctx, proof); err != nil {
		return connect.NewError(connect.CodeUnauthenticated, err)
	}
	return nil
}

func (h *heartbeatHandler) auditRejectedDeliveryAck(ctx context.Context, nodeID string, ack *sharedv1.DeliveryAck, reason error) {
	if h.deps.Audit == nil {
		return
	}
	_, err := h.deps.Audit.Append(ctx, audit.Record{
		Action: audit.ActionDispatch, Actor: "node:" + nodeID, NodeID: nodeID,
		Outcome: audit.OutcomeRejected, Detail: "delivery acknowledgement rejected: " + reason.Error(),
		RunID: ack.GetRunId(),
	})
	if err != nil {
		h.deps.Logger.Printf("channel.ReportDeliveryAck: audit rejected receipt: %v", err)
	}
}
