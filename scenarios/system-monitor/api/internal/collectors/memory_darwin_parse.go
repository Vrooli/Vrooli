package collectors

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/darwinsys"
)

const darwinMemoryProvenance = "macOS hw.memsize + host_statistics64(HOST_VM_INFO64) free+inactive"

// darwinSwapUsage parses struct xsw_usage: total, available, used, page size.
// vm.swapusage is a native sysctl structure; its second uint64 is available
// swap. The third is used and must never be mistaken for free capacity.
func darwinSwapUsage(raw []byte) (total, free uint64, err error) {
	if len(raw) < 24 {
		return 0, 0, fmt.Errorf("vm.swapusage returned %d bytes", len(raw))
	}
	return binary.LittleEndian.Uint64(raw[0:8]), binary.LittleEndian.Uint64(raw[8:16]), nil
}

// darwinMemoryReading uses the same conservative availability definition as
// hostinventory: free plus inactive pages. Free already includes speculative
// pages, so adding speculative separately would overstate available memory.
func darwinMemoryReading(total uint64, stats darwinsys.VMStatistics64, statsErr error, swapTotal, swapFree, pageSize uint64) platformMemoryReading {
	if statsErr != nil {
		return platformMemoryReading{status: "failed", reason: "host_statistics64: " + statsErr.Error(), provenance: darwinMemoryProvenance}
	}
	if total == 0 || total > math.MaxInt64 || pageSize == 0 || swapFree > swapTotal {
		return platformMemoryReading{status: "failed", reason: "Darwin memory counters are missing or inconsistent", provenance: darwinMemoryProvenance}
	}
	freeAndInactive := uint64(stats.FreeCount) + uint64(stats.InactiveCount)
	if freeAndInactive > math.MaxUint64/pageSize {
		return platformMemoryReading{status: "failed", reason: "Darwin available page count overflows byte capacity", provenance: darwinMemoryProvenance}
	}
	available := freeAndInactive * pageSize
	if available > total {
		return platformMemoryReading{status: "failed", reason: fmt.Sprintf("Darwin available memory %d exceeds total physical memory %d", available, total), provenance: darwinMemoryProvenance}
	}
	reading := memoryReadingFromBytes(total, available, swapTotal, swapFree, darwinMemoryProvenance)
	return reading
}
