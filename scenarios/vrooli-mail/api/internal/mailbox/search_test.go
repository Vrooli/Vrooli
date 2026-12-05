package mailbox

import (
	"encoding/base64"
	"strings"
	"testing"

	"vrooli-mail/internal/gmail"
)

func TestMatchesCapturedUsesLiteralHeadersAndBoundedPlainText(t *testing.T) {
	body := base64.RawURLEncoding.EncodeToString([]byte("Synthetic Project Phoenix"))
	m := gmail.Message{Snippet: "Recent note", Payload: &gmail.MessagePart{MimeType: "multipart/mixed", Headers: []gmail.MessageHeader{{Name: "Subject", Value: "Quarterly Report"}, {Name: "To", Value: "reader@example.test"}}, Parts: []gmail.MessagePart{{MimeType: "text/plain; charset=utf-8", Body: gmail.PartBody{Data: body}}, {MimeType: "text/plain", Filename: "private.txt", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString([]byte("attachment secret"))}}, {MimeType: "text/html", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString([]byte("html secret"))}}}}}
	for _, q := range []string{"quarterly report", "READER@example.test", "project phoenix", "recent note"} {
		if !MatchesCaptured(m, q) {
			t.Fatalf("missing %q", q)
		}
	}
	for _, q := range []string{"quarterly%", "attachment secret", "html secret", "unrelated"} {
		if MatchesCaptured(m, q) {
			t.Fatalf("unexpected %q", q)
		}
	}
	m.Payload.Parts = append(m.Payload.Parts, gmail.MessagePart{MimeType: "text/plain", Headers: []gmail.MessageHeader{{Name: "Content-Disposition", Value: "attachment"}}, Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString([]byte("nameless attachment"))}})
	if MatchesCaptured(m, "nameless attachment") {
		t.Fatal("attachment disposition was searched")
	}
	m.Payload.Parts[0].Body.Data = strings.Repeat("a", 90_001)
	if MatchesCaptured(m, "phoenix") {
		t.Fatal("oversized body searched")
	}
}
