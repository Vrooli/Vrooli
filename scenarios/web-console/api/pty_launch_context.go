package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/envkit-go"
	"github.com/vrooli/vrooli/packages/capabilityprobe"
	"web-console/backends/claude"
	"web-console/backends/codex"
	"web-console/backends/grok"
	"web-console/internal/pty"
)

func sessionCodexSessionsDir(sessionID string) string {
	return codex.SessionsDirPath(resolveSessionStateRoot(), sessionID)
}

func sessionGrokSessionsDir(sessionID string) string {
	return grok.SessionsDirPath(resolveSessionStateRoot(), sessionID)
}

// prepareSessionEnvironment applies the same validated workspace and tool
// environment used by coding-agent launchers to Web Console shells. This keeps
// direct shortcuts such as `codex` from depending on the API service's launch
// directory or shell profile.
func prepareSessionEnvironment(base []string, workingDir string) ([]string, string, error) {
	context, err := cliutil.ResolveLaunchContext(cliutil.LaunchContextRequest{
		WorkingDir:  workingDir,
		Environment: base,
	})
	if err != nil {
		return nil, "", err
	}
	return cliutil.PrepareLaunchEnvironment(base, context), context.WorkingDir, nil
}

func sessionEnvironmentValue(environment []string, key string) string {
	prefix := key + "="
	for _, entry := range environment {
		if runtime.GOOS == "windows" && len(entry) >= len(prefix) && strings.EqualFold(entry[:len(prefix)], prefix) {
			return strings.TrimSpace(entry[len(prefix):])
		}
		if value, ok := strings.CutPrefix(entry, prefix); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// A pinned OpenCode wrapper may resolve its runtime via /usr/bin/env.
func terminalParentEnvironment(extra map[string]string) []string {
	if extra["WC_OPENCODE_BINARY"] != "" {
		return capabilityprobe.ManagedEnviron()
	}
	return os.Environ()
}

// A pane can receive these through its explicit launch overlay only.
// Inheriting a model source or delegation would reuse another pane's choice.
func paneOnlyEnvironment(name string) bool {
	switch name {
	case cliutil.CodingSessionKeyEnv, cliutil.ModelSourceEnvironment, cliutil.HumanOwnerDelegationEnv,
		"VROOLI_AGENT_IDENTITY_TOKEN", "WC_RESTART_SUMMARY", "WC_OPENCODE_BINARY",
		agentProcessSessionEnvKey, "WC_SESSION_STATE_ROOT", "WC_CODEX_SESSIONS_DIR":
		return true
	}
	return false
}

// A provider profile is operator configuration unless both the pane ID and
// the state root identify it as the private home of that specific pane.
func inheritedPaneHome(name, value string, env []string) bool {
	if name != "GROK_HOME" && name != "CODEX_HOME" {
		return false
	}
	id := sessionEnvironmentValue(env, agentProcessSessionEnvKey)
	root := sessionEnvironmentValue(env, "WC_SESSION_STATE_ROOT")
	if !validAgentHomeID(id) || !filepath.IsAbs(root) {
		return false
	}
	if name == "GROK_HOME" {
		return value == grok.SessionHomePath(root, id)
	}
	return value == codex.SessionHomePath(root, id)
}

func filterServiceEnv(env []string) []string {
	filtered := make([]string, 0, len(env))
	for _, entry := range env {
		name, value, ok := strings.Cut(entry, "=")
		if runtime.GOOS == "windows" {
			name = strings.ToUpper(name)
		}
		if ok && (!terminalInheritsEnv(name) || inheritedPaneHome(name, value, env)) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

// ensureTermEnv guarantees TERM=xterm-256color in the environment slice.
// The server's own TERM (which may be "dumb" or unset when launched via
// systemd/lifecycle) is irrelevant — the browser-side xterm.js emulator
// supports xterm-256color, and shell programs need this to emit colors.
func ensureTermEnv(env []string) []string {
	const want = "TERM=xterm-256color"
	for i, v := range env {
		if strings.HasPrefix(v, "TERM=") || runtime.GOOS == "windows" && len(v) >= 5 && strings.EqualFold(v[:5], "TERM=") {
			env[i] = want
			return env
		}
	}
	return append(env, want)
}

// serviceEnvVars lists environment variables that belong to the parent
// service process (web-console) and must not leak into terminal sessions.
// Without this filter, scenario CLIs (e.g. tunnel-manager) inherit
// web-console's API_PORT and connect to the wrong API.
//
// Vrooli lifecycle vars (VROOLI_LIFECYCLE_MANAGED, VROOLI_SCENARIO, etc.)
// are also stripped because the tmux server inherits them and the autoheal
// orphan checker then detects the tmux server as a Vrooli process. Since
// tmux is not tracked by the lifecycle system, it gets classified as an
// "orphan" and killed — destroying all persistent sessions.
//
// Host-terminal vars (TMUX, TMUX_PANE, TERM_PROGRAM, TERM_PROGRAM_VERSION)
// are stripped because web-console-api typically runs inside the user's own
// terminal (often tmux itself) and these would otherwise leak into every
// child shell. For the standard backend this is critical: leaving TMUX set
// makes programs like Claude Code think they're in tmux and emit tmux DCS
// passthrough escapes that nothing consumes, producing a silent hang before
// any UI is rendered. For the persistent backend this is a no-op because
// tmux re-sets TMUX/TMUX_PANE for each pane it spawns.
var serviceEnvVars = map[string]struct{}{
	"API_PORT":                 {},
	"API_BASE_URL":             {},
	"API_BASE":                 {},
	"UI_PORT":                  {},
	"WS_PORT":                  {},
	"VITE_API_BASE_URL":        {},
	"VROOLI_LIFECYCLE_MANAGED": {},
	"VROOLI_SCENARIO":          {},
	"VROOLI_STEP":              {},
	"VROOLI_PHASE":             {},
	"LIFECYCLE_PHASE":          {},
	// Instance identity belongs to this web-console instance. A shell in a
	// presentation instance's terminal is not that instance, and a CLI that
	// inherits these would resolve storage as if it were.
	"VROOLI_VARIANT":             {},
	"VROOLI_STORAGE_NAMESPACE":   {},
	"VROOLI_RUNTIME_INSTANCE_ID": {},
	"VROOLI_RUNTIME_GENERATION":  {},
	"VROOLI_PROCESS_ID":          {},
	"TMUX":                       {},
	"TMUX_PANE":                  {},
	"TERM_PROGRAM":               {},
	"TERM_PROGRAM_VERSION":       {},
	// NO_COLOR belongs to the web-console host environment, not to the
	// interactive child. Keeping it would make color-aware CLI programs
	// suppress ANSI output even though the child is attached to a real PTY.
	"NO_COLOR": {},
}

// terminalInheritsEnv reports whether an operator terminal may inherit the
// named variable from the web-console service. A terminal shell is a process
// outside web-console, so the repository's envkit ForeignScenario boundary
// applies, the same one lifecycle uses for every process it starts outside a
// scenario. It drops relative identity (API_PORT, UI_PORT, SCENARIO_*,
// VROOLI_SCENARIO*), caller-session plumbing (TMUX, Claude Code and Codex
// session variables) and non-inheritable identity tokens. serviceEnvVars adds
// web-console's own extras, and ambientAgentEnv adds cli-core's agent-context
// keys. Per-session values (WC_WEB_CONSOLE_SESSION_ID, WC_SESSION_STATE_ROOT,
// a per-session CODEX_HOME) are applied after this filter.
func terminalInheritsEnv(name string) bool {
	if _, blocked := serviceEnvVars[name]; blocked || paneOnlyEnvironment(name) {
		return false
	}
	if _, agent := ambientAgentEnv[name]; agent {
		return false
	}
	return len(envkit.ForChild(envkit.Env{name + "=1"}, envkit.ForeignScenario)) == 1
}

// ambientAgentEnv is cli-core's canonical list of variables through which an
// enclosing coding-agent session changes CLI behaviour (CODEX_CI,
// CLAUDECODE, agent identity and session markers). The web-console service
// may itself be started from an agent session; an operator terminal must not
// inherit that session, or every caller detector misreads the operator as an
// agent. A coding agent launched inside a pane sets its own markers.
var ambientAgentEnv = func() map[string]struct{} {
	keys := map[string]struct{}{}
	for _, key := range cliutil.AmbientAgentEnvironment() {
		keys[key] = struct{}{}
	}
	return keys
}()

func applySessionEnv(base []string, extra map[string]string) []string {
	if len(extra) == 0 {
		return base
	}

	if runtime.GOOS == "windows" {
		// Resolve Path and PATH as one key before preparing launcher search paths.
		return foldConPTYEnvironment(base, extra)
	}
	applied := make([]string, 0, len(base)+len(extra))
	seen := make(map[string]struct{}, len(extra))
	for _, entry := range base {
		name, _, ok := strings.Cut(entry, "=")
		if !ok {
			applied = append(applied, entry)
			continue
		}
		if value, found := extra[name]; found {
			applied = append(applied, name+"="+value)
			seen[name] = struct{}{}
			continue
		}
		applied = append(applied, entry)
	}
	for name, value := range extra {
		if _, ok := seen[name]; ok {
			continue
		}
		applied = append(applied, name+"="+value)
	}
	return applied
}
func buildBaseSessionEnv(spec pty.LaunchSpec) []string {
	return applySessionEnv(
		ensureTermEnv(
			filterServiceEnv(
				claude.FilterEnv(terminalParentEnvironment(spec.Env)),
			),
		),
		spec.Env,
	)
}
