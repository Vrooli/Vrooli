package accounts

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

func TestSQLGrantReaderUsesExactVerifiedActorAccountAndExpiry(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := NewSQLRepository(db).Create(ctx, Account{ID: "account-a", Provider: "gmail", ProviderAccountID: "one", BindingID: "binding-a"}); err != nil {
		t.Fatal(err)
	}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "alex", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer-a", Verified: true}
	if _, err := db.Exec(`INSERT INTO mail_account_read_grants VALUES (?, ?, ?, ?, ?, ?)`, "account-a", string(p.Kind), string(p.Source), p.Issuer, p.Subject, 200); err != nil {
		t.Fatal(err)
	}
	reader := NewSQLGrantReader(db)
	reader.now = func() time.Time { return time.Unix(100, 0) }
	if ok, err := reader.CanRead(ctx, p, "account-a"); err != nil || !ok {
		t.Fatalf("granted: %v %v", ok, err)
	}
	expiredActor := p
	expiredActor.ExpiresAt = time.Unix(99, 0)
	if ok, err := reader.CanRead(ctx, expiredActor, "account-a"); err != nil || ok {
		t.Fatalf("expired actor: %v %v", ok, err)
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "alex", Source: identity.SourceAgentProvenance, Verified: true}
	if _, err := db.Exec(`INSERT INTO mail_account_read_grants VALUES (?, ?, ?, ?, ?, ?)`, "account-a", string(agent.Kind), string(agent.Source), agent.Issuer, agent.Subject, 200); err != nil {
		t.Fatal(err)
	}
	if ok, err := reader.CanRead(ctx, agent, "account-a"); err != nil || ok {
		t.Fatalf("stale agent grant accepted: %v %v", ok, err)
	}
	for name, other := range map[string]identity.Principal{
		"different subject": {Kind: p.Kind, Subject: "other", Source: p.Source, Issuer: p.Issuer, Verified: true},
		"different issuer":  {Kind: p.Kind, Subject: p.Subject, Source: p.Source, Issuer: "issuer-b", Verified: true},
		"different kind":    {Kind: identity.ActorAgent, Subject: p.Subject, Source: p.Source, Issuer: p.Issuer, Verified: true},
		"unverified":        {Kind: p.Kind, Subject: p.Subject, Source: p.Source, Issuer: p.Issuer},
	} {
		if ok, err := reader.CanRead(ctx, other, "account-a"); err != nil || ok {
			t.Errorf("%s: %v %v", name, ok, err)
		}
	}
	if ok, err := reader.CanRead(ctx, p, "account-b"); err != nil || ok {
		t.Fatalf("other account: %v %v", ok, err)
	}
	reader.now = func() time.Time { return time.Unix(200, 0) }
	if ok, err := reader.CanRead(ctx, p, "account-a"); err != nil || ok {
		t.Fatalf("expired: %v %v", ok, err)
	}
	reader.now = func() time.Time { return time.Unix(100, 0) }
	if _, err := db.Exec(`DELETE FROM mail_account_read_grants`); err != nil {
		t.Fatal(err)
	}
	if ok, err := reader.CanRead(ctx, p, "account-a"); err != nil || ok {
		t.Fatalf("revoked: %v %v", ok, err)
	}
}

func TestDraftGrantRequiresExactOwnerActorAccountAndLiveGrant(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := NewSQLRepository(db).Create(ctx, Account{ID: "account-a", Provider: "gmail", ProviderAccountID: "one", BindingID: "binding-a"}); err != nil {
		t.Fatal(err)
	}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true}
	r := NewSQLGrantReader(db)
	r.now = func() time.Time { return time.Unix(100, 0) }
	if _, err := db.Exec(`INSERT INTO mail_account_read_grants VALUES (?, ?, ?, ?, ?, ?)`, "account-a", string(p.Kind), string(p.Source), p.Issuer, p.Subject, 200); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.CanDraft(ctx, p, "account-a"); err != nil || ok {
		t.Fatalf("read must not grant draft: %v %v", ok, err)
	}
	if _, err := db.Exec(`INSERT INTO mail_account_draft_grants VALUES (?, ?, ?, ?, ?, ?, ?)`, "account-a", p.OwnerSubject(), string(p.Kind), string(p.Source), p.Issuer, p.Subject, 200); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.CanDraft(ctx, p, "account-a"); err != nil || !ok {
		t.Fatalf("granted: %v %v", ok, err)
	}
	expiredActor := p
	expiredActor.ExpiresAt = time.Unix(99, 0)
	if ok, err := r.CanDraft(ctx, expiredActor, "account-a"); err != nil || ok {
		t.Fatalf("expired actor: %v %v", ok, err)
	}
	otherOwner := p
	otherOwner.Subject = "other-owner"
	otherActor := p
	otherActor.Subject = "other"
	for name, other := range map[string]identity.Principal{"owner": otherOwner, "actor": otherActor} {
		if ok, err := r.CanDraft(ctx, other, "account-a"); err != nil || ok {
			t.Errorf("%s: %v %v", name, ok, err)
		}
	}
	if ok, err := r.CanDraft(ctx, p, "account-b"); err != nil || ok {
		t.Fatalf("other account: %v %v", ok, err)
	}
	r.now = func() time.Time { return time.Unix(200, 0) }
	if ok, err := r.CanDraft(ctx, p, "account-a"); err != nil || ok {
		t.Fatalf("expired: %v %v", ok, err)
	}
	r.now = func() time.Time { return time.Unix(100, 0) }
	if _, err := db.Exec(`DELETE FROM mail_account_draft_grants`); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.CanDraft(ctx, p, "account-a"); err != nil || ok {
		t.Fatalf("revoked: %v %v", ok, err)
	}
}
