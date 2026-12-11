package replycapture

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"vrooli-mail/internal/communication"
)

type PendingDB interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}
type BackfillProcessor interface {
	Process(context.Context, communication.ProposalScope, int) error
}

// Worker drains only local backfill evidence. It never sends a notification
// or contacts a provider. Cursor rotation prevents a broken account from
// monopolizing all other accounts' work.
type Worker struct {
	DB       PendingDB
	Backfill BackfillProcessor
	Interval time.Duration
	OnError  func(error)
}

type workerCursor struct{ owner, account string }

func (w Worker) cycle(ctx context.Context, after workerCursor) (workerCursor, error) {
	if w.DB == nil || w.Backfill == nil {
		return workerCursor{}, errors.New("reply backfill worker unavailable")
	}
	rows, err := w.DB.QueryContext(ctx, `SELECT DISTINCT owner_subject,account_id FROM mail_reply_backfills WHERE complete=0 AND (owner_subject>? OR (owner_subject=? AND account_id>?)) ORDER BY owner_subject,account_id LIMIT 16`, after.owner, after.owner, after.account)
	if err != nil {
		return after, err
	}
	var scopes []communication.ProposalScope
	for rows.Next() {
		var scope communication.ProposalScope
		if err = rows.Scan(&scope.OwnerSubject, &scope.AccountID); err != nil {
			rows.Close()
			return after, err
		}
		scopes = append(scopes, scope)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return after, err
	}
	for _, scope := range scopes {
		if ctx.Err() != nil {
			return after, ctx.Err()
		}
		bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
		err = w.Backfill.Process(bounded, scope, 8)
		cancel()
		if err != nil && w.OnError != nil {
			w.OnError(err)
		}
	}
	if len(scopes) < 16 {
		return workerCursor{}, nil
	}
	last := scopes[len(scopes)-1]
	return workerCursor{owner: last.OwnerSubject, account: last.AccountID}, nil
}

// Run returns after cancellation; the caller must wait before closing DB.
func (w Worker) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = 15 * time.Second
	}
	var cursor workerCursor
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
