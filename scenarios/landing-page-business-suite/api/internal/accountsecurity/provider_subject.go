package accountsecurity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"
)

var ErrSubjectUnavailable = errors.New("provider identity unavailable")

const linkOwner = `WITH recent AS (` + recentSession + `
    AND COALESCE(verification_method,auth_method) IN ('email_code','email_link','passkey') FOR UPDATE),
    owner AS (
    SELECT u.id,u.email,o.proof_method FROM recent o
    JOIN users u ON u.id=o.user_id AND u.email_verified
    JOIN business_account_members m ON m.user_id=u.id::text AND m.business_account_id=$5
    JOIN business_accounts a ON a.id=m.business_account_id
    FOR NO KEY UPDATE OF u FOR SHARE OF m,a)`

// BeginProviderLink supersedes any unfinished link on this session. The
// provider receives only the random nonce. The database holds its digest.
func (s *Service) BeginProviderLink(ctx context.Context, userID, sessionID, accountID string, p ProviderTrust) (string, error) {
	if s.linkNotice == nil || !p.linkable() || accountID == "" {
		return "", ErrSubjectUnavailable
	}
	now := s.now().UTC()
	nonce := rand.Text()
	digest := sha256.Sum256([]byte(nonce))
	var started bool
	err := s.store.QueryRowContext(ctx, linkOwner+`
    INSERT INTO customer_provider_link_intents(session_id,business_account_id,issuer,audience,nonce_hash,expires_at)
    SELECT $1,$5,$6,$7,$8,$9 FROM owner
    ON CONFLICT(session_id) DO UPDATE SET business_account_id=EXCLUDED.business_account_id,
      issuer=EXCLUDED.issuer, audience=EXCLUDED.audience, nonce_hash=EXCLUDED.nonce_hash, expires_at=EXCLUDED.expires_at
    RETURNING true`, sessionID, userID, now, now.Add(-s.reauthMaxAge), accountID, p.Issuer, p.ClientID, digest[:], now.Add(5*time.Minute)).Scan(&started)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSubjectUnavailable
	}
	if err != nil {
		return "", err
	}
	return nonce, nil
}

// LinkVerifiedSubject never provisions a customer or transfers a link.
// A retry by the same owner leaves the original link timestamp intact.
func (s *Service) LinkVerifiedSubject(ctx context.Context, userID, sessionID, accountID string, id VerifiedSubject) error {
	now := s.now().UTC()
	if s.linkNotice == nil || !now.Before(id.expires) || accountID == "" {
		return ErrSubjectUnavailable
	}
	tx, err := s.store.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var recipient string
	err = tx.QueryRowContext(ctx, linkOwner+`
    DELETE FROM customer_provider_link_intents i USING owner
      WHERE i.session_id=$1 AND i.business_account_id=$5 AND i.issuer=$6
        AND i.audience=$7 AND i.nonce_hash=$8 AND i.expires_at>$3
      RETURNING owner.email`, sessionID, userID, now, now.Add(-s.reauthMaxAge), accountID, id.issuer, id.audience, id.nonceHash[:]).Scan(&recipient)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSubjectUnavailable
	}
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO customer_provider_subjects (user_id,issuer,subject)
 VALUES ($1,$2,$3) ON CONFLICT (issuer,subject) DO NOTHING`, userID, id.issuer, id.subject)
	if err != nil {
		return err
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if inserted == 1 {
		if err := s.linkNotice(ctx, tx, ProviderChange{Recipient: recipient}); err != nil {
			return err
		}
	} else {
		// A separate statement sees the winner of a concurrent insert.
		var mine bool
		err := tx.QueryRowContext(ctx, `SELECT user_id=$1 FROM customer_provider_subjects
 WHERE issuer=$2 AND subject=$3 FOR SHARE`, userID, id.issuer, id.subject).Scan(&mine)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !mine {
			// Burn the proof even when another customer owns the subject.
			if err := tx.Commit(); err != nil {
				return err
			}
			return ErrSubjectUnavailable
		}
	}
	return tx.Commit()
}

// ProviderLink exposes a per-enrollment handle, never a provider subject.
type ProviderLink struct {
	ID, Issuer string
	LinkedAt   time.Time
}

func (s *Service) ProviderLinks(ctx context.Context, userID, sessionID string) ([]ProviderLink, error) {
	rows, err := s.store.QueryContext(ctx, `
 SELECT p.link_id,p.issuer,p.linked_at FROM customer_provider_subjects p
 JOIN user_sessions s ON s.user_id=p.user_id
 WHERE p.user_id=$1 AND s.id=$2 AND NOT s.revoked AND s.auth_method NOT IN ('hosted_read','hosted_connect')
 AND s.expires_at>$3 AND s.absolute_expires_at>$3
 AND EXISTS (SELECT 1 FROM business_account_members m WHERE m.user_id=p.user_id::text)
 ORDER BY p.linked_at,p.link_id`, userID, sessionID, s.now().UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []ProviderLink{}
	for rows.Next() {
		var link ProviderLink
		if err := rows.Scan(&link.ID, &link.Issuer, &link.LinkedAt); err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	return links, rows.Err()
}

// DisconnectProvider operates on the global customer. Resolve an existing
// membership without creating a default account or trusting a client scope.
// RemoveProviderLink locks and checks that same membership again.
func (s *Service) DisconnectProvider(ctx context.Context, userID, sessionID, linkID string) error {
	var accountID string
	err := s.store.QueryRowContext(ctx, `SELECT business_account_id FROM business_account_members
 WHERE user_id=$1 ORDER BY business_account_id LIMIT 1`, userID).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSubjectUnavailable
	}
	if err != nil {
		return err
	}
	return s.RemoveProviderLink(ctx, userID, sessionID, accountID, linkID)
}

// RemoveProviderLink requires a recent independent email sign-in. A lost
// provider must not be needed to disconnect it. The owner lock serializes
// changes across sessions, including initiation of new links.
func (s *Service) RemoveProviderLink(ctx context.Context, userID, sessionID, accountID, linkID string) error {
	if s.linkNotice == nil || linkID == "" || accountID == "" {
		return ErrSubjectUnavailable
	}
	tx, err := s.store.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.now().UTC()
	var recipient, issuer string
	err = tx.QueryRowContext(ctx, linkOwner+`
 SELECT email FROM owner WHERE proof_method IN ('email_code','email_link')`, sessionID, userID, now, now.Add(-s.reauthMaxAge), accountID).Scan(&recipient)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSubjectUnavailable
	}
	if err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `DELETE FROM customer_provider_subjects
 WHERE user_id=$1 AND link_id::text=$2 RETURNING issuer`, userID, linkID).Scan(&issuer)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSubjectUnavailable
	}
	if err != nil {
		return err
	}
	// A callback pending in another tab cannot silently undo the removal.
	if _, err = tx.ExecContext(ctx, `DELETE FROM customer_provider_link_intents i
 USING user_sessions s WHERE i.session_id=s.id AND s.user_id=$1 AND i.issuer=$2`, userID, issuer); err != nil {
		return err
	}
	if err = s.linkNotice(ctx, tx, ProviderChange{Recipient: recipient, Removed: true}); err != nil {
		return err
	}
	return tx.Commit()
}

// ResolveVerifiedSubject checks current membership without creating a default
// account. A link by itself grants no access to a business account.
func (s *Service) ResolveVerifiedSubject(ctx context.Context, accountID string, id VerifiedSubject) (string, error) {
	if !s.now().Before(id.expires) || accountID == "" {
		return "", ErrSubjectUnavailable
	}
	var user string
	err := s.store.QueryRowContext(ctx, `SELECT p.user_id FROM customer_provider_subjects p
    JOIN users u ON u.id=p.user_id AND u.email_verified
    JOIN business_account_members m ON m.user_id=p.user_id::text
    JOIN business_accounts a ON a.id=m.business_account_id
    WHERE p.issuer=$1 AND p.subject=$2 AND m.business_account_id=$3`, id.issuer, id.subject, accountID).Scan(&user)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSubjectUnavailable
	}
	return user, err
}

// ResolveVerifiedCustomer returns the verified customer that owns a subject.
// It never provisions an account: an unlinked subject is refused so a provider
// response cannot silently create or take over a customer.
func (s *Service) ResolveVerifiedCustomer(ctx context.Context, id VerifiedSubject) (string, error) {
	if !s.now().Before(id.expires) {
		return "", ErrSubjectUnavailable
	}
	var user string
	err := s.store.QueryRowContext(ctx, `SELECT p.user_id FROM customer_provider_subjects p
    JOIN users u ON u.id=p.user_id AND u.email_verified
    WHERE p.issuer=$1 AND p.subject=$2`, id.issuer, id.subject).Scan(&user)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSubjectUnavailable
	}
	return user, err
}

// PurgeProviderLinks removes abandoned requests. Consumption independently
// checks authorization, even when the janitor hasn't run yet.
func (s *Service) PurgeProviderLinks(ctx context.Context) (int64, error) {
	now := s.now().UTC()
	result, err := s.store.ExecContext(ctx, `DELETE FROM customer_provider_link_intents i
	WHERE i.expires_at <= $1 OR NOT EXISTS (
	    SELECT 1 FROM user_sessions s
	    JOIN users u ON u.id=s.user_id AND u.email_verified
	    JOIN business_account_members m ON m.user_id=u.id::text AND m.business_account_id=i.business_account_id
	    JOIN business_accounts a ON a.id=m.business_account_id
	    WHERE s.id=i.session_id AND NOT s.revoked
	      AND COALESCE(s.verification_method,s.auth_method) IN ('email_code','email_link','passkey')
	      AND s.expires_at > $1 AND s.absolute_expires_at > $1
	      AND s.authenticated_at BETWEEN $2 AND $1
	)`, now, now.Add(-s.reauthMaxAge))
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
