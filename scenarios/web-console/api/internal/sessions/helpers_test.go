package sessions

import (
	"strings"
	"testing"
	"time"

	"web-console/internal/backend"
	"web-console/internal/policy"
	"web-console/internal/sessionstore"
	"web-console/session"
)

func TestHelperMappingsAndRecoveryCommands(t *testing.T) {
	for _, raw := range []string{"ui", "remote", "programmatic", "", "unknown"} {
		_ = NormalizeOrigin(raw)
	}
	for _, raw := range []string{"none", "codex", "claude", "opencode", "grok", "unknown"} {
		_ = NormalizeAgentType(raw)
	}

	rows := map[string]*sessionstore.Metadata{
		"a": {ID: "a", RecoveredInto: "b"},
		"b": {ID: "b", RecoveredInto: "c"},
		"c": {ID: "c"},
	}
	if got := NewLineageResolver(rows).Resolve(rows["a"]); got.ID != "c" {
		t.Fatalf("lineage = %q, want c", got.ID)
	}
	rows["c"] = &sessionstore.Metadata{ID: "c", RecoveredInto: "a"}
	if got := NewLineageResolver(rows).Resolve(rows["a"]); got.ID != "c" {
		t.Fatalf("cyclic lineage = %q, want c", got.ID)
	}

	cases := []struct {
		agent sessionstore.Agent
		id    string
		ok    bool
		want  string
	}{
		{sessionstore.AgentNone, "", false, "no agent identity"},
		{sessionstore.AgentCodex, "", false, "codex thread id missing"},
		{sessionstore.AgentCodex, "s1", true, "codex resume s1"},
		{sessionstore.AgentClaude, "s2", true, "claude --resume s2"},
		{sessionstore.AgentOpenCode, "", false, "opencode session id missing"},
		{sessionstore.AgentGrok, "s3", true, "grok --resume s3"},
	}
	for _, tc := range cases {
		meta := sessionstore.Metadata{AgentType: tc.agent, AgentSessionID: tc.id}
		ok, _ := Recoverability(meta)
		if ok != tc.ok {
			t.Errorf("Recoverability(%q) = %v, want %v", tc.agent, ok, tc.ok)
		}
		if command := BuildResumeCommand(meta); !strings.Contains(command, tc.want) {
			t.Errorf("BuildResumeCommand(%q) = %q, want %q", tc.agent, command, tc.want)
		}
	}
}

// A reopened Codex session keeps the model and effort it was launched with;
// `codex resume` alone would run the thread on the config default model.
func TestBuildResumeCommandCarriesCodexModelAndEffort(t *testing.T) {
	launcher := "if command -v vrooli-agent-launcher >/dev/null 2>&1; then exec vrooli-agent-launcher --agent codex -- --yolo -m gpt-6-luna -c model_reasoning_effort=medium; fi; exec codex --yolo -m gpt-6-luna -c model_reasoning_effort=medium"
	cases := map[string]struct{ launch, id, want string }{
		"research lead":      {launcher, "01a1f2dd", "codex --yolo resume -m gpt-6-luna -c model_reasoning_effort=medium 01a1f2dd\n"},
		"attached":           {"codex -mgpt-5 -c model_reasoning_effort=high", "id", "codex resume -m gpt-5 -c model_reasoning_effort=high id\n"},
		"config":             {"codex -c model=gpt-5", "id", "codex resume -m gpt-5 id\n"},
		"quoted model":       {`codex -c model="gpt-5"`, "id", "codex resume -m gpt-5 id\n"},
		"quoted setting":     {`codex -c 'model="gpt-5"'`, "id", "codex resume -m gpt-5 id\n"},
		"split config":       {`codex -c model="gpt-5 --model hacked"`, "id", "codex resume id\n"},
		"wrapper config":     {"vrooli agent launch --runner codex --arg=--config=model=local/qwen:7b", "id", "codex resume -m local/qwen:7b id\n"},
		"explicit wins":      {"codex -m primary -c model=other", "id", "codex resume -m primary id\n"},
		"config prompt":      {"codex explain -c model=other", "id", "codex resume id\n"},
		"unsafe config":      {"codex -c model=$(bad)", "id", "codex resume id\n"},
		"long flags":         {"codex --model=gpt-6-sol --profile work", "t1", "codex resume -m gpt-6-sol -p work t1\n"},
		"no recorded thread": {launcher, "", "echo 'codex thread id missing; nothing to resume'\n"},
		"restricted":         {"codex -s read-only --ask-for-approval=on-request", "id", "codex resume --sandbox read-only --ask-for-approval on-request id\n"},
		"prompt":             {"codex explain --yolo --model hacked", "id", "codex resume id\n"},
		"quoted config":      {`codex -c note="example --yolo here"`, "id", "codex resume id\n"},
		"option as value":    {"codex --model=--yolo", "id", "codex resume id\n"},
		"plain launch":       {"codex", "t2", "codex resume t2\n"},
		"unsafe value":       {"codex -m 'x;rm' -c model_reasoning_effort=$(id)", "t3", "codex resume t3\n"},
	}
	for name, tc := range cases {
		got := BuildResumeCommand(sessionstore.Metadata{AgentType: sessionstore.AgentCodex, AgentSessionID: tc.id, LaunchCommand: tc.launch})
		if got != tc.want {
			t.Errorf("%s: BuildResumeCommand = %q, want %q", name, got, tc.want)
		}
	}
}

func TestFromSessionProjectsCachedResponse(t *testing.T) {
	sess := &session.Session{
		ID:      "sess-1",
		Shell:   "/bin/bash",
		Cols:    120,
		Rows:    40,
		Backend: backend.Persistent,
	}
	sess.SetPolicy(policy.Policy{Mode: policy.Preset, Duration: "8h"})

	cases := []struct {
		name    string
		created time.Time
		want    string
	}{
		{
			name:    "UTC whole second",
			created: time.Date(2026, time.August, 25, 12, 34, 56, 0, time.UTC),
			want:    "2026-08-25T12:34:56Z",
		},
		{
			name:    "UTC nanoseconds",
			created: time.Date(2026, time.August, 25, 12, 34, 56, 123456789, time.UTC),
			want:    "2026-08-25T12:34:56.123456789Z",
		},
		{
			name:    "positive offset crosses previous UTC day",
			created: time.Date(2026, time.August, 25, 0, 4, 5, 120000000, time.FixedZone("UTC+0530", 5*60*60+30*60)),
			want:    "2026-08-24T18:34:05.12Z",
		},
		{
			name:    "negative offset crosses next UTC day",
			created: time.Date(2026, time.August, 25, 23, 34, 56, 7, time.FixedZone("UTC-0700", -7*60*60)),
			want:    "2026-08-26T06:34:56.000000007Z",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess.CreatedAt = tc.created
			got := FromSession(sess)
			if got.ID != sess.ID || got.Shell != sess.Shell || got.CreatedAt != tc.want {
				t.Fatalf("basic projection = %+v, want created_at %q", got, tc.want)
			}
			if got.Cols != 120 || got.Rows != 40 || got.Backend != backend.Persistent {
				t.Fatalf("size/backend projection = %+v", got)
			}
			if !got.SurvivesRestart || got.Policy != (policy.Policy{Mode: policy.Preset, Duration: "8h"}) || got.Recovered {
				t.Fatalf("lifecycle projection = %+v", got)
			}
		})
	}

	sess.Backend = backend.Standard
	if got := FromSession(sess); got.SurvivesRestart {
		t.Fatal("standard sessions must not be marked restart-surviving")
	}
}

func TestResumeCommandQuotesProviderSessionID(t *testing.T) {
	for _, agent := range []sessionstore.Agent{sessionstore.AgentCodex, sessionstore.AgentClaude, sessionstore.AgentOpenCode, sessionstore.AgentGrok} {
		command := BuildResumeCommand(sessionstore.Metadata{Shell: "/bin/sh", AgentType: agent, AgentSessionID: "session'; touch /tmp/should-not-run; echo '"})
		if !strings.Contains(command, "'session'\\''; touch /tmp/should-not-run; echo '\\'''") {
			t.Errorf("%s did not quote session ID: %q", agent, command)
		}
	}
}

func TestCodexResumeIdentity(t *testing.T) {
	for _, legacy := range []string{"", "child"} {
		m := sessionstore.Metadata{AgentType: sessionstore.AgentCodex, NativeThreadID: "native", AgentSessionID: legacy}
		if ok, _ := Recoverability(m); !ok || BuildResumeCommand(m) != "codex resume native\n" {
			t.Fatal("expected exact native thread")
		}
	}
	for _, invalid := range []string{"--last", " ", "id\nnext"} {
		m := sessionstore.Metadata{AgentType: sessionstore.AgentCodex, AgentSessionID: invalid}
		if ok, _ := Recoverability(m); ok || strings.Contains(BuildResumeCommand(m), "codex resume") {
			t.Fatalf("accepted ambiguous identity %q", invalid)
		}
	}
}

func TestResumePermissionsAndIdentity(t *testing.T) {
	for launch, suffix := range map[string]string{"": "", "claude explain --dangerously-skip-permissions": "", "vrooli agent launch --runner claude --arg=--dangerously-skip-permissions": " --dangerously-skip-permissions"} {
		m := sessionstore.Metadata{LaunchCommand: launch, AgentType: sessionstore.AgentClaude, AgentSessionID: "id"}
		if got := BuildResumeCommand(m); got != "claude --resume id"+suffix+"\n" {
			t.Errorf("%q: %q", launch, got)
		}
	}
	for _, agent := range []sessionstore.Agent{sessionstore.AgentClaude, sessionstore.AgentCodex, sessionstore.AgentOpenCode, sessionstore.AgentGrok} {
		for _, id := range []string{"--last", "id\x03echo", "id\nnext"} {
			m := sessionstore.Metadata{AgentType: agent, AgentSessionID: id}
			if ok, _ := Recoverability(m); ok || !strings.HasPrefix(BuildResumeCommand(m), "echo ") {
				t.Errorf("%s accepted %q", agent, id)
			}
		}
	}
}

func TestResumeRestoresOnlyRecognizedLaunchSettings(t *testing.T) {
	for _, tc := range []struct {
		agent        sessionstore.Agent
		launch, want string
	}{
		{sessionstore.AgentClaude, "CLAUDE_CODE_AUTO_COMPACT_WINDOW=300000 claude --model sonnet", "CLAUDE_CODE_AUTO_COMPACT_WINDOW=300000 claude --resume thread --model sonnet"},
		{sessionstore.AgentClaude, "vrooli agent launch --runner claude --arg=--model --arg=opus", "claude --resume thread --model opus"},
		{sessionstore.AgentClaude, "claude explain --model opus", "claude --resume thread"},
		{sessionstore.AgentClaude, "CLAUDE_CODE_AUTO_COMPACT_WINDOW=$(bad) claude --model opus", "claude --resume thread"},
		{sessionstore.AgentCodex, "codex -c model_auto_compact_token_limit=150000 --no-alt-screen -m gpt-6+local", "codex resume -c model_auto_compact_token_limit=150000 -m gpt-6+local thread"},
		{sessionstore.AgentCodex, "vrooli agent launch --runner codex --arg=-m --arg=mini --arg=-c --arg=model_auto_compact_token_limit=300000", "codex resume -c model_auto_compact_token_limit=300000 -m mini thread"},
		{sessionstore.AgentOpenCode, "vrooli  agent launch --runner=opencode --arg -m --arg ollama/qwen:7b", "opencode --session thread -m ollama/qwen:7b"},
		{sessionstore.AgentGrok, "grok\t--model fixture", "grok --resume thread --model fixture"},
		{sessionstore.AgentClaude, "vrooli agent launch --runner=claude --arg=explain --arg=--model --arg=opus", "claude --resume thread"},
		{sessionstore.AgentClaude, "vrooli agent launch --runner=other --arg=--model --arg=opus", "claude --resume thread"},
		{sessionstore.AgentOpenCode, "opencode -m ollama/qwen:7b", "opencode --session thread -m ollama/qwen:7b"},
		{sessionstore.AgentOpenCode, "opencode --model=$(bad)", "opencode --session thread"},
		{sessionstore.AgentGrok, "grok --model=fixture-model", "grok --resume thread --model fixture-model"},
		{sessionstore.AgentGrok, "grok --model --other", "grok --resume thread"},
	} {
		got := BuildResumeCommand(sessionstore.Metadata{AgentType: tc.agent, AgentSessionID: "thread", LaunchCommand: tc.launch})
		if got != tc.want+"\n" {
			t.Errorf("from %q got %q, want %q", tc.launch, got, tc.want)
		}
	}
}

func TestWindowsResumeUsesOpaqueNativeIDs(t *testing.T) {
	for _, shell := range []string{`C:\Program Files\PowerShell\7\pwsh.exe`, "PowerShell.EXE", "cmd.exe"} {
		meta := sessionstore.Metadata{Shell: shell, AgentType: sessionstore.AgentCodex, NativeThreadID: "native-thread_01"}
		if ok, _ := Recoverability(meta); !ok || BuildResumeCommand(meta) != "codex resume native-thread_01\n" {
			t.Errorf("lost valid identity with %s", shell)
		}
		for _, id := range []string{"thread' name", "thread & other", "%PATH%", "thread’name"} {
			meta.NativeThreadID = id
			if ok, _ := Recoverability(meta); ok || strings.Contains(BuildResumeCommand(meta), id) {
				t.Errorf("unsafe identity for %s: %q", shell, id)
			}
		}
	}
}

func TestLineageResolverSharedPathsAndCycles(t *testing.T) {
	// A corrupt loop must give the same last safe pane regardless of which
	// incoming recovery path was resolved first.
	links := map[string]string{"a": "b", "b": "c", "c": "a", "d": "b", "e": "d", "f": "a", "g": "g", "h": "missing", "i": "h", "j": "k", "k": "", "l": "j"}
	want := map[string]string{"a": "c", "b": "a", "c": "b", "d": "a", "e": "a", "f": "c", "g": "g", "h": "h", "i": "h", "j": "k", "k": "k", "l": "k"}
	rows := make(map[string]*sessionstore.Metadata)
	for id, next := range links {
		rows[id] = &sessionstore.Metadata{ID: id, RecoveredInto: next}
	}
	for first := range rows {
		resolver := NewLineageResolver(rows)
		resolver.Resolve(rows[first])
		for id, m := range rows {
			if got := resolver.Resolve(m); got.ID != want[id] {
				t.Fatalf("first %s, start %s: got %s want %s", first, id, got.ID, want[id])
			}
		}
	}
}
