package capacitysync

import (
	"context"
	"errors"
	"testing"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

func handlersOn(host *companiontest.Host) *Handlers {
	return &Handlers{Ledger: host.Ledger, GetEnv: func(string) string { return "" }}
}

// Observation must never mutate the ledger. Re-admitting from here created a
// claim and returned zero, which the loop then released — once per poll.
func TestObserveWithoutAClaimDoesNotAdmitOne(t *testing.T) {
	host := companiontest.NewHost(t)
	footprint, err := handlersOn(host).Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if footprint.Bytes != 0 {
		t.Fatalf("footprint = %+v, want an empty result", footprint)
	}
	if live := host.Live("ollaya"); len(live) != 0 {
		t.Fatalf("observation mutated the ledger: %+v", live)
	}
}

func TestObserveReportsADegradedCPUClaimAsZeroBytes(t *testing.T) {
	host := companiontest.NewHost(t)
	request := companiontest.VRAM("ollaya", "resource", 0, companiontest.GiB(2), 0)
	request.ProfileJSON = `{"steps":[{"label":"gpu","amount_bytes":2147483648},{"label":"cpu","amount_bytes":0}]}`
	claim := host.Seed(request)
	if _, err := host.Writer().Degrade(context.Background(), capacityapp.Ref{ClaimID: claim.ClaimID, ToStep: "cpu"}); err != nil {
		t.Fatal(err)
	}
	footprint, err := handlersOn(host).Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if footprint.Bytes != 0 {
		t.Fatalf("bytes = %d, want 0", footprint.Bytes)
	}
}

func TestObserveKeepsTheClaimAmountWhenNoMeasurementExists(t *testing.T) {
	host := companiontest.NewHost(t)
	host.Seed(companiontest.VRAM("ollaya", "resource", 0, companiontest.GiB(2), companiontest.GiB(2)))
	footprint, err := handlersOn(host).Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if footprint.Bytes != 2147483648 {
		t.Fatalf("footprint = %+v, want the granted amount", footprint)
	}
}

func TestObservePrefersTheMeasuredFootprint(t *testing.T) {
	host := companiontest.NewHost(t)
	claim := host.Seed(companiontest.VRAM("ollaya", "resource", 0, companiontest.GiB(2), companiontest.GiB(2)))
	host.Measure(claim.ClaimID, companiontest.GiB(1))
	footprint, err := handlersOn(host).Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if footprint.Bytes != 1073741824 {
		t.Fatalf("bytes = %d, want the observed figure", footprint.Bytes)
	}
}

func TestObserveFailsClosedWhenTheLedgerIsUnavailable(t *testing.T) {
	h := handlersOn(companiontest.NewHost(t))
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
