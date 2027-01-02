package collectors

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/darwinsys"
)

func TestDarwinSwapUsageReadsAvailableRatherThanUsedField(t *testing.T) {
	raw := make([]byte, 24)
	binary.LittleEndian.PutUint64(raw[0:8], 1000)
	binary.LittleEndian.PutUint64(raw[8:16], 600)
	binary.LittleEndian.PutUint64(raw[16:24], 400)
	total, free, err := darwinSwapUsage(raw)
	if err != nil || total != 1000 || free != 600 {
		t.Fatalf("vm.swapusage total/free = %d/%d, err=%v; want 1000/600", total, free, err)
	}
}

func TestDarwinMemoryReadingUsesFreePlusInactiveAndKeepsSwap(t *testing.T) {
	reading := darwinMemoryReading(100*4096, darwinsys.VMStatistics64{
		FreeCount: 10, InactiveCount: 15, SpeculativeCount: 900,
	}, nil, 10*4096, 3*4096, 4096)
	if reading.status != "measured" || reading.provenance != darwinMemoryProvenance {
		t.Fatalf("reading = %+v", reading)
	}
	_, hasCached := reading.details["cached"]
	_, hasBuffers := reading.details["buffers"]
	if reading.details["available"] != 25*4096 || reading.details["used"] != 75*4096 || hasCached || hasBuffers {
		t.Fatalf("physical details = %+v; expected free+inactive only, without unsupported cache/buffer values", reading.details)
	}
	if reading.swap["total"] != int64(10*4096) || reading.swap["used"] != int64(7*4096) {
		t.Fatalf("swap = %+v", reading.swap)
	}
}

func TestDarwinMemoryReadingFailsClosedForMissingOrInconsistentEvidence(t *testing.T) {
	stats := darwinsys.VMStatistics64{FreeCount: 1}
	for name, reading := range map[string]platformMemoryReading{
		"native error":            darwinMemoryReading(4096, stats, errors.New("Mach failure"), 0, 0, 4096),
		"available exceeds total": darwinMemoryReading(4096, stats, nil, 0, 0, 8192),
		"swap free exceeds total": darwinMemoryReading(4096, stats, nil, 1, 2, 4096),
		"zero page size":          darwinMemoryReading(4096, stats, nil, 0, 0, 0),
	} {
		t.Run(name, func(t *testing.T) {
			if reading.status != "failed" || reading.usage != 0 {
				t.Fatalf("invalid memory evidence appeared healthy: %+v", reading)
			}
		})
	}
}
