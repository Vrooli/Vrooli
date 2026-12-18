//go:build linux

package collectors

import (
	"context"
	"testing"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

func TestLinuxMemoryCollectorRejectsInconsistentCapacity(t *testing.T) {
	reading := collectPlatformMemory(context.Background(), NewMemoryCollector(), hostinventory.Snapshot{
		Memory: hostinventory.Memory{TotalBytes: 100, AvailableBytes: 101},
	})
	if reading.status != "failed" || reading.reason == "" {
		t.Fatalf("inconsistent memory snapshot = %+v, want explicit failed state", reading)
	}
	if reading.usage != 0 || len(reading.details) != 0 {
		t.Fatalf("inconsistent snapshot leaked measurements: %+v", reading)
	}
}
