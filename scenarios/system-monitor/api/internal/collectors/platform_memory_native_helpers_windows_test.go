//go:build windows

package collectors

import "testing"

func TestWindowsMemoryReadingDoesNotInventCacheOrBufferMeasurements(t *testing.T) {
	reading := memoryReadingFromBytes(16_000, 4_000, 8_000, 6_000, "Windows GlobalMemoryStatusEx")
	if reading.status != "measured" {
		t.Fatalf("status = %q, want measured", reading.status)
	}
	for _, key := range []string{"cached", "buffers"} {
		if _, ok := reading.details[key]; ok {
			t.Errorf("%s must be unavailable because GlobalMemoryStatusEx does not report it", key)
		}
	}
	if reading.details["total"] != 16_000 || reading.details["available"] != 4_000 || reading.details["used"] != 12_000 {
		t.Fatalf("measured memory details = %#v", reading.details)
	}
}
