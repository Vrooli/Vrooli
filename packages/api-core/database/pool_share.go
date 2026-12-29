package database

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"
)

// poolShare keeps one pool as large as the places it holds. It takes more when
// requests wait and gives back what it did not need for a while. A nil share is
// a pool that shares with nobody.
type poolShare struct {
	budget *serverBudget
	places []func()
	// most and idle are what the app asked for.
	most, idle int
	set        int // the size the pool was given last
	waits      int64
	peak       int
	looks      int
}

func shareServer(ctx context.Context, cfg Config) (*poolShare, error) {
	budget := budgetFor(cfg.DSN)
	if budget == nil {
		return nil, nil
	}
	return budget.newShare(ctx, cfg.MaxOpenConns, cfg.MaxIdleConns)
}

func (b *serverBudget) newShare(ctx context.Context, most, idle int) (*poolShare, error) {
	share := &poolShare{budget: b, most: most, idle: idle}
	var err error
	share.places, err = b.takeFirst(ctx, share.least())
	return share, err
}

func (s *poolShare) least() int { return min(firstConnections, s.most) }

// govern sizes the pool now and until it is closed.
func (s *poolShare) govern(ctx context.Context, db *sql.DB) {
	if s == nil {
		return
	}
	s.resize(db)
	s.budget.askServer(ctx, db)
	go func() {
		for wait := lookEvery; !isClosed(db); {
			time.Sleep(wait)
			wait = lookEvery
			if s.look(db) {
				wait = lookEveryFull
			}
		}
		s.giveBack(0)
	}()
}

// look sizes the pool once, and reports whether it is full.
func (s *poolShare) look(db *sql.DB) (full bool) {
	stats := db.Stats()
	if stats.MaxOpenConnections != s.set {
		// The app set the size itself: that is what it wants at most. Zero
		// means no limit, and here there always is one.
		s.most = stats.MaxOpenConnections
		if s.most <= 0 {
			all, _ := s.budget.sizes()
			s.most = all
		}
		s.resize(db)
	}
	if stats.OpenConnections <= s.set {
		s.giveBack(s.set) // a smaller size is reached only when requests ended
	}

	waited := stats.WaitCount > s.waits
	s.waits, s.peak, s.looks = stats.WaitCount, max(s.peak, stats.InUse), s.looks+1
	if (waited || stats.InUse >= s.set) && s.set < s.most {
		more, err := s.budget.take(min(len(s.places), s.most-len(s.places)), len(s.places) < s.least())
		if err != nil {
			slog.Warn("a Postgres pool could not grow", "server", s.budget.server, "reason", err.Error())
		}
		s.places = append(s.places, more...)
		s.peak, s.looks = 0, 0
		s.resize(db)
		for range more {
			go openOneMore(db)
		}
		return true
	}
	if s.looks >= quietLooks {
		if wanted := max(s.least(), s.peak+1); wanted < s.set {
			s.set = wanted
			s.apply(db)
		}
		s.peak, s.looks = 0, 0
	}
	return false
}

// openOneMore gives a waiting request a connection. A pool that may grow does
// not do that for the requests that wait already, only for the next one that
// comes; when all of them wait for each other, no next one comes.
func openOneMore(db *sql.DB) {
	ctx, cancel := context.WithTimeout(context.Background(), openMoreTimeout)
	defer cancel()
	if conn, err := db.Conn(ctx); err == nil {
		_ = conn.Close() // the pool hands it to whoever waits longest
	}
}

// resize gives the pool the size of the places it holds.
func (s *poolShare) resize(db *sql.DB) {
	s.set = max(1, min(len(s.places), s.most))
	s.apply(db)
}

func (s *poolShare) apply(db *sql.DB) {
	db.SetMaxOpenConns(s.set)
	db.SetMaxIdleConns(min(s.idle, s.set))
}

// giveBack keeps n places for this pool and frees the rest.
func (s *poolShare) giveBack(n int) {
	if s == nil {
		return
	}
	for len(s.places) > n {
		last := len(s.places) - 1
		s.places[last]()
		s.places = s.places[:last]
	}
}

var cancelled = func() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}()

// isClosed asks for a connection with a context that has ended: an open pool
// then says only that, and does nothing.
func isClosed(db *sql.DB) bool {
	conn, err := db.Conn(cancelled)
	if err == nil {
		_ = conn.Close()
		return false
	}
	return !errors.Is(err, context.Canceled)
}

const (
	askLimitTimeout = 5 * time.Second
	openMoreTimeout = 10 * time.Second
)

// askServer learns, once for each program, how many connections ordinary users
// of this server may have. Without an answer the usual number counts.
func (b *serverBudget) askServer(ctx context.Context, db *sql.DB) {
	if !b.shouldAsk() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, askLimitTimeout)
	defer cancel()
	var limit int
	if err := db.QueryRowContext(ctx, `SELECT current_setting('max_connections')::int - current_setting('superuser_reserved_connections')::int`).Scan(&limit); err == nil {
		b.learn(limit)
	}
}
