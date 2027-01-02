package mailbox

import (
	"encoding/base64"
	"reflect"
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

func TestCapturedPlainTextAndSearchRespectDeclaredCharset(t *testing.T) {
	data := []byte{'c', 'a', 'f', 0xe9}
	part := gmail.MessagePart{MimeType: "text/plain", Headers: []gmail.MessageHeader{{Name: "Content-Type", Value: "text/plain; charset=windows-1252"}}, Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(data), Size: int64(len(data))}}
	text, ok := PlainText(&part)
	if !ok || text != "café" || !MatchesCaptured(gmail.Message{Payload: &part}, "CAFÉ") {
		t.Fatalf("text=%q ok=%v", text, ok)
	}
	part.Headers[0].Value = "text/plain; charset=unknown-charset"
	if _, ok = PlainText(&part); ok || MatchesCaptured(gmail.Message{Payload: &part}, "café") {
		t.Fatal("unknown charset was guessed")
	}
}

func TestSearchMatchesDecodedHeaderText(t *testing.T) {
	m := gmail.Message{Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "Subject", Value: "=?windows-1252?Q?caf=E9?="}}}}
	if !MatchesCaptured(m, "CAFÉ") {
		t.Fatal("decoded subject was not searchable")
	}
}

func TestMatchCapturedIdentifiesTheMatchingSource(t *testing.T) {
	m := gmail.Message{Snippet: "preview", Payload: &gmail.MessagePart{MimeType: "multipart/mixed", Headers: []gmail.MessageHeader{{Name: "Subject", Value: "=?UTF-8?Q?Quarterly_report?="}}, Parts: []gmail.MessagePart{{MimeType: "text/plain", Filename: "private.txt", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString([]byte("needle"))}}, {MimeType: "multipart/alternative", Parts: []gmail.MessagePart{{MimeType: "text/plain", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString([]byte("Project Phoenix"))}}}}}}}
	for _, tc := range []struct {
		query, source string
		path          []uint32
	}{{"preview", "snippet", nil}, {"quarterly report", "header:subject", nil}, {"project phoenix", "plain_text", []uint32{1, 0}}} {
		got, ok := MatchCaptured(m, tc.query)
		if !ok || got.Source != tc.source || !reflect.DeepEqual(got.PartPath, tc.path) {
			t.Fatalf("query %q: %+v %t", tc.query, got, ok)
		}
	}
	if _, ok := MatchCaptured(m, "needle"); ok {
		t.Fatal("attributed an attachment")
	}
}

func TestSearchExcludesWholeAttachedOrMalformedSubtrees(t *testing.T) {
	child := gmail.MessagePart{MimeType: "text/plain", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString([]byte("hidden attached text"))}}
	for _, tc := range []struct {
		name   string
		parent gmail.MessagePart
	}{
		{"filename", gmail.MessagePart{MimeType: "message/rfc822", Filename: "forward.eml", Parts: []gmail.MessagePart{child}}},
		{"attachment reference", gmail.MessagePart{MimeType: "multipart/mixed", Body: gmail.PartBody{AttachmentID: "part"}, Parts: []gmail.MessagePart{child}}},
		{"attachment disposition", gmail.MessagePart{MimeType: "multipart/mixed", Headers: []gmail.MessageHeader{{Name: "Content-Disposition", Value: "attachment"}}, Parts: []gmail.MessagePart{child}}},
		{"malformed disposition", gmail.MessagePart{MimeType: "multipart/mixed", Headers: []gmail.MessageHeader{{Name: "Content-Disposition", Value: "attachment; filename=\"unterminated"}}, Parts: []gmail.MessagePart{child}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := gmail.Message{Payload: &gmail.MessagePart{MimeType: "multipart/mixed", Parts: []gmail.MessagePart{tc.parent, {MimeType: "text/plain", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString([]byte("visible body"))}}}}}
			if evidence, ok := MatchCaptured(m, "hidden attached text"); ok {
				t.Fatalf("attachment attributed: %+v", evidence)
			}
			if evidence, ok := MatchCaptured(m, "visible body"); !ok || evidence.Source != "plain_text" || !reflect.DeepEqual(evidence.PartPath, []uint32{1}) {
				t.Fatalf("sibling missing: %+v %t", evidence, ok)
			}
		})
	}
}
