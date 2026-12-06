package accounts

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
)

// SQLGrantReader reads current object grants. It has no mutation API: grant
// creation and revocation must be introduced with their own authorization and
// audit contract, not inferred from provider connection or a caller's request.
type SQLGrantReader struct {
	db  SQLExecutor
	now func() time.Time
}

func NewSQLGrantReader(db SQLExecutor) *SQLGrantReader {
	return &SQLGrantReader{db: db, now: time.Now}
}

func (r *SQLGrantReader) CanRead(ctx context.Context, principal identity.Principal, accountID string) (bool, error) {
	if !principal.IsHuman() || strings.TrimSpace(accountID) == "" || principal.Source == "" || principal.Source == identity.SourceUnknown || principal.Source == identity.SourceUIFailOpen {
		return false, nil
	}
	var exists int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM mail_account_read_grants
		WHERE account_id = ? AND actor_kind = ? AND actor_source = ?
		AND actor_issuer = ? AND actor_subject = ? AND expires_at_unix > ?`,
		accountID, string(principal.Kind), string(principal.Source), principal.Issuer, principal.Subject, r.now().Unix()).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// CanDraft checks an explicit object grant; an OAuth grant or read grant does
// not imply permission to prepare an outbound message for the account.
func (r *SQLGrantReader) CanDraft(ctx context.Context, principal identity.Principal, accountID string) (bool, error) {
	if !principal.IsHuman() {
		return false, nil
	}
	return r.canAct(ctx, principal, accountID, `SELECT 1 FROM mail_account_draft_grants WHERE account_id = ? AND owner_subject = ? AND actor_kind = ? AND actor_source = ? AND actor_issuer = ? AND actor_subject = ? AND expires_at_unix > ?`)
}

// CanSend is independent of read, draft and provider OAuth permissions.
func (r *SQLGrantReader) CanSend(ctx context.Context, principal identity.Principal, accountID string) (bool, error) {
	if !principal.IsHuman() {
		return false, nil
	}
	return r.canAct(ctx, principal, accountID, `SELECT 1 FROM mail_account_send_grants WHERE account_id = ? AND owner_subject = ? AND actor_kind = ? AND actor_source = ? AND actor_issuer = ? AND actor_subject = ? AND expires_at_unix > ?`)
}

func (r *SQLGrantReader) canAct(ctx context.Context, principal identity.Principal, accountID, query string) (bool, error) {
	if !principal.IsVerified() || strings.TrimSpace(accountID) == "" || strings.TrimSpace(principal.OwnerSubject()) == "" || principal.Source == "" || principal.Source == identity.SourceUnknown || principal.Source == identity.SourceUIFailOpen {
		return false, nil
	}
	var exists int
	err := r.db.QueryRowContext(ctx, query, accountID, principal.OwnerSubject(), string(principal.Kind), string(principal.Source), principal.Issuer, principal.Subject, r.now().Unix()).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// IsVerifiedSender only reads provider-attested, unexpired aliases. It cannot
// create an attestation or infer one from the account's display address.
func (r *SQLGrantReader) IsVerifiedSender(ctx context.Context, accountID, bindingID, address string) (bool, error) {
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(bindingID) == "" || strings.TrimSpace(address) == "" {
		return false, nil
	}
	var exists int
	now := r.now().Unix()
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM mail_verified_sender_aliases WHERE account_id=? AND binding_id=? AND address=? AND verified_at_unix>0 AND verified_at_unix<=? AND expires_at_unix>?`, accountID, bindingID, address, now, now).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
