package communication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"reflect"
	"strings"
	"testing"
)

type fixtureAttachments [][]byte

func (f fixtureAttachments) OpenAttachment(_ context.Context, i int, _ Attachment) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(f[i])), nil
}

func TestBuildMIMERoundTripAndAttachmentVerification(t *testing.T) {
	s := exampleSnapshot()
	data := []byte("fixture bytes\x00\xff")
	sum := sha256.Sum256(data)
	s.Attachments = []Attachment{{Filename: "résumé.pdf", MediaType: "application/pdf", Disposition: "attachment", SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(data))}}
	s.TextBody = "Plain body\nwith accents é"
	s.HTMLBody = "<p>Rich body</p>"
	s.InReplyTo = "<original@example.test>"
	s.References = []string{"<original@example.test>"}
	s.Bcc = []string{"private@example.test"}
	raw, err := BuildMIME(context.Background(), s, "<command@example.test>", fixtureAttachments{data})
	if err != nil {
		t.Fatal(err)
	}
	again, err := BuildMIME(context.Background(), s, "<command@example.test>", fixtureAttachments{data})
	if err != nil || !bytes.Equal(raw, again) {
		t.Fatalf("message not stable: %v", err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "<private@example.test>" || msg.Header.Get("Message-ID") != "<command@example.test>" {
		t.Fatalf("missing routing headers: %v", msg.Header)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	mixed := multipart.NewReader(msg.Body, params["boundary"])
	body, err := mixed.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	_, altParams, err := mime.ParseMediaType(body.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	alt := multipart.NewReader(body, altParams["boundary"])
	var bodies []string
	for {
		p, e := alt.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(base64.NewDecoder(base64.StdEncoding, p))
		if e != nil {
			t.Fatal(e)
		}
		bodies = append(bodies, string(b))
	}
	if !reflect.DeepEqual(bodies, []string{s.TextBody, s.HTMLBody}) {
		t.Fatalf("body mismatch: %#v", bodies)
	}
	a, err := mixed.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	_, disposition, err := mime.ParseMediaType(a.Header.Get("Content-Disposition"))
	if err != nil || disposition["filename"] != s.Attachments[0].Filename {
		t.Fatalf("filename: %v %v", disposition, err)
	}
	content, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, a))
	if err != nil || !bytes.Equal(content, data) {
		t.Fatalf("attachment: %q %v", content, err)
	}
	if _, err = BuildMIME(context.Background(), s, "<command@example.test>", fixtureAttachments{[]byte("different")}); err == nil {
		t.Fatal("changed attachment accepted")
	}
	if _, err = BuildMIME(context.Background(), s, "<command@example.test>", nil); err == nil {
		t.Fatal("missing source accepted")
	}
	if _, err = BuildMIME(context.Background(), s, "<bad@example.test>\r\nBcc: attacker@example.test", fixtureAttachments{data}); err == nil {
		t.Fatal("header injection accepted")
	}
	s.References = []string{"not-an-id"}
	if _, err = BuildMIME(context.Background(), s, "<command@example.test>", fixtureAttachments{data}); err == nil {
		t.Fatal("invalid reference accepted")
	}
}

func TestBuildMIMEWithoutAttachments(t *testing.T) {
	s := exampleSnapshot()
	s.Attachments = nil
	s.HTMLBody = ""
	raw, err := BuildMIME(context.Background(), s, "<command@example.test>", nil)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	typ, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || typ != "multipart/alternative" {
		t.Fatalf("type %q: %v", typ, err)
	}
	part, err := multipart.NewReader(msg.Body, params["boundary"]).NextPart()
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, part))
	if err != nil || string(b) != s.TextBody {
		t.Fatalf("body %q: %v", b, err)
	}
	if strings.Contains(string(raw), "\nBcc: attacker") {
		t.Fatal("unexpected header")
	}
}
