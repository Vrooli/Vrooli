package communication

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestSendLedgerConcurrentClaimCrashAndReconciliation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "send.db")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		if _, err = db.Exec(Schema()); err != nil {
			t.Fatal(err)
		}
		return db
	}
	ctx := context.Background()
	db := open()
	s := exampleSnapshot()
	s.Attachments = nil
	digest, err := s.Digest()
	if err != nil {
		t.Fatal(err)
	}
	scope := ProposalScope{OwnerSubject: "owner", AccountID: s.AccountID}
	decision := DecisionContext{Question: "Send?", Why: "Relevant", FollowUpOwner: "Team", OnReply: "Review", OnSilence: "Review", Verification: RecipientCheck{Status: "unverified", Details: "Not checked"}}
	req, err := BuildDecisionAsk("proposal", s, decision, time.Now().Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	proposals := NewSQLProposalLedger(db)
	if err = proposals.Reserve(ctx, scope, "proposal", req); err != nil {
		t.Fatal(err)
	}
	if err = proposals.Record(ctx, scope, "proposal", "ask", true); err != nil {
		t.Fatal(err)
	}
	approval := ApprovalObservation{AskID: "ask", Digest: digest, AnsweredBy: "owner", AnsweredAt: time.Now()}
	ledger := NewSQLSendLedger(db)
	prepare := func(id, binding string, snapshot Snapshot, a ApprovalObservation) error {
		return ledger.Prepare(ctx, scope, id, "proposal", binding, "<command@example.test>", snapshot, a)
	}
	if err = prepare("command", "binding", s, approval); err != nil {
		t.Fatal(err)
	}
	if err = prepare("command", "binding", s, approval); err != nil {
		t.Fatal(err)
	}
	if err = prepare("other", "binding", s, approval); !errors.Is(err, ErrSendConflict) {
		t.Fatalf("duplicate proposal: %v", err)
	}
	if err = prepare("command", "other", s, approval); !errors.Is(err, ErrSendConflict) {
		t.Fatalf("different binding: %v", err)
	}
	changed := s
	changed.Subject = "different"
	if err = prepare("command", "binding", changed, approval); !errors.Is(err, ErrSendConflict) {
		t.Fatalf("changed snapshot: %v", err)
	}
	other := scope
	other.OwnerSubject = "other"
	if err = ledger.ClaimSubmission(ctx, other, "command"); !errors.Is(err, ErrSendConflict) {
		t.Fatalf("cross-owner claim: %v", err)
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ledger.ClaimSubmission(ctx, scope, "command") == nil {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("claims = %d", successes.Load())
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	defer db.Close()
	ledger = NewSQLSendLedger(db)
	c, err := ledger.Get(ctx, scope, "command")
	if err != nil || c.State != "submitting" || c.Digest != digest {
		t.Fatalf("restart: %+v %v", c, err)
	}
	if err = ledger.ClaimSubmission(ctx, scope, "command"); !errors.Is(err, ErrSendConflict) {
		t.Fatalf("replayed after crash: %v", err)
	}
	if err = ledger.MarkUncertain(ctx, scope, "command"); err != nil {
		t.Fatal(err)
	}
	if err = ledger.ClaimSubmission(ctx, scope, "command"); !errors.Is(err, ErrSendConflict) {
		t.Fatalf("replayed uncertain: %v", err)
	}
	if err = ledger.RecordSent(ctx, scope, "command", "provider-message", "provider-thread"); err != nil {
		t.Fatal(err)
	}
	if err = ledger.RecordSent(ctx, scope, "command", "provider-message", "provider-thread"); err != nil {
		t.Fatal(err)
	}
	if err = ledger.RecordSent(ctx, scope, "command", "different", "provider-thread"); !errors.Is(err, ErrSendConflict) {
		t.Fatalf("different receipt: %v", err)
	}
	if err = ledger.ClaimSubmission(ctx, scope, "command"); !errors.Is(err, ErrSendConflict) {
		t.Fatalf("replayed sent: %v", err)
	}
	c, err = ledger.Get(ctx, scope, "command")
	if err != nil || c.State != "sent" || c.ProviderMessageID != "provider-message" {
		t.Fatalf("receipt: %+v %v", c, err)
	}
}
