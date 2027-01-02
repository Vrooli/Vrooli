//go:build !windows

package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"web-console/backends/codex"
	"web-console/internal/backend"
	"web-console/internal/pty"
	"web-console/internal/ptyfake"
	"web-console/internal/sessionstore"
	"web-console/session"
)

type goalEchoPTY struct {
	*ptyfake.FakePTYWithOutput
	onEnter func() error
}

func (p goalEchoPTY) WriteInput(b []byte, k pty.InputKind) error {
	if err := p.FakePTYWithOutput.WriteInput(b, k); err != nil {
		return err
	}
	if string(b) == "\r" && p.onEnter != nil {
		return p.onEnter()
	}
	_, err := p.OutW.Write(b)
	return err
}

func TestGoalSessionTerminalDelivery(t *testing.T) {
	for _, agent := range []sessionstore.Agent{sessionstore.AgentOpenCode, sessionstore.AgentCodex, sessionstore.AgentClaude} {
		t.Run(string(agent), func(t *testing.T) { testGoalTerminal(t, agent, false, false) })
		t.Run(string(agent)+"-first-message", func(t *testing.T) { testGoalTerminal(t, agent, true, false) })
	}
}

func TestGoalSessionTerminalCompact(t *testing.T) {
	for _, agent := range []sessionstore.Agent{sessionstore.AgentCodex, sessionstore.AgentClaude} {
		t.Run(string(agent), func(t *testing.T) { testGoalTerminal(t, agent, false, true) })
	}
}
func testGoalTerminal(t *testing.T, agent sessionstore.Agent, fresh, compact bool) {
	useIsolatedSessionState(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte("#!/bin/sh\necho \"$TEST_FOREGROUND\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("TEST_FOREGROUND", string(agent))
	var identify func() error
	var db *sql.DB
	p := goalEchoPTY{FakePTYWithOutput: ptyfake.NewFakePTYWithOutput(), onEnter: func() error {
		if identify != nil {
			if err := identify(); err != nil {
				return err
			}
		}
		if db == nil || compact {
			return nil
		}
		_, err := db.Exec("INSERT INTO thread_goals VALUES ('thread','active','verify work')")
		return err
	}}
	defer p.Close()
	s := newFakeTestServerWithFactory(ptyfake.Factory(p))
	s.sessions.SetActivityFactory(s.newActivityDetector)
	sess, err := s.sessions.Create(t.Context(), "", 80, 24, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.sessions.Delete(t.Context(), sess.ID)
	s.sessionStore = sessionstore.NewInMemory()
	m := sessionstore.Metadata{ID: sess.ID, AgentType: agent, AgentSessionID: "thread", Backend: backend.Persistent, Status: sessionstore.StatusLive}
	if fresh {
		m.AgentSessionID = ""
		m.LaunchCommand = string(agent)
		m.AgentType = sessionstore.AgentNone
		identify = func() error {
			bound, err := s.sessionStore.Get(t.Context(), sess.ID)
			if err != nil {
				return err
			}
			if bound.AgentType != agent {
				return os.ErrInvalid
			}
			bound.AgentSessionID = "thread"

			return s.sessionStore.Save(t.Context(), bound)
		}
	}
	if compact {
		m.CWD = t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
		if agent == sessionstore.AgentCodex {
			m.LastRolloutPath = filepath.Join(codex.SessionsDir(resolveSessionStateRoot(), sess.ID), "rollout-thread.jsonl")
			appendLine(t, m.LastRolloutPath, `{"type":"session_meta","payload":{"id":"thread"}}`)
			appendLine(t, m.LastRolloutPath, codexUsage(70000))
		} else {
			home, err := os.UserHomeDir()
			if err != nil {
				t.Fatal(err)
			}
			m.LastRolloutPath = claudeTranscriptPath(home, m.CWD, "thread")
			if err := os.MkdirAll(filepath.Dir(m.LastRolloutPath), 0700); err != nil {
				t.Fatal(err)
			}
			appendLine(t, m.LastRolloutPath, claudeUsage(20000, 30000, 20000))
		}
		s.conversations = NewConversationStore()
		s.conversations.AppendAssistantEvent(t.Context(), sess.ID, "test", "verified reply")
		s.compactionMgr().now = func() time.Time { return time.Now().Add(compactQuiet) }
	}
	if err := s.sessionStore.Save(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	prompt := "┃ "
	if agent == sessionstore.AgentCodex {
		prompt = "› "
		home := codex.SessionHomePath(resolveSessionStateRoot(), sess.ID)
		if err := os.MkdirAll(home, 0700); err != nil {
			t.Fatal(err)
		}
		db, err = sql.Open("sqlite", filepath.Join(home, "goals_1.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec("CREATE TABLE thread_goals(thread_id TEXT,status TEXT,objective TEXT)"); err != nil {
			t.Fatal(err)
		}
	} else {
		if agent == sessionstore.AgentClaude {
			prompt = "❯ "
		}
		s.opencodeWatcher = &OpenCodeWatcherGroup{captures: []*OpenCodeWatcher{{claimed: map[string]string{"thread": sess.ID}, client: &fakeOpenCodeClient{}}}}
	}
	if _, err := p.OutW.Write([]byte(prompt)); err != nil {
		t.Fatal(err)
	}
	sess.ActivityDetector().OnHarnessState(session.ActivityIdle)
	var o goalObservation
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
		o, err = s.goalObserve(t.Context(), sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if o.Idle {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !o.Managed || o.Builtin != (agent == sessionstore.AgentCodex) || !o.Idle {
		t.Fatalf("unexpected state %+v", o)
	}
	if err := s.goalSend(t.Context(), sess.ID, o, ""); err == nil {
		t.Fatal("empty message sent")
	}
	t.Setenv("TEST_FOREGROUND", "bash")
	if err := s.goalSend(t.Context(), sess.ID, o, "do not send"); err == nil {
		t.Fatal("delivery to shell")
	}
	t.Setenv("TEST_FOREGROUND", string(agent))
	want := "verify work"
	if compact {
		want = "/compact"
		if o.ContextTokens != 70000 || o.Terminal.Transcript != m.LastRolloutPath {
			t.Fatalf("missing scoped usage %+v", o)
		}
		request, submitErr := s.goalCompaction(t.Context(), sess.ID, o, "")
		if submitErr != nil || request == "" {
			t.Fatalf("failed to queue /compact: %v", submitErr)
		}
		marker := `{"type":"compacted"}`
		if agent == sessionstore.AgentClaude {
			marker = `{"type":"system","subtype":"compact_boundary"}`
		}
		appendLine(t, m.LastRolloutPath, marker)
		if state, err := s.goalCompaction(t.Context(), sess.ID, o, request); err != nil || state != "completed" {
			t.Fatal(state, err)
		}
	} else if agent == sessionstore.AgentCodex {
		want = "/goal " + want
		err = s.goalNative(t.Context(), sess.ID, o, "start", "verify work")
	} else {
		err = s.goalSend(t.Context(), sess.ID, o, want)
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.SendInputAtRevision(session.InputRaw([]byte("\r")), o.InputRevision+1); err == nil {
		t.Fatal("stale Enter reached terminal")
	}
	p.Mu.Lock()
	defer p.Mu.Unlock()
	if len(p.Inputs) != 2 || string(p.Inputs[0]) != want || string(p.Inputs[1]) != "\r" {
		t.Fatalf("terminal input %q", p.Inputs)
	}
}
