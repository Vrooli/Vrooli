package communication

import (
	"context"
	"errors"
	"reflect"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/provenance"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

type ProposalReader interface {
	Get(context.Context, ProposalScope, string) (StoredProposal, error)
}
type HubAskReader interface {
	GetAsk(context.Context, *connect.Request[conversations.GetAskRequest]) (*connect.Response[conversations.GetAskResponse], error)
}

var ErrApprovalUnavailable = errors.New("email approval unavailable or no longer valid")

// ApprovalObservation is a read-only eligibility observation, not a send
// receipt or reusable grant. Recheck authority and this observation at use.
type ApprovalObservation struct {
	AskID, Digest, AnsweredBy string
	AnsweredAt                time.Time
}

// ReadApproval requires a trusted expected owner supplied by the authorization
// layer. ReviewedSender enforces proposal ownership and current account grants
// before using this observation.
func (s HubSubmitter) ReadApproval(ctx context.Context, scope ProposalScope, proposalID string, snapshot Snapshot, now time.Time) (ApprovalObservation, error) {
	if !scope.valid() || scope.AccountID != snapshot.AccountID || s.Reader == nil || s.Proposals == nil || s.Authorization == nil || now.IsZero() {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	stored, err := s.Proposals.Get(ctx, scope, proposalID)
	if err != nil || stored.Status != "ready" || stored.AskID == "" || stored.Request == nil {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	key, err := decisionIdempotencyKey(proposalID, stored.Request)
	if err != nil || key != stored.Request.IdempotencyKey || !snapshotMatchesDecision(snapshot, stored.Request.TemplateData) {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	ctx = provenance.WithoutCallerIdentity(ctx)
	auth, err := s.Authorization(ctx)
	if err != nil || auth == "" {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	req := connect.NewRequest(&conversations.GetAskRequest{AskId: stored.AskID})
	req.Header().Set("Authorization", auth)
	resp, err := s.Reader.GetAsk(ctx, req)
	if err != nil || resp == nil || resp.Msg == nil || resp.Msg.Ask == nil {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	return verifyApproval(stored, resp.Msg.Ask, scope.OwnerSubject, snapshot, now)
}

func verifyApproval(stored StoredProposal, ask *conversations.Ask, owner string, snapshot Snapshot, now time.Time) (ApprovalObservation, error) {
	req := stored.Request
	if req == nil || ask == nil || ask.Id != stored.AskID || ask.Source != "vrooli-mail" || ask.RequesterRef != req.IdempotencyKey || ask.Kind != "decision" || ask.TemplateName != "email-decision" || ask.Question != req.Question || ask.RevisionCount != 0 || ask.State != "answered" || ask.Answer != "approve" || ask.AnsweredByIdentityKind != "verified_human" || ask.AnsweredBy != owner || ask.Late || !proto.Equal(ask.TemplateData, req.TemplateData) || len(ask.Options) != len(req.Options) {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	for i, option := range req.Options {
		if !proto.Equal(option, ask.Options[i]) {
			return ApprovalObservation{}, ErrApprovalUnavailable
		}
	}
	switch ask.AnsweredByIdentitySource {
	case "cloudflare_access", "personal_local", "scenario_authenticator_step_up":
	default:
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	deadline, err := time.Parse(time.RFC3339Nano, req.Deadline)
	if err != nil || !now.Before(deadline) {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	askDeadline, err := time.Parse(time.RFC3339Nano, ask.Deadline)
	if err != nil || !askDeadline.Equal(deadline) {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	answered, err := time.Parse(time.RFC3339Nano, ask.AnsweredAt)
	if err != nil || answered.After(now) || !answered.Before(deadline) {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	if !snapshotMatchesDecision(snapshot, req.TemplateData) {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	packet := make([]*conversations.AskAttachment, 0, len(ask.Attachments))
	for _, a := range ask.Attachments {
		if a != nil && a.Role != conversations.AskAttachment_ROLE_EXPLAINER {
			packet = append(packet, a)
		}
	}
	if err := validatePacketFiles(req.TemplateData.AsMap(), packet); err != nil {
		return ApprovalObservation{}, ErrApprovalUnavailable
	}
	digest, _ := snapshot.Digest()
	return ApprovalObservation{AskID: ask.Id, Digest: digest, AnsweredBy: ask.AnsweredBy, AnsweredAt: answered}, nil
}

func snapshotMatchesDecision(snapshot Snapshot, data *structpb.Struct) bool {
	if data == nil {
		return false
	}
	actual := data.AsMap()
	attachments, ok := actual["attachments"].([]any)
	if !ok || len(attachments) != len(snapshot.Attachments) {
		return false
	}
	refs := make([]string, 0, len(attachments))
	for _, value := range attachments {
		item, ok := value.(map[string]any)
		if !ok {
			return false
		}
		ref, ok := item["ref"].(string)
		if !ok {
			return false
		}
		refs = append(refs, ref)
	}
	projected, err := DecisionData(snapshot, DecisionContext{Question: "x", Why: "x", FollowUpOwner: "x", OnReply: "x", OnSilence: "x", Verification: RecipientCheck{Status: "unverified", Details: "x"}, OutgoingRefs: refs})
	if err != nil {
		return false
	}
	normalized, err := structpb.NewStruct(projected)
	if err != nil {
		return false
	}
	expected := normalized.AsMap()
	for _, key := range []string{"accountId", "providerId", "providerAccountId", "bindingId", "sender", "recipients", "subject", "body", "htmlBody", "threadId", "inReplyTo", "references", "attachments", "revision"} {
		if !reflect.DeepEqual(actual[key], expected[key]) {
			return false
		}
	}
	return true
}
