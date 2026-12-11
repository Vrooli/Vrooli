package replyawait

import (
	"context"
	"encoding/hex"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/communication"
)

const ManagerPrincipal = "agent-manager-mail-waiter"
const ManagerScope = "vrooli-mail:reply-wait"

type managerFollowUps interface {
	GetForReplyWait(context.Context, string, string, string, string, communication.ReplyWaitAuthority) (communication.FollowUp, error)
}

type waitScope struct {
	accounts.BackgroundScope
	connection, provider, providerAccount, address, command, authorizationID string
	expiry                                                                   int64
}

// managerScope checks the trusted service identity and the exact original
// agent grant. The run ID is supplied by Agent Manager's registry, not by the
// parked agent as a claim of authority.
func (s Service) managerScope(ctx context.Context, handle, run string) (waitScope, error) {
	if s.DB == nil || s.Bindings == nil || s.Now == nil || len(handle) != 64 || !validID(run, 256) {
		return waitScope{}, ErrUnavailable
	}
	if _, err := hex.DecodeString(handle); err != nil {
		return waitScope{}, ErrUnavailable
	}
	service, err := authn.RequireCapability(ctx, ManagerScope)
	if err != nil || !service.IsVerified() || service.Kind != identity.ActorService || service.Source != identity.SourceScenarioAuthenticator || service.Subject != ManagerPrincipal || service.ExpiresAt.IsZero() || !s.Now().Before(service.ExpiresAt) {
		return waitScope{}, ErrUnavailable
	}
	broadRead, err := s.broadRead(ctx)
	if err != nil {
		return waitScope{}, ErrUnavailable
	}
	read := func() (waitScope, error) {
		var w waitScope
		err := s.DB.QueryRowContext(ctx, `SELECT w.owner_subject,w.account_id,w.binding_id,b.connection_id,a.provider,a.provider_account_id,a.address,w.command_id,w.expires_at_unix,COALESCE(x.authorization_id,'') FROM mail_reply_waits w JOIN mail_account_bindings b ON b.account_id=w.account_id AND b.owner_subject=w.owner_subject AND b.binding_id=w.binding_id JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id LEFT JOIN mail_reply_wait_authorizations x ON x.handle=w.handle WHERE w.handle=? AND w.agent_run_id=? AND w.expires_at_unix>? AND (? OR x.authorization_id IS NOT NULL)`, handle, run, s.Now().Unix(), broadRead).Scan(&w.OwnerSubject, &w.AccountID, &w.BindingID, &w.connection, &w.provider, &w.providerAccount, &w.address, &w.command, &w.expiry, &w.authorizationID)
		return w, err
	}
	w, err := read()
	if err != nil {
		return waitScope{}, ErrUnavailable
	}
	if !broadRead && w.authorizationID != "" && (s.Authorizations == nil || !s.Authorizations.Active(ctx, w.authorizationID)) {
		return waitScope{}, ErrUnavailable
	}
	b, err := s.Bindings.Resolve(ctx, w.OwnerSubject, w.connection, w.BindingID)
	if err != nil || b.OwnerSubject != w.OwnerSubject || b.ConnectionID != w.connection || b.BindingID != w.BindingID || b.Provider != w.provider || b.ProviderAccountID != w.providerAccount || b.Address != w.address {
		return waitScope{}, ErrUnavailable
	}
	again, err := read()
	currentBroad, settingErr := s.broadRead(ctx)
	if err != nil || settingErr != nil || again != w || !s.Now().Before(service.ExpiresAt) || (!currentBroad && (w.authorizationID == "" || s.Authorizations == nil || !s.Authorizations.Active(ctx, w.authorizationID))) {
		return waitScope{}, ErrUnavailable
	}
	return w, nil
}

func (s Service) AuthorizeWait(ctx context.Context, handle, run string) (accounts.BackgroundScope, error) {
	w, err := s.managerScope(ctx, handle, run)
	if err != nil {
		return accounts.BackgroundScope{}, ErrUnavailable
	}
	return w.BackgroundScope, nil
}

// StatusForRun exposes only a count, never message content, and rechecks the
// immutable reviewed assignment and current authority around the read.
func (s Service) StatusForRun(ctx context.Context, handle, run string) (Wait, error) {
	reader, ok := s.FollowUps.(managerFollowUps)
	if !ok {
		return Wait{}, ErrUnavailable
	}
	w, err := s.managerScope(ctx, handle, run)
	if err != nil {
		return Wait{}, ErrUnavailable
	}
	follow, err := reader.GetForReplyWait(ctx, w.AccountID, w.command, handle, run, s)
	if err != nil || follow.AgentRunID != run {
		return Wait{}, ErrUnavailable
	}
	var count int64
	err = s.DB.QueryRowContext(ctx, `SELECT count(*) FROM mail_reply_candidates WHERE owner_subject=? AND account_id=? AND command_id=? AND active=1`, w.OwnerSubject, w.AccountID, w.command).Scan(&count)
	if err != nil {
		return Wait{}, ErrUnavailable
	}
	again, err := reader.GetForReplyWait(ctx, w.AccountID, w.command, handle, run, s)
	if err != nil || again != follow {
		return Wait{}, ErrUnavailable
	}
	last, err := s.managerScope(ctx, handle, run)
	if err != nil || last != w {
		return Wait{}, ErrUnavailable
	}
	return Wait{Handle: handle, ExpiresAt: time.Unix(w.expiry, 0), PossibleReplyCount: count}, nil
}
