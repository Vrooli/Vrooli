package vroolicli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/cli/rootcli"
)

func TestNodeStatusRendersLocalRecordAndJson(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("BRIDGE_AGENT_STATE_DIR", stateDir)
	status := fmt.Sprintf(`{"state":"connected","node_id":"node-1","control_plane_url":"http://cp:18767","updated_unix":%d,"updated_at":"now","detail":"ok"}`, time.Now().Unix())
	if err := os.WriteFile(filepath.Join(stateDir, "node-status.json"), []byte(status), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "control_plane.pub"), []byte("pin"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &App{HomeDirFn: func() (string, error) { return t.TempDir(), nil }}
	ctx := &AppContext{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}, app: app}
	if err := app.runNodeCommand(ctx, []string{"status"}); err != nil {
		t.Fatalf("node status: %v", err)
	}
	out := ctx.Stdout.(*strings.Builder).String()
	for _, want := range []string{"Node state: connected (fresh)", "Node ID: node-1 (paired)", "Control plane: http://cp:18767"} {
		if !strings.Contains(out, want) {
			t.Fatalf("status output missing %q:\n%s", want, out)
		}
	}

	ctx.Stdout = &strings.Builder{}
	ctx.Globals = rootcli.GlobalOptions{JSON: true}
	if err := app.runNodeCommand(ctx, []string{"status"}); err != nil {
		t.Fatalf("node status --json: %v", err)
	}
	jsonOut := ctx.Stdout.(*strings.Builder).String()
	if !strings.Contains(jsonOut, `"node_id": "node-1"`) || !strings.Contains(jsonOut, `"fresh": true`) || !strings.Contains(jsonOut, `"pairing_complete": true`) {
		t.Fatalf("json status output = %s", jsonOut)
	}
}

func TestNodeStatusMissingRecordAndHelp(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("BRIDGE_AGENT_STATE_DIR", stateDir)
	app := &App{HomeDirFn: func() (string, error) { return t.TempDir(), nil }}
	ctx := &AppContext{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}, app: app}
	if err := app.runNodeCommand(ctx, []string{"status"}); err != nil {
		t.Fatalf("node status missing: %v", err)
	}
	if out := ctx.Stdout.(*strings.Builder).String(); !strings.Contains(out, "Node state: unknown") || !strings.Contains(out, "(unpaired)") {
		t.Fatalf("missing status output = %s", out)
	}
	ctx.Stdout = &strings.Builder{}
	if err := app.runNodeCommand(ctx, []string{"--help"}); err != nil {
		t.Fatal(err)
	}
	if out := ctx.Stdout.(*strings.Builder).String(); !strings.Contains(out, "node status") || !strings.Contains(out, "node join") {
		t.Fatalf("help = %s", out)
	}
}

func TestNodeInstallReleaseHelpAndProfileValidation(t *testing.T) {
	app := &App{HomeDirFn: func() (string, error) { return t.TempDir(), nil }}
	ctx := &AppContext{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}, app: app}
	if err := app.runNodeCommand(ctx, []string{"install-release", "--help"}); err != nil {
		t.Fatalf("install-release help: %v", err)
	}
	if out := ctx.Stdout.(*strings.Builder).String(); !strings.Contains(out, "Install an authenticated Vrooli release bundle") {
		t.Fatalf("install-release help = %s", out)
	}
	ctx.Stderr = &strings.Builder{}
	err := app.runNodeCommand(ctx, []string{
		"install-release",
		"--release-base-url", "https://example.invalid",
		"--manifest", "/tmp/SHA256SUMS",
		"--signature", "/tmp/SHA256SUMS.sig",
		"--public-key", "/tmp/vrooli-release.pub",
		"--binary", "/tmp/vrooli",
		"--profile", "staging",
	})
	if err == nil || !strings.Contains(err.Error(), "unknown setup profile") {
		t.Fatalf("install-release invalid profile error = %v", err)
	}
}
