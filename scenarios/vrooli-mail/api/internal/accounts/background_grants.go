package accounts

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

const BackgroundPrincipal = "vrooli-mail-background"
const BackgroundSyncOperation = "mail.sync.background"
const BackgroundNoticeOperation = "mail.reply.notify"

var ErrBackgroundGrant = errors.New("background authority unavailable")

type BackgroundGrantManager struct {
	DB       SendGrantDB
	Bindings BindingResolver
	Now      func() time.Time
}

// Grant records a specific independent owner's bounded consent. A replay of
// an ID cannot change its terms or revive it after revocation.
func (m BackgroundGrantManager) Grant(ctx context.Context, accountID, grantID string, sync, notice bool, expires time.Time) error {
	if m.DB == nil || m.Bindings == nil || m.Now == nil || !validConnectionID(accountID) || !validConnectionID(grantID) || (!sync && !notice) {
		return ErrBackgroundGrant
	}
	now := m.Now()
	if !expires.After(now) || expires.After(now.Add(30*24*time.Hour)) {
		return ErrBackgroundGrant
	}
	p, err := grantOwner(ctx, accountID, now, "mail.account.grant_background")
	if err != nil {
		return ErrBackgroundGrant
	}
	reader, err := authn.RequireCapability(ctx, "vrooli-mail:read")
	if err != nil || reader.Kind != p.Kind || reader.Subject != p.Subject || reader.Source != p.Source || reader.Issuer != p.Issuer || reader.OwnerSubject() != p.OwnerSubject() {
		return ErrBackgroundGrant
	}
	policy := BindingAwareGrants{Local: NewSQLGrantReader(m.DB), DB: m.DB, Bindings: m.Bindings}
	if allowed, e := policy.CanRead(ctx, p, accountID); e != nil || !allowed {
		return ErrBackgroundGrant
	}
	account, err := NewSQLRepository(m.DB).Get(ctx, accountID)
	if err != nil {
		return ErrBackgroundGrant
	}
	var owner, connection, binding string
	if err = m.DB.QueryRowContext(ctx, `SELECT owner_subject,connection_id,binding_id FROM mail_account_bindings WHERE account_id=?`, accountID).Scan(&owner, &connection, &binding); err != nil || owner != p.OwnerSubject() || binding != account.BindingID {
		return ErrBackgroundGrant
	}
	current, err := m.Bindings.Resolve(ctx, owner, connection, binding)
	if err != nil || current.OwnerSubject != owner || current.ConnectionID != connection || current.BindingID != binding || current.Provider != account.Provider || current.ProviderAccountID != account.ProviderAccountID || current.Address != account.Address {
		return ErrBackgroundGrant
	}
	tx, err := m.DB.BeginTx(ctx, nil)
	if err != nil {
		return ErrBackgroundGrant
	}
	defer tx.Rollback()
	now = m.Now()
	if !expires.After(now) {
		return ErrBackgroundGrant
	}
	if _, err = grantOwner(ctx, accountID, now, "mail.account.grant_background"); err != nil {
		return ErrBackgroundGrant
	}
	var present int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM mail_account_read_grants g JOIN mail_account_bindings b ON b.account_id=g.account_id JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id WHERE g.account_id=? AND g.actor_kind=? AND g.actor_source=? AND g.actor_issuer=? AND g.actor_subject=? AND g.expires_at_unix>=? AND g.expires_at_unix>? AND b.owner_subject=? AND b.connection_id=? AND b.binding_id=? AND a.provider=? AND a.provider_account_id=? AND a.address=?`, accountID, string(p.Kind), string(p.Source), p.Issuer, p.Subject, expires.Unix(), now.Unix(), owner, connection, binding, account.Provider, account.ProviderAccountID, account.Address).Scan(&present)
	if err != nil {
		return ErrBackgroundGrant
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO mail_background_grants (grant_id,account_id,owner_subject,binding_id,approver_kind,approver_source,approver_issuer,approver_subject,allow_sync,allow_notice,expires_at_unix) VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(grant_id) DO NOTHING`, grantID, accountID, owner, binding, string(p.Kind), string(p.Source), p.Issuer, p.Subject, sync, notice, expires.Unix())
	if err != nil {
		return ErrBackgroundGrant
	}
	var storedAccount, storedOwner, storedBinding, kind, source, issuer, subject string
	var storedSync, storedNotice, revoked int
	var expiry int64
	err = tx.QueryRowContext(ctx, `SELECT account_id,owner_subject,binding_id,approver_kind,approver_source,approver_issuer,approver_subject,allow_sync,allow_notice,expires_at_unix,revoked FROM mail_background_grants WHERE grant_id=?`, grantID).Scan(&storedAccount, &storedOwner, &storedBinding, &kind, &source, &issuer, &subject, &storedSync, &storedNotice, &expiry, &revoked)
	if err != nil || storedAccount != accountID || storedOwner != owner || storedBinding != binding || kind != string(p.Kind) || source != string(p.Source) || issuer != p.Issuer || subject != p.Subject || (storedSync == 1) != sync || (storedNotice == 1) != notice || expiry != expires.Unix() || revoked != 0 {
		return ErrBackgroundGrant
	}
	if tx.Commit() != nil {
		return ErrBackgroundGrant
	}
	return nil
}

// Revoke closes all background grants for the owner's account, including
// grants with older IDs; it does not require an active provider binding.
func (m BackgroundGrantManager) Revoke(ctx context.Context, accountID string) error {
	if m.DB == nil || m.Now == nil || !validConnectionID(accountID) {
		return ErrBackgroundGrant
	}
	p, err := grantOwner(ctx, accountID, m.Now(), "mail.account.revoke_background")
	if err != nil {
		return ErrBackgroundGrant
	}
	_, err = m.DB.ExecContext(ctx, `UPDATE mail_background_grants SET revoked=1 WHERE account_id=? AND owner_subject=? AND EXISTS (SELECT 1 FROM mail_account_bindings WHERE account_id=? AND owner_subject=?)`, accountID, p.OwnerSubject(), accountID, p.OwnerSubject())
	if err != nil {
		return ErrBackgroundGrant
	}
	return nil
}

type BackgroundScope struct{ OwnerSubject, AccountID, BindingID string }

// CheckCommit fences a previously authorized operation against local grant,
// read authority and binding changes in the same transaction as its writes.
// The caller must also use Authorize to check the live provider binding before
// external effects; this local check cannot establish that remote state.
func (m BackgroundGrantManager) CheckCommit(ctx context.Context, tx *sql.Tx, grantID, operation string, scope BackgroundScope) error {
	if tx == nil || m.Now == nil || !validConnectionID(grantID) || !validConnectionID(scope.AccountID) || !validConnectionID(scope.BindingID) || scope.OwnerSubject == "" || (operation != BackgroundSyncOperation && operation != BackgroundNoticeOperation) {
		return ErrBackgroundGrant
	}
	service, err := authn.RequireCapability(ctx, "vrooli-mail:write")
	if err != nil || !service.IsVerified() || service.Kind != identity.ActorService || service.Source != identity.SourceScenarioAuthenticator || service.Subject != BackgroundPrincipal || (!service.ExpiresAt.IsZero() && !m.Now().Before(service.ExpiresAt)) {
		return ErrBackgroundGrant
	}
	var found int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM mail_background_grants g JOIN mail_account_bindings b ON b.account_id=g.account_id AND b.owner_subject=g.owner_subject AND b.binding_id=g.binding_id JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id JOIN mail_account_read_grants r ON r.account_id=g.account_id AND r.actor_kind=g.approver_kind AND r.actor_source=g.approver_source AND r.actor_issuer=g.approver_issuer AND r.actor_subject=g.approver_subject WHERE g.grant_id=? AND g.owner_subject=? AND g.account_id=? AND g.binding_id=? AND g.revoked=0 AND g.expires_at_unix>? AND r.expires_at_unix>? AND ((?=? AND g.allow_sync=1) OR (?=? AND g.allow_notice=1))`, grantID, scope.OwnerSubject, scope.AccountID, scope.BindingID, m.Now().Unix(), m.Now().Unix(), operation, BackgroundSyncOperation, operation, BackgroundNoticeOperation).Scan(&found)
	if err != nil || (!service.ExpiresAt.IsZero() && !m.Now().Before(service.ExpiresAt)) {
		return ErrBackgroundGrant
	}
	return nil
}

// Authorize consumes only a verified service principal installed by trusted
// authentication and checks the exact grant, current owner read grant and live
// Hub binding. Callers must recheck immediately before protected effects.
func (m BackgroundGrantManager) Authorize(ctx context.Context, grantID, operation string) (BackgroundScope, error) {
	if m.DB == nil || m.Bindings == nil || m.Now == nil || !validConnectionID(grantID) || (operation != BackgroundSyncOperation && operation != BackgroundNoticeOperation) {
		return BackgroundScope{}, ErrBackgroundGrant
	}
	service, err := authn.RequireCapability(ctx, "vrooli-mail:write")
	if err != nil || !service.IsVerified() || service.Kind != identity.ActorService || service.Source != identity.SourceScenarioAuthenticator || service.Subject != BackgroundPrincipal || (!service.ExpiresAt.IsZero() && !m.Now().Before(service.ExpiresAt)) {
		return BackgroundScope{}, ErrBackgroundGrant
	}
	var scope BackgroundScope
	var connection, provider, providerID, address string
	var expiry int64
	var sync, notice int
	query := `SELECT g.owner_subject,g.account_id,g.binding_id,b.connection_id,a.provider,a.provider_account_id,a.address,g.expires_at_unix,g.allow_sync,g.allow_notice FROM mail_background_grants g JOIN mail_account_bindings b ON b.account_id=g.account_id AND b.owner_subject=g.owner_subject AND b.binding_id=g.binding_id JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id JOIN mail_account_read_grants r ON r.account_id=g.account_id AND r.actor_kind=g.approver_kind AND r.actor_source=g.approver_source AND r.actor_issuer=g.approver_issuer AND r.actor_subject=g.approver_subject WHERE g.grant_id=? AND g.revoked=0 AND g.expires_at_unix>? AND r.expires_at_unix>?`
	err = m.DB.QueryRowContext(ctx, query, grantID, m.Now().Unix(), m.Now().Unix()).Scan(&scope.OwnerSubject, &scope.AccountID, &scope.BindingID, &connection, &provider, &providerID, &address, &expiry, &sync, &notice)
	if err != nil {
		return BackgroundScope{}, ErrBackgroundGrant
	}
	operations := []string{}
	if sync == 1 {
		operations = append(operations, BackgroundSyncOperation)
	}
	if notice == 1 {
		operations = append(operations, BackgroundNoticeOperation)
	}
	grant := identity.OperationGrant{ID: grantID, Policy: "mail.background", Approver: scope.OwnerSubject, Operations: operations, Targets: []string{"vrooli-mail:account/" + scope.AccountID}, ExpiresAt: time.Unix(expiry, 0)}
	if authn.AuthorizeStandingGrant(&grant, authn.StandingGrantLimits{}, authn.StandingGrantUsage{}, operation, "vrooli-mail:account/"+scope.AccountID, m.Now()) != nil {
		return BackgroundScope{}, ErrBackgroundGrant
	}
	current, err := m.Bindings.Resolve(ctx, scope.OwnerSubject, connection, scope.BindingID)
	if err != nil || current.OwnerSubject != scope.OwnerSubject || current.ConnectionID != connection || current.BindingID != scope.BindingID || current.Provider != provider || current.ProviderAccountID != providerID || current.Address != address {
		return BackgroundScope{}, ErrBackgroundGrant
	}
	var check int
	err = m.DB.QueryRowContext(ctx, `SELECT 1 FROM mail_background_grants g JOIN mail_account_bindings b ON b.account_id=g.account_id AND b.owner_subject=g.owner_subject AND b.binding_id=g.binding_id JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id JOIN mail_account_read_grants r ON r.account_id=g.account_id AND r.actor_kind=g.approver_kind AND r.actor_source=g.approver_source AND r.actor_issuer=g.approver_issuer AND r.actor_subject=g.approver_subject WHERE g.grant_id=? AND g.owner_subject=? AND g.account_id=? AND g.binding_id=? AND b.connection_id=? AND a.provider=? AND a.provider_account_id=? AND a.address=? AND g.allow_sync=? AND g.allow_notice=? AND g.expires_at_unix=? AND g.revoked=0 AND g.expires_at_unix>? AND r.expires_at_unix>?`, grantID, scope.OwnerSubject, scope.AccountID, scope.BindingID, connection, provider, providerID, address, sync, notice, expiry, m.Now().Unix(), m.Now().Unix()).Scan(&check)
	if errors.Is(err, sql.ErrNoRows) || err != nil || (!service.ExpiresAt.IsZero() && !m.Now().Before(service.ExpiresAt)) {
		return BackgroundScope{}, ErrBackgroundGrant
	}
	return scope, nil
}
