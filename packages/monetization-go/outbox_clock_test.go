package monetization

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestSQLiteOutboxDeadlineUsesInstantsAcrossLocalZonesAndRestarts(t *testing.T) {
	for _, zone := range []int{-5 * 3600, 0, 5*3600 + 1800} {
		for _, legacy := range []bool{true, false} {
			name := time.FixedZone("fixture", zone)
			now := time.Date(2036, time.November, 20, 12, 27, 20, 0, time.UTC)
			deadline := now.Add(5 * time.Minute).In(name)
			variant := "stored"
			if legacy {
				variant = "existing"
			}
			t.Run(variant+deadline.Format("Z0700"), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "fixture.sqlite")
				open := func() *sql.DB {
					db, err := sql.Open("sqlite", path)
					if err != nil {
						t.Fatal(err)
					}
					db.SetMaxOpenConns(1)
					t.Cleanup(func() { db.Close() })
					return db
				}
				db := open()
				if _, err := db.Exec(SQLiteSchema); err != nil {
					t.Fatal(err)
				}
				store := NewSQLStore(db, SQLDialectSQLite)
				usage := testUsage()
				ctx := context.Background()
				if inserted, err := store.Append(ctx, usage); err != nil || !inserted {
					t.Fatal("failed to save fixture")
				}
				if legacy {
					if _, err := db.Exec("UPDATE monetization_usage_outbox SET next_attempt_at=?,attempts=777410", deadline.Format("2006-01-02 15:04:05-07:00")); err != nil {
						t.Fatal(err)
					}
				} else if err := store.MarkRetry(ctx, usage.OperationID, deadline, "unavailable"); err != nil {
					t.Fatal(err)
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
				db = open()
				store = NewSQLStore(db, SQLDialectSQLite)
				var stored string
				if err := db.QueryRow("SELECT CAST(next_attempt_at AS TEXT) FROM monetization_usage_outbox").Scan(&stored); err != nil {
					t.Fatal(err)
				}
				t.Logf("synthetic deadline stored as %s", stored)
				transport := &recordingTransport{erros: []error{errors.New("simulated lost response")}}
				outbox := NewOutbox(store, transport)
				outbox.Now = func() time.Time { return now.In(name) }
				for range 30 {
					delivered, err := outbox.Drain(ctx, 1)
					if err != nil || delivered != 0 || len(transport.seen) != 0 {
						t.Fatalf("pending event retried early at %v with %d calls, err=%v", now, len(transport.seen), err)
					}
					now = now.Add(10 * time.Second)
				}
				if _, err := outbox.Drain(ctx, 1); err == nil || len(transport.seen) != 1 {
					t.Fatal("missing the exact retry deadline")
				}
				if _, err := outbox.Drain(ctx, 1); err != nil || len(transport.seen) != 1 {
					t.Fatal("immediate duplicate after failure")
				}
				now = now.Add(5 * time.Minute)
				if count, err := outbox.Drain(ctx, 1); err != nil || count != 1 || len(transport.seen) != 2 {
					t.Fatalf("final delivery calls=%d count=%d err=%v", len(transport.seen), count, err)
				}
				for _, seen := range transport.seen {
					if seen.OperationID != usage.OperationID || seen.UserIdentity != usage.UserIdentity || seen.Units != usage.Units {
						t.Fatal("operation changed during retry")
					}
				}
				if count, err := outbox.Drain(ctx, 1); err != nil || count != 0 {
					t.Fatal("delivery repeated")
				}
			})
		}
	}
}

func TestSQLiteOutboxCorruptDatesAndLateFailure(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(SQLiteSchema); err != nil {
		t.Fatal(err)
	}
	store := NewSQLStore(db, SQLDialectSQLite)
	ctx := context.Background()
	now := time.Date(2036, time.November, 20, 17, 0, 0, 0, time.UTC)
	for key, deadline := range map[string]string{
		"a": "unreadable",
		"b": "2036-11-20 12:05:00 -0500 EST m=+90.24",
		"c": "2036-11-20 12:00:00 -0500 EST",
	} {
		event := testUsage()
		event.OperationID = key
		if inserted, err := store.Append(ctx, event); err != nil || !inserted {
			t.Fatal(err)
		}
		if _, err := db.Exec("UPDATE monetization_usage_outbox SET next_attempt_at=? WHERE operation_id=?", deadline, key); err != nil {
			t.Fatal(err)
		}
	}
	pending, err := store.Pending(ctx, 1, now)
	if err != nil || len(pending) != 1 || pending[0].Usage.OperationID != "c" {
		t.Fatalf("expected only due record after malformed and future timestamps, err=%v", err)
	}
	if err := store.MarkDelivered(ctx, "c", now); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkRetry(ctx, "c", now, "late failure"); err != nil {
		t.Fatal(err)
	}
	var receipts int
	if err := db.QueryRow("SELECT count(*) FROM monetization_usage_outbox WHERE operation_id='c' AND status='delivered' AND delivered_at IS NOT NULL AND attempts=0").Scan(&receipts); err != nil || receipts != 1 {
		t.Fatalf("late failure changed delivery, err=%v", err)
	}
	if _, err := db.Exec("UPDATE monetization_usage_outbox SET user_identity='different' WHERE operation_id='b'"); err != nil {
		t.Fatal(err)
	}
	transport := &recordingTransport{}
	outbox := NewOutbox(store, transport)
	outbox.Now = func() time.Time { return now.Add(time.Hour) }
	if _, err := outbox.Drain(ctx, 1); !errors.Is(err, ErrInvalidUsage) || len(transport.seen) != 0 {
		t.Fatalf("mismatched identity reached delivery, err=%v", err)
	}
}

type disconnectDuringDelivery struct {
	cancel context.CancelFunc
	calls  int
	result error
}

func (d *disconnectDuringDelivery) Report(context.Context, Usage) error {
	d.calls++
	d.cancel()
	return d.result
}

func TestOutboxPersistsOnlyStartedDeliveryAfterDisconnect(t *testing.T) {
	for _, failure := range []error{nil, context.Canceled} {
		db, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		db.SetMaxOpenConns(1)
		if _, err := db.Exec(SQLiteSchema); err != nil {
			t.Fatal(err)
		}
		store := NewSQLStore(db, SQLDialectSQLite)
		ctx, cancel := context.WithCancel(context.Background())
		transport := &disconnectDuringDelivery{cancel: cancel, result: failure}
		outbox := NewOutbox(store, transport)
		for _, id := range []string{"a", "b"} {
			u := testUsage()
			u.OperationID = id
			if err := outbox.Enqueue(ctx, u); err != nil {
				t.Fatal(err)
			}
		}
		now := time.Now().UTC().Add(time.Hour)
		outbox.Now = func() time.Time { return now }
		if _, err := outbox.Drain(ctx, 2); !errors.Is(err, context.Canceled) || transport.calls != 1 {
			t.Fatalf("calls=%d err=%v", transport.calls, err)
		}
		pending, err := store.Pending(context.Background(), 2, now)
		if err != nil || len(pending) != 1 || pending[0].Usage.OperationID != "b" {
			t.Fatalf("only second event should be due, err=%v", err)
		}
		var state string
		var attempts int
		if err := db.QueryRow("SELECT status,attempts FROM monetization_usage_outbox WHERE operation_id='a'").Scan(&state, &attempts); err != nil {
			t.Fatal(err)
		}
		if failure == nil && (state != "delivered" || attempts != 0) || failure != nil && (state != "pending" || attempts != 1) {
			t.Fatalf("state=%s attempts=%d", state, attempts)
		}
	}
}

func TestOutboxDuplicateRequiresSameIdentityAndTerms(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(SQLiteSchema); err != nil {
		t.Fatal(err)
	}
	for _, store := range []OutboxStore{NewMemoryOutboxStore(), NewSQLStore(db, SQLDialectSQLite)} {
		ctx := context.Background()
		original := testUsage()
		if inserted, err := store.Append(ctx, original); err != nil || !inserted {
			t.Fatal(err)
		}
		replay := cloneUsage(original)
		replay.OccurredAt = replay.OccurredAt.In(time.FixedZone("replay", 3600))
		if inserted, err := store.Append(ctx, replay); err != nil || inserted {
			t.Fatal(err)
		}
		for _, change := range []func(*Usage){
			func(u *Usage) { u.Units++ },
			func(u *Usage) { u.UserIdentity = "other@example.test" },
			func(u *Usage) { u.AppKey = "different" },
			func(u *Usage) { u.Metadata["source"] = "different" },
			func(u *Usage) { u.OccurredAt = u.OccurredAt.Add(time.Second) },
		} {
			replay := cloneUsage(original)
			change(&replay)
			if inserted, err := store.Append(ctx, replay); !errors.Is(err, ErrUsageConflict) || inserted {
				t.Fatalf("changed operation accepted by %T", store)
			}
		}
		rows, err := store.Pending(ctx, 2, time.Now().Add(time.Hour))
		if err != nil || len(rows) != 1 || !sameUsage(rows[0].Usage, original) {
			t.Fatalf("original lost in %T, err=%v", store, err)
		}
	}
}
