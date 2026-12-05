package accounts

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

func TestDraftGrantRequiresOwnerAndNeverGrantsSend(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "mail.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	binding := &registrationBindingFixture{available: true, binding: Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "google-sub", Address: "owner@example.test"}}
	account, err := (Registrar{DB: db, Bindings: binding, Now: func() time.Time { return now }}).Register(ctx, "connection", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	manager := DraftGrantManager{DB: db, Bindings: binding, Now: func() time.Time { return now }}
	expires := now.Add(30 * time.Minute)
	if err = manager.Grant(context.Background(), account.ID, "", expires); err == nil {
		t.Fatal("anonymous grant")
	}
	other := p
	other.Subject = "other"
	if err = manager.Grant(identity.WithPrincipal(context.Background(), other), account.ID, "", expires); err == nil {
		t.Fatal("other owner grant")
	}
	if err = manager.Grant(ctx, account.ID, "run-1", expires); err != nil {
		t.Fatal(err)
	}
	if err = manager.Grant(ctx, account.ID, "run-1", expires); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if err = manager.Grant(ctx, account.ID, "run-1", expires.Add(time.Minute)); err == nil {
		t.Fatal("retry extended grant")
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run-1", Owner: "owner", Source: identity.SourceAgentProvenance, Verified: true}
	policy := BindingAwareGrants{Local: NewSQLGrantReader(db), DB: db, Bindings: binding}
	if ok, err := policy.CanDraft(ctx, agent, account.ID); err != nil || !ok {
		t.Fatalf("draft grant %v %v", ok, err)
	}
	if ok, err := policy.CanSend(ctx, agent, account.ID); err != nil || ok {
		t.Fatalf("draft implied send %v %v", ok, err)
	}
	if err = manager.Grant(identity.WithPrincipal(context.Background(), agent), account.ID, "run-2", expires); err == nil {
		t.Fatal("agent granted draft authority")
	}
	binding.available = false
	if ok, err := policy.CanDraft(ctx, agent, account.ID); err == nil || ok {
		t.Fatal("revoked binding accepted")
	}
	binding.available = true
	if err = manager.Revoke(ctx, account.ID, "run-1"); err != nil {
		t.Fatal(err)
	}
	if ok, err := policy.CanDraft(ctx, agent, account.ID); err != nil || ok {
		t.Fatalf("revoked grant %v %v", ok, err)
	}
}
