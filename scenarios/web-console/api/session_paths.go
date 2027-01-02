package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/storage"
)

// ensureDir mkdirs path (recursive) and returns it. On failure, returns
// the original path unchanged — callers tolerate non-existent dirs.
func ensureDir(path string) string {
	if path == "" {
		return path
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return path
	}
	return path
}

// resolveSessionStateRoot returns the root directory for session-scoped state
// such as per-session CODEX_HOME directories. Tests override this path to keep
// recovery/tailer runs from reading or deleting the live app's session state.
func resolveSessionStateRoot() string {
	if root := strings.TrimSpace(getEnvOrDefault("WC_SESSION_STATE_ROOT", "")); root != "" {
		root = filepath.Clean(root)
		// An explicit root can still name the shared live session root (a test or
		// an operator override). A non-live variant must derive a private child
		// from it or it can read the operator's tmux sessions and agent homes even
		// when its SQLite database is correctly namespaced. Without an explicit
		// root, the storage resolver below already gives a variant its own state
		// directory.
		if variant := strings.TrimSpace(os.Getenv(storage.EnvVariant)); variant != "" && variant != "live" {
			return ensureDir(filepath.Join(root, "variants", variant))
		}
		return ensureDir(root)
	}
	return mustResolveScenarioStorageDir(storage.ClassState, "sessions")
}

func validAgentHomeID(id string) bool {
	return id != "." && filepath.IsLocal(id) && filepath.Base(id) == id && !strings.ContainsAny(id, `/\`)
}

// removeSessionAgentHomes removes only session-scoped homes and bindings for
// one validated session identifier. Shared user homes are never traversed.
func removeSessionAgentHomes(sessionID string) error {
	if !validAgentHomeID(sessionID) {
		return os.ErrInvalid
	}
	var firstErr error
	for _, agent := range []string{"codex", "grok", "codex-bindings", "claude-bindings"} {
		path := filepath.Join(resolveSessionStateRoot(), agent, sessionID)
		if err := os.RemoveAll(path); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
