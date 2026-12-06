package replycapture

import (
	"context"
	"errors"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/communication"
)

type BackgroundNoticeProcessor interface {
	ProcessBackground(context.Context, string, communication.BackgroundNoticeAuthority, int) error
}

// NoticeWorker rotates through grants with pending possible replies. Every
// dispatch is separately authorized and checked against the approved plan.
type NoticeWorker struct {
	DB        PendingDB
	Processor BackgroundNoticeProcessor
	Authority communication.BackgroundNoticeAuthority
	Principal func(context.Context) (identity.Principal, error)
	Now       func() time.Time
	Interval  time.Duration
	OnError   func(error)
}

func (w NoticeWorker) cycle(ctx context.Context, after string) (string, error) {
	if w.DB == nil || w.Processor == nil || w.Authority == nil || w.Principal == nil || w.Now == nil {
		return after, errors.New("background notice worker unavailable")
	}
	rows, err := w.DB.QueryContext(ctx, `SELECT g.grant_id FROM mail_background_grants g WHERE g.grant_id>? AND g.revoked=0 AND g.allow_notice=1 AND g.expires_at_unix>? AND EXISTS (SELECT 1 FROM mail_reply_candidates c LEFT JOIN mail_reply_notice_retries r ON r.owner_subject=c.owner_subject AND r.account_id=c.account_id AND r.command_id=c.command_id AND r.provider_message_id=c.provider_message_id WHERE c.owner_subject=g.owner_subject AND c.account_id=g.account_id AND c.active=1 AND c.notified_unix_ms=0 AND (r.command_id IS NULL OR r.retry_after_unix_ms<=?)) ORDER BY g.grant_id LIMIT 16`, after, w.Now().Unix(), w.Now().UnixMilli())
	if err != nil {
		return after, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return after, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return after, err
	}
	if len(ids) == 0 {
		return "", nil
	}
	principal, err := w.Principal(ctx)
	if err != nil {
		return after, err
	}
	ctx = identity.WithPrincipal(ctx, principal)
	for _, id := range ids {
		if err = ctx.Err(); err != nil {
			return after, err
		}
		bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = w.Processor.ProcessBackground(bounded, id, w.Authority, 4)
		cancel()
		if err != nil && w.OnError != nil {
			w.OnError(err)
		}
	}
	if len(ids) < 16 {
		return "", nil
	}
	return ids[len(ids)-1], nil
}

func (w NoticeWorker) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = time.Minute
	}
	var cursor string
	for {
		next, err := w.cycle(ctx, cursor)
		if err != nil && ctx.Err() == nil && w.OnError != nil {
			w.OnError(err)
		}
		if err == nil {
			cursor = next
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
