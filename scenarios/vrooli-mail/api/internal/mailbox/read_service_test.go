package mailbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
)

type readBindingFixture struct{ active bool }

func (b *readBindingFixture) Resolve(_ context.Context, owner, connection, binding string) (accounts.Binding, error) {
	if !b.active {
		return accounts.Binding{}, accounts.ErrBindingUnavailable
	}
	return accounts.Binding{OwnerSubject: owner, ConnectionID: connection, BindingID: binding, Provider: "gmail", ProviderAccountID: "provider-a", Address: strings.TrimPrefix(owner, "owner-") + "@example.test"}, nil
}
func TestCachedMessageReadsEnforceAccountAndLiveBinding(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"a", "b"} {
		if _, err = db.Exec(`INSERT INTO mail_accounts VALUES (?, 'gmail', ?, ?, ?, ?)`, id, "provider-"+id, "binding-"+id, id, id+"@example.test"); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(`INSERT INTO mail_account_bindings VALUES (?, ?, ?, ?)`, id, "owner-"+id, "connection-"+id, "binding-"+id); err != nil {
			t.Fatal(err)
		}
		for _, mid := range []string{"one", "two"} {
			data, e := json.Marshal(gmail.Message{ID: mid, ThreadID: "thread", Snippet: "private-" + id, Payload: &gmail.MessagePart{MimeType: "text/plain"}})
			if e != nil {
				t.Fatal(e)
			}
			if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES (?,?,?,?,?,?,?)`, id, mid, "thread", "h", data, 100, 1); err != nil {
				t.Fatal(err)
			}
		}
	}
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner-a", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: now.Add(time.Hour)}
	if _, err = db.Exec(`INSERT INTO mail_account_read_grants VALUES (?,?,?,?,?,?)`, "a", string(p.Kind), string(p.Source), p.Issuer, p.Subject, now.Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	binding := &readBindingFixture{active: true}
	grants := accounts.BindingAwareGrants{Local: accounts.NewSQLGrantReader(db), DB: db, Bindings: binding}
	svc := ReadService{DB: db, Grants: grants, Now: func() time.Time { return now }}
	ctx := identity.WithPrincipal(context.Background(), p)
	if _, err = svc.Get(context.Background(), "a", "one"); !errors.Is(err, ErrMessageDenied) {
		t.Fatalf("anonymous %v", err)
	}
	if _, err = svc.Get(ctx, "b", "one"); !errors.Is(err, ErrMessageDenied) {
		t.Fatalf("other account %v", err)
	}
	message, err := svc.Get(ctx, "a", "one")
	if err != nil || message.Message.Snippet != "private-a" {
		t.Fatalf("get %+v %v", message, err)
	}
	first, err := svc.List(ctx, "a", 1, nil)
	if err != nil || len(first.Messages) != 1 || first.Messages[0].Message.ID != "one" || first.Next == nil {
		t.Fatalf("first %+v %v", first, err)
	}
	second, err := svc.List(ctx, "a", 1, first.Next)
	if err != nil || len(second.Messages) != 1 || second.Messages[0].Message.ID != "two" || second.Next != nil {
		t.Fatalf("second %+v %v", second, err)
	}
	binding.active = false
	if _, err = svc.Get(ctx, "a", "one"); !errors.Is(err, ErrMessageDenied) {
		t.Fatalf("revoked cached content %v", err)
	}
	if _, err = svc.List(ctx, "a", 10, nil); !errors.Is(err, ErrMessageDenied) {
		t.Fatalf("revoked list %v", err)
	}
}
