package main

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"web-console/internal/sessionstore"
	"web-console/terminal"
)

func TestGoalSessionManagedTransport(t *testing.T) {
	const idle = `{"thread":{"id":"THREAD","status":{"type":"idle"}}}`
	const empty = `{"goal":null}`
	const active = `{"goal":{"threadId":"THREAD","status":"active","objective":"the objective"}}`
	const paused = `{"goal":{"threadId":"THREAD","status":"paused","objective":"the objective"}}`
	for _, tt := range []struct {
		action, existing string
		results          []string
		method           string
	}{
		{"start", empty, []string{active}, "thread/goal/set"},
		{"pause", active, []string{active, paused}, "thread/goal/set"},
		{"stop", active, []string{active, paused}, "thread/goal/set"},
		{"resume", paused, []string{paused, active}, "thread/goal/set"},
		{"send", empty, []string{idle, `{"turn":{"id":"new-turn"}}`}, "turn/start"},
		{"rebound", empty, nil, ""},
		{"changed", empty, nil, ""},
	} {
		t.Run(tt.action, func(t *testing.T) {
			var buf strings.Builder
			for i, result := range append([]string{idle, tt.existing, idle, tt.existing}, tt.results...) {
				fmt.Fprintf(&buf, "{\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":%s}\n", i+1, result)
			}
			s, _, m, writer := managedObservationFixture(t, buf.String())
			s.conversations = NewConversationStore()
			o, err := s.goalObserve(t.Context(), m.ID)
			if err != nil || !o.Managed || !o.Builtin || !o.Idle || o.NativeOwner != m.NativeOwner || o.ThreadID != m.NativeThreadID {
				t.Fatalf("observation %+v, err %v", o, err)
			}
			switch tt.action {
			case "rebound", "changed", "send":
				if tt.action == "rebound" {
					o.Binding = "old"
				}
				if tt.action == "changed" {
					o.Sequence++
				}
				err = s.goalSend(t.Context(), m.ID, o, "the objective")
			default:
				err = s.goalNative(t.Context(), m.ID, o, tt.action, "the objective")
			}
			got := writer.String()
			if tt.method == "" {
				if err == nil || strings.Contains(got, "turn/start") || strings.Contains(got, "thread/goal/set") {
					t.Fatalf("unexpected delivery %v %s", err, got)
				}
			} else if err != nil || strings.Count(got, tt.method) != 1 || strings.Contains(got, "thread/start") {
				t.Fatalf("delivery %v %s", err, got)
			}
		})
	}
}

func TestGoalSessionConversation(t *testing.T) {
	s := &Server{conversations: NewConversationStore()}
	add := func(e ConversationEvent) {
		e.SessionID = "session"
		if _, err := s.conversations.repository.AppendEvent(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
	add(ConversationEvent{Kind: "tool_call"})
	add(ConversationEvent{Role: "user", Kind: "message"})
	for range 66 {
		add(ConversationEvent{Kind: "tool_call"})
	}
	add(ConversationEvent{Role: "assistant", Kind: "message", Text: "done", NativeProvenance: &NativeProvenance{SessionID: "main", TurnID: "turn"}})
	add(ConversationEvent{Role: "assistant", Kind: "message", Text: "different", NativeProvenance: &NativeProvenance{SessionID: "other"}})
	add(ConversationEvent{Role: "assistant", Kind: "message", ThreadID: "child", Text: "subagent"})
	o := goalObservation{ThreadID: "main"}
	if err := s.goalConversation(t.Context(), "session", &o); err != nil || o.Tools != 66 || o.Output != "done" || o.Sequence != 69 || o.OutputSequence != 69 || o.TurnID != "turn" {
		t.Fatalf("%+v %v", o, err)
	}
}

func TestGoalSessionTerminalCodexRead(t *testing.T) {
	home := t.TempDir()
	if status, _, err := goalReadCodex(t.Context(), home, "main"); err != nil || status != "" {
		t.Fatal(status, err)
	}
	db, err := sql.Open("sqlite", filepath.Join(home, "goals_1.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE thread_goals (thread_id TEXT,status TEXT,objective TEXT); INSERT INTO thread_goals VALUES ('other','active','wrong'),('main','budget_limited','right'),('unknown','unexpected','what')"); err != nil {
		t.Fatal(err)
	}
	if status, obj, err := goalReadCodex(t.Context(), home, "main"); err != nil || status != "stalled" || obj != "right" {
		t.Fatal(status, obj, err)
	}
	if _, _, err := goalReadCodex(t.Context(), home, "unknown"); err == nil {
		t.Fatal("unknown status treated as absent")
	}
}

func TestGoalSessionComposer(t *testing.T) {
	for _, tt := range []struct {
		agent sessionstore.Agent
		line  string
		empty bool
	}{
		{"codex", "› ", true}, {"codex", "› unsent", false}, {"claude", "❯", true}, {"opencode", "┃ Ask anything…", true}, {"opencode", "┃ my draft", false}, {"opencode", "", false}, {"codex", "$ ", false},
	} {
		var row []terminal.Cell
		for _, r := range tt.line {
			row = append(row, terminal.Cell{Rune: r})
		}
		if goalEmptyComposer(terminal.ScreenView{Cells: [][]terminal.Cell{row}}, tt.agent) != tt.empty {
			t.Errorf("%q", tt.line)
		}
	}
}

func TestGoalOpenCodeWelcomeHint(t *testing.T) {
	var row []terminal.Cell
	for _, r := range "   ┃  Ask anything… \"Fix a TODO in the codebase\"" {
		row = append(row, terminal.Cell{Rune: r})
	}
	v := terminal.ScreenView{Cells: [][]terminal.Cell{row}, Cursor: terminal.CursorPos{X: 6}}
	if goalEmptyComposer(v, sessionstore.AgentOpenCode) {
		t.Fatal("unstyled draft treated as hint")
	}
	row[6].SGR.FG = 0x1808080
	if !goalEmptyComposer(v, sessionstore.AgentOpenCode) {
		t.Fatal("welcome hint treated as draft")
	}
	v.Cursor.X++
	if goalEmptyComposer(v, sessionstore.AgentOpenCode) {
		t.Fatal("cursor in draft")
	}
}

func TestGoalWaitsForDelayedPasteWithoutRestaging(t *testing.T) {
	checks := 0
	if err := waitGoalPaste(t.Context(), func() (bool, error) {
		checks++
		return checks == 3, nil
	}); err != nil || checks != 3 {
		t.Fatalf("checks=%d err=%v", checks, err)
	}
	checks = 0
	if err := waitGoalPaste(t.Context(), func() (bool, error) {
		checks++
		return false, errGoalInputChanged
	}); err != errGoalInputChanged || checks != 1 {
		t.Fatalf("concurrent input checks=%d err=%v", checks, err)
	}
}
