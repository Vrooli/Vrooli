package communication

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/provenance"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"google.golang.org/protobuf/proto"
)

// ProposalLedger must durably reserve exact request bytes before any Hub write.
// Repeating Reserve with the same ID and terms is idempotent; different terms
// must be rejected. Record must persist the returned ask ID before approval can
// be considered. No implementation may infer approval from a Hub response here.
type ProposalLedger interface {
	Reserve(context.Context, ProposalScope, string, *conversations.AskRequest) error
	Record(context.Context, ProposalScope, string, string, bool) error
}

// ProposalScope must come from verified owner and account authorization.
type ProposalScope struct{ OwnerSubject, AccountID string }

func (s ProposalScope) valid() bool {
	return strings.TrimSpace(s.OwnerSubject) != "" && strings.TrimSpace(s.AccountID) != ""
}

type HubDecisions interface {
	CheckAsk(context.Context, *connect.Request[conversations.CheckAskRequest]) (*connect.Response[conversations.CheckAskResponse], error)
	Ask(context.Context, *connect.Request[conversations.AskRequest]) (*connect.Response[conversations.AskResponse], error)
}

type HubSubmitter struct {
	Hub           HubDecisions
	Blobs         HubBlobs
	Reader        HubAskReader
	Ledger        ProposalLedger
	Proposals     ProposalReader
	Authorization func(context.Context) (string, error)
}

var (
	ErrDecisionPreflight         = errors.New("email decision preflight failed")
	ErrDecisionOutcomeUnknown    = errors.New("email decision outcome unknown; reconcile the reserved request")
	ErrDecisionReceiptUnrecorded = errors.New("email decision receipt could not be recorded")
	ErrDecisionNeedsReview       = errors.New("email decision was created with incomplete evidence")
)

type DecisionReceipt struct {
	AskID  string
	Usable bool
}

// Submit creates a Hub decision, never a provider message. If the write's
// response is lost, the ledger and request idempotency key must be reconciled;
// an unknown outcome is not permission to create another distinct ask.
func (s HubSubmitter) Submit(ctx context.Context, scope ProposalScope, proposalID string, snapshot Snapshot, input *conversations.AskRequest) (DecisionReceipt, error) {
	if !scope.valid() || scope.AccountID != snapshot.AccountID || s.Hub == nil || s.Ledger == nil || s.Authorization == nil || input == nil || proposalID == "" || input.IdempotencyKey == "" || input.TemplateName != "email-decision" {
		return DecisionReceipt{}, ErrInvalidDecision
	}
	request := proto.Clone(input).(*conversations.AskRequest)
	expected, err := decisionIdempotencyKey(proposalID, request)
	if err != nil || request.IdempotencyKey != expected || !snapshotMatchesDecision(snapshot, request.TemplateData) {
		return DecisionReceipt{}, ErrInvalidDecision
	}
	ctx = provenance.WithoutCallerIdentity(ctx)
	if err := s.Ledger.Reserve(ctx, scope, proposalID, proto.Clone(request).(*conversations.AskRequest)); err != nil {
		return DecisionReceipt{}, err
	}
	authorization, err := s.Authorization(ctx)
	if err != nil || authorization == "" {
		return DecisionReceipt{}, ErrDecisionPreflight
	}
	check := connect.NewRequest(&conversations.CheckAskRequest{Ask: request})
	check.Header().Set("Authorization", authorization)
	checked, err := s.Hub.CheckAsk(ctx, check)
	if err != nil || checked == nil || checked.Msg == nil || hasIncompleteEvidence(checked.Msg.Warnings) {
		return DecisionReceipt{}, ErrDecisionPreflight
	}
	ask := connect.NewRequest(request)
	ask.Header().Set("Authorization", authorization)
	created, err := s.Hub.Ask(ctx, ask)
	if err != nil || created == nil || created.Msg == nil || created.Msg.AskId == "" {
		return DecisionReceipt{}, ErrDecisionOutcomeUnknown
	}
	receipt := DecisionReceipt{AskID: created.Msg.AskId, Usable: !hasIncompleteEvidence(created.Msg.Warnings)}
	if err := s.Ledger.Record(ctx, scope, proposalID, receipt.AskID, receipt.Usable); err != nil {
		return receipt, ErrDecisionReceiptUnrecorded
	}
	if !receipt.Usable {
		return receipt, ErrDecisionNeedsReview
	}
	return receipt, nil
}

func hasIncompleteEvidence(warnings []*conversations.PacketWarning) bool {
	for _, warning := range warnings {
		if warning == nil {
			return true
		}
		if warning.Severity == "blocking" || warning.Severity == "dropped" || warning.Code == "email_attachment_mismatch" {
			return true
		}
	}
	return false
}
