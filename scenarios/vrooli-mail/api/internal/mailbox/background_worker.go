package mailbox

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vrooli/api-core/identity"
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
	rows, err := w.DB.QueryContext(ctx, `SELECT g.grant_id FROM mail_background_grants g JOIN mail_sync_state s ON s.account_id=g.account_id AND s.binding_id=g.binding_id WHERE g.grant_id>? AND g.revoked=0 AND g.allow_sync=1 AND g.expires_at_unix>? AND s.phase IN ('full','catchup','idle') ORDER BY g.grant_id LIMIT 16`, after, w.Now().Unix())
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
		_, err = w.Service.AdvanceBackground(bounded, w.Authority, id)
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

func (w BackgroundWorker) Run(ctx context.Context) {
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
