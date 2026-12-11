package communication

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
)

type reconcileStoreFixture struct {
	command  SendCommand
	recorded int
}

func (s *reconcileStoreFixture) Get(_ context.Context, scope ProposalScope, _ string) (SendCommand, error) {
	if scope.OwnerSubject != "owner" {
		return SendCommand{}, ErrSendConflict
	}
	return s.command, nil
}
func (s *reconcileStoreFixture) RecordSent(_ context.Context, _ ProposalScope, _ string, message, thread string) error {
	if message != "provider-msg" || thread != "provider-thread" {
		return ErrSendConflict
	}
	s.recorded++
	return nil
}

type reconcileGrantFixture struct{ calls, denyAt int }

func (g *reconcileGrantFixture) CanRead(context.Context, identity.Principal, string) (bool, error) {
	g.calls++
	return g.calls != g.denyAt, nil
}

type sentFinderFixture struct {
	calls int
	err   error
}

func (f *sentFinderFixture) FindSent(_ context.Context, binding, id string, _ Snapshot) (ProviderReceipt, error) {
	f.calls++
	if binding != "binding" || id != "<unique@example.test>" {
		return ProviderReceipt{}, ErrSendReconciliation
	}
	return ProviderReceipt{MessageID: "provider-msg", ThreadID: "provider-thread"}, f.err
}
func TestReconcileUncertainSendRechecksAuthorityAndNeverRetries(t *testing.T) {
	snapshot := exampleSnapshot()
	snapshot.AccountID = "account"
	snapshot.ProviderID = "gmail"
	snapshot.ProviderAccountID = "provider"
	snapshot.BindingID = "binding"
	store := &reconcileStoreFixture{command: SendCommand{State: "uncertain", BindingID: "binding", MessageID: "<unique@example.test>", Snapshot: snapshot}}
	grants := &reconcileGrantFixture{}
	finder := &sentFinderFixture{}
	svc := SendReconciler{Commands: store, Finder: finder, Grants: grants, Accounts: proposalAccountsFixture{account: accounts.Account{ID: "account", Provider: "gmail", ProviderAccountID: "provider", BindingID: "binding"}}}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: time.Now().Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	if _, err := svc.Reconcile(context.Background(), "account", "command"); !errors.Is(err, ErrSendReconciliation) || finder.calls != 0 {
		t.Fatal("anonymous reconciliation accepted")
	}
	store.command.State = "submitting"
	if _, err := svc.Reconcile(ctx, "account", "command"); err == nil || finder.calls != 0 {
		t.Fatal("live submission reconciled")
	}
	store.command.State = "uncertain"
	grants.calls = 0
	grants.denyAt = 2
	if _, err := svc.Reconcile(ctx, "account", "command"); err == nil || store.recorded != 0 {
		t.Fatal("revoked access accepted")
	}
	grants.calls = 0
	grants.denyAt = 0
	finder.err = errors.New("not found")
	if _, err := svc.Reconcile(ctx, "account", "command"); err == nil || store.recorded != 0 {
		t.Fatal("missing evidence accepted")
	}
	finder.err = nil
	grants.calls = 0
	receipt, err := svc.Reconcile(ctx, "account", "command")
	if err != nil || receipt.MessageID != "provider-msg" || store.recorded != 1 {
		t.Fatalf("receipt %+v err=%v records=%d", receipt, err, store.recorded)
	}
	store.command.State = "sent"
	store.command.ProviderMessageID, store.command.ProviderThreadID = "provider-msg", "provider-thread"
	calls := finder.calls
	receipt, err = svc.Reconcile(ctx, "account", "command")
	if err != nil || receipt.MessageID != "provider-msg" || finder.calls != calls || store.recorded != 1 {
		t.Fatalf("receipt retry %+v %v", receipt, err)
	}
	store.command.ProviderThreadID = " \t"
	if receipt, err = svc.Reconcile(ctx, "account", "command"); !errors.Is(err, ErrSendReconciliation) || receipt != (ProviderReceipt{}) || finder.calls != calls {
		t.Fatalf("malformed sent receipt was accepted: %+v %v", receipt, err)
	}
	store.command.ProviderThreadID = "provider-thread"
	agent := p
	agent.Kind, agent.Subject, agent.Owner, agent.Source = identity.ActorAgent, "run-1", "owner", identity.SourceAgentProvenance
	if receipt, err = svc.Reconcile(identity.WithPrincipal(context.Background(), agent), "account", "command"); err != nil || receipt.MessageID != "provider-msg" {
		t.Fatalf("agent with account read grant: %+v %v", receipt, err)
	}
}

func TestReconcilePersistsOnlyVerifiedReceiptInIsolatedLedger(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	snapshot := exampleSnapshot()
	snapshot.Attachments = nil
	scope := ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}
	review := DecisionContext{Question: "Send?", Why: "Synthetic", FollowUpOwner: "Owner", OnReply: "Review", OnSilence: "Wait", Verification: RecipientCheck{Status: "unverified", Details: "Not checked"}}
	request, err := BuildDecisionAsk("proposal", snapshot, review, time.Now().Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	proposals := NewSQLProposalLedger(db)
	if err = proposals.Reserve(ctx, scope, "proposal", request); err != nil {
		t.Fatal(err)
	}
	if err = proposals.Record(ctx, scope, "proposal", "ask", true); err != nil {
		t.Fatal(err)
	}
	digest, err := snapshot.Digest()
	if err != nil {
		t.Fatal(err)
	}
	ledger := NewSQLSendLedger(db)
	if err = ledger.Prepare(ctx, scope, "command", "proposal", snapshot.BindingID, "<unique@example.test>", snapshot, ApprovalObservation{AskID: "ask", Digest: digest, AnsweredBy: "owner", AnsweredAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err = ledger.ClaimSubmission(ctx, scope, "command"); err != nil {
		t.Fatal(err)
	}
	if err = ledger.MarkUncertain(ctx, scope, "command"); err != nil {
		t.Fatal(err)
	}
	finder := &sentFinderFixture{err: errors.New("no unique match")}
	grant := &reconcileGrantFixture{}
	svc := SendReconciler{Commands: ledger, Finder: finder, Grants: grant, Accounts: proposalAccountsFixture{account: accounts.Account{ID: snapshot.AccountID, Provider: snapshot.ProviderID, ProviderAccountID: snapshot.ProviderAccountID, BindingID: snapshot.BindingID}}}
	owner := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: time.Now().Add(time.Hour)}
	authorized := identity.WithPrincipal(ctx, owner)
	if _, err = svc.Reconcile(authorized, snapshot.AccountID, "command"); err == nil {
		t.Fatal("inconclusive search accepted")
	}
	command, err := ledger.Get(ctx, scope, "command")
	if err != nil || command.State != "uncertain" {
		t.Fatalf("unexpected state %+v %v", command, err)
	}
	finder.err = nil
	if _, err = svc.Reconcile(authorized, snapshot.AccountID, "command"); err != nil {
		t.Fatal(err)
	}
	command, err = ledger.Get(ctx, scope, "command")
	if err != nil || command.State != "sent" || command.ProviderMessageID != "provider-msg" {
		t.Fatalf("receipt %+v %v", command, err)
	}
	if err = ledger.ClaimSubmission(ctx, scope, "command"); !errors.Is(err, ErrSendConflict) {
		t.Fatalf("recovery made command retryable: %v", err)
	}
}
