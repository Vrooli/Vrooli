package emaildelivery

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

type recoveringDB struct {
	*sql.DB
	calls  int
	cancel context.CancelFunc
}

func (db *recoveringDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	db.calls++
	if db.calls == 1 {
		return nil, errors.New("private database diagnostic")
	}
	if db.calls == 3 {
		db.cancel()
		return nil, context.Canceled
	}
	return db.DB.BeginTx(ctx, opts)
}

func TestWorkerResumesAfterDatabaseFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	recovering := &recoveringDB{DB: db, cancel: cancel}
	mock.ExpectBegin()
	for _, q := range []string{"WITH lost AS", "WITH closed AS"} {
		mock.ExpectExec(q).WillReturnResult(sqlmock.NewResult(0, 0))
	}
	mock.ExpectQuery("SELECT id, purpose").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectCommit()
	retries := 0
	worker := Worker{DB: recovering, OnRetry: func(count int, delay time.Duration) {
		retries++
		if count != 1 || delay != time.Millisecond {
			t.Fatalf("unexpected retry %d %v", count, delay)
		}
	}}
	if err := worker.Run(ctx, time.Millisecond); err != context.Canceled || retries != 1 || recovering.calls != 3 {
		t.Fatalf("run: %v retries %d calls %d", err, retries, recovering.calls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRetryDelayBacksOffAndCaps(t *testing.T) {
	if got := retryDelay(1); got != 5*time.Second {
		t.Fatalf("first retry delay = %s", got)
	}
	if got := retryDelay(4); got != 10*time.Minute {
		t.Fatalf("fourth retry delay = %s", got)
	}
	if got := retryDelay(99); got != 30*time.Minute {
		t.Fatalf("capped retry delay = %s", got)
	}
}

func TestWorkerCommitsExpiryAndSuppressionWhenNoMessageRemains(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 9, 18, 3, 30, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectExec("WITH lost AS").WithArgs(now).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("WITH closed AS").WithArgs(now).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id, purpose, recipient, sender, subject, text_body, html_body, template_ref, template_data, idempotency_key, priority, attempts, provider_id, expires_at FROM email_outbox")).WillReturnRows(sqlmock.NewRows([]string{"id", "purpose", "recipient", "sender", "subject", "text_body", "html_body", "template_ref", "template_data", "idempotency_key", "priority", "attempts", "provider_id", "expires_at"}))
	mock.ExpectCommit()

	worker := Worker{DB: db, Now: func() time.Time { return now }}
	processed, err := worker.ProcessOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if processed {
		t.Fatal("suppressed queue cleanup should not route a message")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerClockAlwaysBindsUTCToTimestampColumns(t *testing.T) {
	for _, offset := range []int{-5, 9} {
		local := time.Date(2026, 12, 14, 20, 0, 0, 0, time.FixedZone("local", offset*3600))
		worker := Worker{Now: func() time.Time { return local }}
		if got := worker.clock(); got != local.UTC() {
			t.Fatalf("worker clock %v expected UTC %v", got, local.UTC())
		}
	}
}
