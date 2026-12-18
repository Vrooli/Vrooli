package communication

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
	"vrooli-mail/internal/communication/flow/generated"
)

// Replay the checked transition matrix against the real SQL ledger. This
// isolates topology; separate tests cover receipt identity and concurrency.
func TestSendFormalReplayAgainstSQLLedger(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_communication_proposals (proposal_id,owner_subject,account_id,idempotency_key,request_bytes,status) VALUES ('proposal','owner','account','key',x'01','ready'); INSERT INTO mail_send_commands (command_id,proposal_id,owner_subject,account_id,binding_id,ask_id,snapshot_digest,snapshot_bytes,message_id,state) VALUES ('command','proposal','owner','account','binding','ask','digest',x'01','<id@example.test>','ready')`); err != nil {
		t.Fatal(err)
	}
	ledger := NewSQLSendLedger(db)
	scope := ProposalScope{OwnerSubject: "owner", AccountID: "account"}
	ctx := context.Background()
	generated.RunReplay(t, func(status generated.Status, event generated.Event) (generated.Status, error) {
		message, thread := "", ""
		if status == generated.SendSent {
			message, thread = "provider-message", "provider-thread"
		}
		if _, e := db.Exec(`UPDATE mail_send_commands SET state=?,provider_message_id=?,provider_thread_id=? WHERE command_id='command'`, string(status), message, thread); e != nil {
			t.Fatal(e)
		}
		var e error
		switch event {
		case generated.SendClaim:
			e = ledger.ClaimSubmission(ctx, scope, "command")
		case generated.SendNotDispatched:
			e = ledger.ReleaseSubmission(ctx, scope, "command")
		case generated.SendMarkUncertain:
			e = ledger.MarkUncertain(ctx, scope, "command")
		case generated.SendReceipt:
			e = ledger.RecordSent(ctx, scope, "command", "provider-message", "provider-thread")
		case generated.SendReject:
			e = ledger.RecordRejection(ctx, scope, "command")
		default:
			t.Fatalf("unknown modeled event %q", event)
		}
		var next string
		if scanErr := db.QueryRow(`SELECT state FROM mail_send_commands WHERE command_id='command'`).Scan(&next); scanErr != nil {
			t.Fatal(scanErr)
		}
		return generated.Status(next), e
	})
}
