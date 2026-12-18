package agenttranscript

import (
	"encoding/json"
	"testing"
)

func TestMarshalOpenCodeArchiveRecordProjectsNativeSQLiteRows(t *testing.T) {
	line, err := MarshalOpenCodeArchiveRecord("ses_fixture", json.RawMessage(`{"id":"msg-1","role":"assistant","time":{"created":1782095815108}}`), []json.RawMessage{
		json.RawMessage(`{"id":"part-1","type":"text","text":"sanitized SQLite fixture marker"}`),
		json.RawMessage(`{"id":"part-2","type":"tool","tool":"shell","callID":"call-1","input":{"command":"pwd"}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	messages := ParseMessages(HarnessOpenCode, line)
	if len(messages) != 2 || messages[0].Role != "assistant" || messages[0].Text != "sanitized SQLite fixture marker" || messages[0].SessionID != "ses_fixture" {
		t.Fatalf("native SQLite row projection = %#v", messages)
	}
	if _, err := MarshalOpenCodeArchiveRecord("", json.RawMessage(`[]`), nil); err == nil {
		t.Fatal("non-object OpenCode message info was accepted")
	}
	if _, err := MarshalOpenCodeArchiveRecord("", json.RawMessage(`{"role":"user"}`), []json.RawMessage{json.RawMessage(`{`)}); err == nil {
		t.Fatal("invalid OpenCode native part was accepted")
	}
}
