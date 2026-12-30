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
// the request context. There is no GET or REST alias. The handler uses the
// verified identity already placed in the request context by that ordinary
// ingress authentication: it does not authenticate again, replay credentials,
// or make extra network calls.
//
// NewForwardingHandler returns the same generated procedure for a gateway that
// forwards each watch to the authoritative owner in exactly one call. It
// applies the same after limit, cancellation, typed error sanitization,
// Unimplemented preservation, and no-store policy as NewHandler without local
// polling; the forwarded callback receives a bounded context with margin for
// the owner's own hold window.
//
// WatchChanges returns the current cursor immediately when after is empty or
// differs from the current cursor. Otherwise the server checks every 400ms
// and returns the changed cursor or the original cursor on timeout. Anonymous
// and personal-local watches can hold for eight seconds. Other verified
// callers renew after at most two seconds, so ingress can recheck access.
// Expired credentials end the current watch with Unauthenticated and no cursor.
// A cursor from another scope is never accepted as evidence of that
// scope: it simply differs and is replaced by the caller's cursor. An overlong
// after value fails with Connect InvalidArgument. Authentication or permission
// failures from the scope read keep their typed Connect status, database or
// unexpected failures map to Unavailable without echoing their detail, request
// cancellation maps to Canceled (or DeadlineExceeded), and responses carry
// Cache-Control: no-store.
//
// WaitForChange is the public bounded wait behind WatchChanges. Scenario
// endpoints whose response carries data rather than only an opaque cursor can
// use it to hold on an unchanged cursor and re-read their own authorized
// projection on each poll. WaitResult.TimedOut tells such callers to perform a
// final fresh validation before returning a projection; a timeout must not turn
// a revoked grant or expired credential into stale success. The helper returns
// read errors unchanged so each endpoint can apply its own sanitization policy.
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
