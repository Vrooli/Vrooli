package capacity

import (
	"fmt"
	"strconv"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// This file is the only place the ledger and the host snapshot are read as the
// capacity model (packages/capacity/kernel, proved in
// tools/capacity-model/Capacity.lean). Admission, reclaim eligibility and free
// headroom all go through it, so there is one accounting rule.

const (
	percentScale = 100
	// milliPerCore is the CPU claim unit: one core is 1000 millicores.
	milliPerCore = 1000
)

// tierOf reads a stored priority rank as a model tier.
func tierOf(priority int) kernel.Tier {
	switch {
	case priority >= PriorityInteractive:
		return kernel.Interactive
	case priority >= PriorityService:
		return kernel.Service
	default:
		return kernel.Batch
	}
}

// poolOf names the pool a claim or request draws on. The ledger records a GPU
// by index, and an absent index means GPU 0.
func poolOf(resourceKind string, gpuIndex *int) kernel.Pool {
	switch resourceKind {
	case ResourceKindVRAM:
		return kernel.VRAM("index-" + strconv.Itoa(gpuIndexValue(gpuIndex)))
	case ResourceKindCPU:
		return kernel.CPU
	default:
		return kernel.RAM
	}
}

func gpuIndexValue(index *int) int {
	if index == nil {
		return 0
	}
	return *index
}

func sameGPU(a, b *int) bool { return gpuIndexValue(a) == gpuIndexValue(b) }

// sensePool reads one pool from a host snapshot. problem is non-empty when the
// pool is absent or could not be sensed; warn qualifies a reading that is usable
// but degraded.
func sensePool(resourceKind string, gpuIndex *int, snapshot hostinventory.Snapshot) (pool kernel.Pool, state kernel.PoolState, warn, problem string) {
	pool = poolOf(resourceKind, gpuIndex)
	switch resourceKind {
	case ResourceKindVRAM:
		gpu, found := selectGPU(gpuIndex, snapshot.GPUs)
		if !found {
			return pool, state, "", "no matching GPU available for vram request"
		}
		// The inventory's byte accessors return zero for unavailable counters.
		// Only an explicit measurement can establish that a device is empty.
		total, used := gpu.MeasuredVRAM()
		if total == nil {
			return pool, state, "", fmt.Sprintf("GPU %d dedicated memory capacity is unknown", gpu.Index)
		}
		if used == nil {
			return pool, state, "", fmt.Sprintf("GPU %d memory usage is unavailable", gpu.Index)
		}
		if gpu.VRAMReservedBytes > uint64(*total-*used) {
			return pool, state, "", fmt.Sprintf("GPU %d driver reserve exceeds capacity", gpu.Index)
		}
		return pool, kernel.PoolState{Total: *total, Reserve: int64(gpu.VRAMReservedBytes), Observed: *used, Sensed: true}, "", ""
	case ResourceKindRAM:
		total := int64(snapshot.Memory.TotalBytes)
		if total <= 0 {
			return pool, state, "", "host RAM total is unknown"
		}
		return pool, kernel.PoolState{Total: total, Observed: max(total-int64(snapshot.Memory.AvailableBytes), 0), Sensed: true}, "", ""
	case ResourceKindCPU:
		if snapshot.CPU.Cores <= 0 {
			return pool, state, "", "host CPU capacity is unknown"
		}
		used, warn := observedCPUMillis(snapshot)
		return pool, kernel.PoolState{Total: int64(snapshot.CPU.Cores) * milliPerCore, Observed: used, Sensed: true}, warn, ""
	default:
		return pool, state, "", fmt.Sprintf("unknown resource kind %q", resourceKind)
	}
}

// observedCPUMillis estimates how much CPU the host is already using, in the
// same millicore unit the claims use.
//
// Measured utilization is the signal: the share of CPU time spent running user,
// kernel, interrupt and stolen work over a short window (hostinventory.CPUUtilization).
// Time a CPU sits idle waiting on disk is idle, and memory or I/O stalls are
// their own pressure signals, so neither is allowed to pose as CPU use.
//
// The load average is only a labelled fallback. Linux load counts every task in
// uninterruptible sleep, so under swap or disk thrash it reads 75-100 on a
// 32-core host whose CPUs are 85% idle. A snapshot with no CPU signal at all
// reports 0 used, with a warning.
func observedCPUMillis(snapshot hostinventory.Snapshot) (int64, string) {
	total := int64(snapshot.CPU.Cores) * milliPerCore
	if u := snapshot.CPU.Utilization; u != nil && u.Busy >= 0 {
		return min(int64(u.Busy*float64(total)), total), ""
	}
	perCore := snapshot.Load.NormalizedLoad1
	if perCore <= 0 && snapshot.Load.Load1 > 0 && snapshot.CPU.Cores > 0 {
		perCore = snapshot.Load.Load1 / float64(snapshot.CPU.Cores)
	}
	if perCore <= 0 {
		return 0, "host CPU load is unknown; admission is treating the host as idle"
	}
	return max(min(int64(perCore*float64(total)), total), 0),
		"host CPU utilization is not measured; load average (which counts tasks blocked on I/O) is used as a conservative proxy"
}

// SwapPressure reports the conservative occupancy fallback used when fresh
// memory PSI is unavailable. It does not establish current paging: cold pages
// can stay swapped out after pressure subsides. A host with no swap configured
// is not under swap pressure.
func SwapPressure(snapshot hostinventory.Snapshot, thresholdPct int) bool {
	if thresholdPct <= 0 || snapshot.Swap.TotalBytes == 0 {
		return false
	}
	usedPct := percentScale * (1 - float64(snapshot.Swap.FreeBytes)/float64(snapshot.Swap.TotalBytes))
	return usedPct >= float64(thresholdPct)
}

// selectGPU picks the GPU matching the requested index, defaulting to index 0,
// then to the first GPU present.
func selectGPU(index *int, gpus []hostinventory.GPU) (hostinventory.GPU, bool) {
	if len(gpus) == 0 {
		return hostinventory.GPU{}, false
	}
	want := gpuIndexValue(index)
	for _, g := range gpus {
		if g.Index == want {
			return g, true
		}
	}
	if index != nil {
		return hostinventory.GPU{}, false
	}
	return gpus[0], true
}

// leaseOf reads one claim as a model lease on its pool.
//
// The ledger owns expiry: a resident claim is renewed by observed presence and
// preserved while sensing is unknown, so a claim the ledger still lists in an
// active status is live here whatever its heartbeat deadline says.
func leaseOf(c CapacityClaim, policy Policy, now time.Time) kernel.Lease {
	pool := poolOf(c.ResourceKind, c.GPUIndex)
	return kernel.Lease{
		ID:        c.ClaimID,
		Tier:      tierOf(c.Priority),
		Held:      kernel.Demand{pool: c.AmountBytes},
		Floor:     kernel.Demand{pool: reclaimFloor(c)},
		Seen:      kernel.Demand{pool: seenBytes(c, now)},
		Deadline:  now,
		Released:  !IsActiveClaimStatus(c.Status),
		Active:    c.ActivityState != ActivityIdle,
		IdleSince: IdleSince(c),
		Grace:     effectiveIdleGrace(c, policy),
		Yields:    c.YieldWhenIdle,
		Pinned:    c.Protected,
	}
}

// leasesOn reads the claims that draw on one pool.
func leasesOn(pool kernel.Pool, ledger []CapacityClaim, policy Policy, now time.Time) []kernel.Lease {
	leases := make([]kernel.Lease, 0, len(ledger))
	for _, c := range ledger {
		if poolOf(c.ResourceKind, c.GPUIndex) == pool {
			leases = append(leases, leaseOf(c, policy, now))
		}
	}
	return leases
}

// reclaimFloor is what a claim keeps when reclaimed: its lowest profile rung.
// A claim with no lower rung has no way to give capacity back, so it keeps
// everything and is never a reclaim target. Recording a preemption does not
// stop the owner, so it returns nothing either.
func reclaimFloor(c CapacityClaim) int64 {
	floor := c.AmountBytes
	if c.DegradeProfile != nil {
		for _, step := range c.DegradeProfile.Steps {
			floor = min(floor, step.AmountBytes)
		}
	}
	return floor
}

// seenBytes is the part of a claim's use that host sensing shows and
// attributes to it: its last attributed sample. GPU processes are attributed to
// owners, and a holder's work to its RAM claims (operation_memory.go); a claim
// that was never sampled is unknown and counts in full on top of the
// observation. An old sample can hide other users of the device. Admission
// projects the exact sample for this decision. Observational callers also
// discard telemetry outside the liveness window.
func seenBytes(c CapacityClaim, now time.Time) int64 {
	if c.ObservedAt == nil {
		return 0
	}
	switch c.ResourceKind {
	case ResourceKindVRAM, ResourceKindRAM:
		if age := now.Sub(*c.ObservedAt); age < 0 || age > DefaultHeartbeatTTL {
			return 0
		}
		return c.ObservedBytes
	default:
		return 0
	}
}

func effectiveIdleGrace(c CapacityClaim, policy Policy) time.Duration {
	if c.IdleGrace > 0 {
		return c.IdleGrace
	}
	return policy.IdleGrace
}

// modelPolicy reads the admission levers the model uses. A zero idle-yield
// floor (a Policy built without DefaultPolicy) is batch, not "anyone".
func modelPolicy(policy Policy) kernel.Policy {
	floor := policy.IdleYieldFloor
	if floor <= 0 {
		floor = PriorityBatch
	}
	return kernel.Policy{YieldFloor: tierOf(floor)}
}

// reclaimEligibleFor reports whether a claim may be reclaimed right now for a
// requester of the given priority: it gives way to that tier (or opted into
// idle-yield) and its owner has reported idle for its full grace.
func reclaimEligibleFor(c CapacityClaim, requesterPriority int, policy Policy, now time.Time) bool {
	lease := leaseOf(c, policy, now)
	return lease.Live(now) && kernel.IdleFor(lease, now) &&
		kernel.YieldsTo(modelPolicy(policy), lease, kernel.Request{Tier: tierOf(requesterPriority)})
}

// FreeCapacity is the free capacity of one pool as admission counts it: the
// total less what sensing shows and what live claims have yet to load. ok is
// false when the pool is absent or could not be sensed.
func FreeCapacity(resourceKind string, gpuIndex *int, snapshot hostinventory.Snapshot, ledger []CapacityClaim, policy Policy, now time.Time) (free int64, ok bool) {
	free, _, ok = PoolRoom(resourceKind, gpuIndex, snapshot, ledger, policy, now)
	return free, ok
}

// PoolRoom is FreeCapacity with the pool's total beside it.
func PoolRoom(resourceKind string, gpuIndex *int, snapshot hostinventory.Snapshot, ledger []CapacityClaim, policy Policy, now time.Time) (free, total int64, ok bool) {
	pool, state, _, problem := sensePool(resourceKind, gpuIndex, snapshot)
	if problem != "" {
		return 0, 0, false
	}
	free, ok = kernel.Free(kernel.Host{pool: state}, leasesOn(pool, ledger, policy, now), now, pool)
	return free, state.Total, ok
}
