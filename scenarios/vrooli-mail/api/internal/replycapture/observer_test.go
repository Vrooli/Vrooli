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

func TestReplyCaptureTracksOnlyAccountScopedUnverifiedCandidates(t *testing.T) {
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
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('account','gmail','provider','binding','Test','sender@example.test'); INSERT INTO mail_account_bindings VALUES ('account','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('other','gmail','other-provider','other-binding','Other','other@example.test'); INSERT INTO mail_account_bindings VALUES ('other','other-owner','other-connection','other-binding')`); err != nil {
		t.Fatal(err)
	}
	snapshot := communication.Snapshot{AccountID: "account", ProviderID: "gmail", ProviderAccountID: "provider", BindingID: "binding", Sender: "sender@example.test", To: []string{"recipient@example.test"}, Subject: "Example", TextBody: "Hello"}
	digest, err := snapshot.Digest()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(snapshot)
	_, err = db.Exec(`INSERT INTO mail_communication_proposals (proposal_id,owner_subject,account_id,idempotency_key,request_bytes,status) VALUES ('proposal','owner','account','key',x'01','ready')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO mail_send_commands (command_id,proposal_id,owner_subject,account_id,binding_id,ask_id,snapshot_digest,snapshot_bytes,message_id,state,provider_message_id,provider_thread_id) VALUES ('command','proposal','owner','account','binding','ask',?,?,?,'sent','sent-id','thread')`, digest, raw, "<original@example.test>")
	if err != nil {
		t.Fatal(err)
	}
	store := mailbox.Store{DB: db, Now: time.Now, Observer: ReplyCapture{}}
	state, err := store.BeginFull(ctx, "account", "binding", "history")
	if err != nil {
		t.Fatal(err)
	}
	msg := gmail.Message{ID: "reply", ThreadID: "thread", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "In-Reply-To", Value: "<original@example.test>"}}}}
	state, err = store.CapturePage(ctx, state, []gmail.Message{msg}, "more")
	if err != nil {
		t.Fatal(err)
	}
	var count, active int
	if err = db.QueryRow(`SELECT count(*), max(active) FROM mail_reply_candidates WHERE owner_subject='owner' AND account_id='account' AND command_id='command' AND provider_message_id='reply'`).Scan(&count, &active); err != nil || count != 1 || active != 1 {
		t.Fatalf("candidate count=%d active=%d err=%v", count, active, err)
	}
	state, err = store.CapturePage(ctx, state, []gmail.Message{msg}, "again")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_reply_candidates`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate capture count=%d err=%v", count, err)
	}
	otherState, err := store.BeginFull(ctx, "other", "other-binding", "history")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.CapturePage(ctx, otherState, []gmail.Message{msg}, ""); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM mail_reply_candidates`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("cross-account match count=%d err=%v", count, err)
	}
	msg.LabelIDs = []string{"SENT"}
	_, err = store.CapturePage(ctx, state, []gmail.Message{msg}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*), max(active) FROM mail_reply_candidates`).Scan(&count, &active); err != nil || count != 1 || active != 0 {
		t.Fatalf("withdrawn count=%d active=%d err=%v", count, active, err)
	}
}
