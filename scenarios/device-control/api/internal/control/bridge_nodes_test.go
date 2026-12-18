package control

import (
	"context"
	"testing"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/placement"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type fakeFleet struct {
	nodes []placement.Node
	err   error
}

func (f fakeFleet) Nodes(context.Context) ([]placement.Node, error) { return f.nodes, f.err }

func TestSubstratesForHostOS(t *testing.T) {
	mac := substratesForHostOS(placement.MacOS)
	if len(mac) != 2 || mac[0] != placement.Native || mac[1] != placement.MacOSHost {
		t.Fatalf("macOS substrates = %+v, want [host-native macos-host]", mac)
	}
	for _, hostOS := range []placement.HostOS{placement.Linux, placement.Windows} {
		got := substratesForHostOS(hostOS)
		if len(got) != 1 || got[0] != placement.Native {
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
	if mac.ID != "mac-mini" || mac.OS != placement.MacOS || !mac.Reachable || mac.Kind != placement.FleetNode {
		t.Fatalf("mac node = %+v, want online macOS fleet node", mac)
	}
	if len(mac.Present) != 2 || mac.Present[1] != placement.MacOSHost {
		t.Fatalf("mac substrates = %+v, want macos-host", mac.Present)
	}
	if tower := got[1]; tower.Reachable || tower.OS != placement.Linux {
		t.Fatalf("tower = %+v, want offline linux node", tower)
	}
}

// A reachable fleet node turns an otherwise unsupported requirement into a
// remote plan that carries its own consent step.
func TestPlacementForUsesFleetReader(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", "")
	service := &Service{fleet: fakeFleet{nodes: []placement.Node{{
		ID: "farm", OS: placement.Linux, Kind: placement.FleetNode,
		Present: []placement.SubstrateKind{placement.Native, placement.CloudFleet}, Reachable: true,
	}}}}
	declaration := strategy.Declaration{Substrates: []string{string(placement.CloudFleet)}}
	verdict := service.PlacementFor(context.Background(), declaration)
	if verdict.Status != placement.StatusRemote {
		t.Fatalf("status = %q, want %q (gap %q)", verdict.Status, placement.StatusRemote, verdict.Gap)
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
	if verdict.Status != placement.StatusAvailable {
		t.Fatalf("status = %q, want %q", verdict.Status, placement.StatusAvailable)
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
	has := func(kind placement.SubstrateKind) bool {
		for _, present := range nodes[0].Present {
			if present == kind {
				return true
			}
		}
		return false
	}
	if !has(placement.Native) || !has(placement.LinuxKVM) {
		t.Fatalf("present = %+v, want native and linux-kvm", nodes[0].Present)
	}
	if has(placement.WindowsGuest) {
		t.Fatal("a missing substrate observation must not be added")
	}
	// An unknown id and a non-substrate capability are ignored, not invented.
	for _, present := range nodes[0].Present {
		if present == placement.WindowsGuest || present == placement.CloudFleet {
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
