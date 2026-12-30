// Package livechange provides a dataset-level change cursor for Vrooli APIs.
//
// A livechange cursor is opaque to clients. It identifies one persistent store
// incarnation (the generation), one authenticated dataset scope, and one
// monotonically increasing revision. The cursor changes only when a tracked
// domain table commits a write, so polling never writes to the database and
// concurrent API workers observe the same dataset state.
//
// SQLite workspaces call InstallSQLite once after migrations on every process
// that may serve the workspace. Installation creates one internal state table
// and row-level triggers on the selected domain tables. Triggers update the
// state row in the same transaction as the write that fired them: committed
// writes advance the revision, rolled-back writes are invisible, and reopening
// the workspace preserves both the generation and the revision. ScopedCursor
// separates identical revisions across different authenticated datasets.
//
// Import a SQLite driver in the application (api-core applications already use
// modernc.org/sqlite) before opening the database. This package deliberately
// depends only on database/sql for storage and the generated shared Connect
// contract for transport.
//
// # Change feed protocol
//
// NewHandler returns the mount path and generated Connect handler for
// vrooli.live_change.v1.ChangeFeedService/WatchChanges. Mount it behind the
// scenario's normal authentication and scope middleware; the request carries
// only the last observed cursor and the server re-reads the scoped cursor from
// the request context. There is no GET or REST alias.
//
// WatchChanges returns the current cursor immediately when after is empty or
// differs from the current cursor. When after matches, it holds for at most
// eight seconds, re-reading sequentially at roughly 400ms intervals, and
// returns the changed cursor as soon as one is observed or the same cursor at
// timeout. A cursor from another scope is never accepted as evidence of that
// scope: it simply differs and is replaced by the caller's cursor. An overlong
// after value fails with Connect InvalidArgument. Authentication or permission
// failures from the scope read keep their typed Connect status, database or
// unexpected failures map to Unavailable without echoing their detail, request
// cancellation maps to Canceled (or DeadlineExceeded), and responses carry
// Cache-Control: no-store.
//
//	livechange.InstallSQLite(ctx, db, nil) // after migrations
//	path, handler := livechange.NewHandler(func(ctx context.Context) (string, error) {
//		datasetCursor, err := livechange.SQLiteCursor(ctx, db)
//		if err != nil {
//			return "", err
//		}
//		return livechange.ScopedCursor(scopeFromRequest(ctx), datasetCursor), nil
//	})
//	connectmux.RegisterServices(router, connectmux.ServiceMount{Path: path, Handler: handler})
package livechange
