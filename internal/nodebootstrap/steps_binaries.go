package nodebootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (e *Engine) stepBuildAgent(ctx context.Context) (stepResult, error) {
	if e.agentBin != "" {
		if !isExecutable(e.agentBin, e.goos) {
			return stepResult{}, failf(1, "--agent-bin %s is not executable", e.agentBin)
		}
		return skip(fmt.Sprintf("received prebuilt %s; no node-side build", e.agentBin)), nil
	}
	if _, found := e.lookPath("go"); !found {
		return stepResult{}, failf(1, "go is required to build the node-agent")
	}
	binDir := filepath.Join(e.stateDir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		return stepResult{}, failf(1, "create bootstrap bin directory: %v", err)
	}
	out := filepath.Join(binDir, executableName("vrooli-bridge-agent", e.goos))
	moduleDir := filepath.Join(e.opts.CheckoutDir, "scenarios", "vrooli-bridge", "agent")
	env := []string{"CGO_ENABLED=0", "GOWORK=off"}
	result, err := e.runCombined(ctx, "go", []string{"build", "-trimpath", "-o", out, "."}, moduleDir, env, nil)
	e.writeLog(result)
	if err != nil || result.ExitCode != 0 || !isExecutable(out, e.goos) {
		code := result.ExitCode
		if code == 0 {
			code = 1
		}
		return stepResult{}, failf(1, "node-agent build failed (exit %d)", code)
	}
	e.agentBin = out
	return ok("built " + out), nil
}

func (e *Engine) stepInstallStableAgent(_ context.Context) (stepResult, error) {
	if e.goos == "windows" {
		return skip("Windows uses the installed agent path directly"), nil
	}
	destination := filepath.Join(e.home, ".local", "bin", "vrooli-bridge-agent")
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
	if _, found := e.lookPath("go"); !found {
		return stepResult{}, failf(1, "go is required to build the vrooli-bridge CLI")
	}
	binDir := filepath.Join(e.stateDir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		return stepResult{}, failf(1, "create bootstrap bin directory: %v", err)
	}
	out := filepath.Join(binDir, executableName("vrooli-bridge", e.goos))
	moduleDir := filepath.Join(e.opts.CheckoutDir, "scenarios", "vrooli-bridge", "cli")
	env := []string{"CGO_ENABLED=0", "GOWORK=off"}
	result, err := e.runCombined(ctx, "go", []string{"build", "-trimpath", "-o", out, "."}, moduleDir, env, nil)
	e.writeLog(result)
	if err != nil || result.ExitCode != 0 || !isExecutable(out, e.goos) {
		code := result.ExitCode
		if code == 0 {
			code = 1
		}
		return stepResult{}, failf(1, "Bridge CLI build failed (exit %d)", code)
	}
	e.bridgeCLI = out
	return ok("built " + out), nil
}

func (e *Engine) stepNodeKey(ctx context.Context) (stepResult, error) {
	if e.agentBin == "" {
		return stepResult{}, failf(1, "no node-agent binary is available")
	}
	result, err := e.runCapture(ctx, e.agentBin, []string{"--print-public-key", "--state-dir", e.stateDir})
	if err != nil || result.ExitCode != 0 {
		return stepResult{}, failf(1, "agent failed to produce a public key")
	}
	publicKey := strings.TrimSpace(result.Stdout)
	if publicKey == "" {
		return stepResult{}, failf(1, "agent produced no public key")
	}
	e.nodePublicKey = publicKey
	return ok(fmt.Sprintf("node public key ready (fingerprint %s)", shortHash(publicKey, 16))), nil
}

func (e *Engine) stepPairRedeem(ctx context.Context) (stepResult, error) {
	pinPath := filepath.Join(e.stateDir, "control_plane.pub")
	nodeIDPath := filepath.Join(e.stateDir, "node_id")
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
		result, err := e.streamCommand(ctx, e.agentBin, args)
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
	result, err := e.runCombined(ctx, e.bridgeCLI, args, "", env, nil)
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
	pinPath := filepath.Join(e.stateDir, "control_plane.pub")
	if !fileNonEmpty(pinPath) {
		return stepResult{}, failf(1, "pinned control-plane key missing at %s (the agent refuses to start without it)", pinPath)
	}
	if e.nodeID == "" {
		e.nodeID = readTrim(filepath.Join(e.stateDir, "node_id"))
	}
	if e.nodeID == "" {
		return stepResult{}, failf(1, "no recorded node id at %s", filepath.Join(e.stateDir, "node_id"))
	}
	return ok("pinned key present, node " + e.nodeID), nil
}
