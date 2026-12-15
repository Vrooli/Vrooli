package collectors

import (
	"math"
	"testing"
	"time"
)

func TestDiskUsageObservationNamesNativeAvailableBytes(t *testing.T) {
	at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	got := diskUsageObservation(DiskUsage{TotalBytes: 1000, UsedBytes: 800, AvailableBytes: 150, UsedPercent: 800.0 / 950.0 * 100}, at)
	if got["available"] != int64(150) || got["free"] != nil {
		t.Fatalf("disk observation fields = %#v; want available=150 and no ambiguous free alias", got)
	}
	if got["observed_at"] != at || got["status"] != "measured" || got["provenance"] == "" {
		t.Fatalf("disk observation evidence = %#v", got)
	}
}

func TestDiskUsageFromUsesWritableCapacityAndPreservesAvailableBytes(t *testing.T) {
	got, err := diskUsageFrom(1000, 200, 150)
	if err != nil {
		t.Fatal(err)
	}
	wantPercent := 800.0 / 950.0 * 100
	if got.UsedBytes != 800 || got.AvailableBytes != 150 || got.UsedPercent-wantPercent > 1e-12 || wantPercent-got.UsedPercent > 1e-12 {
		t.Fatalf("disk usage = %+v; want used 800, available 150, utilization based on writable capacity", got)
	}
}

func TestCheckedBlockBytesRejectsInvalidSizesAndOverflow(t *testing.T) {
	if got, err := checkedBlockBytes(12, 4096); err != nil || got != 49152 {
		t.Fatalf("checkedBlockBytes(12,4096) = %d, %v", got, err)
	}
	for _, test := range []struct {
		name      string
		blocks    uint64
		blockSize int64
	}{
		{name: "zero block size", blocks: 10, blockSize: 0},
		{name: "negative block size", blocks: 10, blockSize: -4096},
		{name: "overflow", blocks: math.MaxInt64, blockSize: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, err := checkedBlockBytes(test.blocks, test.blockSize); err == nil {
				t.Fatalf("checkedBlockBytes(%d,%d) = %d, want rejection", test.blocks, test.blockSize, got)
			}
		})
	}
}

func TestDiskUsageFromRejectsInconsistentNativeCounters(t *testing.T) {
	for _, test := range []struct {
		name                string
		total, free, usable int64
	}{
		{name: "zero total", total: 0, free: 0, usable: 0},
		{name: "negative total", total: -1, free: 0, usable: 0},
		{name: "negative free", total: 100, free: -1, usable: 0},
		{name: "free exceeds total", total: 100, free: 101, usable: 0},
		{name: "negative available", total: 100, free: 50, usable: -1},
		{name: "available exceeds free", total: 100, free: 50, usable: 51},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, err := diskUsageFrom(test.total, test.free, test.usable); err == nil {
				t.Fatalf("diskUsageFrom(%d,%d,%d) = %+v, want rejection", test.total, test.free, test.usable, got)
			}
		})
	}
}
