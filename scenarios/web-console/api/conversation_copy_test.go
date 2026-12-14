package main

import (
	"context"
	"testing"
)

// appendCopyTestEvent inserts one event marked fully seen/played/listened so
// the copy test can assert per-event state is carried over verbatim.
func appendCopyTestEvent(t *testing.T, repo ConversationRepository, sessionID, id, text string, role ConversationRole) {
	t.Helper()
	if _, err := repo.AppendEvent(context.Background(), ConversationEvent{
		ID:               id,
		SessionID:        sessionID,
		Source:           "test",
		Role:             role,
		Text:             text,
		SpeechParagraphs: []string{text},
		DeliveryState:    ConversationDeliverySeen,
		TTSState:         ConversationTTSPlayed,
		ConsumptionState: ConversationConsumptionListened,
	}); err != nil {
		t.Fatalf("append event %q: %v", id, err)
	}
}

func TestSQLCopySession_PreservesHistoryStateAndSequence(t *testing.T) {
	db := setupTestDB(t)
	repo := NewSQLConversationRepository(db)
	const oldID, newID = "old-session", "new-session"

	appendCopyTestEvent(t, repo, oldID, "evt-1", "first turn", ConversationRoleUser)
	appendCopyTestEvent(t, repo, oldID, "evt-2", "second turn", ConversationRoleAssistant)
	appendCopyTestEvent(t, repo, oldID, "evt-3", "third turn", ConversationRoleAssistant)

	seen, listened := int64(2), int64(2)
	if _, err := repo.UpdateCursor(context.Background(), oldID, conversationCursorPatch{seenSequence: &seen, listenedSequence: &listened}); err != nil {
		t.Fatalf("update cursor: %v", err)
	}

	if err := repo.CopySession(context.Background(), oldID, newID); err != nil {
		t.Fatalf("copy session: %v", err)
	}

	got, err := repo.ListSession(context.Background(), newID)
	if err != nil {
		t.Fatalf("list new session: %v", err)
	}
	if len(got.Events) != 3 {
		t.Fatalf("want 3 copied events, got %d", len(got.Events))
	}

	wants := []struct {
		seq    int64
		text   string
		origID string
	}{{1, "first turn", "evt-1"}, {2, "second turn", "evt-2"}, {3, "third turn", "evt-3"}}
	for i, w := range wants {
		ev := got.Events[i]
		if ev.Sequence != w.seq || ev.Text != w.text {
			t.Errorf("event %d: got seq=%d text=%q, want seq=%d text=%q", i, ev.Sequence, ev.Text, w.seq, w.text)
		}
		if ev.SessionID != newID {
			t.Errorf("event %d: session id not rekeyed to %q: %q", i, newID, ev.SessionID)
		}
		if ev.ID == w.origID {
			t.Errorf("event %d: id should be regenerated, still %q", i, ev.ID)
		}
		if ev.DeliveryState != ConversationDeliverySeen || ev.TTSState != ConversationTTSPlayed || ev.ConsumptionState != ConversationConsumptionListened {
			t.Errorf("event %d: per-event state not preserved: delivery=%q tts=%q consumption=%q", i, ev.DeliveryState, ev.TTSState, ev.ConsumptionState)
		}
	}

	if got.Cursor.LastSeenSequence != 2 || got.Cursor.LastListenedSequence != 2 {
		t.Errorf("cursor not preserved: %+v", got.Cursor)
	}

	// A freshly appended event must continue numbering after the copied tail,
	// not collide with sequence 1..3.
	next, err := repo.AppendEvent(context.Background(), ConversationEvent{ID: "evt-new", SessionID: newID, Role: ConversationRoleAssistant, Text: "fourth turn", SpeechParagraphs: []string{"fourth turn"}})
	if err != nil {
		t.Fatalf("append after copy: %v", err)
	}
	if next.Sequence != 4 {
		t.Errorf("next sequence after copy: got %d, want 4", next.Sequence)
	}

	// The source session is untouched by the copy.
	src, err := repo.ListSession(context.Background(), oldID)
	if err != nil {
		t.Fatalf("list old session: %v", err)
	}
	if len(src.Events) != 3 {
		t.Errorf("source session mutated by copy: got %d events, want 3", len(src.Events))
	}
}

func TestSQLCopySessionKeepsEarlyReplacementOutputAfterCopiedHistory(t *testing.T) {
	db := setupTestDB(t)
	repo := NewSQLConversationRepository(db)
	const oldID, newID = "recover-source", "replacement-pane"
	appendCopyTestEvent(t, repo, oldID, "old-1", "prior user turn", ConversationRoleUser)
	appendCopyTestEvent(t, repo, oldID, "old-2", "prior assistant turn", ConversationRoleAssistant)
	appendCopyTestEvent(t, repo, newID, "new-1", "replacement pane started", ConversationRoleAssistant)

	if err := repo.CopySession(context.Background(), oldID, newID); err != nil {
		t.Fatalf("copy with early replacement output: %v", err)
	}
	state, err := repo.ListSession(context.Background(), newID)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Events) != 3 {
		t.Fatalf("replacement history length = %d, want 3", len(state.Events))
	}
	want := []struct {
		sequence int64
		text     string
	}{{1, "prior user turn"}, {2, "prior assistant turn"}, {3, "replacement pane started"}}
	for i, expected := range want {
		if state.Events[i].Sequence != expected.sequence || state.Events[i].Text != expected.text {
			t.Errorf("event %d = seq %d text %q, want seq %d text %q", i, state.Events[i].Sequence, state.Events[i].Text, expected.sequence, expected.text)
		}
	}
	next, err := repo.AppendEvent(context.Background(), ConversationEvent{ID: "new-2", SessionID: newID, Role: ConversationRoleAssistant, Text: "after recovery"})
	if err != nil {
		t.Fatal(err)
	}
	if next.Sequence != 4 {
		t.Errorf("next replacement sequence = %d, want 4", next.Sequence)
	}
}

func TestSQLCopySession_MissingSourceIsNoop(t *testing.T) {
	db := setupTestDB(t)
	repo := NewSQLConversationRepository(db)
	if err := repo.CopySession(context.Background(), "missing", "dest"); err != nil {
		t.Fatalf("copy with missing source should be a no-op, got %v", err)
	}
	got, err := repo.ListSession(context.Background(), "dest")
	if err != nil {
		t.Fatalf("list dest: %v", err)
	}
	if len(got.Events) != 0 {
		t.Errorf("want 0 events for dest with no source, got %d", len(got.Events))
	}
}

func TestInMemoryCopySession_PreservesHistoryAndSequence(t *testing.T) {
	repo := NewInMemoryConversationRepository()
	const oldID, newID = "old", "new"
	appendCopyTestEvent(t, repo, oldID, "e1", "alpha", ConversationRoleUser)
	appendCopyTestEvent(t, repo, oldID, "e2", "beta", ConversationRoleAssistant)

	if err := repo.CopySession(context.Background(), oldID, newID); err != nil {
		t.Fatalf("copy: %v", err)
	}
	got, _ := repo.ListSession(context.Background(), newID)
	if len(got.Events) != 2 {
		t.Fatalf("want 2 copied events, got %d", len(got.Events))
	}
	if got.Events[0].SessionID != newID || got.Events[0].ID == "e1" {
		t.Errorf("event not rekeyed/regenerated: id=%q session=%q", got.Events[0].ID, got.Events[0].SessionID)
	}

	next, err := repo.AppendEvent(context.Background(), ConversationEvent{ID: "e3", SessionID: newID, Role: ConversationRoleAssistant, Text: "gamma"})
	if err != nil {
		t.Fatalf("append after copy: %v", err)
	}
	if next.Sequence != 3 {
		t.Errorf("next sequence after copy: got %d, want 3", next.Sequence)
	}
}

func TestInMemoryCopySessionKeepsEarlyReplacementOutputAfterCopiedHistory(t *testing.T) {
	repo := NewInMemoryConversationRepository()
	const oldID, newID = "recover-source-memory", "replacement-memory"
	appendCopyTestEvent(t, repo, oldID, "old-memory", "prior turn", ConversationRoleUser)
	appendCopyTestEvent(t, repo, newID, "new-memory", "early replacement output", ConversationRoleAssistant)
	if err := repo.CopySession(context.Background(), oldID, newID); err != nil {
		t.Fatal(err)
	}
	state, err := repo.ListSession(context.Background(), newID)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Events) != 2 || state.Events[0].Sequence != 1 || state.Events[1].Sequence != 2 || state.Events[1].Text != "early replacement output" {
		t.Fatalf("merged replacement history = %+v", state.Events)
	}
	next, err := repo.AppendEvent(context.Background(), ConversationEvent{ID: "after-memory", SessionID: newID, Role: ConversationRoleAssistant, Text: "after recovery"})
	if err != nil {
		t.Fatal(err)
	}
	if next.Sequence != 3 {
		t.Errorf("next replacement sequence = %d, want 3", next.Sequence)
	}
}

func TestSQLConversationRepository_PreservesOptionalNativeProvenance(t *testing.T) {
	db := setupTestDB(t)
	repo := NewSQLConversationRepository(db)
	want := &NativeProvenance{Provider: "codex", SessionID: "native-session", TurnID: "turn-4", MessageID: "message-9", BoundaryID: "boundary-4", CompactionLineage: "lineage-a"}
	if _, err := repo.AppendEvent(context.Background(), ConversationEvent{ID: "provenance-event", SessionID: "provenance-session", Source: "codex_tailer", Role: ConversationRoleAssistant, Text: "answer", NativeProvenance: want}); err != nil {
		t.Fatalf("append: %v", err)
	}
	got, found, err := repo.GetEvent(context.Background(), "provenance-session", "provenance-event")
	if err != nil || !found {
		t.Fatalf("get: found=%t err=%v", found, err)
	}
	if got.NativeProvenance == nil || *got.NativeProvenance != *want {
		t.Fatalf("native provenance = %+v, want %+v", got.NativeProvenance, want)
	}
}

// A replacement can already have output (or an empty cursor) by the time
// recovery copies history. Neither is evidence that the old replies were read.
func TestCopySessionRepeatedRecoveryPreservesUnreadAndThreads(t *testing.T) {
	type repository interface {
		ConversationRepository
		conversationProjector
		conversationThreadStore
	}
	for name, repo := range map[string]repository{"sqlite": NewSQLConversationRepository(setupTestDB(t)), "memory": NewInMemoryConversationRepository()} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			appendRow := func(session, id, thread string) {
				t.Helper()
				if _, err := repo.AppendEvent(ctx, ConversationEvent{ID: id, SessionID: session, Role: ConversationRoleAssistant, Kind: "message", Text: id, ThreadID: thread, Source: "test"}); err != nil {
					t.Fatal(err)
				}
			}
			appendRow("original", "read", "")
			appendRow("original", "unread", "")
			appendRow("original", "worker", "agent-1")
			if err := repo.UpsertThread(ctx, "original", ConversationThread{ThreadID: "agent-1", Kind: "subagent", Label: "Reviewer"}); err != nil {
				t.Fatal(err)
			}
			seen := int64(1)
			if _, err := repo.UpdateCursor(ctx, "original", conversationCursorPatch{seenSequence: &seen}); err != nil {
				t.Fatal(err)
			}
			source := "original"
			for i, target := range []string{"first", "second"} {
				appendRow(target, "startup-"+target, "")
				if err := repo.CopySession(ctx, source, target); err != nil {
					t.Fatal(err)
				}
				appendRow(target, "live-"+target, "")
				page, err := repo.ListProjectionPage(ctx, target, ConversationProjectionQuery{Limit: 1})
				if err != nil {
					t.Fatal(err)
				}
				if page.State.Cursor.LastSeenSequence != 1 || page.State.Cursor.LastListenedSequence != 0 {
					t.Errorf("%s recovery advanced cursor: %+v", target, page.State.Cursor)
				}
				if page.Unread == nil || page.Unread.FirstSequence != 2 || page.Unread.Count != int64(3+2*i) {
					t.Errorf("%s unread receipt: %+v", target, page.Unread)
				} else if event, ok, err := repo.GetEvent(ctx, target, page.Unread.FirstEventID); err != nil || !ok || event.Text != "unread" {
					t.Errorf("%s lost first unread event: %+v %v", target, event, err)
				}
				threads, err := repo.ListThreadSummaries(ctx, target)
				if err != nil || len(threads) != 1 || threads[0].Label != "Reviewer" {
					t.Errorf("%s missing thread: %+v %v", target, threads, err)
				}
				source = target
			}
		})
	}
}

func TestCopySessionMergesOnlyContiguousAcknowledgements(t *testing.T) {
	for name, repo := range map[string]ConversationRepository{"sqlite": NewSQLConversationRepository(setupTestDB(t)), "memory": NewInMemoryConversationRepository()} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			appendCopyTestEvent(t, repo, "source", "a", "seen and heard", ConversationRoleAssistant)
			appendCopyTestEvent(t, repo, "source", "b", "seen only", ConversationRoleAssistant)
			appendCopyTestEvent(t, repo, "destination", "c", "startup", ConversationRoleAssistant)
			one, two := int64(1), int64(2)
			for id, patch := range map[string]conversationCursorPatch{"source": {seenSequence: &two, listenedSequence: &one}, "destination": {seenSequence: &one, listenedSequence: &one}} {
				if _, err := repo.UpdateCursor(ctx, id, patch); err != nil {
					t.Fatal(err)
				}
			}
			if err := repo.CopySession(ctx, "source", "destination"); err != nil {
				t.Fatal(err)
			}
			got, err := repo.SessionCursor(ctx, "destination")
			if err != nil || got.LastSeenSequence != 3 || got.LastListenedSequence != 1 {
				t.Fatalf("merged cursor: %+v %v", got, err)
			}
		})
	}
}
