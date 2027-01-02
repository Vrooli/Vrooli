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
			t.Fatal("expected only agent manager and Device Control")
		}
		svc := m.Services[2]
		if *svc.Critical || svc.Env["PLAYWRIGHT_DRIVER_URL"] != "" || svc.Env["PLAYWRIGHT_DRIVER_PORT"] != "${device-control--api.playwright_driver}" || svc.Env["PLAYWRIGHT_DRIVER_SCRIPT"] != "dist/server.js" || len(svc.AssetDirs) != 2 || svc.AssetDirs[0] != "peers/device-control/resources/managed-browser" || svc.AssetDirs[1] != "peers/device-control/resources/host-tools" || svc.Env["DEVICE_CONTROL_TOOL_DIR"] != svc.AssetDirs[1] || svc.Env["PLAYWRIGHT_BROWSERS_PATH"] != svc.AssetDirs[0]+"/runtime" || svc.Env["PLAYWRIGHT_DRIVER_DIR"] != svc.AssetDirs[0]+"/driver" {
			t.Fatalf("invalid Device Control composition: %#v", svc)
		}
	}
}

func TestDeviceControlDesktopHasOneDriverOwner(t *testing.T) {
	m := Manifest{Services: []ServiceEntry{
		{ID: "api", Dependencies: []string{"playwright-driver", "other"}, Env: map[string]string{"PLAYWRIGHT_DRIVER_URL": "outside", "PLAYWRIGHT_NODE_PATH": "/host/node"}, Ports: &ServicePorts{Requested: []RequestedPort{{Name: "api"}, {Name: "playwright_driver"}, {Name: "playwright_driver_metrics"}}}},
		{ID: "playwright-driver"}, {ID: "other"},
	}}
	for i := 0; i < 2; i++ {
		prepareDeviceControl(&m, "", "")
	}
	svc := m.Services[0]
	if len(m.Services) != 2 || len(svc.Dependencies) != 1 || svc.Dependencies[0] != "other" || len(svc.Ports.Requested) != 2 || len(svc.AssetDirs) != 2 {
		t.Fatalf("invalid service composition: %#v", svc)
	}
	if svc.Env["PLAYWRIGHT_DRIVER_DIR"] != "resources/managed-browser/driver" || svc.Env["PLAYWRIGHT_DRIVER_PORT"] != "${api.playwright_driver}" || svc.Env["PLAYWRIGHT_DRIVER_URL"] != "" || svc.Env["PLAYWRIGHT_NODE_PATH"] != "" {
		t.Fatalf("invalid driver: %v", svc.Env)
	}
	if svc.AssetDirs[1] != "resources/host-tools" || svc.Env["DEVICE_CONTROL_TOOL_DIR"] != "resources/host-tools" {
		t.Fatalf("invalid host tools: %v %v", svc.AssetDirs, svc.Env["DEVICE_CONTROL_TOOL_DIR"])
	}
}

func TestConsoleDefersPhoneAccess(t *testing.T) {
	required := true
	m := Manifest{Peers: []manifest.Peer{{Scenario: "tunnel-manager", BundlePolicy: "embed", StartupPolicy: "ignore"}}, Services: []ServiceEntry{{ID: "api", Critical: &required}, {ID: "tunnel-manager--api", Critical: &required}}}
	prepareConsolePeers(&m, func() bool { return true })
	if len(m.Services) != 2 || !*m.Services[0].Critical || *m.Services[1].Critical {
		t.Fatal("phone setup must not prevent private offline use")
	}
}
