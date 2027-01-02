package accounts

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

func TestRecoveryListIsOwnerOnlyAndWorksWithUnavailableBinding(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','p1','old-a','A','a@example.test'),('b','gmail','p2','old-b','B','b@example.test'),('c','gmail','p3','old-c','C','c@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','conn-a','old-a'),('b','owner','conn-b','old-b'),('c','other','conn-c','old-c')`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour)}
	r := Registrar{DB: db, Now: func() time.Time { return now }} // no live resolver
	ctx := identity.WithPrincipal(context.Background(), p)
	if _, _, err = r.ListRecoveryAccounts(context.Background(), "", 1); err == nil {
		t.Fatal("anonymous list accepted")
	}
	agent := p
	agent.Kind = identity.ActorAgent
	if _, _, err = r.ListRecoveryAccounts(identity.WithPrincipal(context.Background(), agent), "", 1); err == nil {
		t.Fatal("agent list accepted")
	}
	noScope := p
	noScope.Scopes = nil
	if _, _, err = r.ListRecoveryAccounts(identity.WithPrincipal(context.Background(), noScope), "", 1); err == nil {
		t.Fatal("scope-free list accepted")
	}
	items, next, err := r.ListRecoveryAccounts(ctx, "", 1)
	if err != nil || len(items) != 1 || items[0].AccountID != "a" || items[0].BindingID != "old-a" || next != "a" {
		t.Fatalf("first page: %+v %q %v", items, next, err)
	}
	items, next, err = r.ListRecoveryAccounts(ctx, next, 1)
	if err != nil || len(items) != 1 || items[0].AccountID != "b" || next != "" {
		t.Fatalf("second page: %+v %q %v", items, next, err)
	}
	other := p
	other.Subject = "other"
	items, _, err = r.ListRecoveryAccounts(identity.WithPrincipal(context.Background(), other), "", 10)
	if err != nil || len(items) != 1 || items[0].AccountID != "c" {
		t.Fatalf("other owner: %+v %v", items, err)
	}
	now = now.Add(2 * time.Hour)
	if _, _, err = r.ListRecoveryAccounts(ctx, "", 1); err == nil {
		t.Fatal("expired human accepted")
	}
}
