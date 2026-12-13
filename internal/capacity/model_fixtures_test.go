package capacity

import (
	"sort"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

// seenLoaded returns the claim as a sweep that attributed its GPU processes
// leaves it: the whole grant visible to host sensing at `at`.
func seenLoaded(c CapacityClaim, at time.Time) CapacityClaim {
	c.ObservedBytes, c.ObservedPeakBytes, c.ObservedAt = c.AmountBytes, c.AmountBytes, &at
	return c
}

// unloadable gives a claim a rung to step down to. A claim with no lower rung
// has no way to return capacity and is never a reclaim target.
func unloadable(c CapacityClaim) CapacityClaim {
	c.DegradeProfile = &DegradeProfile{
		Steps: []DegradeStep{{Label: "gpu", AmountBytes: c.AmountBytes}, {Label: ResidencyBackendUnloaded, AmountBytes: 0}},
		Apply: DegradeApply{Verb: "capacity", Argv: []string{"degrade", "--to", "{label}"}},
	}
	return c
}

// residentSnapshot is a host whose GPU 0 has totalGiB and whose GPU processes
// belong to the named owners, with a complete process probe taken at `at`. The
// attributor maps each process to its owner, so a sweep attributes the use.
func residentSnapshot(at time.Time, totalGiB int64, residents map[string]int64) (hostinventory.Snapshot, fakeAttributor) {
	owners := make([]string, 0, len(residents))
	for owner := range residents {
		owners = append(owners, owner)
	}
	sort.Strings(owners)
	attributor := fakeAttributor{}
	var processes []hostinventory.GPUProcess
	var used int64
	for i, owner := range owners {
		pid := 9000 + i
		processes = append(processes, hostinventory.GPUProcess{GPUIndex: 0, PID: pid, ProcessName: owner, UsedBytes: uint64(residents[owner] * gib)})
		attributor[pid] = Attribution{OwnerID: owner}
		used += residents[owner]
	}
	snapshot := snapshotWithProcs(processes...)
	snapshot.GPUs[0].VRAMBytes, snapshot.GPUs[0].VRAMUsedBytes = uint64(totalGiB*gib), uint64(used*gib)
	snapshot.FieldProvenance = map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: at}}
	return snapshot, attributor
}
