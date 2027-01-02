package main

import (
	"os"
	"path/filepath"
	"testing"

	sessionsH "web-console/handlers/sessions"
	"web-console/internal/pty"
	"web-console/internal/ptyfake"
)

func TestDesktopDirectAgentTranscriptHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("WC_SESSION_STATE_ROOT", filepath.Join(home, "state"))
	t.Setenv("VROOLI_DESKTOP_MODE", "false")
	if desktopAgentHome("codex", "codex") != nil {
		t.Fatal("non-desktop launches must defer to host attribution")
	}
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	var last pty.LaunchSpec
	srv := newFakeTestServerWithFactory(func(spec pty.LaunchSpec) (pty.PTY, error) {
		last = spec
		return ptyfake.NewFakePTYWithOutput(), nil
	})
	defer srv.sessions.Shutdown()
	a := &sessionsH.Adapter{DirectAgentHome: desktopAgentHome, Manager: srv.sessions, Events: srv.events, Metrics: srv.metrics}
	for _, tc := range []struct {
		agent, command, key string
		execute             bool
	}{
		{"codex", "codex --yolo --no-alt-screen", "CODEX_HOME", true},
		{"codex", "codex -c model_auto_compact_token_limit=300000 --no-alt-screen -m gpt-6.1-terra", "CODEX_HOME", true},
		{"grok", "grok", "GROK_HOME", true},
		{"grok", "grok --model fixture-model", "GROK_HOME", true},
		{"grok", "grok --model=fixture-model", "GROK_HOME", true},
		{"grok", "grok --model=fixture-model run", "", true},
		{"grok", "grok --model --other", "", true},
		{"grok", "grok --model=$(echo bad)", "", true},
		{"codex", "codex --model=gpt-5", "CODEX_HOME", true},
		{"codex", "codex -mgpt-5", "CODEX_HOME", true},
		{"codex", "codex -c model=local/qwen:7b", "CODEX_HOME", true},
		{"codex", "codex --config=model=local/qwen:7b", "CODEX_HOME", true},
		{"codex", "codex -c model=--other", "", true},
		{"none", "", "", false},
		{"codex", "codex", "", false},
		{"codex", "codex -c model_auto_compact_token_limit=custom", "", true},
		{"codex", "codex resume abc", "", true},
		{"codex", "codex --version && echo hello", "", true},
		{"codex", "grok", "", true},
		{"grok", "GROK_HOME=/custom grok", "", true},
		{"codex", "vrooli-agent-launcher --agent codex --", "", true},
	} {
		t.Run(tc.command, func(t *testing.T) {
			created, err := a.Create(t.Context(), sessionsH.CreateInput{Cols: 80, Rows: 24, Origin: "ui", AgentType: tc.agent, LaunchCommand: tc.command, ExecuteLaunchCommand: tc.execute})
			if err != nil {
				t.Fatal(err)
			}
			defer srv.sessions.Delete(t.Context(), created.ID)
			if last.SessionID != created.ID {
				t.Fatal("unexpected pane")
			}
			for _, key := range []string{"CODEX_HOME", "GROK_HOME"} {
				if key != tc.key && last.Env[key] != "" {
					t.Fatalf("unexpected %s in pane", key)
				}
			}
			if tc.key == "" {
				for _, agent := range []string{"codex", "grok"} {
					if _, err := os.Stat(filepath.Join(resolveSessionStateRoot(), agent, created.ID)); !os.IsNotExist(err) {
						t.Errorf("unexpected %s state: %v", agent, err)
					}
				}
				return
			}
			want := sessionCodexSessionsDir(created.ID)
			if tc.agent == "grok" {
				want = sessionGrokSessionsDir(created.ID)
			}
			if got := last.Env[tc.key]; got != filepath.Dir(want) {
				t.Fatalf("%s=%q, watcher reads %q", tc.key, got, want)
			}
			if info, err := os.Stat(want); err != nil || !info.IsDir() {
				t.Fatalf("missing sessions directory: %v", err)
			}
			if tc.agent == "codex" && last.Env["WC_CODEX_SESSIONS_DIR"] != want {
				t.Fatal("Codex watcher path disagrees")
			}
		})
	}
}
