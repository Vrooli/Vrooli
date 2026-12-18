package communication

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
)

func TestAccountSendAuthorityRequiresGrantCurrentBindingAndVerifiedAlias(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(accounts.Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	repo := accounts.NewSQLRepository(db)
	account := accounts.Account{ID: "account-a", Provider: "gmail", ProviderAccountID: "provider-account", BindingID: "binding", Address: "sender@example.test"}
	if err = repo.Create(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}}
	ctx := identity.WithPrincipal(context.Background(), p)
	scope := ProposalScope{OwnerSubject: "owner", AccountID: account.ID}
	snapshot := exampleSnapshot()
	snapshot.Attachments = nil
	authority := AccountSendAuthority{Grants: accounts.NewSQLGrantReader(db), Accounts: repo}
	check := func(want bool) {
		t.Helper()
		err := authority.AuthorizeSend(ctx, scope, "binding", snapshot)
		if (err == nil) != want {
			t.Fatalf("allowed=%v err=%v", want, err)
		}
	}
	if _, err = db.Exec(`INSERT INTO mail_account_draft_grants VALUES (?,?,?,?,?,?,?)`, account.ID, "owner", string(p.Kind), string(p.Source), p.Issuer, p.Subject, now+100); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_verified_sender_aliases VALUES (?,?,?,?,?)`, account.ID, "binding", "sender@example.test", now-1, now+100); err != nil {
		t.Fatal(err)
	}
	check(false) // Draft is not send authority.
	if _, err = db.Exec(`INSERT INTO mail_account_send_grants VALUES (?,?,?,?,?,?,?)`, account.ID, "owner", string(p.Kind), string(p.Source), p.Issuer, p.Subject, now+100); err != nil {
		t.Fatal(err)
	}
	check(true)
	otherOwner := scope
	otherOwner.OwnerSubject = "other"
	if !errors.Is(authority.AuthorizeSend(ctx, otherOwner, "binding", snapshot), ErrSendNotAuthorized) {
		t.Fatal("different owner accepted")
	}
	for name, mutate := range map[string]func(*Snapshot){"provider": func(s *Snapshot) { s.ProviderID = "other" }, "provider account": func(s *Snapshot) { s.ProviderAccountID = "other" }, "sender": func(s *Snapshot) { s.Sender = "other@example.test" }, "binding": func(s *Snapshot) { s.BindingID = "other" }} {
		t.Run(name, func(t *testing.T) {
			s := snapshot
			mutate(&s)
			if !errors.Is(authority.AuthorizeSend(ctx, scope, s.BindingID, s), ErrSendNotAuthorized) {
				t.Fatal("changed identity accepted")
			}
		})
	}
	if _, err = db.Exec(`UPDATE mail_verified_sender_aliases SET expires_at_unix=?`, now-1); err != nil {
		t.Fatal(err)
	}
	check(false)
	if _, err = db.Exec(`UPDATE mail_verified_sender_aliases SET expires_at_unix=?`, now+100); err != nil {
		t.Fatal(err)
	}
	check(true)
	if _, err = db.Exec(`DELETE FROM mail_account_send_grants`); err != nil {
		t.Fatal(err)
	}
	check(false)
}
