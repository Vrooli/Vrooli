package mailbox

import (
	"encoding/base64"
	"strings"
	"testing"

	"vrooli-mail/internal/gmail"
)

func htmlPart(source string) gmail.MessagePart {
	return gmail.MessagePart{MimeType: "text/html; charset=utf-8", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString([]byte(source)), Size: int64(len(source))}}
}

func TestHTMLTextFallbackShowsUntrustedTextWithoutExecutingMarkup(t *testing.T) {
	part := htmlPart(`<html><head><title>hidden title</title><style>.x{display:none}</style></head><body><h1>Welcome &amp; hello</h1><script>steal()</script><p>Read <a href="https://example.invalid/path">details</a><img src="https://example.invalid/pixel" alt="diagram"></p></body></html>`)
	text, ok := HTMLTextFallback(&part)
	if !ok || !strings.Contains(text, "Welcome & hello") || !strings.Contains(text, "details") || !strings.Contains(text, "https://example.invalid/path") || !strings.Contains(text, "[image: diagram]") {
		t.Fatalf("text=%q ok=%v", text, ok)
	}
	for _, hidden := range []string{"steal()", "display:none", "hidden title", "example.invalid/pixel"} {
		if strings.Contains(text, hidden) {
			t.Fatalf("unexpected markup %q in %q", hidden, text)
		}
	}
}

func TestHTMLTextFallbackRefusesAttachmentsAndUnsupportedInputs(t *testing.T) {
	for name, mutate := range map[string]func(*gmail.MessagePart){
		"filename": func(p *gmail.MessagePart) { p.Filename = "attachment.html" },
		"attachment disposition": func(p *gmail.MessagePart) {
			p.Headers = []gmail.MessageHeader{{Name: "Content-Disposition", Value: "attachment"}}
		},
		"remote body":     func(p *gmail.MessagePart) { p.Body.AttachmentID = "remote" },
		"unknown charset": func(p *gmail.MessagePart) { p.MimeType = "text/html; charset=unknown-charset" },
		"invalid base64":  func(p *gmail.MessagePart) { p.Body.Data = "!" },
		"oversized": func(p *gmail.MessagePart) {
			p.Body.Data = strings.Repeat("a", base64.URLEncoding.EncodedLen(512<<10)+1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := htmlPart("<p>Hello</p>")
			mutate(&p)
			if _, ok := HTMLTextFallback(&p); ok {
				t.Fatal("unsupported source accepted")
			}
		})
	}
	part := htmlPart(`<script>alert(1)</script><a href="javascript:bad()">link</a>`)
	text, ok := HTMLTextFallback(&part)
	if !ok || text != "link" {
		t.Fatalf("text=%q ok=%v", text, ok)
	}
}

func TestHTMLTextFallbackDecodesDeclaredInternationalCharset(t *testing.T) {
	data := []byte{'<', 'p', '>', 'c', 'a', 'f', 0xe9, '<', '/', 'p', '>'}
	part := gmail.MessagePart{MimeType: "text/html", Headers: []gmail.MessageHeader{{Name: "Content-Type", Value: "text/html; charset=windows-1252"}}, Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(data), Size: int64(len(data))}}
	text, ok := HTMLTextFallback(&part)
	if !ok || text != "café" {
		t.Fatalf("text=%q ok=%v", text, ok)
	}
}

func TestHTMLTextFallbackBoundsOutputAndFindsNestedBody(t *testing.T) {
	child := htmlPart("<p>" + strings.Repeat("界", 30000) + "</p>")
	root := gmail.MessagePart{MimeType: "multipart/alternative", Parts: []gmail.MessagePart{child}}
	text, ok := HTMLTextFallback(&root)
	if !ok || len(text) > 64<<10 || !strings.HasPrefix(text, "界") {
		t.Fatalf("len=%d ok=%v", len(text), ok)
	}
}
