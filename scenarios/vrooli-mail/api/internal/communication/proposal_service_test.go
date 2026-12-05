package communication

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/drafts"
)

type draftLinkFixture struct{}

func (draftLinkFixture) Link(context.Context, ProposalScope, string, DraftLink) error { return nil }
func (draftLinkFixture) Get(context.Context, ProposalScope, string) (DraftLink, error) {
	return DraftLink{}, nil
}

type proposalDraftFixture struct {
	draft  drafts.Draft
	calls  int
	change bool
}

func (f *proposalDraftFixture) Get(context.Context, string, string) (drafts.Draft, error) {
	f.calls++
	d := f.draft
	if f.change && f.calls > 1 {
		d.Revision++
	}
	return d, nil
}

type proposalAccountsFixture struct{ account accounts.Account }

func (f proposalAccountsFixture) Get(context.Context, string) (accounts.Account, error) {
	return f.account, nil
}

type proposalGrantFixture struct{ allowed bool }

func (f proposalGrantFixture) CanDraft(context.Context, identity.Principal, string) (bool, error) {
	return f.allowed, nil
}

type proposalSubmitFixture struct {
	calls    int
	snapshot Snapshot
	ask      *conversations.AskRequest
}

func (f *proposalSubmitFixture) Submit(_ context.Context, _ ProposalScope, _ string, s Snapshot, a *conversations.AskRequest) (DecisionReceipt, error) {
	f.calls++
	f.snapshot = s
	f.ask = a
	return DecisionReceipt{AskID: "fixture", Usable: true}, nil
}
func TestRequestReviewUsesSavedRevisionAndRechecksBeforeSubmitting(t *testing.T) {
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	d := &proposalDraftFixture{draft: drafts.Draft{ID: "draft", Scope: drafts.Scope{OwnerSubject: "owner", AccountID: "account"}, Revision: 3, Content: drafts.Content{Sender: "sender@example.test", To: []string{"to@example.test"}, Subject: "Exact subject", TextBody: "Exact body"}}}
	a := proposalAccountsFixture{account: accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "provider", BindingID: "binding"}}
	submit := &proposalSubmitFixture{}
	svc := ProposalService{Drafts: d, Accounts: a, Grants: proposalGrantFixture{allowed: true}, Submitter: submit, Links: draftLinkFixture{}, Now: func() time.Time { return now }}
	review := DecisionContext{Question: "Send this?", Why: "Recipient requested information", FollowUpOwner: "Owner", OnReply: "Review reply", OnSilence: "Review later", Verification: RecipientCheck{Status: "unverified", Details: "Address has not been verified"}}
	if _, err := svc.RequestReview(context.Background(), "account", "draft", 3, "proposal", review, now.Add(time.Hour)); !errors.Is(err, ErrDeniedProposal) {
		t.Fatalf("anonymous %v", err)
	}
	d.change = true
	if _, err := svc.RequestReview(ctx, "account", "draft", 3, "proposal", review, now.Add(time.Hour)); !errors.Is(err, ErrDraftChanged) || submit.calls != 0 {
		t.Fatalf("changed draft %v calls=%d", err, submit.calls)
	}
	d.change = false
	d.calls = 0
	receipt, err := svc.RequestReview(ctx, "account", "draft", 3, "proposal", review, now.Add(time.Hour))
	if err != nil || receipt.AskID != "fixture" || submit.calls != 1 || submit.snapshot.TextBody != "Exact body" || submit.snapshot.BindingID != "binding" || submit.ask.TemplateName != "email-decision" {
		t.Fatalf("review %+v %v calls=%d", receipt, err, submit.calls)
	}
	d.draft.Content.AttachmentRefs = []string{"attachment"}
	if _, err = svc.RequestReview(ctx, "account", "draft", 3, "other", review, now.Add(time.Hour)); !errors.Is(err, ErrDecisionFilesUnavailable) || submit.calls != 1 {
		t.Fatalf("unresolved attachment %v calls=%d", err, submit.calls)
	}
}

type proposalRecoveryFixture struct {
	proposalSubmitFixture
	recoveries int
}

func (f *proposalRecoveryFixture) Reconcile(_ context.Context, scope ProposalScope, id string) (DecisionReceipt, error) {
	f.recoveries++
	if scope.OwnerSubject != "owner" || scope.AccountID != "account" || id != "proposal" {
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	return DecisionReceipt{AskID: "recovered", Usable: false}, nil
}
func TestReconcileReviewRequiresCurrentProposalAuthority(t *testing.T) {
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour)}
	fixture := &proposalRecoveryFixture{}
	svc := ProposalService{Grants: proposalGrantFixture{allowed: true}, Submitter: fixture}
	if _, err := svc.ReconcileReview(context.Background(), "account", "proposal"); !errors.Is(err, ErrDeniedProposal) || fixture.recoveries != 0 {
		t.Fatalf("anonymous %v", err)
	}
	result, err := svc.ReconcileReview(identity.WithPrincipal(context.Background(), p), "account", "proposal")
	if err != nil || result.AskID != "recovered" || result.Usable || fixture.recoveries != 1 {
		t.Fatalf("recovery %+v %v", result, err)
	}
	svc.Grants = proposalGrantFixture{}
	if _, err = svc.ReconcileReview(identity.WithPrincipal(context.Background(), p), "account", "proposal"); !errors.Is(err, ErrDeniedProposal) || fixture.recoveries != 1 {
		t.Fatalf("revoked %v", err)
	}
}
