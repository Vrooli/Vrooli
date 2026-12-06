package communication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/mail"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/drafts"
)

type ReviewedClaimStore interface {
	SendStore
	ClaimReviewedSubmission(context.Context, ProposalScope, string, string, DraftLink, string) error
}
type reviewedClaimStore struct {
	ReviewedClaimStore
	proposalID    string
	link          DraftLink
	senderAddress string
}

func (s reviewedClaimStore) ClaimSubmission(ctx context.Context, scope ProposalScope, id string) error {
	return s.ClaimReviewedSubmission(ctx, scope, id, s.proposalID, s.link, s.senderAddress)
}

type ReviewedSender struct {
	Drafts      drafts.Repository
	Attachments DraftAttachmentReader
	Accounts    AccountLookup
	Grants      SendGrants
	Links       ProposalDraftLinks
	Commands    ReviewedClaimStore
	Approvals   ApprovalReader
	Provider    SendProvider
	Now         func() time.Time
	AfterSent   func(context.Context, ProposalScope)
}

// Send derives both actor scope and the exact reviewed snapshot on the server.
// The command ID is stable across retries; a claimed command cannot be resent.
func (s ReviewedSender) Send(ctx context.Context, accountID, proposalID, commandID string) (ProviderReceipt, error) {
	if s.Drafts == nil || s.Accounts == nil || s.Grants == nil || s.Links == nil || s.Commands == nil || s.Approvals == nil || s.Provider == nil || !validLocalAccountID(accountID) || strings.TrimSpace(proposalID) == "" || len(proposalID) > 256 || strings.TrimSpace(commandID) == "" || len(commandID) > 256 {
		return ProviderReceipt{}, ErrSendNotAuthorized
	}
	p, err := accounts.RequireAccountCapability(ctx, "vrooli-mail:write", "mail.send.approved", accountID)
	if err != nil || !p.IsVerified() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || strings.TrimSpace(p.OwnerSubject()) == "" || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
		return ProviderReceipt{}, ErrSendNotAuthorized
	}
	allowed, err := s.Grants.CanSend(ctx, p, accountID)
	if err != nil || !allowed {
		return ProviderReceipt{}, ErrSendNotAuthorized
	}
	scope := ProposalScope{OwnerSubject: p.OwnerSubject(), AccountID: accountID}
	link, err := s.Links.Get(ctx, scope, proposalID)
	if err != nil {
		return ProviderReceipt{}, ErrSendNotAuthorized
	}
	d, err := s.Drafts.Get(ctx, drafts.Scope{OwnerSubject: scope.OwnerSubject, AccountID: accountID}, link.DraftID)
	if err != nil || d.Revision != link.Revision || d.Discarded {
		return ProviderReceipt{}, ErrDraftChanged
	}
	account, err := s.Accounts.Get(ctx, accountID)
	if err != nil || account.ID != accountID {
		return ProviderReceipt{}, ErrDraftChanged
	}
	snapshot, err := snapshotFromDraft(ctx, account, d, s.Attachments)
	if err != nil {
		return ProviderReceipt{}, err
	}
	digest, err := snapshot.Digest()
	if err != nil || digest != link.Digest {
		return ProviderReceipt{}, ErrDraftChanged
	}
	rawID, _ := json.Marshal([]string{scope.OwnerSubject, accountID, commandID})
	sum := sha256.Sum256(rawID)
	messageID := "<" + hex.EncodeToString(sum[:]) + "@mail.vrooli.invalid>"
	if binder, ok := s.Approvals.(interface {
		BeginDecisionSession(context.Context) (context.Context, error)
	}); ok {
		ctx, err = binder.BeginDecisionSession(ctx)
		if err != nil {
			return ProviderReceipt{}, ErrSendNotAuthorized
		}
	}
	from, err := mail.ParseAddress(snapshot.Sender)
	if err != nil {
		return ProviderReceipt{}, ErrSendNotAuthorized
	}
	sender := Sender{Authority: AccountSendAuthority{Grants: s.Grants, Accounts: s.Accounts}, Approvals: s.Approvals, Commands: reviewedClaimStore{ReviewedClaimStore: s.Commands, proposalID: proposalID, link: link, senderAddress: from.Address}, Attachments: draftMIMESource{reader: s.Attachments, scope: d.Scope, refs: d.Content.AttachmentRefs}, Provider: s.Provider, Now: s.Now, AfterSent: s.AfterSent}
	return sender.Send(ctx, scope, commandID, proposalID, account.BindingID, messageID, snapshot)
}

type draftMIMESource struct {
	reader DraftAttachmentReader
	scope  drafts.Scope
	refs   []string
}

func (s draftMIMESource) OpenAttachment(ctx context.Context, i int, expected Attachment) (io.ReadCloser, error) {
	if s.reader == nil || i < 0 || i >= len(s.refs) {
		return nil, ErrMessageConstruction
	}
	item, content, err := s.reader.Read(ctx, s.scope, s.refs[i])
	if err != nil || !matchesDraftAttachment(item, content, s.refs[i], expected) {
		return nil, ErrMessageConstruction
	}
	return io.NopCloser(bytes.NewReader(content)), nil
}
