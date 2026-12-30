package workspaceaccess

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/livechange"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"

	"personal-planner/internal/livechanges"
)

const livechangeFixtureSchema = `
CREATE TABLE domain_items (id INTEGER PRIMARY KEY, title TEXT NOT NULL);
CREATE TABLE provider_refresh_clock (id TEXT PRIMARY KEY, lease_until INTEGER NOT NULL DEFAULT 0);
CREATE TABLE provider_calendar_sync (connection_id TEXT PRIMARY KEY, sync_token TEXT NOT NULL);
CREATE TABLE reminder_delivery_jobs (id TEXT PRIMARY KEY, state TEXT NOT NULL);
CREATE TABLE calendar_schedule_preview_jobs (id TEXT PRIMARY KEY, state TEXT NOT NULL);
`

func openLivechangeStore(t *testing.T, root string) *Store {
	t.Helper()
	store, err := NewStore(root,
		[]database.SchemaProvider{database.SchemaProviderFunc(func() string { return livechangeFixtureSchema })},
		func(db *database.RoutedDB) http.Handler {
			_, handler := livechanges.NewHandler(db)
			return handler
		},
		http.NotFoundHandler(), log.New(io.Discard, "", 0))
	require.NoError(t, err)
	return store
}

func TestLiveChangesTrackCommittedDomainWritesOnly(t *testing.T) {
	ctx := t.Context()
	root := filepath.Join(t.TempDir(), "private")
	store := openLivechangeStore(t, root)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	key := PartitionKey("bound", "", "livechange-fixture")
	item, err := store.acquire(ctx, key, true, true)
	require.NoError(t, err)
	store.release(item)

	cursor := func() string {
		t.Helper()
		var current string
		require.NoError(t, store.WithExistingWorkspace(ctx, key, func(db *database.RoutedDB) error {
			pool, err := db.PoolForContext(ctx)
			if err != nil {
				return err
			}
			current, err = livechange.SQLiteCursor(ctx, pool)
			return err
		}))
		return current
	}
	write := func(query string) {
		t.Helper()
		require.NoError(t, store.WithBackgroundWorkspace(ctx, key, func(db *database.RoutedDB) error {
			_, err := db.ExecContext(ctx, query)
			return err
		}))
	}

	initial := cursor()
	write(`INSERT INTO domain_items(id,title) VALUES (1,'First')`)
	first := cursor()
	require.NotEqual(t, initial, first)

	// Refresh/lock, sync-cursor, delivery, and preview-job bookkeeping never
	// wake workspace readers.
	for _, statement := range []string{
		`INSERT INTO provider_refresh_clock(id,lease_until) VALUES ('google-calendar',10)`,
		`UPDATE provider_refresh_clock SET lease_until=20 WHERE id='google-calendar'`,
		`INSERT INTO provider_calendar_sync(connection_id,sync_token) VALUES ('c','token-1')`,
		`INSERT INTO reminder_delivery_jobs(id,state) VALUES ('r','pending')`,
		`UPDATE reminder_delivery_jobs SET state='accepted' WHERE id='r'`,
		`INSERT INTO calendar_schedule_preview_jobs(id,state) VALUES ('p','running')`,
	} {
		write(statement)
		require.Equal(t, first, cursor(), "bookkeeping write advanced the cursor: %s", statement)
	}

	// A rolled-back write is invisible; a committed background write advances.
	require.NoError(t, store.WithBackgroundWorkspace(ctx, key, func(db *database.RoutedDB) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO domain_items(id,title) VALUES (2,'Rolled back')`); err != nil {
			_ = tx.Rollback()
			return err
		}
		return tx.Rollback()
	}))
	require.Equal(t, first, cursor())

	write(`INSERT INTO domain_items(id,title) VALUES (3,'Background')`)
	background := cursor()
	require.NotEqual(t, first, background)

	// Reopening the workspace keeps its generation and revision.
	require.NoError(t, store.Close())
	reopened := openLivechangeStore(t, root)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })
	store = reopened
	require.Equal(t, background, cursor(), "closing and reopening a workspace must preserve its cursor")
}

func TestLiveChangesBackgroundWriterWakesHandler(t *testing.T) {
	ctx := t.Context()
	root := filepath.Join(t.TempDir(), "private")
	store := openLivechangeStore(t, root)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	key := PartitionKey("bound", "", "livechange-handler")
	item, err := store.acquire(ctx, key, true, true)
	require.NoError(t, err)
	_, handler := livechanges.NewHandler(item.db)
	store.release(item)

	var current string
	require.NoError(t, store.WithExistingWorkspace(ctx, key, func(db *database.RoutedDB) error {
		pool, err := db.PoolForContext(ctx)
		if err != nil {
			return err
		}
		current, err = livechange.SQLiteCursor(ctx, pool)
		return err
	}))
	require.NotEmpty(t, current)

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := livechangev1connect.NewChangeFeedServiceClient(server.Client(), server.URL)
	done := make(chan livechangeResponse, 1)
	start := time.Now()
	go func() {
		resp, err := client.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{After: current}))
		if err != nil {
			done <- livechangeResponse{err: err}
			return
		}
		done <- livechangeResponse{cursor: resp.Msg.GetCursor()}
	}()
	require.NoError(t, store.WithBackgroundWorkspace(ctx, key, func(db *database.RoutedDB) error {
		if _, err := db.ExecContext(ctx, `INSERT INTO reminder_delivery_jobs(id,state) VALUES ('noise','pending')`); err != nil {
			return err
		}
		_, err := db.ExecContext(ctx, `INSERT INTO domain_items(id,title) VALUES (1,'Background wake')`)
		return err
	}))
	result := <-done
	require.NoError(t, result.err)
	require.Less(t, time.Since(start), 4*time.Second, "a background write should wake the long poll before its timeout")
	require.NotEqual(t, current, result.cursor)
}

type livechangeResponse struct {
	cursor string
	err    error
}
