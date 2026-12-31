package accounts

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

type registrationBindingFixture struct {
	binding   Binding
	available bool
	calls     int
}

func (f *registrationBindingFixture) Resolve(_ context.Context, owner, connection, binding string) (Binding, error) {
	f.calls++
	if !f.available || owner != f.binding.OwnerSubject || connection != f.binding.ConnectionID || (binding != "" && binding != f.binding.BindingID) {
		return Binding{}, ErrBindingUnavailable
	}
	return f.binding, nil
}
func TestRegistrationAndReadsRequireCurrentOwnerAndBinding(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write", "vrooli-mail:read"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	binding := &registrationBindingFixture{available: true, binding: Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "mb-" + "123", Provider: "gmail", ProviderAccountID: "google-sub", Address: "owner@example.test", CredentialVersion: "version"}}
	registrar := Registrar{DB: db, Bindings: binding, Now: func() time.Time { return now }}
	if _, err = registrar.Register(context.Background(), "connection", now.Add(time.Hour)); !errors.Is(err, ErrRegistration) {
		t.Fatalf("anonymous: %v", err)
	}
	account, err := registrar.Register(ctx, "connection", now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	again, err := registrar.Register(ctx, "connection", now.Add(48*time.Hour))
	if err != nil || again.ID != account.ID {
		t.Fatalf("replay %+v %v", again, err)
	}
	var expiry int64
	if err = db.QueryRow(`SELECT expires_at_unix FROM mail_account_read_grants WHERE account_id=?`, account.ID).Scan(&expiry); err != nil || expiry != now.Add(24*time.Hour).Unix() {
		t.Fatalf("replay extended grant: %d %v", expiry, err)
	}
	grants := NewSQLGrantReader(db)
	if allowed, err := grants.CanDraft(ctx, p, account.ID); err != nil || allowed {
		t.Fatalf("draft implied: %v %v", allowed, err)
	}
	if allowed, err := grants.CanSend(ctx, p, account.ID); err != nil || allowed {
		t.Fatalf("send implied: %v %v", allowed, err)
	}
	policy := BindingAwareGrants{Local: grants, DB: db, Bindings: binding}
	if ok, err := policy.CanRead(ctx, p, account.ID); err != nil || !ok {
		t.Fatalf("read: %v %v", ok, err)
	}
	missingResolver := BindingAwareGrants{Local: grants, DB: db}
	if ok, err := missingResolver.CanRead(ctx, p, account.ID); ok || !errors.Is(err, ErrBindingUnavailable) {
		t.Fatalf("missing live resolver: %v %v", ok, err)
	}
	other := p
	other.Subject = "other"
	calls := binding.calls
	if ok, err := policy.CanRead(ctx, other, account.ID); err != nil || ok || binding.calls != calls {
		t.Fatalf("other actor: %v %v", ok, err)
	}
	binding.available = false
	if ok, err := policy.CanRead(ctx, p, account.ID); ok || !errors.Is(err, ErrBindingUnavailable) {
		t.Fatalf("unbound: %v %v", ok, err)
	}
	binding.available = true
	binding.binding.BindingID = "mb-rebound"
	if ok, err := policy.CanRead(ctx, p, account.ID); ok || !errors.Is(err, ErrBindingUnavailable) {
		t.Fatalf("rebind revived grant: %v %v", ok, err)
	}
	if _, err = registrar.Register(ctx, "connection", now.Add(time.Hour)); !errors.Is(err, ErrRegistration) {
		t.Fatalf("implicit rebind should not replace account: %v", err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM mail_accounts`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("unexpected account after failed registration: %d %v", count, err)
	}
}

// multiBindingFixture resolves one current Hub binding per connection so a
// single owner can hold several mailboxes without any per-account special case.
type multiBindingFixture struct{ bindings map[string]Binding }

func (f *multiBindingFixture) Resolve(_ context.Context, owner, connection, binding string) (Binding, error) {
	current, ok := f.bindings[connection]
	if !ok || owner != current.OwnerSubject || (binding != "" && binding != current.BindingID) {
		return Binding{}, ErrBindingUnavailable
	}
	return current, nil
}

// TestRegistrationCoexistsForMultipleMailboxes proves the registration,
// binding, and read-grant paths are data-driven: one owner can register a
// second mailbox alongside the first, both accounts coexist, and an
// unavailable binding on one never affects the other.
func TestRegistrationCoexistsForMultipleMailboxes(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write", "vrooli-mail:read"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	bindings := &multiBindingFixture{bindings: map[string]Binding{
		"conn-personal": {OwnerSubject: "owner", ConnectionID: "conn-personal", BindingID: "mb-" + "personal000000000000000000000000000000", Provider: "gmail", ProviderAccountID: "sub-personal", Address: "personal@example.test", CredentialVersion: "v1"},
		"conn-official": {OwnerSubject: "owner", ConnectionID: "conn-official", BindingID: "mb-" + "official000000000000000000000000000000", Provider: "gmail", ProviderAccountID: "sub-official", Address: "official@example.test", CredentialVersion: "v1"},
	}}
	registrar := Registrar{DB: db, Bindings: bindings, Now: func() time.Time { return now }}

	personal, err := registrar.Register(ctx, "conn-personal", now.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("register personal: %v", err)
	}
	official, err := registrar.Register(ctx, "conn-official", now.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("register official: %v", err)
	}
	if personal.ID == official.ID {
		t.Fatalf("distinct mailboxes shared one account id %q", personal.ID)
	}
	if personal.Address != "personal@example.test" || official.Address != "official@example.test" {
		t.Fatalf("addresses not carried per account: %+v %+v", personal, official)
	}

	var accounts, grants, bound int
	if err = db.QueryRow(`SELECT count(*) FROM mail_accounts`).Scan(&accounts); err != nil || accounts != 2 {
		t.Fatalf("account count = %d, %v; want 2", accounts, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_account_read_grants`).Scan(&grants); err != nil || grants != 2 {
		t.Fatalf("read grant count = %d, %v; want 2", grants, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_account_bindings`).Scan(&bound); err != nil || bound != 2 {
		t.Fatalf("binding count = %d, %v; want 2", bound, err)
	}

	policy := BindingAwareGrants{Local: NewSQLGrantReader(db), DB: db, Bindings: bindings}
	for _, account := range []Account{personal, official} {
		if ok, err := policy.CanRead(ctx, p, account.ID); err != nil || !ok {
			t.Fatalf("read %s: %v %v", account.ID, ok, err)
		}
	}

	// The official connection going away must not disturb the personal mailbox.
	delete(bindings.bindings, "conn-official")
	if ok, err := policy.CanRead(ctx, p, official.ID); ok || !errors.Is(err, ErrBindingUnavailable) {
		t.Fatalf("official read after unbind: %v %v", ok, err)
	}
	if ok, err := policy.CanRead(ctx, p, personal.ID); err != nil || !ok {
		t.Fatalf("personal read survived peer unbind: %v %v", ok, err)
	}
	items, incomplete, err := NewService(NewSQLRepository(db), ownerReadAdapter{grants: policy, principal: p}).List(ctx)
	if err != nil || !incomplete || len(items) != 1 || items[0].ID != personal.ID {
		t.Fatalf("list after peer unbind: %+v incomplete=%v err=%v", items, incomplete, err)
	}
}

// ownerReadAdapter lets the service list path reuse the binding-aware policy
// for the already-established owner principal.
type ownerReadAdapter struct {
	grants    BindingAwareGrants
	principal identity.Principal
}

func (a ownerReadAdapter) CanReadAccount(ctx context.Context, id string) (bool, error) {
	return a.grants.CanRead(ctx, a.principal, id)
}

func TestExplicitRebindPreservesMailboxAndRevokesOldAuthority(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write", "vrooli-mail:read"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	binding := &registrationBindingFixture{available: true, binding: Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "old-binding", Provider: "gmail", ProviderAccountID: "google-sub", Address: "owner@example.test"}}
	registrar := Registrar{DB: db, Bindings: binding, Now: func() time.Time { return now }}
	account, err := registrar.Register(ctx, "connection", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`INSERT INTO mail_account_draft_grants VALUES (?, 'owner', 'human', 'scenario-authenticator', 'issuer', 'owner', 9999999999)`,
		`INSERT INTO mail_account_send_grants VALUES (?, 'owner', 'human', 'scenario-authenticator', 'issuer', 'owner', 9999999999)`,
		`INSERT INTO mail_verified_sender_aliases VALUES (?, 'old-binding', 'owner@example.test', 1, 9999999999)`,
	} {
		if _, err = db.Exec(query, account.ID); err != nil {
			t.Fatal(err)
		}
	}
	binding.binding.BindingID = "new-binding"
	binding.binding.Address = "renamed@example.test"
	if _, err = registrar.Rebind(context.Background(), account.ID, "connection", "old-binding", now.Add(time.Hour)); !errors.Is(err, ErrRegistration) {
		t.Fatalf("anonymous rebind: %v", err)
	}
	binding.binding.ProviderAccountID = "another-user"
	if _, err = registrar.Rebind(ctx, account.ID, "connection", "old-binding", now.Add(time.Hour)); !errors.Is(err, ErrRegistration) {
		t.Fatalf("different provider account: %v", err)
	}
	binding.binding.ProviderAccountID = "google-sub"
	// Failure after authority deletion must roll the entire replacement back.
	if _, err = db.Exec(`CREATE TRIGGER reject_binding_change BEFORE UPDATE ON mail_account_bindings BEGIN SELECT RAISE(ABORT, 'fixture failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = registrar.Rebind(ctx, account.ID, "connection", "old-binding", now.Add(time.Hour)); !errors.Is(err, ErrRegistration) {
		t.Fatalf("failed transaction: %v", err)
	}
	var oldBinding string
	var oldGrants int
	if err = db.QueryRow(`SELECT binding_id FROM mail_accounts WHERE id=?`, account.ID).Scan(&oldBinding); err != nil || oldBinding != "old-binding" {
		t.Fatalf("partial binding update: %q %v", oldBinding, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_account_send_grants WHERE account_id=?`, account.ID).Scan(&oldGrants); err != nil || oldGrants != 1 {
		t.Fatalf("partial grant deletion: %d %v", oldGrants, err)
	}
	if _, err = db.Exec(`DROP TRIGGER reject_binding_change`); err != nil {
		t.Fatal(err)
	}
	rebound, err := registrar.Rebind(ctx, account.ID, "connection", "old-binding", now.Add(time.Hour))
	if err != nil || rebound.ID != account.ID || rebound.BindingID != "new-binding" || rebound.Address != "renamed@example.test" {
		t.Fatalf("rebind: %+v %v", rebound, err)
	}
	if _, err = registrar.Rebind(ctx, account.ID, "connection", "old-binding", now.Add(time.Hour)); !errors.Is(err, ErrRegistration) {
		t.Fatalf("stale rebind: %v", err)
	}
	for _, table := range []string{"mail_account_draft_grants", "mail_account_send_grants", "mail_verified_sender_aliases"} {
		var n int
		if err = db.QueryRow(`SELECT count(*) FROM `+table+` WHERE account_id=?`, account.ID).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s retains old authority: %d %v", table, n, err)
		}
	}
	grants := NewSQLGrantReader(db)
	policy := BindingAwareGrants{Local: grants, DB: db, Bindings: binding}
	if ok, err := policy.CanRead(ctx, p, account.ID); err != nil || !ok {
		t.Fatalf("new read grant: %v %v", ok, err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM mail_accounts`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate mailbox: %d %v", count, err)
	}
}

func TestBindingAwareGrantsEnforceLiveBindingForEachAction(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}}
	ctx := identity.WithPrincipal(context.Background(), p)
	binding := &registrationBindingFixture{available: true, binding: Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "google-sub", Address: "owner@example.test", SendEnabled: true}}
	registrar := Registrar{DB: db, Bindings: binding, Now: func() time.Time { return now }}
	account, err := registrar.Register(ctx, "connection", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"mail_account_draft_grants", "mail_account_send_grants"} {
		_, err = db.Exec(`INSERT INTO `+table+` (account_id,owner_subject,actor_kind,actor_source,actor_issuer,actor_subject,expires_at_unix) VALUES (?,?,?,?,?,?,?)`, account.ID, p.OwnerSubject(), string(p.Kind), string(p.Source), p.Issuer, p.Subject, now.Add(time.Hour).Unix())
		if err != nil {
			t.Fatal(err)
		}
	}
	policy := BindingAwareGrants{Local: NewSQLGrantReader(db), DB: db, Bindings: binding}
	actions := map[string]func(context.Context, identity.Principal, string) (bool, error){"read": policy.CanRead, "draft": policy.CanDraft, "send": policy.CanSend}
	for name, check := range actions {
		if ok, err := check(ctx, p, account.ID); err != nil || !ok {
			t.Fatalf("%s while bound: %v %v", name, ok, err)
		}
		other := p
		other.Subject = "other"
		calls := binding.calls
		if ok, err := check(ctx, other, account.ID); err != nil || ok || binding.calls != calls {
			t.Fatalf("%s missing local grant: %v %v", name, ok, err)
		}
	}
	binding.binding.SendEnabled = false
	if ok, err := policy.CanSend(ctx, p, account.ID); err != nil || ok {
		t.Fatalf("send without provider scope: %v %v", ok, err)
	}
	if ok, err := policy.CanRead(ctx, p, account.ID); err != nil || !ok {
		t.Fatalf("read changed by send scope: %v %v", ok, err)
	}
	binding.binding.SendEnabled = true
	binding.available = false
	for name, check := range actions {
		if ok, err := check(ctx, p, account.ID); ok || !errors.Is(err, ErrBindingUnavailable) {
			t.Fatalf("%s after unbind: %v %v", name, ok, err)
		}
	}
	binding.available = true
	binding.binding.BindingID = "different-generation"
	for name, check := range actions {
		if ok, err := check(ctx, p, account.ID); ok || !errors.Is(err, ErrBindingUnavailable) {
			t.Fatalf("%s after rebind: %v %v", name, ok, err)
		}
	}
}
