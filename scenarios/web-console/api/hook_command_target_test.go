package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	conversationH "web-console/handlers/conversation"
	"web-console/internal/sessionstore"
)

// String-matching a hook command proves only that the settings file says the
// right thing. These tests pin the check that proves it can actually run —
// the one whose absence let message capture fail on every turn for a day and a
// half while the status endpoint reported the hook as registered.

func TestSplitShellTokensHonorsQuotedPaths(t *testing.T) {
	got := splitShellTokens("bash '/opt/a b/hook.sh' --url 'http://localhost:1/x' --token 'tk'")
	want := []string{"bash", "/opt/a b/hook.sh", "--url", "http://localhost:1/x", "--token", "tk"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tokens = %#v, want %#v", got, want)
	}
}

func TestHookCommandTargetMissingDetectsDeletedScript(t *testing.T) {
	// This is the exact shape that broke: an interpreter that resolves fine on
	// PATH, running a script that no longer exists.
	missing := filepath.Join(t.TempDir(), "claude-stop-hook.sh")
	command := "bash '" + missing + "' --url 'http://localhost:1/x' --token 'tk'"

	got, reason := claudeHookCommandTargetMissing(command)
	if !got {
		t.Fatal("a command whose script has been deleted must be reported as unrunnable")
	}
	if reason == "" {
		t.Error("the reason must name what is missing")
	}
}

func TestHookCommandTargetMissingAcceptsAnExistingScript(t *testing.T) {
	script := filepath.Join(t.TempDir(), "hook.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if got, reason := claudeHookCommandTargetMissing("bash '" + script + "'"); got {
		t.Fatalf("an existing script must not be reported missing: %s", reason)
	}
}

func TestHookCommandTargetMissingDetectsExecutableNotOnPath(t *testing.T) {
	got, reason := claudeHookCommandTargetMissing("definitely-not-a-real-binary-xyz hooks dispatch --event 'Stop'")
	if !got {
		t.Fatal("a command whose executable is not installed must be reported as unrunnable")
	}
	if reason == "" {
		t.Error("the reason must name the missing executable")
	}
}

func TestHookCommandTargetMissingRejectsAnEmptyCommand(t *testing.T) {
	if got, _ := claudeHookCommandTargetMissing("   "); !got {
		t.Fatal("an empty command cannot run")
	}
}

func TestExecutableTargetMissingRejectsANonExecutableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-executable")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	got, reason := executableTargetMissing(path)
	if !got {
		t.Fatal("a file without an executable bit cannot be run as a hook")
	}
	if reason == "" {
		t.Error("the reason must explain what is wrong")
	}
}

func TestClaudeCaptureRequiresEveryDispatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	t.Setenv("CLAUDE_PROJECT_SETTINGS", path)
	t.Setenv("PATH", dir)
	t.Setenv("API_PORT", "9911")
	for _, name := range []string{"bash", "web-console"} {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	srv := &Server{hookAuthToken: "fixture-token"}
	const valid = `{"hooks":{
 "Stop":[{"hooks":[{"_id":"web-console-tts","type":"command","command":"web-console hooks dispatch --event 'Stop' --url 'http://localhost:9911/api/v1/hooks/stop' --token 'fixture-token'"}]}],
 "UserPromptSubmit":[{"hooks":[{"_id":"web-console-prompt","type":"command","command":"web-console hooks dispatch --event 'UserPromptSubmit' --url 'http://localhost:9911/api/v1/hooks/prompt-submit' --token 'fixture-token'"}]}],
 "Notification":[{"hooks":[{"_id":"web-console-activity","type":"command","command":"web-console hooks dispatch --event 'Notification' --url 'http://localhost:9911/api/v1/hooks/notification' --token 'fixture-token'"}]}]}}`
	for _, tc := range []struct{ from, to, code string }{
		{"", "", "hook_registered"},
		{"web-console-prompt", "other", "hook_stale"},
		{"hooks/notification", "hooks/stop", "hook_stale"},
		{"'Notification'", "'Stop'", "hook_stale"},
		{"fixture-token", "fixture-token-old", "hook_stale"},
		{"web-console hooks dispatch --event 'Stop' --url 'http://localhost:9911/api/v1/hooks/stop' --token 'fixture-token'", "bash -e -x", "hook_unrunnable"},
		{"web-console hooks dispatch --event 'Notification'", "missing hooks dispatch --event 'Notification'", "hook_unrunnable"},
	} {
		if err := os.WriteFile(path, []byte(strings.Replace(valid, tc.from, tc.to, 1)), 0600); err != nil {
			t.Fatal(err)
		}
		if tc.from == "hooks/notification" || tc.from == "web-console-prompt" {
			status := (&conversationAdapter{srv: srv}).diagnoseClaude(sessionstore.Metadata{CWD: dir})
			if status.State != conversationH.CapturePending {
				t.Errorf("unrelated route blocked message capture: %v", status)
			}
		}
		ok, code, reason, _ := srv.getClaudeHookStatus()
		if code != tc.code || ok != (tc.code == "hook_registered") || strings.Contains(reason, "fixture-token") {
			t.Errorf("%q: got %t %s %s", tc.to, ok, code, reason)
		}
	}
}
