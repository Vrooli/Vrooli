package contentaccess

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

func TestDelegationRequiresOwnerAndRemainsBoundToParent(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	grants := SQLGrants{DB: db, Now: func() time.Time { return now }}
	owner := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, Scopes: []string{"document-manager:write"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), owner)
	if err = grants.DelegateRead(ctx, "doc", "run", now.Add(time.Minute)); err == nil {
		t.Fatal("delegated without parent")
	}
	if _, err = db.Exec(`INSERT INTO document_content_grants VALUES (?,?,?,?,?,?,?)`, "doc", "owner", string(owner.Kind), string(owner.Source), owner.Issuer, owner.Subject, now.Add(10*time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	if err = grants.DelegateRead(ctx, "doc", "run", now.Add(11*time.Minute)); err == nil {
		t.Fatal("delegation outlives parent")
	}
	if err = grants.DelegateRead(ctx, "doc", "run", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err = grants.DelegateRead(ctx, "doc", "run", now.Add(time.Minute)); err != nil {
		t.Fatalf("identical retry: %v", err)
	}
	if err = grants.DelegateRead(ctx, "doc", "run", now.Add(2*time.Minute)); err == nil {
		t.Fatal("retry extended delegation")
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Source: identity.SourceAgentProvenance, Verified: true}
	if ok, err := grants.CanRead(ctx, agent, "doc"); err != nil || !ok {
		t.Fatalf("delegation %v %v", ok, err)
	}
	other := agent
	other.Subject = "other"
	if ok, err := grants.CanRead(ctx, other, "doc"); err != nil || ok {
		t.Fatalf("other run %v %v", ok, err)
	}
	if _, err = db.Exec(`DELETE FROM document_content_grants`); err != nil {
		t.Fatal(err)
	}
	if ok, err := grants.CanRead(ctx, agent, "doc"); err != nil || ok {
		t.Fatalf("parent revoked %v %v", ok, err)
	}
	if _, err = db.Exec(`INSERT INTO document_content_grants VALUES (?,?,?,?,?,?,?)`, "doc", "owner", string(owner.Kind), string(owner.Source), owner.Issuer, owner.Subject, now.Add(10*time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	if ok, err := grants.CanRead(ctx, agent, "doc"); err != nil || ok {
		t.Fatalf("reissued parent resurrected delegation %v %v", ok, err)
	}
}
