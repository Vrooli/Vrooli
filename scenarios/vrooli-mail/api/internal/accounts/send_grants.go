package accounts

import (
	"context"
	"database/sql"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

var ErrSendGrant = errors.New("send grant unavailable")

type SendGrantDB interface {
	SQLExecutor
	TransactionDB
}
type PrimarySenderVerifier interface {
	PrimarySender(context.Context, string) (string, error)
}
type PrimarySenderVerifierFunc func(context.Context, string) (string, error)

func (f PrimarySenderVerifierFunc) PrimarySender(ctx context.Context, binding string) (string, error) {
	return f(ctx, binding)
}

type SendGrantManager struct {
	DB       SendGrantDB
	Bindings BindingResolver
	Verifier PrimarySenderVerifier
	Now      func() time.Time
}

// Grant explicitly authorizes the independent human or one named agent run.
// The Gmail primary address is verified through the provider, while the Hub
// binding separately attests the owner, account and Gmail send scope.
func (m SendGrantManager) Grant(ctx context.Context, accountID, confirmedAddress, agentRun string, expires time.Time) error {
	if m.DB == nil || m.Bindings == nil || m.Verifier == nil || m.Now == nil || !validConnectionID(accountID) || !validGrantRun(agentRun) {
		return ErrSendGrant
	}
	now := m.Now()
	if !expires.After(now) || expires.After(now.Add(30*24*time.Hour)) {
		return ErrSendGrant
	}
	p, err := m.owner(ctx, accountID, now)
	if err != nil {
		return ErrSendGrant
	}
	policy := BindingAwareGrants{Local: NewSQLGrantReader(m.DB), DB: m.DB, Bindings: m.Bindings}
	allowed, err := policy.CanRead(ctx, p, accountID)
	if err != nil || !allowed {
		return ErrSendGrant
	}
	account, err := NewSQLRepository(m.DB).Get(ctx, accountID)
	if err != nil || account.Provider != "gmail" || account.ID != accountID || account.Address != confirmedAddress {
		return ErrSendGrant
	}
	parsed, err := mail.ParseAddress(confirmedAddress)
	if err != nil || parsed.Address != confirmedAddress {
		return ErrSendGrant
	}
	var owner, connection, binding string
	if err = m.DB.QueryRowContext(ctx, `SELECT owner_subject,connection_id,binding_id FROM mail_account_bindings WHERE account_id=?`, accountID).Scan(&owner, &connection, &binding); err != nil || owner != p.OwnerSubject() || binding != account.BindingID {
		return ErrSendGrant
	}
	current, err := m.Bindings.Resolve(ctx, owner, connection, binding)
	if err != nil || !validSendBinding(current, owner, connection, account) {
		return ErrSendGrant
	}
	verified, err := m.Verifier.PrimarySender(ctx, binding)
	if err != nil || !strings.EqualFold(verified, confirmedAddress) {
		return ErrSendGrant
	}
	currentAgain, err := m.Bindings.Resolve(ctx, owner, connection, binding)
	if err != nil || currentAgain != current || !validSendBinding(currentAgain, owner, connection, account) {
		return ErrSendGrant
	}
	actorKind, actorSource, actorIssuer, actorSubject := string(p.Kind), string(p.Source), p.Issuer, p.Subject
	if agentRun != "" {
		actorKind = string(identity.ActorAgent)
		actorSource = string(identity.SourceAgentProvenance)
		actorIssuer = ""
		actorSubject = agentRun
	}
	attestationExpiry := now.Add(24 * time.Hour)
	if expires.Before(attestationExpiry) {
		attestationExpiry = expires
	}
	tx, err := m.DB.BeginTx(ctx, nil)
	if err != nil {
		return ErrSendGrant
	}
	defer tx.Rollback()
	// Rebind removes grants and aliases in the same database transaction.
	var liveOwner, liveConnection, liveBinding string
	if err = tx.QueryRowContext(ctx, `SELECT owner_subject,connection_id,binding_id FROM mail_account_bindings WHERE account_id=?`, accountID).Scan(&liveOwner, &liveConnection, &liveBinding); err != nil || liveOwner != owner || liveConnection != connection || liveBinding != binding {
		return ErrSendGrant
	}
	latest, err := scanAccount(tx.QueryRowContext(ctx, `SELECT id,provider,provider_account_id,binding_id,display_name,address FROM mail_accounts WHERE id=?`, accountID))
	if err != nil || latest != account {
		return ErrSendGrant
	}
	now = m.Now()
	if !expires.After(now) || !attestationExpiry.After(now) {
		return ErrSendGrant
	}
	if _, err = m.owner(ctx, accountID, now); err != nil {
		return ErrSendGrant
	}
	var currentReadGrant int
	if err = tx.QueryRowContext(ctx, `SELECT 1 FROM mail_account_read_grants WHERE account_id=? AND actor_kind=? AND actor_source=? AND actor_issuer=? AND actor_subject=? AND expires_at_unix>?`, accountID, string(p.Kind), string(p.Source), p.Issuer, p.Subject, now.Unix()).Scan(&currentReadGrant); err != nil {
		return ErrSendGrant
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO mail_account_send_grants (account_id,owner_subject,actor_kind,actor_source,actor_issuer,actor_subject,expires_at_unix) VALUES (?,?,?,?,?,?,?) ON CONFLICT (account_id,owner_subject,actor_kind,actor_source,actor_issuer,actor_subject) DO UPDATE SET expires_at_unix=excluded.expires_at_unix WHERE mail_account_send_grants.expires_at_unix=excluded.expires_at_unix`, accountID, owner, actorKind, actorSource, actorIssuer, actorSubject, expires.Unix())
	if err != nil {
		return ErrSendGrant
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return ErrSendGrant
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO mail_verified_sender_aliases (account_id,binding_id,address,verified_at_unix,expires_at_unix) VALUES (?,?,?,?,?) ON CONFLICT (account_id,binding_id,address) DO UPDATE SET verified_at_unix=excluded.verified_at_unix,expires_at_unix=excluded.expires_at_unix`, accountID, binding, account.Address, now.Unix(), attestationExpiry.Unix()); err != nil {
		return ErrSendGrant
	}
	if err = tx.Commit(); err != nil {
		return ErrSendGrant
	}
	return nil
}
func validSendBinding(b Binding, owner, connection string, a Account) bool {
	return b.OwnerSubject == owner && b.ConnectionID == connection && b.BindingID == a.BindingID && b.Provider == a.Provider && b.ProviderAccountID == a.ProviderAccountID && b.Address == a.Address && b.SendEnabled
}
func validGrantRun(run string) bool {
	if run == "" {
		return true
	}
	if len(run) > 256 || strings.TrimSpace(run) != run {
		return false
	}
	for _, c := range run {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
func (m SendGrantManager) owner(ctx context.Context, accountID string, now time.Time) (identity.Principal, error) {
	return grantOwner(ctx, accountID, now, "mail.account.grant_send")
}
func grantOwner(ctx context.Context, accountID string, now time.Time, operation string) (identity.Principal, error) {
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !p.IsHuman() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || strings.TrimSpace(p.OwnerSubject()) == "" || (!p.ExpiresAt.IsZero() && !now.Before(p.ExpiresAt)) {
		return identity.Principal{}, ErrSendGrant
	}
	actual, err := authn.RequireOperation(ctx, "vrooli-mail:write", operation, "vrooli-mail:account/"+accountID)
	if err != nil || !actual.IsHuman() || actual.Subject != p.Subject || actual.Source != p.Source || actual.Issuer != p.Issuer || actual.OwnerSubject() != p.OwnerSubject() {
		return identity.Principal{}, ErrSendGrant
	}
	return p, nil
}

// Revoke removes only the specified actor's send grant within the owner's account.
func (m SendGrantManager) Revoke(ctx context.Context, accountID, agentRun string) error {
	if m.DB == nil || m.Now == nil || !validConnectionID(accountID) || !validGrantRun(agentRun) {
		return ErrSendGrant
	}
	p, err := m.owner(ctx, accountID, m.Now())
	if err != nil {
		return ErrSendGrant
	}
	kind, source, issuer, subject := string(p.Kind), string(p.Source), p.Issuer, p.Subject
	if agentRun != "" {
		kind, source, issuer, subject = string(identity.ActorAgent), string(identity.SourceAgentProvenance), "", agentRun
	}
	_, err = m.DB.ExecContext(ctx, `DELETE FROM mail_account_send_grants WHERE account_id=? AND owner_subject=? AND actor_kind=? AND actor_source=? AND actor_issuer=? AND actor_subject=? AND EXISTS (SELECT 1 FROM mail_account_bindings WHERE account_id=? AND owner_subject=?)`, accountID, p.OwnerSubject(), kind, source, issuer, subject, accountID, p.OwnerSubject())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ErrSendGrant
	}
	return nil
}
