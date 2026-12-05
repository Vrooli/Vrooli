package commerce

import (
	"context"
	"database/sql"
	"sync"
)

type accountTransactionKey struct {
	pool    *sql.DB
	account string
}

type accountTransactionWaiters struct {
	slot  chan struct{}
	users int
}

type walletTransactionQueue struct {
	sync.Mutex
	accounts map[accountTransactionKey]*accountTransactionWaiters
}

// The durable advisory lock serializes account transactions across replicas.
// Locally, let only one contender per wallet take a pool connection, so a
// stalled wallet cannot occupy every connection needed by other wallets.
var accountTransactionQueue = walletTransactionQueue{accounts: make(map[accountTransactionKey]*accountTransactionWaiters)}

type walletTransactionStore interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

func beginWalletTransaction(ctx context.Context, db walletTransactionStore, account string, opts *sql.TxOptions) (*sql.Tx, func(), error) {
	release := func() {}
	if pool, ok := db.(*sql.DB); ok {
		var err error
		release, err = accountTransactionQueue.acquire(ctx, accountTransactionKey{pool: pool, account: account})
		if err != nil {
			return nil, nil, err
		}
	}
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		release()
		return nil, nil, err
	}
	finish := func() {
		_ = tx.Rollback()
		release()
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, account); err != nil {
		finish()
		return nil, nil, err
	}
	return tx, finish, nil
}

func (q *walletTransactionQueue) acquire(ctx context.Context, key accountTransactionKey) (func(), error) {
	q.Lock()
	waiters := q.accounts[key]
	if waiters == nil {
		waiters = &accountTransactionWaiters{slot: make(chan struct{}, 1)}
		q.accounts[key] = waiters
	}
	waiters.users++
	q.Unlock()

	drop := func() {
		q.Lock()
		waiters.users--
		if waiters.users == 0 {
			delete(q.accounts, key)
		}
		q.Unlock()
	}
	select {
	case waiters.slot <- struct{}{}:
		return func() {
			<-waiters.slot
			drop()
		}, nil
	case <-ctx.Done():
		drop()
		return nil, ctx.Err()
	}
}
