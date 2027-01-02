package mailbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
)

type organizeBinding struct {
	modify          bool
	revoke          func()
	calls, revokeAt int
}

func (b *organizeBinding) Resolve(_ context.Context, owner, connection, binding string) (accounts.Binding, error) {
	b.calls++
	if b.revoke != nil && b.calls == b.revokeAt {
		f := b.revoke
		b.revoke = nil
		f()
	}
	return accounts.Binding{OwnerSubject: owner, ConnectionID: connection, BindingID: binding, Provider: "gmail", ProviderAccountID: "provider", Address: "owner@example.test", ModifyEnabled: b.modify}, nil
}

type organizeProvider struct {
	calls int
	fail  bool
}

func (p *organizeProvider) Modify(_ context.Context, binding, message, action string) (gmail.ModifyReceipt, error) {
	p.calls++
	if binding != "binding" || message != "message" || action != "archive" {
		return gmail.ModifyReceipt{}, errors.New("unexpected operation")
	}
	if p.fail {
		return gmail.ModifyReceipt{}, errors.New("lost response")
	}
	return gmail.ModifyReceipt{MessageID: message, LabelIDs: []string{"STARRED"}}, nil
}
func TestOrganizerEnforcesOwnerCapturedMessageAndLiveModify(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider','binding','owner','owner@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(gmail.Message{ID: "message", ThreadID: "thread", LabelIDs: []string{"INBOX"}, Payload: &gmail.MessagePart{MimeType: "text/plain"}})
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('a','message','thread','h',?,100,1)`, data); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read", "vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour)}
	if _, err = db.Exec(`INSERT INTO mail_account_read_grants VALUES (?,?,?,?,?,?)`, "a", string(p.Kind), string(p.Source), p.Issuer, p.Subject, now.Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	binding := &organizeBinding{modify: true}
	provider := &organizeProvider{}
	grants := accounts.BindingAwareGrants{Local: accounts.NewSQLGrantReader(db), DB: db, Bindings: binding}
	service := Organizer{DB: db, Messages: ReadService{DB: db, Grants: grants, Now: func() time.Time { return now }}, Accounts: accounts.NewSQLRepository(db), Grants: grants, Bindings: binding, Provider: provider, Now: func() time.Time { return now }}
	ctx := identity.WithPrincipal(context.Background(), p)
	agent := p
	agent.Kind = identity.ActorAgent
	for _, tc := range []struct {
		ctx                      context.Context
		account, message, action string
	}{
		{context.Background(), "a", "message", "archive"}, {identity.WithPrincipal(context.Background(), agent), "a", "message", "archive"}, {ctx, "other", "message", "archive"}, {ctx, "a", "missing", "archive"}, {ctx, "a", "message", "delete"},
	} {
		if _, err = service.Modify(tc.ctx, tc.account, tc.message, tc.action); !errors.Is(err, ErrOrganizeDenied) || provider.calls != 0 {
			t.Fatalf("unauthorized %+v %v calls=%d", tc, err, provider.calls)
		}
	}
	binding.modify = false
	if _, err = service.Modify(ctx, "a", "message", "archive"); !errors.Is(err, ErrOrganizeDenied) || provider.calls != 0 {
		t.Fatal("read grant implied modify")
	}
	binding.modify = true
	receipt, err := service.Modify(ctx, "a", "message", "archive")
	if err != nil || receipt.MessageID != "message" || provider.calls != 1 {
		t.Fatalf("receipt %+v %v", receipt, err)
	}
	var captured []byte
	if err = db.QueryRow(`SELECT payload_json FROM mail_captured_messages WHERE account_id='a' AND provider_message_id='message'`).Scan(&captured); err != nil || string(captured) != string(data) {
		t.Fatal("provider response altered capture")
	}
	binding.calls, binding.revokeAt = 0, 4
	binding.revoke = func() {
		if _, e := db.Exec(`DELETE FROM mail_account_read_grants WHERE account_id='a'`); e != nil {
			t.Fatal(e)
		}
	}
	if _, err = service.Modify(ctx, "a", "message", "archive"); !errors.Is(err, ErrOrganizeDenied) || provider.calls != 1 {
		t.Fatalf("revoked during binding resolution: %v calls=%d", err, provider.calls)
	}
	if _, err = db.Exec(`INSERT INTO mail_account_read_grants VALUES (?,?,?,?,?,?)`, "a", string(p.Kind), string(p.Source), p.Issuer, p.Subject, now.Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	// A trusted run needs read access and a shared account-scoped operation grant.
	delegated := p
	delegated.Kind, delegated.Source, delegated.Issuer, delegated.Subject, delegated.Owner = identity.ActorAgent, identity.SourceAgentProvenance, "", "run", "owner"
	grants.AgentRead = true
	service.Grants, service.Messages.Grants = grants, grants
	agentCtx := identity.WithPrincipal(context.Background(), delegated)
	if _, err = service.Modify(agentCtx, "a", "message", "archive"); !errors.Is(err, ErrOrganizeDenied) || provider.calls != 1 {
		t.Fatalf("read implied agent modify: %v", err)
	}
	delegated.Grant = &identity.OperationGrant{ID: "grant", Approver: "owner", Operations: []string{"mail.message.organize"}, Targets: []string{"vrooli-mail:account/a"}, ExpiresAt: now.Add(time.Hour)}
	agentCtx = identity.WithPrincipal(context.Background(), delegated)
	if _, err = service.Modify(agentCtx, "a", "message", "archive"); err != nil || provider.calls != 2 {
		t.Fatalf("delegated action: %v calls=%d", err, provider.calls)
	}
	binding.calls, binding.revokeAt = 0, 1
	binding.revoke = func() { delegated.Grant.ExpiresAt = now.Add(-time.Second) }
	if _, err = service.Modify(agentCtx, "a", "message", "archive"); !errors.Is(err, ErrOrganizeDenied) || provider.calls != 2 {
		t.Fatalf("revoked agent action: %v", err)
	}
	provider.fail = true
	if _, err = service.Modify(ctx, "a", "message", "archive"); !errors.Is(err, ErrOrganizeUncertain) || provider.calls != 3 {
		t.Fatalf("uncertain %v calls=%d", err, provider.calls)
	}
}
