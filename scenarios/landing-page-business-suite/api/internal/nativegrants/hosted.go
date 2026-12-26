package nativegrants

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/lpbsidentity"
)

// HostedBinding comes from the verified installation and local session.
// Never populate it from browser-supplied destination or forwarding headers.
type HostedBinding struct {
	Client, Tenant, Installation, Principal, Workspace, Scope string
}

func (b HostedBinding) valid() bool {
	if !lpbsidentity.HostedScopeAllowed(b.Client, b.Scope) {
		return false
	}
	for _, v := range []string{b.Tenant, b.Installation, b.Principal, b.Workspace} {
		if strings.TrimSpace(v) == "" || len(v) > 256 {
			return false
		}
	}
	return true
}

type HostedRequest struct {
	ID string
	HostedBinding
	ExpiresAt time.Time
}

func (r *Repository) BeginHosted(ctx context.Context, b HostedBinding, challenge string) (HostedRequest, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(challenge)
	if !b.valid() || err != nil || len(raw) != sha256.Size || len(challenge) != 43 {
		return HostedRequest{}, ErrRejected
	}
	var nonce [32]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return HostedRequest{}, err
	}
	req := HostedRequest{ID: base64.RawURLEncoding.EncodeToString(nonce[:]), HostedBinding: b}
	err = r.db.QueryRowContext(ctx, `INSERT INTO hosted_account_approvals
 (request_hash,client_id,tenant_id,installation_id,principal_id,workspace_id,scope,challenge,expires_at,poll_after,status)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,clock_timestamp()+interval '5 minutes',clock_timestamp(),'pending')
 RETURNING expires_at`, hashCode(req.ID), b.Client, b.Tenant, b.Installation, b.Principal, b.Workspace, b.Scope, challenge).Scan(&req.ExpiresAt)
	if err != nil {
		return HostedRequest{}, err
	}
	return req, nil
}

// ReviewHosted is for the authenticated central consent surface only.
func (r *Repository) ReviewHosted(ctx context.Context, id string) (HostedRequest, error) {
	req := HostedRequest{ID: id}
	err := r.db.QueryRowContext(ctx, `SELECT client_id,tenant_id,installation_id,principal_id,workspace_id,scope,expires_at
 FROM hosted_account_approvals WHERE request_hash=$1 AND status='pending' AND expires_at>clock_timestamp()`, hashCode(id)).Scan(&req.Client, &req.Tenant, &req.Installation, &req.Principal, &req.Workspace, &req.Scope, &req.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return HostedRequest{}, ErrRejected
	}
	return req, err
}

const hostedMatch = ` WHERE request_hash=$1 AND client_id=$2 AND tenant_id=$3 AND installation_id=$4
 AND principal_id=$5 AND workspace_id=$6 AND scope=$7 AND expires_at>clock_timestamp() `

func (req HostedRequest) args() []any {
	return []any{hashCode(req.ID), req.Client, req.Tenant, req.Installation, req.Principal, req.Workspace, req.Scope}
}

// DecideHosted requires an authenticated LPBS subject and the exact consent
// shown to that subject. A decision cannot be overwritten by a second tab.
func (r *Repository) DecideHosted(ctx context.Context, req HostedRequest, subject, sessionID string, approve bool) error {
	if !req.valid() || strings.TrimSpace(subject) == "" || strings.TrimSpace(sessionID) == "" {
		return ErrRejected
	}
	var status string
	err := r.db.QueryRowContext(ctx, `UPDATE hosted_account_approvals SET
 status=CASE WHEN $8 THEN 'approved' ELSE 'denied' END,
 consent_session_id=CASE WHEN $8 THEN $10::uuid ELSE NULL END`+hostedMatch+`AND status='pending'
 AND EXISTS (SELECT 1 FROM user_sessions WHERE id=$10 AND user_id=$9 AND `+liveConsent+`)
 RETURNING status`, append(req.args(), approve, subject, sessionID)...).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRejected
	}
	return err
}

var ErrPollTooSoon = errors.New("hosted approval polling too soon")

// hostedHandoff must persist only the approved scope via tx. The caller may
// expose its result only after withHostedHandoff returns a committed success.
// consent is the live website session that approved the request.
type hostedHandoff func(ctx context.Context, tx *sql.Tx, binding HostedBinding, subject, consent string) error

// withHostedHandoff consumes approval and writes the local-user grant atomically.
// A failed handoff leaves the original approval redeemable until expiry.
func (r *Repository) withHostedHandoff(ctx context.Context, req HostedRequest, verifier string, cancel bool, handoff hostedHandoff) (string, error) {
	db, ok := r.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok || (!cancel && handoff == nil) {
		return "", ErrRejected
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	status, consentID, err := NewRepository(tx).resumeHosted(ctx, req, verifier, cancel)
	if err != nil {
		return "", err
	}
	if status == "consumed" {
		var subject string
		err := tx.QueryRowContext(ctx, "SELECT user_id FROM user_sessions WHERE id=$1 AND "+liveConsent+" FOR SHARE", consentID).Scan(&subject)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrRejected
		}
		if err != nil {
			return "", err
		}
		if err := handoff(ctx, tx, req.HostedBinding, subject, consentID); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return status, nil
}

func (r *Repository) resumeHosted(ctx context.Context, req HostedRequest, verifier string, cancel bool) (status, consentID string, err error) {
	if !req.valid() || len(verifier) < 43 || len(verifier) > 128 || strings.Trim(verifier, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~") != "" {
		return "", "", ErrRejected
	}
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	err = r.db.QueryRowContext(ctx, `UPDATE hosted_account_approvals SET
 status=CASE WHEN $9 THEN 'canceled' WHEN status='approved' THEN 'consumed' ELSE status END,
 consent_session_id=CASE WHEN $9 THEN NULL ELSE consent_session_id END,
 poll_after=clock_timestamp()+interval '5 seconds'`+hostedMatch+`
 AND challenge=$8 AND status IN ('pending','approved','denied')
 AND ($9 OR poll_after<=clock_timestamp())
 RETURNING status,COALESCE(consent_session_id::text,'')`, append(req.args(), challenge, cancel)...).Scan(&status, &consentID)
	if errors.Is(err, sql.ErrNoRows) {
		var waiting bool
		err = r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM hosted_account_approvals`+hostedMatch+`
 AND challenge=$8 AND status IN ('pending','approved','denied') AND poll_after>clock_timestamp())`, append(req.args(), challenge)...).Scan(&waiting)
		if err != nil {
			return "", "", err
		}
		if waiting {
			return "", "", ErrPollTooSoon
		}
		return "", "", ErrRejected
	}
	return
}

func (r *Repository) PurgeExpiredHosted(ctx context.Context) (int64, error) {
	result, err := r.db.ExecContext(ctx, "DELETE FROM hosted_account_approvals WHERE expires_at<=NOW()")
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
