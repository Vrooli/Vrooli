package agenttranscript

import "testing"

func TestParseCodexRecordPreservesLivePreviewAndIdentity(t *testing.T) {
	line := []byte(`{"type":"event_msg","timestamp":"2026-01-02T03:04:05Z","payload":{"type":"agent_message","message":"hello"}}`)
	preview := ParseCodexRecord(line)
	if preview.Envelope != "event_msg" || preview.PayloadType != "agent_message" || len(preview.Messages) != 1 || preview.Messages[0].Text != "hello" || preview.Messages[0].OccurredAt.IsZero() || preview.Messages[0].Kind != KindMessage {
		t.Fatalf("%+v", preview)
	}
	if rows := ParseMessages(HarnessCodex, line); len(rows) != 0 {
		t.Fatal("stateless archive readers would duplicate the paired response item")
	}
	item := ParseCodexRecord([]byte(`{"type":"response_item","payload":{"type":"message","id":"item-7","role":"assistant","content":[{"type":"output_text","text":"hello"}]}}`))
	if item.ItemID != "item-7" || len(item.Messages) != 1 || item.Messages[0].Text != "hello" {
		t.Fatalf("%+v", item)
	}
}
