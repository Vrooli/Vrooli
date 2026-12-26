//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
)

// A long-lived tmux server keeps the environment it was born with, and every
// new session takes the server's global environment. REGRESSION 2026-11-08:
// the live console server, started 2026-09-02, handed every new operator pane
// web-console's own process identity (VROOLI_PROCESS_ID, the runtime instance,
// SCENARIO_NAME, LIFECYCLE_PHASE) and a Codex session's markers. The API start
// reconcile must clear everything an operator terminal must not inherit and
// leave ordinary variables alone.
func TestReconcileTmuxGlobalEnvironmentClearsWhatTerminalsMustNotInherit(t *testing.T) {
	requireTmux(t)
	if out, err := tmuxCmd("new-session", "-d", "-s", "wc-scrub-probe", "sleep 60").CombinedOutput(); err != nil {
		t.Fatalf("start isolated tmux server: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = tmuxCmd("kill-server").Run() })

	agentKeys := cliutil.AmbientAgentEnvironment()
	if len(agentKeys) < 2 {
		t.Fatalf("cli-core lists %d ambient agent keys", len(agentKeys))
	}
	cleared := append([]string{
		"VROOLI_PROCESS_ID",
		"VROOLI_RUNTIME_INSTANCE_ID",
		"VROOLI_RUNTIME_GENERATION",
		"VROOLI_SCENARIO_DIR",
		"SCENARIO_NAME",
		"SCENARIO_PATH",
		"LIFECYCLE_PHASE",
		"API_PORT",
		"CODEX_SESSION_ID",
		"CODEX_MANAGED_BY_NPM",
		"CLAUDE_CODE_ENTRYPOINT",
	}, agentKeys[:2]...)
	kept := []string{"WC_SCRUB_KEEP", "GOPATH", "LANG"}
	for _, key := range append(append([]string(nil), cleared...), kept...) {
		if out, err := tmuxCmd("set-environment", "-g", key, "1").CombinedOutput(); err != nil {
			t.Fatalf("seed %s: %v: %s", key, err, out)
		}
	}

	reconcileTmuxGlobalEnvironment()

	out, err := tmuxCmd("show-environment", "-g").Output()
	if err != nil {
		t.Fatalf("show-environment: %v", err)
	}
	global := "\n" + string(out)
	for _, key := range cleared {
		if strings.Contains(global, "\n"+key+"=") {
			t.Errorf("%s survived the reconcile in the tmux global environment", key)
		}
	}
	for _, key := range kept {
		if !strings.Contains(global, "\n"+key+"=1") {
			t.Errorf("the reconcile removed %s, which an operator terminal may inherit", key)
		}
	}
}

func TestReconcileTmuxGlobalEnvironmentWithoutAServerIsHarmless(t *testing.T) {
	requireTmux(t)
	reconcileTmuxGlobalEnvironment()
}

// The pane filter and the server reconcile share one rule, so a variable the
// filter drops can never reach a pane through the server's global environment.
func TestTerminalInheritsEnvFollowsTheForeignScenarioBoundary(t *testing.T) {
	for name, want := range map[string]bool{
		"HOME":                        true,
		"PATH":                        true,
		"GOPATH":                      true,
		"SCENARIO_NAME":               false,
		"VROOLI_SCENARIO_DIR":         false,
		"VROOLI_PROCESS_ID":           false,
		"LIFECYCLE_PHASE":             false,
		"UI_PORT":                     false,
		"CODEX_SESSION_ID":            false,
		"CODEX_CI":                    false,
		"VROOLI_AGENT_IDENTITY_TOKEN": false,
		"TMUX":                        false,
	} {
		if got := terminalInheritsEnv(name); got != want {
			t.Errorf("terminalInheritsEnv(%q) = %v, want %v", name, got, want)
		}
		filtered := filterServiceEnv([]string{name + "=x"})
		if (len(filtered) == 1) != want {
			t.Errorf("filterServiceEnv keeps %q = %v, want %v", name, len(filtered) == 1, want)
		}
	}
}

func TestReconcileTmuxSeparatesLegacyPaneFromOperatorSettings(t *testing.T) {
	requireTmux(t)
	dir, err := os.MkdirTemp("/tmp", "wc-env-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(dir) })
	socket := filepath.Join(dir, "tmux.sock")
	t.Setenv("WC_TMUX_SOCKET", socket)
	if resolveTmuxSocket() != socket {
		t.Fatal("expected fixture socket")
	}
	const pane = "wc-first"
	if err := tmuxCmd("new-session", "-d", "-s", pane, "sleep 60").Run(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tmuxCmd("kill-session", "-t", "="+pane).Run() })
	stale := map[string]string{
		"WC_WEB_CONSOLE_SESSION_ID": "first", "WC_SESSION_STATE_ROOT": "/fixture",
		"CODEX_HOME": "/fixture/codex/first", "WC_CODEX_SESSIONS_DIR": "/fixture/codex/first/sessions",
		"WC_OPENCODE_BINARY": "fixture-binary", cliutil.HumanOwnerDelegationEnv: "fixture-delegation",
		cliutil.ModelSourceEnvironment: "fixture-source", "VROOLI_CODING_SESSION_KEY": "fixture-session",
		"WC_RESTART_SUMMARY": "previous\nturn",
	}
	keep := map[string]string{"GROK_HOME": "/profiles/user", "OPENAI_API_KEY": "fixture-byok", "CLAUDE_CONFIG_DIR": "/profiles/claude"}
	for _, values := range []map[string]string{stale, keep} {
		for name, value := range values {
			if err := tmuxCmd("set-environment", "-g", name, value).Run(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tmuxCmd("set-environment", "-t", pane, cliutil.ModelSourceEnvironment, "bound-source").Run(); err != nil {
		t.Fatal(err)
	}
	reconcileTmuxGlobalEnvironment()
	out, err := tmuxCmd("show-environment", "-g").Output()
	if err != nil {
		t.Fatal(err)
	}
	entries := strings.Split(string(out), "\n")
	for key := range stale {
		if sessionEnvironmentValue(entries, key) != "" {
			t.Errorf("legacy pane variable %s survived globally", key)
		}
	}
	for key, value := range keep {
		if sessionEnvironmentValue(entries, key) != value {
			t.Errorf("operator %s changed", key)
		}
	}
	for name, value := range map[string]string{agentProcessSessionEnvKey: "second", "WC_SESSION_STATE_ROOT": "/fixture", "GROK_HOME": "/fixture/grok/second"} {
		if err := tmuxCmd("set-environment", "-g", name, value).Run(); err != nil {
			t.Fatal(err)
		}
	}
	reconcileTmuxGlobalEnvironment()
	out, err = tmuxCmd("show-environment", "-g").Output()
	if err != nil || sessionEnvironmentValue(strings.Split(string(out), "\n"), "GROK_HOME") != "" {
		t.Fatal("managed Grok home survived globally")
	}
	bound, err := tmuxCmd("show-environment", "-t", pane, cliutil.ModelSourceEnvironment).Output()
	if err != nil || strings.TrimSpace(string(bound)) != cliutil.ModelSourceEnvironment+"=bound-source" {
		t.Fatal("existing pane binding changed")
	}
}
