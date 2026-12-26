package communication

import (
	"errors"
	"strings"
	"testing"
)

func exampleSnapshot() Snapshot {
	return Snapshot{AccountID: "account-a", ProviderID: "gmail", ProviderAccountID: "provider-account", BindingID: "binding", Sender: "Sender <sender@example.test>", To: []string{"to@example.test"}, Cc: []string{"cc@example.test"}, Bcc: []string{"bcc@example.test"}, Subject: "Subject", TextBody: "Hello\n", HTMLBody: "<p>Hello</p>", ThreadID: "thread", InReplyTo: "<message@example.test>", References: []string{"<message@example.test>"}, Attachments: []Attachment{{Filename: "example.pdf", MediaType: "application/pdf", Disposition: "attachment", SHA256: strings.Repeat("a", 64), SizeBytes: 12}}}
}

func TestDigestChangesForEverySendInput(t *testing.T) {
	original := exampleSnapshot()
	want, err := original.Digest()
	if err != nil {
		t.Fatal(err)
	}
	again, err := original.Digest()
	if err != nil || want != again || len(want) != 64 {
		t.Fatalf("digest is not stable: %q %q %v", want, again, err)
	}
	cases := map[string]func(*Snapshot){
		"provider": func(s *Snapshot) { s.ProviderID = "other" }, "provider account": func(s *Snapshot) { s.ProviderAccountID = "other" }, "binding": func(s *Snapshot) { s.BindingID = "other" }, "account": func(s *Snapshot) { s.AccountID = "account-b" }, "sender": func(s *Snapshot) { s.Sender = "other@example.test" },
		"to": func(s *Snapshot) { s.To = []string{"other@example.test"} }, "cc": func(s *Snapshot) { s.Cc = []string{"other@example.test"} }, "bcc": func(s *Snapshot) { s.Bcc = []string{"other@example.test"} },
		"subject": func(s *Snapshot) { s.Subject = "Other" }, "text": func(s *Snapshot) { s.TextBody += "!" }, "html": func(s *Snapshot) { s.HTMLBody += "!" },
		"thread": func(s *Snapshot) { s.ThreadID = "other" }, "reply": func(s *Snapshot) { s.InReplyTo = "<other@example.test>" }, "references": func(s *Snapshot) { s.References = []string{"<other@example.test>"} },
		"attachment bytes": func(s *Snapshot) { s.Attachments[0].SHA256 = strings.Repeat("b", 64) }, "attachment filename": func(s *Snapshot) { s.Attachments[0].Filename = "other.pdf" },
		"attachment type": func(s *Snapshot) { s.Attachments[0].MediaType = "text/plain" }, "inline attachment": func(s *Snapshot) {
			s.Attachments[0].Disposition = "inline"
			s.Attachments[0].ContentID = "part@example.test"
		},
		"attachment size": func(s *Snapshot) { s.Attachments[0].SizeBytes++ },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			s := exampleSnapshot()
			mutate(&s)
			got, err := s.Digest()
			if err != nil || got == want {
				t.Fatalf("digest %q, error %v; expected changed digest", got, err)
			}
		})
	}
}

func TestDigestRejectsUnsafeOrIncompleteInputs(t *testing.T) {
	cases := map[string]func(*Snapshot){
		"missing binding": func(s *Snapshot) { s.BindingID = "" }, "missing provider": func(s *Snapshot) { s.ProviderID = "" }, "missing provider account": func(s *Snapshot) { s.ProviderAccountID = "" }, "missing account": func(s *Snapshot) { s.AccountID = "" }, "missing recipient": func(s *Snapshot) { s.To = nil; s.Cc = nil; s.Bcc = nil },
		"header injection": func(s *Snapshot) { s.Subject = "hello\r\nBcc: x@example.test" }, "sender injection": func(s *Snapshot) { s.Sender = "a@example.test\nBcc: b@example.test" },
		"invalid address": func(s *Snapshot) { s.To = []string{"not-an-address"} }, "bad digest": func(s *Snapshot) { s.Attachments[0].SHA256 = "bad" },
		"path filename": func(s *Snapshot) { s.Attachments[0].Filename = "../file" }, "invalid type": func(s *Snapshot) { s.Attachments[0].MediaType = "bad type" },
		"negative size": func(s *Snapshot) { s.Attachments[0].SizeBytes = -1 }, "invalid body encoding": func(s *Snapshot) { s.TextBody = string([]byte{0xff}) },
		"inline without content id":        func(s *Snapshot) { s.Attachments[0].Disposition = "inline" },
		"content id on regular attachment": func(s *Snapshot) { s.Attachments[0].ContentID = "image@example.test" },
		"unresolved content id":            func(s *Snapshot) { s.HTMLBody = `<img src="cid:missing@example.test">` },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			s := exampleSnapshot()
			mutate(&s)
			if _, err := s.Digest(); !errors.Is(err, ErrInvalidSnapshot) {
				t.Fatalf("expected invalid snapshot, got %v", err)
			}
		})
	}
}
