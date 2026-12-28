package capacity

import (
	"context"
	"fmt"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
)

// ProcessBytes samples current GPU memory for a worker on this device.
// Workers spanning devices and incomplete observations cannot establish
// single-device residency. This measures allocation, not GPU utilization.
func (g GPUIdentity) ProcessBytes(ctx context.Context, pid int) (uint64, error) {
	snap, err := (internalcapacity.HostInventorySource{}).Snapshot(ctx)
	if err != nil {
		return 0, err
	}
	return g.processBytes(snap, pid)
}

func (g GPUIdentity) processBytes(snap hostinventory.Snapshot, pid int) (uint64, error) {
	if g.UUID == "" || pid <= 0 || !snap.HasVendorTool(hostinventory.ToolNvidiaSMI) || snap.ProbeStatuses["nvidia_gpu_processes"] != "ok" || snap.ProbeStatuses["nvidia_gpu"] != "ok" {
		return 0, fmt.Errorf("cannot verify GPU residency for pid %d", pid)
	}
	var used uint64
	for _, p := range snap.GPUProcesses {
		if p.PID != pid {
			continue
		}
		if p.GPUUUID != g.UUID || p.GPUIndex != g.Index || p.UsedBytes == 0 || used != 0 {
			return 0, fmt.Errorf("inconsistent GPU residency for pid %d on %s", pid, g.UUID)
		}
		used = p.UsedBytes
	}
	if used == 0 {
		return 0, fmt.Errorf("no GPU residency observed for pid %d on %s", pid, g.UUID)
	}
	return used, nil
}
