package nodebootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	nodestate "github.com/vrooli/platform-go/nodestate"
)

func (e *Engine) stepBuildAgent(ctx context.Context) (stepResult, error) {
	if e.agentBin != "" {
		if !isExecutable(e.agentBin, e.goos) {
			return stepResult{}, failf(1, "--agent-bin %s is not executable", e.agentBin)
		}
		return skip(fmt.Sprintf("received prebuilt %s; no node-side build", e.agentBin)), nil
	}
	_, _, agentName := e.bundlePaths()
	out, err := e.buildBridgeBinary(ctx, "node-agent", filepath.Join(e.opts.CheckoutDir, "scenarios", "vrooli-bridge", "agent"), agentName)
	if err != nil {
		return stepResult{}, err
	}
	e.agentBin = out
	return ok("built " + out), nil
}

func (e *Engine) stepInstallStableAgent(ctx context.Context) (stepResult, error) {
	if e.goos == platformWindows {
		return skip("Windows uses the installed agent path directly"), nil
	}
	if e.goos == platformDarwin && e.desktopEnabled() {
		path, err := e.installPairedMacApp(ctx)
		if err != nil {
			return stepResult{}, failf(1, "install Vrooli Bridge.app: %v", err)
		}
		e.agentBin = path
		return ok("signed paired-user Bridge installed at " + path), nil
	}
	_, _, agentName := e.bundlePaths()
	destination := filepath.Join(nodestate.LocalBinDir(e.home), agentName)
	if err := copyFile(e.agentBin, destination, 0o700); err != nil {
		return stepResult{}, failf(1, "install stable agent launcher: %v", err)
	}
	e.agentBin = destination
	return ok("typed helper launcher installed at " + destination), nil
}

func (e *Engine) stepBuildCLI(ctx context.Context) (stepResult, error) {
	if e.bridgeCLI != "" {
		if !isExecutable(e.bridgeCLI, e.goos) {
			return stepResult{}, failf(1, "--bridge-cli %s is not executable", e.bridgeCLI)
		}
		return skip(fmt.Sprintf("received prebuilt %s; no node-side build", e.bridgeCLI)), nil
	}
	_, bridgeName, _ := e.bundlePaths()
	out, err := e.buildBridgeBinary(ctx, "Bridge CLI", filepath.Join(e.opts.CheckoutDir, "scenarios", "vrooli-bridge", "cli"), bridgeName)
	if err != nil {
		return stepResult{}, err
	}
	e.bridgeCLI = out
	return ok("built " + out), nil
}

func (e *Engine) buildBridgeBinary(ctx context.Context, label, moduleDir, binaryName string) (string, error) {
	if _, found := e.lookPath("go"); !found {
		return "", failf(1, "go is required to build the %s", label)
	}
	binDir := filepath.Join(e.stateDir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		return "", failf(1, "create bootstrap bin directory: %v", err)
	}
	out := filepath.Join(binDir, binaryName)
	env := []string{"CGO_ENABLED=0", "GOWORK=off"}
	result, err := e.runCombined(ctx, "go", []string{"build", "-trimpath", "-o", out, "."}, moduleDir, env, nil)
	e.writeLog(result)
	if err != nil || result.ExitCode != 0 || !isExecutable(out, e.goos) {
		code := result.ExitCode
		if code == 0 {
			code = 1
		}
		return "", failf(1, "%s build failed (exit %d)", label, code)
	}
	return out, nil
}

func (e *Engine) stepNodeKey(ctx context.Context) (stepResult, error) {
	if e.agentBin == "" {
		return stepResult{}, failf(1, "no node-agent binary is available")
	}
	result, err := e.runCapture(ctx, e.agentBin, e.agentArguments([]string{"--print-public-key", "--state-dir", e.stateDir}))
	if err != nil {
		return stepResult{}, failf(1, "start node agent for pairing: %v", err)
	}
	if result.ExitCode != 0 {
		// This invocation only prints a public key. Never forward stdout.
		detail := strings.TrimSpace(result.Stderr)
		if detail == "" {
			detail = "no diagnostic from the node agent"
		}
		return stepResult{}, failf(1, "node agent identity check failed (exit %d): %.500s", result.ExitCode, detail)
	}
	publicKey := strings.TrimSpace(result.Stdout)
	if publicKey == "" {
		return stepResult{}, failf(1, "agent produced no public key")
	}
	e.nodePublicKey = publicKey
	return ok(fmt.Sprintf("node public key ready (fingerprint %s)", shortHash(publicKey, 16))), nil
}

func (e *Engine) stepPairRedeem(ctx context.Context) (stepResult, error) {
	pinPath := nodestate.ControlPlaneKeyPath(e.stateDir)
	nodeIDPath := nodestate.NodeIDPath(e.stateDir)
	if !e.opts.ReconcilePairing && fileNonEmpty(pinPath) && fileNonEmpty(nodeIDPath) {
		e.nodeID = readTrim(nodeIDPath)
		return skip("already paired as " + e.nodeID), nil
	}
	pairingCode := e.rt.getenv("BRIDGE_PAIRING_CODE")
	if pairingCode == "" {
		args := []string{"--pair-request", "--control-plane-url", e.opts.ControlPlaneURL, "--state-dir", e.stateDir}
		if e.opts.NodeName != "" {
			args = append(args, "--node-name", e.opts.NodeName)
		}
		if e.opts.Capabilities != "" {
			args = append(args, "--capabilities", e.opts.Capabilities)
		}
		result, err := e.streamCommand(ctx, e.agentBin, e.agentArguments(args))
		if err != nil || result.ExitCode != 0 {
			code := result.ExitCode
			if code == 0 {
				code = 1
			}
			return stepResult{}, failf(1, "pairing request failed (exit %d) — see output above; the node remains unpaired", code)
		}
		if !fileNonEmpty(nodeIDPath) {
			return stepResult{}, failf(1, "pairing request completed without a recorded node id")
		}
		if !fileNonEmpty(pinPath) {
			return stepResult{}, failf(1, "pairing request completed without a pinned control-plane key")
		}
		e.nodeID = readTrim(nodeIDPath)
		if e.nodeID == "" {
			return stepResult{}, failf(1, "pairing request recorded an empty node id")
		}
		return ok("paired as " + e.nodeID + " (owner-approved request)"), nil
	}
	args := []string{
		"--api-base", e.opts.ControlPlaneURL, "pair", "redeem",
		"--public-key", e.nodePublicKey, "--name", e.opts.NodeName,
		"--os", e.goos, "--arch", e.goarch, "--state-dir", e.stateDir, "--json",
	}
	if e.opts.Capabilities != "" {
		args = append(args, "--capabilities", e.opts.Capabilities)
	}
	env := []string{"BRIDGE_PAIRING_CODE=" + pairingCode}
	result, err := e.runCaptureEnv(ctx, e.bridgeCLI, args, env)
	if err != nil || result.ExitCode != 0 {
		code := result.ExitCode
		if code == 0 {
			code = 1
		}
		e.writeLog(result)
		if code == ExitPairing {
			codeFingerprint := shortHash(pairingCode, 12)
			return stepResult{}, failf(ExitPairing, "pairing code rejected (invalid/expired/already used; code hash prefix %s, length %d) — issue a fresh code and re-run: nothing was spent on this node", codeFingerprint, len(pairingCode))
		}
		return stepResult{}, failf(1, "redeem failed (exit %d) — see error above", code)
	}
	var decoded struct {
		NodeID string `json:"node_id"`
	}
	if err := json.Unmarshal([]byte(result.Stdout), &decoded); err != nil || strings.TrimSpace(decoded.NodeID) == "" {
		return stepResult{}, failf(1, "redeem returned no node id")
	}
	e.nodeID = strings.TrimSpace(decoded.NodeID)
	if err := writeFile(nodeIDPath, e.nodeID, 0o600); err != nil {
		return stepResult{}, failf(1, "record node id: %v", err)
	}
	return ok("paired as " + e.nodeID), nil
}

func (e *Engine) stepPinVerify(_ context.Context) (stepResult, error) {
	pinPath := nodestate.ControlPlaneKeyPath(e.stateDir)
	if !fileNonEmpty(pinPath) {
		return stepResult{}, failf(1, "pinned control-plane key missing at %s (the agent refuses to start without it)", pinPath)
	}
	if e.nodeID == "" {
		e.nodeID = readTrim(nodestate.NodeIDPath(e.stateDir))
	}
	if e.nodeID == "" {
		return stepResult{}, failf(1, "no recorded node id at %s", nodestate.NodeIDPath(e.stateDir))
	}
	return ok("pinned key present, node " + e.nodeID), nil
}
