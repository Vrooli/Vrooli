// Package capacitysync is the reranker's half of the capacity companion
// contract: observe how much VRAM the reranker currently holds.
//
// Everything after the observation — claim, release, heartbeat, flags,
// signals and the exit contract — lives in packages/capacity/companion, shared
// with every other accelerated resource. This file holds only what is specific
// to the reranker.
package capacitysync

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/packages/capacity/companion"
)

var (
	resourceName    = "reranker"
	defaultInterval = tuning.CompanionCapacitySyncInterval()
	// intervalEnv lets an operator slow the companion down without a rebuild.
	intervalEnv = "RERANKER_CAPACITY_SYNC_INTERVAL"
)

// Handlers carries the injectable seams. Tests provide fakes; production takes
// the defaults.
type Handlers struct {
	Stdout io.Writer
	Stderr io.Writer
	// Ledger is the host capacity ledger. nil reads the host's.
	Ledger companion.Ledger
	// Exec runs the lifecycle command that re-admits a missing claim.
	Exec     companion.Exec
	GetEnv   func(string) string
	Interval time.Duration
}

// Default returns Handlers wired to the real shell and environment.
func Default() *Handlers {
	return &Handlers{
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Ledger: &companion.HostLedger{},
		Exec:   companion.DefaultExec,
		GetEnv: os.Getenv,
	}
}

// Command returns the `capacity-sync` command for registration.
func Command(h *Handlers) func([]string) error {
	if h == nil {
		h = Default()
	}
	return func(args []string) error {
		return companion.Run(companion.CommandOptions{Config: h.config(), Stderr: h.Stderr}, args)
	}
}

// config declares the reranker's companion.
func (h *Handlers) config() companion.Config {
	interval := h.Interval
	if interval <= 0 {
		interval = companion.PollInterval(h.GetEnv, intervalEnv, defaultInterval)
	}
	return companion.Config{
		Resource: resourceName,
		Observer: h,
		Ledger:   h.Ledger,
		Interval: interval,
		Log:      h.Stderr,
	}
}

// Observe reports the reranker's resident footprint.
//
// The reranker loads one cross-encoder at start and holds it for its whole
// lifetime, so a positive figure means it is resident. The figure is presence
// only: the ledger sizes the claim from the footprint the sweep measures.
func (h *Handlers) Observe(ctx context.Context) (companion.Footprint, error) {
	footprint, held, err := companion.ResidentFootprint(ctx, h.Ledger, resourceName, "vram", 0)
	if err != nil || held {
		return footprint, err
	}
	// No active claim. The lifecycle admission path owns the manifest-derived
	// values, so re-admitting through the control plane keeps the manifest the
	// single source of policy truth rather than reconstructing it here.
	_, _ = h.Exec(ctx, "vrooli", "resource", "start", resourceName, "--json")
	return companion.Footprint{}, nil
}
