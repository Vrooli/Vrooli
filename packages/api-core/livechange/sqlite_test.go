package livechange

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/storage"

	_ "modernc.org/sqlite"
)

func openTestSQLite(t *testing.T, path string) *sql.DB {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{TxLock: "immediate"})
	if err != nil {
		t.Fatalf("build sqlite dsn: %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func execAll(t *testing.T, db *sql.DB, statements ...string) {
	t.Helper()
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("exec %q: %v", statement, err)
		}
	}
}

func mustCursor(t *testing.T, db *sql.DB) string {
	t.Helper()
	cursor, err := SQLiteCursor(context.Background(), db)
	if err != nil {
		t.Fatalf("SQLiteCursor: %v", err)
	}
	if cursor == "" {
		t.Fatal("SQLiteCursor returned empty cursor")
	}
	return cursor
}

func TestInstallSQLiteTracksChangesAcrossHandlesAndRestarts(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "workspace.db")
	writer := openTestSQLite(t, path)
	reader := openTestSQLite(t, path)

	execAll(t, writer,
		`CREATE TABLE accounts (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)`,
		`CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT)`,
		`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY)`,
		`CREATE TABLE schema_migrations_accounts (version INTEGER PRIMARY KEY)`,
	)
	if _, err := SQLiteCursor(ctx, writer); err == nil {
		t.Fatal("SQLiteCursor succeeded before InstallSQLite")
	}

	if err := InstallSQLite(ctx, writer, nil); err != nil {
		t.Fatalf("InstallSQLite: %v", err)
	}
	base := mustCursor(t, writer)
	if got := mustCursor(t, reader); got != base {
		t.Fatalf("reader cursor = %q, want %q", got, base)
	}

	// SQLite internals, migration metadata, and livechange's state table are
	// not tracked when tables is nil.
	var internalTriggers int
	if err := writer.QueryRow(
		`SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name IN (?, ?, ?, ?)`,
		"sqlite_sequence", "schema_migrations", "schema_migrations_accounts", stateTableName,
	).Scan(&internalTriggers); err != nil {
		t.Fatalf("count internal triggers: %v", err)
	}
	if internalTriggers != 0 {
		t.Fatalf("internal triggers = %d, want 0", internalTriggers)
	}

	for _, statement := range []string{
		`INSERT INTO accounts (name) VALUES ('ada')`,
		`UPDATE accounts SET name = 'grace' WHERE id = 1`,
		`DELETE FROM accounts WHERE id = 1`,
		`INSERT INTO notes (id, body) VALUES (1, 'hello')`,
	} {
		before := mustCursor(t, reader)
		if _, err := writer.Exec(statement); err != nil {
			t.Fatalf("exec %q: %v", statement, err)
		}
		after := mustCursor(t, reader)
		if after == before {
			t.Fatalf("cursor did not change after %q", statement)
		}
	}

	excludedBefore := mustCursor(t, reader)
	if _, err := writer.Exec(`INSERT INTO schema_migrations (version) VALUES (1)`); err != nil {
		t.Fatalf("insert migration metadata: %v", err)
	}
	if got := mustCursor(t, reader); got != excludedBefore {
		t.Fatalf("migration metadata changed cursor: %q -> %q", excludedBefore, got)
	}

	// Reinstall and reopen preserve the store incarnation and revision.
	if err := InstallSQLite(ctx, writer, nil); err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	if got := mustCursor(t, reader); got != excludedBefore {
		t.Fatalf("reinstall changed cursor: %q -> %q", excludedBefore, got)
	}
	var triggerCount int
	if err := writer.QueryRow(
		`SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND name GLOB 'livechange_v1_*'`,
	).Scan(&triggerCount); err != nil {
		t.Fatalf("count triggers: %v", err)
	}
	if triggerCount != 6 {
		t.Fatalf("trigger count after reinstall = %d, want 6", triggerCount)
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	reopened := openTestSQLite(t, path)
	if got := mustCursor(t, reopened); got != excludedBefore {
		t.Fatalf("cursor after reopen = %q, want %q", got, excludedBefore)
	}

	otherPath := filepath.Join(t.TempDir(), "other.db")
	other := openTestSQLite(t, otherPath)
	execAll(t, other, `CREATE TABLE accounts (id INTEGER PRIMARY KEY)`)
	if err := InstallSQLite(ctx, other, nil); err != nil {
		t.Fatalf("install other store: %v", err)
	}
	if got := mustCursor(t, other); got == excludedBefore {
		t.Fatal("separate stores share the same cursor incarnation")
	}
}

func TestInstallSQLiteRollbackIsSilentAndCommitIsVisible(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "rollback.db")
	writer := openTestSQLite(t, path)
	reader := openTestSQLite(t, path)
	execAll(t, writer, `CREATE TABLE items (id INTEGER PRIMARY KEY, value TEXT)`)
	if err := InstallSQLite(ctx, writer, []string{"items"}); err != nil {
		t.Fatalf("InstallSQLite: %v", err)
	}

	before := mustCursor(t, reader)
	tx, err := writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO items (id, value) VALUES (1, 'temp')`); err != nil {
		t.Fatalf("insert in tx: %v", err)
	}
	if got := mustCursor(t, reader); got != before {
		t.Fatalf("uncommitted write changed reader cursor: %q -> %q", before, got)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if got := mustCursor(t, reader); got != before {
		t.Fatalf("rolled back write changed cursor: %q -> %q", before, got)
	}

	tx, err = writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin commit tx: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO items (id, value) VALUES (2, 'kept')`); err != nil {
		t.Fatalf("insert in commit tx: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if got := mustCursor(t, reader); got == before {
		t.Fatal("committed write did not change cursor")
	}
}

func TestInstallSQLiteValidatesIdentifiersAndQuotesTables(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t, filepath.Join(t.TempDir(), "identifiers.db"))
	const oddTable = `odd table"name`
	execAll(t, db,
		`CREATE TABLE `+quoteIdentifier(oddTable)+` (id INTEGER PRIMARY KEY)`,
		`CREATE TABLE other (id INTEGER PRIMARY KEY)`,
	)

	if err := InstallSQLite(ctx, db, []string{oddTable}); err != nil {
		t.Fatalf("install quoted table: %v", err)
	}
	before := mustCursor(t, db)
	if _, err := db.Exec(`INSERT INTO other (id) VALUES (1)`); err != nil {
		t.Fatalf("insert other: %v", err)
	}
	if got := mustCursor(t, db); got != before {
		t.Fatal("unlisted table changed cursor")
	}
	if _, err := db.Exec(`INSERT INTO ` + quoteIdentifier(oddTable) + ` (id) VALUES (1)`); err != nil {
		t.Fatalf("insert quoted table: %v", err)
	}
	if got := mustCursor(t, db); got == before {
		t.Fatal("quoted table write did not change cursor")
	}

	if err := InstallSQLite(ctx, db, []string{"other"}); err != nil {
		t.Fatalf("reinstall for other: %v", err)
	}
	afterReinstall := mustCursor(t, db)
	if _, err := db.Exec(`INSERT INTO ` + quoteIdentifier(oddTable) + ` (id) VALUES (2)`); err != nil {
		t.Fatalf("insert removed quoted table: %v", err)
	}
	if got := mustCursor(t, db); got != afterReinstall {
		t.Fatal("removed table trigger still changed cursor")
	}
	if _, err := db.Exec(`INSERT INTO other (id) VALUES (2)`); err != nil {
		t.Fatalf("insert tracked other: %v", err)
	}
	if got := mustCursor(t, db); got == afterReinstall {
		t.Fatal("newly selected table did not change cursor")
	}

	for _, invalid := range []string{"", "nul\x00name", "sqlite_master", "schema_migrations", "schema_migrations_accounts", stateTableName, "missing", "bad\xffutf8"} {
		if err := InstallSQLite(ctx, db, []string{invalid}); err == nil {
			t.Fatalf("InstallSQLite accepted invalid table %q", invalid)
		}
	}
	if err := InstallSQLite(ctx, nil, nil); err == nil {
		t.Fatal("InstallSQLite accepted nil database")
	}
	if err := InstallSQLite(ctx, db, []string{"other", "OTHER"}); err != nil {
		t.Fatalf("duplicate table names should be coalesced: %v", err)
	}
}

func TestSQLiteCursorHonorsContextAndDoesNotHang(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t, filepath.Join(t.TempDir(), "context.db"))
	execAll(t, db, `CREATE TABLE items (id INTEGER PRIMARY KEY)`)
	if err := InstallSQLite(ctx, db, nil); err != nil {
		t.Fatalf("InstallSQLite: %v", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := SQLiteCursor(canceled, db); !errors.Is(err, context.Canceled) {
		t.Fatalf("SQLiteCursor canceled error = %v, want context.Canceled", err)
	}
	if _, err := SQLiteCursor(ctx, nil); err == nil {
		t.Fatal("SQLiteCursor accepted nil database")
	}

	// Exhaust the single connection, then verify a read waiting for the pool
	// returns on its deadline instead of hanging.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	timeoutCtx, timeoutCancel := context.WithTimeout(ctx, 40*time.Millisecond)
	defer timeoutCancel()
	start := time.Now()
	_, err = SQLiteCursor(timeoutCtx, db)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked SQLiteCursor error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("blocked SQLiteCursor took %v", elapsed)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
}

func TestInstallSQLiteRejectsCanceledContext(t *testing.T) {
	db := openTestSQLite(t, filepath.Join(t.TempDir(), "canceled.db"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := InstallSQLite(ctx, db, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("InstallSQLite canceled error = %v, want context.Canceled", err)
	}
}

func TestCursorIsOpaqueAndChangesWithRevision(t *testing.T) {
	first := encodeCursor("abc", 0)
	second := encodeCursor("abc", 1)
	if first == second {
		t.Fatal("cursor did not change with revision")
	}
	if strings.Contains(first, "abc") {
		t.Fatal("cursor exposes raw generation")
	}
	if encodeCursor("def", 0) == first {
		t.Fatal("cursor did not change with generation")
	}
}
