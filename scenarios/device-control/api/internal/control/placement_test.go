package control

import (
	"context"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/placement"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// The local host always offers a native substrate, so a declaration with no
// requirement resolves to an available local candidate on every host.
func TestPlacementForNativeIsLocal(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", "")
	verdict := (&Service{}).PlacementFor(context.Background(), strategy.Declaration{})
	if verdict.Status != placement.StatusAvailable {
		t.Fatalf("status = %q, want %q (gap %q)", verdict.Status, placement.StatusAvailable, verdict.Gap)
	}
	if len(verdict.Candidates) == 0 || verdict.Candidates[0].Transport != "local" {
		t.Fatalf("candidates = %+v, want a local candidate", verdict.Candidates)
	}
}

// A requirement no local host can satisfy is terminal without a declared node.
func TestPlacementForUnsupportedWithoutNode(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", "")
	declaration := strategy.Declaration{Substrates: []string{string(placement.CloudFleet)}}
	verdict := (&Service{}).PlacementFor(context.Background(), declaration)
	if verdict.Status != placement.StatusUnsupported {
		t.Fatalf("status = %q, want %q", verdict.Status, placement.StatusUnsupported)
	}
	if verdict.Gap == "" {
		t.Fatal("unsupported must name the gap")
	}
}

// A declared reachable node turns an otherwise unsupported requirement into a
// remote plan that carries its own consent. This is the "iOS from Linux" shape.
func TestPlacementForRemoteNode(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", `[{"id":"farm","os":"linux","kind":"cloud","substrates":["cloud-device-farm"],"reachable":true}]`)
	declaration := strategy.Declaration{Substrates: []string{string(placement.CloudFleet)}}
	verdict := (&Service{}).PlacementFor(context.Background(), declaration)
	if verdict.Status != placement.StatusRemote {
		t.Fatalf("status = %q, want %q (gap %q)", verdict.Status, placement.StatusRemote, verdict.Gap)
	}
	if len(verdict.Candidates) != 1 {
		t.Fatalf("candidates = %+v, want one", verdict.Candidates)
	}
	c := verdict.Candidates[0]
	if c.Transport != "cloud" || c.NodeID != "farm" {
		t.Fatalf("candidate = %+v, want a cloud candidate on farm", c)
	}
	if c.Consent == "" {
		t.Fatal("a remote candidate must carry a consent step")
	}
}

// A known but unreachable node is unavailable, not unsupported: a prerequisite
// is missing, not the capability itself.
func TestPlacementForUnreachableNode(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", `[{"id":"farm","os":"linux","kind":"cloud","substrates":["cloud-device-farm"],"reachable":false}]`)
	declaration := strategy.Declaration{Substrates: []string{string(placement.CloudFleet)}}
	verdict := (&Service{}).PlacementFor(context.Background(), declaration)
	if verdict.Status != placement.StatusUnavailable {
		t.Fatalf("status = %q, want %q", verdict.Status, placement.StatusUnavailable)
	}
}

// The legacy host list still drives resolution for an adapter that has not
// migrated to substrates.
func TestPlacementForLegacyHostList(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", "")
	declaration := strategy.Declaration{SupportedHostOS: []string{"definitely-not-a-host-os"}}
	verdict := (&Service{}).PlacementFor(context.Background(), declaration)
	if verdict.Status != placement.StatusUnsupported {
		t.Fatalf("status = %q, want %q", verdict.Status, placement.StatusUnsupported)
	}
}

func TestPlacementInventoryHasLocalNode(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", "")
	inventory := (&Service{}).PlacementInventory(context.Background())
	local, ok := inventory.Local()
	if !ok {
		t.Fatal("inventory must contain a local node")
	}
	found := false
	for _, kind := range local.Present {
		if kind == placement.Native {
			found = true
		}
	}
	if !found {
		t.Fatalf("local node substrates = %+v, want host-native", local.Present)
	}
}

// countingFleet records how many times the fleet was read so the batch path can
// be proven to read it once.
type countingFleet struct {
	calls int
	nodes []placement.Node
}

func (f *countingFleet) Nodes(context.Context) ([]placement.Node, error) {
	f.calls++
	return f.nodes, nil
}

func TestPlacementVerdictsReadsFleetOnce(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", "")
	fleet := &countingFleet{nodes: []placement.Node{{
		ID: "farm", OS: placement.Linux, Kind: placement.CloudNode,
		Present: []placement.SubstrateKind{placement.Native, placement.CloudFleet}, Reachable: true,
	}}}
	service := &Service{fleet: fleet}
	declarations := []strategy.Declaration{
		{StrategyID: "a", Substrates: []string{string(placement.CloudFleet)}},
		{StrategyID: "b", Substrates: []string{string(placement.CloudFleet)}},
		{StrategyID: "c"},
	}
	verdicts := service.PlacementVerdicts(context.Background(), declarations)
	if fleet.calls != 1 {
		t.Fatalf("fleet read %d times, want 1", fleet.calls)
	}
	if len(verdicts) != 3 {
		t.Fatalf("verdicts = %d, want 3", len(verdicts))
	}
	if verdicts["a"].Status != placement.StatusRemote {
		t.Fatalf("verdict a = %q, want %q", verdicts["a"].Status, placement.StatusRemote)
	}
	if verdicts["c"].Status != placement.StatusAvailable {
		t.Fatalf("verdict c = %q, want %q", verdicts["c"].Status, placement.StatusAvailable)
	}
}

// A fleet node that is this machine's own registration must not appear twice.
func TestPlacementInventorySkipsOwnHostNode(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", "")
	service := &Service{
		hostNodeID: "this-host",
		fleet: &countingFleet{nodes: []placement.Node{
			{ID: "this-host", OS: placement.Linux, Kind: placement.FleetNode, Present: []placement.SubstrateKind{placement.Native}, Reachable: true},
			{ID: "other", OS: placement.Linux, Kind: placement.FleetNode, Present: []placement.SubstrateKind{placement.Native}, Reachable: true},
		}},
	}
	inventory := service.PlacementInventory(context.Background())
	for _, node := range inventory.Nodes {
		if node.ID == "this-host" {
			t.Fatal("the host's own fleet node must be skipped")
		}
	}
}

// The adapter's evidence class must reach the resolver so a candidate cannot
// claim more than its adapter can prove.
func TestPlacementRequirementCarriesEvidence(t *testing.T) {
	requirement := placementRequirement(strategy.Declaration{
		Substrates:    []string{string(placement.MacOSHost)},
		EvidenceClass: string(placement.AdvisoryOCR),
	})
	if len(requirement.Substrates) != 1 || requirement.Substrates[0] != placement.MacOSHost {
		t.Fatalf("substrates = %+v, want [macos-host]", requirement.Substrates)
	}
	if requirement.AdapterEvidence != placement.AdvisoryOCR {
		t.Fatalf("adapter evidence = %q, want %q", requirement.AdapterEvidence, placement.AdvisoryOCR)
	}
}
