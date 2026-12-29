package control

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	companionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion/companionv1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
)

// Hosts maps Bridge nodes to linked-host facts. It is deliberately passive:
// it reads the registry roster only, never presence or a node companion.
func (r *lazyBridgeNodeReader) Hosts(ctx context.Context) ([]FleetHostRecord, error) {
	nodes, err := r.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]FleetHostRecord, 0, len(nodes))
	for _, node := range nodes {
		if node == nil {
			continue
		}
		record := FleetHostRecord{
			ID:              strings.TrimSpace(node.GetId()),
			Name:            strings.TrimSpace(node.GetName()),
			OS:              strings.TrimSpace(node.GetOs()),
			Kind:            bridgeNodeKind(node.GetKind()),
			Online:          node.GetOnline(),
			Fresh:           node.GetHeartbeatFresh(),
			Revoked:         node.GetStatus() == registryv1.NodeStatus_NODE_STATUS_REVOKED || node.GetRevokedAt() != nil,
			NeedsUpdate:     node.GetStatus() == registryv1.NodeStatus_NODE_STATUS_NEEDS_UPDATE,
			LookOnly:        strings.EqualFold(strings.TrimSpace(node.GetOwnLimit()), "look-only"),
			LooksLikeNodeID: strings.TrimSpace(node.GetLooksLikeNodeId()),
		}
		if seen := node.GetLastSeenAt(); seen != nil && seen.IsValid() {
			at := seen.AsTime().UTC()
			record.LastSeenAt = &at
		}
		out = append(out, record)
	}
	return out, nil
}

// Companion reads the node's Device Control desktop companion observation
// through Bridge's owner-gated inspection. It is an observation, not a desktop
// session, lease or OpenSession call.
func (r *lazyBridgeNodeReader) Companion(ctx context.Context, nodeID string) (CompanionObservation, error) {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return CompanionObservation{}, fmt.Errorf("companion inspection requires a node id")
	}
	base, err := r.resolveURL(ctx, "vrooli-bridge")
	if err != nil {
		return CompanionObservation{}, err
	}
	client := companionconnect.NewCompanionServiceClient(r.httpClient, strings.TrimRight(base, "/"))
	resp, err := client.Inspect(ctx, connect.NewRequest(&companionv1.InspectRequest{NodeId: nodeID}))
	if err != nil {
		return CompanionObservation{}, fmt.Errorf("inspect bridge desktop companion for node %q: %w", nodeID, err)
	}
	if resp == nil || resp.Msg == nil {
		return CompanionObservation{}, fmt.Errorf("bridge returned no companion observation for node %q", nodeID)
	}
	return companionObservation(resp.Msg), nil
}

func companionObservation(operation *companionv1.CompanionOperation) CompanionObservation {
	observation := CompanionObservation{
		Reason:   strings.TrimSpace(operation.GetReasonCode()),
		Recovery: strings.TrimSpace(operation.GetRecovery()),
	}
	switch operation.GetState() {
	case companionv1.CompanionState_COMPANION_STATE_READY:
		observation.Known, observation.Ready, observation.State = true, true, "ready"
	case companionv1.CompanionState_COMPANION_STATE_ABSENT:
		observation.Known, observation.State = true, "absent"
	case companionv1.CompanionState_COMPANION_STATE_INSTALLING:
		observation.Known, observation.State = true, "installing"
	case companionv1.CompanionState_COMPANION_STATE_DEGRADED:
		observation.Known, observation.State = true, "degraded"
	case companionv1.CompanionState_COMPANION_STATE_FAILED:
		observation.Known, observation.State = true, "failed"
	case companionv1.CompanionState_COMPANION_STATE_REVOKED:
		observation.Known, observation.State = true, "revoked"
	case companionv1.CompanionState_COMPANION_STATE_REMOVED:
		observation.Known, observation.State = true, "removed"
	default:
		observation.State = "unknown"
	}
	return observation
}

func bridgeNodeKind(kind registryv1.NodeKind) string {
	switch kind {
	case registryv1.NodeKind_NODE_KIND_AGENT:
		return "agent"
	case registryv1.NodeKind_NODE_KIND_SSH:
		return "ssh"
	case registryv1.NodeKind_NODE_KIND_ATTACHED:
		return "attached"
	case registryv1.NodeKind_NODE_KIND_CONTROL_PLANE:
		return "control_plane"
	default:
		return ""
	}
}
