package rental

import (
	"context"
	"errors"
	"testing"
	"time"

	"compute-manager/internal/provider"
	"google.golang.org/protobuf/proto"
)

// A caller planning a single bounded job must be able to reconcile both a
// lost provider response and a lost LPBS acknowledgement after a restart.
func TestBoundedCreditRentalReconcilesBothLostReplies(t *testing.T) {
	w, p := creditWorld(t)
	ctx := t.Context()
	change := rentFor(smallOffer, time.Hour)
	change.GetRent().CopyFiles = proto.Bool(false)
	review, err := w.Review(ctx, person, change)
	if err != nil || review.Digest == "" || review.AtMost.GetMicros() <= 0 || review.LatestEndAt == nil {
		t.Fatalf("incomplete review %v %v", review, err)
	}
	if len(p.held) != 0 || w.fake.CreateCalls != 0 {
		t.Fatal("review caused an effect")
	}
	const key = "one-bounded-rental"
	if _, err = w.Apply(ctx, Actor{Owner: "someone-else"}, review.Digest, key); err == nil {
		t.Fatal("a different owner applied the quote")
	}
	w.fake.Set(func(f *provider.Fake) { f.LoseCreateResponse = true })
	op, err := w.Apply(ctx, person, review.Digest, key)
	if err != nil {
		t.Fatal(err)
	}
	w.pass(0)
	w.Engine = w.restart(w.DB)
	w.Accounts, w.Credits = onCredit{w.Accounts}, p
	again, err := w.Apply(ctx, person, review.Digest, key)
	if err != nil || again.ID != op.ID {
		t.Fatalf("lost press reconciled to %v, %v", again, err)
	}
	other, err := w.Review(ctx, person, rentFor(bigOffer, time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Apply(ctx, person, other.Digest, key); !errors.Is(err, ErrKeyReused) {
		t.Fatalf("changed destination under same key: %v", err)
	}
	w.pass(4 * time.Minute)
	w.want(op.RentalID, On)
	p.lost = true
	w.fake.FailWith("confirm", provider.ErrFakeOffline)
	w.pass(time.Hour)
	w.want(op.RentalID, StillCharging)
	if len(p.charged) != 0 {
		t.Fatal("claimed final settlement before provider confirmation")
	}
	w.fake.FailWith("confirm", nil)
	w.pass(15 * time.Minute)
	w.want(op.RentalID, Ended)
	if w.fake.CreateCalls != 1 || len(w.fake.Charging()) != 0 || len(p.held) != 1 || p.held[0] > 60 || len(p.charged) < 2 || p.charged[0] != p.charged[1] || p.charged[0] > float64(p.held[0]) {
		t.Fatalf("creates=%d left=%v held=%v charged=%v", w.fake.CreateCalls, w.fake.Charging(), p.held, p.charged)
	}
	verifySingleSettlement(t, ctx, w, op.RentalID, p.held[0])
	receipt, err := w.Receipt(ctx, person, op.RentalID)
	if err != nil || !receipt.ReallyGone || len(receipt.Gone) != 3 {
		t.Fatalf("missing cleanup evidence %v %v", receipt, err)
	}
}
func verifySingleSettlement(t *testing.T, ctx context.Context, w *world, id string, capMinutes int64) {
	t.Helper()
	var n, minutes int64
	err := w.DB.QueryRowContext(ctx, `SELECT count(*),sum(quantity) FROM usage_records WHERE instance_id=? AND tenant=?`, id, person.Owner).Scan(&n, &minutes)
	if err != nil || n != 1 || minutes <= 0 || minutes > capMinutes {
		t.Fatalf("ledger rows=%d minutes=%d %v", n, minutes, err)
	}
	held, _, err := w.CreditHeld(ctx, person.Owner)
	if err != nil || held != 0 {
		t.Fatalf("minutes left on hold %d, %v", held, err)
	}
}
