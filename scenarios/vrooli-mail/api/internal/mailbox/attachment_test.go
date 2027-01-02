package mailbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/gmail"
)

type attachmentFixture struct {
	calls int
	after func()
}

func (f *attachmentFixture) GetAttachment(_ context.Context, binding, message, part string) ([]byte, error) {
	f.calls++
	if binding != "binding" || message != "message" || part != "attachment" {
		return nil, ErrMessageDenied
	}
	if f.after != nil {
		f.after()
	}
	return []byte("hello"), nil
}

func TestAttachmentRequiresCapturedPartAndCurrentAccess(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	message := gmail.Message{ID: "message", ThreadID: "thread", Payload: &gmail.MessagePart{Parts: []gmail.MessagePart{{Filename: "report.txt", MimeType: "text/plain", Body: gmail.PartBody{AttachmentID: "attachment", Size: 5}}}}}
	raw, _ := json.Marshal(message)
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('account','message','thread','history',?,1,1)`, raw); err != nil {
		t.Fatal(err)
	}
	grant := &mutableSyncGrant{allowed: true}
	provider := &attachmentFixture{}
	svc := AttachmentService{Messages: ReadService{DB: db, Grants: grant, Now: time.Now}, Accounts: serviceAccounts{}, Provider: provider}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: time.Now().Add(time.Hour)})
	if _, err = svc.Get(ctx, "account", "message", "other"); err == nil || provider.calls != 0 {
		t.Fatal("unreferenced part reached provider")
	}
	got, err := svc.Get(ctx, "account", "message", "attachment")
	if err != nil || string(got.Bytes) != "hello" || got.Filename != "report.txt" {
		t.Fatalf("attachment %+v %v", got, err)
	}
	provider.after = func() { grant.allowed = false }
	if _, err = svc.Get(ctx, "account", "message", "attachment"); err == nil {
		t.Fatal("revoked grant exposed bytes")
	}
	grant.allowed = true
	message.Payload.Parts = []gmail.MessagePart{{PartID: "1", Filename: "inline.txt", MimeType: "text/plain", Body: gmail.PartBody{Data: "aGVsbG8", Size: 5}}}
	raw, _ = json.Marshal(message)
	if _, err = db.Exec(`UPDATE mail_captured_messages SET payload_json=? WHERE account_id='account' AND provider_message_id='message'`, raw); err != nil {
		t.Fatal(err)
	}
	got, err = svc.Get(ctx, "account", "message", "inline:1")
	if err != nil || string(got.Bytes) != "hello" || got.Filename != "inline.txt" || provider.calls != 2 {
		t.Fatalf("inline %+v calls=%d err=%v", got, provider.calls, err)
	}
	message.Payload.Parts = append(message.Payload.Parts, message.Payload.Parts[0])
	raw, _ = json.Marshal(message)
	if _, err = db.Exec(`UPDATE mail_captured_messages SET payload_json=? WHERE account_id='account' AND provider_message_id='message'`, raw); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Get(ctx, "account", "message", "inline:1"); err == nil {
		t.Fatal("ambiguous part accepted")
	}
	message.Payload.Parts = []gmail.MessagePart{{PartID: "image", MimeType: "image/png", Headers: []gmail.MessageHeader{{Name: "Content-ID", Value: "<logo@example.test>"}}, Body: gmail.PartBody{Data: "aGVsbG8", Size: 5}}}
	raw, _ = json.Marshal(message)
	if _, err = db.Exec(`UPDATE mail_captured_messages SET payload_json=? WHERE account_id='account' AND provider_message_id='message'`, raw); err != nil {
		t.Fatal(err)
	}
	got, err = svc.Get(ctx, "account", "message", "inline:image")
	if err != nil || string(got.Bytes) != "hello" {
		t.Fatalf("unnamed inline content %+v err=%v", got, err)
	}
}
