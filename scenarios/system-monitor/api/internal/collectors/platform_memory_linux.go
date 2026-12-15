//go:build linux

package collectors

import (
	"context"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

func collectPlatformMemory(_ context.Context, c *MemoryCollector, snapshot hostinventory.Snapshot) platformMemoryReading {
	if snapshot.Memory.TotalBytes == 0 || snapshot.Memory.TotalBytes > uint64(^uint64(0)>>1) || snapshot.Memory.AvailableBytes > snapshot.Memory.TotalBytes {
		return platformMemoryReading{status: "failed", reason: "Linux memory snapshot has missing or inconsistent capacity values", provenance: "linux /proc/meminfo"}
	}
	details := c.getMemoryDetails(snapshot)
	swap := c.getSwapUsage(snapshot)
	return platformMemoryReading{
		usage:      c.getMemoryUsage(snapshot),
		status:     "measured",
		provenance: "linux /proc/meminfo",
		details:    details,
		swap:       swap,
	}
}
