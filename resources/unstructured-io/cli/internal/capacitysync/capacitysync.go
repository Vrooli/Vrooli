// Package capacitysync keeps Unstructured's RAM claim alive.
// The shared companion owns claim lifecycle; this package only observes
// whether the resource is resident. The ledger sizes the claim.
package capacitysync

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"
	"github.com/vrooli/vrooli/packages/capacity/companion"
)

const (
	resourceName = "unstructured-io"
	intervalEnv  = "UNSTRUCTURED_IO_CAPACITY_SYNC_INTERVAL"
)

var defaultInterval = tuning.CompanionCapacitySyncInterval()

// Handlers carries the seams used by the companion command.
type Handlers struct {
	Stderr io.Writer
	// Ledger is the host capacity ledger.
	Ledger   companion.Ledger
	GetEnv   func(string) string
	Interval time.Duration
}

// Default returns handlers wired to the host control plane.
func Default() *Handlers {
	return &Handlers{Stderr: os.Stderr, Ledger: &companion.HostLedger{}, GetEnv: os.Getenv}
}

// Command returns the managed-service capacity companion command.
func Command(h *Handlers) func([]string) error {
	if h == nil {
		h = Default()
	}
	return func(args []string) error {
		return companion.Run(companion.CommandOptions{Config: h.config(), Stderr: h.Stderr}, args)
	}
}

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

type capacityList struct {
	Claims []struct {
		OwnerID       string `json:"owner_id"`
		OwnerKind     string `json:"owner_kind"`
		ResourceKind  string `json:"resource_kind"`
		AmountBytes   int64  `json:"amount_bytes"`
		ObservedBytes int64  `json:"observed_bytes"`
	} `json:"claims"`
}

// Observe reads the current process footprint recorded by the capacity owner.
// It never starts the resource or invents a claim when no active claim exists.
func (h *Handlers) Observe(ctx context.Context) (companion.Footprint, error) {
	footprint, _, err := companion.ResidentFootprint(ctx, h.Ledger, resourceName, "ram", 0)
	// No active claim is a zero footprint and nothing more: observation never
	// admits. The lifecycle admission path owns the manifest-derived values;
	// re-admitting from a read churned a claim per poll.
	return footprint, err
}
