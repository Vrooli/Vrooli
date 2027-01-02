package handlers

import (
	"testing"
	"time"

	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func inventoryNode(id, name string, kind registryv1.NodeKind, scopes []string, revoked bool) *registryv1.Node {
	node := &registryv1.Node{
		Id: id, Name: name, Kind: kind, Os: "linux", Arch: "amd64",
		Online: true, HeartbeatFresh: true, ChannelHeld: true, ProtocolCompatible: true, Dispatchable: true,
		RegistryRecordPresent: true, Scopes: scopes, Status: registryv1.NodeStatus_NODE_STATUS_ONLINE,
		EnrollmentGeneration: 2, OwnerRevision: 3, LastSeenAt: timestamppb.New(time.Now()),
	}
	if revoked {
		node.RevokedAt = timestamppb.New(time.Now())
		node.Online = false
		node.Dispatchable = false
		node.Status = registryv1.NodeStatus_NODE_STATUS_REVOKED
	}
	return node
}

func TestReconcileMachineNodesMergesLocalAndKeepsOnlyCurrentLineage(t *testing.T) {
	local := machineView{ID: "", Name: "This machine", Online: true, HeartbeatFresh: true, Dispatchable: true, Status: "local", ReadAccess: true}
	nodes := []*registryv1.Node{
		inventoryNode("control", "swarminator", registryv1.NodeKind_NODE_KIND_CONTROL_PLANE, []string{"vrooli-bridge:write"}, false),
		inventoryNode("mini-current", "minimouse", registryv1.NodeKind_NODE_KIND_AGENT, nil, false),
		inventoryNode("mini-old", "minimouse", registryv1.NodeKind_NODE_KIND_AGENT, []string{"system-monitor:read", "vrooli-bridge:read"}, true),
		inventoryNode("archived", "old-box", registryv1.NodeKind_NODE_KIND_AGENT, nil, true),
	}
	machines := []*machinesv1.Machine{
		{Id: "machine-mini", Lifecycle: "active", NodeLineage: []*machinesv1.NodeLineage{
			{NodeId: "mini-old", Current: false},
			{NodeId: "mini-current", Current: true},
		}},
		{Id: "machine-old", Lifecycle: "archived", NodeLineage: []*machinesv1.NodeLineage{{NodeId: "archived", Current: false}}},
	}

	merged, visible := reconcileMachineNodes(local, nodes, machines, false)
	if merged.Bridge == nil || merged.Bridge.ID != "control" || merged.Bridge.Name != "swarminator" {
		t.Fatalf("local bridge projection = %+v", merged.Bridge)
	}
	if merged.Bridge.ReadAccess {
		t.Fatal("local bridge without monitor scope claimed read access")
	}
	if merged.Bridge.GrantLevel != "none" {
		t.Fatalf("local bridge grant = %q", merged.Bridge.GrantLevel)
	}
	if len(visible) != 1 || visible[0].GetId() != "mini-current" {
		t.Fatalf("visible nodes = %v, want only current minimouse", nodeIDs(visible))
	}
}

func TestReconcileMachineNodesCollapsesDuplicateRevokedNameWithoutLineage(t *testing.T) {
	local := machineView{ID: "", Name: "This machine", ReadAccess: true}
	nodes := []*registryv1.Node{
		inventoryNode("mini-current", "minimouse", registryv1.NodeKind_NODE_KIND_AGENT, nil, false),
		inventoryNode("mini-old", "minimouse", registryv1.NodeKind_NODE_KIND_AGENT, nil, true),
		inventoryNode("sole-revoked", "retired", registryv1.NodeKind_NODE_KIND_AGENT, nil, true),
	}
	_, visible := reconcileMachineNodes(local, nodes, nil, true)
	got := nodeIDs(visible)
	if len(got) != 2 || got[0] != "mini-current" || got[1] != "sole-revoked" {
		t.Fatalf("fallback visible nodes = %v", got)
	}
}

func nodeIDs(nodes []*registryv1.Node) []string {
	out := make([]string, 0, len(nodes))
	for _, node := range nodes {
		out = append(out, node.GetId())
	}
	return out
}
