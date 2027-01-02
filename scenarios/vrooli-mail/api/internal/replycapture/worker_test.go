package replycapture

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/communication"
)

type workerFixture struct{ seen []string }

func (f *workerFixture) Process(_ context.Context, scope communication.ProposalScope, _ int) error {
	f.seen = append(f.seen, scope.AccountID)
	if scope.AccountID == "account-00" {
		return errors.New("synthetic failure")
	}
	return nil
}

func TestWorkerContextDoesNotReadLeasedJobsFromPrimary(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(t.TempDir(), "primary.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, communication.Schema()); err != nil {
		t.Fatal(err)
	}
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		_, e := pool.ExecContext(ctx, communication.Schema())
		return e
	})
	if err = db.InstallTestPool(ctx, filepath.Join(t.TempDir(), "lease.db"), "lease", time.Minute); err != nil {
		t.Fatal(err)
	}
	testCtx := database.WithTestMode(ctx)
	if _, err = db.ExecContext(testCtx, `INSERT INTO mail_reply_backfills (command_id,owner_subject,account_id) VALUES ('command','owner','account')`); err != nil {
		t.Fatal(err)
	}
	f := &workerFixture{}
	w := Worker{DB: db, Backfill: f}
	if _, err = w.cycle(ctx, workerCursor{}); err != nil || len(f.seen) != 0 {
		t.Fatalf("primary saw lease data: %v %v", f.seen, err)
	}
	if _, err = w.cycle(testCtx, workerCursor{}); err != nil || len(f.seen) != 1 || f.seen[0] != "account" {
		t.Fatalf("lease did not see its data: %v %v", f.seen, err)
	}
}

func TestWorkerRotatesAcrossAccountsWhenOneFails(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(communication.Schema()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if _, err = db.Exec(`INSERT INTO mail_reply_backfills (command_id,owner_subject,account_id) VALUES (?,?,?)`, fmt.Sprintf("command-%02d", i), "owner", fmt.Sprintf("account-%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	f := &workerFixture{}
	failures := 0
	w := Worker{DB: db, Backfill: f, OnError: func(error) { failures++ }}
	cursor, err := w.cycle(context.Background(), workerCursor{})
	if err != nil || len(f.seen) != 16 || failures != 1 || cursor.account != "account-15" {
		t.Fatalf("first cycle=%+v calls=%v failures=%d err=%v", cursor, f.seen, failures, err)
	}
	cursor, err = w.cycle(context.Background(), cursor)
	if err != nil || len(f.seen) != 20 || cursor != (workerCursor{}) {
		t.Fatalf("second cycle=%+v calls=%v err=%v", cursor, f.seen, err)
	}
}

func TestWorkerStopsOnCancellation(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(communication.Schema()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() { (Worker{DB: db, Backfill: &workerFixture{}, Interval: time.Hour}).Run(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker did not stop")
	}
}
