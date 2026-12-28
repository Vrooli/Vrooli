package costs_test

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	activityH "compute-manager/handlers/activity"
	"compute-manager/internal/limit"
	"compute-manager/internal/rental"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// doubled is the limit's side of the rate that fixed{big.NewRat(2, 1)} is for
// the Costs page.
type doubled struct{}

func (doubled) Convert(_ context.Context, m *sharedv1.Money, currency string) (*sharedv1.Money, error) {
	return limit.Money(currency, 2*m.Micros), nil
}

type nothingRented struct{}

func (nothingRented) Rentals(context.Context, rental.Actor, bool) ([]*rental.Rental, error) {
	return nil, nil
}

// The limit and the Costs page add up the same things each in its own code, so
// a person must not be told two amounts.
func TestTheCostsPageTheLimitAndTheNoticeSayOneAmount(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	r := newRig(t)
	now := r.clouds[do].Now
	if _, err := r.db.Exec(limit.Schema()); err != nil {
		t.Fatal(err)
	}
	gate := &limit.Gate{DB: r.db, Rates: doubled{}, Now: now}
	r.Limit, r.Rates = gate, fixed{big.NewRat(2, 1)}
	if err := gate.SetLimit(ctx, limit.Money("USD", 10_000_000), "me"); err != nil {
		t.Fatal(err)
	}
	foreign := dollars(20_000, 0)
	foreign.Currency = "EUR"
	kept := rented("kept", "1", dollars(100_000, 60_000_000), now().Add(-10*time.Hour), time.Time{})
	ending := rented("ending", "2", foreign, now().Add(-2*time.Hour), now().Add(5*time.Hour))
	*r.rentals = rentals{kept, ending}
	tx, err := r.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := gate.Record(ctx, tx, limit.Edit{Put: []limit.Commitment{
		{ID: "kept", RentalID: "kept", Price: dollars(100_000, 60_000_000), From: now().Add(-10 * time.Hour), Open: true},
		{ID: "ending", RentalID: "ending", Price: foreign, From: now().Add(-2 * time.Hour), Until: now().Add(5 * time.Hour), Open: true},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	page := r.month(t, "").Likely
	check, err := gate.Due(ctx)
	if err != nil {
		t.Fatal(err)
	}
	said := func(m *sharedv1.Money) string {
		return fmt.Sprintf("%.2f %s", float64(m.GetMicros())/1e6, m.GetCurrency())
	}
	if said(page) != said(check.Due) {
		t.Fatalf("the page says %s, and the limit counts %s", said(page), said(check.Due))
	}
	notice, _, err := activityH.Limit(gate, nothingRented{}).Open(ctx)
	if err != nil || len(notice) != 1 || !strings.Contains(notice[0].Detail, "the month comes to "+said(page)+".") {
		t.Fatalf("%+v %v, and the page says %s", notice, err, said(page))
	}
}
