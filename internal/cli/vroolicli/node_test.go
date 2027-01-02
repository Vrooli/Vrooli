package vroolicli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/nodebootstrap"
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
	if out := ctx.Stdout.(*strings.Builder).String(); !strings.Contains(out, "node status") || !strings.Contains(out, "node join") || !strings.Contains(out, "node plan") {
		t.Fatalf("help = %s", out)
	}
}

func TestOnlyAPersonHereLimitsTheFirstComputer(t *testing.T) {
	stateDir, agent := t.TempDir(), ""
	t.Setenv("BRIDGE_AGENT_STATE_DIR", stateDir)
	t.Setenv(nodestate.CarriedEnv, "")
	was := callerIsAgent
	callerIsAgent = func() string { return agent }
	t.Cleanup(func() { callerIsAgent = was })
	app := &App{HomeDirFn: func() (string, error) { return t.TempDir(), nil }}
	run := func(args ...string) (string, error) {
		var out strings.Builder
		err := app.runNodeCommand(&AppContext{Stdout: &out, Stderr: &strings.Builder{}, app: app}, append([]string{"limit"}, args...))
		return out.String(), err
	}
	want := func(level string) {
		t.Helper()
		if out, err := run(); err != nil || !strings.HasPrefix(out, level+": ") {
			t.Fatalf("it says %q, %v; want %s", out, err, level)
		}
	}
	want(nodestate.LevelFull)
	if _, err := run(nodestate.LevelLook); err != nil {
		t.Fatal(err)
	}
	want(nodestate.LevelLook)
	agent = "a test agent"
	if _, err := run(nodestate.LevelFull); err == nil {
		t.Error("an agent lifted the limit")
	}
	agent = ""
	t.Setenv(nodestate.CarriedEnv, "1")
	if _, err := run(nodestate.LevelFull); err == nil {
		t.Error("the first computer lifted the limit of this one")
	}
	want(nodestate.LevelLook)
	t.Setenv(nodestate.CarriedEnv, "")
	if _, err := run("everything"); err == nil {
		t.Error("an unknown level was taken")
	}
	if _, err := run(nodestate.LevelFull); err != nil {
		t.Fatal(err)
	}
	want(nodestate.LevelFull)
}

func TestNodeInstallReleaseHelpAndProfileValidation(t *testing.T) {
	app := &App{HomeDirFn: func() (string, error) { return t.TempDir(), nil }}
	ctx := &AppContext{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}, app: app}
	if err := app.runNodeCommand(ctx, []string{"install-release", "--help"}); err != nil {
		t.Fatalf("install-release help: %v", err)
	}
	if out := ctx.Stdout.(*strings.Builder).String(); !strings.Contains(out, "Install an authenticated Vrooli release bundle") || !strings.Contains(out, "--no-resources") {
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

func TestNodeStatusCheckExitsNonZeroWhenUnhealthy(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("BRIDGE_AGENT_STATE_DIR", stateDir)
	app := &App{HomeDirFn: func() (string, error) { return t.TempDir(), nil }}
	ctx := &AppContext{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}, app: app}
	err := app.runNodeCommand(ctx, []string{"status", "--check"})
	var exitErr rootcli.ExitCodeError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Fatalf("status --check error = %v, want exit code 1", err)
	}
	out := ctx.Stdout.(*strings.Builder).String()
	for _, want := range []string{"Node health: unhealthy", "Checks:", "[fail] pairing", "Next steps:", "vrooli node join --control-plane-url"} {
		if !strings.Contains(out, want) {
			t.Fatalf("status --check output missing %q:\n%s", want, out)
		}
	}
}

func TestNodeStatusExpandsExplicitHomeStateDir(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, ".local", "state", "vrooli-bridge-agent")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "node-status.json"), []byte(`{"state":"starting"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &App{HomeDirFn: func() (string, error) { return home, nil }}
	ctx := &AppContext{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}, app: app}
	if err := app.runNodeCommand(ctx, []string{"status", "--state-dir", "~/.local/state/vrooli-bridge-agent"}); err != nil {
		t.Fatalf("node status with ~ state dir: %v", err)
	}
	out := ctx.Stdout.(*strings.Builder).String()
	if !strings.Contains(out, "Node state: starting") || !strings.Contains(out, "State dir: "+stateDir) {
		t.Fatalf("expanded state dir output = %s", out)
	}
}

func TestNodePlanRendersHumanAndJsonWithoutMutatingState(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	t.Setenv("BRIDGE_AGENT_STATE_DIR", stateDir)
	app := &App{HomeDirFn: func() (string, error) { return home, nil }}
	ctx := &AppContext{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}, app: app}
	args := []string{"plan", "--control-plane-url", "http://cp:18767", "--setup-profile", "minimal"}
	if err := app.runNodeCommand(ctx, args); err != nil {
		t.Fatalf("node plan: %v", err)
	}
	out := ctx.Stdout.(*strings.Builder).String()
	for _, want := range []string{
		"Platform:", "(supported)", "Setup profile: minimal", "first computer may=full-control", "onboarding=none",
		"Pairing: mode=request-approval", "Service: ", "Steps:", "Prerequisites:", "State dir: " + stateDir,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("plan output missing %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("node plan created state directory: %v", err)
	}

	ctx.Stdout = &strings.Builder{}
	if err := app.runNodeCommand(ctx, append([]string{"plan", "--json"}, args[1:]...)); err != nil {
		t.Fatalf("node plan --json: %v", err)
	}
	var plan nodebootstrap.NodePlan
	if err := json.Unmarshal([]byte(ctx.Stdout.(*strings.Builder).String()), &plan); err != nil {
		t.Fatalf("decode plan json: %v", err)
	}
	if plan.Version != nodebootstrap.NodePlanVersion || plan.Profile == nil || plan.Profile.Name != "minimal" || len(plan.Steps) == 0 {
		t.Fatalf("plan json = %+v", plan)
	}

	ctx.Stdout = &strings.Builder{}
	if err := app.runNodeCommand(ctx, []string{"plan", "--help"}); err != nil {
		t.Fatal(err)
	}
	if out := ctx.Stdout.(*strings.Builder).String(); !strings.Contains(out, "vrooli node plan") {
		t.Fatalf("plan help = %s", out)
	}
}

func TestNodeStatusRendersInstalledReleaseIdentity(t *testing.T) {
	home := t.TempDir()
	stateDir := t.TempDir()
	t.Setenv("BRIDGE_AGENT_STATE_DIR", stateDir)
	if err := os.MkdirAll(filepath.Join(home, ".vrooli"), 0o700); err != nil {
		t.Fatal(err)
	}
	receipt := `{"schema_version":1,"version":"v0.0.0-edge.0123456789ab","channel":"edge","revision":"abcdef0123456789abcdef0123456789abcdef01","dirty":false,"installed_at":"2026-12-17T00:00:00Z","install_dir":"` + filepath.Join(home, ".vrooli", "bin") + `","binary_path":"` + filepath.Join(home, ".vrooli", "bin", "vrooli") + `"}`
	if err := os.WriteFile(filepath.Join(home, ".vrooli", "release-receipt.json"), []byte(receipt), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "node-status.json"), []byte(`{"state":"connected","node_id":"node-1","updated_unix":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &App{HomeDirFn: func() (string, error) { return home, nil }}
	ctx := &AppContext{Stdout: &strings.Builder{}, Stderr: &strings.Builder{}, app: app}
	if err := app.runNodeCommand(ctx, []string{"status"}); err != nil {
		t.Fatalf("node status: %v", err)
	}
	out := ctx.Stdout.(*strings.Builder).String()
	for _, want := range []string{
		"Installed release: v0.0.0-edge.0123456789ab (edge, revision abcdef012345)",
		"[ok] release: installed release v0.0.0-edge.0123456789ab (edge, revision abcdef012345)",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("status output missing %q:\n%s", want, out)
		}
	}
}
