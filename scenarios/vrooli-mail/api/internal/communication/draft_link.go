package communication

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/drafts"
)

type DraftLink struct {
	DraftID  string
	Revision int64
	Digest   string
}
type ProposalDraftLinks interface {
	Link(context.Context, ProposalScope, string, DraftLink) error
	Get(context.Context, ProposalScope, string) (DraftLink, error)
}
type SQLDraftLinks struct{ db LedgerDB }

func NewSQLDraftLinks(db LedgerDB) *SQLDraftLinks { return &SQLDraftLinks{db: db} }

// Link commits immutable terms only if the exact scoped draft revision is live.
// Retrying cannot change the original link, owner, account or digest.
func (l *SQLDraftLinks) Link(ctx context.Context, scope ProposalScope, proposalID string, link DraftLink) error {
	if l == nil || l.db == nil || !scope.valid() || strings.TrimSpace(proposalID) == "" || len(proposalID) > 256 || strings.TrimSpace(link.DraftID) == "" || len(link.DraftID) > 256 || link.Revision < 1 || !validSHA256(link.Digest) {
		return ErrProposalConflict
	}
	_, err := l.db.ExecContext(ctx, `INSERT INTO mail_proposal_draft_links (proposal_id,owner_subject,account_id,draft_id,draft_revision,snapshot_digest)
      SELECT ?,?,?,id,revision,? FROM mail_drafts WHERE id=? AND owner_subject=? AND account_id=? AND revision=? AND discarded=0
      AND NOT EXISTS (SELECT 1 FROM mail_communication_proposals WHERE proposal_id=?)
      ON CONFLICT(proposal_id) DO NOTHING`, proposalID, scope.OwnerSubject, scope.AccountID, link.Digest, link.DraftID, scope.OwnerSubject, scope.AccountID, link.Revision, proposalID)
	if err != nil {
		return ErrProposalConflict
	}
	var existing DraftLink
	err = l.db.QueryRowContext(ctx, `SELECT l.draft_id,l.draft_revision,l.snapshot_digest FROM mail_proposal_draft_links l JOIN mail_drafts d ON d.id=l.draft_id AND d.owner_subject=l.owner_subject AND d.account_id=l.account_id AND d.revision=l.draft_revision AND d.discarded=0 WHERE l.proposal_id=? AND l.owner_subject=? AND l.account_id=?`, proposalID, scope.OwnerSubject, scope.AccountID).Scan(&existing.DraftID, &existing.Revision, &existing.Digest)
	if err != nil || existing != link {
		return ErrProposalConflict
	}
	return nil
}
func (l *SQLDraftLinks) Get(ctx context.Context, scope ProposalScope, proposalID string) (DraftLink, error) {
	if l == nil || l.db == nil || !scope.valid() || strings.TrimSpace(proposalID) == "" {
		return DraftLink{}, ErrProposalConflict
	}
	var link DraftLink
	err := l.db.QueryRowContext(ctx, `SELECT draft_id,draft_revision,snapshot_digest FROM mail_proposal_draft_links WHERE proposal_id=? AND owner_subject=? AND account_id=?`, proposalID, scope.OwnerSubject, scope.AccountID).Scan(&link.DraftID, &link.Revision, &link.Digest)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DraftLink{}, ErrProposalConflict
		}
		return DraftLink{}, err
	}
	return link, nil
}

// SnapshotFromDraft is the one projection shared by review and sending.
func SnapshotFromDraft(account accounts.Account, draft drafts.Draft) (Snapshot, error) {
	return snapshotFromDraft(context.Background(), account, draft, nil)
}

type DraftAttachmentReader interface {
	Read(context.Context, drafts.Scope, string) (drafts.Attachment, []byte, error)
}

func snapshotFromDraft(ctx context.Context, account accounts.Account, draft drafts.Draft, source DraftAttachmentReader) (Snapshot, error) {
	if account.ID == "" || account.ID != draft.Scope.AccountID || draft.Discarded || len(draft.Content.AttachmentRefs) > 16 || (len(draft.Content.AttachmentRefs) > 0 && source == nil) || (len(draft.Content.AttachmentContentIDs) != 0 && len(draft.Content.AttachmentContentIDs) != len(draft.Content.AttachmentRefs)) {
		return Snapshot{}, ErrDecisionFilesUnavailable
	}
	s := Snapshot{AccountID: account.ID, ProviderID: account.Provider, ProviderAccountID: account.ProviderAccountID, BindingID: account.BindingID, Sender: draft.Content.Sender, To: append([]string(nil), draft.Content.To...), Cc: append([]string(nil), draft.Content.Cc...), Bcc: append([]string(nil), draft.Content.Bcc...), Subject: draft.Content.Subject, TextBody: draft.Content.TextBody, HTMLBody: draft.Content.HTMLBody, ThreadID: draft.Content.ThreadID, InReplyTo: draft.Content.InReplyTo, References: append([]string(nil), draft.Content.References...)}
	var total int64
	for i, ref := range draft.Content.AttachmentRefs {
		item, content, err := source.Read(ctx, draft.Scope, ref)
		if err != nil || item.Ref != ref || item.SizeBytes < 0 || item.SizeBytes > maxMessageAttachmentBytes-total {
			return Snapshot{}, ErrDecisionFilesUnavailable
		}
		total += item.SizeBytes
		attachment := Attachment{Filename: item.Filename, MediaType: item.MediaType, Disposition: "attachment", SHA256: item.SHA256, SizeBytes: item.SizeBytes}
		if len(draft.Content.AttachmentContentIDs) > 0 && draft.Content.AttachmentContentIDs[i] != "" {
			attachment.Disposition = "inline"
			attachment.ContentID = draft.Content.AttachmentContentIDs[i]
		}
		if !matchesDraftAttachment(item, content, ref, attachment) {
			return Snapshot{}, ErrDecisionFilesUnavailable
		}
		s.Attachments = append(s.Attachments, attachment)
	}
	if _, err := s.Digest(); err != nil {
		return Snapshot{}, err
	}
	return s, nil
}
