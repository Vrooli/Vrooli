package control

import (
	"context"
	"log"
	"os"
	"runtime"
	"strings"

	"github.com/vrooli/platform-go/hostruntime"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/placement"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func localSubstrates() []placement.SubstrateKind {
	detected := hostruntime.Detect()
	available := make([]placement.SubstrateKind, 0, len(detected))
	for _, candidate := range detected {
		if candidate.Available {
			available = append(available, placement.SubstrateKind(candidate.ID))
		}
	}
	return available
}

func declaredPlacementNodes() []placement.Node {
	raw := strings.TrimSpace(os.Getenv("DEVICE_CONTROL_PLACEMENT_NODES"))
	nodes, err := placement.ParseNodes(raw)
	if err != nil {
		log.Printf("device-control placement nodes ignored: %v", err)
		return nil
	}
	return nodes
}

// PlacementInventory is the set of machines placement may consider: this host,
// any operator-declared nodes, and the trusted fleet read from Bridge. A fleet
// read failure is reported as a diagnostic and the local plan still resolves;
// it never silently drops the fleet, because a dropped node could hide a
// required consent step.
func (s *Service) PlacementInventory(ctx context.Context) placement.Inventory {
	nodes := make([]placement.Node, 0, 4)
	nodes = append(nodes, placement.HostNode(placement.HostOSFromGOOS(runtime.GOOS), localSubstrates()...))
	nodes = append(nodes, declaredPlacementNodes()...)
	fleet, err := s.LinkedNodes(ctx)
	if err != nil {
		log.Printf("device-control fleet placement inventory unavailable: %v", err)
	}
	nodes = append(nodes, fleet...)
	return placement.Inventory{Nodes: nodes}
}

// placementRequirement derives the resolver requirement from a declaration.
// The adapter's own evidence class is carried so a candidate can only claim the
// weaker of its substrate and its adapter.
func placementRequirement(declaration strategy.Declaration) placement.Requirement {
	requirement := placement.RequirementFor(declaration.Substrates, declaration.SupportedHostOS)
	requirement.AdapterEvidence = placement.EvidenceClass(strings.TrimSpace(declaration.EvidenceClass))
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
func (s *Service) PlacementVerdicts(ctx context.Context, declarations []strategy.Declaration) map[string]placement.Verdict {
	inventory := s.PlacementInventory(ctx)
	verdicts := make(map[string]placement.Verdict, len(declarations))
	for _, declaration := range declarations {
		verdicts[declaration.StrategyID] = placement.Resolve(placementRequirement(declaration), inventory)
	}
	return verdicts
}

// PlacementFor resolves where one declaration can run. It prefers a declared
// substrate requirement and falls back to the legacy host list, so adapters
// migrate at their own pace without changing how availability is reported.
func (s *Service) PlacementFor(ctx context.Context, d strategy.Declaration) placement.Verdict {
	return placement.Resolve(placementRequirement(d), s.PlacementInventory(ctx))
}

// LinkedNodes is the common inventory for placement and the desktop picker.
// Reaching a node does not confer access to its screen.
func (s *Service) LinkedNodes(ctx context.Context) ([]placement.Node, error) {
	if s == nil || s.fleet == nil {
		return nil, nil
	}
	nodes, err := s.fleet.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	host := strings.TrimSpace(s.hostNodeID)
	remote := make([]placement.Node, 0, len(nodes))
	for _, node := range nodes {
		if node.ID != "" && node.ID != host {
			remote = append(remote, node)
		}
	}
	return remote, nil
}
