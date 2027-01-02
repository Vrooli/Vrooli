// Package capacitysync is Ollaya's half of the capacity companion
// contract: observe how much VRAM the Ollaya daemon currently holds.
//
// Everything after the observation — claim, release, heartbeat, flags,
// signals and the exit contract — lives in packages/capacity/companion, shared
// with every other accelerated resource. This file holds only what is specific
// to Ollaya.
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
	resourceName    = "ollaya"
	defaultInterval = tuning.CompanionCapacitySyncInterval()
	// intervalEnv lets an operator slow the companion down without a rebuild.
	intervalEnv = "OLLAYA_CAPACITY_SYNC_INTERVAL"
)

// Handlers carries the injectable seams. Tests provide fakes; production takes
// the defaults.
type Handlers struct {
	Stdout io.Writer
	Stderr io.Writer
	// Ledger is the host capacity ledger.
	Ledger   companion.Ledger
	GetEnv   func(string) string
	Interval time.Duration
}

// Default returns Handlers wired to the real shell and environment.
func Default() *Handlers {
	return &Handlers{
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Ledger: &companion.HostLedger{},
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

// config declares Ollaya's companion.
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

// Observe reports Ollaya's resident footprint.
//
// The daemon loads decision models on demand and keeps them for keep_alive, so
// its footprint is whatever the host observes it using. The figure is presence
// only: the ledger sizes the claim from the footprint the sweep measures.
//
// Observation is read-only. An earlier version re-admitted the resource from
// this method (`vrooli resource start`), which created a claim and then returned
// a zero footprint; the caller immediately released that new claim. That loop
// produced one create/release pair every poll — 8,764 released Ollaya claims on
// this host — and the resulting write contention is what surfaced as
// "ledger unavailable" and blocked the broker's upshift. Admission belongs to
// the lifecycle start; this companion only maintains a claim that exists.
//
// A degraded claim at the CPU rung reports zero bytes; the shared companion
// keeps that claim (the daemon is alive and deliberately holds no VRAM) until
// the broker upshifts it.
func (h *Handlers) Observe(ctx context.Context) (companion.Footprint, error) {
	footprint, _, err := companion.ResidentFootprint(ctx, h.Ledger, resourceName, "vram", 0)
	// No active claim is a zero footprint and nothing more: observation never
	// admits. The lifecycle admission path owns the manifest-derived values;
	// re-admitting from a read churned a claim per poll.
	return footprint, err
}
