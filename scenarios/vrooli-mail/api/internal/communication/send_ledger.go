package communication

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
)

var ErrSendConflict = errors.New("send command conflict or invalid transition")

type SendCommand struct {
	ID, ProposalID, BindingID, AskID, Digest, MessageID, State string
	ProviderMessageID, ProviderThreadID                        string
	Snapshot                                                   Snapshot
}

type SQLSendLedger struct{ db LedgerDB }

type queryLedgerDB interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func NewSQLSendLedger(db LedgerDB) *SQLSendLedger { return &SQLSendLedger{db: db} }

// ListSentIDs returns a bounded, stable account/owner-scoped page. The caller
// must authorize both before and after the read and validate each record.
func (l *SQLSendLedger) ListSentIDs(ctx context.Context, scope ProposalScope, after string, limit int) ([]string, string, error) {
	query, ok := l.db.(queryLedgerDB)
	if !ok || !scope.valid() || len(after) > 256 || limit < 1 || limit > 100 {
		return nil, "", ErrSendConflict
	}
	rows, err := query.QueryContext(ctx, `SELECT command_id FROM mail_send_commands WHERE owner_subject=? AND account_id=? AND state='sent' AND command_id>? ORDER BY command_id LIMIT ?`, scope.OwnerSubject, scope.AccountID, after, limit+1)
	if err != nil {
		return nil, "", err
	}
	ids := make([]string, 0, limit+1)
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, "", err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(ids) > limit {
		ids = ids[:limit]
		next = ids[len(ids)-1]
	}
	return ids, next, nil
}

// Prepare records one immutable command for a proposal. The caller must have
// just verified the human decision and the current account binding and send
// grant; this durable store does not authenticate an ApprovalObservation.
// It never submits mail, and a stored command is not itself send authority.
func (l *SQLSendLedger) Prepare(ctx context.Context, scope ProposalScope, commandID, proposalID, bindingID, messageID string, snapshot Snapshot, approval ApprovalObservation) error {
	digest, err := snapshot.Digest()
	if err != nil || !scope.valid() || scope.AccountID != snapshot.AccountID || strings.TrimSpace(commandID) == "" || strings.TrimSpace(proposalID) == "" || bindingID != snapshot.BindingID || !messageIDPattern.MatchString(messageID) || approval.AskID == "" || approval.Digest != digest || approval.AnsweredBy != scope.OwnerSubject || approval.AnsweredAt.IsZero() {
		return ErrSendConflict
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return ErrSendConflict
	}
	_, err = l.db.ExecContext(ctx, `INSERT INTO mail_send_commands (command_id,proposal_id,owner_subject,account_id,binding_id,ask_id,snapshot_digest,snapshot_bytes,message_id,state)
 SELECT ?,proposal_id,owner_subject,account_id,?,ask_id,?,?,?,'ready' FROM mail_communication_proposals
 WHERE proposal_id=? AND owner_subject=? AND account_id=? AND ask_id=? AND status='ready'
 ON CONFLICT DO NOTHING`, commandID, bindingID, digest, encoded, messageID, proposalID, scope.OwnerSubject, scope.AccountID, approval.AskID)
	if err != nil {
		return err
	}
	var existing SendCommand
	var data []byte
	err = l.db.QueryRowContext(ctx, `SELECT command_id,proposal_id,binding_id,ask_id,snapshot_digest,snapshot_bytes,message_id,state FROM mail_send_commands WHERE command_id=? AND owner_subject=? AND account_id=?`, commandID, scope.OwnerSubject, scope.AccountID).Scan(&existing.ID, &existing.ProposalID, &existing.BindingID, &existing.AskID, &existing.Digest, &data, &existing.MessageID, &existing.State)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSendConflict
	}
	if err != nil {
		return err
	}
	if existing.ProposalID != proposalID || existing.BindingID != bindingID || existing.AskID != approval.AskID || existing.Digest != digest || existing.MessageID != messageID || !bytes.Equal(data, encoded) {
		return ErrSendConflict
	}
	return nil
}

// ClaimSubmission is a single compare-and-swap. Exactly one worker can acquire
// the right to make the initial provider call. A crash after this transition is
// an unknown outcome even when the call may not actually have started. Before
// claiming, the caller must recheck the decision, current send grant and account
// binding; a ready row is not itself authority to send.
func (l *SQLSendLedger) ClaimSubmission(ctx context.Context, scope ProposalScope, commandID string) error {
	return l.transition(ctx, scope, commandID, `UPDATE mail_send_commands SET state='submitting' WHERE command_id=? AND owner_subject=? AND account_id=? AND state='ready'`)
}

// ReleaseSubmission returns a command to ready only when its provider adapter
// proved that no request was dispatched. A retry still rechecks the draft,
// account binding, send grant, and human approval before claiming again.
func (l *SQLSendLedger) ReleaseSubmission(ctx context.Context, scope ProposalScope, commandID string) error {
	return l.transition(ctx, scope, commandID, `UPDATE mail_send_commands SET state='ready' WHERE command_id=? AND owner_subject=? AND account_id=? AND state='submitting'`)
}

// MarkUncertain records a timeout or a known interrupted worker. It must not
// be called on a live worker merely because an observation timed out.
func (l *SQLSendLedger) MarkUncertain(ctx context.Context, scope ProposalScope, commandID string) error {
	return l.transition(ctx, scope, commandID, `UPDATE mail_send_commands SET state='uncertain' WHERE command_id=? AND owner_subject=? AND account_id=? AND state='submitting'`)
}

// RecordSent requires a provider receipt or authoritative sent reconciliation;
// caller is responsible for verifying that the receipt belongs to this command.
// Repeating the identical receipt is safe; a different receipt cannot replace it.
func (l *SQLSendLedger) RecordSent(ctx context.Context, scope ProposalScope, commandID, providerMessageID, providerThreadID string) error {
	if !scope.valid() || strings.TrimSpace(commandID) == "" || strings.TrimSpace(providerMessageID) == "" || strings.TrimSpace(providerThreadID) == "" {
		return ErrSendConflict
	}
	result, err := l.db.ExecContext(ctx, `UPDATE mail_send_commands SET state='sent', provider_message_id=?, provider_thread_id=? WHERE command_id=? AND owner_subject=? AND account_id=? AND (state IN ('submitting','uncertain') OR (state='sent' AND provider_message_id=? AND provider_thread_id=?))`, providerMessageID, providerThreadID, commandID, scope.OwnerSubject, scope.AccountID, providerMessageID, providerThreadID)
	return transitionResult(result, err)
}

// RecordRejection is only for a definitive provider rejection, never a
// timeout, missing search result, process crash, or other ambiguous outcome.
func (l *SQLSendLedger) RecordRejection(ctx context.Context, scope ProposalScope, commandID string) error {
	return l.transition(ctx, scope, commandID, `UPDATE mail_send_commands SET state='rejected' WHERE command_id=? AND owner_subject=? AND account_id=? AND state='submitting'`)
}

func (l *SQLSendLedger) transition(ctx context.Context, scope ProposalScope, commandID, query string) error {
	if !scope.valid() || strings.TrimSpace(commandID) == "" {
		return ErrSendConflict
	}
	result, err := l.db.ExecContext(ctx, query, commandID, scope.OwnerSubject, scope.AccountID)
	return transitionResult(result, err)
}
func transitionResult(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrSendConflict
	}
	return nil
}

func (l *SQLSendLedger) Get(ctx context.Context, scope ProposalScope, commandID string) (SendCommand, error) {
	if !scope.valid() || strings.TrimSpace(commandID) == "" {
		return SendCommand{}, ErrSendConflict
	}
	var c SendCommand
	var encoded []byte
	err := l.db.QueryRowContext(ctx, `SELECT command_id,proposal_id,binding_id,ask_id,snapshot_digest,snapshot_bytes,message_id,state,provider_message_id,provider_thread_id FROM mail_send_commands WHERE command_id=? AND owner_subject=? AND account_id=?`, commandID, scope.OwnerSubject, scope.AccountID).Scan(&c.ID, &c.ProposalID, &c.BindingID, &c.AskID, &c.Digest, &encoded, &c.MessageID, &c.State, &c.ProviderMessageID, &c.ProviderThreadID)
	if err != nil {
		return SendCommand{}, err
	}
	if err = json.Unmarshal(encoded, &c.Snapshot); err != nil {
		return SendCommand{}, err
	}
	digest, err := c.Snapshot.Digest()
	if err != nil || digest != c.Digest || c.Snapshot.AccountID != scope.AccountID {
		return SendCommand{}, ErrSendConflict
	}
	return c, nil
}

// ClaimReviewedSubmission atomically fences the transition against a changed
// or discarded draft. After this point the immutable MIME is already built and
// a later edit cannot alter the bytes being submitted.
func (l *SQLSendLedger) ClaimReviewedSubmission(ctx context.Context, scope ProposalScope, commandID, proposalID string, link DraftLink, senderAddress string) error {
	if !scope.valid() || strings.TrimSpace(commandID) == "" || strings.TrimSpace(proposalID) == "" || strings.TrimSpace(link.DraftID) == "" || link.Revision < 1 || !validSHA256(link.Digest) {
		return ErrSendConflict
	}
	p, err := accounts.RequireAccountActorForOwner(ctx, "vrooli-mail:write", "mail.send.approved", scope.AccountID, scope.OwnerSubject, time.Now())
	if err != nil || strings.TrimSpace(senderAddress) == "" {
		return ErrSendConflict
	}
	sharedGrant := false
	if p.Kind == identity.ActorAgent && p.Source == identity.SourceAgentProvenance {
		current, e := authn.RequireOperation(ctx, "vrooli-mail:write", "mail.send.approved", "vrooli-mail:account/"+scope.AccountID)
		sharedGrant = e == nil && current.Kind == p.Kind && current.Source == p.Source && current.Subject == p.Subject && current.Issuer == p.Issuer && current.OwnerSubject() == p.OwnerSubject()
	}
	result, err := l.db.ExecContext(ctx, `UPDATE mail_send_commands SET state='submitting'
        WHERE command_id=? AND owner_subject=? AND account_id=? AND proposal_id=? AND snapshot_digest=? AND state='ready'
        AND EXISTS (SELECT 1 FROM mail_proposal_draft_links l JOIN mail_drafts d ON d.id=l.draft_id AND d.owner_subject=l.owner_subject AND d.account_id=l.account_id AND d.revision=l.draft_revision AND d.discarded=0
          WHERE l.proposal_id=? AND l.owner_subject=? AND l.account_id=? AND l.draft_id=? AND l.draft_revision=? AND l.snapshot_digest=?)
        AND (? OR (? AND EXISTS (SELECT 1 FROM mail_account_send_grants g WHERE g.account_id=mail_send_commands.account_id AND g.owner_subject=mail_send_commands.owner_subject AND g.actor_kind=? AND g.actor_source=? AND g.actor_issuer=? AND g.actor_subject=? AND g.expires_at_unix>?)))
        AND EXISTS (SELECT 1 FROM mail_verified_sender_aliases a JOIN mail_account_bindings b ON b.account_id=a.account_id AND b.binding_id=a.binding_id AND b.owner_subject=mail_send_commands.owner_subject WHERE a.account_id=mail_send_commands.account_id AND a.binding_id=mail_send_commands.binding_id AND a.address=? AND a.verified_at_unix>0 AND a.verified_at_unix<=? AND a.expires_at_unix>?)`,
		commandID, scope.OwnerSubject, scope.AccountID, proposalID, link.Digest, proposalID, scope.OwnerSubject, scope.AccountID, link.DraftID, link.Revision, link.Digest, sharedGrant, p.IsHuman(), string(p.Kind), string(p.Source), p.Issuer, p.Subject, time.Now().Unix(), senderAddress, time.Now().Unix(), time.Now().Unix())
	return transitionResult(result, err)
}
