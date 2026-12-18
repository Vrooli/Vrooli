package communication

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestListSentIDsIsScopedAndPaginated(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct{ id, owner, account, state, binding string }{
		{"a", "owner", "account", "sent", "old-binding"}, {"b", "owner", "account", "sent", "binding"}, {"c", "owner", "account", "uncertain", "binding"}, {"d", "other", "account", "sent", "binding"}, {"e", "owner", "other", "sent", "binding"},
	} {
		_, err = db.Exec(`INSERT INTO mail_send_commands (command_id,proposal_id,owner_subject,account_id,binding_id,ask_id,snapshot_digest,snapshot_bytes,message_id,state) VALUES (?,?,?,?,?,?,?,?,?,?)`, row.id, "proposal-"+row.id, row.owner, row.account, row.binding, "ask", "digest", []byte("{}"), "message-"+row.id, row.state)
		if err != nil {
			t.Fatal(err)
		}
	}
	ledger := NewSQLSendLedger(db)
	scope := ProposalScope{OwnerSubject: "owner", AccountID: "account"}
	first, next, err := ledger.ListSentIDs(context.Background(), scope, "", 1)
	if err != nil || len(first) != 1 || first[0] != "a" || next != "a" {
		t.Fatalf("first=%v next=%q err=%v", first, next, err)
	}
	second, next, err := ledger.ListSentIDs(context.Background(), scope, next, 1)
	if err != nil || len(second) != 1 || second[0] != "b" || next != "" {
		t.Fatalf("second=%v next=%q err=%v", second, next, err)
	}
	if _, _, err = ledger.ListSentIDs(context.Background(), ProposalScope{}, "", 1); err == nil {
		t.Fatal("unscoped read accepted")
	}
}
