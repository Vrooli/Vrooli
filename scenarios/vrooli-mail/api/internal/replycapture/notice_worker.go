package replycapture

import (
	"context"
	"errors"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/backgroundbatch"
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
	return (backgroundbatch.Batch{
		DB: w.DB, Principal: w.Principal, OnError: w.OnError,
		Process: func(ctx context.Context, id string) error {
			return w.Processor.ProcessBackground(ctx, id, w.Authority, 4)
		},
	}).Advance(ctx, after, `SELECT g.grant_id FROM mail_background_grants g WHERE g.grant_id>? AND g.revoked=0 AND g.allow_notice=1 AND g.expires_at_unix>? AND EXISTS (SELECT 1 FROM mail_reply_candidates c LEFT JOIN mail_reply_notice_retries r ON r.owner_subject=c.owner_subject AND r.account_id=c.account_id AND r.command_id=c.command_id AND r.provider_message_id=c.provider_message_id WHERE c.owner_subject=g.owner_subject AND c.account_id=g.account_id AND c.active=1 AND c.notified_unix_ms=0 AND (r.command_id IS NULL OR r.retry_after_unix_ms<=?)) ORDER BY g.grant_id LIMIT ?`, after, w.Now().Unix(), w.Now().UnixMilli(), backgroundbatch.Limit)
}

func (w NoticeWorker) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = time.Minute
	}
	backgroundbatch.Run(ctx, interval, w.cycle, w.OnError)
}
