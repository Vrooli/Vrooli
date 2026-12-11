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

func TestBuildMIMEPlacesReviewedInlineResourcesWithHTML(t *testing.T) {
	s := exampleSnapshot()
	inline, file := []byte("image bytes"), []byte("file bytes")
	makeAttachment := func(name, disposition, id string, data []byte) Attachment {
		sum := sha256.Sum256(data)
		return Attachment{Filename: name, MediaType: "application/octet-stream", Disposition: disposition, ContentID: id, SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(data))}
	}
	s.HTMLBody = `<p>Hello<img src="cid:logo@example.test"></p>`
	s.Attachments = []Attachment{makeAttachment("logo.png", "inline", "logo@example.test", inline), makeAttachment("report.pdf", "attachment", "", file)}
	raw, err := BuildMIME(context.Background(), s, "<command@example.test>", fixtureAttachments{inline, file})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	typeAndReader := func(part *multipart.Part, want string) *multipart.Reader {
		t.Helper()
		kind, params, e := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if e != nil || kind != want {
			t.Fatalf("type=%q err=%v", kind, e)
		}
		return multipart.NewReader(part, params["boundary"])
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
	alt := typeAndReader(body, "multipart/alternative")
	plain, err := alt.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	textBytes, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, plain))
	if err != nil || string(textBytes) != s.TextBody {
		t.Fatalf("plain=%q err=%v", textBytes, err)
	}
	relatedPart, err := alt.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	related := typeAndReader(relatedPart, "multipart/related")
	htmlPart, err := related.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	htmlBytes, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, htmlPart))
	if err != nil || string(htmlBytes) != s.HTMLBody {
		t.Fatalf("html=%q err=%v", htmlBytes, err)
	}
	image, err := related.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	imageBytes, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, image))
	if err != nil || !bytes.Equal(imageBytes, inline) || image.Header.Get("Content-ID") != "<logo@example.test>" || !strings.HasPrefix(image.Header.Get("Content-Disposition"), "inline") {
		t.Fatalf("image=%q header=%v err=%v", imageBytes, image.Header, err)
	}
	if _, err = related.NextPart(); err != io.EOF {
		t.Fatalf("unexpected related part: %v", err)
	}
	regular, err := mixed.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	fileBytes, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, regular))
	if err != nil || !bytes.Equal(fileBytes, file) || !strings.HasPrefix(regular.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("file=%q header=%v err=%v", fileBytes, regular.Header, err)
	}
	if _, err = mixed.NextPart(); err != io.EOF {
		t.Fatalf("unexpected mixed part: %v", err)
	}
	for name, mutate := range map[string]func(*Snapshot){
		"missing content ID": func(s *Snapshot) { s.Attachments[0].ContentID = "" },
		"missing HTML":       func(s *Snapshot) { s.HTMLBody = "" },
		"invalid content ID": func(s *Snapshot) { s.Attachments[0].ContentID = "bad\r\nheader" },
		"duplicate content ID": func(s *Snapshot) {
			s.Attachments[1].Disposition = "inline"
			s.Attachments[1].ContentID = s.Attachments[0].ContentID
		},
		"content ID on regular file": func(s *Snapshot) { s.Attachments[1].ContentID = "file@example.test" },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := s
			candidate.Attachments = append([]Attachment(nil), s.Attachments...)
			mutate(&candidate)
			if _, err := BuildMIME(context.Background(), candidate, "<command@example.test>", fixtureAttachments{inline, file}); err == nil {
				t.Fatal("invalid inline mapping accepted")
			}
		})
	}
}
