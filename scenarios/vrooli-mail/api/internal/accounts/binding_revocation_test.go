package accounts

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/settings"
)

func TestBindingAwareGrantRechecksLocalChangesDuringResolve(t *testing.T) {
	for _, operation := range []string{"read", "draft", "send", "rebind"} {
		t.Run(operation, func(t *testing.T) {
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			if _, err = db.Exec(Schema()); err != nil {
				t.Fatal(err)
			}
			p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true}
			expiry := time.Now().Add(time.Hour).Unix()
			_, err = db.Exec(`INSERT INTO mail_accounts VALUES ('account','gmail','provider','binding','owner','owner@example.test'); INSERT INTO mail_account_bindings VALUES ('account','owner','connection','binding'); INSERT INTO mail_account_read_grants VALUES ('account',?,?,?,?,?); INSERT INTO mail_account_draft_grants VALUES ('account','owner',?,?,?,?,?); INSERT INTO mail_account_send_grants VALUES ('account','owner',?,?,?,?,?)`, string(p.Kind), string(p.Source), p.Issuer, p.Subject, expiry, string(p.Kind), string(p.Source), p.Issuer, p.Subject, expiry, string(p.Kind), string(p.Source), p.Issuer, p.Subject, expiry)
			if err != nil {
				t.Fatal(err)
			}
			binding := Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "owner@example.test", SendEnabled: true}
			resolver := resolvingFunc(func(context.Context, string, string, string) (Binding, error) {
				query := map[string]string{"read": `DELETE FROM mail_account_read_grants`, "draft": `DELETE FROM mail_account_draft_grants`, "send": `DELETE FROM mail_account_send_grants`, "rebind": `UPDATE mail_account_bindings SET binding_id='replacement'`}[operation]
				if _, e := db.Exec(query); e != nil {
					t.Fatal(e)
				}
				return binding, nil
			})
			policy := BindingAwareGrants{Local: NewSQLGrantReader(db), DB: db, Bindings: resolver}
			var ok bool
			switch operation {
			case "draft":
				ok, err = policy.CanDraft(context.Background(), p, "account")
			case "send":
				ok, err = policy.CanSend(context.Background(), p, "account")
			default:
				ok, err = policy.CanRead(context.Background(), p, "account")
			}
			if err != nil || ok {
				t.Fatalf("stale %s authority: allowed=%t err=%v", operation, ok, err)
			}
		})
	}
}

func TestLiveSettingsChangeOwnerAgentAccess(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema() + settings.Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider','binding','owner','owner@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	binding := &registrationBindingFixture{available: true, binding: Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "owner@example.test"}}
	store := settings.Store{DB: db}
	grants := BindingAwareGrants{Local: NewSQLGrantReader(db), DB: db, Bindings: binding, Settings: store}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Source: identity.SourceAgentProvenance, Verified: true}
	ctx := context.Background()
	if ok, err := grants.CanRead(ctx, agent, "a"); err != nil || ok {
		t.Fatalf("default: %v %v", ok, err)
	}
	policy, err := store.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	policy.AllowOwnerAgentsRead = true
	policy, err = store.Update(ctx, policy, policy.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := grants.CanRead(ctx, agent, "a"); err != nil || !ok {
		t.Fatalf("enabled: %v %v", ok, err)
	}
	if ok, err := grants.CanDraft(ctx, agent, "a"); err != nil || ok {
		t.Fatalf("read implied draft: %v %v", ok, err)
	}
	policy.AllowOwnerAgentsRead = false
	if _, err = store.Update(ctx, policy, policy.Revision); err != nil {
		t.Fatal(err)
	}
	if ok, err := grants.CanRead(ctx, agent, "a"); err != nil || ok {
		t.Fatalf("disabled: %v %v", ok, err)
	}
}

func TestConfiguredOwnerAgentAccessRemainsScopedToOperationAndBinding(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('account','gmail','provider','binding','owner','owner@example.test'); INSERT INTO mail_account_bindings VALUES ('account','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	binding := &registrationBindingFixture{available: true, binding: Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "owner@example.test", SendEnabled: true}}
	agent := identity.Principal{Kind: identity.ActorAgent, Source: identity.SourceAgentProvenance, Subject: "run", Owner: "owner", Verified: true, ExpiresAt: time.Now().Add(time.Hour)}
	policy := BindingAwareGrants{Local: NewSQLGrantReader(db), DB: db, Bindings: binding, AgentRead: true}
	ctx := context.Background()
	if ok, err := policy.CanRead(ctx, agent, "account"); err != nil || !ok {
		t.Fatalf("read: %v %v", ok, err)
	}
	if ok, err := policy.CanDraft(ctx, agent, "account"); err != nil || ok {
		t.Fatalf("draft disabled: %v %v", ok, err)
	}
	policy.AgentDraft = true
	if ok, err := policy.CanDraft(ctx, agent, "account"); err != nil || !ok {
		t.Fatalf("draft enabled: %v %v", ok, err)
	}
	if ok, err := policy.CanSend(ctx, agent, "account"); err != nil || ok {
		t.Fatalf("send is separate: %v %v", ok, err)
	}
	policy.AgentRead, policy.AgentDraft = false, false
	delegated := agent
	delegated.Scopes = []string{"vrooli-mail:read", "vrooli-mail:write"}
	delegated.Grant = &identity.OperationGrant{ID: "grant", Approver: "owner", Operations: []string{"mail.message.read"}, Targets: []string{"vrooli-mail:account/account"}, ExpiresAt: time.Now().Add(time.Hour)}
	delegatedCtx := identity.WithPrincipal(ctx, delegated)
	if ok, err := policy.CanRead(delegatedCtx, delegated, "account"); err != nil || !ok {
		t.Fatalf("shared operation read: %v %v", ok, err)
	}
	if ok, err := policy.CanDraft(delegatedCtx, delegated, "account"); err != nil || ok {
		t.Fatalf("read grant cannot draft: %v %v", ok, err)
	}
	delegated.Grant.Operations = []string{"mail.draft.write"}
	if ok, err := policy.CanDraft(identity.WithPrincipal(ctx, delegated), delegated, "account"); err != nil || !ok {
		t.Fatalf("shared operation draft: %v %v", ok, err)
	}
	delegated.Grant.Targets = []string{"vrooli-mail:account/other"}
	if ok, err := policy.CanDraft(identity.WithPrincipal(ctx, delegated), delegated, "account"); err != nil || ok {
		t.Fatalf("wrong target: %v %v", ok, err)
	}
	policy.AgentRead, policy.AgentDraft = true, true
	for name, p := range map[string]identity.Principal{
		"different owner": {Kind: agent.Kind, Source: agent.Source, Subject: agent.Subject, Owner: "other", Verified: true},
		"unverified":      {Kind: agent.Kind, Source: agent.Source, Subject: agent.Subject, Owner: agent.Owner},
		"expired":         {Kind: agent.Kind, Source: agent.Source, Subject: agent.Subject, Owner: agent.Owner, Verified: true, ExpiresAt: time.Now().Add(-time.Second)},
	} {
		if ok, err := policy.CanRead(ctx, p, "account"); err != nil || ok {
			t.Fatalf("%s: %v %v", name, ok, err)
		}
	}
	binding.available = false
	if ok, err := policy.CanRead(ctx, agent, "account"); err == nil || ok {
		t.Fatalf("binding revoked: %v %v", ok, err)
	}
}
