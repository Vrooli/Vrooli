package rental

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"compute-manager/internal/meter"
	"compute-manager/internal/provider"

	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// purse writes down what is held and charged.
type purse struct {
	fakeCredits
	now               func() time.Time
	held              []int64
	charged           []float64
	released, renewed int
	lost              bool
}

func (p *purse) ReserveComputeMinutes(_ context.Context, _, _ string, minutes int64, window time.Duration) (meter.Reservation, error) {
	p.held = append(p.held, minutes)
	return meter.Reservation{ID: "hold", ExpiresAt: p.now().Add(window)}, nil
}

func (p *purse) RefreshReservation(_ context.Context, _ string, r meter.Reservation, _ int64, window time.Duration) (meter.Reservation, error) {
	p.renewed++
	r.ExpiresAt = r.ExpiresAt.Add(window / 2)
	return r, nil
}

func (p *purse) ReleaseReservation(context.Context, string) error { p.released++; return nil }

func (p *purse) FinalizeReservation(_ context.Context, _ string, minutes float64) error {
	p.charged = append(p.charged, minutes)
	if p.lost {
		p.lost = false
		return context.DeadlineExceeded
	}
	return nil
}

type onCredit struct{ Accounts }

func (a onCredit) Account(context.Context, string) (Account, error) {
	return Account{Name: "Fake", Permission: accountsv1.Permission_PERMISSION_RENT, Payer: sharedv1.Payer_PAYER_VROOLI_CREDIT}, nil
}

func creditWorld(t *testing.T) (*world, *purse) {
	w := newWorld(t)
	p := &purse{now: w.clock}
	w.Accounts, w.Credits = onCredit{w.Accounts}, p
	return w, p
}

// The pretend provider bills whole hours. That is its bill, not the person's.
func TestCreditPaysForMinutesUsedOnce(t *testing.T) {
	w, p := creditWorld(t)
	p.lost = true
	id := w.rent(smallOffer, 3)
	w.pass(5 * time.Minute)
	started := w.want(id, On).StartedAt
	w.do(on(id, &rentalv1.EndNow{}))
	w.pass(10 * time.Minute)
	used := w.want(id, Ended).serverGoneAt().Sub(started)
	want := float64((used + time.Minute - 1) / time.Minute)
	if len(p.held) != 1 || p.held[0] <= 120 || p.held[0] > 180 {
		t.Fatalf("held %v for three hours", p.held)
	}
	if len(p.charged) < 2 || slices.Min(p.charged) != slices.Max(p.charged) || p.charged[0] != want || want > 15 {
		t.Fatalf("charged %v after %v, and a lost reply is asked again with the same amount", p.charged, used)
	}
	if held, _, err := w.CreditHeld(t.Context(), w.want(id, Ended).Owner); err != nil || held != 0 {
		t.Fatalf("%d minutes still held, %v", held, err)
	}
}

func TestLongRentalsKeepTheirHold(t *testing.T) {
	w, p := creditWorld(t)
	id := w.rent(smallOffer, 40)
	w.pass(39 * time.Hour)
	w.want(id, On)
	if len(p.held) != 1 || p.renewed == 0 || len(p.charged) != 0 {
		t.Fatalf("%d holds, renewed %d times, charged %v", len(p.held), p.renewed, p.charged)
	}
}

func TestNothingIsChargedForAServerThatNeverCame(t *testing.T) {
	w, p := creditWorld(t)
	w.fake.FailWith("create", provider.ErrSoldOut)
	op, _ := w.do(rentFor(smallOffer, time.Hour))
	w.pass(time.Hour)
	w.want(op.RentalID, NeverStarted)
	if p.released != 1 || len(p.charged) != 0 {
		t.Fatalf("released %d times, charged %v", p.released, p.charged)
	}
}

func TestTwoAtOnceCannotBothTakeTheLastCredit(t *testing.T) {
	w, p := creditWorld(t)
	w.CreditCeiling = 100
	digests := make([]string, 2)
	for i, name := range []string{"one", "two"} {
		c := rentFor(smallOffer, time.Hour)
		c.GetRent().Name = name
		review, err := w.Review(t.Context(), person, c)
		if err != nil {
			t.Fatal(err)
		}
		digests[i] = review.Digest
	}
	results := make([]error, 2)
	var wg sync.WaitGroup
	for i, digest := range digests {
		wg.Go(func() { _, results[i] = w.Apply(t.Context(), person, digest, digest) })
	}
	wg.Wait()
	w.pass(time.Minute)
	if (results[0] == nil) == (results[1] == nil) || !refusedWith(errors.Join(results...), rentalv1.Gate_GATE_NO_CREDIT) {
		t.Fatalf("results %v, want exactly one refused for credit", results)
	}
	if held, ceiling, err := w.CreditHeld(t.Context(), person.Owner); err != nil || held > ceiling || len(p.held) != 1 {
		t.Fatalf("%d of %d minutes held in %d holds, %v", held, ceiling, len(p.held), err)
	}
}
