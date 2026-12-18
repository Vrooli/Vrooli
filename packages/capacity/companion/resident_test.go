package companion_test

import (
	"context"
	"errors"
	"testing"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

// Feature: a resource admitted elsewhere reports what its own claim holds.

func TestResidentFootprintPrefersTheMeasuredAmount(t *testing.T) {
	h := newHost(t)
	claim := h.Seed(companiontest.VRAM("reranker", "resource", 0, gib(2), gib(2)))

	// Given a claim the host has not measured, the claim keeps its own amount
	got, _, err := companion.ResidentFootprint(context.Background(), h.Ledger, "reranker", "vram", 0)
	if err != nil || got.Bytes != gib(2) {
		t.Fatalf("unmeasured = %+v, %v; want the claimed 2 GiB", got, err)
	}

	// And once the host has measured it, the measurement wins
	h.Measure(claim.ClaimID, gib(1))
	got, _, err = companion.ResidentFootprint(context.Background(), h.Ledger, "reranker", "vram", 0)
	if err != nil || got.Bytes != gib(1) {
		t.Fatalf("measured = %+v, %v; want the observed 1 GiB", got, err)
	}
}

func TestResidentFootprintReadsOnlyTheOwnersClaimOnTheAxis(t *testing.T) {
	h := newHost(t)
	h.Seed(companiontest.VRAM("other", "resource", 0, gib(1), gib(1)))
	h.Seed(companiontest.VRAM("unstructured-io", "resource", 0, gib(3), gib(3)))
	h.Seed(companiontest.RAM("unstructured-io", "resource", gib(2), gib(2)))

	got, _, err := companion.ResidentFootprint(context.Background(), h.Ledger, "unstructured-io", "ram", 0)

	if err != nil || got.Bytes != gib(2) {
		t.Fatalf("footprint = %+v, %v; want the RAM claim's 2 GiB", got, err)
	}
}

func TestResidentFootprintIsZeroWithoutAClaimAndNeverCreatesOne(t *testing.T) {
	h := newHost(t)

	got, held, err := companion.ResidentFootprint(context.Background(), h.Ledger, "ollaya", "vram", 0)

	if err != nil || got.Bytes != 0 || held {
		t.Fatalf("footprint = %+v held=%v, %v; want zero, no claim, no error", got, held, err)
	}
	if live := h.Live("ollaya"); len(live) != 0 {
		t.Fatalf("observation created claims: %+v", live)
	}
}

func TestResidentFootprintReportsADegradedCPUClaimAsZeroBytes(t *testing.T) {
	h := newHost(t)
	request := companiontest.VRAM("ollaya", "resource", 0, gib(2), 0)
	request.ProfileJSON = `{"steps":[{"label":"gpu","amount_bytes":2147483648},{"label":"cpu","amount_bytes":0}]}`
	claim := h.Seed(request)
	if _, err := h.Writer().Degrade(context.Background(), capacityapp.Ref{ClaimID: claim.ClaimID, ToStep: "cpu"}); err != nil {
		t.Fatal(err)
	}

	got, held, err := companion.ResidentFootprint(context.Background(), h.Ledger, "ollaya", "vram", 0)

	if err != nil || got.Bytes != 0 || !held {
		t.Fatalf("footprint = %+v held=%v, %v; want zero bytes from a held CPU-parked claim", got, held, err)
	}
}

func TestResidentFootprintSurfacesAnUnreadableLedger(t *testing.T) {
	h := newHost(t)
	unreadable := h.spy(func(s *spy) { s.listErr = errors.New("ledger down") })

	if _, _, err := companion.ResidentFootprint(context.Background(), unreadable, "reranker", "vram", 0); err == nil {
		t.Fatal("an unreadable ledger read as zero held")
	}
}

func TestResidentFootprintWithoutALedgerIsATypedError(t *testing.T) {
	_, held, err := companion.ResidentFootprint(context.Background(), nil, "reranker", "vram", 0)

	if !errors.Is(err, companion.ErrNoLedger) || held {
		t.Fatalf("held=%v err=%v, want ErrNoLedger and no claim", held, err)
	}
}
