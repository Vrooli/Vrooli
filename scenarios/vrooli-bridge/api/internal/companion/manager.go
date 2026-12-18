package companion

import (
	"context"
	"errors"

	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var ErrTargetUnavailable = errors.New("companion target is unavailable")

// CommandPusher is the authenticated Bridge-channel handoff to the node
// agent. It carries lifecycle metadata only; the agent owns the user-context
// LaunchAgent and returns the observed result through Deliver.
type CommandPusher interface {
	PushCompanionCommand(context.Context, string, *companionv1.CompanionCommand) error
}

type ArtifactRequest struct {
	NodeID          string
	Name            string
	SourceRef       string
	DestinationPath string
}

type ArtifactDecision struct {
	DistributionID string
	Pending        bool
	Failed         bool
	Reason         string
}

// ArtifactDistributor is deliberately narrow: the artifacts domain remains
// the authority for byte movement and durable distribution receipts.
type ArtifactDistributor interface {
	Distribute(context.Context, ArtifactRequest) (ArtifactDecision, error)
}

// Each node has one current operation. Serialize dispatch and the release of
// a staged artifact on that node only. Receipts can arrive inside a push.
type nodeState struct {
	dispatch sync.Mutex
	mu       sync.Mutex
	current  *companionv1.CompanionOperation
	pending  *companionv1.CompanionCommand
	updated  time.Time
}

type Manager struct {
	nodes     sync.Map // node ID to *nodeState
	allowed   func(string) bool
	pusher    CommandPusher
	artifacts ArtifactDistributor
	now       func() time.Time
}

const installing = companionv1.CompanionState_COMPANION_STATE_INSTALLING

func NewManager(allowed func(string) bool, pushers ...CommandPusher) *Manager {
	m := &Manager{allowed: allowed, now: time.Now}
	if len(pushers) > 0 {
		m.pusher = pushers[0]
	}
	return m
}

func (m *Manager) SetArtifactDistributor(distributor ArtifactDistributor) { m.artifacts = distributor }

func (m *Manager) Install(node, version, display string) (*companionv1.CompanionOperation, error) {
	return m.dispatch(context.Background(), node, version, display, companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL, "install_pending", nil)
}

func (m *Manager) InstallWithArtifact(ctx context.Context, node, version, display, sourceRef, name, destinationPath string) (*companionv1.CompanionOperation, error) {
	return m.dispatch(ctx, node, version, display, companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL, "install_pending", &ArtifactRequest{NodeID: node, SourceRef: sourceRef, Name: name, DestinationPath: destinationPath})
}

func (m *Manager) Inspect(node string) (*companionv1.CompanionOperation, error) {
	return m.dispatch(context.Background(), node, "", "", companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT, "probe_pending", nil)
}

func (m *Manager) Upgrade(node, version string) (*companionv1.CompanionOperation, error) {
	return m.dispatch(context.Background(), node, version, "", companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_UPGRADE, "upgrade_pending", nil)
}

func (m *Manager) UpgradeWithArtifact(ctx context.Context, node, version, sourceRef, name, destinationPath string) (*companionv1.CompanionOperation, error) {
	return m.dispatch(ctx, node, version, "", companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_UPGRADE, "upgrade_pending", &ArtifactRequest{NodeID: node, SourceRef: sourceRef, Name: name, DestinationPath: destinationPath})
}

func (m *Manager) Revoke(node, reason string) (*companionv1.CompanionOperation, error) {
	return m.dispatch(context.Background(), node, "", "", companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REVOKE, "revoke_pending:"+strings.TrimSpace(reason), nil)
}

func (m *Manager) Remove(node string) (*companionv1.CompanionOperation, error) {
	return m.dispatch(context.Background(), node, "", "", companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REMOVE, "remove_pending", nil)
}

// DeliverArtifactReceipt advances an install/upgrade only after the signed
// node receipt confirms that the executable reached its target path.

func (m *Manager) DeliverArtifactReceipt(ctx context.Context, distributionID, nodeID string, accepted bool, reason string) bool {
	raw, ok := m.nodes.Load(nodeID)
	if !ok || distributionID == "" {
		return false
	}
	state := raw.(*nodeState)
	state.dispatch.Lock()
	defer state.dispatch.Unlock()
	state.mu.Lock()
	cmd := state.pending
	op := state.current
	if cmd == nil || op.GetArtifactDistributionId() != distributionID {
		state.mu.Unlock()
		return false
	}
	state.pending = nil
	if !accepted {
		state.failure(m.now(), "artifact_placement_failed", strings.TrimSpace(reason))
		state.mu.Unlock()
		return true
	}
	if m.now().Sub(state.updated) >= artifactWait {
		state.failure(m.now(), "artifact_placement_expired", "inspect_companion_before_retrying")
		state.mu.Unlock()
		return true
	}
	state.updated = m.now()
	op.ObservedAt = timestamppb.New(state.updated)
	op.ReasonCode = "install_pending"
	if cmd.Kind == companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_UPGRADE {
		op.ReasonCode = "upgrade_pending"
	}
	op.Recovery = "await_node_lifecycle_receipt"
	state.mu.Unlock()
	m.push(ctx, state, cmd)
	return true
}

// A receipt may complete a dispatched operation once. Never let late reports
// overwrite a newer decision or finish an operation still awaiting its binary.
func (m *Manager) Deliver(response *companionv1.CompanionResponse) bool {
	raw, ok := m.nodes.Load(response.GetNodeId())
	if !ok || response.GetOperationId() == "" {
		return false
	}
	state := raw.(*nodeState)
	state.mu.Lock()
	defer state.mu.Unlock()
	op := state.current
	if op.GetOperationId() != response.OperationId || state.pending != nil || op.State != installing {
		return false
	}
	op.Version = response.Version
	op.State = response.State
	op.ReasonCode = response.ReasonCode
	op.Recovery = response.Recovery
	op.UserLaunchAgent = response.UserLaunchAgent
	op.ObservedAt = proto.CloneOf(response.ObservedAt)
	state.updated = m.now()
	return true
}

const (
	// Inspection doubles as readback for the UI's short confirmation loop.
	observationTTL = 15 * time.Second
	receiptWait    = 45 * time.Second
	artifactWait   = 5 * time.Minute
)

func (s *nodeState) fresh(now time.Time) bool {
	switch {
	case s.current == nil:
		return false
	case s.pending != nil:
		return now.Sub(s.updated) < artifactWait
	case s.current.State == installing:
		return now.Sub(s.updated) < receiptWait
	default:
		return now.Sub(s.updated) < observationTTL
	}
}

func (m *Manager) dispatch(ctx context.Context, node, version, display string, kind companionv1.CompanionOperationKind, reason string, artifact *ArtifactRequest) (*companionv1.CompanionOperation, error) {
	if strings.TrimSpace(node) == "" || m.allowed == nil || !m.allowed(node) {
		return nil, ErrTargetUnavailable
	}
	raw, _ := m.nodes.LoadOrStore(node, new(nodeState))
	state := raw.(*nodeState)
	state.dispatch.Lock()
	defer state.dispatch.Unlock()
	state.mu.Lock()
	now := m.now()
	if kind == companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT && state.fresh(now) {
		defer state.mu.Unlock()
		return proto.CloneOf(state.current), nil
	}
	if version == "" {
		version = state.current.GetVersion()
	}
	cmd := &companionv1.CompanionCommand{OperationId: "companion-" + uuid.NewString(), NodeId: node, Kind: kind, Version: version, DisplayId: display}
	op := &companionv1.CompanionOperation{OperationId: cmd.OperationId, NodeId: node, Version: version, State: installing, ReasonCode: reason, Recovery: "await_node_lifecycle_receipt", ObservedAt: timestamppb.New(now)}
	state.current, state.updated, state.pending = op, now, nil
	if m.pusher == nil {
		defer state.mu.Unlock()
		return state.failure(now, "companion_transport_unavailable", "connect_the_node_agent"), nil
	}
	if artifact != nil {
		if m.artifacts == nil {
			defer state.mu.Unlock()
			return state.failure(now, "artifact_transport_unavailable", "configure_companion_artifact_distribution"), nil
		}
		state.pending = cmd
		state.mu.Unlock()
		decision, err := m.artifacts.Distribute(ctx, *artifact)
		state.mu.Lock()
		if err != nil || decision.Failed || decision.Pending && strings.TrimSpace(decision.DistributionID) == "" {
			defer state.mu.Unlock()
			recovery := strings.TrimSpace(decision.Reason)
			if recovery == "" {
				recovery = "verify_companion_artifact_source"
			}
			return state.failure(m.now(), "artifact_distribution_failed", recovery), nil
		}
		if decision.Pending {
			defer state.mu.Unlock()
			op.ReasonCode = "artifact_pending"
			op.Recovery = "await_artifact_placement_receipt"
			op.ArtifactDistributionId = decision.DistributionID
			state.updated = m.now()
			op.ObservedAt = timestamppb.New(state.updated)
			return proto.CloneOf(op), nil
		}
		state.pending = nil
	}
	state.mu.Unlock()
	return m.push(ctx, state, cmd), nil
}

func (m *Manager) push(ctx context.Context, state *nodeState, cmd *companionv1.CompanionCommand) *companionv1.CompanionOperation {
	var err error
	if !m.allowed(cmd.NodeId) {
		err = ErrTargetUnavailable
	} else {
		err = m.pusher.PushCompanionCommand(ctx, cmd.NodeId, cmd)
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if err != nil && state.current.State == installing {
		return state.failure(m.now(), "companion_delivery_failed", "restore_the_node_channel")
	}
	return proto.CloneOf(state.current)
}

func (s *nodeState) failure(now time.Time, reason, recovery string) *companionv1.CompanionOperation {
	s.pending = nil
	s.updated = now
	s.current.State = companionv1.CompanionState_COMPANION_STATE_FAILED
	s.current.ReasonCode = reason
	s.current.Recovery = recovery
	s.current.ObservedAt = timestamppb.New(now)
	return proto.CloneOf(s.current)
}
