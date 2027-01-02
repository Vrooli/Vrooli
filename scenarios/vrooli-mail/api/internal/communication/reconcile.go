package communication

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/provenance"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"google.golang.org/protobuf/proto"
)

type HubAskLister interface {
	ListAsks(context.Context, *connect.Request[conversations.ListAsksRequest]) (*connect.Response[conversations.ListAsksResponse], error)
}

var ErrReconciliationUnknown = errors.New("review outcome remains unknown")

// Reconcile reads Hub using the stored request's immutable idempotency key.
// It never creates or retries an ask. A recovered receipt is marked
// needs_review because warnings from the original create response were lost.
func (s HubSubmitter) Reconcile(ctx context.Context, scope ProposalScope, proposalID string) (DecisionReceipt, error) {
	if !scope.valid() || proposalID == "" || s.Proposals == nil || s.Ledger == nil || s.Reader == nil || s.Authorization == nil {
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	stored, err := s.Proposals.Get(ctx, scope, proposalID)
	if err != nil || stored.Request == nil {
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	key, err := decisionIdempotencyKey(proposalID, stored.Request)
	if err != nil || key != stored.Request.IdempotencyKey {
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	if stored.AskID != "" {
		if stored.Status == "ready" {
			return DecisionReceipt{AskID: stored.AskID, Usable: true}, nil
		}
		if stored.Status == "needs_review" {
			return DecisionReceipt{AskID: stored.AskID, Usable: false}, nil
		}
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	if stored.Status != "reserved" {
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	lister, ok := s.Reader.(HubAskLister)
	if !ok {
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	ctx = provenance.WithoutCallerIdentity(ctx)
	auth, err := s.Authorization(ctx)
	if err != nil || auth == "" {
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	cursor, found := "", ""
	seen := map[string]bool{}
	for pages := 0; pages < 10; pages++ {
		req := connect.NewRequest(&conversations.ListAsksRequest{Query: key, Limit: 200, Cursor: cursor})
		req.Header().Set("Authorization", auth)
		resp, e := lister.ListAsks(ctx, req)
		if e != nil || resp == nil || resp.Msg == nil {
			return DecisionReceipt{}, ErrReconciliationUnknown
		}
		for _, ask := range resp.Msg.Asks {
			if ask != nil && ask.Source == "vrooli-mail" && ask.RequesterRef == key {
				if found != "" && found != ask.Id {
					return DecisionReceipt{}, ErrReconciliationUnknown
				}
				found = ask.Id
			}
		}
		next := resp.Msg.NextCursor
		if next == "" {
			cursor = ""
			break
		}
		if next == cursor || seen[next] {
			return DecisionReceipt{}, ErrReconciliationUnknown
		}
		seen[next] = true
		cursor = next
	}
	if cursor != "" || found == "" {
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	get := connect.NewRequest(&conversations.GetAskRequest{AskId: found})
	get.Header().Set("Authorization", auth)
	result, err := s.Reader.GetAsk(ctx, get)
	if err != nil || result == nil || result.Msg == nil || !sameStoredReview(stored.Request, result.Msg.Ask, found) {
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	if err = s.Ledger.Record(ctx, scope, proposalID, found, false); err != nil {
		return DecisionReceipt{}, ErrDecisionReceiptUnrecorded
	}
	return DecisionReceipt{AskID: found, Usable: false}, nil
}
func sameStoredReview(req *conversations.AskRequest, ask *conversations.Ask, id string) bool {
	if req == nil || req.TemplateData == nil || ask == nil || id == "" || ask.Id != id || ask.Source != "vrooli-mail" || ask.RequesterRef != req.IdempotencyKey || ask.Kind != "decision" || ask.TemplateName != "email-decision" || ask.Question != req.Question || ask.RevisionCount != 0 || !proto.Equal(ask.TemplateData, req.TemplateData) || len(ask.Options) != len(req.Options) {
		return false
	}
	for i, option := range req.Options {
		if !proto.Equal(option, ask.Options[i]) {
			return false
		}
	}
	expected, err := time.Parse(time.RFC3339Nano, req.Deadline)
	if err != nil {
		return false
	}
	actual, err := time.Parse(time.RFC3339Nano, ask.Deadline)
	if err != nil || !expected.Equal(actual) {
		return false
	}
	packet := make([]*conversations.AskAttachment, 0, len(ask.Attachments))
	for _, a := range ask.Attachments {
		if a != nil && a.Role != conversations.AskAttachment_ROLE_EXPLAINER {
			packet = append(packet, a)
		}
	}
	return validatePacketFiles(req.TemplateData.AsMap(), packet) == nil
}
