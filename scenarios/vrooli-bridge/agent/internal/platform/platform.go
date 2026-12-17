// Package platform holds the node-agent's cross-platform abstractions so the
// single agent codebase runs on Linux, macOS, and Windows without Linux-only
// assumptions (OT-P0-007). Phase 0 ships the portable pieces every later phase
// builds on: the per-OS state directory and a typed identifier for the native
// service manager. The privileged-helper install adapters (systemd / launchd /
// Windows Task Scheduler S4U task) live behind ServiceManagerKind.
//
// Everything here uses shared platform state-dir resolution and the stdlib
// runtime rather than hardcoded paths or build-tagged files, so the package compiles
// and behaves identically across the CGO_ENABLED=0 cross-compile matrix.
package platform

import (
	"fmt"
	"os"
	"runtime"

	nodestate "github.com/vrooli/platform-go/nodestate"
)

// ServiceManagerKind names the platform-native background-service mechanism the
// agent installs itself under. The bootstrap (Phase 2) and the privileged
// provisioning helper (Phase 4) switch on this rather than scattering GOOS
// checks through the codebase.
type ServiceManagerKind string

const (
	ServiceManagerUnknown ServiceManagerKind = "unknown"
	ServiceManagerSystemd ServiceManagerKind = "systemd"      // Linux
	ServiceManagerLaunchd ServiceManagerKind = "launchd"      // macOS
	ServiceManagerWindows ServiceManagerKind = "windows-task" // Windows Task Scheduler S4U
)

// NativeServiceManager reports the service manager for the OS the agent is
// running on. It is deliberately a pure function of runtime.GOOS so tests are
// deterministic and cross-builds need no special casing.
func NativeServiceManager() ServiceManagerKind {
	switch runtime.GOOS {
	case "linux":
		return ServiceManagerSystemd
	case "darwin":
		return ServiceManagerLaunchd
	case "windows":
		return ServiceManagerWindows
	default:
		return ServiceManagerUnknown
	}
}

// StateDir returns the directory the agent persists its runtime state in
// (the Ed25519 credential, the pinned control-plane key, a small amount of
// run bookkeeping). It uses the shared per-user state root so foreground runs
// and bootstrap/service installs converge on the same location:
//
//	Linux:   $XDG_STATE_HOME/vrooli-bridge-agent  (~/.local/state/...)
//	macOS:   $XDG_STATE_HOME/vrooli-bridge-agent  (~/.local/state/...)
//	Windows: %LOCALAPPDATA%\Vrooli\Bridge\agent
//
// A BRIDGE_AGENT_STATE_DIR override takes precedence so a service install
// (which runs as a dedicated non-privileged user, DECISIONS.md) and tests can
// pin an explicit location. The directory is created (0o700) if missing —
// it holds secret key material.
func StateDir() (string, error) {
	if override := os.Getenv("BRIDGE_AGENT_STATE_DIR"); override != "" {
		return ensureDir(override)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve agent state dir: %w", err)
	}
	return ensureDir(nodestate.DefaultStateDir(runtime.GOOS, home, os.Getenv))
}

func ensureDir(path string) (string, error) {
	if err := os.MkdirAll(path, 0o700); err != nil { // #nosec G703 -- path is composed from the OS config directory and a fixed agent directory.
		return "", fmt.Errorf("create agent state dir %q: %w", path, err)
	}
	return path, nil
}
