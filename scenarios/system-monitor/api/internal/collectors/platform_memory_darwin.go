//go:build darwin

package collectors

import (
	"context"
	"fmt"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/darwinsys"
	"golang.org/x/sys/unix"
)

func collectPlatformMemory(context.Context, *MemoryCollector, hostinventory.Snapshot) platformMemoryReading {
	total, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return platformMemoryReading{status: "failed", reason: fmt.Sprintf("hw.memsize: %v", err), provenance: darwinMemoryProvenance}
	}
	rawSwap, swapErr := unix.SysctlRaw("vm.swapusage")
	if swapErr != nil {
		return platformMemoryReading{status: "failed", reason: "vm.swapusage: " + swapErr.Error(), provenance: darwinMemoryProvenance}
	}
	swapTotal, swapFree, parseErr := darwinSwapUsage(rawSwap)
	if parseErr != nil {
		return platformMemoryReading{status: "failed", reason: parseErr.Error(), provenance: "darwin vm.swapusage"}
	}
	stats, statsErr := darwinsys.HostStatistics64()
	return darwinMemoryReading(total, stats, statsErr, swapTotal, swapFree, uint64(unix.Getpagesize()))
}
