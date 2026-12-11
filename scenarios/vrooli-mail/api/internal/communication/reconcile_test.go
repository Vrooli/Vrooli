package communication

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	_ "modernc.org/sqlite"
)

type reconciliationHub struct {
	ask         *conversations.Ask
	lists, gets int
}

func (h *reconciliationHub) ListAsks(_ context.Context, req *connect.Request[conversations.ListAsksRequest]) (*connect.Response[conversations.ListAsksResponse], error) {
	h.lists++
	if req.Msg.Query != h.ask.RequesterRef {
		return nil, errors.New("wrong key")
	}
	return connect.NewResponse(&conversations.ListAsksResponse{Asks: []*conversations.Ask{h.ask}}), nil
}
func (h *reconciliationHub) GetAsk(_ context.Context, req *connect.Request[conversations.GetAskRequest]) (*connect.Response[conversations.GetAskResponse], error) {
	h.gets++
	if req.Msg.AskId != h.ask.Id {
		return nil, errors.New("wrong id")
	}
	return connect.NewResponse(&conversations.GetAskResponse{Ask: h.ask}), nil
}
func TestReconcileFindsExactExistingAskWithoutCreatingOne(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	snapshot := exampleSnapshot()
	snapshot.Attachments = nil
	review := DecisionContext{Question: "Send?", Why: "Relevant", FollowUpOwner: "Owner", OnReply: "Review", OnSilence: "Wait", Verification: RecipientCheck{Status: "unverified", Details: "Not verified"}}
	req, err := BuildDecisionAsk("proposal", snapshot, review, time.Now().Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	scope := ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}
	ledger := NewSQLProposalLedger(db)
	if err = ledger.Reserve(context.Background(), scope, "proposal", req); err != nil {
		t.Fatal(err)
	}
	hub := &reconciliationHub{ask: &conversations.Ask{Id: "ask", Source: "vrooli-mail", RequesterRef: req.IdempotencyKey, Kind: "decision", TemplateName: "email-decision", Question: req.Question, Options: req.Options, Deadline: req.Deadline, TemplateData: req.TemplateData}}
	submitter := HubSubmitter{Reader: hub, Proposals: ledger, Ledger: ledger, Authorization: func(context.Context) (string, error) { return "Bearer fixture", nil }}
	receipt, err := submitter.Reconcile(context.Background(), scope, "proposal")
	if err != nil || receipt.AskID != "ask" || receipt.Usable || hub.lists != 1 || hub.gets != 1 {
		t.Fatalf("receipt %+v err=%v hub=%+v", receipt, err, hub)
	}
	saved, err := ledger.Get(context.Background(), scope, "proposal")
	if err != nil || saved.Status != "needs_review" {
		t.Fatalf("saved %+v %v", saved, err)
	}
	_, err = submitter.Reconcile(context.Background(), ProposalScope{OwnerSubject: "other", AccountID: scope.AccountID}, "proposal")
	if !errors.Is(err, ErrReconciliationUnknown) {
		t.Fatalf("other owner %v", err)
	}
}
func TestReconcileRejectsChangedTerms(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	snapshot := exampleSnapshot()
	snapshot.Attachments = nil
	review := DecisionContext{Question: "Send?", Why: "Relevant", FollowUpOwner: "Owner", OnReply: "Review", OnSilence: "Wait", Verification: RecipientCheck{Status: "unverified", Details: "Not verified"}}
	req, err := BuildDecisionAsk("proposal", snapshot, review, time.Now().Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	scope := ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}
	ledger := NewSQLProposalLedger(db)
	if err = ledger.Reserve(context.Background(), scope, "proposal", req); err != nil {
		t.Fatal(err)
	}
	hub := &reconciliationHub{ask: &conversations.Ask{Id: "ask", Source: "vrooli-mail", RequesterRef: req.IdempotencyKey, Kind: "decision", TemplateName: "email-decision", Question: "different", Options: req.Options, Deadline: req.Deadline, TemplateData: req.TemplateData}}
	submitter := HubSubmitter{Reader: hub, Proposals: ledger, Ledger: ledger, Authorization: func(context.Context) (string, error) { return "Bearer fixture", nil }}
	if _, err = submitter.Reconcile(context.Background(), scope, "proposal"); !errors.Is(err, ErrReconciliationUnknown) {
		t.Fatalf("changed terms %v", err)
	}
	saved, err := ledger.Get(context.Background(), scope, "proposal")
	if err != nil || saved.Status != "reserved" {
		t.Fatalf("unexpected ledger %+v %v", saved, err)
	}
}
