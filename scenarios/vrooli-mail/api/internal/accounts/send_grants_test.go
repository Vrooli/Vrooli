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

func TestSendGrantRequiresHumanCurrentScopeAndVerifiedPrimarySender(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "accounts.db"))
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
	verified := "owner@example.test"
	calls := 0
	manager := SendGrantManager{DB: db, Bindings: binding, Verifier: PrimarySenderVerifierFunc(func(context.Context, string) (string, error) { calls++; return verified, nil }), Now: func() time.Time { return now }}
	expiry := now.Add(30 * time.Minute)
	if err = manager.Grant(context.Background(), account.ID, account.Address, expiry); err == nil || calls != 0 {
		t.Fatal("anonymous granted")
	}
	if err = manager.Grant(ctx, account.ID, account.Address, expiry); err == nil || calls != 0 {
		t.Fatal("read scope implied send")
	}
	binding.binding.SendEnabled = true
	verified = "other@example.test"
	if err = manager.Grant(ctx, account.ID, account.Address, expiry); err == nil {
		t.Fatal("unverified sender accepted")
	}
	verified = account.Address
	if err = manager.Grant(ctx, account.ID, "other@example.test", expiry); err == nil {
		t.Fatal("unconfirmed account address accepted")
	}
	if err = manager.Grant(ctx, account.ID, account.Address, expiry); err != nil {
		t.Fatal(err)
	}
	policy := BindingAwareGrants{Local: NewSQLGrantReader(db), DB: db, Bindings: binding}
	if ok, err := policy.CanSend(ctx, p, account.ID); err != nil || !ok {
		t.Fatalf("human grant %v %v", ok, err)
	}
	expiredActor := p
	expiredActor.ExpiresAt = now.Add(-time.Second)
	if ok, err := policy.CanSend(ctx, expiredActor, account.ID); err != nil || ok {
		t.Fatalf("expired actor %v %v", ok, err)
	}
	if ok, err := policy.IsVerifiedSender(ctx, account.ID, "binding", account.Address); err != nil || !ok {
		t.Fatalf("attestation %v %v", ok, err)
	}
	if err = manager.Grant(ctx, account.ID, account.Address, expiry); err != nil {
		t.Fatalf("identical retry: %v", err)
	}
	if err = manager.Grant(ctx, account.ID, account.Address, expiry.Add(time.Minute)); err == nil {
		t.Fatal("retry extended grant")
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run-1", Owner: "owner", Source: identity.SourceAgentProvenance, Verified: true}
	if ok, err := policy.CanSend(ctx, agent, account.ID); err != nil || ok {
		t.Fatalf("owner grant must not authorize agent %v %v", ok, err)
	}
	if err = manager.Grant(identity.WithPrincipal(context.Background(), agent), account.ID, account.Address, expiry); err == nil {
		t.Fatal("agent issued grant")
	}
	binding.binding.SendEnabled = false
	if ok, err := policy.CanSend(ctx, p, account.ID); err != nil || ok {
		t.Fatalf("revoked provider scope %v %v", ok, err)
	}
	binding.binding.SendEnabled = true
	if ok, err := policy.CanSend(ctx, p, account.ID); err != nil || !ok {
		t.Fatalf("human grant changed %v %v", ok, err)
	}
	manager.Verifier = PrimarySenderVerifierFunc(func(context.Context, string) (string, error) {
		if _, err := db.Exec(`DELETE FROM mail_account_read_grants WHERE account_id=?`, account.ID); err != nil {
			t.Fatal(err)
		}
		return account.Address, nil
	})
	if err = manager.Grant(ctx, account.ID, account.Address, expiry); err == nil {
		t.Fatal("revoked read grant accepted during verification")
	}
	if err = manager.Revoke(ctx, account.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := policy.CanSend(ctx, p, account.ID); err != nil || ok {
		t.Fatalf("owner revoke: %v %v", ok, err)
	}
}
