package livechange_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/livechange"
	"github.com/vrooli/api-core/storage"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"

	_ "modernc.org/sqlite"
)

func openExampleDB(path string, readOnly bool) *sql.DB {
	var (
		dsn string
		err error
	)
	if readOnly {
		dsn, err = storage.SQLiteReadPoolDSNAt(path, storage.SQLiteTuning{})
	} else {
		dsn, err = storage.SQLiteDSNAt(path, storage.SQLiteTuning{})
	}
	if err != nil {
		panic(err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		panic(err)
	}
	db.SetMaxOpenConns(1)
	return db
}

func mustExec(ctx context.Context, db *sql.DB, statement string) {
	if _, err := db.ExecContext(ctx, statement); err != nil {
		panic(err)
	}
}

func mustCursor(ctx context.Context, db *sql.DB) string {
	cursor, err := livechange.SQLiteCursor(ctx, db)
	if err != nil {
		panic(err)
	}
	return cursor
}

func Example_adoptSharedFeed() {
	ctx := context.Background()
	dir, err := os.MkdirTemp("", "livechange-example-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)

	// One persistent SQLite file is the authoritative dataset. The writer
	// installs triggers after migrations; the watcher uses a read-only pool.
	writer := openExampleDB(filepath.Join(dir, "workspace.db"), false)
	defer writer.Close()
	mustExec(ctx, writer, `CREATE TABLE items (id INTEGER PRIMARY KEY, value TEXT)`)
	if err := livechange.InstallSQLite(ctx, writer, []string{"items"}); err != nil {
		panic(err)
	}
	reader := openExampleDB(filepath.Join(dir, "workspace.db"), true)
	defer reader.Close()

	base := mustCursor(ctx, reader)
	stable := base == mustCursor(ctx, reader)
	if err := livechange.InstallSQLite(ctx, writer, []string{"items"}); err != nil {
		panic(err)
	}
	stable = stable && mustCursor(ctx, reader) == base

	// A second dataset is independent: its cursor and writes are separate.
	other := openExampleDB(filepath.Join(dir, "other.db"), false)
	defer other.Close()
	mustExec(ctx, other, `CREATE TABLE items (id INTEGER PRIMARY KEY, value TEXT)`)
	if err := livechange.InstallSQLite(ctx, other, []string{"items"}); err != nil {
		panic(err)
	}
	otherBase := mustCursor(ctx, other)

	// Uncommitted and rolled-back writes never advance the visible cursor.
	tx, err := writer.BeginTx(ctx, nil)
	if err != nil {
		panic(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO items (id, value) VALUES (1, 'temp')`); err != nil {
		panic(err)
	}
	uncommittedVisible := mustCursor(ctx, reader) != base
	if err := tx.Rollback(); err != nil {
		panic(err)
	}
	rolledBackVisible := mustCursor(ctx, reader) != base

	// A committed domain write advances the cursor on every connection.
	tx, err = writer.BeginTx(ctx, nil)
	if err != nil {
		panic(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO items (id, value) VALUES (2, 'kept')`); err != nil {
		panic(err)
	}
	if err := tx.Commit(); err != nil {
		panic(err)
	}
	committed := mustCursor(ctx, reader)
	commitVisible := committed != base
	datasetIsolated := mustCursor(ctx, other) == otherBase

	// The authenticated dataset scope is part of the opaque cursor identity.
	const workspace = "workspace-a"
	scoped := livechange.ScopedCursor(workspace, committed)
	scopesDistinct := scoped != livechange.ScopedCursor("workspace-b", committed)

	// Mount the shared handler behind the scenario's normal authentication.
	// The callback must re-authorize and re-read the scoped cursor per request.
	var allowed atomic.Bool
	allowed.Store(true)
	read := func(ctx context.Context) (string, error) {
		if !allowed.Load() {
			return "", connect.NewError(connect.CodePermissionDenied, errors.New("workspace access denied"))
		}
		datasetCursor, err := livechange.SQLiteCursor(ctx, reader)
		if err != nil {
			return "", err
		}
		return livechange.ScopedCursor(workspace, datasetCursor), nil
	}
	path, handler := livechange.NewHandler(read)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	client := livechangev1connect.NewChangeFeedServiceClient(server.Client(), server.URL)

	initial, err := client.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{}))
	if err != nil {
		panic(err)
	}
	watchReadOnly := initial.Msg.GetCursor() == scoped && mustCursor(ctx, reader) == committed

	// A long poll waits for the next committed change without writing.
	watchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	type watchResult struct {
		cursor string
		err    error
	}
	changes := make(chan watchResult, 1)
	go func() {
		response, err := client.WatchChanges(watchCtx, connect.NewRequest(&livechangev1.WatchChangesRequest{After: scoped}))
		if err != nil {
			changes <- watchResult{err: err}
			return
		}
		changes <- watchResult{cursor: response.Msg.GetCursor()}
	}()
	mustExec(ctx, writer, `UPDATE items SET value = 'changed' WHERE id = 2`)
	var next watchResult
	select {
	case next = <-changes:
	case <-watchCtx.Done():
		panic(watchCtx.Err())
	}
	if next.err != nil {
		panic(next.err)
	}
	watchSawCommit := next.cursor != scoped &&
		next.cursor == livechange.ScopedCursor(workspace, mustCursor(ctx, reader))

	// Revocation is observed on the next call, not cached from startup.
	allowed.Store(false)
	_, err = client.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{After: next.cursor}))
	revalidated := err != nil && connect.CodeOf(err) == connect.CodePermissionDenied

	fmt.Println("stable cursor:", stable)
	fmt.Println("uncommitted visible:", uncommittedVisible)
	fmt.Println("rolled back visible:", rolledBackVisible)
	fmt.Println("commit visible:", commitVisible)
	fmt.Println("dataset isolated:", datasetIsolated)
	fmt.Println("scopes distinct:", scopesDistinct)
	fmt.Println("watch read-only:", watchReadOnly)
	fmt.Println("watch saw commit:", watchSawCommit)
	fmt.Println("watch revalidated access:", revalidated)
	// Output:
	// stable cursor: true
	// uncommitted visible: false
	// rolled back visible: false
	// commit visible: true
	// dataset isolated: true
	// scopes distinct: true
	// watch read-only: true
	// watch saw commit: true
	// watch revalidated access: true
}
