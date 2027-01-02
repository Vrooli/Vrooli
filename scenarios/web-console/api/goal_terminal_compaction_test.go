package main

import (
	"context"

	"os"
	"testing"
	"time"

	"web-console/internal/sessionstore"
	"web-console/session"
)

func TestGoalTerminalCompactionWaitsForNativeEvidence(t *testing.T) {
	for _, tc := range []struct{ harness, policy, usage, boundary string }{
		{"codex", "codex", `{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":35000},"model_context_window":100000}}}`, `{"type":"compacted","payload":{}}`},
		{"claude", "claude-code", claudeUsage(5000, 20000, 10000), `{"type":"system","subtype":"compact_boundary"}`},
	} {
		t.Run(tc.harness, func(t *testing.T) {
			ctx := t.Context()
			c := newCompactionFixture(t)
			path := c.add(t, "chat", tc.harness, idle(time.Second), tc.boundary, tc.usage)
			cs := c.drv.sessions[0]
			if tc.harness == "claude" {
				cs.CompactionPointTokens = 100000
			}
			f := fixtureGoal(t)
			f.request("start", 0)
			f.o.Sequence, f.o.OutputSequence, f.o.Output = 7, 7, "working"
			c.m.terminalUsage(&f.o, cs)
			f.decide = func(_ context.Context, in goalDecisionInput) (goalDecision, error) {
				if in.Harness != tc.policy || in.ContextTokens != 35000 || in.ContextLimit != 100000 {
					t.Fatalf("bad decision %+v", in)
				}
				return goalDecision{Status: "running", Action: "continue", Compact: true, Prompt: "anchored"}, nil
			}
			submissions := 0
			f.compact = func(ctx context.Context, id string, o goalObservation, request string) (string, error) {
				return c.m.terminalGoalCompaction(o, request, func() error { submissions++; f.o.InputRevision += 2; return nil })
			}
			f.sweep(ctx)
			if submissions != 0 {
				t.Fatal("typed during recent activity")
			}
			if unlock, why := f.reserveManualCompact(ctx, "chat"); unlock != nil || why != skipGoal {
				t.Fatal("manual compact raced managed goal")
			}
			c.drv.activity["chat"] = idle(time.Minute)
			f.sweep(ctx)
			f.sweep(ctx)
			if len(f.sent) != 1 || submissions != 1 {
				t.Fatal("old summary accepted or command replayed", f.sent, submissions)
			}
			appendLine(t, path, tc.boundary)
			f.o.Idle = false
			f.sweep(ctx)
			if len(f.sent) != 1 {
				t.Fatal("resumed while busy")
			}
			f.o.Idle = true
			f.sweep(ctx)
			f.sweep(ctx)
			if len(f.sent) != 2 || f.sent[1] != "anchored" || submissions != 1 {
				t.Fatal(f.sent, submissions)
			}
			after := goalObservation{Idle: true, OutputSequence: 7}
			c.m.terminalUsage(&after, cs)
			if after.ContextTokens != 0 {
				t.Fatal("reused usage preceding compaction")
			}
		})
	}
}
func TestGoalTerminalCompactionRefusesChangedOrReservedSession(t *testing.T) {
	c := newCompactionFixture(t)
	path := c.add(t, "chat", "codex", idle(time.Minute), codexUsage(70000))
	o := goalObservation{Idle: true, Terminal: c.drv.sessions[0], ContextTokens: 70000}
	noSubmit := func() error { t.Fatal("unexpected submission"); return nil }
	c.drv.screen["chat"] = []string{"> unfinished draft"}
	if _, err := c.m.terminalGoalCompaction(o, "", noSubmit); err == nil {
		t.Fatal("draft accepted")
	}
	c.drv.screen["chat"] = []string{"> "}
	c.drv.activity["chat"] = session.Activity{State: session.ActivityWorking, Confidence: 1}
	if _, err := c.m.terminalGoalCompaction(o, "", noSubmit); err == nil {
		t.Fatal("working session accepted")
	}
	c.drv.activity["chat"] = idle(time.Minute)
	appendLine(t, path, codexGoal("active"))
	if _, err := c.m.terminalGoalCompaction(o, "", noSubmit); err == nil || err.Error() != skipGoal {
		t.Fatal(err)
	}
	cursor, err := terminalCompactionCursor(path, -1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"type":"compacted"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if status, _ := c.m.terminalGoalCompaction(o, cursor, noSubmit); status != "failed" {
		t.Fatal(status)
	}
	if cs := terminalGoalSession(sessionstore.Metadata{AgentType: sessionstore.AgentCodex, LaunchMode: sessionstore.LaunchModeCodexAppServer, AgentSessionID: "native", LastRolloutPath: path}); cs.Transcript != "" {
		t.Fatal("app-server routed through terminal")
	}
}
func TestGoalCompactionProjectionRetainsReply(t *testing.T) {
	s := &Server{conversations: NewConversationStore()}
	for _, e := range []ConversationEvent{
		{Kind: "message", Role: "assistant", Text: "original"},
		{Kind: "notice", Role: "user", Label: "slash_command", AuthorName: "/compact"},
		{Kind: "context", Role: "user", Label: "compaction_summary"},
		{Kind: "notice", Role: "user", Label: "command_output", Text: "<local-command-stdout>Compacted"},
	} {
		e.SessionID = "chat"
		if _, err := s.conversations.repository.AppendEvent(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
	var o goalObservation
	if err := s.goalConversation(t.Context(), "chat", &o); err != nil || o.Sequence != 1 || o.Output != "original" {
		t.Fatal(o, err)
	}
}
