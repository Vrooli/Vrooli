package replycapture

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/communication"
	"vrooli-mail/internal/gmail"
)

type NoticeDB interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}
type FollowUpReader interface {
	Get(context.Context, string, string) (communication.FollowUp, error)
}
type NoticeSender interface {
	SendPossibleReply(context.Context, string, string, time.Time) (string, error)
}

// Notifier sends only a generic possible-reply notice to the verified account
// owner when that destination was part of the approved follow-up terms.
type Notifier struct {
	DB        NoticeDB
	FollowUps FollowUpReader
	Sender    NoticeSender
	Now       func() time.Time
}

type deferredNotice struct {
	command, message string
	err              error
}

func (e deferredNotice) Error() string { return e.err.Error() }
func (e deferredNotice) Unwrap() error { return e.err }

func (n Notifier) Process(ctx context.Context, scope communication.ProposalScope, budget int) error {
	if n.DB == nil || n.FollowUps == nil || n.Sender == nil || n.Now == nil || scope.OwnerSubject == "" || scope.AccountID == "" || budget < 1 || budget > 20 {
		return errors.New("reply notification unavailable")
	}
	p, ok := identity.PrincipalFromContext(ctx)
	if !ok || !p.IsVerified() || p.OwnerSubject() != scope.OwnerSubject || (!p.ExpiresAt.IsZero() && !n.Now().Before(p.ExpiresAt)) {
		return errors.New("reply notification unavailable")
	}
	return n.process(ctx, scope, budget, func(context.Context) error { return nil })
}

type backgroundFollowUps interface {
	GetForBackground(context.Context, string, string, string, communication.BackgroundNoticeAuthority) (communication.FollowUp, error)
}
type backgroundFollowUpAdapter struct {
	reader    backgroundFollowUps
	grant     string
	authority communication.BackgroundNoticeAuthority
}

func (a backgroundFollowUpAdapter) Get(ctx context.Context, account, command string) (communication.FollowUp, error) {
	return a.reader.GetForBackground(ctx, account, command, a.grant, a.authority)
}

// ProcessBackground uses the service identity and separate standing notice
// grant; approved per-message notification terms still control each notice.
func (n Notifier) ProcessBackground(ctx context.Context, grantID string, authority communication.BackgroundNoticeAuthority, budget int) error {
	reader, ok := n.FollowUps.(backgroundFollowUps)
	if !ok || authority == nil || n.DB == nil || n.Sender == nil || n.Now == nil || budget < 1 || budget > 20 {
		return errors.New("reply notification unavailable")
	}
	scope, err := authority.Authorize(ctx, grantID, accounts.BackgroundNoticeOperation)
	if err != nil {
		return errors.New("reply notification unavailable")
	}
	check := func(ctx context.Context) error {
		current, err := authority.Authorize(ctx, grantID, accounts.BackgroundNoticeOperation)
		if err != nil || current != scope {
			return errors.New("reply notification unavailable")
		}
		return nil
	}
	n.FollowUps = backgroundFollowUpAdapter{reader: reader, grant: grantID, authority: authority}
	return n.process(ctx, communication.ProposalScope{OwnerSubject: scope.OwnerSubject, AccountID: scope.AccountID}, budget, check)
}

func (n Notifier) process(ctx context.Context, scope communication.ProposalScope, budget int, check func(context.Context) error) error {
	var failures []error
	for i := 0; i < budget; i++ {
		if err := check(ctx); err != nil {
			return err
		}
		found, err := n.step(ctx, scope, check)
		if err != nil {
			var deferred deferredNotice
			if !errors.As(err, &deferred) {
				return errors.Join(append(failures, err)...)
			}
			_, e := n.DB.ExecContext(ctx, `INSERT INTO mail_reply_notice_retries (owner_subject,account_id,command_id,provider_message_id,retry_after_unix_ms) VALUES (?,?,?,?,?) ON CONFLICT(owner_subject,account_id,command_id,provider_message_id) DO UPDATE SET retry_after_unix_ms=excluded.retry_after_unix_ms`, scope.OwnerSubject, scope.AccountID, deferred.command, deferred.message, n.Now().Add(time.Minute).UnixMilli())
			if e != nil {
				return errors.Join(append(failures, err, e)...)
			}
			failures = append(failures, err)
			continue
		}
		if !found {
			return errors.Join(failures...)
		}
	}
	return errors.Join(failures...)
}

func (n Notifier) step(ctx context.Context, scope communication.ProposalScope, check func(context.Context) error) (bool, error) {
	var command, id, thread string
	var payload []byte
	err := n.DB.QueryRowContext(ctx, `SELECT c.command_id,c.provider_message_id,m.provider_thread_id,m.payload_json FROM mail_reply_candidates c JOIN mail_captured_messages m ON m.account_id=c.account_id AND m.provider_message_id=c.provider_message_id LEFT JOIN mail_reply_notice_retries r ON r.owner_subject=c.owner_subject AND r.account_id=c.account_id AND r.command_id=c.command_id AND r.provider_message_id=c.provider_message_id WHERE c.owner_subject=? AND c.account_id=? AND c.active=1 AND c.notified_unix_ms=0 AND (r.command_id IS NULL OR r.retry_after_unix_ms<=?) ORDER BY c.observed_unix_ms,c.command_id,c.provider_message_id LIMIT 1`, scope.OwnerSubject, scope.AccountID, n.Now().UnixMilli()).Scan(&command, &id, &thread, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	follow, err := n.FollowUps.Get(ctx, scope.AccountID, command)
	if err != nil {
		return false, err
	}
	var message gmail.Message
	if len(payload) > 40<<20 || json.Unmarshal(payload, &message) != nil || message.ID != id || message.ThreadID != thread || thread != follow.ThreadID || !gmail.PossibleReplyTo(message, follow.InternetMessageID) {
		return false, deferredNotice{command, id, errors.New("reply candidate changed")}
	}
	if !follow.NotifyAccountOwner {
		_, err = n.DB.ExecContext(ctx, `UPDATE mail_reply_candidates SET notified_unix_ms=-1 WHERE owner_subject=? AND account_id=? AND command_id=? AND provider_message_id=? AND active=1 AND notified_unix_ms=0`, scope.OwnerSubject, scope.AccountID, command, id)
		if err == nil {
			_, err = n.DB.ExecContext(ctx, `DELETE FROM mail_reply_notice_retries WHERE owner_subject=? AND account_id=? AND command_id=? AND provider_message_id=?`, scope.OwnerSubject, scope.AccountID, command, id)
		}
		return true, err
	}
	encoded, _ := json.Marshal([]string{scope.OwnerSubject, scope.AccountID, command, id})
	sum := sha256.Sum256(encoded)
	key := "reply-" + hex.EncodeToString(sum[:])
	expiry := n.Now().UTC().Add(23 * time.Hour).UnixMilli()
	_, err = n.DB.ExecContext(ctx, `INSERT INTO mail_reply_notices (owner_subject,account_id,command_id,provider_message_id,notice_key,expires_unix_ms) SELECT owner_subject,account_id,command_id,provider_message_id,?,? FROM mail_reply_candidates WHERE owner_subject=? AND account_id=? AND command_id=? AND provider_message_id=? AND active=1 AND notified_unix_ms=0 ON CONFLICT(owner_subject,account_id,command_id,provider_message_id) DO NOTHING`, key, expiry, scope.OwnerSubject, scope.AccountID, command, id)
	if err != nil {
		return false, err
	}
	var storedKey, notification string
	err = n.DB.QueryRowContext(ctx, `SELECT notice_key,expires_unix_ms,notification_id FROM mail_reply_notices WHERE owner_subject=? AND account_id=? AND command_id=? AND provider_message_id=?`, scope.OwnerSubject, scope.AccountID, command, id).Scan(&storedKey, &expiry, &notification)
	if err != nil || (storedKey != key && storedKey != key+"-"+strconv.FormatInt(expiry, 10)) {
		return false, errors.New("reply notice unavailable")
	}
	if notification == "" {
		var active int
		if err = n.DB.QueryRowContext(ctx, `SELECT active FROM mail_reply_candidates WHERE owner_subject=? AND account_id=? AND command_id=? AND provider_message_id=?`, scope.OwnerSubject, scope.AccountID, command, id).Scan(&active); err != nil || active != 1 {
			return false, errors.New("reply candidate changed")
		}
		current, e := n.FollowUps.Get(ctx, scope.AccountID, command)
		if e != nil || current != follow {
			return false, errors.New("reply authority or follow-up changed")
		}
		if err = check(ctx); err != nil {
			return false, err
		}
		notification, err = n.Sender.SendPossibleReply(ctx, scope.OwnerSubject, storedKey, time.UnixMilli(expiry))
		if errors.Is(err, ErrExpiredNoticeAbsent) && !n.Now().Before(time.UnixMilli(expiry)) {
			newExpiry := n.Now().UTC().Add(23 * time.Hour).UnixMilli()
			newKey := key + "-" + strconv.FormatInt(newExpiry, 10)
			_, e := n.DB.ExecContext(ctx, `UPDATE mail_reply_notices SET notice_key=?,expires_unix_ms=? WHERE owner_subject=? AND account_id=? AND command_id=? AND provider_message_id=? AND notice_key=? AND expires_unix_ms=? AND notification_id=''`, newKey, newExpiry, scope.OwnerSubject, scope.AccountID, command, id, storedKey, expiry)
			if e != nil {
				return false, e
			}
			return false, deferredNotice{command, id, errors.New("expired reply notice renewed")}
		}
		if err != nil || notification == "" {
			return false, deferredNotice{command, id, errors.New("reply notice outcome unavailable")}
		}
		result, e := n.DB.ExecContext(ctx, `UPDATE mail_reply_notices SET notification_id=? WHERE owner_subject=? AND account_id=? AND command_id=? AND provider_message_id=? AND (notification_id='' OR notification_id=?)`, notification, scope.OwnerSubject, scope.AccountID, command, id, notification)
		err = e
		if err != nil {
			return false, err
		}
		if count, e := result.RowsAffected(); e != nil || count != 1 {
			return false, errors.New("reply notice receipt conflict")
		}
	}
	_, err = n.DB.ExecContext(ctx, `UPDATE mail_reply_candidates SET notified_unix_ms=? WHERE owner_subject=? AND account_id=? AND command_id=? AND provider_message_id=? AND notified_unix_ms=0`, n.Now().UnixMilli(), scope.OwnerSubject, scope.AccountID, command, id)
	if err == nil {
		_, err = n.DB.ExecContext(ctx, `DELETE FROM mail_reply_notice_retries WHERE owner_subject=? AND account_id=? AND command_id=? AND provider_message_id=?`, scope.OwnerSubject, scope.AccountID, command, id)
	}
	return true, err
}
