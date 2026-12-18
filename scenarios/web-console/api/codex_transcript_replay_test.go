package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"web-console/backends/codex"
)

func TestCodexTailerRepeatedTurnsAcrossMirrorCheckpoint(t *testing.T) {
	srv, sess := newCodexTailerTestServer(t)
	ctx := context.Background()
	db := setupTestDB(t)
	srv.agentCheckpointStore = NewInMemoryAgentTranscriptCheckpointStore()
	dir := filepath.Join(sessionCodexSessionsDir(sess.ID), time.Now().Format("2006/01/02"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-repeats.jsonl")
	appendLines := func(lines ...string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		for _, line := range lines {
			if _, err := f.WriteString(line + "\n"); err != nil {
				t.Fatal(err)
			}
		}
	}
	scan := func(want ...string) {
		t.Helper()
		srv.conversations = NewConversationStoreWithRepository(NewSQLConversationRepository(db))
		reader := NewCodexTailer(srv)
		reader.scanForNewFiles()
		reader.Stop()
		events := srv.conversations.ListSession(ctx, sess.ID).Events
		if len(events) != len(want) {
			t.Fatalf("want %d messages, got %d", len(want), len(events))
		}
		for i, text := range want {
			p := events[i].NativeProvenance
			if p == nil || p.Provider != "codex" || p.TurnID != "" || p.MessageID == "" {
				t.Fatalf("unexpected rollout provenance: %+v", p)
			}
			adapter := codexConversationAdapter{owner: &codex.ManagedOwner{}}
			check, err := adapter.Preflight(ctx, events[i], ConversationControlPreflight{})
			if err != nil || check.Decision != ControlStaleTarget {
				t.Fatalf("rollout should not authorize a fork: %+v %v", check, err)
			}
			if events[i].Text != text {
				t.Fatalf("event %d: %q", i, events[i].Text)
			}
		}
	}
	const userEvent = `{"type":"event_msg","payload":{"type":"user_message","message":"continue"}}`
	const userItem = `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"continue"}]}}`
	const replyEvent = `{"type":"event_msg","payload":{"type":"agent_message","text":"done"}}`
	const replyItem = `{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]}}`
	appendLines(userEvent)
	scan("continue")
	appendLines(userItem, replyEvent, replyItem, userEvent, userItem, replyEvent, replyItem, replyItem)
	want := []string{"continue", "done", "continue", "done", "done"}
	scan(want...)
	const blocks = `{"type":"response_item","payload":{"type":"message","id":"m1","role":"assistant","content":[{"type":"output_text","text":"again"},{"type":"output_text","text":"again"}]}}`
	const legacyReply = `{"type":"event_msg","payload":{"type":"agent_message","message":"done"}}`
	appendLines(legacyReply)
	want = append(want, "done")
	scan(want...)
	appendLines(replyItem, blocks, blocks)
	want = append(want, "again", "again")
	scan(want...)
	srv.agentCheckpointStore = NewInMemoryAgentTranscriptCheckpointStore()
	scan(want...)
}
