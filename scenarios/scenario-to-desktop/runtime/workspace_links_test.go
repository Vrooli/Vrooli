package bundleruntime

import (
	"encoding/json"
	"testing"

	"github.com/vrooli/api-core/workspaceipc/desktop"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

func TestPrivateWorkspaceTopology(t *testing.T) {
	m := &manifest.Manifest{App: manifest.App{Scenario: "web-console"}, Authentication: &manifest.AuthenticationProfile{Mode: "personal_local"},
		Peers:    []manifest.Peer{{Scenario: "agent-manager", BundlePolicy: "embed"}, {Scenario: "browser-automation-studio", BundlePolicy: "embed"}, {Scenario: "audio-tools"}},
		Services: []manifest.Service{{ID: "api", Type: "api-binary"}, {ID: "agent-manager--api", Type: "api-binary"}, {ID: "browser-automation-studio--api", Type: "api-binary"}, {ID: "ui", Type: "ui-bundle"}, {ID: "audio-tools--api", Type: "api-binary"}}}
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
	for i, peers := range [][]string{{"agent-manager"}, {"web-console", "browser-automation-studio"}, {"agent-manager"}, {}, {}} {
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
	key := launch(s, 0)["agent-manager"]
	if key == launch(newSession(), 0)["agent-manager"] {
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
