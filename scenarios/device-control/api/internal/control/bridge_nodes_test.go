package control

import (
	"context"
	"testing"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"

	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type fakeFleet struct {
	nodes []substrate.Node
	err   error
}

func (f fakeFleet) Nodes(context.Context) ([]substrate.Node, error) { return f.nodes, f.err }

func TestInevitableSubstratesForHostOS(t *testing.T) {
	mac := substrate.InevitableFor(substrate.MacOS)
	if len(mac) != 2 || mac[0] != substrate.Native || mac[1] != substrate.MacOSHost {
		t.Fatalf("macOS substrates = %+v, want [host-native macos-host]", mac)
	}
	for _, hostOS := range []substrate.HostOS{substrate.Linux, substrate.Windows} {
		got := substrate.InevitableFor(hostOS)
		if len(got) != 1 || got[0] != substrate.Native {
			t.Fatalf("%s substrates = %+v, want [host-native] only", hostOS, got)
		}
	}
}

func TestPlacementNodesFromBridgeMapsDurableFactsOnly(t *testing.T) {
	nodes := []*registryv1.Node{
		{Id: "mac-mini", Os: "darwin", Online: true, Status: registryv1.NodeStatus_NODE_STATUS_ONLINE},
		{Id: "tower", Os: "linux", Online: false, Status: registryv1.NodeStatus_NODE_STATUS_OFFLINE},
		{Id: "retired", Os: "linux", Online: true, Status: registryv1.NodeStatus_NODE_STATUS_REVOKED},
		{Name: "no-stable-id", Os: "darwin", Online: true, Status: registryv1.NodeStatus_NODE_STATUS_ONLINE},
		{Id: "mystery", Os: "", Online: true, Status: registryv1.NodeStatus_NODE_STATUS_ONLINE},
		nil,
	}
	got := placementNodesFromBridge(nodes)
	if len(got) != 2 {
		t.Fatalf("mapped %d nodes, want 2 (revoked, missing-ID, unknown-OS and nil skipped): %+v", len(got), got)
	}
	mac := got[0]
	if mac.ID != "mac-mini" || mac.OS != substrate.MacOS || !mac.Reachable || mac.Kind != substrate.FleetNode {
		t.Fatalf("mac node = %+v, want online macOS fleet node", mac)
	}
	if len(mac.Present) != 2 || mac.Present[1] != substrate.MacOSHost {
		t.Fatalf("mac substrates = %+v, want macos-host", mac.Present)
	}
	if tower := got[1]; tower.Reachable || tower.OS != substrate.Linux {
		t.Fatalf("tower = %+v, want offline linux node", tower)
	}
}

// A reachable fleet node turns an otherwise unsupported requirement into a
// remote plan that carries its own consent step.
func TestPlacementForUsesFleetReader(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", "")
	service := &Service{fleet: fakeFleet{nodes: []substrate.Node{{
		ID: "farm", OS: substrate.Linux, Kind: substrate.FleetNode,
		Present: []substrate.SubstrateKind{substrate.Native, substrate.CloudFleet}, Reachable: true,
	}}}}
	declaration := strategy.Declaration{Substrates: []string{string(substrate.CloudFleet)}}
	verdict := service.PlacementFor(context.Background(), declaration)
	if verdict.Status != substrate.StatusRemote {
		t.Fatalf("status = %q, want %q (gap %q)", verdict.Status, substrate.StatusRemote, verdict.Gap)
	}
	if len(verdict.Candidates) != 1 || verdict.Candidates[0].NodeID != "farm" || verdict.Candidates[0].Consent == "" {
		t.Fatalf("candidates = %+v, want a consented farm candidate", verdict.Candidates)
	}
}

// A failing fleet read must not hide the local plan.
func TestPlacementForSurvivesFleetReadFailure(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", "")
	service := &Service{fleet: fakeFleet{err: context.DeadlineExceeded}}
	verdict := service.PlacementFor(context.Background(), strategy.Declaration{})
	if verdict.Status != substrate.StatusAvailable {
		t.Fatalf("status = %q, want %q", verdict.Status, substrate.StatusAvailable)
	}
}

// The node agent's substrate probe is what makes a hypervisor substrate
// available across the fleet. Only a ready observation counts; a missing one,
// an unknown id, or a non-substrate capability is ignored.
func TestBridgeSubstratesUsesCapabilityInventory(t *testing.T) {
	node := &registryv1.Node{
		Id: "linux-box", Os: "linux", Online: true, Status: registryv1.NodeStatus_NODE_STATUS_ONLINE,
		CapabilityInventory: []*sharedv1.CapabilityObservation{
			{Capability: "substrate", Id: "linux-kvm", State: sharedv1.CapabilityObservationState_CAPABILITY_OBSERVATION_STATE_READY},
			{Capability: "substrate", Id: "wine", State: sharedv1.CapabilityObservationState_CAPABILITY_OBSERVATION_STATE_MISSING},
			{Capability: "substrate", Id: "not-a-substrate", State: sharedv1.CapabilityObservationState_CAPABILITY_OBSERVATION_STATE_READY},
			{Capability: "ai-cli", Id: "codex", State: sharedv1.CapabilityObservationState_CAPABILITY_OBSERVATION_STATE_READY},
		},
	}
	nodes := placementNodesFromBridge([]*registryv1.Node{node})
	if len(nodes) != 1 {
		t.Fatalf("mapped %d nodes, want 1", len(nodes))
	}
	has := func(kind substrate.SubstrateKind) bool {
		for _, present := range nodes[0].Present {
			if present == kind {
				return true
			}
		}
		return false
	}
	if !has(substrate.Native) || !has(substrate.LinuxKVM) {
		t.Fatalf("present = %+v, want native and linux-kvm", nodes[0].Present)
	}
	if has(substrate.WindowsGuest) {
		t.Fatal("a missing substrate observation must not be added")
	}
	// An unknown id and a non-substrate capability are ignored, not invented.
	for _, present := range nodes[0].Present {
		if present == substrate.WindowsGuest || present == substrate.CloudFleet {
			t.Fatalf("unexpected substrate %q", present)
		}
	}
}

// The control plane is the machine device-control runs on; its fleet record
// must not be offered as a remote node beside the local node.
func TestPlacementNodesFromBridgeSkipsControlPlane(t *testing.T) {
	nodes := placementNodesFromBridge([]*registryv1.Node{
		{Id: "control-plane", Os: "linux", Online: true, Kind: registryv1.NodeKind_NODE_KIND_CONTROL_PLANE},
		{Id: "worker", Os: "linux", Online: true, Kind: registryv1.NodeKind_NODE_KIND_AGENT},
	})
	if len(nodes) != 1 || nodes[0].ID != "worker" {
		t.Fatalf("nodes = %+v, want only the agent node", nodes)
	}
}
