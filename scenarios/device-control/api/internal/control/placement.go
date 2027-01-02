package control

import (
	"context"
	"log"
	"os"
	"runtime"
	"strings"

	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func localSubstrates() []substrate.SubstrateKind {
	detected := substrate.Detect()
	available := make([]substrate.SubstrateKind, 0, len(detected))
	for _, candidate := range detected {
		if candidate.Available {
			available = append(available, substrate.SubstrateKind(candidate.ID))
		}
	}
	return available
}

func declaredPlacementNodes() []substrate.Node {
	raw := strings.TrimSpace(os.Getenv("DEVICE_CONTROL_PLACEMENT_NODES"))
	nodes, err := substrate.ParseNodes(raw)
	if err != nil {
		log.Printf("device-control placement nodes ignored: %v", err)
		return nil
	}
	return nodes
}

// LocalPlacementNode reports this host's operating system and the substrates it
// currently offers, without reading the fleet. It is the cheap "what can this
// machine do for a device?" answer for a caller that does not need the full
// inventory or its network round trips.
func (s *Service) LocalPlacementNode() substrate.Node {
	return substrate.HostNode(substrate.HostOSFromGOOS(runtime.GOOS), localSubstrates()...)
}

// PlacementInventory is the set of machines placement may consider: this host,
// any operator-declared nodes, and the trusted fleet read from Bridge. A fleet
// read failure is reported as a diagnostic and the local plan still resolves;
// it never silently drops the fleet, because a dropped node could hide a
// required consent step.
func (s *Service) PlacementInventory(ctx context.Context) substrate.Inventory {
	nodes := make([]substrate.Node, 0, 4)
	nodes = append(nodes, substrate.HostNode(substrate.HostOSFromGOOS(runtime.GOOS), localSubstrates()...))
	nodes = append(nodes, declaredPlacementNodes()...)
	fleet, err := s.LinkedNodes(ctx)
	if err != nil {
		log.Printf("device-control fleet placement inventory unavailable: %v", err)
	}
	nodes = append(nodes, fleet...)
	return substrate.Inventory{Nodes: nodes}
}

// placementRequirement derives the resolver requirement from a declaration.
// The adapter's own evidence class is carried so a candidate can only claim the
// weaker of its substrate and its adapter.
func placementRequirement(declaration strategy.Declaration) substrate.Requirement {
	requirement := substrate.RequirementFor(declaration.Substrates)
	requirement.AdapterEvidence = substrate.EvidenceClass(strings.TrimSpace(declaration.EvidenceClass))
	return requirement
}

// LogPlacementSummary records the execution substrates this host offers, once at
// startup, so an operator can see where device work can run locally before any
// request. It never probes a remote node.
func (s *Service) LogPlacementSummary() {
	kinds := localSubstrates()
	names := make([]string, len(kinds))
	for i, kind := range kinds {
		names[i] = string(kind)
	}
	log.Printf("device-control placement: local host offers substrates %v", names)
}

// PlacementVerdicts resolves the inventory once and returns a verdict per
// declaration. The strategy list calls it instead of PlacementFor per row, so a
// fleet of N nodes is read once rather than N times.
func (s *Service) PlacementVerdicts(ctx context.Context, declarations []strategy.Declaration) map[string]substrate.Verdict {
	inventory := s.PlacementInventory(ctx)
	verdicts := make(map[string]substrate.Verdict, len(declarations))
	for _, declaration := range declarations {
		verdicts[declaration.StrategyID] = substrate.Resolve(placementRequirement(declaration), inventory)
	}
	return verdicts
}

// PlacementFor resolves where one declaration can run. It prefers a declared
// substrate requirement and falls back to the legacy host list, so adapters
// migrate at their own pace without changing how availability is reported.
func (s *Service) PlacementFor(ctx context.Context, d strategy.Declaration) substrate.Verdict {
	return substrate.Resolve(placementRequirement(d), s.PlacementInventory(ctx))
}

// GuestPlacement resolves where a hardware-accelerated guest could run: a local
// candidate, a remote trusted node (with its consent step), or an explicit gap.
// It uses the same inventory and pure resolver the strategy placement uses, so
// the guest answer cannot drift from the strategy answer. It is a plan, not a
// dispatch: a remote candidate names the consent a caller must obtain.
func (s *Service) GuestPlacement(ctx context.Context) substrate.Verdict {
	if s != nil && s.guestPlacementOverride != nil {
		return s.guestPlacementOverride(ctx)
	}
	return substrate.Resolve(substrate.GuestRequirement(), s.PlacementInventory(ctx))
}

// ControlPlaneNodeID is Bridge's id for this computer, which LinkedNodes
// leaves out. It is empty when Bridge can't be read or doesn't list it.
func (s *Service) ControlPlaneNodeID(ctx context.Context) string {
	if s == nil {
		return ""
	}
	fleet, ok := s.fleet.(interface {
		ControlPlaneID(context.Context) (string, error)
	})
	if !ok {
		return ""
	}
	id, err := fleet.ControlPlaneID(ctx)
	if err != nil {
		log.Printf("device-control control plane identity unavailable: %v", err)
	}
	return id
}

// LinkedNodes is the common inventory for placement and the desktop picker.
// Reaching a node does not confer access to its screen.
func (s *Service) LinkedNodes(ctx context.Context) ([]substrate.Node, error) {
	if s == nil || s.fleet == nil {
		return nil, nil
	}
	nodes, err := s.fleet.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	host := strings.TrimSpace(s.hostNodeID)
	remote := make([]substrate.Node, 0, len(nodes))
	for _, node := range nodes {
		if node.ID != "" && node.ID != host {
			remote = append(remote, node)
		}
	}
	return remote, nil
}
