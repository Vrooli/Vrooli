package communication

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestReplyCandidateCountIsScopedAndExcludesWithdrawnEvidence(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_reply_candidates (owner_subject,account_id,command_id,provider_message_id,observed_unix_ms,active) VALUES ('owner','account','command','one',1,1),('owner','account','command','two',1,0),('other','account','command','three',1,1),('owner','other','command','four',1,1),('owner','account','other','five',1,1)`); err != nil {
		t.Fatal(err)
	}
	count, err := (SQLReplyCandidateCounter{DB: db}).Count(context.Background(), ProposalScope{OwnerSubject: "owner", AccountID: "account"}, "command")
	if err != nil || count != 1 {
		t.Fatalf("count %d: %v", count, err)
	}
}
