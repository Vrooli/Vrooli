package vroolicli

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
)

func TestManagedRunnerOnlyAdvertisesItsOwnCommands(t *testing.T) {
	root := t.TempDir()
	t.Setenv(buildinfo.SourceRootEnvVar, root)
	t.Setenv(buildinfo.SourceRootFallbackEnvVar, root)
	t.Setenv("BRIDGE_AGENT_STATE_DIR", "")
	app := New(Config{
		ResolveSourceRootFn: func() (string, error) { return root, nil },
		HomeDirFn:           func() (string, error) { return root, nil },
		NewLoggerFn: func(rootcli.GlobalOptions, io.Writer) (*slog.Logger, func()) {
			return slog.Default(), func() {}
		},
	})
	for _, cmd := range []string{"--help", "node help", "node join --help", "node disconnect --help", "node limit"} {
		var out, stderr strings.Builder
		if code := app.RunManaged(strings.Fields(cmd), &out, &stderr); code != 0 || !strings.Contains(out.String(), "look-only") ||
			!strings.Contains(out.String(), "inventory") || strings.Contains(out.String(), "full-control") || strings.Contains(out.String(), "setup --") {
			t.Errorf("%s: %d %q %q", cmd, code, out.String(), stderr.String())
		}
	}
	for _, cmd := range []string{
		"setup --dry-run", "develop", "host repair", "node limit operate",
		"node --json limit full-control", "node status --state-dir elsewhere",
		"node join --state-dir=elsewhere", "node install-release", "release-authority init",
		"node disconnect --state-dir=elsewhere", "node disconnect --yes",
	} {
		var out, stderr strings.Builder
		if code := app.RunManaged(strings.Fields(cmd), &out, &stderr); code == 0 || stderr.Len() == 0 {
			t.Errorf("%s: %d %q %q", cmd, code, out.String(), stderr.String())
		}
	}
	t.Setenv("BRIDGE_AGENT_STATE_DIR", root)
	if app.RunManaged([]string{"node", "status"}, io.Discard, io.Discard) == 0 {
		t.Fatal("accepted an ambient state directory")
	}
}

func TestApprovedDisconnectRequiresExactReviewAndLocalPerson(t *testing.T) {
	home := t.TempDir()
	app := &App{HomeDirFn: func() (string, error) { return home, nil }}
	ctx := &AppContext{app: app, Stdout: io.Discard, Stderr: io.Discard}
	run := func(args ...string) string {
		t.Helper()
		err := app.runNodeCommand(ctx, append([]string{"disconnect"}, args...))
		if err == nil {
			t.Fatal("unexpected success")
		}
		return err.Error()
	}
	if !strings.Contains(run(), "installed Windows") {
		t.Fatal("allowed the source command")
	}
	original := callerIsAgent
	t.Cleanup(func() { callerIsAgent = original })
	callerIsAgent = func() string { return "test agent" }
	t.Setenv(nodestate.CarriedEnv, "")
	ctx.managed = true
	const flag = "--reviewed-sha256"
	sum := strings.Repeat("b", 64)
	for _, args := range [][]string{
		{"--yes"}, {flag}, {flag + "="}, {flag, "bogus"}, {flag, strings.ToUpper(sum)},
		{flag, strings.Repeat("z", 64)}, {flag, sum, flag, sum}, {flag, sum, "--yes"},
	} {
		if msg := run(args...); !strings.Contains(msg, "reviewed") {
			t.Fatalf("bad approval went beyond parsing: %v, %v", args, msg)
		}
	}
	if !strings.Contains(run(flag, sum), "test agent") {
		t.Fatal("agent approval was not refused")
	}
	t.Setenv(nodestate.CarriedEnv, "1")
	callerIsAgent = func() string { return "" }
	if !strings.Contains(run(flag+"="+sum), "another computer") {
		t.Fatal("remote approval was not refused")
	}
	t.Setenv(nodestate.CarriedEnv, "")
	if !strings.Contains(run(), "installed Windows") || !strings.Contains(run(flag, sum), "installed Windows") {
		t.Fatal("did not recheck the active runtime for preview and apply")
	}
}
