package drafts

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
)

var ErrDenied = errors.New("draft access denied")

type GrantReader interface {
	CanDraft(context.Context, identity.Principal, string) (bool, error)
}

// AttachmentAccess verifies that every reference belongs to the account and is
// currently accessible to the verified caller. Nil means no attachments.
type AttachmentAccess interface {
	CanUseDraftAttachments(context.Context, identity.Principal, string, []string) (bool, error)
}
type Service struct {
	Repository        Repository
	Grants            GrantReader
	Attachments       AttachmentAccess
	AttachmentStorage *AttachmentStore
}

func (s Service) DescribeAttachments(ctx context.Context, accountID string, refs []string) ([]Attachment, error) {
	if accountID == "" || s.AttachmentStorage == nil || s.AttachmentStorage.Repository == nil || len(refs) > 16 {
		return nil, ErrDenied
	}
	scope, principal, err := s.authorize(ctx, accountID)
	if err != nil {
		return nil, ErrDenied
	}
	out := make([]Attachment, 0, len(refs))
	for _, ref := range refs {
		item, _, e := s.AttachmentStorage.Repository.GetAttachment(ctx, scope, ref)
		if e != nil || item.Ref != ref {
			return nil, ErrDenied
		}
		out = append(out, item)
	}
	current, p, err := s.authorize(ctx, accountID)
	if err != nil || current != scope || p.Kind != principal.Kind || p.Source != principal.Source || p.Issuer != principal.Issuer || p.Subject != principal.Subject {
		return nil, ErrDenied
	}
	return out, nil
}

// UploadAttachment requires current account draft authority both before and
// after storage. Bytes are only made usable through the account-scoped ref.
func (s Service) UploadAttachment(ctx context.Context, accountID, filename, mediaType string, data []byte) (Attachment, error) {
	if accountID == "" || s.AttachmentStorage == nil {
		return Attachment{}, ErrDenied
	}
	scope, principal, err := s.authorize(ctx, accountID)
	if err != nil {
		return Attachment{}, ErrDenied
	}
	item, err := s.AttachmentStorage.Put(ctx, scope, filename, mediaType, data)
	if err != nil {
		return Attachment{}, err
	}
	current, p, err := s.authorize(ctx, accountID)
	if err != nil || current != scope || p.Kind != principal.Kind || p.Source != principal.Source || p.Issuer != principal.Issuer || p.Subject != principal.Subject {
		return Attachment{}, ErrDenied
	}
	return item, nil
}

func validAccount(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
func verified(p identity.Principal) bool {
	return p.IsVerified() && p.Source != "" && p.Source != identity.SourceUnknown && p.Source != identity.SourceUIFailOpen && strings.TrimSpace(p.OwnerSubject()) != "" && (p.ExpiresAt.IsZero() || time.Now().Before(p.ExpiresAt))
}

// authorize derives owner from the trusted principal. Unassigned buffers are
// private to an independent human and cannot be accessed by delegated agents.
func (s Service) authorize(ctx context.Context, accountID string) (Scope, identity.Principal, error) {
	if s.Repository == nil {
		return Scope{}, identity.Principal{}, ErrDenied
	}
	if accountID != "" {
		if !validAccount(accountID) || s.Grants == nil {
			return Scope{}, identity.Principal{}, ErrDenied
		}
	}
	p, err := accounts.RequireAccountCapability(ctx, "vrooli-mail:write", "mail.draft.write", accountID)
	if err != nil || !verified(p) {
		return Scope{}, identity.Principal{}, ErrDenied
	}
	if accountID == "" {
		human, e := authn.RequireIndependentHuman(ctx)
		if e != nil || !human.IsHuman() || human.Subject != p.Subject || human.Source != p.Source || human.Issuer != p.Issuer {
			return Scope{}, identity.Principal{}, ErrDenied
		}
	} else {
		ok, e := s.Grants.CanDraft(ctx, p, accountID)
		if e != nil || !ok {
			return Scope{}, identity.Principal{}, ErrDenied
		}
	}
	return Scope{OwnerSubject: p.OwnerSubject(), AccountID: accountID}, p, nil
}
func (s Service) checkAttachments(ctx context.Context, p identity.Principal, accountID string, content Content) error {
	if len(content.AttachmentRefs) == 0 {
		return nil
	}
	if accountID == "" || s.Attachments == nil {
		return ErrDenied
	}
	ok, err := s.Attachments.CanUseDraftAttachments(ctx, p, accountID, content.AttachmentRefs)
	if err != nil || !ok {
		return ErrDenied
	}
	return nil
}
func (s Service) Create(ctx context.Context, accountID, id string, content Content) (Draft, error) {
	scope, p, err := s.authorize(ctx, accountID)
	if err != nil {
		return Draft{}, err
	}
	if err = s.checkAttachments(ctx, p, accountID, content); err != nil {
		return Draft{}, err
	}
	return s.Repository.Create(ctx, scope, id, content)
}
func (s Service) Get(ctx context.Context, accountID, id string) (Draft, error) {
	scope, _, err := s.authorize(ctx, accountID)
	if err != nil {
		return Draft{}, err
	}
	return s.Repository.Get(ctx, scope, id)
}
func (s Service) List(ctx context.Context, accountID string, includeDiscarded bool, limit int, cursor *Cursor) (Page, error) {
	scope, _, err := s.authorize(ctx, accountID)
	if err != nil {
		return Page{}, err
	}
	return s.Repository.List(ctx, scope, includeDiscarded, limit, cursor)
}
func (s Service) Save(ctx context.Context, accountID, id string, revision int64, content Content) (Draft, error) {
	scope, p, err := s.authorize(ctx, accountID)
	if err != nil {
		return Draft{}, err
	}
	if err = s.checkAttachments(ctx, p, accountID, content); err != nil {
		return Draft{}, err
	}
	return s.Repository.Save(ctx, scope, id, revision, content)
}
func (s Service) Assign(ctx context.Context, id string, revision int64, accountID string) (Draft, error) {
	unassigned, _, err := s.authorize(ctx, "")
	if err != nil {
		return Draft{}, err
	}
	assigned, _, err := s.authorize(ctx, accountID)
	if err != nil || accountID == "" || assigned.OwnerSubject != unassigned.OwnerSubject {
		return Draft{}, ErrDenied
	}
	return s.Repository.Assign(ctx, unassigned.OwnerSubject, id, revision, accountID)
}
func (s Service) SetDiscarded(ctx context.Context, accountID, id string, revision int64, discarded bool) (Draft, error) {
	scope, _, err := s.authorize(ctx, accountID)
	if err != nil {
		return Draft{}, err
	}
	return s.Repository.SetDiscarded(ctx, scope, id, revision, discarded)
}
