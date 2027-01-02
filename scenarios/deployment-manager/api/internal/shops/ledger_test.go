package shops

import (
	"context"
	"database/sql"
	"errors"
	_ "modernc.org/sqlite"
	"testing"
	"time"
)

type testAdapter struct {
	calls int
	state string
	err   error
}

func (a *testAdapter) Call(context.Context, Request) (string, string, error) {
	a.calls++
	return a.state, "receipt", a.err
}
func testLedger(t *testing.T) Ledger {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	return Ledger{DB: db}
}
func TestLostResponseIsReservedUntilMatchingObservation(t *testing.T) {
	l := testLedger(t)
	ctx := context.Background()
	q := Request{Key: "open1", App: "test", Shop: "website", Platform: "linux", Channel: "stable", Action: "open", Version: "1", Digest: "abc"}
	a := &testAdapter{err: context.DeadlineExceeded}
	r, err := l.Call(ctx, q, a)
	if err != nil || r.State != "not_sure" {
		t.Fatal(r, err)
	}
	again, err := l.Call(ctx, q, a)
	if err != nil || a.calls != 1 || !again.At.Equal(r.At) {
		t.Fatal(again, err, a.calls)
	}
	different := q
	different.Version = "2"
	if _, err = l.Call(ctx, different, a); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	q.Key = "open2"
	if _, err = l.Call(ctx, q, a); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	o := q
	o.Action = "observe"
	o.Key = "look"
	o.Digest = "other"
	read := &testAdapter{state: "open"}
	if _, err = l.Call(ctx, o, read); err != nil {
		t.Fatal(err)
	}
	if _, err = l.Call(ctx, q, a); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if latest, err := l.Latest(ctx, q.App, q.Shop, q.Platform, q.Channel, q.Profile); err != nil || latest == nil || latest.State != "not_sure" {
		t.Fatal("an unrelated observation hid an unresolved change", latest, err)
	}
	o.Digest = q.Digest
	o.Key = "look2"
	if _, err = l.Call(ctx, o, read); err != nil {
		t.Fatal(err)
	}
	latest, err := l.Latest(ctx, q.App, q.Shop, q.Platform, q.Channel, q.Profile)
	if err != nil || latest == nil || latest.State != "open" || time.Since(latest.At) > time.Minute {
		t.Fatal(latest, err)
	}
	if a.calls != 1 {
		t.Fatal("external change repeated")
	}
}
func TestPublicationCannotAssertPublicObservation(t *testing.T) {
	ctx := context.Background()
	q := Request{Key: "open", App: "test", Shop: "website", Platform: "linux", Action: "open", Version: "1", Digest: "abc"}
	for _, state := range []string{"open", "partly_open", "listed"} {
		q.Key = state
		l := testLedger(t)
		r, err := l.Call(ctx, q, &testAdapter{state: state})
		if err != nil || r.State != "not_sure" {
			t.Fatal(state, r, err)
		}
	}
}

type blockingAdapter struct{ entered, release chan struct{} }

func (a blockingAdapter) Call(context.Context, Request) (string, string, error) {
	close(a.entered)
	<-a.release
	return "waiting", "Owner accepted.", nil
}
func TestConcurrentRetryReadsPendingWithoutSecondEffect(t *testing.T) {
	l := testLedger(t)
	q := Request{Key: "first", App: "test", Shop: "website", Platform: "linux", Action: "open", Channel: "stable"}
	a := blockingAdapter{make(chan struct{}), make(chan struct{})}
	done := make(chan error, 1)
	go func() { _, err := l.Call(t.Context(), q, a); done <- err }()
	select {
	case <-a.entered:
	case err := <-done:
		t.Fatalf("request never entered owner: %v", err)
	}
	second := &testAdapter{state: "open"}
	receipt, err := l.Call(t.Context(), q, second)
	close(a.release)
	if err != nil || receipt.State != "not_sure" || second.calls != 0 {
		t.Fatal(receipt, err, second.calls)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	receipt, err = l.Call(t.Context(), q, second)
	if err != nil || receipt.State != "waiting" || second.calls != 0 {
		t.Fatal(receipt, err, second.calls)
	}
}
