package capacitysync

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

func TestManifestDeclaresTheMeasuredRAMClaim(t *testing.T) {
	h := &Handlers{Stderr: io.Discard, Ledger: companiontest.NewHost(t).Ledger, Interval: time.Second}
	cfg := h.config()
	if cfg.Resource != resourceName {
		t.Fatalf("resource identity = %q, want %q", cfg.Resource, resourceName)
	}
	spec, ok, err := capacity.LoadResourceClaimSpec(filepath.Join("..", "..", "..", "..", ".."), resourceName)
	if err != nil || !ok {
		t.Fatalf("LoadResourceClaimSpec = ok %v, err %v", ok, err)
	}
	cfg = cfg.WithClaimSpec(spec)
	const want = int64(1536 << 20)
	if cfg.ResourceKind != "ram" || cfg.PreferredBytes != want || cfg.FloorBytes != want {
		t.Fatalf("RAM reservation = %s %d/%d, want ram %d/%d from resource.json", cfg.ResourceKind, cfg.PreferredBytes, cfg.FloorBytes, want, want)
	}
}

func TestObserveUsesOnlyTheUnstructuredRAMClaim(t *testing.T) {
	host := companiontest.NewHost(t)
	host.Seed(companiontest.RAM("other", "resource", 10, 10))
	host.Seed(companiontest.VRAM("unstructured-io", "resource", 0, 20, 20))
	ram := host.Seed(companiontest.RAM("unstructured-io", "resource", 30, 30))
	host.Measure(ram.ClaimID, 40)
	h := &Handlers{Ledger: host.Ledger}
	got, err := h.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if got.Bytes != 40 {
		t.Fatalf("footprint = %d, want observed RAM 40", got.Bytes)
	}
}

func TestObserveDoesNotCreateClaimAndPreservesReadFailure(t *testing.T) {
	host := companiontest.NewHost(t)
	h := &Handlers{Ledger: host.Ledger}
	got, err := h.Observe(context.Background())
	if err != nil || got.Bytes != 0 {
		t.Fatalf("Observe without claim = %+v, %v; want zero without error", got, err)
	}
	if live := host.Live("unstructured-io"); len(live) != 0 {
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
