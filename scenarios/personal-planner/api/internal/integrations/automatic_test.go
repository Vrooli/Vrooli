package integrations

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"

	_ "modernc.org/sqlite"
)

func TestAutomaticProviderRefreshReplaysCursorAndBacksOffAcrossRestart(t *testing.T) {
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))
	var phase, requests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected provider write %s", r.Method)
		}
		if r.URL.Path == "/users/me/calendarList" {
			fmt.Fprint(w, `{"items":[{"id":"fixture","primary":true,"accessRole":"reader"}]}`)
			return
		}
		requests.Add(1)
		cursor := r.URL.Query().Get("syncToken")
		if phase.Load() == 0 {
			if cursor != "" {
				t.Errorf("initial refresh received cursor %q", cursor)
			}
			fmt.Fprint(w, `{"items":[{"id":"original","recurringEventId":"series","status":"confirmed","originalStartTime":{"dateTime":"2026-12-02T11:00:00Z"},"start":{"dateTime":"2026-12-02T11:00:00Z"},"end":{"dateTime":"2026-12-02T11:30:00Z"}}],"nextSyncToken":"accepted-1"}`)
			return
		}
		if phase.Load() == 1 {
			if cursor != "accepted-1" {
				t.Errorf("outage refresh received cursor %q", cursor)
			}
			w.Header().Set("Retry-After", "180")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if phase.Load() == 3 {
			if cursor != "accepted-2" {
				t.Errorf("no-change refresh received cursor %q", cursor)
			}
			fmt.Fprint(w, `{"items":[],"nextSyncToken":"accepted-3"}`)
			return
		}
		if phase.Load() == 4 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if cursor != "accepted-1" {
			t.Errorf("recovery did not replay the committed cursor %q", cursor)
		}
		fmt.Fprint(w, `{"items":[{"id":"moved","recurringEventId":"series","status":"confirmed","originalStartTime":{"dateTime":"2026-12-02T11:00:00Z"},"start":{"dateTime":"2026-12-02T12:00:00Z"},"end":{"dateTime":"2026-12-02T12:30:00Z"}}],"nextSyncToken":"accepted-2"}`)
	}))
	t.Cleanup(provider.Close)
	adapter := NewGoogleAdapter(provider.Client(), "disposable-token")
	adapter.baseURL = provider.URL
	config := ProviderConfig{
		Enabled: func(context.Context) bool { return true }, Now: clock.Now,
		Open:     func(context.Context) (CalendarProvider, error) { return adapter, nil },
		Location: func(context.Context) (*time.Location, error) { return time.UTC, nil },
	}

	path := filepath.Join(t.TempDir(), "owner.db")
	open := func() (*sql.DB, Service) {
		db, err := sql.Open("sqlite", path)
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		_, err = db.Exec(Schema() + calendar.Schema())
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		return db, NewProviderService(NewSQLiteRepository(database.NewFromPrimary(db), clock), config)
	}
	db, service := open()
	require.NoError(t, service.RefreshIfDue(database.WithTestMode(ctx)))
	require.Zero(t, requests.Load(), "leased fixture mode must never reach the provider")
	require.NoError(t, service.RefreshIfDue(ctx))
	require.EqualValues(t, 1, requests.Load())
	var originalID string
	require.NoError(t, db.QueryRow(`SELECT id FROM imported_events`).Scan(&originalID))
	clock.Advance(refreshInterval - time.Second)
	require.NoError(t, service.RefreshIfDue(ctx))
	require.EqualValues(t, 1, requests.Load())

	leaseRepo := NewSQLiteRepository(database.NewFromPrimary(db), clock)
	lease, err := leaseRepo.claimProviderRefresh(ctx, false, clock.Now().Unix(), 2)
	require.NoError(t, err)
	require.NotEmpty(t, lease.token)
	require.NoError(t, db.Close())
	db, service = open()
	clock.Advance(time.Second)
	require.NoError(t, service.RefreshIfDue(ctx))
	require.EqualValues(t, 1, requests.Load(), "the reopened DB honors the held manual lease")
	clock.Advance(44 * time.Second)
	phase.Store(1)
	require.NoError(t, service.RefreshIfDue(ctx))
	require.EqualValues(t, 2, requests.Load(), "long Retry-After is deferred outside the request")
	items, err := service.List(ctx)
	require.NoError(t, err)
	require.Equal(t, "stale", items[0].Status)
	require.EqualValues(t, 30, items[0].BusyMinutes)
	var cursor string
	require.NoError(t, db.QueryRow(`SELECT sync_token FROM provider_calendar_sync`).Scan(&cursor))
	require.Equal(t, "accepted-1", cursor)

	require.NoError(t, db.Close())
	db, service = open()
	phase.Store(2)
	clock.Advance(179 * time.Second)
	require.NoError(t, service.RefreshIfDue(ctx))
	require.EqualValues(t, 2, requests.Load(), "quota cooldown persists across restart")
	clock.Advance(time.Second)
	require.NoError(t, service.RefreshIfDue(ctx))
	require.EqualValues(t, 3, requests.Load())
	var id string
	var start int
	require.NoError(t, db.QueryRow(`SELECT id,start_minutes FROM imported_events`).Scan(&id, &start))
	require.Equal(t, originalID, id, "moved recurrence preserves occurrence identity")
	require.Equal(t, 720, start)
	var revision, after int
	require.NoError(t, db.QueryRow(`SELECT revision FROM calendar_schedule_state`).Scan(&revision))
	phase.Store(3)
	clock.Advance(refreshInterval)
	require.NoError(t, service.RefreshIfDue(ctx))
	require.EqualValues(t, 4, requests.Load())
	require.NoError(t, db.QueryRow(`SELECT revision FROM calendar_schedule_state`).Scan(&after))
	require.Equal(t, revision, after, "an empty, still-fresh delta preserves in-progress plan previews")
	phase.Store(4)
	clock.Advance(refreshInterval)
	require.NoError(t, service.RefreshIfDue(ctx))
	require.EqualValues(t, 5, requests.Load())
	items, err = service.List(ctx)
	require.NoError(t, err)
	require.Equal(t, "reauth_required", items[0].Status)
	clock.Advance(time.Hour)
	require.NoError(t, service.RefreshIfDue(ctx))
	require.EqualValues(t, 5, requests.Load(), "a rejected grant requires an explicit owner reconnect")
	items, err = service.List(ctx)
	require.NoError(t, err)
	_, err = service.Disconnect(ctx, SyncInput{ID: items[0].ID, ExpectedRevision: items[0].Revision})
	require.NoError(t, err)
	clock.Advance(time.Hour)
	require.NoError(t, service.RefreshIfDue(ctx))
	require.EqualValues(t, 5, requests.Load(), "background refresh respects owner disconnect")
}

func TestDisconnectBeforeFirstProviderRefreshRejectsInFlightSnapshot(t *testing.T) {
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))
	eventRead := make(chan struct{})
	finishRead := make(chan struct{})
	var requests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected provider write %s", r.Method)
		}
		if r.URL.Path == "/users/me/calendarList" {
			fmt.Fprint(w, `{"items":[{"id":"fixture","primary":true,"accessRole":"reader"}]}`)
			return
		}
		if requests.Add(1) == 1 {
			close(eventRead)
			<-finishRead
		}
		fmt.Fprint(w, `{"items":[{"id":"first","status":"confirmed","start":{"dateTime":"2026-12-02T11:00:00Z"},"end":{"dateTime":"2026-12-02T11:30:00Z"}}],"nextSyncToken":"first-cursor"}`)
	}))
	t.Cleanup(provider.Close)
	release := sync.OnceFunc(func() { close(finishRead) })
	defer release()
	adapter := NewGoogleAdapter(provider.Client(), "disposable-token")
	adapter.baseURL = provider.URL
	config := ProviderConfig{
		Enabled: func(context.Context) bool { return true }, Now: clock.Now,
		Open:     func(context.Context) (CalendarProvider, error) { return adapter, nil },
		Location: func(context.Context) (*time.Location, error) { return time.UTC, nil },
	}
	path := filepath.Join(t.TempDir(), "owner.db")
	open := func() (*sql.DB, Service) {
		db, err := sql.Open("sqlite", path)
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		db.SetMaxOpenConns(1)
		_, err = db.Exec(Schema() + calendar.Schema())
		require.NoError(t, err)
		return db, NewProviderService(NewSQLiteRepository(database.NewFromPrimary(db), clock), config)
	}
	db, service := open()
	ready := configuredGoogleConnection()
	input := SyncInput{ID: ready.ID, ExpectedRevision: ready.Revision}
	_, err := service.Disconnect(database.WithTestMode(ctx), input)
	require.ErrorAs(t, err, new(ErrNotFound))
	_, err = service.Disconnect(ctx, SyncInput{ID: input.ID, ExpectedRevision: input.ExpectedRevision + 1})
	require.ErrorAs(t, err, new(ErrConflict))
	count := func(db *sql.DB, query string) int {
		var rows int
		require.NoError(t, db.QueryRow(query).Scan(&rows))
		return rows
	}
	require.Zero(t, count(db, "SELECT COUNT(*) FROM provider_connections"))

	done := make(chan error, 1)
	go func() { done <- service.RefreshIfDue(ctx) }()
	select {
	case <-eventRead:
	case <-time.After(5 * time.Second):
		t.Fatal("the initial Calendar read did not start")
	}
	disconnected, err := service.Disconnect(ctx, input)
	require.NoError(t, err)
	require.Equal(t, "disconnected", disconnected.Status)
	require.Equal(t, ready.Revision+1, disconnected.Revision)
	release()
	require.NoError(t, <-done)
	require.Zero(t, count(db, "SELECT COUNT(*) FROM imported_events"))
	require.Zero(t, count(db, "SELECT COUNT(*) FROM provider_calendar_sync"))
	require.NoError(t, db.Close())

	db, service = open()
	require.NoError(t, service.RefreshIfDue(ctx))
	require.EqualValues(t, 1, requests.Load())
	items, err := service.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []Connection{disconnected}, items)
	reconnected, err := service.Sync(ctx, SyncInput{ID: disconnected.ID, ExpectedRevision: disconnected.Revision})
	require.NoError(t, err)
	require.Equal(t, "synced", reconnected.Status)
	require.EqualValues(t, 30, reconnected.BusyMinutes)
	require.EqualValues(t, 2, requests.Load())
	require.Equal(t, 1, count(db, "SELECT COUNT(*) FROM imported_events"))
}
