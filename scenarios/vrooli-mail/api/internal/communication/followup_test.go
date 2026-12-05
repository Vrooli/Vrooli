package communication

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
)

type followProposalFixture struct{ stored StoredProposal }
type followListFixture struct{ *reconcileStoreFixture }

func (f *followListFixture) ListSentIDs(_ context.Context, scope ProposalScope, _ string, _ int) ([]string, string, error) {
	if scope.OwnerSubject != "owner" || scope.AccountID != "account" {
		return nil, "", ErrSendConflict
	}
	return []string{"command"}, "", nil
}

func (f *followProposalFixture) Get(_ context.Context, scope ProposalScope, id string) (StoredProposal, error) {
	if scope.OwnerSubject != "owner" || scope.AccountID != "account" || id != "proposal" {
		return StoredProposal{}, errors.New("denied")
	}
	return f.stored, nil
}
func TestFollowUpRequiresSentReceiptCurrentAuthorityAndExactTerms(t *testing.T) {
	snapshot := exampleSnapshot()
	snapshot.AccountID = "account"
	snapshot.ProviderID = "gmail"
	snapshot.ProviderAccountID = "provider"
	snapshot.BindingID = "binding"
	snapshot.Attachments = nil
	review := DecisionContext{Question: "Send?", Why: "Context", FollowUpOwner: "Work owner", OnReply: "Review reply", OnSilence: "Wait", NotifyAccountOwner: true, Verification: RecipientCheck{Status: "unverified", Details: "Not checked"}}
	request, err := BuildDecisionAsk("proposal", snapshot, review, time.Now().Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	store := &reconcileStoreFixture{command: SendCommand{ProposalID: "proposal", AskID: "ask", State: "sent", BindingID: "binding", MessageID: "<original@example.test>", ProviderMessageID: "message", ProviderThreadID: "thread", Snapshot: snapshot}}
	grants := &reconcileGrantFixture{}
	proposal := &followProposalFixture{stored: StoredProposal{Request: request, AskID: "ask", Status: "ready"}}
	svc := FollowUpReader{Recovery: SendReconciler{Commands: store, Grants: grants, Accounts: proposalAccountsFixture{account: accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "provider", BindingID: "binding"}}}, Proposals: proposal}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: time.Now().Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	if _, err = svc.Get(context.Background(), "account", "command"); err == nil {
		t.Fatal("anonymous read accepted")
	}
	got, err := svc.Get(ctx, "account", "command")
	if err != nil || got.Owner != "Work owner" || got.OnReply != "Review reply" || got.ThreadID != "thread" || !got.NotifyAccountOwner {
		t.Fatalf("follow-up %+v %v", got, err)
	}
	svc.Recovery.Commands = &followListFixture{store}
	listed, next, err := svc.List(ctx, "account", "", 10)
	if err != nil || len(listed) != 1 || listed[0].CommandID != "command" || listed[0].FollowUp.Owner != "Work owner" || next != "" {
		t.Fatalf("list=%+v next=%q err=%v", listed, next, err)
	}
	// A rebind replaces credentials, not the underlying provider mailbox.
	svc.Recovery.Accounts = proposalAccountsFixture{account: accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "provider", BindingID: "new-binding"}}
	if got, err = svc.Get(ctx, "account", "command"); err != nil || got.ThreadID != "thread" {
		t.Fatalf("same mailbox after reconnect: %+v %v", got, err)
	}
	if listed, _, err = svc.List(ctx, "account", "", 10); err != nil || len(listed) != 1 {
		t.Fatalf("list after reconnect: %+v %v", listed, err)
	}
	svc.Recovery.Accounts = proposalAccountsFixture{account: accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "other-provider-account", BindingID: "new-binding"}}
	if _, err = svc.Get(ctx, "account", "command"); err == nil {
		t.Fatal("different provider mailbox accepted")
	}
	svc.Recovery.Accounts = proposalAccountsFixture{account: accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "provider", BindingID: "binding"}}
	store.command.State = "uncertain"
	if _, err = svc.Get(ctx, "account", "command"); err == nil {
		t.Fatal("unverified send accepted")
	}
	store.command.State = "sent"
	proposal.stored.Request.Question = "tampered"
	if _, err = svc.Get(ctx, "account", "command"); err == nil {
		t.Fatal("changed terms accepted")
	}
	proposal.stored.Request.Question = "Send?"
	grants.calls = 0
	grants.denyAt = 2
	if _, err = svc.Get(ctx, "account", "command"); err == nil {
		t.Fatal("revoked access accepted")
	}
}
