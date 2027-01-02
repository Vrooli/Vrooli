package managedhost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
)

type companionServiceRunner struct {
	installed bool
	optedIn   bool
	install   [][]string
	uninstall [][]string
}

func (f *companionServiceRunner) Run(_ context.Context, _ string, args []string) (BridgeAgentCommandResult, error) {
	joined := strings.Join(args, " ")
	switch {
	case strings.HasPrefix(joined, "service status"):
		configured := f.installed && f.optedIn == slices.Contains(args, "--desktop-companion")
		raw, _ := json.Marshal(map[string]any{
			"kind": "windows-task", "unit_name": nodestate.AgentServiceName,
			"installed": f.installed, "configured": configured, "enabled": f.installed, "running": f.installed,
			"detail": joined,
		})
		return BridgeAgentCommandResult{Stdout: string(raw)}, nil
	case strings.HasPrefix(joined, "service uninstall"):
		f.uninstall = append(f.uninstall, append([]string(nil), args...))
		if slices.Contains(args, "--desktop-companion") != f.optedIn {
			return BridgeAgentCommandResult{ExitCode: 1}, nil
		}
		f.installed = false
		return BridgeAgentCommandResult{Stdout: `{"removed":true}`}, nil
	case strings.HasPrefix(joined, "service install"):
		f.install = append(f.install, append([]string(nil), args...))
		f.installed = true
		f.optedIn = slices.Contains(args, "--desktop-companion")
		raw, _ := json.Marshal(map[string]any{
			"kind": "windows-task", "unit_name": nodestate.AgentServiceName,
			"installed": true, "configured": true, "enabled": true, "running": true,
		})
		return BridgeAgentCommandResult{Stdout: string(raw)}, nil
	default:
		return BridgeAgentCommandResult{ExitCode: 1}, nil
	}
}

func companionServiceFixture(t *testing.T, installed bool) (BridgeAgentRuntime, *companionServiceRunner) {
	t.Helper()
	home := t.TempDir()
	stateDir := nodestate.DefaultStateDir("windows", home, os.Getenv)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := nodebundle.Target{OS: "windows", Arch: "amd64"}
	cliName, bridgeName, agentName := nodebundle.Paths(target, false)
	binDir := nodebundle.RuntimeBinDir(home)
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	digest := func(path string) string {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		return hex.EncodeToString(sum[:])
	}
	var bridgeDigest, agentDigest string
	for _, name := range []string{cliName, bridgeName, agentName} {
		path := filepath.Join(binDir, name)
		if err := os.WriteFile(path, []byte("fixture"), 0o700); err != nil {
			t.Fatal(err)
		}
		switch name {
		case bridgeName:
			bridgeDigest = digest(path)
		case agentName:
			agentDigest = digest(path)
		}
	}
	if err := os.WriteFile(nodestate.NodeIDPath(stateDir), []byte("node-1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nodestate.ControlPlaneKeyPath(stateDir), []byte("controller-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := nodestate.LimitAccess(stateDir, nodestate.LevelLook, "operator", time.Now()); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"version": joinIntentVersion, "control_plane_url": "https://desk.example.test",
		"service_user": "operator", "work_dir": home, "setup_profile": "development",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "join-config.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	identity := releaseinstall.FullSetupRuntimeIdentity{
		Version: "v1.2.3", Revision: strings.Repeat("a", 40), Channel: releaseinstall.ChannelRelease,
		Profile: "development", Publisher: "sha256:" + strings.Repeat("b", 64),
		ManifestSHA256: strings.Repeat("c", 64), Target: target,
		InstallDir: binDir, SourceRoot: home,
		BinaryPath: filepath.Join(binDir, cliName), BridgePath: filepath.Join(binDir, bridgeName), AgentPath: filepath.Join(binDir, agentName),
		AgentSHA256: agentDigest, BridgeSHA256: bridgeDigest,
	}
	runner := &companionServiceRunner{installed: installed}
	rt := BridgeAgentRuntime{
		Home: home, StateDir: stateDir, GOOS: "windows", GOARCH: "amd64",
		Run: runner.Run, User: func() string { return "operator" },
		VerifyFullSetup: func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
			return identity, true, nil
		},
	}
	return rt, runner
}

func TestBridgeAgentCompanionReconcilesOnlyExistingUserService(t *testing.T) {
	rt, runner := companionServiceFixture(t, true)
	before, err := InspectBridgeAgentCompanion(t.Context(), rt)
	if err != nil || !before.Installed || !before.Running || before.OptedIn || !before.UserScoped {
		t.Fatalf("inspect = %+v, %v", before, err)
	}
	enabled, err := ReconcileBridgeAgentCompanion(t.Context(), rt, true)
	if err != nil || !enabled.OptedIn || !enabled.Running || len(runner.install) != 1 {
		t.Fatalf("enable = %+v install=%v err=%v", enabled, runner.install, err)
	}
	if !slices.Contains(runner.install[0], "--desktop-companion") || slices.Contains(runner.install[0], "--system-service") {
		t.Fatalf("enable argv = %v", runner.install[0])
	}
	if len(runner.uninstall) != 1 || slices.Contains(runner.uninstall[0], "--desktop-companion") {
		t.Fatalf("enable removed with the observed definition: %v", runner.uninstall)
	}
	disabled, err := ReconcileBridgeAgentCompanion(t.Context(), rt, false)
	if err != nil || disabled.OptedIn || len(runner.install) != 2 || slices.Contains(runner.install[1], "--desktop-companion") {
		t.Fatalf("disable = %+v install=%v err=%v", disabled, runner.install, err)
	}
	if len(runner.uninstall) != 2 || !slices.Contains(runner.uninstall[1], "--desktop-companion") {
		t.Fatalf("disable removed with the observed definition: %v", runner.uninstall)
	}
}

func TestBridgeAgentCompanionRejectsManagedMissingAndAmbientOptIn(t *testing.T) {
	rt, runner := companionServiceFixture(t, false)
	if _, err := ReconcileBridgeAgentCompanion(t.Context(), rt, true); err == nil || len(runner.install) != 0 {
		t.Fatalf("created a missing service: install=%v err=%v", runner.install, err)
	}
	rt.GOOS = "linux"
	if _, err := InspectBridgeAgentCompanion(t.Context(), rt); err == nil {
		t.Fatal("accepted a non-Windows host")
	}
}

func TestReconnectApprovedManagedAgentIsTruthfulOnNonWindowsAndUnmanagedWindows(t *testing.T) {
	rt, _ := companionServiceFixture(t, true)
	rt.GOOS = "linux"
	if handled, err := ReconnectApprovedManagedAgent(t.Context(), rt, "https://desk.example.test"); err != nil || handled {
		t.Fatalf("non-Windows reconnect = %v, %v", handled, err)
	}
	rt.GOOS = "windows"
	rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
		return releaseinstall.FullSetupRuntimeIdentity{}, false, nil
	}
	if handled, err := ReconnectApprovedManagedAgent(t.Context(), rt, "https://desk.example.test"); err == nil || !handled {
		t.Fatalf("unmanaged Windows reconnect = %v, %v; want handled error", handled, err)
	}
}

func TestBridgeAgentArgsKeepsPrivateTLSForAPairedWindowsService(t *testing.T) {
	const direct = "https://192.168.1.20:18767"
	for _, tt := range []struct {
		os, node, url string
		want          bool
	}{
		{"windows", "paired", direct, true},
		{"windows", "", direct, false},
		{"linux", "paired", direct, false},
		{"windows", "paired", "http://192.168.1.20:18767", false},
		{"windows", "paired", "https://bridge.example.org:18767", false},
	} {
		got := bridgeAgentArgs(BridgeAgentRuntime{GOOS: tt.os}, bridgeJoinIntent{ControlPlaneURL: tt.url}, tt.node, "", false)
		if slices.Contains(got, "--lan-tls") != tt.want {
			t.Errorf("%+v produced %q", tt, got)
		}
	}
}
