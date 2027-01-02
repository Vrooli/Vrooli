package mailtext

import (
	"encoding/base64"
	"testing"

	"vrooli-mail/internal/gmail"
)

func TestDecodePartUsesExplicitCharsetWithoutLoss(t *testing.T) {
	for name, tc := range map[string]struct {
		charset string
		data    []byte
		want    string
	}{
		"UTF8":        {"utf-8", []byte("café"), "café"},
		"Windows1252": {"windows-1252", []byte{'c', 'a', 'f', 0xe9, ' ', 0x80}, "café €"},
		"ShiftJIS":    {"shift_jis", []byte{0x93, 0xfa, 0x96, 0x7b}, "日本"},
	} {
		t.Run(name, func(t *testing.T) {
			p := &gmail.MessagePart{MimeType: "text/plain; charset=" + tc.charset, Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(tc.data), Size: int64(len(tc.data))}}
			got, ok := DecodePart(p, 100, 100, true)
			if !ok || got != tc.want {
				t.Fatalf("got=%q ok=%v want=%q", got, ok, tc.want)
			}
		})
	}
}

func TestDecodePartRefusesAmbiguousInvalidAndOversizedBytes(t *testing.T) {
	for name, tc := range map[string]struct {
		mime  string
		data  []byte
		size  int64
		limit int
	}{
		"unknown charset":     {"text/plain; charset=not-real", []byte("hello"), 5, 20},
		"unlabelled non-UTF8": {"text/plain", []byte{0xff}, 1, 20},
		"invalid UTF8":        {"text/plain; charset=utf-8", []byte{0xc3}, 1, 20},
		"non-ASCII":           {"text/plain; charset=us-ascii", []byte{0xe9}, 1, 20},
		"truncated ShiftJIS":  {"text/plain; charset=shift_jis", []byte{0x93}, 1, 20},
		"missing bytes":       {"text/plain", []byte("a"), 2, 20},
		"oversized input":     {"text/plain", []byte("abc"), 3, 2},
		"NUL":                 {"text/plain", []byte{'a', 0}, 2, 20},
	} {
		t.Run(name, func(t *testing.T) {
			p := &gmail.MessagePart{MimeType: tc.mime, Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(tc.data), Size: tc.size}}
			if got, ok := DecodePart(p, tc.limit, 20, true); ok {
				t.Fatalf("accepted %q", got)
			}
		})
	}
}

func TestDecodePartUsesCapturedContentTypeHeader(t *testing.T) {
	data := []byte{'c', 'a', 'f', 0xe9}
	p := &gmail.MessagePart{MimeType: "text/plain", Headers: []gmail.MessageHeader{{Name: "Content-Type", Value: "text/plain; charset=windows-1252"}}, Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(data), Size: int64(len(data))}}
	got, ok := DecodePart(p, 64, 64, true)
	if !ok || got != "café" {
		t.Fatalf("got=%q ok=%v", got, ok)
	}
	p.Headers = append(p.Headers, p.Headers[0])
	if _, ok = DecodePart(p, 64, 64, true); ok {
		t.Fatal("duplicate charset header accepted")
	}
	p.Headers = p.Headers[:1]
	p.Headers[0].Value = "text/html; charset=windows-1252"
	if _, ok = DecodePart(p, 64, 64, true); ok {
		t.Fatal("conflicting media type accepted")
	}
	p.MimeType = "text/plain; charset=utf-8"
	p.Headers[0].Value = "text/plain; charset=windows-1252"
	if _, ok = DecodePart(p, 64, 64, true); ok {
		t.Fatal("conflicting charset accepted")
	}
}

func TestDecodePartDoesNotTreatKnownMissingBytesAsEmpty(t *testing.T) {
	p := &gmail.MessagePart{MimeType: "text/plain", Body: gmail.PartBody{Size: 5}}
	if _, ok := DecodePart(p, 64, 64, false); ok {
		t.Fatal("known missing bytes accepted")
	}
}
