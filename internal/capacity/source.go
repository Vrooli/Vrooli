package capacity

import (
	"context"
	"errors"
	"fmt"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
	"math"
	"os"
	"runtime"
	"time"

	"github.com/vrooli/vrooli/internal/hostpressure"
	"github.com/vrooli/vrooli/internal/setpoint"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

// CapacitySource is the injectable seam over live host capacity sensing
// (internal/hostinventory). Production reads the real snapshot; unit tests
// provide a fake so Decide/Reconcile never shell out to nvidia-smi.
type CapacitySource interface {
	Snapshot(ctx context.Context) (hostinventory.Snapshot, error)
}

// HostInventorySource is the production CapacitySource backed by
// hostinventory.Collect.
type HostInventorySource struct{}

// Snapshot collects a live host inventory snapshot.
func (HostInventorySource) Snapshot(ctx context.Context) (hostinventory.Snapshot, error) {
	// CPU utilization is a delta over a short window and is never part of the
	// cached host facts: take the first reading now so the window elapses while
	// the cached inventory and the GPU process refresh run.
	cpu := hostinventory.CPUSampler{}.Begin()
	snapshot, err := hostinventory.Collect(ctx)
	if err != nil {
		return hostinventory.Snapshot{}, err
	}
	// Shared host inventory is cached, while GPU process occupancy is the
	// admission and residency freshness signal. Reuse the stable host facts but
	// refresh that dynamic process sample before capacity decisions.
	snapshot, err = hostinventory.SystemCollector().RefreshNvidiaGPUProcesses(ctx, snapshot)
	if err != nil {
		return snapshot, err
	}
	// An unmeasured utilization stays nil, and admission then falls back to the
	// load average with a visible warning instead of treating it as a zero.
	if util, utilErr := cpu.Finish(ctx); utilErr == nil {
		snapshot.CPU.Utilization = &util
	}
	return snapshot, nil
}

// StaticSource is a CapacitySource returning a fixed snapshot (tests, and the
// CLI when a snapshot has already been fetched).
type StaticSource struct {
	Inventory hostinventory.Snapshot
	Err       error
}

// Snapshot returns the fixed snapshot.
func (s StaticSource) Snapshot(context.Context) (hostinventory.Snapshot, error) {
	return s.Inventory, s.Err
}

// ReadHostMemoryPressure reads fresh current memory-stall evidence. An unread
// sensor is not a measured zero and retains the legacy swap-occupancy fallback.
func ReadHostMemoryPressure() hostpressure.Reading {
	if runtime.GOOS != "linux" {
		return hostpressure.NewUnread("host-psi", "memory PSI is unavailable on this host")
	}
	const path = "/proc/pressure/memory"
	raw, err := os.ReadFile(path)
	if err != nil {
		return hostpressure.NewUnread("linux:"+path, err.Error())
	}
	value, ok := hostpressure.ParsePSISomeAvg10(string(raw))
	if !ok || !validPressurePercent(value) {
		return hostpressure.NewUnread("linux:"+path, "memory PSI some.avg10 is missing or invalid")
	}
	return hostpressure.NewRead(value, "linux:"+path)
}

// MemoryPressurePolicy applies the one canonical pressure classification before
// pure Decide. It is shared by the public broker, CLI claims and resource
// lifecycle admission. A nil reader leaves injected snapshots unchanged.
// A clear measured PSI suppresses only the legacy occupancy gate; RAM fit,
// ledger commitments and reclaim protections still run in Decide.
func MemoryPressurePolicy(policy Policy, reader func() hostpressure.Reading) (Policy, error) {
	if reader == nil {
		return policy, nil
	}
	cwd, _ := os.Getwd()
	bars, err := setpoint.Resolve(os.Environ(), cwd)
	if err != nil {
		return policy, fmt.Errorf("memory pressure threshold unavailable: %w", err)
	}
	bar, ok := bars.Bar(setpoint.CellMemoryPSI)
	if !ok || bar.Max == nil || !validPressurePercent(*bar.Max) {
		return policy, fmt.Errorf("memory pressure threshold unavailable: setpoint %s has no valid maximum", setpoint.CellMemoryPSI)
	}
	reading := reader()
	if reading.State != hostpressure.Read || !validPressurePercent(reading.Value) {
		return policy, nil
	}
	if reading.Value >= *bar.Max {
		return policy, fmt.Errorf("%w: host memory PSI some.avg10 %.2f%% is at or above setpoint %s maximum %.2f%%", ErrMemoryPressure, reading.Value, setpoint.CellMemoryPSI, *bar.Max)
	}
	policy.SwapPressureThresholdPct = 0
	return policy, nil
}

// PressureReader picks the memory-pressure reader for a decision: the injected
// one, or the host's when the host itself is being sensed. A decision over an
// injected snapshot with no injected reading has none.
func PressureReader(injected func() hostpressure.Reading, sensingHost bool) func() hostpressure.Reading {
	if injected == nil && sensingHost {
		return ReadHostMemoryPressure
	}
	return injected
}

// DecideUnderPressure is Decide after the one memory-pressure reading. Measured
// pressure is the model's pressured pool; a pressure threshold that cannot be
// resolved is a pool that could not be sensed. Every admission path, and the
// dry run, decides through it.
func DecideUnderPressure(req CapacityRequest, snapshot hostinventory.Snapshot, ledger []CapacityClaim, policy Policy, now time.Time, reader func() hostpressure.Reading) Verdict {
	if req.ResourceKind == ResourceKindRAM {
		var err error
		if policy, err = MemoryPressurePolicy(policy, reader); err != nil {
			refusal := kernel.Unsensed
			if errors.Is(err, ErrMemoryPressure) {
				refusal = kernel.Pressured
			}
			return Verdict{Kind: VerdictDeny, Refusal: string(refusal), Reason: err.Error()}
		}
	}
	return Decide(req, snapshot, ledger, policy, now)
}

// ErrMemoryPressure marks a refusal because the host is measurably stalling on
// memory. It is the model's pressured pool, read from PSI.
var ErrMemoryPressure = errors.New("memory is under pressure")

func validPressurePercent(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 100
}
