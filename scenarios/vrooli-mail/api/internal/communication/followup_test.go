package communication

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"google.golang.org/protobuf/types/known/structpb"
	"vrooli-mail/internal/accounts"
)

type followProposalFixture struct{ stored StoredProposal }
type followCountFixture struct{}

func (followCountFixture) Count(_ context.Context, scope ProposalScope, command string) (int64, error) {
	if scope.OwnerSubject != "owner" || scope.AccountID != "account" || command != "command" {
		return 0, errors.New("wrong scope")
	}
	return 2, nil
}

type followBackgroundFixture struct {
	calls, denyAt int
	binding       string
}

type followWaitFixture struct{ calls, denyAt int }

func (f *followWaitFixture) AuthorizeWait(_ context.Context, handle, run string) (accounts.BackgroundScope, error) {
	f.calls++
	if handle != "handle" || run != "run-1" || (f.denyAt > 0 && f.calls >= f.denyAt) {
		return accounts.BackgroundScope{}, errors.New("denied")
	}
	return accounts.BackgroundScope{OwnerSubject: "owner", AccountID: "account", BindingID: "binding"}, nil
}

func (f *followBackgroundFixture) Authorize(_ context.Context, grant, operation string) (accounts.BackgroundScope, error) {
	f.calls++
	if grant != "grant" || operation != accounts.BackgroundNoticeOperation || (f.denyAt > 0 && f.calls >= f.denyAt) {
		return accounts.BackgroundScope{}, errors.New("denied")
	}
	return accounts.BackgroundScope{OwnerSubject: "owner", AccountID: "account", BindingID: f.binding}, nil
}

type followListFixture struct {
	*reconcileStoreFixture
	next string
}

func (f *followListFixture) ListSentIDs(_ context.Context, scope ProposalScope, _ string, _ int) ([]string, string, error) {
	if scope.OwnerSubject != "owner" || scope.AccountID != "account" {
		return nil, "", ErrSendConflict
	}
	return []string{"command"}, f.next, nil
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
	review := DecisionContext{Question: "Send?", Why: "Context", FollowUpOwner: "Work owner", FollowUpAgentRunID: "run-1", OnReply: "Review reply", OnSilence: "Wait", NotifyAccountOwner: true, Verification: RecipientCheck{Status: "unverified", Details: "Not checked"}}
	request, err := BuildDecisionAsk("proposal", snapshot, review, time.Now().Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	store := &reconcileStoreFixture{command: SendCommand{ProposalID: "proposal", AskID: "ask", State: "sent", BindingID: "binding", MessageID: "<original@example.test>", ProviderMessageID: "message", ProviderThreadID: "thread", Snapshot: snapshot}}
	grants := &reconcileGrantFixture{}
	proposal := &followProposalFixture{stored: StoredProposal{Request: request, AskID: "ask", Status: "ready"}}
	svc := FollowUpReader{Recovery: SendReconciler{Commands: store, Grants: grants, Accounts: proposalAccountsFixture{account: accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "provider", BindingID: "binding"}}}, Proposals: proposal, Candidates: followCountFixture{}}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: time.Now().Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	if _, err = svc.Get(context.Background(), "account", "command"); err == nil {
		t.Fatal("anonymous read accepted")
	}
	got, err := svc.Get(ctx, "account", "command")
	if err != nil || got.Owner != "Work owner" || got.AgentRunID != "run-1" || got.OnReply != "Review reply" || got.ThreadID != "thread" || !got.NotifyAccountOwner {
		t.Fatalf("follow-up %+v %v", got, err)
	}
	followData := proposal.stored.Request.TemplateData.Fields["followUp"].GetStructValue()
	followData.Fields["agentRunId"] = structpb.NewStringValue("run-2")
	if _, err = svc.Get(ctx, "account", "command"); err == nil {
		t.Fatal("changed agent target accepted")
	}
	followData.Fields["agentRunId"] = structpb.NewStringValue("run-1")
	background := &followBackgroundFixture{binding: "binding"}
	got, err = svc.GetForBackground(context.Background(), "account", "command", "grant", background)
	if err != nil || !got.NotifyAccountOwner {
		t.Fatalf("background terms %+v %v", got, err)
	}
	background.calls, background.denyAt = 0, 2
	if _, err = svc.GetForBackground(context.Background(), "account", "command", "grant", background); err == nil {
		t.Fatal("background revocation accepted")
	}
	background.calls, background.denyAt, background.binding = 0, 0, "other-binding"
	if _, err = svc.GetForBackground(context.Background(), "account", "command", "grant", background); err == nil {
		t.Fatal("wrong background binding accepted")
	}
	wait := &followWaitFixture{}
	if _, err = svc.GetForReplyWait(context.Background(), "account", "command", "handle", "run-1", wait); err != nil {
		t.Fatalf("wait terms: %v", err)
	}
	wait.calls, wait.denyAt = 0, 2
	if _, err = svc.GetForReplyWait(context.Background(), "account", "command", "handle", "run-1", wait); err == nil {
		t.Fatal("wait grant revocation accepted")
	}
	wait.calls, wait.denyAt = 0, 0
	if _, err = svc.GetForReplyWait(context.Background(), "account", "command", "handle", "other", wait); err == nil {
		t.Fatal("wrong wait run accepted")
	}
	svc.Recovery.Commands = &followListFixture{reconcileStoreFixture: store}
	listed, next, err := svc.List(ctx, "account", "", 10)
	if err != nil || len(listed) != 1 || listed[0].CommandID != "command" || listed[0].FollowUp.Owner != "Work owner" || listed[0].PossibleReplyCount != 2 || !listed[0].ReplyEvidenceAvailable || next != "" {
		t.Fatalf("list=%+v next=%q err=%v", listed, next, err)
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run-1", Owner: "owner", Source: identity.SourceAgentProvenance, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: time.Now().Add(time.Hour)}
	agentCtx := identity.WithPrincipal(context.Background(), agent)
	assigned, _, err := svc.ListAssigned(agentCtx, "account", "", 10)
	if err != nil || len(assigned) != 1 || assigned[0].CommandID != "command" {
		t.Fatalf("assigned %+v %v", assigned, err)
	}
	other := agent
	other.Subject = "run-2"
	svc.Recovery.Commands = &followListFixture{reconcileStoreFixture: store, next: "next"}
	assigned, next, err = svc.ListAssigned(identity.WithPrincipal(context.Background(), other), "account", "", 10)
	if err != nil || len(assigned) != 0 || next != "next" {
		t.Fatalf("filtered page %+v next=%q err=%v", assigned, next, err)
	}
	if _, _, err = svc.ListAssigned(ctx, "account", "", 10); err == nil {
		t.Fatal("human accepted as assigned agent")
	}
	unverified := agent
	unverified.Verified = false
	if _, _, err = svc.ListAssigned(identity.WithPrincipal(context.Background(), unverified), "account", "", 10); err == nil {
		t.Fatal("unverified agent accepted")
	}
	wrongOwner := agent
	wrongOwner.Owner = "other"
	if _, _, err = svc.ListAssigned(identity.WithPrincipal(context.Background(), wrongOwner), "account", "", 10); err == nil {
		t.Fatal("other owner's agent accepted")
	}
	grants.denyAt = grants.calls + 1
	if _, _, err = svc.ListAssigned(agentCtx, "account", "", 10); err == nil {
		t.Fatal("ungranted agent read accepted")
	}
	grants.denyAt = 0
	svc.Recovery.Commands = &followListFixture{reconcileStoreFixture: store}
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
