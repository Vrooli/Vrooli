package database

import (
	"context"
	"database/sql"
	"fmt"
)

// DefaultReadMaxOpenConns bounds a read pool whose Config.ReadMaxOpenConns is
// zero. Four concurrent readers keep a slow scan from stalling interactive
// reads without multiplying per-connection page caches on a small host.
const DefaultReadMaxOpenConns = 4

// connectReadPool opens the optional read pool described by cfg.ReadDSN. It
// returns nil when no read pool is configured.
func connectReadPool(ctx context.Context, cfg Config) (*sql.DB, error) {
	if cfg.ReadDSN == "" {
		return nil, nil
	}
	if err := validateDSNMatchesDriver(cfg.Driver, cfg.ReadDSN); err != nil {
		return nil, fmt.Errorf("read pool: %w", err)
	}
	size := cfg.ReadMaxOpenConns
	if size <= 0 {
		size = DefaultReadMaxOpenConns
	}
	readCfg := cfg
	readCfg.DSN = cfg.ReadDSN
	readCfg.ReadDSN = ""
	readCfg.MaxOpenConns = size
	readCfg.MaxIdleConns = size
	reader, err := Connect(ctx, readCfg)
	if err != nil {
		return nil, fmt.Errorf("read pool: %w", err)
	}
	return reader, nil
}

// RoutedReader is the read side of a RoutedDB. It routes exactly like the
// RoutedDB it came from — a test-mode request with a live lease reaches the
// leased test pool — except that requests routed to the primary are served by
// the read pool when one is configured (Config.ReadDSN).
//
// A store opts into it per call path, and only for statements that do not
// write: the read pool refuses writes (storage.SQLiteReadPoolDSNAt sets
// query_only), so a misrouted write fails loudly instead of silently racing
// the writer. In SQLite WAL mode a reader sees every transaction committed
// before its statement began, so a read issued after a write returns observes
// that write even though the two ran on different connections.
//
// RoutedReader deliberately has no ExecContext: writes belong on the RoutedDB.
type RoutedReader struct{ db *RoutedDB }

// Reader returns the read side of r. Without a configured read pool it serves
// from the same pools as r itself.
func (r *RoutedDB) Reader() *RoutedReader { return &RoutedReader{db: r} }

// HasReadPool reports whether a separate read pool is configured.
func (r *RoutedDB) HasReadPool() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.reader != nil
}

// ReadStats returns the read pool's stats, or zero stats without one.
func (r *RoutedDB) ReadStats() sql.DBStats {
	r.mu.RLock()
	reader := r.reader
	r.mu.RUnlock()
	if reader == nil {
		return sql.DBStats{}
	}
	return reader.Stats()
}

// pickRead applies the normal routing decision, then substitutes the read
// pool for the primary.
func (r *RoutedDB) pickRead(ctx context.Context) *sql.DB {
	pool := r.pick(ctx)
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.reader != nil && pool == r.primary {
		return r.reader
	}
	return pool
}

// QueryContext runs a read query on the routed read pool.
func (rr *RoutedReader) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return rr.db.pickRead(ctx).QueryContext(ctx, query, args...)
}

// QueryRowContext runs a single-row read query on the routed read pool.
func (rr *RoutedReader) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return rr.db.pickRead(ctx).QueryRowContext(ctx, query, args...)
}

// BeginTx starts a transaction on the routed read pool, for several reads
// that must observe one snapshot. Writes inside it fail on a query-only pool.
func (rr *RoutedReader) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	return rr.db.pickRead(ctx).BeginTx(ctx, opts)
}
