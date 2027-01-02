package managedhost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
)

type reconnectRunner struct {
	status      agentServiceResult
	installArgs [][]string
	statusArgs  [][]string
	names       []string
	statusErr   error
	installErr  error
}

func (r *reconnectRunner) Run(_ context.Context, name string, args []string) (BridgeAgentCommandResult, error) {
	r.names = append(r.names, name)
	joined := strings.Join(args, " ")
	switch {
	case strings.HasPrefix(joined, "service status"):
		r.statusArgs = append(r.statusArgs, append([]string(nil), args...))
		if r.statusErr != nil {
			return BridgeAgentCommandResult{}, r.statusErr
		}
		raw, _ := json.Marshal(r.status)
		return BridgeAgentCommandResult{Stdout: string(raw)}, nil
	case strings.HasPrefix(joined, "service install"):
		r.installArgs = append(r.installArgs, append([]string(nil), args...))
		if r.installErr != nil {
			return BridgeAgentCommandResult{}, r.installErr
		}
		raw, _ := json.Marshal(agentServiceResult{
			Kind: "windows-task", UnitName: nodestate.AgentServiceName,
			UnitPath:  filepath.Join(filepath.Dir(name), "tasks", nodestate.AgentServiceName+".xml"),
			Installed: true, Configured: true, Enabled: true, Running: true,
		})
		return BridgeAgentCommandResult{Stdout: string(raw)}, nil
	default:
		return BridgeAgentCommandResult{ExitCode: 1}, nil
	}
}

type reconnectFixture struct {
	rt           BridgeAgentRuntime
	runner       *reconnectRunner
	home         string
	stateDir     string
	installDir   string
	sourceRoot   string
	cli          string
	bridge       string
	agent        string
	agentDigest  string
	bridgeDigest string
	target       nodebundle.Target
}

func newReconnectFixture(t *testing.T, withLimit bool) *reconnectFixture {
	t.Helper()
	home := t.TempDir()
	target := nodebundle.Target{OS: "windows", Arch: "amd64"}
	stateDir := nodestate.DefaultStateDir("windows", home, os.Getenv)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nodestate.NodeIDPath(stateDir), []byte("node-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nodestate.ControlPlaneKeyPath(stateDir), []byte("controller-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if withLimit {
		if err := nodestate.LimitAccess(stateDir, nodestate.LevelLook, "operator", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	installDir := filepath.Join(home, "Programs", "Vrooli")
	if err := os.MkdirAll(installDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cliName, bridgeName, agentName := nodebundle.Paths(target, false)
	cli, bridge, agent := filepath.Join(installDir, cliName), filepath.Join(installDir, bridgeName), filepath.Join(installDir, agentName)
	for _, path := range []string{cli, bridge, agent} {
		if err := os.WriteFile(path, []byte("fixture"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	digest := func(path string) string {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		return hex.EncodeToString(sum[:])
	}
	runner := &reconnectRunner{}
	rt := BridgeAgentRuntime{
		Home: home, GOOS: "windows", GOARCH: "amd64",
		Run: runner.Run, User: func() string { return "operator" },
	}
	return &reconnectFixture{
		rt: rt, runner: runner, home: home, stateDir: stateDir, installDir: installDir,
		sourceRoot: filepath.Join(home, "Vrooli"), cli: cli, bridge: bridge, agent: agent,
		agentDigest: digest(agent), bridgeDigest: digest(bridge), target: target,
	}
}

func (f *reconnectFixture) fullIdentity() releaseinstall.FullSetupRuntimeIdentity {
	return releaseinstall.FullSetupRuntimeIdentity{
		Version: "v1.2.3", Revision: strings.Repeat("a", 40), Channel: releaseinstall.ChannelRelease,
		Profile: "development", Publisher: "sha256:" + strings.Repeat("b", 64),
		ManifestSHA256: strings.Repeat("c", 64), Target: f.target,
		InstallDir: f.installDir, SourceRoot: f.sourceRoot,
		BinaryPath: f.cli, BridgePath: f.bridge, AgentPath: f.agent,
		AgentSHA256: f.agentDigest, BridgeSHA256: f.bridgeDigest,
	}
}

func TestReconnectApprovedFullSignedSetupRegistersUserServiceWithoutCompanion(t *testing.T) {
	f := newReconnectFixture(t, true)
	identity := f.fullIdentity()
	f.rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
		return identity, true, nil
	}
	handled, err := ReconnectApprovedManagedAgent(t.Context(), f.rt, "https://desk.example.test/")
	if err != nil || !handled {
		t.Fatalf("reconnect = %v, %v", handled, err)
	}
	if len(f.runner.statusArgs) != 1 || len(f.runner.installArgs) != 1 {
		t.Fatalf("status=%d install=%d", len(f.runner.statusArgs), len(f.runner.installArgs))
	}
	args := f.runner.installArgs[0]
	for _, want := range []string{
		"--control-plane-url", "https://desk.example.test",
		"--node-id", "node-1",
		"--state-dir", f.stateDir,
		"--work-dir", f.sourceRoot,
		"--vrooli-bin", f.cli,
		"--service-user", "operator",
	} {
		if !slices.Contains(args, want) {
			t.Fatalf("install args missing %q: %v", want, args)
		}
	}
	for _, unwanted := range []string{"--desktop-companion", "--system-service", "--capabilities"} {
		if slices.Contains(args, unwanted) {
			t.Fatalf("install args contain %q: %v", unwanted, args)
		}
	}
	if strings.HasPrefix(args[0], nodestate.ManagedConnectionPrefix) {
		t.Fatalf("full setup used managed prefix: %v", args)
	}
	if f.runner.names[0] != f.agent && f.runner.names[len(f.runner.names)-1] != f.agent {
		t.Fatalf("service command did not use signed agent %q: %v", f.agent, f.runner.names)
	}
	intent, found, err := readJoinIntent(f.stateDir)
	if err != nil || !found || intent.ControlPlaneURL != "https://desk.example.test" ||
		intent.ServiceUser != "operator" || intent.WorkDir != f.sourceRoot || intent.SetupProfile != "development" {
		t.Fatalf("join intent = %+v found=%v err=%v", intent, found, err)
	}
	// A second approved call sees the configured running service and does not reinstall.
	f.runner.status = agentServiceResult{Kind: "windows-task", UnitName: nodestate.AgentServiceName, Installed: true, Configured: true, Running: true}
	if handled, err := ReconnectApprovedManagedAgent(t.Context(), f.rt, "https://desk.example.test"); err != nil || !handled {
		t.Fatalf("second reconnect = %v, %v", handled, err)
	}
	if len(f.runner.installArgs) != 1 {
		t.Fatalf("reinstalled an existing matching service: %v", f.runner.installArgs)
	}
}

func TestReconnectApprovedFullSetupRefusesUnverifiedMissingConsentAndForeignService(t *testing.T) {
	t.Run("unverified full setup errors honestly", func(t *testing.T) {
		f := newReconnectFixture(t, true)
		f.rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
			return releaseinstall.FullSetupRuntimeIdentity{}, false, errors.New("signed proof conflict")
		}
		if handled, err := ReconnectApprovedManagedAgent(t.Context(), f.rt, "https://desk.example.test"); !handled || err == nil || len(f.runner.installArgs) != 0 {
			t.Fatalf("reconnect = %v, %v installs=%v", handled, err, f.runner.installArgs)
		}
	})
	t.Run("absent signed installation errors instead of connected", func(t *testing.T) {
		f := newReconnectFixture(t, true)
		f.rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
			return releaseinstall.FullSetupRuntimeIdentity{}, false, nil
		}
		if handled, err := ReconnectApprovedManagedAgent(t.Context(), f.rt, "https://desk.example.test"); !handled || err == nil || len(f.runner.installArgs) != 0 {
			t.Fatalf("reconnect = %v, %v installs=%v", handled, err, f.runner.installArgs)
		}
	})
	t.Run("missing look-only consent is refused", func(t *testing.T) {
		f := newReconnectFixture(t, false)
		identity := f.fullIdentity()
		f.rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
			return identity, true, nil
		}
		if handled, err := ReconnectApprovedManagedAgent(t.Context(), f.rt, "https://desk.example.test"); !handled || err == nil || len(f.runner.installArgs) != 0 {
			t.Fatalf("reconnect = %v, %v installs=%v", handled, err, f.runner.installArgs)
		}
	})
	t.Run("missing bridge executable is refused before service commands", func(t *testing.T) {
		f := newReconnectFixture(t, true)
		identity := f.fullIdentity()
		if err := os.Remove(f.bridge); err != nil {
			t.Fatal(err)
		}
		f.rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
			return identity, true, nil
		}
		if handled, err := ReconnectApprovedManagedAgent(t.Context(), f.rt, "https://desk.example.test"); !handled || err == nil || len(f.runner.statusArgs) != 0 || len(f.runner.installArgs) != 0 {
			t.Fatalf("reconnect = %v, %v status=%v installs=%v", handled, err, f.runner.statusArgs, f.runner.installArgs)
		}
	})
	t.Run("mismatched saved controller is refused", func(t *testing.T) {
		f := newReconnectFixture(t, true)
		if err := writeJoinIntent(f.stateDir, "https://other.example.test", "operator", f.sourceRoot, "development"); err != nil {
			t.Fatal(err)
		}
		identity := f.fullIdentity()
		f.rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
			return identity, true, nil
		}
		if handled, err := ReconnectApprovedManagedAgent(t.Context(), f.rt, "https://desk.example.test"); !handled || err == nil || len(f.runner.installArgs) != 0 {
			t.Fatalf("reconnect = %v, %v installs=%v", handled, err, f.runner.installArgs)
		}
	})
	t.Run("existing differing service is not overwritten", func(t *testing.T) {
		f := newReconnectFixture(t, true)
		identity := f.fullIdentity()
		f.rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
			return identity, true, nil
		}
		f.runner.status = agentServiceResult{Kind: "windows-task", UnitName: nodestate.AgentServiceName, Installed: true, Configured: false}
		if handled, err := ReconnectApprovedManagedAgent(t.Context(), f.rt, "https://desk.example.test"); !handled || err == nil || len(f.runner.installArgs) != 0 {
			t.Fatalf("reconnect = %v, %v installs=%v", handled, err, f.runner.installArgs)
		}
	})
	t.Run("install not running is an honest error", func(t *testing.T) {
		f := newReconnectFixture(t, true)
		identity := f.fullIdentity()
		f.rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
			return identity, true, nil
		}
		f.runner.installErr = errors.New("task registration failed")
		if handled, err := ReconnectApprovedManagedAgent(t.Context(), f.rt, "https://desk.example.test"); !handled || err == nil {
			t.Fatalf("reconnect = %v, %v", handled, err)
		}
	})
}

func TestReconnectApprovedMinimalManagedStaysInventoryOnly(t *testing.T) {
	f := newReconnectFixture(t, true)
	receipt := releaseinstall.Receipt{
		SchemaVersion: releaseinstall.ReceiptSchemaVersion,
		Version:       "v1.2.3", Revision: strings.Repeat("a", 40), Channel: releaseinstall.ChannelRelease,
		InstallDir: f.installDir, BinaryPath: f.cli, SetupProfile: "minimal",
		Runtime: &repocontract.InstalledRuntime{OS: "windows", Arch: "amd64", ManifestSHA256: strings.Repeat("c", 64)},
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	receiptPath := releaseinstall.ReceiptPath(f.home)
	if err := os.MkdirAll(filepath.Dir(receiptPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(receiptPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	f.rt.VerifyRuntime = func(context.Context, string) (releaseinstall.RuntimeIdentity, bool, error) {
		return releaseinstall.RuntimeIdentity{Receipt: receipt, AgentSHA256: f.agentDigest}, true, nil
	}
	f.runner.status = agentServiceResult{Kind: "windows-task", UnitName: nodestate.AgentServiceName, Installed: true, Configured: true, Running: true}
	handled, err := ReconnectApprovedManagedAgent(t.Context(), f.rt, "https://desk.example.test")
	if err != nil || !handled {
		t.Fatalf("reconnect = %v, %v", handled, err)
	}
	if len(f.runner.installArgs) != 0 || len(f.runner.statusArgs) != 1 {
		t.Fatalf("installs=%v status=%v", f.runner.installArgs, f.runner.statusArgs)
	}
	args := f.runner.statusArgs[0]
	if !slices.Contains(args, nodestate.ManagedConnectionPrefix+f.agentDigest) || slices.Contains(args, "--desktop-companion") {
		t.Fatalf("managed args = %v", args)
	}
	if f.runner.names[0] != f.agent {
		t.Fatalf("managed service did not use verified agent %q: %v", f.agent, f.runner.names)
	}
}
