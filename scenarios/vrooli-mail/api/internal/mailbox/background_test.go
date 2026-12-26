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

func TestBackgroundAdvanceFencesRevokedGrant(t *testing.T) {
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
	_, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider','binding','a','a@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding'); INSERT INTO mail_account_read_grants VALUES ('a','human','scenario_authenticator','issuer','owner',?); INSERT INTO mail_background_grants (grant_id,account_id,owner_subject,binding_id,approver_kind,approver_source,approver_issuer,approver_subject,allow_sync,allow_notice,expires_at_unix) VALUES ('grant','a','owner','binding','human','scenario_authenticator','issuer','owner',1,0,?)`, time.Now().Add(time.Hour).Unix(), time.Now().Add(time.Hour).Unix())
	if err != nil {
		t.Fatal(err)
	}
	binding := &bindingFixture{binding: accounts.Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "a@example.test"}}
	provider := &providerFixture{pages: map[string]gmail.MessagePage{"": {Messages: []gmail.MessageRef{{ID: "m1", ThreadID: "t1"}, {ID: "m2", ThreadID: "t2"}}}}, messages: map[string]gmail.Message{"m1": {ID: "m1", ThreadID: "t1", Payload: &gmail.MessagePart{}}, "m2": {ID: "m2", ThreadID: "t2", Payload: &gmail.MessagePart{}}}}
	store := Store{DB: db, Now: time.Now}
	engine := FullSync{DB: db, Store: store, Bindings: binding, Provider: provider}
	initial, err := engine.Begin(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	authority := accounts.BackgroundGrantManager{DB: db, Bindings: binding, Now: time.Now}
	service := Service{Engine: engine, States: store}
	principal := identity.Principal{Kind: identity.ActorService, Subject: accounts.BackgroundPrincipal, Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: time.Now().Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), principal)
	provider.onMessage = func(string) {
		if _, e := db.Exec(`UPDATE mail_background_grants SET revoked=1 WHERE grant_id='grant'`); e != nil {
			t.Fatal(e)
		}
	}
	if _, err = service.AdvanceBackground(ctx, authority, "grant"); !errors.Is(err, ErrSyncDenied) {
		t.Fatalf("revoked: %v", err)
	}
	state, err := store.Load(context.Background(), "a", "binding")
	if err != nil || state.Revision != initial.Revision || state.CapturedCount != 0 || provider.messageCalls != 1 {
		t.Fatalf("partial capture %+v calls=%d err=%v", state, provider.messageCalls, err)
	}
	if _, err = db.Exec(`UPDATE mail_background_grants SET revoked=0 WHERE grant_id='grant'`); err != nil {
		t.Fatal(err)
	}
	provider.onMessage = nil
	state, err = service.AdvanceBackground(ctx, authority, "grant")
	if err != nil || state.Phase != "catchup" || state.CapturedCount != 2 {
		t.Fatalf("advance %+v %v", state, err)
	}
	engineCalls := &serviceEngine{}
	principalCalls := 0
	worker := BackgroundWorker{DB: db, Service: Service{Engine: engineCalls, States: &serviceState{phase: "full"}}, Authority: authority, Now: time.Now, Principal: func(context.Context) (identity.Principal, error) { principalCalls++; return principal, nil }}
	worker.Principal = func(context.Context) (identity.Principal, error) {
		principalCalls++
		unverified := principal
		unverified.Verified = false
		return unverified, nil
	}
	if _, err = worker.cycle(context.Background(), ""); err != nil || len(engineCalls.calls) != 0 {
		t.Fatalf("unverified service advanced sync: calls=%v err=%v", engineCalls.calls, err)
	}
	worker.Principal = func(context.Context) (identity.Principal, error) { principalCalls++; return principal, nil }
	if _, err = worker.cycle(context.Background(), ""); err != nil || principalCalls != 2 || len(engineCalls.calls) != 1 || engineCalls.calls[0] != "step" {
		t.Fatalf("scheduled step calls=%v principals=%d err=%v", engineCalls.calls, principalCalls, err)
	}
	if _, err = db.Exec(`UPDATE mail_background_grants SET revoked=1 WHERE grant_id='grant'`); err != nil {
		t.Fatal(err)
	}
	if _, err = worker.cycle(context.Background(), ""); err != nil || principalCalls != 2 || len(engineCalls.calls) != 1 {
		t.Fatalf("revoked grant scheduled calls=%v principals=%d err=%v", engineCalls.calls, principalCalls, err)
	}
}
