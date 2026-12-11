package contentaccess

import (
	"context"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

// DelegateRead grants one verified Agent Manager run access to one document.
// The human must currently hold the document grant, and the delegated grant
// cannot outlive it. The agent still needs its own operation grant at read time.
func (g SQLGrants) DelegateRead(ctx context.Context, id, runID string, expires time.Time) error {
	if g.DB == nil || g.Now == nil || id == "" || len(id) > 256 || runID == "" || len(runID) > 256 || strings.TrimSpace(runID) != runID || strings.ContainsAny(runID, "\x00\r\n") {
		return ErrUnavailable
	}
	now := g.Now()
	if !expires.After(now) || expires.After(now.Add(366*24*time.Hour)) {
		return ErrUnavailable
	}
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !p.IsHuman() || !p.IsVerified() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || strings.TrimSpace(p.OwnerSubject()) == "" || (!p.ExpiresAt.IsZero() && !now.Before(p.ExpiresAt)) {
		return ErrUnavailable
	}
	actual, err := authn.RequireOperation(ctx, "document-manager:write", "document.original.delegate", "document-manager:document/"+id)
	if err != nil || actual.Subject != p.Subject || actual.Source != p.Source || actual.Issuer != p.Issuer || actual.OwnerSubject() != p.OwnerSubject() {
		return ErrUnavailable
	}
	// The conditional SELECT closes the check/insert race against revocation.
	result, err := g.DB.ExecContext(ctx, `INSERT INTO document_content_delegations (document_id,owner_subject,agent_run_id,grantor_kind,grantor_source,grantor_issuer,grantor_subject,expires_at_unix)
        SELECT document_id,owner_subject,?,actor_kind,actor_source,actor_issuer,actor_subject,? FROM document_content_grants
        WHERE document_id=? AND owner_subject=? AND actor_kind=? AND actor_source=? AND actor_issuer=? AND actor_subject=? AND expires_at_unix>=? AND expires_at_unix>?
        ON CONFLICT (document_id,owner_subject,agent_run_id,grantor_kind,grantor_source,grantor_issuer,grantor_subject)
        DO UPDATE SET expires_at_unix=excluded.expires_at_unix
        WHERE document_content_delegations.expires_at_unix=excluded.expires_at_unix`, runID, expires.Unix(), id, p.OwnerSubject(), string(p.Kind), string(p.Source), p.Issuer, p.Subject, expires.Unix(), g.Now().Unix())
	if err != nil {
		return ErrUnavailable
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return ErrUnavailable
	}
	return nil
}

// RevokeRead lets the granting human revoke a particular agent's document grant.
func (g SQLGrants) RevokeRead(ctx context.Context, id, runID string) error {
	if g.DB == nil || g.Now == nil || id == "" || len(id) > 256 || runID == "" || len(runID) > 256 {
		return ErrUnavailable
	}
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !p.IsVerified() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || strings.TrimSpace(p.OwnerSubject()) == "" || (!p.ExpiresAt.IsZero() && !g.Now().Before(p.ExpiresAt)) {
		return ErrUnavailable
	}
	actual, err := authn.RequireOperation(ctx, "document-manager:write", "document.original.delegate", "document-manager:document/"+id)
	if err != nil || actual.Subject != p.Subject || actual.Source != p.Source || actual.Issuer != p.Issuer || actual.OwnerSubject() != p.OwnerSubject() {
		return ErrUnavailable
	}
	_, err = g.DB.ExecContext(ctx, `DELETE FROM document_content_delegations WHERE document_id=? AND owner_subject=? AND agent_run_id=? AND grantor_kind=? AND grantor_source=? AND grantor_issuer=? AND grantor_subject=?`, id, p.OwnerSubject(), runID, string(p.Kind), string(p.Source), p.Issuer, p.Subject)
	if err != nil {
		return ErrUnavailable
	}
	return nil
}
