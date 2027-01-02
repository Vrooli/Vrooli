package metricshttp

import (
	"testing"
	"time"
)

func TestTrafficDatesEndAtLastPostgresMicrosecond(t *testing.T) {
	start, end := dates("2026-12-31", "2026-12-31")
	if !end.Equal(start.Add(24*time.Hour - time.Microsecond)) {
		t.Fatalf("end date can round into the next reporting period: %v", end)
	}
}
