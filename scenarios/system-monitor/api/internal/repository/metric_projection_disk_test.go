package repository

import (
	"testing"
	"time"
)

func TestDiskRateUnavailableStatesDoNotBorrowCycleTime(t *testing.T) {
	cycleTime := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for _, status := range []string{"failed", "unsupported", "not_yet_sampled"} {
		t.Run(status, func(t *testing.T) {
			state := diskRateMetricState("cycle", cycleTime, map[string]interface{}{
				"read_rate_status": status,
				"read_rate_reason": "fixture unavailable",
				"read_rate":        float64(0),
			}, "read_rate")
			if state.Status != status || !state.ObservedAt.IsZero() {
				t.Fatalf("state = %+v, want %s without a source observation time", state, status)
			}
		})
	}
}

func TestDiskRateStaleStatePreservesOnlyLastValidObservationTime(t *testing.T) {
	cycleTime := time.Date(2026, 12, 8, 12, 2, 0, 0, time.UTC)
	lastValid := cycleTime.Add(-time.Minute)
	state := diskRateMetricState("cycle", cycleTime, map[string]interface{}{
		"read_rate_status":      "stale",
		"read_rate_reason":      "sample exceeded freshness budget",
		"read_rate_observed_at": lastValid.Format(time.RFC3339Nano),
		"read_rate":             float64(2),
	}, "read_rate")
	if state.Status != "stale" || !state.ObservedAt.Equal(lastValid) {
		t.Fatalf("stale state = %+v, want the retained last-valid time", state)
	}
}
