package registry

import (
	"context"
	"encoding/json"
	"sort"

	"vrooli-bridge/internal/companion"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/livechange"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
)

// rosterScope names the shared registry roster dataset. The revision is opaque
// and equality-only; the scope keeps it distinct from other live-change feeds.
const rosterScope = "vrooli-bridge.registry.roster"

type rosterNodeVersion struct {
	ID                   string                    `json:"id"`
	Name                 string                    `json:"name"`
	Kind                 int32                     `json:"kind"`
	DeploymentTier       string                    `json:"deployment_tier"`
	OS                   string                    `json:"os"`
	Arch                 string                    `json:"arch"`
	MachineArch          string                    `json:"machine_arch"`
	BinaryArch           string                    `json:"binary_arch"`
	Revision             string                    `json:"revision"`
	Endpoint             string                    `json:"endpoint"`
	Capabilities         []string                  `json:"capabilities"`
	Scopes               []string                  `json:"scopes"`
	Status               int32                     `json:"status"`
	Online               bool                      `json:"online"`
	HeartbeatFresh       bool                      `json:"heartbeat_fresh"`
	ChannelHeld          bool                      `json:"channel_held"`
	ProtocolCompatible   bool                      `json:"protocol_compatible"`
	Dispatchable         bool                      `json:"dispatchable"`
	OwnerRevision        int64                     `json:"owner_revision"`
	EnrollmentGeneration int64                     `json:"enrollment_generation"`
	OwnLimit             string                    `json:"own_limit"`
	Revoked              bool                      `json:"revoked"`
	ConfigurationOpID    string                    `json:"configuration_op_id"`
	ConfigurationState   string                    `json:"configuration_state"`
	ConfigurationUnmet   []string                  `json:"configuration_unmet"`
	CapabilityInventory  []rosterCapabilityVersion `json:"capability_inventory"`
}

type rosterCapabilityVersion struct {
	Capability string `json:"capability"`
	ID         string `json:"id"`
	Label      string `json:"label"`
	State      string `json:"state"`
	Version    string `json:"version"`
}

type rosterDesktopCompanionVersion struct {
	NodeID          string `json:"node_id"`
	Version         string `json:"version"`
	State           string `json:"state"`
	ReasonCode      string `json:"reason_code"`
	Recovery        string `json:"recovery"`
	UserLaunchAgent bool   `json:"user_launch_agent"`
}

type rosterVersion struct {
	Nodes            []rosterNodeVersion             `json:"nodes"`
	DesktopCompanion []rosterDesktopCompanionVersion `json:"desktop_companion"`
}

// rosterCursor re-authorizes and reads the roster through the same owner gate
// and presence/readiness projection as ListNodes, using nodeState directly so
// idle watchers do no per-node older-self credential lookups. Enrollment and
// revocation still change the roster cursor, prompting clients to call normal
// ListNodes where older matches are derived.
func (h *connectHandler) rosterCursor(ctx context.Context) (string, error) {
	nodes, err := h.listNodes(ctx, h.nodeState)
	if err != nil {
		return "", err
	}
	var observations []companion.DesktopObservation
	if h.deps.DesktopCompanion != nil {
		observations = h.deps.DesktopCompanion.DesktopObservations()
	}
	revision, err := rosterRevision(nodes, observations...)
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, err)
	}
	return livechange.ScopedCursor(rosterScope, revision), nil
}

// rosterRevision returns canonical, stable, meaningful roster bytes for
// ScopedCursor to hash. Heartbeat and probe timestamps, derived ages, raw
// secrets, and record ordering are deliberately absent. Stable readiness
// booleans (including HeartbeatFresh independently of online) are present, so
// a stale transition wakes watchers once without time-based churn.
func rosterRevision(nodes []*registryv1.Node, desktop ...companion.DesktopObservation) (string, error) {
	canonical := make([]rosterNodeVersion, 0, len(nodes))
	for _, node := range nodes {
		if node == nil {
			continue
		}
		capabilities := sortedStrings(node.GetCapabilities())
		scopes := sortedStrings(node.GetScopes())
		unmet := sortedStrings(node.GetConfigurationUnmet())
		inventory := make([]rosterCapabilityVersion, 0, len(node.GetCapabilityInventory()))
		for _, item := range node.GetCapabilityInventory() {
			if item == nil {
				continue
			}
			inventory = append(inventory, rosterCapabilityVersion{
				Capability: item.GetCapability(),
				ID:         item.GetId(),
				Label:      item.GetLabel(),
				State:      item.GetState().String(),
				Version:    item.GetVersion(),
			})
		}
		sort.Slice(inventory, func(i, j int) bool {
			a, b := inventory[i], inventory[j]
			if a.Capability != b.Capability {
				return a.Capability < b.Capability
			}
			if a.ID != b.ID {
				return a.ID < b.ID
			}
			if a.State != b.State {
				return a.State < b.State
			}
			if a.Version != b.Version {
				return a.Version < b.Version
			}
			return a.Label < b.Label
		})
		canonical = append(canonical, rosterNodeVersion{
			ID:                   node.GetId(),
			Name:                 node.GetName(),
			Kind:                 int32(node.GetKind()),
			DeploymentTier:       node.GetDeploymentTier(),
			OS:                   node.GetOs(),
			Arch:                 node.GetArch(),
			MachineArch:          node.GetMachineArch(),
			BinaryArch:           node.GetBinaryArch(),
			Revision:             node.GetRevision(),
			Endpoint:             node.GetEndpoint(),
			Capabilities:         capabilities,
			Scopes:               scopes,
			Status:               int32(node.GetStatus()),
			Online:               node.GetOnline(),
			HeartbeatFresh:       node.GetHeartbeatFresh(),
			ChannelHeld:          node.GetChannelHeld(),
			ProtocolCompatible:   node.GetProtocolCompatible(),
			Dispatchable:         node.GetDispatchable(),
			OwnerRevision:        node.GetOwnerRevision(),
			EnrollmentGeneration: node.GetEnrollmentGeneration(),
			OwnLimit:             node.GetOwnLimit(),
			Revoked:              node.GetRevokedAt() != nil,
			ConfigurationOpID:    node.GetConfigurationOpId(),
			ConfigurationState:   node.GetConfigurationState(),
			ConfigurationUnmet:   unmet,
			CapabilityInventory:  inventory,
		})
	}
	sort.Slice(canonical, func(i, j int) bool { return canonical[i].ID < canonical[j].ID })
	desktopProjection := make([]rosterDesktopCompanionVersion, 0, len(desktop))
	for _, observation := range desktop {
		desktopProjection = append(desktopProjection, rosterDesktopCompanionVersion{
			NodeID:          observation.NodeID,
			Version:         observation.Version,
			State:           observation.State.String(),
			ReasonCode:      observation.ReasonCode,
			Recovery:        observation.Recovery,
			UserLaunchAgent: observation.UserLaunchAgent,
		})
	}
	sort.Slice(desktopProjection, func(i, j int) bool { return desktopProjection[i].NodeID < desktopProjection[j].NodeID })
	payload, err := json.Marshal(rosterVersion{Nodes: canonical, DesktopCompanion: desktopProjection})
	if err != nil {
		return "", err
	}
	return string(payload), nil
}

func sortedStrings(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}
