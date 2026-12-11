package communication

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"google.golang.org/protobuf/proto"
)

type fakeLedger struct {
	reserved, recorded bool
	usable             bool
	recordErr          error
}

func (l *fakeLedger) Reserve(_ context.Context, _ ProposalScope, _ string, _ *conversations.AskRequest) error {
	l.reserved = true
	return nil
}
func (l *fakeLedger) Record(_ context.Context, _ ProposalScope, _, _ string, usable bool) error {
	l.recorded = true
	l.usable = usable
	return l.recordErr
}

type fakeHub struct {
	checks, asks               int
	checkWarnings, askWarnings []*conversations.PacketWarning
	askErr                     error
}

func (h *fakeHub) CheckAsk(_ context.Context, req *connect.Request[conversations.CheckAskRequest]) (*connect.Response[conversations.CheckAskResponse], error) {
	h.checks++
	if req.Header().Get("Authorization") != "Bearer fixture" {
		return nil, errors.New("no credential")
	}
	return connect.NewResponse(&conversations.CheckAskResponse{Warnings: h.checkWarnings}), nil
}
func (h *fakeHub) Ask(_ context.Context, req *connect.Request[conversations.AskRequest]) (*connect.Response[conversations.AskResponse], error) {
	h.asks++
	if h.askErr != nil {
		return nil, h.askErr
	}
	return connect.NewResponse(&conversations.AskResponse{AskId: "ask-1", Warnings: h.askWarnings}), nil
}

func TestHubSubmitterReservesChecksAndRecords(t *testing.T) {
	check := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	review := DecisionContext{Question: "Send?", Why: "Relevant.", FollowUpOwner: "Team", OnReply: "Review.", OnSilence: "Review later.", Verification: RecipientCheck{Status: "unverified", Details: "Not checked."}, OutgoingRefs: []string{"file"}}
	snapshot := exampleSnapshot()
	packet := []*conversations.AskAttachment{{Name: "file", Kind: conversations.AskAttachment_KIND_FILE, Sha256: snapshot.Attachments[0].SHA256}}
	req, err := BuildDecisionAsk("proposal", snapshot, review, check.Add(time.Hour), packet)
	if err != nil {
		t.Fatal(err)
	}
	auth := func(context.Context) (string, error) { return "Bearer fixture", nil }
	t.Run("success", func(t *testing.T) {
		ledger := &fakeLedger{}
		hub := &fakeHub{}
		receipt, err := (HubSubmitter{Hub: hub, Ledger: ledger, Authorization: auth}).Submit(context.Background(), ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", snapshot, req)
		if err != nil || !ledger.reserved || !ledger.recorded || !ledger.usable || receipt.AskID != "ask-1" || hub.checks != 1 || hub.asks != 1 {
			t.Fatalf("receipt=%+v ledger=%+v hub=%+v err=%v", receipt, ledger, hub, err)
		}
	})
	t.Run("preflight refusal", func(t *testing.T) {
		ledger := &fakeLedger{}
		hub := &fakeHub{checkWarnings: []*conversations.PacketWarning{{Severity: "dropped"}}}
		_, err := (HubSubmitter{Hub: hub, Ledger: ledger, Authorization: auth}).Submit(context.Background(), ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", snapshot, req)
		if !errors.Is(err, ErrDecisionPreflight) || hub.asks != 0 || !ledger.reserved {
			t.Fatalf("err=%v hub=%+v", err, hub)
		}
	})
	t.Run("response lost", func(t *testing.T) {
		ledger := &fakeLedger{}
		hub := &fakeHub{askErr: errors.New("lost")}
		_, err := (HubSubmitter{Hub: hub, Ledger: ledger, Authorization: auth}).Submit(context.Background(), ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", snapshot, req)
		if !errors.Is(err, ErrDecisionOutcomeUnknown) || ledger.recorded {
			t.Fatalf("err=%v ledger=%+v", err, ledger)
		}
	})
	t.Run("incomplete receipt", func(t *testing.T) {
		ledger := &fakeLedger{}
		hub := &fakeHub{askWarnings: []*conversations.PacketWarning{{Code: "email_attachment_mismatch"}}}
		receipt, err := (HubSubmitter{Hub: hub, Ledger: ledger, Authorization: auth}).Submit(context.Background(), ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", snapshot, req)
		if !errors.Is(err, ErrDecisionNeedsReview) || !ledger.recorded || ledger.usable || receipt.AskID == "" {
			t.Fatalf("receipt=%+v ledger=%+v err=%v", receipt, ledger, err)
		}
	})
	t.Run("receipt persistence fails", func(t *testing.T) {
		ledger := &fakeLedger{recordErr: errors.New("disk")}
		receipt, err := (HubSubmitter{Hub: &fakeHub{}, Ledger: ledger, Authorization: auth}).Submit(context.Background(), ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", snapshot, req)
		if !errors.Is(err, ErrDecisionReceiptUnrecorded) || receipt.AskID == "" {
			t.Fatalf("receipt=%+v err=%v", receipt, err)
		}
	})
	t.Run("tampered request", func(t *testing.T) {
		copyReq := proto.Clone(req).(*conversations.AskRequest)
		copyReq.Question = "Changed"
		hub := &fakeHub{}
		_, err := (HubSubmitter{Hub: hub, Ledger: &fakeLedger{}, Authorization: auth}).Submit(context.Background(), ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", snapshot, copyReq)
		if !errors.Is(err, ErrInvalidDecision) || hub.checks != 0 {
			t.Fatalf("err=%v hub=%+v", err, hub)
		}
	})
}
