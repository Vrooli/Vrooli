package bundles

import (
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"testing"
)

func TestConsolePeersKeepOfflineCore(t *testing.T) {
	if browserPayloadReady(t.TempDir()) {
		t.Fatal("missing browser payload admitted")
	}
	for _, ready := range []bool{false, true} {
		critical := true
		m := Manifest{Peers: []manifest.Peer{
			{Scenario: "agent-manager", BundlePolicy: "embed", StartupPolicy: "try_start"},
			{Scenario: browserOwner, BundlePolicy: "embed", StartupPolicy: "try_start"},
			{Scenario: "search-hub", BundlePolicy: "either", StartupPolicy: "try_start"},
		}, Services: []ServiceEntry{{ID: "api", Critical: &critical}, {ID: "agent-manager--api", Critical: &critical}, {ID: "search-hub--api"}, {ID: browserOwner + "--api", Critical: &critical, Env: map[string]string{"PLAYWRIGHT_DRIVER_URL": "external"}}, {ID: browserOwner + "--playwright-driver"}}}
		prepareConsolePeers(&m, func() bool { return ready })
		if !*m.Services[0].Critical || *m.Services[1].Critical || m.Services[1].ID != "agent-manager--api" {
			t.Fatal("wrong startup criticality")
		}
		if !ready {
			if len(m.Services) != 2 || len(m.Peers) != 1 || m.Peers[0].Scenario != "agent-manager" {
				t.Fatal("unavailable browser still advertised")
			}
			continue
		}
		if len(m.Services) != 3 || len(m.Peers) != 2 {
			t.Fatal("expected only agent manager and supervised BAS")
		}
		svc := m.Services[2]
		if *svc.Critical || svc.Env["PLAYWRIGHT_DRIVER_URL"] != "" || svc.Env["BAS_SIDECAR_ENABLED"] != "true" || svc.Env["BAS_DB_BACKEND"] != "sqlite" || len(svc.AssetDirs) != 2 || svc.Env["PLAYWRIGHT_BROWSERS_PATH"] != svc.AssetDirs[0] || svc.Env["BAS_SIDECAR_DRIVER_DIR"] != svc.AssetDirs[1] {
			t.Fatalf("invalid BAS composition: %#v", svc)
		}
	}
}
