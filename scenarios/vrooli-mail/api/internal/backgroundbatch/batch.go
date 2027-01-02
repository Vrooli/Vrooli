// Package backgroundbatch owns bounded, rotating work batches for Vrooli Mail.
package backgroundbatch

import (
	"context"
	"database/sql"
	"time"

	"github.com/vrooli/api-core/identity"
)

type DB interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

const Limit = 16
const ProcessTimeout = 30 * time.Second

type Batch struct {
	DB        DB
	Principal func(context.Context) (identity.Principal, error)
	Process   func(context.Context, string) error
	OnError   func(error)
}

// Advance closes the read before calling any processor, which may write to the
// same database. Individual failures do not stall the next item in the batch.
func (b Batch) Advance(ctx context.Context, after string, query string, args ...any) (string, error) {
	rows, err := b.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return after, err
	}
	var items []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return after, err
		}
		items = append(items, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return after, err
	}
	if len(items) > 0 && b.Principal != nil {
		principal, err := b.Principal(ctx)
		if err != nil {
			return after, err
		}
		ctx = identity.WithPrincipal(ctx, principal)
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return after, err
		}
		bounded, cancel := context.WithTimeout(ctx, ProcessTimeout)
		err := b.Process(bounded, item)
		cancel()
		if err != nil && b.OnError != nil {
			b.OnError(err)
		}
	}
	if len(items) == Limit {
		return items[len(items)-1], nil
	}
	return "", nil
}

// Run waits after each cycle and preserves the cursor when fetching a batch
// fails. Callers must cancel and wait for Run before closing the database.
func Run[Cursor any](ctx context.Context, interval time.Duration, cycle func(context.Context, Cursor) (Cursor, error), onError func(error)) {
	var cursor Cursor
	for {
		next, err := cycle(ctx, cursor)
		if err == nil {
			cursor = next
		} else if ctx.Err() == nil && onError != nil {
			onError(err)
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
