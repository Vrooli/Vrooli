// Package portfoliosync keeps Planner's copy of Portfolio's schedule current.
// Portfolio describes this installation's owner, so only the owner's
// workspace reads it. The server keeps that workspace's observation fresh by
// itself: a background pass and a throttled refresh whenever the Inbox or
// the calendar feed is read. No page has to ask for a refresh.
package portfoliosync

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/portfolioread"
	"personal-planner/internal/workspaceaccess"
)

const (
	// ReadEvery throttles the refresh a read of the Inbox or feed triggers.
	ReadEvery = 15 * time.Minute
	// BackgroundEvery keeps the observation inside the 15 minutes that
	// Portfolio reminders accept, so reads rarely wait on Portfolio.
	BackgroundEvery = 10 * time.Minute
	// readTimeout bounds one Portfolio read.
	readTimeout = 15 * time.Second
)

// ScheduleReader reads Portfolio's schedule projection.
type ScheduleReader interface {
	ReadSchedule(context.Context) ([]byte, error)
}

// Reader is Portfolio's read-only CLI: one line's projection and the
// schedule.
type Reader interface {
	Read(context.Context, string) ([]byte, error)
	ScheduleReader
}

// Owns reports whether a request's workspace is the one Portfolio belongs to.
type Owns func(context.Context) bool

// OwnedBy is the installation owner's workspace, keyed by
// workspaceaccess.InstallationOwnerKey.
func OwnedBy(key string) Owns {
	return func(ctx context.Context) bool {
		got, err := workspaceaccess.OwnerKey(ctx)
		return key != "" && err == nil && got == key
	}
}

// ErrNotOwner refuses a Portfolio read for a workspace Portfolio does not
// belong to.
var ErrNotOwner = errors.New("Portfolio belongs to this installation's owner")

// Sync is this installation's Portfolio. A nil reader means this host has
// no Portfolio; reads then keep whatever was observed before.
type Sync struct {
	reader Reader
	clock  schedule.Clock
	owns   Owns
	// mu lets one refresh run at a time; a refresh that waited re-checks
	// whether the one before it already made the observation current.
	mu sync.Mutex
	// onRefresh is called after each read of Portfolio with the read or
	// follow-up error a refresh records but does not fail on.
	onRefresh func(error)
	// onObserved is called after each successful observation with the saved
	// view, so a projection (Portfolio's lines and milestones as goals) can
	// follow what Portfolio published. Its error is not the sync's.
	onObserved func(context.Context, database.SQLTxExecutor, portfolioread.ScheduleView, time.Time)
}

// New serves reader to the workspaces owns accepts.
func New(reader Reader, clock schedule.Clock, owns Owns) *Sync {
	return &Sync{reader: reader, clock: clock, owns: owns}
}

// OnRefresh registers the hook called after each read of Portfolio.
func (s *Sync) OnRefresh(hook func(error)) { s.onRefresh = hook }

// OnObserved registers the hook called after each successful observation, with
// the saved view and the observation time. Use it to project Portfolio into
// other domains without making this package depend on them.
func (s *Sync) OnObserved(hook func(context.Context, database.SQLTxExecutor, portfolioread.ScheduleView, time.Time)) {
	s.onObserved = hook
}

// Configured reports whether this host has a Portfolio to read.
func (s *Sync) Configured() bool { return s != nil && s.reader != nil }

// Serves reports whether the request's workspace is Portfolio's.
func (s *Sync) Serves(ctx context.Context) bool { return s != nil && s.owns != nil && s.owns(ctx) }

// Reader is Portfolio's CLI for request handlers, refusing every workspace
// but the owner's. Nil when this host has no Portfolio.
func (s *Sync) Reader() Reader {
	if !s.Configured() {
		return nil
	}
	return ownerReader{s}
}

type ownerReader struct{ sync *Sync }

func (r ownerReader) Read(ctx context.Context, line string) ([]byte, error) {
	if !r.sync.Serves(ctx) {
		return nil, ErrNotOwner
	}
	return r.sync.reader.Read(ctx, line)
}

func (r ownerReader) ReadSchedule(ctx context.Context) ([]byte, error) {
	if !r.sync.Serves(ctx) {
		return nil, ErrNotOwner
	}
	return r.sync.reader.ReadSchedule(ctx)
}

// RefreshInBackground is the background pass over the owner's workspace
// (the caller selects it): it reads Portfolio when the saved observation is
// BackgroundEvery old.
func (s *Sync) RefreshInBackground(ctx context.Context, db database.SQLTxExecutor) error {
	if !s.Configured() {
		return nil
	}
	return s.refresh(ctx, db, BackgroundEvery)
}

// refresh reads Portfolio when the saved observation is at least due old and
// saves what it saw, including a failed read. Only a storage failure is
// returned; the read error goes to the OnRefresh hook.
func (s *Sync) refresh(ctx context.Context, db database.SQLTxExecutor, due time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	view, err := portfolioread.NewScheduleStore(db).CurrentAt(ctx, s.clock.Now())
	if err != nil {
		return err
	}
	if checked := view.Observation.CheckedAt; !checked.IsZero() && s.clock.Now().Sub(checked) < due {
		return nil
	}
	readCtx, cancel := context.WithTimeout(ctx, readTimeout)
	raw, readErr := s.reader.ReadSchedule(readCtx)
	cancel()
	now := s.clock.Now()
	observed, err := portfolioread.ObserveSchedule(ctx, db, now, raw, readErr)
	if s.onRefresh != nil {
		s.onRefresh(readErr)
	}
	if s.onObserved != nil && err == nil {
		s.onObserved(ctx, db, observed, now)
	}
	return err
}

// For binds the sync to one workspace's database.
func (s *Sync) For(db database.SQLTxExecutor) Workspace { return Workspace{sync: s, db: db} }

// Workspace is the sync as one workspace's requests see it.
type Workspace struct {
	sync *Sync
	db   database.SQLTxExecutor
}

// RefreshIfDue refreshes the owner's observation when it is at least
// ReadEvery old. Other workspaces and hosts without Portfolio are untouched.
func (w Workspace) RefreshIfDue(ctx context.Context) error {
	if !w.sync.Configured() || !w.sync.Serves(ctx) {
		return nil
	}
	return w.sync.refresh(ctx, w.db, ReadEvery)
}

// Status is how current the Portfolio rows this workspace shows are.
func (w Workspace) Status(ctx context.Context, view portfolioread.ScheduleView) portfolioread.SyncStatus {
	return view.Status(w.sync.clock.Now(), w.sync.Serves(ctx))
}

// Current is the status of the workspace's saved observation.
func (w Workspace) Current(ctx context.Context) (portfolioread.SyncStatus, error) {
	view, err := portfolioread.NewScheduleStore(w.db).CurrentAt(ctx, w.sync.clock.Now())
	if err != nil {
		return portfolioread.SyncStatus{}, err
	}
	return w.Status(ctx, view), nil
}
