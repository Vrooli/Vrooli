package mailbox

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/backgroundbatch"
)

type BackgroundPendingDB interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// BackgroundWorker runs one bounded sync step per grant in a rotating batch.
// Its identity source must verify the service token independently; the grant
// manager remains responsible for all account and provider authorization.
type BackgroundWorker struct {
	DB        BackgroundPendingDB
	Service   Service
	Authority BackgroundAuthority
	Principal func(context.Context) (identity.Principal, error)
	Now       func() time.Time
	Interval  time.Duration
	OnError   func(error)
}

func (w BackgroundWorker) cycle(ctx context.Context, after string) (string, error) {
	if w.DB == nil || w.Authority == nil || w.Principal == nil || w.Now == nil {
		return after, errors.New("background sync worker unavailable")
	}
	return (backgroundbatch.Batch{
		DB: w.DB, Principal: w.Principal, OnError: w.OnError,
		Process: func(ctx context.Context, id string) error {
			_, err := w.Service.AdvanceBackground(ctx, w.Authority, id)
			return err
		},
	}).Advance(ctx, after, `SELECT g.grant_id FROM mail_background_grants g JOIN mail_sync_state s ON s.account_id=g.account_id AND s.binding_id=g.binding_id WHERE g.grant_id>? AND g.revoked=0 AND g.allow_sync=1 AND g.expires_at_unix>? AND s.phase IN ('full','catchup','idle') ORDER BY g.grant_id LIMIT ?`, after, w.Now().Unix(), backgroundbatch.Limit)
}

func (w BackgroundWorker) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = time.Minute
	}
	backgroundbatch.Run(ctx, interval, w.cycle, w.OnError)
}
