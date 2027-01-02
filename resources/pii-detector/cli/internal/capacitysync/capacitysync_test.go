package capacitysync

import (
	"context"
	"errors"
	"testing"

	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

// Scenario: the detector reports what its own claim holds, and nothing else.
func TestObserveReportsTheDetectorsOwnClaim(t *testing.T) {
	host := companiontest.NewHost(t)
	host.Seed(companiontest.VRAM("other", "resource", 0, companiontest.GiB(1), companiontest.GiB(1)))
	claim := host.Seed(companiontest.VRAM("pii-detector", "resource", 0, companiontest.GiB(2), companiontest.GiB(2)))
	h := &Handlers{Ledger: host.Ledger}

	got, err := h.Observe(context.Background())
	if err != nil || got.Bytes != companiontest.GiB(2) {
		t.Fatalf("unmeasured = %+v, %v; want the claimed 2 GiB", got, err)
	}
	host.Measure(claim.ClaimID, companiontest.GiB(1))
	if got, err = h.Observe(context.Background()); err != nil || got.Bytes != companiontest.GiB(1) {
		t.Fatalf("measured = %+v, %v; want the observed 1 GiB", got, err)
	}
}

// Scenario: observing never admits, and an unreadable ledger is never zero.
func TestObserveNeverAdmitsAndSurfacesLedgerFailure(t *testing.T) {
	host := companiontest.NewHost(t)
	h := &Handlers{Ledger: host.Ledger}
	if got, err := h.Observe(context.Background()); err != nil || got.Bytes != 0 {
		t.Fatalf("Observe without claim = %+v, %v; want zero without error", got, err)
	}
	if live := host.Live("pii-detector"); len(live) != 0 {
		t.Fatalf("observation created claims: %+v", live)
	}
	h.Ledger = companiontest.UnreadableLedger(t)
	if _, err := h.Observe(context.Background()); err == nil {
		t.Fatal("Observe swallowed a ledger failure")
	}
}

func TestObserveWithoutALedgerIsATypedError(t *testing.T) {
	if _, err := (&Handlers{}).Observe(context.Background()); !errors.Is(err, companion.ErrNoLedger) {
		t.Fatalf("Observe error = %v, want companion.ErrNoLedger", err)
	}
}
