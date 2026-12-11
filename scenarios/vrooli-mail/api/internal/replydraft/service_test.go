package replydraft

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/drafts"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox"
)

func TestCreateReplyRequiresRealReadAndDraftGrants(t *testing.T) {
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
	message := gmail.Message{ID: "message", ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "From", Value: "from@example.test"}, {Name: "Message-ID", Value: "<original@example.test>"}}}}
	raw, _ := json.Marshal(message)
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('account','message','thread','history',?,1,1)`, raw); err != nil {
		t.Fatal(err)
	}
	grants := accounts.NewSQLGrantReader(db)
	s := Service{Messages: mailbox.ReadService{DB: db, Grants: grants, Now: time.Now}, Accounts: accounts.NewSQLRepository(db), Drafts: drafts.Service{Repository: drafts.NewSQLRepository(db), Grants: grants}}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read", "vrooli-mail:write"}}
	ctx := identity.WithPrincipal(context.Background(), p)
	if _, err = s.Create(ctx, "account", "first", "message"); err != nil {
		t.Fatal(err)
	}
	// A successful insert whose response was lost must be recoverable with the
	// same ID, without inserting another draft or changing its saved contents.
	retry, err := s.Create(ctx, "account", "first", "message")
	if err != nil || retry.ID != "first" || retry.Revision != 1 || retry.Content.InReplyTo != "<original@example.test>" {
		t.Fatalf("retry %+v err=%v", retry, err)
	}
	if _, err = db.Exec(`DELETE FROM mail_account_read_grants`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Create(ctx, "account", "second", "message"); err == nil {
		t.Fatal("missing read grant accepted")
	}
	if _, err = db.Exec(`INSERT INTO mail_account_read_grants VALUES ('account','human','scenario_authenticator','issuer','owner',9999999999); DELETE FROM mail_account_draft_grants`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Create(ctx, "account", "third", "message"); err == nil {
		t.Fatal("missing draft grant accepted")
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM mail_drafts`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("draft count=%d err=%v", count, err)
	}
}

type messageFixture struct {
	item         mailbox.CapturedMessage
	calls        int
	deny, change bool
}

func (f *messageFixture) Get(_ context.Context, account, id string) (mailbox.CapturedMessage, error) {
	f.calls++
	if f.deny || account != f.item.AccountID || id != f.item.Message.ID {
		return mailbox.CapturedMessage{}, errors.New("denied")
	}
	result := f.item
	if f.change && f.calls > 1 {
		result.Message.ThreadID = "changed"
	}
	return result, nil
}

type accountFixture struct{ item accounts.Account }

func (f accountFixture) Get(context.Context, string) (accounts.Account, error) { return f.item, nil }

type draftFixture struct {
	content drafts.Content
	calls   int
	deny    bool
}

func (f *draftFixture) Create(_ context.Context, account, id string, content drafts.Content) (drafts.Draft, error) {
	f.calls++
	if f.deny {
		return drafts.Draft{}, drafts.ErrDenied
	}
	f.content = content
	return drafts.Draft{ID: id, Scope: drafts.Scope{AccountID: account}, Content: content}, nil
}
func TestCreateReplyUsesScopedMessageAndSeparateDraftAuthority(t *testing.T) {
	message := &messageFixture{item: mailbox.CapturedMessage{AccountID: "account", Message: gmail.Message{ID: "message", ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "From", Value: "Sender <from@example.test>"}, {Name: "Reply-To", Value: "Reply <reply@example.test>"}, {Name: "Subject", Value: "Hello"}, {Name: "Message-ID", Value: "<original@example.test>"}, {Name: "References", Value: "<earlier@example.test>"}}}}}}
	destination := &draftFixture{}
	s := Service{Messages: message, Accounts: accountFixture{accounts.Account{ID: "account", BindingID: "binding", Address: "owner@example.test"}}, Drafts: destination}
	got, err := s.Create(context.Background(), "account", "draft", "message")
	if err != nil || got.Content.Sender != "owner@example.test" || len(got.Content.To) != 1 || got.Content.To[0] != "reply@example.test" || got.Content.Subject != "Re: Hello" || got.Content.ThreadID != "thread" || got.Content.InReplyTo != "<original@example.test>" || len(got.Content.References) != 2 || got.Content.References[1] != "<original@example.test>" || got.Content.TextBody != "" {
		t.Fatalf("reply %+v %v", got.Content, err)
	}
	message.deny = true
	if _, err = s.Create(context.Background(), "account", "other", "message"); err == nil || destination.calls != 1 {
		t.Fatal("missing read access created draft")
	}
	message.deny = false
	message.change = true
	message.calls = 0
	if _, err = s.Create(context.Background(), "account", "other", "message"); err == nil || destination.calls != 1 {
		t.Fatal("changed source created draft")
	}
	message.change = false
	destination.deny = true
	if _, err = s.Create(context.Background(), "account", "other", "message"); !errors.Is(err, drafts.ErrDenied) {
		t.Fatalf("draft denial: %v", err)
	}
}

func TestPrepareRejectsAmbiguousOrUnsafeSourceHeaders(t *testing.T) {
	a := accounts.Account{Address: "owner@example.test"}
	base := gmail.Message{ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "From", Value: "from@example.test"}, {Name: "Message-ID", Value: "<original@example.test>"}}}}
	for name, mutate := range map[string]func(*gmail.Message){
		"duplicate from": func(m *gmail.Message) {
			m.Payload.Headers = append(m.Payload.Headers, gmail.MessageHeader{Name: "FROM", Value: "other@example.test"})
		},
		"multiple recipients": func(m *gmail.Message) { m.Payload.Headers[0].Value = "one@example.test, two@example.test" },
		"header injection":    func(m *gmail.Message) { m.Payload.Headers[0].Value = "from@example.test\r\nBcc: x@example.test" },
		"invalid message id":  func(m *gmail.Message) { m.Payload.Headers[1].Value = "invalid" },
		"sent":                func(m *gmail.Message) { m.LabelIDs = []string{"SENT"} },
	} {
		t.Run(name, func(t *testing.T) {
			m := base
			part := *base.Payload
			part.Headers = append([]gmail.MessageHeader(nil), base.Payload.Headers...)
			m.Payload = &part
			mutate(&m)
			if _, err := prepare(a, m); err == nil {
				t.Fatal("unsafe source accepted")
			}
		})
	}
}

func TestReplyUsesDecodedSubjectWithoutDoubleEncoding(t *testing.T) {
	a := accounts.Account{Address: "owner@example.test"}
	m := gmail.Message{ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "From", Value: "from@example.test"}, {Name: "Subject", Value: "=?windows-1252?Q?caf=E9?="}, {Name: "Message-ID", Value: "<original@example.test>"}}}}
	c, err := prepare(a, m)
	if err != nil || c.Subject != "Re: café" {
		t.Fatalf("content=%+v err=%v", c, err)
	}
	m.Payload.Headers[1].Value = "=?UTF-8?Q?bad=0ABcc:_x?="
	if _, err = prepare(a, m); err == nil {
		t.Fatal("encoded header injection accepted")
	}
}

func TestReplyAcceptsInternationalEncodedDisplayName(t *testing.T) {
	a := accounts.Account{Address: "owner@example.test"}
	m := gmail.Message{ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "From", Value: "=?windows-1252?Q?Doe=2C_Caf=E9?= <reader@example.test>"}, {Name: "Message-ID", Value: "<original@example.test>"}}}}
	c, err := prepare(a, m)
	if err != nil || len(c.To) != 1 || c.To[0] != "reader@example.test" {
		t.Fatalf("content=%+v err=%v", c, err)
	}
}
