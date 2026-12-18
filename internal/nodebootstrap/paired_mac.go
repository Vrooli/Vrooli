package nodebootstrap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/platform-go/nodestate"
)

func (e *Engine) installPairedMacApp(ctx context.Context) (string, error) {
	const executable = nodestate.BridgeAppExecutable
	const manifest = nodestate.BridgeAppManifest
	parent := filepath.Join(e.home, "Applications")
	if err := os.MkdirAll(parent, 0755); err != nil {
		return "", err
	}
	app := filepath.Join(parent, nodestate.BridgeAppName)
	info, err := os.Lstat(app)
	replace := err == nil
	if replace && (!info.IsDir() || readFileString(filepath.Join(app, manifest)) != nodestate.BridgeAppInfo) {
		return "", errors.New("preserving unmanaged Vrooli Bridge.app in Applications")
	}
	if !replace && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	stage, err := os.MkdirTemp(parent, ".bridge-install-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	pending := filepath.Join(stage, filepath.Base(app))
	if err := os.MkdirAll(filepath.Dir(filepath.Join(pending, executable)), 0755); err != nil {
		return "", err
	}
	if err := copyFile(e.agentBin, filepath.Join(pending, executable), 0700); err != nil {
		return "", err
	}
	if err := writeFile(filepath.Join(pending, manifest), nodestate.BridgeAppInfo, 0644); err != nil {
		return "", err
	}
	identity := e.rt.getenv("VROOLI_MAC_CODESIGN_IDENTITY")
	if identity == "" {
		identity = "-"
	} // Sign to Run Locally on a self-hosted Mac.
	for _, args := range [][]string{{"--force", "--sign", identity, "--timestamp=none", pending}, {"--verify", "--strict", pending}} {
		result, err := e.runCapture(ctx, "/usr/bin/codesign", args)
		if err != nil || result.ExitCode != 0 {
			return "", fmt.Errorf("sign and verify Vrooli Bridge.app (exit %d): %.180s", result.ExitCode, result.Stderr)
		}
	}
	backup := filepath.Join(parent, ".Vrooli Bridge.app.previous")
	if replace {
		if err := os.Rename(app, backup); err != nil {
			return "", err
		}
	}
	if err := os.Rename(pending, app); err != nil {
		if replace {
			return "", errors.Join(err, os.Rename(backup, app))
		}
		return "", err
	}
	if replace {
		if err := os.RemoveAll(backup); err != nil {
			return "", err
		}
	}
	return filepath.Join(app, executable), nil
}

// Let LaunchServices deliver macOS's Local Network prompt to the owner of
// the current login. Never change privacy settings or launch a second agent.
func (e *Engine) presentMacNetworkChoice(ctx context.Context) string {
	app := filepath.Clean(filepath.Join(e.agentBin, "../../.."))
	if app != filepath.Join(e.home, "Applications", nodestate.BridgeAppName) || e.nodeID == "" {
		return "no paired Bridge application"
	}
	result, err := e.runCapture(ctx, "/usr/bin/open", []string{"-n", "-a", app, "--args", "check-connection", e.stateDir, e.nodeID})
	if err != nil || result.ExitCode != 0 {
		return fmt.Sprintf("Local Network needs a GUI login (open exit %d)", result.ExitCode)
	}
	return "check Vrooli Bridge under System Settings > Privacy & Security > Local Network"
}
