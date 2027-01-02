// Package admissiontest is a real capacity ledger in a temporary directory, for
// tests of anything that admits Model Forge jobs.
//
// Nothing here fakes the broker: claims and disk reservations are written by
// the code the host runs, against a SQLite file the test owns and a fixed host
// inventory, so a test proves behaviour of the ledger rather than of a
// stand-in.
package admissiontest

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity"
)

// GiB is n gibibytes.
func GiB(n int64) int64 { return n << 30 }

// Host is one temporary ledger on a host with one 24 GiB GPU, 64 GiB of RAM
// and 16 cores.
type Host struct {
	t *testing.T
	// Broker admits against the ledger. It closes with the test.
	Broker *capacity.Broker

	dbPath string
}

// NewHost opens an empty ledger. occupiedVRAM is what something outside the
// ledger already holds of the GPU; it is part of the host from the first
// admission, because the broker reads the host once and reuses the reading
// for a few seconds.
func NewHost(t *testing.T, occupiedVRAM int64) *Host {
	t.Helper()
	return newHost(t, occupiedVRAM)
}

// QuietAt and BusyAt are instants, in local time, inside and outside the
// default quiet hours (23:00-07:00), for a host that answers when queued work
// would start.
var (
	QuietAt = time.Date(2026, 12, 10, 3, 0, 0, 0, time.Local)
	BusyAt  = time.Date(2026, 12, 10, 14, 0, 0, 0, time.Local)
)

// NewHostAt is NewHost for a broker whose start rule reads the clock at the
// given instant, and whose planned-downtime file is empty, so what queued work
// would do is the same on every run. Such a broker is for questions
// (admission.Check), not for recording claims: the ledger keeps the real clock.
func NewHostAt(t *testing.T, occupiedVRAM int64, at time.Time) *Host {
	t.Helper()
	t.Setenv("VROOLI_COMPUTE_MAINTENANCE_FILE", filepath.Join(t.TempDir(), "no-maintenance.json"))
	h := newHost(t, occupiedVRAM)
	h.Broker.WithClock(func() time.Time { return at })
	return h
}

func newHost(t *testing.T, occupiedVRAM int64) *Host {
	t.Helper()
	h := &Host{t: t, dbPath: filepath.Join(t.TempDir(), "capacity.db")}
	inventory := hostinventory.Snapshot{
		CPU: hostinventory.CPU{Cores: 16},
		GPUs: []hostinventory.GPU{{
			Index: 0, Name: "Test", Source: "nvidia-smi", VRAMBytes: uint64(GiB(24)), VRAMUsedBytes: uint64(occupiedVRAM),
			VRAMTotalStatus: "measured", VRAMUsedStatus: "measured",
		}},
		Memory: hostinventory.Memory{TotalBytes: uint64(GiB(64)), AvailableBytes: uint64(GiB(48))},
	}
	store, err := engine.NewSQLiteStore(context.Background(), engine.Config{DBPath: h.dbPath})
	if err != nil {
		t.Fatalf("open test capacity ledger: %v", err)
	}
	h.Broker = capacity.NewBrokerWithSource(store, engine.StaticSource{Inventory: inventory})
	t.Cleanup(func() { _ = h.Broker.Close() })
	return h
}

// writer is a second, independent connection to the ledger: the way another
// process changes it.
func (h *Host) writer() *engine.SQLiteStore {
	h.t.Helper()
	store, err := engine.NewSQLiteStore(context.Background(), engine.Config{DBPath: h.dbPath})
	if err != nil {
		h.t.Fatalf("open second connection to the test ledger: %v", err)
	}
	h.t.Cleanup(func() { _ = store.Close() })
	return store
}

// Live returns the owner's active claims as the ledger holds them.
func (h *Host) Live(owner string) []engine.CapacityClaim {
	h.t.Helper()
	claims, err := h.writer().ListClaims(context.Background(), engine.ClaimFilter{OwnerID: owner, Statuses: engine.ActiveClaimStatuses()})
	if err != nil {
		h.t.Fatalf("list claims of %s: %v", owner, err)
	}
	return claims
}

// Release ends a claim from outside the job, as an operator or the host's own
// reclaim would.
func (h *Host) Release(claimID string) {
	h.t.Helper()
	if _, err := h.writer().ReleaseClaim(context.Background(), claimID); err != nil {
		h.t.Fatalf("release claim %s: %v", claimID, err)
	}
}
