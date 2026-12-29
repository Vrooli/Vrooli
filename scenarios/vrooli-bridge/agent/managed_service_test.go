package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/platform-go/nodestate"
	"vrooli-bridge/agent/internal/config"
)

func TestManagedConnectionRetainsApprovedDigestOnRestart(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Reviewed release")
	cfg := config.Config{ManagedConnection: true, ApprovedAgentSHA256: strings.Repeat("a", 64), NodeID: "test", StateDir: t.TempDir(), WorkDir: root, VrooliBin: filepath.Join(root, "vrooli.exe"), ControlPlaneURL: "https://fixture.invalid", ServiceUser: "operator"}
	d, err := serviceDefinition(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Args) == 0 || d.Args[0] != nodestate.ManagedConnectionPrefix+cfg.ApprovedAgentSHA256 || !slices.Contains(d.Args, root) || !slices.Contains(d.Args, cfg.VrooliBin) || slices.Contains(d.Args, "--desktop-companion") {
		t.Fatal("the protected service dropped a managed selection")
	}
}
