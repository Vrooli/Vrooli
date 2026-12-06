package accounts

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

func TestBackgroundGrantRequiresOwnerServiceBindingAndRevocation(t *testing.T) {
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
	human := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read", "vrooli-mail:write"}, ExpiresAt: now.Add(12 * time.Hour)}
	owner := identity.WithPrincipal(context.Background(), human)
	binding := &registrationBindingFixture{available: true, binding: Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "first", Provider: "gmail", ProviderAccountID: "provider", Address: "owner@example.test"}}
	registrar := Registrar{DB: db, Bindings: binding, Now: func() time.Time { return now }}
	account, err := registrar.Register(owner, "connection", now.Add(10*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	m := BackgroundGrantManager{DB: db, Bindings: binding, Now: func() time.Time { return now }}
	expiry := now.Add(time.Hour)
	if m.Grant(context.Background(), account.ID, "grant", true, false, expiry) == nil {
		t.Fatal("anonymous grant accepted")
	}
	other := human
	other.Subject = "other"
	if m.Grant(identity.WithPrincipal(context.Background(), other), account.ID, "grant", true, false, expiry) == nil {
		t.Fatal("other owner granted")
	}
	writeOnly := human
	writeOnly.Scopes = []string{"vrooli-mail:write"}
	if m.Grant(identity.WithPrincipal(context.Background(), writeOnly), account.ID, "write-only", true, false, expiry) == nil {
		t.Fatal("grant accepted without read capability")
	}
	if m.Grant(owner, account.ID, "too-long", true, false, now.Add(11*time.Hour)) == nil {
		t.Fatal("grant outlived owner read authority")
	}
	if err = m.Grant(owner, account.ID, "grant", true, false, expiry); err != nil {
		t.Fatal(err)
	}
	if err = m.Grant(owner, account.ID, "grant", true, false, expiry); err != nil {
		t.Fatalf("same grant replay: %v", err)
	}
	if m.Grant(owner, account.ID, "grant", true, true, expiry) == nil {
		t.Fatal("replay broadened grant")
	}
	service := identity.Principal{Kind: identity.ActorService, Subject: BackgroundPrincipal, Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour)}
	serviceCtx := identity.WithPrincipal(context.Background(), service)
	scope, e := m.Authorize(serviceCtx, "grant", BackgroundSyncOperation)
	if e != nil || scope.OwnerSubject != "owner" || scope.AccountID != account.ID || scope.BindingID != "first" {
		t.Fatalf("sync scope %+v %v", scope, e)
	}
	tx, e := db.BeginTx(serviceCtx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = m.CheckCommit(serviceCtx, tx, "grant", BackgroundSyncOperation, scope); e != nil {
		t.Fatal(e)
	}
	if e = m.CheckCommit(serviceCtx, tx, "grant", BackgroundNoticeOperation, scope); e == nil {
		t.Fatal("ungranted notice commit accepted")
	}
	if _, e = tx.Exec(`UPDATE mail_background_grants SET revoked=1 WHERE grant_id='grant'`); e != nil {
		t.Fatal(e)
	}
	if e = m.CheckCommit(serviceCtx, tx, "grant", BackgroundSyncOperation, scope); e == nil {
		t.Fatal("revoked grant commit accepted")
	}
	if e = tx.Rollback(); e != nil {
		t.Fatal(e)
	}
	if _, err = m.Authorize(serviceCtx, "grant", BackgroundNoticeOperation); err == nil {
		t.Fatal("ungranted notice accepted")
	}
	if _, err = m.Authorize(owner, "grant", BackgroundSyncOperation); err == nil {
		t.Fatal("human impersonated service")
	}
	wrong := service
	wrong.Subject = "other-service"
	if _, err = m.Authorize(identity.WithPrincipal(context.Background(), wrong), "grant", BackgroundSyncOperation); err == nil {
		t.Fatal("other service accepted")
	}
	wrong = service
	wrong.Scopes = []string{"vrooli-mail:read"}
	if _, err = m.Authorize(identity.WithPrincipal(context.Background(), wrong), "grant", BackgroundSyncOperation); err == nil {
		t.Fatal("service without write capability accepted")
	}
	binding.available = false
	if _, err = m.Authorize(serviceCtx, "grant", BackgroundSyncOperation); err == nil {
		t.Fatal("unavailable binding accepted")
	}
	binding.available = true
	if err = m.Revoke(owner, account.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Authorize(serviceCtx, "grant", BackgroundSyncOperation); err == nil {
		t.Fatal("revoked grant accepted")
	}
	if m.Grant(owner, account.ID, "grant", true, false, expiry) == nil {
		t.Fatal("revoked grant replay revived authority")
	}
	if err = m.Grant(owner, account.ID, "grant-two", true, true, expiry); err != nil {
		t.Fatal(err)
	}
	binding.binding.BindingID = "second"
	if _, err = registrar.Rebind(owner, account.ID, "connection", "first", expiry); err != nil {
		t.Fatal(err)
	}
	var revoked int
	if err = db.QueryRow(`SELECT revoked FROM mail_background_grants WHERE grant_id='grant-two'`).Scan(&revoked); err != nil || revoked != 1 {
		t.Fatalf("rebind did not revoke: %d %v", revoked, err)
	}
	if _, err = m.Authorize(serviceCtx, "grant-two", BackgroundSyncOperation); err == nil {
		t.Fatal("rebind retained old authority")
	}
}
