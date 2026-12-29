package mailbox

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
)

type bindingFixture struct {
	binding  accounts.Binding
	calls    int
	revokeAt int
}

func (b *bindingFixture) Resolve(_ context.Context, _, _, _ string) (accounts.Binding, error) {
	b.calls++
	if b.revokeAt > 0 && b.calls >= b.revokeAt {
		return accounts.Binding{}, accounts.ErrBindingUnavailable
	}
	return b.binding, nil
}

type providerFixture struct {
	failID       string
	pages        map[string]gmail.MessagePage
	messages     map[string]gmail.Message
	calls        int
	messageCalls int
	onMessage    func(string)
}

func (p *providerFixture) GetProfile(context.Context, string) (gmail.Profile, error) {
	return gmail.Profile{EmailAddress: "a@example.test", HistoryID: "start"}, nil
}
func (p *providerFixture) ListMessages(_ context.Context, _ string, page string, max int) (gmail.MessagePage, error) {
	if max != 5 {
		return gmail.MessagePage{}, errors.New("unbounded")
	}
	p.calls++
	return p.pages[page], nil
}
func (p *providerFixture) GetMessage(_ context.Context, _, id string) (gmail.Message, error) {
	p.messageCalls++
	if p.onMessage != nil {
		p.onMessage(id)
	}
	if id == p.failID {
		return gmail.Message{}, errors.New("temporary")
	}
	return p.messages[id], nil
}

type mutableSyncGrant struct{ allowed bool }

func (g *mutableSyncGrant) CanRead(context.Context, identity.Principal, string) (bool, error) {
	return g.allowed, nil
}

func TestSyncStopsReadingAndDoesNotCommitWhenGrantIsRevoked(t *testing.T) {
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
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	binding := &bindingFixture{binding: accounts.Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "a@example.test"}}
	grant := &mutableSyncGrant{allowed: true}
	provider := &providerFixture{pages: map[string]gmail.MessagePage{"": {Messages: []gmail.MessageRef{{ID: "m1", ThreadID: "t1"}, {ID: "m2", ThreadID: "t2"}}}}, messages: map[string]gmail.Message{"m1": {ID: "m1", ThreadID: "t1", Payload: &gmail.MessagePart{}}}, onMessage: func(string) { grant.allowed = false }}
	store := Store{DB: db, Now: time.Now}
	engine := FullSync{DB: db, Store: store, Bindings: binding, Provider: provider}
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: time.Now().Add(time.Hour)}
	if _, err = db.Exec(`INSERT INTO mail_account_read_grants VALUES (?,?,?,?,?,?)`, "a", string(principal.Kind), string(principal.Source), principal.Issuer, principal.Subject, time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(context.Background(), principal)
	service := Service{Accounts: serviceAccounts{}, Grants: grant, Engine: engine, States: store, Now: time.Now}
	initial, err := service.Start(ctx, "a", "full")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.Advance(ctx, "a"); !errors.Is(err, ErrSyncDenied) {
		t.Fatalf("revoked grant: %v", err)
	}
	if provider.messageCalls != 1 {
		t.Fatalf("read %d messages after revocation", provider.messageCalls)
	}
	state, err := store.Load(context.Background(), "a", "binding")
	if err != nil || state.Revision != initial.Revision || state.CapturedCount != 0 {
		t.Fatalf("partial capture: %+v %v", state, err)
	}
	// Simulate revocation after the external checks succeeded: the commit
	// must consult the durable grant in the same transaction as capture.
	grant.allowed = true
	provider.onMessage = nil
	provider.messages["m2"] = gmail.Message{ID: "m2", ThreadID: "t2", Payload: &gmail.MessagePart{}}
	if _, err = db.Exec(`DELETE FROM mail_account_read_grants WHERE account_id='a'`); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Advance(ctx, "a"); !errors.Is(err, ErrSyncDenied) {
		t.Fatalf("durable grant revocation: %v", err)
	}
	state, err = store.Load(context.Background(), "a", "binding")
	if err != nil || state.Revision != initial.Revision || state.CapturedCount != 0 {
		t.Fatalf("transaction committed after revocation: %+v %v", state, err)
	}
}
func TestFullSyncResumesAndDoesNotAdvanceOnFailureOrRevocation(t *testing.T) {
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
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	b := &bindingFixture{binding: accounts.Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "a@example.test"}}
	p := &providerFixture{pages: map[string]gmail.MessagePage{"": {Messages: []gmail.MessageRef{{ID: "m1", ThreadID: "t1"}, {ID: "m2", ThreadID: "t2"}}, NextPageToken: "next"}, "next": {Messages: []gmail.MessageRef{{ID: "m3", ThreadID: "t3"}}}}, messages: map[string]gmail.Message{}}
	for _, id := range []string{"1", "2", "3"} {
		p.messages["m"+id] = gmail.Message{ID: "m" + id, ThreadID: "t" + id, Payload: &gmail.MessagePart{MimeType: "text/plain"}}
	}
	store := Store{DB: db, Now: func() time.Time { return time.Unix(100, 0) }}
	syncer := FullSync{DB: db, Store: store, Bindings: b, Provider: p}
	ctx := context.Background()
	initial, err := syncer.Begin(ctx, "a")
	if err != nil || initial.StartHistoryID != "start" {
		t.Fatalf("begin %+v %v", initial, err)
	}
	p.failID = "m2"
	if _, err = syncer.Step(ctx, "a"); err == nil {
		t.Fatal("expected failed page")
	}
	resumed, err := store.Load(ctx, "a", "binding")
	if err != nil || resumed.Revision != initial.Revision || resumed.PageToken != "" {
		t.Fatalf("partial advance %+v %v", resumed, err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial page: %d %v", count, err)
	}
	p.failID = ""
	b.revokeAt = b.calls + 2
	if _, err = syncer.Step(ctx, "a"); !errors.Is(err, ErrConflict) {
		t.Fatalf("revocation before commit: %v", err)
	}
	resumed, err = store.Load(ctx, "a", "binding")
	if err != nil || resumed.Revision != initial.Revision {
		t.Fatalf("revoked advance %+v %v", resumed, err)
	}
	b.revokeAt = 0
	first, err := syncer.Step(ctx, "a")
	if err != nil || first.PageToken != "next" || first.CapturedCount != 2 {
		t.Fatalf("first page %+v %v", first, err)
	}
	last, err := syncer.Step(ctx, "a")
	if err != nil || last.Phase != "catchup" || last.CapturedCount != 3 {
		t.Fatalf("last page %+v %v", last, err)
	}
	if _, err = syncer.Step(ctx, "a"); !errors.Is(err, ErrConflict) {
		t.Fatalf("must not claim catchup complete: %v", err)
	}
}

func TestCaptureRecentPreservesFullScanCursorAndDeduplicates(t *testing.T) {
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
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	b := &bindingFixture{binding: accounts.Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "a@example.test"}}
	p := &providerFixture{pages: map[string]gmail.MessagePage{}, messages: map[string]gmail.Message{
		"recent": {ID: "recent", ThreadID: "trecent", Payload: &gmail.MessagePart{MimeType: "text/plain"}},
	}}
	store := Store{DB: db, Now: func() time.Time { return time.Unix(100, 0) }}
	syncer := FullSync{DB: db, Store: store, Bindings: b, Provider: p}
	ctx := context.Background()
	initial, err := syncer.Begin(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	p.pages[""] = gmail.MessagePage{Messages: []gmail.MessageRef{{ID: "recent", ThreadID: "trecent"}}}
	if err := syncer.CaptureRecent(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages WHERE account_id='a' AND provider_message_id='recent'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("recent message not captured: count=%d err=%v", count, err)
	}
	after, err := store.Load(ctx, "a", "binding")
	if err != nil || after.Revision != initial.Revision || after.CapturedCount != initial.CapturedCount || after.PageToken != initial.PageToken || after.Phase != initial.Phase {
		t.Fatalf("recent capture advanced scan state: initial=%+v after=%+v err=%v", initial, after, err)
	}
	reads := p.messageCalls
	if err := syncer.CaptureRecent(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if p.messageCalls != reads {
		t.Fatalf("already captured message was fetched again: before=%d after=%d", reads, p.messageCalls)
	}
}
