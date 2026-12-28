package nativegrants

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/vrooli/api-core/lpbsidentity"
)

const liveSession = "revoked=FALSE AND expires_at>clock_timestamp() AND absolute_expires_at>clock_timestamp()"

// Only an interactive website session may approve. A machine session created
// by hosted approval can never approve a further request.
const liveConsent = liveSession + " AND auth_method NOT IN ('hosted_read','hosted_connect')"

// HostedSession stays on the initiating server. For account:read, Secret is a
// one-hour read credential with no spending or machine-wide permission. For
// account:connect, RefreshToken is an ordinary customer refresh token for the
// registered machine; it rotates through /api/v1/auth/refresh like any other.
type HostedSession struct {
	Secret       string `json:"-"`
	RefreshToken string `json:"-"`
	ExpiresAt    time.Time
}

// Bind every lookup to the verified local context. The namespace cannot
// match a website refresh token's unprefixed SHA-256 hash.
func hostedDigest(b HostedBinding, secret string) string {
	data, _ := json.Marshal([]string{b.Client, b.Tenant, b.Installation, b.Principal, b.Workspace, b.Scope, secret})
	return "hosted_read:" + hashCode(string(data))
}

func (r *Repository) ResumeHosted(ctx context.Context, req HostedRequest, verifier string, cancel bool) (string, HostedSession, error) {
	var session HostedSession
	status, err := r.withHostedHandoff(ctx, req, verifier, cancel, func(ctx context.Context, tx *sql.Tx, b HostedBinding, subject, consent string) error {
		if b.Scope == lpbsidentity.HostedScopeConnect {
			return r.connectSession(ctx, tx, lpbsidentity.HostedClientName(b.Client)+" · "+b.Installation, subject, consent, &session)
		}
		var nonce [32]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return err
		}
		session.Secret = base64.RawURLEncoding.EncodeToString(nonce[:])
		return tx.QueryRowContext(ctx, `INSERT INTO user_sessions
   (user_id,refresh_token_hash,auth_method,user_agent,expires_at,absolute_expires_at)
   VALUES ($1,$2,'hosted_read',$3,NOW()+interval '1 hour',NOW()+interval '1 hour')
   RETURNING expires_at`, subject, hostedDigest(b, session.Secret), lpbsidentity.HostedClientName(b.Client)).Scan(&session.ExpiresAt)
	})
	if err != nil {
		return "", HostedSession{}, err
	}
	return status, session, nil
}

// ResolveHostedAccount returns the subject for a read-only projection inside LPBS.
func (r *Repository) ResolveHostedAccount(ctx context.Context, b HostedBinding, secret string) (string, error) {
	if !b.valid() || b.Scope != lpbsidentity.HostedScopeRead || len(secret) != 43 {
		return "", ErrRejected
	}
	var subject string
	err := r.db.QueryRowContext(ctx, `SELECT user_id FROM user_sessions
 WHERE refresh_token_hash=$1 AND auth_method='hosted_read' AND `+liveSession, hostedDigest(b, secret)).Scan(&subject)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrRejected
	}
	return subject, err
}

func (r *Repository) DisconnectHosted(ctx context.Context, b HostedBinding, secret string) error {
	if !b.valid() || b.Scope != lpbsidentity.HostedScopeRead || len(secret) != 43 {
		return ErrRejected
	}
	_, err := r.db.ExecContext(ctx, `UPDATE user_sessions SET revoked=TRUE,revoked_at=NOW(),revoked_reason='hosted_disconnect'
 WHERE refresh_token_hash=$1 AND auth_method='hosted_read' AND revoked=FALSE`, hostedDigest(b, secret))
	return err
}

// connectSession writes the machine's customer session, listed under label in
// Account security, in the consuming transaction. The refresh hash uses the ordinary website namespace so the
// machine can rotate it; the auth method keeps it out of consent and recent
// authentication. Its absolute limit counts from the consenting sign-in, so
// approval never extends the life of the website session that granted it.
func (r *Repository) connectSession(ctx context.Context, tx *sql.Tx, label, subject, consent string, session *HostedSession) error {
	var authenticatedAt time.Time
	err := tx.QueryRowContext(ctx, "SELECT authenticated_at FROM user_sessions WHERE id=$1 AND user_id=$2 AND "+liveConsent, consent, subject).Scan(&authenticatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRejected
	}
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	absolute := authenticatedAt.UTC().Add(r.connectAbsolute)
	expires := now.Add(r.connectIdle)
	if expires.After(absolute) {
		expires = absolute
	}
	if !expires.After(now) {
		return ErrRejected
	}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	token := hex.EncodeToString(nonce[:])
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_sessions
   (user_id,refresh_token_hash,auth_method,user_agent,authenticated_at,expires_at,absolute_expires_at)
   VALUES ($1,$2,'hosted_connect',$3,$4,$5,$6)`, subject, hashCode(token), label, authenticatedAt.UTC(), expires, absolute); err != nil {
		return err
	}
	session.RefreshToken, session.ExpiresAt = token, expires
	return nil
}
