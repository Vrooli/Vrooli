package bundleruntime

import (
	"encoding/json"
	"testing"

	"github.com/vrooli/api-core/workspaceipc/desktop"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/testutil"
)

func TestPrivateWorkspaceTopology(t *testing.T) {
	m := &manifest.Manifest{App: manifest.App{Scenario: "web-console"}, Authentication: &manifest.AuthenticationProfile{Mode: "personal_local"},
		Peers:    []manifest.Peer{{Scenario: "agent-manager", BundlePolicy: "embed"}, {Scenario: "device-control", BundlePolicy: "embed"}, {Scenario: "audio-tools"}},
		Services: []manifest.Service{{ID: "api", Type: "api-binary"}, {ID: "agent-manager--api", Type: "api-binary"}, {ID: "device-control--api", Type: "api-binary"}, {ID: "ui", Type: "ui-bundle"}, {ID: "audio-tools--api", Type: "api-binary"}}}
	launch := func(s *Supervisor, index int) map[string]string {
		t.Helper()
		env := map[string]string{desktop.LaunchEnv: "untrusted"}
		s.bindWorkspaceLinks(m.Services[index], env)
		var records map[string]string
		if raw, ok := env[desktop.LaunchEnv]; ok {
			if json.Unmarshal([]byte(raw), &records) != nil {
				t.Fatal("invalid records")
			}
		}
		return records
	}
	newSession := func() *Supervisor { return &Supervisor{opts: Options{Manifest: m}} }
	s := newSession()
	const viewer = "browser/agent-manager/web-console"
	const pane = "browser/device-control/agent-manager"
	const consent = "browser/agent-manager/device-control"
	const targets = "workspace/device-control/web-console"
	const status = "workspace/agent-manager/device-control"
	for i, peers := range [][]string{{viewer, targets}, {viewer, pane, consent, status}, {pane, consent, targets, status}, {}, {}} {
		got := launch(s, i)
		if len(got) != len(peers) {
			t.Fatalf("unexpected links for %d", i)
		}
		for _, peer := range peers {
			if got[peer] == "" {
				t.Fatalf("missing %s", peer)
			}
		}
	}
	key := launch(s, 0)[viewer]
	if key == launch(newSession(), 0)[viewer] {
		t.Fatal("reused credentials after restart")
	}
	for _, mode := range []string{"local_multi_user", "shared_provider", "remote_vrooli"} {
		m.Authentication.Mode = mode
		if len(launch(s, 0)) != 0 {
			t.Fatalf("private authority survived mode switch to %s", mode)
		}
	}
	m.Authentication.Mode = "personal_local"
	m.Services = m.Services[:1]
	if len(launch(newSession(), 0)) != 0 {
		t.Fatal("absent provider received credentials")
	}
}

func TestEmbeddedStudioKeepsWorkspaceAndDeviceOwnerOnOneInstallation(t *testing.T) {
	m := &manifest.Manifest{App: manifest.App{Scenario: "web-console"}, Peers: []manifest.Peer{{Scenario: "device-control", BundlePolicy: "embed"}}}
	s := &Supervisor{appData: t.TempDir(), opts: Options{Manifest: m}, portAllocator: &testutil.MockPortAllocator{Ports: map[string]map[string]int{"ui": {"ui": 31495}}}}
	wc, dc := map[string]string{}, map[string]string{}
	s.bindDeviceControl("web-console", wc)
	s.bindDeviceControl("device-control", dc)
	if wc["VROOLI_VARIANT"] == "" || wc["VROOLI_VARIANT"] != dc["VROOLI_VARIANT"] || wc["VROOLI_VARIANT_DEPENDENCIES"] != "device-control" || wc["UI_PORT"] != "31495" {
		t.Fatal("installed bridge would cross workspaces")
	}
	m.Peers = nil
	app := map[string]string{}
	s.bindDeviceControl("web-console", app)
	if app["VROOLI_VARIANT"] != "" {
		t.Fatal("unbundled peer forced into an unrelated namespace")
	}
}
