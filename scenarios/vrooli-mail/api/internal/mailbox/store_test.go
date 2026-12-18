package mailbox

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
)

type failedObserver struct{}

func (failedObserver) Upsert(context.Context, *sql.Tx, string, gmail.Message, int64) error {
	return errors.New("evidence unavailable")
}
func (failedObserver) Delete(context.Context, *sql.Tx, string, string) error { return nil }
func (failedObserver) Reconcile(context.Context, *sql.Tx, string) error      { return nil }

func TestCapturePagesAreAtomicAccountScopedAndBindingFenced(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"a", "b"} {
		if _, err = db.Exec(`INSERT INTO mail_accounts VALUES (?, 'gmail', ?, ?, ?, ?)`, id, "provider-"+id, "binding-"+id, id, id+"@example.test"); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(`INSERT INTO mail_account_bindings VALUES (?, ?, ?, ?)`, id, "owner-"+id, "connection-"+id, "binding-"+id); err != nil {
			t.Fatal(err)
		}
	}
	store := Store{DB: db, Now: func() time.Time { return time.Unix(100, 0) }}
	ctx := context.Background()
	a, err := store.BeginFull(ctx, "a", "binding-a", "start-a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.BeginFull(ctx, "b", "binding-b", "start-b")
	if err != nil {
		t.Fatal(err)
	}
	message := func(subject string) gmail.Message {
		return gmail.Message{ID: "shared-id", ThreadID: "shared-thread", HistoryID: "1", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "Subject", Value: subject}}}}
	}
	if _, err = db.Exec(`CREATE TRIGGER reject_page BEFORE UPDATE ON mail_sync_state BEGIN SELECT RAISE(ABORT,'test failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = store.CapturePage(ctx, a, []gmail.Message{message("a")}, "next"); err == nil {
		t.Fatal("expected failed transaction")
	}
	var n int
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("partial page persisted: %d %v", n, err)
	}
	if _, err = db.Exec(`DROP TRIGGER reject_page`); err != nil {
		t.Fatal(err)
	}
	store.Observer = failedObserver{}
	if _, err = store.CapturePage(ctx, a, []gmail.Message{message("a")}, "next"); err == nil {
		t.Fatal("observer failure accepted")
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_captured_messages`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("capture survived observer failure: %d %v", n, err)
	}
	store.Observer = nil
	next, err := store.CapturePage(ctx, a, []gmail.Message{message("a")}, "next")
	if err != nil || next.Phase != "full" || next.PageToken != "next" || next.CapturedCount != 1 {
		t.Fatalf("page: %+v %v", next, err)
	}
	resumed, err := store.Load(ctx, "a", "binding-a")
	if err != nil || resumed.Revision != next.Revision || resumed.PageToken != "next" {
		t.Fatalf("resume: %+v %v", resumed, err)
	}
	if _, err = store.CapturePage(ctx, a, []gmail.Message{message("stale")}, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale page: %v", err)
	}
	if _, err = store.CapturePage(ctx, b, []gmail.Message{message("b")}, ""); err != nil {
		t.Fatal(err)
	}
	var payloadA, payloadB string
	if err = db.QueryRow(`SELECT CAST(payload_json AS TEXT) FROM mail_captured_messages WHERE account_id='a' AND provider_message_id='shared-id'`).Scan(&payloadA); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT CAST(payload_json AS TEXT) FROM mail_captured_messages WHERE account_id='b' AND provider_message_id='shared-id'`).Scan(&payloadB); err != nil {
		t.Fatal(err)
	}
	if payloadA == payloadB {
		t.Fatal("colliding IDs crossed account boundary")
	}
	if _, err = db.Exec(`UPDATE mail_accounts SET binding_id='replacement' WHERE id='a'`); err != nil {
		t.Fatal(err)
	}
	if _, err = store.CapturePage(ctx, next, nil, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("old binding: %v", err)
	}
	if _, err = db.Exec(`UPDATE mail_accounts SET binding_id='binding-a' WHERE id='a'`); err != nil {
		t.Fatal(err)
	}
	final, err := store.CapturePage(ctx, next, nil, "")
	if err != nil || final.Phase != "catchup" || final.StartHistoryID != "start-a" {
		t.Fatalf("final page: %+v %v", final, err)
	}
	if _, err = store.CapturePage(ctx, final, nil, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("catchup is not full scan: %v", err)
	}
}
