package communication

import (
	"context"
	"errors"
	"fmt"
	"time"

	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/drafts"
)

var ErrDraftChanged = errors.New("draft or account changed before review request")
var ErrDecisionFilesUnavailable = errors.New("review files require an authorized packet resolver")

type DraftReader interface {
	Get(context.Context, string, string) (drafts.Draft, error)
}
type ProposalAccounts interface {
	Get(context.Context, string) (accounts.Account, error)
}
type DecisionReconciler interface {
	Reconcile(context.Context, ProposalScope, string) (DecisionReceipt, error)
}
type DecisionSubmitter interface {
	Submit(context.Context, ProposalScope, string, Snapshot, *conversations.AskRequest) (DecisionReceipt, error)
}

// PacketResolver must authorize every source for the caller, seal immutable
// bytes in Hub, and return packet metadata with matching hashes. Nil supports
// only proposals without review or outgoing files.
type PacketResolver interface {
	ResolveDecisionPacket(context.Context, ProposalScope, Snapshot, DecisionContext) (SealedPacket, error)
}
type ProposalService struct {
	Drafts      DraftReader
	Accounts    ProposalAccounts
	Grants      DraftGrants
	Submitter   DecisionSubmitter
	Packets     PacketResolver
	Attachments DraftAttachmentReader
	Links       ProposalDraftLinks
	Now         func() time.Time
}

// RequestReview derives the decision from an existing saved revision and
// rechecks authority, draft and account identity immediately before Hub
// submission. It neither approves nor sends the email.
func (s ProposalService) RequestReview(ctx context.Context, accountID, draftID string, revision int64, proposalID string, review DecisionContext, deadline time.Time) (DecisionReceipt, error) {
	if s.Drafts == nil || s.Accounts == nil || s.Grants == nil || s.Submitter == nil || s.Links == nil || s.Now == nil || revision < 1 || proposalID == "" || draftID == "" || !deadline.After(s.Now()) || deadline.After(s.Now().Add(30*24*time.Hour)) {
		return DecisionReceipt{}, ErrInvalidDecision
	}
	scope, err := AuthorizeProposal(ctx, accountID, s.Grants)
	if err != nil {
		return DecisionReceipt{}, err
	}
	draft, err := s.Drafts.Get(ctx, accountID, draftID)
	if err != nil || draft.ID != draftID || draft.Scope.OwnerSubject != scope.OwnerSubject || draft.Scope.AccountID != accountID || draft.Revision != revision || draft.Discarded {
		return DecisionReceipt{}, ErrDraftChanged
	}
	account, err := s.Accounts.Get(ctx, accountID)
	if err != nil || account.ID != accountID {
		return DecisionReceipt{}, ErrDraftChanged
	}
	// Pin all Hub operations for this proposal to one discovered endpoint.
	if binder, ok := s.Submitter.(interface {
		BeginDecisionSession(context.Context) (context.Context, error)
	}); ok {
		ctx, err = binder.BeginDecisionSession(ctx)
		if err != nil {
			return DecisionReceipt{}, ErrDecisionPreflight
		}
	}
	snapshot, err := snapshotFromDraft(ctx, account, draft, s.Attachments)
	if err != nil {
		return DecisionReceipt{}, err
	}
	review.OutgoingSourceRefs = append([]string(nil), draft.Content.AttachmentRefs...)
	review.OutgoingRefs = make([]string, len(review.OutgoingSourceRefs))
	for i := range review.OutgoingRefs {
		review.OutgoingRefs[i] = fmt.Sprintf("outgoing-%d", i+1)
	}
	var packet []*conversations.AskAttachment
	var sealed SealedPacket
	if len(review.ReviewFiles) > 0 || len(review.OutgoingRefs) > 0 {
		if s.Packets == nil {
			return DecisionReceipt{}, ErrDecisionFilesUnavailable
		}
		sealed, err = s.Packets.ResolveDecisionPacket(ctx, scope, snapshot, review)
		if err != nil {
			return DecisionReceipt{}, err
		}
		if sealed.Recheck == nil {
			return DecisionReceipt{}, ErrDecisionFilesUnavailable
		}
		packet = sealed.Attachments
	}
	ask, err := BuildDecisionAsk(proposalID, snapshot, review, deadline, packet)
	if err != nil {
		return DecisionReceipt{}, err
	}
	currentScope, err := AuthorizeProposal(ctx, accountID, s.Grants)
	if err != nil || currentScope != scope {
		return DecisionReceipt{}, ErrDraftChanged
	}
	currentDraft, err := s.Drafts.Get(ctx, accountID, draftID)
	if err != nil || currentDraft.ID != draft.ID || currentDraft.Scope != draft.Scope || currentDraft.Revision != draft.Revision || currentDraft.Discarded {
		return DecisionReceipt{}, ErrDraftChanged
	}
	currentAccount, err := s.Accounts.Get(ctx, accountID)
	if err != nil || currentAccount != account {
		return DecisionReceipt{}, ErrDraftChanged
	}
	if sealed.Recheck != nil {
		if err = sealed.Recheck(ctx); err != nil {
			return DecisionReceipt{}, ErrDecisionFilesUnavailable
		}
	}
	digest, err := snapshot.Digest()
	if err != nil {
		return DecisionReceipt{}, err
	}
	if err = s.Links.Link(ctx, scope, proposalID, DraftLink{DraftID: draft.ID, Revision: draft.Revision, Digest: digest}); err != nil {
		return DecisionReceipt{}, err
	}
	return s.Submitter.Submit(ctx, scope, proposalID, snapshot, ask)
}

// ReconcileReview is a read-only recovery lookup; it never creates a decision
// and may return an unusable receipt requiring human review.
func (s ProposalService) ReconcileReview(ctx context.Context, accountID, proposalID string) (DecisionReceipt, error) {
	if s.Grants == nil || s.Submitter == nil || proposalID == "" {
		return DecisionReceipt{}, ErrDeniedProposal
	}
	scope, err := AuthorizeProposal(ctx, accountID, s.Grants)
	if err != nil {
		return DecisionReceipt{}, err
	}
	reconciler, ok := s.Submitter.(DecisionReconciler)
	if !ok {
		return DecisionReceipt{}, ErrReconciliationUnknown
	}
	receipt, err := reconciler.Reconcile(ctx, scope, proposalID)
	if err != nil {
		return DecisionReceipt{}, err
	}
	current, e := AuthorizeProposal(ctx, accountID, s.Grants)
	if e != nil || current != scope {
		return DecisionReceipt{}, ErrDeniedProposal
	}
	return receipt, nil
}
