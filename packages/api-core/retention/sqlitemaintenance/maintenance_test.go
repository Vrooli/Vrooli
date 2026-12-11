package sqlitemaintenance

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func bloatedDatabase(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "storage-manager.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	for _, stmt := range []string{"PRAGMA journal_mode=WAL", "CREATE TABLE census_snapshots (id INTEGER PRIMARY KEY, report_json TEXT)"} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	churn(t, db)
	return db
}

// churn writes and deletes ~8 MiB, leaving the pages on the freelist.
func churn(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`
		WITH RECURSIVE copies(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM copies WHERE n<32)
		INSERT INTO census_snapshots (report_json) SELECT zeroblob(262144) FROM copies
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM census_snapshots"); err != nil {
		t.Fatal(err)
	}
}

func testOptions(free int64, allow bool) Options {
	return Options{
		Policy:          Policy{FreeTriggerBytes: 1 << 20, FreeFloorBytes: 0, BatchPages: 64, TickBudget: 10 * time.Second, SpaceMarginBytes: 1 << 20},
		AllowConversion: allow,
		FreeSpace:       func(string) (int64, error) { return free, nil },
	}
}

func TestMaintainReturnsFreedPagesOnceConvertedAndOnEveryLaterPass(t *testing.T) {
	db := bloatedDatabase(t)
	ctx := context.Background()

	deferred, err := Maintain(ctx, db, testOptions(1<<40, false))
	if err != nil || deferred.Converted || deferred.After.AutoVacuum != "none" || deferred.Deferred == "" {
		t.Fatalf("conversion ran while retention still had queued work: %#v %v", deferred, err)
	}

	converted, err := Maintain(ctx, db, testOptions(1<<40, true))
	if err != nil {
		t.Fatal(err)
	}
	if !converted.Converted || converted.After.AutoVacuum != "incremental" || converted.After.FreePages != 0 || converted.After.PageCount >= converted.Before.PageCount {
		t.Fatalf("conversion did not return freed pages: %#v", converted)
	}

	// Later retention deletes are returned online, without another rewrite.
	churn(t, db)
	drained, err := Maintain(ctx, db, testOptions(1<<40, true))
	if err != nil {
		t.Fatal(err)
	}
	if drained.Converted || drained.ReturnedPages == 0 || drained.After.FreePages != 0 || drained.After.PageCount >= drained.Before.PageCount {
		t.Fatalf("incremental pass did not shrink the file: %#v", drained)
	}
	assertReclaimed(t, drained)
}

func TestMaintainDefersPinnedWALAndRestoresLockWait(t *testing.T) {
	db := bloatedDatabase(t)
	ctx := context.Background()
	opts := testOptions(1<<40, true)
	converted, err := Maintain(ctx, db, opts)
	if err != nil || !converted.Converted {
		t.Fatalf("convert fixture: %#v %v", converted, err)
	}
	if _, err := db.Exec("PRAGMA busy_timeout = 10000"); err != nil {
		t.Fatal(err)
	}
	reader, err := sql.Open("sqlite", converted.After.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	tx, err := reader.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var rows int64
	if err := tx.QueryRow("SELECT count(*) FROM census_snapshots").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	churn(t, db)

	opts.Policy.TickBudget = time.Second
	start := time.Now()
	blocked, err := Maintain(ctx, db, opts)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("checkpoint honored the serving connection's lock wait: %v", elapsed)
	}
	if err != nil || blocked.Deferred == "" || blocked.ReclaimedBytes != 0 || blocked.ReturnedPages != 0 || blocked.After.WALBytes == 0 {
		t.Fatalf("expected pending WAL and no reclaim while a reader pins it: %#v %v", blocked, err)
	}
	var busyTimeout int
	if err := db.QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout); err != nil || busyTimeout != 10000 {
		t.Fatalf("busy timeout not restored: %d %v", busyTimeout, err)
	}

	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	opts.Policy.TickBudget = 10 * time.Second
	resumed, err := Maintain(ctx, db, opts)
	if err != nil || resumed.Deferred != "" || resumed.After.WALBytes != 0 {
		t.Fatalf("expected checkpoint and reclaim on retry: %#v %v", resumed, err)
	}
	assertReclaimed(t, resumed)
}

func TestMaintainBoundsWaitForAConnection(t *testing.T) {
	db := bloatedDatabase(t)
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	opts := testOptions(1<<40, false)
	opts.Policy.TickBudget = 20 * time.Millisecond
	result, err := Maintain(ctx, db, opts)
	if err != nil || result.Deferred == "" || result.Converted {
		t.Fatalf("expected a deferred pass when all pool connections are busy: %#v %v", result, err)
	}
}

func TestMaintainKeepsFractionalPageFloor(t *testing.T) {
	db := bloatedDatabase(t)
	ctx := context.Background()
	opts := testOptions(1<<40, true)
	converted, err := Maintain(ctx, db, opts)
	if err != nil || !converted.Converted {
		t.Fatalf("convert fixture: %#v %v", converted, err)
	}
	churn(t, db)
	opts.Policy.FreeFloorBytes = converted.After.PageSize + 1
	maintained, err := Maintain(ctx, db, opts)
	if err != nil || maintained.After.FreePages != 2 {
		t.Fatalf("expected floor rounded up to two reusable pages: %#v %v", maintained, err)
	}
	assertReclaimed(t, maintained)
}

func TestForceConversionPreservesTempObjectsAndRestoresTempStore(t *testing.T) {
	db := bloatedDatabase(t)
	ctx := context.Background()
	for _, stmt := range []string{
		"VACUUM",
		"PRAGMA temp_store=MEMORY",
		"CREATE TEMP TABLE caller_state (sentinel TEXT)",
		"INSERT INTO caller_state VALUES ('keep me')",
		"INSERT INTO census_snapshots (id, report_json) VALUES (42, 'durable')",
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	opts := testOptions(1<<40, true)
	opts.ForceConversion = true
	refused, err := Maintain(ctx, db, opts)
	if err != nil || refused.Deferred == "" || refused.Converted {
		t.Fatalf("expected conversion deferred on an active temporary schema: %#v %v", refused, err)
	}
	var sentinel string
	if err := db.QueryRow("SELECT sentinel FROM caller_state").Scan(&sentinel); err != nil || sentinel != "keep me" {
		t.Fatalf("temporary schema changed: %q %v", sentinel, err)
	}
	if _, err := db.Exec("DROP TABLE caller_state"); err != nil {
		t.Fatal(err)
	}

	restarted, err := Maintain(ctx, db, opts)
	if err != nil || !restarted.Converted || restarted.Before.FreePages != 0 {
		t.Fatalf("expected explicit conversion absent a freelist: %#v %v", restarted, err)
	}
	var tempStore int
	if err := db.QueryRow("PRAGMA temp_store").Scan(&tempStore); err != nil || tempStore != 2 {
		t.Fatalf("temp_store not restored: %d %v", tempStore, err)
	}
	if err := db.QueryRow("SELECT report_json FROM census_snapshots WHERE id = 42").Scan(&sentinel); err != nil || sentinel != "durable" {
		t.Fatalf("durable row changed: %q %v", sentinel, err)
	}
}

func assertReclaimed(t *testing.T, result Result) {
	t.Helper()
	info, err := os.Stat(result.After.Path)
	if err != nil {
		t.Fatal(err)
	}
	want := result.Before.DatabaseBytes + result.Before.WALBytes - info.Size()
	if result.After.DatabaseBytes != info.Size() || result.After.WALBytes != 0 || result.ReclaimedBytes <= 0 || result.ReclaimedBytes != want {
		t.Fatalf("actual main file=%d and expected reclaimed=%d, got %#v", info.Size(), want, result)
	}
}

func TestMaintainRefusesConversionWithoutRoomForTheTransientCopy(t *testing.T) {
	db := bloatedDatabase(t)
	result, err := Maintain(context.Background(), db, testOptions(1<<10, true))
	if !errors.Is(err, ErrInsufficientSpace) || result.Converted {
		t.Fatalf("conversion attempted on a full disk: %#v %v", result, err)
	}
	after, err := Measure(context.Background(), db)
	if err != nil || after.AutoVacuum != "none" {
		t.Fatalf("auto_vacuum changed after a refused conversion: %#v %v", after, err)
	}
}
