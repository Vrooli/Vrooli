package rental

import (
	"context"
	"errors"
	"testing"
	"time"

	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

type priceList struct {
	minor int64
	now   func() time.Time
}

func (p *priceList) LookupPrice(_ context.Context, id, region, size string, _ bool) (provider.PriceFact, error) {
	return provider.PriceFact{Provider: id, OfferID: id + "/" + size, Region: region, Size: size, Currency: "USD", ServerMinor: p.minor, TaxBasis: "pre-tax", SourceURL: "https://prices.test", SourceVersion: "1", ObservedAt: p.now().Add(-time.Minute), ExpiresAt: p.now().Add(time.Hour)}, nil
}

func deployment(w *world, key string) Order {
	return Order{Key: key, Digest: "facts of " + key, Owner: "deployment-manager", Provider: "fake", Purpose: ForDeployment, Deployment: "Web Console", Spec: provider.Spec{Region: "eu", Size: "small", SSHUser: "root"}, Lifetime: 24 * time.Hour}
}

func newOrders(t *testing.T) (*world, *priceList) {
	w := newWorld(t)
	prices := &priceList{minor: 500, now: w.clock}
	w.Prices, w.OrderCap = prices, Cap{Currency: "USD", MonthlyMinor: 709, TaxBasis: "pre-tax"}
	w.Ready = func(context.Context, string, string, string) (bool, error) { return true, nil }
	return w, prices
}

var service = Actor{Owner: "deployment-manager", Service: true}

func TestAnOrderIsPlacedOnceAndCountsTowardTheMonth(t *testing.T) { // [REQ:COMPUTEM-P1-009]
	w, _ := newOrders(t)
	r, err := w.Order(t.Context(), deployment(w, "order-0001"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.Order(t.Context(), deployment(w, "order-0001"))
	if err != nil || again.ID != r.ID || w.fake.CreateCalls != 1 {
		t.Fatalf("%v after %d orders, %v", again, w.fake.CreateCalls, err)
	}
	other := deployment(w, "order-0001")
	other.Digest = "something else"
	if _, err := w.Order(t.Context(), other); !errors.Is(err, ErrKeyReused) {
		t.Fatalf("got %v", err)
	}
	spend, err := w.Spend(t.Context(), "order-0001")
	if err != nil || spend.State != approved || spend.RequestState != "fulfilled" || spend.RentalID != r.ID || spend.MonthlyMinor != 500 || spend.Cap.MonthlyMinor != 709 {
		t.Fatalf("%+v %v", spend, err)
	}
	if due, _ := w.Limit.Due(t.Context()); due.Due.Micros == 0 {
		t.Fatal("a deployment's server does not count toward the month")
	}
	if w.bridge.starts != 0 {
		t.Fatal("joined before Deployment Manager asked")
	}
}

func TestOrdersThatMayNotBePlaced(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	for name, arrange := range map[string]func(*world, *priceList, *Order){
		"above its own cap":     func(_ *world, p *priceList, _ *Order) { p.minor = 710 },
		"above the month":       func(w *world, _ *priceList, _ *Order) { w.limitTo(usd(0.01)) },
		"no monthly limit":      func(w *world, _ *priceList, _ *Order) { _, _ = w.DB.Exec(`DELETE FROM spending_limit`) },
		"account not verified":  func(w *world, _ *priceList, _ *Order) { w.Ready = nil },
		"for a person's screen": func(_ *world, _ *priceList, o *Order) { o.Purpose = ForService },
	} {
		t.Run(name, func(t *testing.T) {
			w, prices := newOrders(t)
			o := deployment(w, "order-0001")
			arrange(w, prices, &o)
			for range 2 {
				var refusal *Refusal
				if _, err := w.Order(t.Context(), o); !errors.As(err, &refusal) || refusal.Reason == "" {
					t.Fatalf("got %v", err)
				}
			}
			spend, err := w.Spend(t.Context(), o.Key)
			if err != nil || spend.State == approved || spend.RequestState != "refused" || w.fake.CreateCalls != 0 {
				t.Fatalf("%+v %v after %d orders", spend, err, w.fake.CreateCalls)
			}
		})
	}
}

func TestEndByKeyAndRenewal(t *testing.T) { // [REQ:COMPUTEM-P1-009]
	w, prices := newOrders(t)
	r, err := w.Order(t.Context(), deployment(w, "order-0001"))
	if err != nil {
		t.Fatal(err)
	}
	renew := func(key string) Renewal {
		got, err := w.Renew(t.Context(), Renewal{Key: key, Owner: "deployment-manager", RentalID: r.ID, Requested: r.EndsAt.Add(24 * time.Hour), Fingerprint: "f"})
		if err != nil || got.Reason == "" || got.SpendKey != "order-0001" {
			t.Fatalf("%+v %v", got, err)
		}
		return got
	}
	prices.minor = 900
	if got := renew("renew-0001"); got.State != "refused" {
		t.Fatalf("renewed above the cap: %+v", got)
	}
	prices.minor = 500
	if got := renew("renew-0002"); got.State != "renewed" || !w.get(r.ID).EndsAt.Equal(got.Requested) {
		t.Fatalf("%+v", got)
	}
	w.fake.FailWith("confirm", provider.ErrFakeOffline)
	op, _, err := w.EndByKey(t.Context(), service, "end-000001", r.ID)
	if err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_RETRYING {
		t.Fatalf("%v %v", op, err)
	}
	w.fake.FailWith("confirm", nil)
	w.pass(2 * time.Minute)
	op, got, err := w.EndByKey(t.Context(), service, "end-000001", r.ID)
	if err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_DONE || got.State != Ended {
		t.Fatalf("%v %v %v", op, got, err)
	}
	if op, _, err := w.EndByKey(t.Context(), service, "end-000002", r.ID); err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_DONE {
		t.Fatalf("a second key on an ended rental: %v %v", op, err)
	}
	if _, _, err := w.EndByKey(t.Context(), Actor{Owner: "someone"}, "end-000003", r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}
