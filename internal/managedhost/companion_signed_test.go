package managedhost

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/releaseinstall"
)

type replayCommand struct {
	verb    string
	flags   []string
	desktop bool
	agent   string
}

type replayServiceRunner struct {
	present            bool
	args               []string
	running            bool
	failDesktopInstall bool
	commands           []replayCommand
}

func (r *replayServiceRunner) unitPath(agent string) string {
	return filepath.Join(filepath.Dir(agent), "tasks", nodestate.AgentServiceName+".xml")
}

func (r *replayServiceRunner) Run(_ context.Context, name string, args []string) (BridgeAgentCommandResult, error) {
	if len(args) < 2 || args[0] != "service" {
		return BridgeAgentCommandResult{ExitCode: 1}, nil
	}
	verb, flags := args[1], append([]string(nil), args[2:]...)
	desktop := slices.Contains(flags, "--desktop-companion")
	r.commands = append(r.commands, replayCommand{verb: verb, flags: flags, desktop: desktop, agent: name})
	switch verb {
	case "status":
		configured := r.present && slices.Equal(flags, r.args)
		raw, _ := json.Marshal(agentServiceResult{
			Kind: "windows-task", UnitName: nodestate.AgentServiceName, UnitPath: r.unitPath(name),
			Installed: r.present, Configured: configured, Enabled: r.present, Running: r.present && r.running,
			Detail: strings.Join(args, " "),
		})
		return BridgeAgentCommandResult{Stdout: string(raw)}, nil
	case "install":
		if r.present && !slices.Equal(flags, r.args) {
			return BridgeAgentCommandResult{ExitCode: 1, Stderr: "a different task definition is already present"}, nil
		}
		if r.failDesktopInstall && desktop {
			r.failDesktopInstall = false
			return BridgeAgentCommandResult{ExitCode: 1, Stderr: "simulated install failure"}, nil
		}
		if !r.present {
			r.present = true
			r.args = append([]string(nil), flags...)
		}
		r.running = true
		raw, _ := json.Marshal(agentServiceResult{
			Kind: "windows-task", UnitName: nodestate.AgentServiceName, UnitPath: r.unitPath(name),
			Installed: true, Configured: true, Enabled: true, Running: true,
		})
		return BridgeAgentCommandResult{Stdout: string(raw)}, nil
	case "uninstall":
		if !r.present {
			return BridgeAgentCommandResult{Stdout: `{"removed":false}`}, nil
		}
		if !slices.Equal(flags, r.args) {
			return BridgeAgentCommandResult{ExitCode: 1, Stderr: "task definition changed"}, nil
		}
		r.present, r.args, r.running = false, nil, false
		return BridgeAgentCommandResult{Stdout: `{"removed":true}`}, nil
	default:
		return BridgeAgentCommandResult{ExitCode: 1}, nil
	}
}

func writeReplayNodeStatus(t *testing.T, stateDir, nodeID, controllerURL string) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"version": nodestate.StatusVersion, "node_id": nodeID,
		"control_plane_url": controllerURL, "state": nodestate.StateConnected,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nodestate.FilePath(stateDir), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func rewriteJoinController(t *testing.T, stateDir, controllerURL string) {
	t.Helper()
	path := filepath.Join(stateDir, "join-config.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	record["control_plane_url"] = controllerURL
	updated, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, updated, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestApprovedFullSetupCompanionReplayCheckOptInOffDenyAndRollback(t *testing.T) {
	ctx := t.Context()
	f := newReconnectFixture(t, true)
	identity := f.fullIdentity()
	f.rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
		return identity, true, nil
	}
	runner := &replayServiceRunner{}
	f.rt.Run = runner.Run
	originalAgent, err := os.ReadFile(f.agent)
	if err != nil {
		t.Fatal(err)
	}

	if handled, err := ReconnectApprovedManagedAgent(ctx, f.rt, "https://desk.example.test"); err != nil || !handled {
		t.Fatalf("approved reconnect = %v, %v", handled, err)
	}
	if !runner.present || slices.Contains(runner.args, "--desktop-companion") {
		t.Fatalf("registered task args = %v", runner.args)
	}
	writeReplayNodeStatus(t, f.stateDir, "node-1", "https://desk.example.test")

	// Check: the approved registration is observed through only the verified agent.
	before := len(runner.commands)
	checked, err := InspectBridgeAgentCompanion(ctx, f.rt)
	if err != nil || !checked.Installed || !checked.Configured || !checked.Running || checked.OptedIn || !checked.UserScoped {
		t.Fatalf("check = %+v, %v", checked, err)
	}
	for _, command := range runner.commands[before:] {
		if command.agent != f.agent || command.verb != "status" {
			t.Fatalf("check command = %+v", command)
		}
	}

	// Opt-in: exact prior task is removed, then installed with the companion opt-in.
	before = len(runner.commands)
	enabled, err := ReconcileBridgeAgentCompanion(ctx, f.rt, true)
	if err != nil || !enabled.Installed || !enabled.Configured || !enabled.Running || !enabled.OptedIn {
		t.Fatalf("opt-in = %+v, %v", enabled, err)
	}
	if !slices.Contains(runner.args, "--desktop-companion") {
		t.Fatalf("opt-in task args = %v", runner.args)
	}
	for _, unwanted := range []string{"--system-service", "--capabilities"} {
		if slices.Contains(runner.args, unwanted) {
			t.Fatalf("opt-in task args contain %q: %v", unwanted, runner.args)
		}
	}
	commands := runner.commands[before:]
	if len(commands) < 4 {
		t.Fatalf("opt-in commands = %+v", commands)
	}
	removed := slices.IndexFunc(commands, func(c replayCommand) bool { return c.verb == "uninstall" })
	added := slices.IndexFunc(commands, func(c replayCommand) bool { return c.verb == "install" })
	if removed < 0 || added < 0 || removed > added {
		t.Fatalf("opt-in command order = %+v", commands)
	}
	for _, command := range commands {
		if command.agent != f.agent {
			t.Fatalf("opt-in used unverified agent %q: %+v", command.agent, command)
		}
	}
	if commands[removed].desktop {
		t.Fatalf("opt-in removed the wrong prior definition: %+v", commands[removed])
	}
	if !commands[added].desktop {
		t.Fatalf("opt-in install missed companion: %+v", commands[added])
	}

	// Off: removes the companion definition, installs the inventory definition.
	before = len(runner.commands)
	disabled, err := ReconcileBridgeAgentCompanion(ctx, f.rt, false)
	if err != nil || !disabled.Installed || !disabled.Configured || !disabled.Running || disabled.OptedIn {
		t.Fatalf("off = %+v, %v", disabled, err)
	}
	if slices.Contains(runner.args, "--desktop-companion") {
		t.Fatalf("off task args = %v", runner.args)
	}
	commands = runner.commands[before:]
	if len(commands) < 4 || !commands[slices.IndexFunc(commands, func(c replayCommand) bool { return c.verb == "uninstall" })].desktop {
		t.Fatalf("off commands = %+v", commands)
	}

	// Wrong controller: node status mismatch denies before any service command.
	rewriteJoinController(t, f.stateDir, "https://other.example.test")
	before = len(runner.commands)
	if _, err := InspectBridgeAgentCompanion(ctx, f.rt); err == nil || !strings.Contains(err.Error(), "controller") {
		t.Fatalf("wrong controller check error = %v", err)
	}
	if _, err := ReconcileBridgeAgentCompanion(ctx, f.rt, true); err == nil || !strings.Contains(err.Error(), "controller") {
		t.Fatalf("wrong controller opt-in error = %v", err)
	}
	if len(runner.commands) != before {
		t.Fatalf("wrong controller ran service commands: %+v", runner.commands[before:])
	}
	// Without node status, the changed saved controller still cannot uninstall or replace the task.
	if err := os.Remove(nodestate.FilePath(f.stateDir)); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectBridgeAgentCompanion(ctx, f.rt); err != nil {
		t.Fatalf("controller mismatch should remain observable: %v", err)
	}
	before = len(runner.commands)
	if _, err := ReconcileBridgeAgentCompanion(ctx, f.rt, true); err == nil || !strings.Contains(err.Error(), "differs") {
		t.Fatalf("changed task reconcile error = %v", err)
	}
	for _, command := range runner.commands[before:] {
		if command.verb != "status" {
			t.Fatalf("changed task was mutated: %+v", command)
		}
	}
	if !runner.present || slices.Contains(runner.args, "--desktop-companion") {
		t.Fatalf("changed controller damaged retained task = %v", runner.args)
	}
	rewriteJoinController(t, f.stateDir, "https://desk.example.test")
	writeReplayNodeStatus(t, f.stateDir, "node-1", "https://desk.example.test")

	// Tampered agent bytes are refused even when a stale proof seam still reports the identity.
	if err := os.WriteFile(f.agent, []byte("tampered agent"), 0o700); err != nil {
		t.Fatal(err)
	}
	before = len(runner.commands)
	if _, err := InspectBridgeAgentCompanion(ctx, f.rt); err == nil || !strings.Contains(err.Error(), "differs from the signed release") {
		t.Fatalf("tampered agent check error = %v", err)
	}
	if _, err := ReconcileBridgeAgentCompanion(ctx, f.rt, false); err == nil || !strings.Contains(err.Error(), "differs from the signed release") {
		t.Fatalf("tampered agent off error = %v", err)
	}
	if len(runner.commands) != before {
		t.Fatalf("tampered agent ran service commands: %+v", runner.commands[before:])
	}
	if err := os.WriteFile(f.agent, originalAgent, 0o700); err != nil {
		t.Fatal(err)
	}

	// Proof failure (for example a damaged companion in the signed full setup proof)
	// is surfaced honestly and never falls back to an unverified agent.
	f.rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
		return releaseinstall.FullSetupRuntimeIdentity{}, false, errors.New("companion binary does not match the signed release")
	}
	before = len(runner.commands)
	if _, err := InspectBridgeAgentCompanion(ctx, f.rt); err == nil || !strings.Contains(err.Error(), "proof is unavailable") || !strings.Contains(err.Error(), "companion") {
		t.Fatalf("proof failure check error = %v", err)
	}
	if _, err := ReconcileBridgeAgentCompanion(ctx, f.rt, false); err == nil || !strings.Contains(err.Error(), "proof is unavailable") {
		t.Fatalf("proof failure off error = %v", err)
	}
	if len(runner.commands) != before {
		t.Fatalf("proof failure ran service commands: %+v", runner.commands[before:])
	}
	f.rt.VerifyFullSetup = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
		return identity, true, nil
	}

	// Failed settings reconcile restores and retains the previous verified service.
	runner.failDesktopInstall = true
	before = len(runner.commands)
	if _, err := ReconcileBridgeAgentCompanion(ctx, f.rt, true); err == nil || !strings.Contains(err.Error(), "previous setting was restored") {
		t.Fatalf("failed reconcile error = %v", err)
	}
	if !runner.present || slices.Contains(runner.args, "--desktop-companion") {
		t.Fatalf("previous service was not retained: present=%t args=%v", runner.present, runner.args)
	}
	after, err := InspectBridgeAgentCompanion(ctx, f.rt)
	if err != nil || !after.Installed || !after.Configured || !after.Running || after.OptedIn {
		t.Fatalf("retained service check = %+v, %v", after, err)
	}
	reconcileCommands := runner.commands[before:]
	verbs := make([]string, 0, len(reconcileCommands))
	for _, command := range reconcileCommands {
		verbs = append(verbs, command.verb)
	}
	if !slices.Contains(verbs, "uninstall") || !slices.Contains(verbs, "install") {
		t.Fatalf("failed reconcile commands = %+v", reconcileCommands)
	}
}

func TestCompanionEngineRefusesMinimalManagedConnectionWithoutRunningService(t *testing.T) {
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
	runner := &replayServiceRunner{}
	f.rt.Run = runner.Run
	if _, err := InspectBridgeAgentCompanion(t.Context(), f.rt); !errors.Is(err, ErrBridgeAgentManaged) {
		t.Fatalf("managed inspect error = %v", err)
	}
	if _, err := ReconcileBridgeAgentCompanion(t.Context(), f.rt, true); !errors.Is(err, ErrBridgeAgentManaged) {
		t.Fatalf("managed reconcile error = %v", err)
	}
	if len(runner.commands) != 0 {
		t.Fatalf("managed minimal ran service commands: %+v", runner.commands)
	}
}
