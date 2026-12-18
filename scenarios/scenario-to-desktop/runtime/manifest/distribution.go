package manifest

import (
	"fmt"
	"strings"
)

// ValidateDistribution also covers explicit manifests that bypass Deployment Manager.
func (m *Manifest) ValidateDistribution() error {
	switch m.Distribution {
	case "", "direct":
		return nil
	case "apple-store", "google-play", "microsoft-store":
	default:
		return fmt.Errorf("unsupported desktop distribution %q", m.Distribution)
	}
	for _, peers := range [][]Peer{m.Peers, m.ProgramBindingPeers} {
		for _, peer := range peers {
			if peer.Scenario == "tunnel-manager" {
				return fmt.Errorf("%s cannot declare a tunnel-manager peer", m.Distribution)
			}
		}
	}
	for _, svc := range m.Services {
		if strings.HasPrefix(svc.ID, "tunnel-manager--") {
			return fmt.Errorf("%s cannot embed %s", m.Distribution, svc.ID)
		}
	}
	return nil
}
