package communication

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

func TestProposalLedgerRetainsExactTermsAndReceipt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		if _, err := db.Exec(Schema()); err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	ctx := context.Background()
	snapshot := exampleSnapshot()
	snapshot.Attachments = nil
	review := DecisionContext{Question: "Send?", Why: "Relevant.", FollowUpOwner: "Team", OnReply: "Review.", OnSilence: "Review later.", Verification: RecipientCheck{Status: "unverified", Details: "Not checked."}}
	request, err := BuildDecisionAsk("proposal", snapshot, review, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatal(err)
	}
	ledger := NewSQLProposalLedger(db)
	if err := ledger.Reserve(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", request); err != nil {
		t.Fatal(err)
	}
	for _, other := range []ProposalScope{{OwnerSubject: "other", AccountID: snapshot.AccountID}, {OwnerSubject: "owner", AccountID: "other-account"}} {
		if _, err := ledger.Get(ctx, other, "proposal"); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("cross-scope read: %v", err)
		}
		if err := ledger.Reserve(ctx, other, "proposal", request); !errors.Is(err, ErrProposalConflict) {
			t.Fatalf("cross-scope reserve: %v", err)
		}
		if err := ledger.Record(ctx, other, "proposal", "ask-other", true); !errors.Is(err, ErrProposalConflict) {
			t.Fatalf("cross-scope receipt: %v", err)
		}
	}
	if err := ledger.Reserve(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", request); err != nil {
		t.Fatal(err)
	}
	changed := review
	changed.Why = "Changed context"
	different, err := BuildDecisionAsk("proposal", snapshot, changed, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ledger.Reserve(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", different); !errors.Is(err, ErrProposalConflict) {
		t.Fatalf("changed terms: %v", err)
	}
	if err := ledger.Record(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", "ask-1", false); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Record(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", "ask-1", true); !errors.Is(err, ErrProposalConflict) {
		t.Fatalf("upgraded incomplete evidence: %v", err)
	}
	if err := ledger.Record(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", "ask-2", false); !errors.Is(err, ErrProposalConflict) {
		t.Fatalf("replaced ask: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	defer db.Close()
	ledger = NewSQLProposalLedger(db)
	stored, err := ledger.Get(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal")
	if err != nil {
		t.Fatal(err)
	}
	if stored.AskID != "ask-1" || stored.Status != "needs_review" || !proto.Equal(stored.Request, request) {
		t.Fatalf("recovered proposal: %+v", stored)
	}
}

func TestLegacyUnscopedProposalRemainsInaccessible(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE mail_communication_proposals (proposal_id TEXT PRIMARY KEY, idempotency_key TEXT NOT NULL UNIQUE, request_bytes BLOB NOT NULL, ask_id TEXT NOT NULL DEFAULT '', status TEXT NOT NULL); INSERT INTO mail_communication_proposals VALUES ('legacy','key',x'00','','reserved')`)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := NewSQLProposalLedger(db).Get(context.Background(), ProposalScope{OwnerSubject: "owner", AccountID: "account"}, "legacy"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("legacy unscoped row became accessible: %v", err)
	}
}
