package main

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	sessionsH "web-console/handlers/sessions"
	"web-console/internal/backend"
	"web-console/internal/continuity"
	"web-console/internal/pty"
	"web-console/internal/ptyfake"
	"web-console/internal/sessionstore"
	"web-console/session"
)

func TestRecoverAgentWithoutTmux(t *testing.T) {
	for _, source := range []backend.ID{backend.Persistent, backend.Standard} {
		t.Run(string(source), func(t *testing.T) {
			ctx := context.Background()
			srv := newRecoveryTestServer(t)
			defer srv.sessions.Shutdown()
			reg := backend.New()
			reg.Register(backend.Descriptor{ID: backend.Standard, Available: true}, func(pty.LaunchSpec) (pty.PTY, error) { return ptyfake.NewFakePTYWithOutput(), nil })
			reg.Register(backend.Descriptor{ID: backend.Persistent, Reason: "tmux unavailable"}, nil)
			srv.sessions.SetRegistry(reg)
			old := sessionstore.Metadata{ID: "interrupted", Backend: source, Detached: source == backend.Persistent, Shell: "/bin/sh", Cols: 80, Rows: 24, Created: time.Now(), Status: sessionstore.StatusAwaitingRecovery, AgentType: sessionstore.AgentOpenCode, AgentSessionID: "ses_portable", LaunchCommand: "opencode -m fixture/local", CWD: t.TempDir()}
			if err := srv.sessionStore.Save(ctx, old); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				list := callListRecoverable(t, srv)
				if len(list) != 1 || list[0].GetId() != old.ID || !list[0].GetRecoverable() {
					t.Fatalf("missing recoverable agent: %+v", list)
				}
				response, err := callRecover(t, srv, old.ID)
				if err != nil {
					t.Fatal(err)
				}
				next, err := srv.sessionStore.Get(ctx, response.GetNewSessionId())
				if err != nil || next.Backend != backend.Standard || next.Detached || next.AgentSessionID != old.AgentSessionID || next.CWD != old.CWD || response.GetCommandSent() != "opencode --session ses_portable -m fixture/local\n" {
					t.Fatalf("replacement=%+v response=%+v err=%v", next, response, err)
				}
				if err := srv.sessionStore.MarkOrphaned(ctx, next.ID, time.Now()); err != nil {
					t.Fatal(err)
				}
				old = next
			}
		})
	}
}

func TestStandardAgentStartupRecovery(t *testing.T) {
	db := setupTestDB(t)
	store := sessionstore.NewSQL(db)
	ctx := context.Background()
	for _, row := range []sessionstore.Metadata{
		{ID: "lost", Backend: backend.Standard, AgentType: sessionstore.AgentClaude, AgentSessionID: "thread-id"},
		{ID: "shell", Backend: backend.Standard},
		{ID: "managed", Backend: backend.Standard, AgentType: sessionstore.AgentCodex, LaunchMode: sessionstore.LaunchModeCodexAppServer},
		{ID: "remote", Backend: backend.Remote, AgentType: sessionstore.AgentClaude},
		{ID: "persistent", Backend: backend.Persistent, Detached: true, AgentType: sessionstore.AgentClaude},
		{ID: "archived", Backend: backend.Standard, AgentType: sessionstore.AgentClaude, ArchivedAt: time.Now()},
		{ID: "dismissed", Backend: backend.Standard, AgentType: sessionstore.AgentClaude, Status: sessionstore.StatusDismissed},
	} {
		row.Created = time.Now()
		if err := store.Save(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	appendCopyTestEvent(t, NewSQLConversationRepository(db), "lost", "first", "prior reply", ConversationRoleAssistant)
	if err := continuity.NewSQLCatalogStore(db).Upsert(ctx, continuity.CatalogRecord{
		SessionID: "lost", LifecycleState: continuity.StateLive, SourceFingerprint: "sha256:fixture",
		CreatedAt: time.Now(), LastActivityAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TRIGGER test_projection_failure BEFORE UPDATE ON conversation_catalog BEGIN SELECT RAISE(ABORT,'fixture'); END"); err != nil {
		t.Fatal(err)
	}
	if err := interruptStandardAgents(ctx, db); err == nil {
		t.Fatal("expected projection failure")
	}
	if m, err := store.Get(ctx, "lost"); err != nil || m.Status != sessionstore.StatusLive {
		t.Fatalf("partial startup transition %+v %v", m, err)
	}
	if _, err := db.Exec("DROP TRIGGER test_projection_failure"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := interruptStandardAgents(ctx, db); err != nil {
			t.Fatal(err)
		}
		rows, err := store.ListRecoverable(ctx)
		if err != nil || len(rows) != 1 || rows[0].ID != "lost" || rows[0].Detached || rows[0].AgentSessionID != "thread-id" || rows[0].OrphanedAt.IsZero() {
			t.Fatalf("inventory %+v %v", rows, err)
		}
		var catalog, queued string
		if err := db.QueryRow("SELECT c.lifecycle_state, q.lifecycle_state FROM conversation_catalog c JOIN continuity_publication_queue q ON c.session_id=q.session_id WHERE c.session_id='lost'").Scan(&catalog, &queued); err != nil || catalog != "recoverable" || queued != catalog {
			t.Fatalf("catalog=%q queue=%q err=%v", catalog, queued, err)
		}
	}
	for _, id := range []string{"shell", "managed", "remote", "persistent", "archived", "dismissed"} {
		m, err := store.Get(ctx, id)
		if err != nil || m.Status == sessionstore.StatusAwaitingRecovery {
			t.Fatalf("unexpected transition %s %+v %v", id, m, err)
		}
	}
}

func TestStandardAgentPowerShellLaunchAndRecovery(t *testing.T) {
	useIsolatedSessionState(t)
	ctx := context.Background()
	var terminal *ptyfake.FakePTYWithOutput
	var env map[string]string
	factory := func(spec pty.LaunchSpec) (pty.PTY, error) {
		terminal = ptyfake.NewFakePTYWithOutput()
		env = spec.Env
		return terminal, nil
	}
	srv := newFakeTestServerWithFactory(factory)
	srv.sessionStore = sessionstore.NewInMemory()
	srv.sessions.SetStore(srv.sessionStore)
	defer srv.sessions.Shutdown()
	adapter := sessionsH.Adapter{Manager: srv.sessions, Store: srv.sessionStore, Events: srv.events, Metrics: srv.metrics, Conversations: srv.conversations,
		DirectAgentHome: func(string, string) session.LocalLaunchEnvironment {
			return func(id string) map[string]string { return map[string]string{"TEST_HOME": id} }
		},
	}
	const command = "CLAUDE_CODE_AUTO_COMPACT_WINDOW=150000 claude --model sonnet"
	created, err := adapter.Create(ctx, sessionsH.CreateInput{AgentType: "claude", LaunchCommand: command, ExecuteLaunchCommand: true, Backend: "standard", Shell: `C:\Windows\System32\WindowsPowerShell\v1.0\PowerShell.EXE`, WorkingDir: t.TempDir(), Origin: "ui", Cols: 80, Rows: 25})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		terminal.Mu.Lock()
		defer terminal.Mu.Unlock()
		if len(terminal.Inputs) != 1 || string(terminal.Inputs[0]) != want || env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] != "150000" {
			t.Fatalf("inputs=%q limit=%q", terminal.Inputs, env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
		}
	}
	check("claude --model sonnet\r")
	if env["TEST_HOME"] != created.ID {
		t.Fatal("lost per-session agent home")
	}
	if err := srv.sessionStore.UpdateAgentInfo(ctx, created.ID, sessionstore.AgentInfo{AgentSessionID: "thread-id", AgentType: sessionstore.AgentClaude}); err != nil {
		t.Fatal(err)
	}
	if err := srv.sessionStore.MarkOrphaned(ctx, created.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	result, err := adapter.Recover(ctx, sessionsH.RecoverInput{ID: created.ID})
	if err != nil {
		t.Fatal(err)
	}
	check("claude --resume thread-id --model sonnet\r")
	meta, err := srv.sessionStore.Get(ctx, result.NewSessionID)
	if err != nil || meta.LaunchCommand != command {
		t.Fatalf("lost original launch config: %+v %v", meta, err)
	}
}

func TestBackupRestartKeepsTranscriptOutOfLaunchRecord(t *testing.T) {
	for _, shell := range []string{"/bin/sh", "pwsh.exe", `C:\Windows\System32\cmd.exe`} {
		t.Run(shell, func(t *testing.T) {
			useIsolatedSessionState(t)
			var env map[string]string
			terminal := ptyfake.NewFakePTYWithOutput()
			srv := newFakeTestServerWithFactory(func(spec pty.LaunchSpec) (pty.PTY, error) { env = spec.Env; return terminal, nil })
			srv.sessionStore = sessionstore.NewInMemory()
			srv.sessions.SetStore(srv.sessionStore)
			defer srv.sessions.Shutdown()
			adapter := sessionsH.Adapter{Manager: srv.sessions, Store: srv.sessionStore, Events: srv.events, Metrics: srv.metrics, Conversations: srv.conversations, ComposeAgentLaunch: srv.composeAgentLaunch,
				PrepareOpenCode: func(ctx context.Context, command string, major int) (sessionsH.OpenCodeLaunch, error) {
					if command != "opencode" {
						t.Fatalf("unexpected launch command %q", command)
					}
					return sessionsH.OpenCodeLaunch{Command: "opencode --session ses_example --standalone", Executable: "/example path/opencode"}, nil
				},
			}
			const summary = "prior transcript: 'quotes' %PATH% & $variable\nnext line 😀"
			created, err := adapter.Create(t.Context(), sessionsH.CreateInput{AgentLaunch: &sessionsH.AgentLaunch{AgentID: "opencode"}, AgentType: "opencode", LaunchCommand: "opencode", RestartSummary: summary, TargetID: "local", ExecuteLaunchCommand: true, Backend: "standard", Shell: shell, WorkingDir: t.TempDir(), Origin: "ui", Cols: 80, Rows: 25})
			if err != nil {
				t.Fatal(err)
			}
			meta, err := srv.sessionStore.Get(t.Context(), created.ID)
			if err != nil || meta.LaunchCommand != "opencode" || env["WC_RESTART_SUMMARY"] != summary || env["WC_OPENCODE_BINARY"] != "/example path/opencode" {
				t.Fatalf("unexpected launch metadata or environment: %v", err)
			}
			terminal.Mu.Lock()
			defer terminal.Mu.Unlock()
			if len(terminal.Inputs) != 1 {
				t.Fatalf("wanted one submission, got %d", len(terminal.Inputs))
			}
			input := string(terminal.Inputs[0])
			if strings.Contains(input, "prior transcript") || !strings.Contains(input, "--session ses_example --standalone --prompt") || !strings.Contains(input, "WC_RESTART_SUMMARY") {
				t.Fatalf("unexpected input %q", input)
			}
			if shell == "/bin/sh" {
				if runtime.GOOS == "windows" {
					return
				}
				const probe = `inspect_args() {
  [ "$#" = 5 ] && [ "$4" = "--prompt" ] && [ -z "$WC_RESTART_SUMMARY" ] || exit 1
  printf '%s' "$5"
}
`
				cmd := exec.Command("/bin/sh", "-c", probe+input)
				cmd.Env = []string{"WC_RESTART_SUMMARY=" + summary, "WC_OPENCODE_BINARY=inspect_args"}
				output, err := cmd.Output()
				if err != nil || string(output) != summary {
					t.Fatalf("summary round trip %q: %v", output, err)
				}
			} else if !strings.HasSuffix(input, "\r") || !strings.Contains(input, "$env:WC_OPENCODE_BINARY") || strings.HasPrefix(input, "powershell.exe -NoProfile") != strings.HasSuffix(shell, "cmd.exe") {
				t.Fatalf("unexpected Windows submission: %q", input)
			}
		})
	}
}
