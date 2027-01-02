package agenttranscript

import "testing"

func TestOpenCodeV2MessagePagePreservesConsumerIdentityAndPartSemantics(t *testing.T) {
	page, err := ParseOpenCodeV2MessagePage([]byte(`{"data":[
		{"id":"assistant-1","type":"assistant","time":{"created":12,"completed":13},"content":[
			{"type":"reasoning","text":"hidden"},{"type":"text","text":"hello"},{"type":"text","text":"  "},{"type":"text","text":"there"}]},
		{"id":"user-1","type":"user","text":"","time":{"created":14}},
		{"id":"system-1","type":"system","text":"ignored"}],"cursor":{"next":"page-2"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if page.Next != "page-2" || len(page.Messages) != 2 {
		t.Fatalf("page = %+v", page)
	}
	assistant := page.Messages[0]
	if assistant.ID != "assistant-1" || assistant.Role != "assistant" || assistant.Created != 12 || assistant.Completed != 13 || len(assistant.Parts) != 2 {
		t.Fatalf("assistant projection = %+v", assistant)
	}
	if assistant.Parts[0] != (OpenCodeV2Part{ID: "assistant-1_1", MessageID: "assistant-1", Type: "text", Text: "hello"}) || assistant.Parts[1].ID != "assistant-1_3" {
		t.Fatalf("assistant parts lost original indexes: %+v", assistant.Parts)
	}
	user := page.Messages[1]
	if user.ID != "user-1" || user.Role != "user" || user.Created != 14 || len(user.Parts) != 1 || user.Parts[0] != (OpenCodeV2Part{ID: "user-1_text", MessageID: "user-1", Type: "text", Text: ""}) {
		t.Fatalf("empty user projection changed: %+v", user)
	}
	if _, err := ParseOpenCodeV2MessagePage([]byte(`{"data":[`)); err == nil {
		t.Fatal("malformed OpenCode V2 page was accepted")
	}
}
