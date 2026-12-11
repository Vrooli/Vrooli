// Package companiontest is a real capacity ledger in a temporary directory, for
// tests of anything that reads or keeps claims through the shared companion.
//
// Nothing here fakes a verb: claims are written and read by the code
// `vrooli capacity` runs, against a SQLite file the test owns and a fixed host
// inventory, so a test proves behaviour of the ledger rather than of a stand-in.
package companiontest

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity/companion"
)

// GiB is n gibibytes.
func GiB(n int64) int64 { return n << 30 }

// Host is one temporary ledger on a host with 24 GiB on GPU0, 12 GiB on GPU1
// and 64 GiB of RAM.
type Host struct {
	t *testing.T
	// Ledger is the companion's connection to the ledger, as a resource holds it.
	Ledger *companion.HostLedger

	dbPath    string
	inventory hostinventory.Snapshot

	mu  sync.Mutex
	now time.Time
}

// NewHost opens an empty ledger that closes with the test.
func NewHost(t *testing.T) *Host {
	t.Helper()
	h := &Host{t: t, dbPath: filepath.Join(t.TempDir(), "capacity.db"), now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}
	h.inventory = hostinventory.Snapshot{
		GPUs: []hostinventory.GPU{
			{Index: 0, Name: "Test", Source: "nvidia-smi", VRAMBytes: uint64(GiB(24)), VRAMTotalStatus: "measured", VRAMUsedStatus: "measured"},
			{Index: 1, Name: "Test", Source: "nvidia-smi", VRAMBytes: uint64(GiB(12)), VRAMTotalStatus: "measured", VRAMUsedStatus: "measured"},
		},
		Memory: hostinventory.Memory{TotalBytes: uint64(GiB(64)), AvailableBytes: uint64(GiB(48))},
	}
	h.Ledger = &companion.HostLedger{DBPath: h.dbPath, Clock: h.Now, Source: engine.StaticSource{Inventory: h.inventory}}
	t.Cleanup(func() { _ = h.Ledger.Close() })
	return h
}

// Now is the ledger's clock.
func (h *Host) Now() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.now
}

// Advance moves the ledger's clock forward.
func (h *Host) Advance(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.now = h.now.Add(d)
}

// Occupy marks bytes of a GPU as used by something outside the ledger.
func (h *Host) Occupy(gpu int, bytes int64) {
	h.inventory.GPUs[gpu].VRAMUsedBytes = uint64(bytes)
	h.Ledger.Source = engine.StaticSource{Inventory: h.inventory}
}

type clock func() time.Time

func (c clock) Now() time.Time { return c() }

func (h *Host) openStore(ctx context.Context) (*engine.SQLiteStore, error) {
	return engine.NewSQLiteStore(ctx, engine.Config{DBPath: h.dbPath, Clock: clock(h.Now)})
}

// Writer is a second, independent connection to the ledger: the way another
// process (the lifecycle, the activity edge, an operator) changes it.
func (h *Host) Writer() capacityapp.Service {
	return capacityapp.Service{
		OpenStore: func(ctx context.Context) (capacityapp.Store, error) { return h.openStore(ctx) },
		Source:    engine.StaticSource{Inventory: h.inventory}, Clock: h.Now,
	}
}

// Stored reads one claim row as the ledger holds it, released rows included.
func (h *Host) Stored(claimID string) engine.CapacityClaim {
	h.t.Helper()
	ctx := context.Background()
	store, err := h.openStore(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	defer store.Close()
	claim, err := store.GetClaim(ctx, claimID)
	if err != nil {
		h.t.Fatalf("GetClaim(%s): %v", claimID, err)
	}
	return claim
}

// Measure records what the host measured a claim using, as the sweep does.
func (h *Host) Measure(claimID string, bytes int64) {
	h.t.Helper()
	ctx := context.Background()
	store, err := h.openStore(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.RecordObserved(ctx, claimID, bytes, bytes, h.Now(), nil); err != nil {
		h.t.Fatalf("RecordObserved(%s): %v", claimID, err)
	}
}

// Live returns the owner's active claims.
func (h *Host) Live(owner string) []companion.LedgerClaim {
	h.t.Helper()
	claims, err := h.Ledger.ActiveClaims(context.Background(), owner)
	if err != nil {
		h.t.Fatal(err)
	}
	return claims
}

// Only returns the owner's single live claim, failing when there is not exactly
// one: a companion run must never leave two.
func (h *Host) Only(owner string) companion.LedgerClaim {
	h.t.Helper()
	claims := h.Live(owner)
	if len(claims) != 1 {
		h.t.Fatalf("%s holds %d live claims, want exactly one: %+v", owner, len(claims), claims)
	}
	return claims[0]
}

// Seed records a claim the way another writer would: through the ledger
// service, with the request's own owner kind.
func (h *Host) Seed(req capacityapp.ClaimRequest) capacityapp.ClaimView {
	h.t.Helper()
	out, err := h.Writer().Claim(context.Background(), req)
	if err != nil {
		h.t.Fatalf("seed claim %+v: %v", req, err)
	}
	return out.Claim
}

// VRAM is a no-reclaim claim request on one GPU.
func VRAM(owner, ownerKind string, gpu int, preferred, floor int64) capacityapp.ClaimRequest {
	return capacityapp.ClaimRequest{
		OwnerKind: ownerKind, OwnerID: owner, ResourceKind: engine.ResourceKindVRAM, GPUIndex: &gpu,
		PreferredBytes: preferred, FloorBytes: floor, NoReclaim: true,
	}
}

// RAM is a no-reclaim claim request on host memory.
func RAM(owner, ownerKind string, preferred, floor int64) capacityapp.ClaimRequest {
	return capacityapp.ClaimRequest{
		OwnerKind: ownerKind, OwnerID: owner, ResourceKind: engine.ResourceKindRAM,
		PreferredBytes: preferred, FloorBytes: floor, NoReclaim: true,
	}
}

// UnreadableLedger is a ledger that cannot be opened: its database lies under
// a path component that is a file.
func UnreadableLedger(t *testing.T) *companion.HostLedger {
	t.Helper()
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return &companion.HostLedger{DBPath: filepath.Join(blocker, "capacity.db")}
}
