package replycapture

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/communication"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox"
)

func TestBackfillResumesAfterReceiptAndDoesNotRestartOnReplay(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), mailbox.Schema(), communication.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('account','gmail','provider','binding','Test','sender@example.test'); INSERT INTO mail_account_bindings VALUES ('account','owner','connection','binding'); INSERT INTO mail_communication_proposals (proposal_id,owner_subject,account_id,idempotency_key,request_bytes,status) VALUES ('proposal','owner','account','key',x'01','ready')`); err != nil {
		t.Fatal(err)
	}
	snapshot := communication.Snapshot{AccountID: "account", ProviderID: "gmail", ProviderAccountID: "provider", BindingID: "binding", Sender: "sender@example.test", To: []string{"recipient@example.test"}, Subject: "Example", TextBody: "Hello"}
	digest, err := snapshot.Digest()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(snapshot)
	_, err = db.Exec(`INSERT INTO mail_send_commands (command_id,proposal_id,owner_subject,account_id,binding_id,ask_id,snapshot_digest,snapshot_bytes,message_id,state) VALUES ('command','proposal','owner','account','binding','ask',?,?,?,'uncertain')`, digest, raw, "<original@example.test>")
	if err != nil {
		t.Fatal(err)
	}
	store := mailbox.Store{DB: db, Now: time.Now, Observer: ReplyCapture{}}
	state, err := store.BeginFull(ctx, "account", "binding", "history")
	if err != nil {
		t.Fatal(err)
	}
	message := gmail.Message{ID: "reply", ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "References", Value: "<original@example.test>"}}}}
	if _, err = store.CapturePage(ctx, state, []gmail.Message{message}, ""); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM mail_reply_candidates`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("candidate before confirmation: %d %v", count, err)
	}
	scope := communication.ProposalScope{OwnerSubject: "owner", AccountID: "account"}
	ledger := communication.NewSQLSendLedger(db)
	if err = ledger.RecordSent(ctx, scope, "command", "sent-id", "thread"); err != nil {
		t.Fatal(err)
	}
	b := Backfill{DB: db}
	if err = b.Process(ctx, scope, 1); err != nil {
		t.Fatal(err)
	}
	var cursor string
	var complete int
	if err = db.QueryRow(`SELECT after_message_id,complete FROM mail_reply_backfills WHERE command_id='command'`).Scan(&cursor, &complete); err != nil || cursor != "reply" || complete != 0 {
		t.Fatalf("cursor=%q complete=%d err=%v", cursor, complete, err)
	}
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('account','z-bad','thread','history',x'7b',1,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_communication_proposals (proposal_id,owner_subject,account_id,idempotency_key,request_bytes,status) VALUES ('proposal-2','owner','account','key-2',x'01','ready'); INSERT INTO mail_send_commands (command_id,proposal_id,owner_subject,account_id,binding_id,ask_id,snapshot_digest,snapshot_bytes,message_id,state,provider_message_id,provider_thread_id) VALUES ('z-command','proposal-2','owner','account','binding','ask-2',?,?,?,'sent','sent-2','other-thread'); INSERT INTO mail_reply_backfills (command_id,owner_subject,account_id) VALUES ('z-command','owner','account')`, digest, raw, "<second@example.test>"); err != nil {
		t.Fatal(err)
	}
	if err = b.Process(ctx, scope, 3); err == nil {
		t.Fatal("malformed captured message accepted")
	}
	if err = db.QueryRow(`SELECT complete FROM mail_reply_backfills WHERE command_id='z-command'`).Scan(&complete); err != nil || complete != 1 {
		t.Fatalf("later command stalled: complete=%d err=%v", complete, err)
	}
	if err = db.QueryRow(`SELECT after_message_id,complete FROM mail_reply_backfills WHERE command_id='command'`).Scan(&cursor, &complete); err != nil || cursor != "reply" || complete != 0 {
		t.Fatalf("failed scan advanced: %q %d %v", cursor, complete, err)
	}
	if _, err = db.Exec(`DELETE FROM mail_captured_messages WHERE provider_message_id='z-bad'; UPDATE mail_reply_backfill_retries SET retry_after_unix_ms=0 WHERE command_id='command'`); err != nil {
		t.Fatal(err)
	}
	if err = b.Process(ctx, scope, 1); err != nil {
		t.Fatal(err)
	}
	if err = ledger.RecordSent(ctx, scope, "command", "sent-id", "thread"); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT after_message_id,complete FROM mail_reply_backfills WHERE command_id='command'`).Scan(&cursor, &complete); err != nil || cursor != "reply" || complete != 1 {
		t.Fatalf("replayed cursor=%q complete=%d err=%v", cursor, complete, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_reply_candidates WHERE active=1 AND provider_message_id='reply'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("candidate after confirmation: %d %v", count, err)
	}
	other := communication.ProposalScope{OwnerSubject: "other", AccountID: "account"}
	if err = b.Process(ctx, other, 1); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_reply_candidates`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("cross-owner count: %d %v", count, err)
	}
}
