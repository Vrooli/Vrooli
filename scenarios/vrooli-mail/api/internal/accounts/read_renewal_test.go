package accounts

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

type resolvingFunc func(context.Context, string, string, string) (Binding, error)

func (f resolvingFunc) Resolve(ctx context.Context, owner, connection, binding string) (Binding, error) {
	return f(ctx, owner, connection, binding)
}

func TestRenewReadRequiresOwnerAndLiveBindingAfterExpiry(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write", "vrooli-mail:read"}, ExpiresAt: now.Add(72 * time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	binding := &registrationBindingFixture{available: true, binding: Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "owner@example.test"}}
	r := Registrar{DB: db, Bindings: binding, Now: func() time.Time { return now }}
	account, err := r.Register(ctx, "connection", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Hour)
	expiry := now.Add(24 * time.Hour)
	other := p
	other.Subject = "other"
	if r.RenewReadGrant(identity.WithPrincipal(context.Background(), other), account.ID, expiry) == nil {
		t.Fatal("other owner renewed grant")
	}
	if r.RenewReadGrant(context.Background(), account.ID, expiry) == nil {
		t.Fatal("anonymous renewal accepted")
	}
	binding.available = false
	if r.RenewReadGrant(ctx, account.ID, expiry) == nil {
		t.Fatal("unavailable binding accepted")
	}
	binding.available = true
	if err = r.RenewReadGrant(ctx, account.ID, expiry); err != nil {
		t.Fatal(err)
	}
	var actual int64
	if err = db.QueryRow(`SELECT expires_at_unix FROM mail_account_read_grants WHERE account_id=?`, account.ID).Scan(&actual); err != nil || actual != expiry.Unix() {
		t.Fatalf("expiry=%d err=%v", actual, err)
	}
	var grants int
	if err = db.QueryRow(`SELECT (SELECT count(*) FROM mail_account_draft_grants)+(SELECT count(*) FROM mail_account_send_grants)`).Scan(&grants); err != nil || grants != 0 {
		t.Fatalf("unexpected privileges=%d err=%v", grants, err)
	}
	if r.RenewReadGrant(ctx, account.ID, now.Add(367*24*time.Hour)) == nil {
		t.Fatal("overlong renewal accepted")
	}
	// Simulate a rebind after the old binding was read, but before the grant
	// write. The old evidence must not authorize the replacement binding.
	r.Bindings = resolvingFunc(func(context.Context, string, string, string) (Binding, error) {
		if _, e := db.Exec(`UPDATE mail_accounts SET binding_id='new-binding' WHERE id=?`, account.ID); e != nil {
			t.Fatal(e)
		}
		if _, e := db.Exec(`UPDATE mail_account_bindings SET binding_id='new-binding' WHERE account_id=?`, account.ID); e != nil {
			t.Fatal(e)
		}
		return binding.binding, nil
	})
	if r.RenewReadGrant(ctx, account.ID, now.Add(48*time.Hour)) == nil {
		t.Fatal("stale binding renewed access")
	}
	if err = db.QueryRow(`SELECT expires_at_unix FROM mail_account_read_grants WHERE account_id=?`, account.ID).Scan(&actual); err != nil || actual != expiry.Unix() {
		t.Fatalf("stale write changed expiry=%d err=%v", actual, err)
	}
}
