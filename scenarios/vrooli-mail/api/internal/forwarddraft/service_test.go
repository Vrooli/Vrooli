package forwarddraft

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/communication"
	"vrooli-mail/internal/drafts"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox"
)

type messagesFixture struct {
	message mailbox.CapturedMessage
	calls   int
	revoke  bool
}

type providerFixture struct{}

func (providerFixture) GetAttachment(_ context.Context, binding, message, attachment string) ([]byte, error) {
	if binding != "binding" || message != "message" || attachment != "attachment-id" {
		return nil, errors.New("bad scope")
	}
	return []byte("attachment"), nil
}

func TestForwardUsesRealGrantsAndStableAttachmentStorage(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), drafts.Schema(), mailbox.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('account','gmail','provider','binding','Owner','owner@example.test'); INSERT INTO mail_account_read_grants VALUES ('account','human','scenario_authenticator','issuer','owner',9999999999); INSERT INTO mail_account_draft_grants VALUES ('account','owner','human','scenario_authenticator','issuer','owner',9999999999)`); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(fixtureMessage())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('account','message','thread','history',?,1,1)`, raw); err != nil {
		t.Fatal(err)
	}
	grants := accounts.NewSQLGrantReader(db)
	repo := drafts.NewSQLRepository(db)
	blobs := blobstore.NewMemoryBlobStore()
	store := &drafts.AttachmentStore{Repository: repo, Blobs: func(context.Context) (blobstore.BlobStore, error) { return blobs, nil }}
	write := drafts.Service{Repository: repo, Grants: grants, Attachments: store, AttachmentStorage: store}
	reads := mailbox.ReadService{DB: db, Grants: grants, Now: time.Now}
	accountReader := accounts.NewSQLRepository(db)
	s := Service{Messages: reads, Accounts: accountReader, Attachments: mailbox.AttachmentService{Messages: reads, Accounts: accountReader, Provider: providerFixture{}}, Drafts: write}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read", "vrooli-mail:write"}}
	ctx := identity.WithPrincipal(context.Background(), p)
	first, err := s.Create(ctx, "account", "stable", "message")
	if err != nil || len(first.Content.AttachmentRefs) != 1 {
		t.Fatalf("forward=%+v err=%v", first, err)
	}
	_, data, err := store.Read(ctx, first.Scope, first.Content.AttachmentRefs[0])
	if err != nil || string(data) != "attachment" {
		t.Fatalf("attachment=%q err=%v", data, err)
	}
	retry, err := s.Create(ctx, "account", "stable", "message")
	if err != nil || retry.ID != first.ID || retry.Content.AttachmentRefs[0] != first.Content.AttachmentRefs[0] {
		t.Fatalf("retry=%+v err=%v", retry, err)
	}
	inlineMessage := fixtureMessage()
	htmlSource := []byte(`<img src="cid:logo@example.test">`)
	inlineMessage.Payload.Parts[0].Parts[1] = gmail.MessagePart{MimeType: "multipart/related", Parts: []gmail.MessagePart{
		{MimeType: "text/html", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(htmlSource), Size: int64(len(htmlSource))}},
		{PartID: "image", MimeType: "image/png", Headers: []gmail.MessageHeader{{Name: "Content-ID", Value: "<logo@example.test>"}}, Body: gmail.PartBody{AttachmentID: "attachment-id", Size: 10}},
	}}
	inlineMessage.Payload.Parts = inlineMessage.Payload.Parts[:1]
	raw, err = json.Marshal(inlineMessage)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE mail_captured_messages SET payload_json=? WHERE account_id='account' AND provider_message_id='message'`, raw); err != nil {
		t.Fatal(err)
	}
	inline, err := s.Create(ctx, "account", "inline-draft", "message")
	if err != nil || len(inline.Content.AttachmentRefs) != 1 || len(inline.Content.AttachmentContentIDs) != 1 || inline.Content.AttachmentContentIDs[0] != "logo@example.test" {
		t.Fatalf("inline=%+v err=%v", inline, err)
	}
	item, bytes, err := store.Read(ctx, inline.Scope, inline.Content.AttachmentRefs[0])
	if err != nil || item.MediaType != "image/png" || string(bytes) != "attachment" || !strings.HasPrefix(item.Filename, "inline-") {
		t.Fatalf("inline item=%+v bytes=%q err=%v", item, bytes, err)
	}
	if _, err = db.Exec(`DELETE FROM mail_account_read_grants`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Create(ctx, "account", "another", "message"); err == nil {
		t.Fatal("forward without read grant accepted")
	}
	if _, err = db.Exec(`INSERT INTO mail_account_read_grants VALUES ('account','human','scenario_authenticator','issuer','owner',9999999999); DELETE FROM mail_account_draft_grants`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Create(ctx, "account", "another", "message"); err == nil {
		t.Fatal("forward without draft grant accepted")
	}
}

func (f *messagesFixture) Get(_ context.Context, account, id string) (mailbox.CapturedMessage, error) {
	f.calls++
	if account != f.message.AccountID || id != f.message.Message.ID || f.revoke && f.calls > 1 {
		return mailbox.CapturedMessage{}, errors.New("denied")
	}
	return f.message, nil
}

type accountsFixture struct{ account accounts.Account }

func (f accountsFixture) Get(context.Context, string) (accounts.Account, error) {
	return f.account, nil
}

type attachmentsFixture struct {
	calls []string
	fail  bool
}

func (f *attachmentsFixture) Get(_ context.Context, account, message, id string) (mailbox.Attachment, error) {
	f.calls = append(f.calls, id)
	if f.fail || account != "account" || message != "message" {
		return mailbox.Attachment{}, errors.New("denied")
	}
	return mailbox.Attachment{Filename: "note.txt", MediaType: "text/plain", Bytes: []byte("attachment")}, nil
}

type draftsFixture struct {
	created  int
	uploaded int
	content  drafts.Content
	deny     bool
}

func (f *draftsFixture) Create(_ context.Context, account, id string, content drafts.Content) (drafts.Draft, error) {
	if f.deny {
		return drafts.Draft{}, drafts.ErrDenied
	}
	f.created++
	f.content = content
	return drafts.Draft{ID: id, Scope: drafts.Scope{AccountID: account}, Content: content}, nil
}
func (f *draftsFixture) UploadAttachment(_ context.Context, account, filename, kind string, data []byte) (drafts.Attachment, error) {
	if f.deny || account != "account" || filename != "note.txt" || kind != "text/plain" || string(data) != "attachment" {
		return drafts.Attachment{}, drafts.ErrDenied
	}
	f.uploaded++
	return drafts.Attachment{Ref: "sealed-ref"}, nil
}
func fixtureMessage() gmail.Message {
	return gmail.Message{ID: "message", ThreadID: "thread", Payload: &gmail.MessagePart{MimeType: "multipart/mixed", Headers: []gmail.MessageHeader{{Name: "From", Value: "Reader <reader@example.test>"}, {Name: "Subject", Value: "Original"}}, Parts: []gmail.MessagePart{
		{MimeType: "multipart/alternative", Parts: []gmail.MessagePart{{MimeType: "text/plain; charset=utf-8", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString([]byte("Message body")), Size: 12}}, {MimeType: "text/html", Body: gmail.PartBody{Data: "PGI-", Size: 3}}}},
		{PartID: "part-1", Filename: "note.txt", MimeType: "text/plain", Body: gmail.PartBody{AttachmentID: "attachment-id", Size: 10}},
	}}}
}
func TestForwardCopiesPlainTextAndAttachmentsWithoutRecipients(t *testing.T) {
	msg := &messagesFixture{message: mailbox.CapturedMessage{AccountID: "account", Message: fixtureMessage()}}
	attachments := &attachmentsFixture{}
	draft := &draftsFixture{}
	s := Service{Messages: msg, Accounts: accountsFixture{accounts.Account{ID: "account", BindingID: "binding", Address: "owner@example.test"}}, Attachments: attachments, Drafts: draft}
	result, err := s.Create(context.Background(), "account", "draft", "message")
	if err != nil || result.ID != "draft" || draft.created != 1 || draft.uploaded != 1 || len(attachments.calls) != 1 || attachments.calls[0] != "attachment-id" {
		t.Fatalf("result=%+v err=%v attachments=%+v", result, err, attachments)
	}
	c := draft.content
	if c.Sender != "owner@example.test" || c.Subject != "Fwd: Original" || len(c.To) != 0 || len(c.Cc) != 0 || len(c.Bcc) != 0 || c.ThreadID != "" || c.InReplyTo != "" || len(c.AttachmentRefs) != 1 || c.AttachmentRefs[0] != "sealed-ref" || !strings.Contains(c.TextBody, "Message body") || !strings.Contains(c.TextBody, "reader@example.test") || !strings.Contains(c.HTMLBody, "<b>") || !strings.Contains(c.HTMLBody, "&lt;reader@example.test&gt;") {
		t.Fatalf("content %+v", c)
	}
}

func TestForwardHTMLOnlyPreservesSourceAndMakesPlainFallbackExplicit(t *testing.T) {
	m := fixtureMessage()
	m.Payload.Parts[0].Parts = m.Payload.Parts[0].Parts[1:]
	c, ids, err := prepare(accounts.Account{Address: "owner@example.test"}, m)
	if err != nil || len(ids) != 1 || !strings.Contains(c.TextBody, "captured as HTML") || !strings.Contains(c.TextBody, "<b>") || !strings.HasSuffix(c.HTMLBody, "<b>") {
		t.Fatalf("draft=%+v ids=%v err=%v", c, ids, err)
	}
}

func TestForwardConvertsDeclaredCharsetWithoutLoss(t *testing.T) {
	m := fixtureMessage()
	data := []byte{'c', 'a', 'f', 0xe9}
	m.Payload.Parts[0].Parts[0].MimeType = "text/plain"
	m.Payload.Parts[0].Parts[0].Headers = []gmail.MessageHeader{{Name: "Content-Type", Value: "text/plain; charset=windows-1252"}}
	m.Payload.Parts[0].Parts[0].Body = gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(data), Size: int64(len(data))}
	c, _, err := prepare(accounts.Account{Address: "owner@example.test"}, m)
	if err != nil || !strings.Contains(c.TextBody, "café") {
		t.Fatalf("content=%+v err=%v", c, err)
	}
}

func TestForwardDecodesSubjectAndEscapesDecodedHeaders(t *testing.T) {
	m := fixtureMessage()
	m.Payload.Headers[0].Value = "=?UTF-8?Q?Reader?= <reader@example.test>"
	m.Payload.Headers[1].Value = "=?windows-1252?Q?caf=E9?="
	c, _, err := prepare(accounts.Account{Address: "owner@example.test"}, m)
	if err != nil || c.Subject != "Fwd: café" || !strings.Contains(c.TextBody, "Subject: café") || !strings.Contains(c.HTMLBody, "Reader &lt;reader@example.test&gt;") {
		t.Fatalf("content=%+v err=%v", c, err)
	}
}

func TestForwardHTMLIsBoundToExactDecision(t *testing.T) {
	m := fixtureMessage()
	m.Payload.Parts[0].Parts = m.Payload.Parts[0].Parts[1:]
	c, _, err := prepare(accounts.Account{Address: "owner@example.test"}, m)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := communication.Snapshot{AccountID: "account", ProviderID: "gmail", ProviderAccountID: "provider", BindingID: "binding", Sender: c.Sender, To: []string{"recipient@example.test"}, Subject: c.Subject, TextBody: c.TextBody, HTMLBody: c.HTMLBody}
	review := communication.DecisionContext{Question: "Send?", Why: "Forward context", FollowUpOwner: "Owner", OnReply: "Review", OnSilence: "Wait", Verification: communication.RecipientCheck{Status: "unverified", Details: "Not checked"}}
	data, err := communication.DecisionData(snapshot, review)
	if err != nil || data["htmlBody"] != c.HTMLBody || data["body"] != c.TextBody {
		t.Fatalf("decision=%+v err=%v", data, err)
	}
	before, err := snapshot.Digest()
	if err != nil {
		t.Fatal(err)
	}
	snapshot.HTMLBody += "<img src=\"https://example.invalid/pixel\">"
	after, err := snapshot.Digest()
	if err != nil || before == after {
		t.Fatalf("HTML edit did not change digest: %v", err)
	}
}

func TestForwardPreservesInlineContentIDsAcrossRelatedMIME(t *testing.T) {
	m := fixtureMessage()
	htmlSource := []byte(`<p>See <img src="cid:logo@example.test"></p>`)
	htmlPart := gmail.MessagePart{MimeType: "text/html", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(htmlSource), Size: int64(len(htmlSource))}}
	image := gmail.MessagePart{PartID: "image", Filename: "note.txt", MimeType: "text/plain", Headers: []gmail.MessageHeader{{Name: "Content-ID", Value: "<logo@example.test>"}}, Body: gmail.PartBody{AttachmentID: "attachment-id", Size: 10}}
	m.Payload.Parts[0].Parts[1] = gmail.MessagePart{MimeType: "multipart/related", Parts: []gmail.MessagePart{htmlPart, image}}
	m.Payload.Parts = m.Payload.Parts[:1]
	msg := &messagesFixture{message: mailbox.CapturedMessage{AccountID: "account", Message: m}}
	draft := &draftsFixture{}
	s := Service{Messages: msg, Accounts: accountsFixture{accounts.Account{ID: "account", BindingID: "binding", Address: "owner@example.test"}}, Attachments: &attachmentsFixture{}, Drafts: draft}
	result, err := s.Create(context.Background(), "account", "draft", "message")
	if err != nil || len(result.Content.AttachmentRefs) != 1 || len(result.Content.AttachmentContentIDs) != 1 || result.Content.AttachmentContentIDs[0] != "logo@example.test" || !strings.Contains(result.Content.HTMLBody, string(htmlSource)) {
		t.Fatalf("forward=%+v err=%v", result, err)
	}
	duplicate := image
	m.Payload.Parts[0].Parts[1].Parts = append(m.Payload.Parts[0].Parts[1].Parts, duplicate)
	if _, _, err = prepare(accounts.Account{Address: "owner@example.test"}, m); err == nil {
		t.Fatal("duplicate content ID accepted")
	}
}

func TestForwardAllowsOrdinaryAndResolvedEscapedBackslashes(t *testing.T) {
	m := fixtureMessage()
	htmlSource := []byte(`<style>.logo{background:url(\63 id:logo@example.test)}</style><p>C:\work\notes</p>`)
	htmlPart := gmail.MessagePart{MimeType: "text/html", Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(htmlSource), Size: int64(len(htmlSource))}}
	image := gmail.MessagePart{PartID: "image", Filename: "note.txt", MimeType: "text/plain", Headers: []gmail.MessageHeader{{Name: "Content-ID", Value: "<logo@example.test>"}}, Body: gmail.PartBody{AttachmentID: "attachment-id", Size: 10}}
	m.Payload.Parts[0].Parts[1] = gmail.MessagePart{MimeType: "multipart/related", Parts: []gmail.MessagePart{htmlPart, image}}
	m.Payload.Parts = m.Payload.Parts[:1]
	c, ids, err := prepare(accounts.Account{Address: "owner@example.test"}, m)
	if err != nil || len(ids) != 1 || !strings.Contains(c.HTMLBody, string(htmlSource)) {
		t.Fatalf("draft=%+v ids=%v err=%v", c, ids, err)
	}
	m.Payload.Parts[0].Parts[1].Parts = m.Payload.Parts[0].Parts[1].Parts[:1]
	if _, _, err = prepare(accounts.Account{Address: "owner@example.test"}, m); err == nil {
		t.Fatal("unresolved escaped Content-ID accepted")
	}
}
func TestForwardFailsClosedForIncompleteSourceOrRevokedAccess(t *testing.T) {
	for name, mutate := range map[string]func(*gmail.Message){
		"unrelated text and html": func(m *gmail.Message) { m.Payload.Parts[0].MimeType = "multipart/mixed" },
		"missing html bytes":      func(m *gmail.Message) { m.Payload.Parts[0].Parts[1].Body.Data = "" },
		"remote html body":        func(m *gmail.Message) { m.Payload.Parts[0].Parts[1].Body.AttachmentID = "external" },
		"inline content reference": func(m *gmail.Message) {
			data := []byte(`<img src="cid:logo">`)
			m.Payload.Parts[0].Parts[1].Body = gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(data), Size: int64(len(data))}
		},
		"encoded inline reference": func(m *gmail.Message) {
			data := []byte(`<img src="cid&#58;logo">`)
			m.Payload.Parts[0].Parts[1].Body = gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(data), Size: int64(len(data))}
		},
		"unknown body": func(m *gmail.Message) {
			m.Payload.Parts = append(m.Payload.Parts, gmail.MessagePart{MimeType: "text/calendar"})
		},
		"remote plain text":        func(m *gmail.Message) { m.Payload.Parts[0].Parts[0].Body.AttachmentID = "external" },
		"missing plain text bytes": func(m *gmail.Message) { m.Payload.Parts[0].Parts[0].Body.Data = "" },
		"ambiguous subject": func(m *gmail.Message) {
			m.Payload.Headers = append(m.Payload.Headers, gmail.MessageHeader{Name: "subject", Value: "other"})
		},
		"attachment too big": func(m *gmail.Message) { m.Payload.Parts[1].Body.Size = (20 << 20) + 1 },
	} {
		t.Run(name, func(t *testing.T) {
			m := fixtureMessage()
			mutate(&m)
			if _, _, err := prepare(accounts.Account{Address: "owner@example.test"}, m); err == nil {
				t.Fatal("unsupported source accepted")
			}
		})
	}
	msg := &messagesFixture{message: mailbox.CapturedMessage{AccountID: "account", Message: fixtureMessage()}, revoke: true}
	draft := &draftsFixture{}
	s := Service{Messages: msg, Accounts: accountsFixture{accounts.Account{ID: "account", BindingID: "binding", Address: "owner@example.test"}}, Attachments: &attachmentsFixture{}, Drafts: draft}
	if _, err := s.Create(context.Background(), "account", "draft", "message"); err == nil || draft.created != 0 {
		t.Fatal("revoked source created draft")
	}
}
