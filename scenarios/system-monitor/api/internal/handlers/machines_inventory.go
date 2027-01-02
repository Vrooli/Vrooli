package handlers

import (
	"context"
	"strings"
	"sync"
	"time"

	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
)

// machineBridgeView is the local control-plane node projected beside "This
// machine". The local row keeps its empty routing id because local reads never
// cross Bridge; this object explains how the same computer is enrolled in the
// shared fleet without presenting it as a second, remote machine.
type machineBridgeView struct {
	ID                  string           `json:"id"`
	Name                string           `json:"name"`
	Online              bool             `json:"online"`
	HeartbeatFresh      bool             `json:"heartbeat_fresh"`
	HeartbeatAgeSeconds *int64           `json:"heartbeat_age_seconds,omitempty"`
	Dispatchable        bool             `json:"dispatchable"`
	Status              string           `json:"status"`
	ReadAccess          bool             `json:"read_access"`
	GrantLevel          string           `json:"grant_level,omitempty"`
	Grant               string           `json:"grant,omitempty"`
	Scopes              []string         `json:"scopes,omitempty"`
	Readiness           []map[string]any `json:"readiness,omitempty"`
}

func (h *MetricsHandler) fetchBridgeInventory(ctx context.Context) ([]*registryv1.Node, []*machinesv1.Machine, error, bool) {
	if h.bridge == nil {
		return nil, nil, errBridgeUnavailable, true
	}
	var (
		nodes       []*registryv1.Node
		machines    []*machinesv1.Machine
		nodeErr     error
		machinesErr error
		wg          sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		listCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		nodes, nodeErr = h.bridge.List(listCtx, 5*time.Second)
	}()
	go func() {
		defer wg.Done()
		listCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		machines, machinesErr = h.bridge.ListMachines(listCtx, 3*time.Second)
	}()
	wg.Wait()
	return nodes, machines, nodeErr, machinesErr != nil
}

// reconcileMachineNodes removes duplicated views of the same durable machine.
// Bridge owns the lineage; Vega only needs one current, active node per linked
// machine. The control-plane node is folded into the local entry so the same
// computer never appears as both "This machine" and a remote row.
func reconcileMachineNodes(local machineView, nodes []*registryv1.Node, machines []*machinesv1.Machine, lineageUnavailable bool) (machineView, []*registryv1.Node) {
	var localNode *registryv1.Node
	activeNames := map[string]bool{}
	for _, node := range nodes {
		if node == nil || node.GetKind() == registryv1.NodeKind_NODE_KIND_CONTROL_PLANE {
			continue
		}
		if node.GetRevokedAt() == nil {
			activeNames[machineNameKey(node)] = true
		}
	}

	current := map[string]bool{}
	linked := map[string]bool{}
	if !lineageUnavailable {
		for _, machine := range machines {
			if machine == nil {
				continue
			}
			active := machine.GetLifecycle() == "" || strings.EqualFold(machine.GetLifecycle(), "active")
			for _, lineage := range machine.GetNodeLineage() {
				id := lineage.GetNodeId()
				if id == "" {
					continue
				}
				linked[id] = true
				if active && lineage.GetCurrent() {
					current[id] = true
				}
			}
		}
	}

	visible := make([]*registryv1.Node, 0, len(nodes))
	for _, node := range nodes {
		if node == nil || node.GetId() == "" {
			continue
		}
		if node.GetKind() == registryv1.NodeKind_NODE_KIND_CONTROL_PLANE {
			if localNode == nil || preferLocalNode(node, localNode) {
				localNode = node
			}
			continue
		}
		if linked[node.GetId()] {
			// Keep the current node of an active durable machine. Superseded
			// enrollment generations remain in Bridge history but are not
			// separate machines in Vega.
			if !current[node.GetId()] {
				continue
			}
		} else if node.GetRevokedAt() != nil && activeNames[machineNameKey(node)] {
			// If lineage could not be read, collapse an obvious duplicate
			// revoked record of an otherwise active host by name/platform.
			continue
		}
		visible = append(visible, node)
	}
	if localNode != nil {
		local.Bridge = bridgeView(localNode)
	}
	return local, visible
}

func preferLocalNode(candidate, current *registryv1.Node) bool {
	candidateActive := candidate.GetRevokedAt() == nil
	currentActive := current.GetRevokedAt() == nil
	if candidateActive != currentActive {
		return candidateActive
	}
	if candidate.GetHeartbeatFresh() != current.GetHeartbeatFresh() {
		return candidate.GetHeartbeatFresh()
	}
	if candidate.GetDispatchable() != current.GetDispatchable() {
		return candidate.GetDispatchable()
	}
	candidateSeen := candidate.GetLastSeenAt().AsTime()
	currentSeen := current.GetLastSeenAt().AsTime()
	return candidateSeen.After(currentSeen)
}

func machineNameKey(node *registryv1.Node) string {
	return strings.ToLower(strings.TrimSpace(node.GetName())) + "\x00" +
		strings.ToLower(strings.TrimSpace(node.GetOs())) + "\x00" +
		strings.ToLower(strings.TrimSpace(node.GetArch()))
}

func bridgeView(node *registryv1.Node) *machineBridgeView {
	level, summary := grantSummary(node.GetScopes())
	return &machineBridgeView{
		ID:                  node.GetId(),
		Name:                firstNonEmpty(node.GetName(), node.GetId()),
		Online:              node.GetOnline(),
		HeartbeatFresh:      node.GetHeartbeatFresh(),
		HeartbeatAgeSeconds: heartbeatAge(node),
		Dispatchable:        node.GetDispatchable(),
		Status:              node.GetStatus().String(),
		ReadAccess:          hasMachineScope(node.GetScopes(), "read"),
		GrantLevel:          level,
		Grant:               summary,
		Scopes:              append([]string(nil), node.GetScopes()...),
		Readiness:           nodeReadiness(node),
	}
}
