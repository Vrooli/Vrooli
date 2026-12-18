package communication

import (
	"context"
	"errors"
	"strings"
	"time"
)

var (
	ErrSendNotAuthorized     = errors.New("send authorization or approval unavailable")
	ErrProviderNotDispatched = errors.New("provider request was not dispatched")
	ErrSendNotDispatched     = errors.New("message was not submitted; retry the same command")
	ErrSendOutcomeUnknown    = errors.New("send outcome unknown; reconcile before retry")
	ErrSendRejected          = errors.New("provider rejected the message")
	ErrSendReceiptUnrecorded = errors.New("provider receipt could not be recorded; reconcile before retry")
)

// SendAuthority must independently authenticate the actor, require an explicit
// account send grant, and verify the current provider binding and sender alias.
// A draft grant, provider OAuth scope or caller-supplied scope is insufficient.
type SendAuthority interface {
	AuthorizeSend(context.Context, ProposalScope, string, Snapshot) error
}
type ApprovalReader interface {
	ReadApproval(context.Context, ProposalScope, string, Snapshot, time.Time) (ApprovalObservation, error)
}
type SendStore interface {
	Prepare(context.Context, ProposalScope, string, string, string, string, Snapshot, ApprovalObservation) error
	ClaimSubmission(context.Context, ProposalScope, string) error
	ReleaseSubmission(context.Context, ProposalScope, string) error
	MarkUncertain(context.Context, ProposalScope, string) error
	RecordSent(context.Context, ProposalScope, string, string, string) error
	RecordRejection(context.Context, ProposalScope, string) error
}

type ProviderReceipt struct {
	MessageID, ThreadID string
	Rejected            bool
}

// Provider must return Rejected only for a definitive provider rejection. It
// may return ErrProviderNotDispatched only when it can prove no request reached
// the provider. Any other error, malformed receipt, or lost response is uncertain.
type SendProvider interface {
	Submit(context.Context, string, string, []byte) (ProviderReceipt, error)
}

type Sender struct {
	Authority   SendAuthority
	Approvals   ApprovalReader
	Commands    SendStore
	Attachments AttachmentSource
	Provider    SendProvider
	Now         func() time.Time
	AfterSent   func(context.Context, ProposalScope)
}

// Send executes a single reviewed command. Scope must originate from verified
// request identity, and the authority implementation must revalidate it. This
// is invoked by ReviewedSender after loading the linked draft and is protected
// by current account authority, Hub approval and an atomic submission claim.
func (s Sender) Send(ctx context.Context, scope ProposalScope, commandID, proposalID, bindingID, messageID string, snapshot Snapshot) (ProviderReceipt, error) {
	if s.Authority == nil || s.Approvals == nil || s.Commands == nil || s.Provider == nil || !scope.valid() || scope.AccountID != snapshot.AccountID || bindingID != snapshot.BindingID {
		return ProviderReceipt{}, ErrSendNotAuthorized
	}
	now := s.Now
	if now == nil {
		now = time.Now
	}
	if err := s.Authority.AuthorizeSend(ctx, scope, bindingID, snapshot); err != nil {
		return ProviderReceipt{}, ErrSendNotAuthorized
	}
	approval, err := s.Approvals.ReadApproval(ctx, scope, proposalID, snapshot, now())
	if err != nil {
		return ProviderReceipt{}, ErrSendNotAuthorized
	}
	raw, err := BuildMIME(ctx, snapshot, messageID, s.Attachments)
	if err != nil {
		return ProviderReceipt{}, err
	}
	if err = s.Commands.Prepare(ctx, scope, commandID, proposalID, bindingID, messageID, snapshot, approval); err != nil {
		return ProviderReceipt{}, err
	}
	// Attachment I/O can take time: recheck both authority and decision at the
	// boundary, after constructing exactly the bytes that will be submitted.
	if err = s.Authority.AuthorizeSend(ctx, scope, bindingID, snapshot); err != nil {
		return ProviderReceipt{}, ErrSendNotAuthorized
	}
	current, err := s.Approvals.ReadApproval(ctx, scope, proposalID, snapshot, now())
	if err != nil || current != approval {
		return ProviderReceipt{}, ErrSendNotAuthorized
	}
	if err = ctx.Err(); err != nil {
		return ProviderReceipt{}, err
	}
	if err = s.Commands.ClaimSubmission(ctx, scope, commandID); err != nil {
		return ProviderReceipt{}, err
	}
	receipt, sendErr := s.Provider.Submit(ctx, bindingID, snapshot.ThreadID, raw)
	// Persist the result even if the caller has disconnected. A failed write
	// leaves the command submitting and therefore still ineligible for retry.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if errors.Is(sendErr, ErrProviderNotDispatched) && receipt == (ProviderReceipt{}) {
		if err = s.Commands.ReleaseSubmission(recordCtx, scope, commandID); err != nil {
			return ProviderReceipt{}, ErrSendOutcomeUnknown
		}
		return ProviderReceipt{}, ErrSendNotDispatched
	}
	if sendErr != nil || (receipt.Rejected && (receipt.MessageID != "" || receipt.ThreadID != "")) || (!receipt.Rejected && (strings.TrimSpace(receipt.MessageID) == "" || strings.TrimSpace(receipt.ThreadID) == "")) {
		_ = s.Commands.MarkUncertain(recordCtx, scope, commandID)
		return ProviderReceipt{}, ErrSendOutcomeUnknown
	}
	if receipt.Rejected {
		if err = s.Commands.RecordRejection(recordCtx, scope, commandID); err != nil {
			return ProviderReceipt{}, ErrSendOutcomeUnknown
		}
		return ProviderReceipt{}, ErrSendRejected
	}
	if err = s.Commands.RecordSent(recordCtx, scope, commandID, receipt.MessageID, receipt.ThreadID); err != nil {
		return receipt, ErrSendReceiptUnrecorded
	}
	if s.AfterSent != nil {
		s.AfterSent(recordCtx, scope)
	}
	return receipt, nil
}
