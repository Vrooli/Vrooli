package deployments

import (
	"strings"
	"testing"

	"deployment-manager/bundles"
	runtimeManifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

func TestApplyDistributionVerifiesAnalyzerTunnelSnapshotForDirectConsoleAndOptIn(t *testing.T) {
	for _, tc := range []struct {
		name, scenario string
		optIn          bool
	}{{"web console", "web-console", false}, {"opt in", "other", true}} {
		t.Run(tc.name, func(t *testing.T) {
			m := &bundles.Manifest{Peers: []runtimeManifest.Peer{{Scenario: "tunnel-manager", BundlePolicy: "embed"}}, Services: []bundles.ServiceEntry{{ID: "web-console--api"}, {ID: "tunnel-manager--api"}, {ID: "tunnel-manager--ui"}}}
			channel, err := applyDistribution(m, tc.scenario, "", tc.optIn)
			if err != nil {
				t.Fatal(err)
			}
			if channel != "direct" || m.Distribution != "direct" {
				t.Fatalf("channel=%q manifest=%q", channel, m.Distribution)
			}
			if len(m.Peers) != 1 || m.Peers[0].BundlePolicy != "embed" {
				t.Fatalf("analyzer peer declaration was changed: %+v", m.Peers)
			}
			if len(m.Services) != 3 || m.Services[1].ID != "tunnel-manager--api" || m.Services[2].ID != "tunnel-manager--ui" {
				t.Fatalf("analyzer snapshot services were changed: %+v", m.Services)
			}
		})
	}
}

func TestApplyDistributionStoreChannelsRemoveTunnelPeerAndServices(t *testing.T) {
	for _, channel := range []string{"apple-store", "google-play", "microsoft-store"} {
		t.Run(channel, func(t *testing.T) {
			m := &bundles.Manifest{Peers: []runtimeManifest.Peer{{Scenario: "tunnel-manager", BundlePolicy: "embed"}, {Scenario: "other", BundlePolicy: "discover"}}, ProgramBindingPeers: []runtimeManifest.Peer{{Scenario: "tunnel-manager", BundlePolicy: "discover"}}, Services: []bundles.ServiceEntry{{ID: "tunnel-manager--api"}, {ID: "tunnel-manager--ui"}, {ID: "web-console--api"}}}
			if _, err := applyDistribution(m, "web-console", channel, true); err != nil {
				t.Fatal(err)
			}
			if m.Distribution != channel || len(m.Peers) != 1 || m.Peers[0].Scenario != "other" || len(m.ProgramBindingPeers) != 0 || len(m.Services) != 1 || m.Services[0].ID != "web-console--api" {
				t.Fatalf("store manifest retains tunnel dependency: %+v", m)
			}
		})
	}
}

func TestApplyDistributionRejectsInvalidChannelAndIncompleteAnalyzerSnapshot(t *testing.T) {
	if _, err := applyDistribution(&bundles.Manifest{}, "other", "beta", false); err == nil {
		t.Fatal("invalid distribution accepted")
	}
	for _, missing := range []string{"tunnel-manager--api", "tunnel-manager--ui"} {
		m := &bundles.Manifest{Peers: []runtimeManifest.Peer{{Scenario: "tunnel-manager", BundlePolicy: "embed"}}}
		for _, service := range []string{"tunnel-manager--api", "tunnel-manager--ui"} {
			if service != missing {
				m.Services = append(m.Services, bundles.ServiceEntry{ID: service})
			}
		}
		if _, err := applyDistribution(m, "web-console", "direct", false); err == nil || !strings.Contains(err.Error(), missing) {
			t.Fatalf("missing analyzer service %q was not rejected precisely: %v", missing, err)
		}
	}
	missingPeer := &bundles.Manifest{Services: []bundles.ServiceEntry{{ID: "tunnel-manager--api"}, {ID: "tunnel-manager--ui"}}}
	if _, err := applyDistribution(missingPeer, "web-console", "direct", false); err == nil || !strings.Contains(err.Error(), "embedded peer") {
		t.Fatalf("missing analyzer peer was accepted: %v", err)
	}
}
