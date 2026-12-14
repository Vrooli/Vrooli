package opencode

import (
	"reflect"
	"strings"
	"testing"
)

func userMsg(id string, created int64, text string) MessageWithParts {
	m := MessageWithParts{Parts: []Part{{Type: "text", Text: text}}}
	m.Info.ID = id
	m.Info.Role = "user"
	m.Info.Time.Created = created
	return m
}

func assistantMsg(id string, created, completed int64, parts ...Part) MessageWithParts {
	m := MessageWithParts{Parts: parts}
	m.Info.ID = id
	m.Info.Role = "assistant"
	m.Info.Time.Created = created
	m.Info.Time.Completed = completed
	return m
}

func TestNormalize_UserAndCompletedAssistant(t *testing.T) {
	msgs := []MessageWithParts{
		userMsg("m1", 100, "hi"),
		assistantMsg("m2", 110, 200,
			Part{Type: "step-start"},
			Part{Type: "text", Text: "hello back"},
			Part{Type: "step-finish"},
		),
	}
	emissions, cur := Normalize(msgs, Cursor{})
	if len(emissions) != 2 {
		t.Fatalf("expected 2 emissions, got %d: %+v", len(emissions), emissions)
	}
	if emissions[0].Role != "user" || emissions[0].Text != "hi" {
		t.Fatalf("user emission wrong: %+v", emissions[0])
	}
	if emissions[1].Role != "assistant" || emissions[1].Text != "hello back" {
		t.Fatalf("assistant emission wrong: %+v", emissions[1])
	}
	if cur.LastUserCreated != 100 || cur.LastAssistantCompleted != 200 {
		t.Fatalf("cursor not advanced: %+v", cur)
	}
}

func TestNormalize_PreservesToolCallInSelectableConversationText(t *testing.T) {
	msg := assistantMsg("tool-message", 100, 200,
		Part{ID: "tool-part", Type: "tool", Tool: "bash", CallID: "call-7", Input: []byte(`{"command":"pwd"}`)},
	)
	emissions, _ := Normalize([]MessageWithParts{msg}, Cursor{})
	if len(emissions) != 1 || !strings.Contains(emissions[0].Text, "Tool call: bash") || !strings.Contains(emissions[0].Text, "call-7") || !strings.Contains(emissions[0].Text, "pwd") {
		t.Fatalf("tool call not present in selectable emission: %+v", emissions)
	}
}

func TestNormalize_SkipsIncompleteAssistantAndEmptyText(t *testing.T) {
	msgs := []MessageWithParts{
		assistantMsg("m1", 110, 0, Part{Type: "text", Text: "streaming..."}), // not complete
		assistantMsg("m2", 120, 130, Part{Type: "text", Text: "   "}),        // empty after trim
		userMsg("m3", 140, ""), // empty user
	}
	emissions, cur := Normalize(msgs, Cursor{})
	if len(emissions) != 0 {
		t.Fatalf("expected no emissions, got %+v", emissions)
	}
	if !reflect.DeepEqual(cur, Cursor{}) {
		t.Fatalf("cursor should not advance on skipped messages: %+v", cur)
	}
}

func TestNormalize_IdempotentAcrossReconciliation(t *testing.T) {
	msgs := []MessageWithParts{
		userMsg("m1", 100, "hi"),
		assistantMsg("m2", 110, 200, Part{Type: "text", Text: "hello"}),
	}
	first, cur := Normalize(msgs, Cursor{})
	if len(first) != 2 {
		t.Fatalf("first pass should emit 2, got %d", len(first))
	}
	// Re-running full history with the advanced cursor emits nothing.
	second, cur2 := Normalize(msgs, cur)
	if len(second) != 0 {
		t.Fatalf("second pass should emit 0, got %d: %+v", len(second), second)
	}
	if !reflect.DeepEqual(cur2, cur) {
		t.Fatalf("cursor changed on idempotent re-run: %+v -> %+v", cur, cur2)
	}

	// A new turn appended later emits only the new messages.
	msgs = append(msgs,
		userMsg("m3", 300, "again"),
		assistantMsg("m4", 310, 400, Part{Type: "text", Text: "sure"}),
	)
	third, _ := Normalize(msgs, cur)
	if len(third) != 2 || third[0].Text != "again" || third[1].Text != "sure" {
		t.Fatalf("third pass should emit only the new turn, got %+v", third)
	}
}

func TestNormalizeCollisionsAndLateParts(t *testing.T) {
	messages := []MessageWithParts{
		userMsg("a", 10, "first"), userMsg("b", 10, "second"),
		assistantMsg("c", 11, 20), assistantMsg("d", 12, 30, Part{Type: "text", Text: "ready"}),
	}
	first, checkpoint := Normalize(messages, Cursor{LastUserCreated: 10})
	if len(first) != 3 {
		t.Fatalf("migration dropped messages: %+v", first)
	}
	messages[2].Parts = []Part{{Type: "text", Text: "late"}}
	messages = append(messages, userMsg("e", 10, "same time"))
	for range 2 {
		next, saved := Normalize(messages, checkpoint)
		if len(next) != 2 || next[0].MessageID != "c" || next[1].MessageID != "e" {
			t.Fatalf("retry: %+v", next)
		}
		if again, _ := Normalize(messages, saved); len(again) != 0 {
			t.Fatalf("duplicates: %+v", again)
		}
	}
}
