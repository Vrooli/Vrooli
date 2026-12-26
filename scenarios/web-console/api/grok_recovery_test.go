package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"web-console/internal/sessionstore"
)

func TestGrokRecoveryRequiresMatchingUpdates(t *testing.T) {
	t.Setenv("WC_SESSION_STATE_ROOT", t.TempDir())
	path, f := newGrokTranscript(t, "old", "original")
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "summary.json"), []byte(`{"info":{"id":"original"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	old := sessionstore.Metadata{ID: "old", AgentType: sessionstore.AgentGrok, AgentSessionID: "original", LastRolloutPath: path}
	check := func(state string) {
		t.Helper()
		if archivedAgentHistoryPresent(old) || (&Server{}).planAgentRecovery(old).ThreadID != "" {
			t.Errorf("%s log accepted for resume", state)
		}
	}
	check("empty")
	if _, err := f.WriteString("{broken\n"); err != nil {
		t.Fatal(err)
	}
	check("malformed")
	grokTurn(t, f, "different", "question", "answer")
	check("mismatched")
}

func TestRecoverGrokPrivateConversation(t *testing.T) {
	ctx := context.Background()
	srv := newRecoveryTestServer(t)
	defer srv.sessions.Shutdown()
	saveOrphan(t, srv, "old", sessionstore.AgentGrok, "original")
	path, f := newGrokTranscript(t, "old", "original")
	grokTurn(t, f, "original", "saved question", "saved reply")
	offset, err := f.Seek(0, 1)
	if err != nil {
		t.Fatal(err)
	}
	srv.conversations.AppendUserEvent(ctx, "old", grokSource, "saved question")
	srv.conversations.AppendAssistantEvent(ctx, "old", grokSource, "saved reply")
	if err := srv.agentCheckpointStore.Save(ctx, AgentTranscriptCheckpoint{Source: grokSource, SourceKey: path, SessionID: "old", Cursor: strconv.FormatInt(offset, 10)}); err != nil {
		t.Fatal(err)
	}
	grokTurn(t, f, "original", "unread question", "unread reply")
	if err := srv.sessionStore.UpdateAgentInfo(ctx, "old", sessionstore.AgentInfo{AgentType: sessionstore.AgentGrok, AgentSessionID: "original", LastRolloutPath: path}); err != nil {
		t.Fatal(err)
	}
	summary := filepath.Join(filepath.Dir(path), "summary.json")
	writeSummary := func(id string) {
		if err := os.WriteFile(summary, []byte(`{"info":{"id":"`+id+`"}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeSummary("different")
	if rows := callListRecoverable(t, srv); len(rows) != 1 || rows[0].GetRecoverable() {
		t.Errorf("mismatched session offered: %v", rows)
	}
	if _, err := callRecover(t, srv, "old"); err == nil || len(srv.sessions.List()) != 0 {
		t.Fatal("launched wrong conversation")
	}
	writeSummary("original")
	sibling, other := newGrokTranscript(t, "old", "different")
	grokTurn(t, other, "different", "unrelated", "reply")
	old, _ := srv.sessionStore.Get(ctx, "old")
	old.LastRolloutPath = sibling
	if validGrokTranscript(old) {
		t.Fatal("accepted sibling transcript")
	}
	old.LastRolloutPath = path
	plan := srv.planAgentRecovery(old)
	if got := plan.Environment("next")["GROK_HOME"]; got != filepath.Dir(sessionGrokSessionsDir("next")) {
		t.Fatalf("replacement home: %q", got)
	}
	resp, err := callRecover(t, srv, "old")
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetCommandSent() != "grok --resume original\n" || resp.GetCodexHomeCopied() {
		t.Fatal(resp)
	}
	id := resp.GetNewSessionId()
	target := filepath.Join(sessionGrokSessionsDir(id), "encoded-cwd", "original", "updates.jsonl")
	meta, err := srv.sessionStore.Get(ctx, id)
	if err != nil || meta.LastRolloutPath != target {
		t.Fatalf("missing transcript binding: %v %v", meta, err)
	}
	if _, err := os.Stat(filepath.Join(sessionGrokSessionsDir(id), "encoded-cwd", "different")); !os.IsNotExist(err) {
		t.Fatalf("copied unrelated session: %v", err)
	}
	adapter := &conversationAdapter{srv: srv}
	if status := adapter.CaptureStatus(ctx, id); status.ReasonCode != "grok_resume_pending" {
		t.Fatalf("copied history marked live: %+v", status)
	}
	reader := NewGrokTailer(srv)
	defer reader.Stop()
	reader.scanForNewFiles()
	waitForEventCount(t, srv.conversations, id, 4, 3*time.Second)
	live, err := os.OpenFile(target, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	grokTurn(t, live, "original", "live question", "live reply")
	events := waitForEventCount(t, srv.conversations, id, 6, 3*time.Second).Events
	if status := adapter.CaptureStatus(ctx, id); status.ReasonCode != "" {
		t.Fatalf("live update unrecognized: %+v", status)
	}
	want := []string{"saved question", "saved reply", "unread question", "unread reply", "live question", "live reply"}
	if len(events) != len(want) {
		t.Fatal(events)
	}
	for i, event := range events {
		if event.Text != want[i] {
			t.Fatal(events)
		}
	}
}
