package services

import (
	"math"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestPressureStateDoesNotPromoteExplicitNonMeasuredValue(t *testing.T) {
	for _, status := range []string{"failed", "unsupported", "stale", "not_yet_sampled"} {
		t.Run(status, func(t *testing.T) {
			state := pressureState(&collectors.MetricData{Values: map[string]interface{}{
				"swap_in_per_second": float64(0), "swap_in_per_second_status": status,
				"swap_in_per_second_reason": "collector state is authoritative", "paging_provenance": "native paging seam",
			}}, "swap_in_per_second", "", "")
			if state.Status != status || state.Value != 0 || state.Reason != "collector state is authoritative" || state.Provenance != "native paging seam" {
				t.Fatalf("projected state = %+v; explicit status/value/reason/source must survive", state)
			}
		})
	}
}

func TestPressureStateRequiresValidMeasuredEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values map[string]interface{}
	}{
		{name: "missing scalar", values: map[string]interface{}{"cpu_psi_some_avg10_status": "measured"}},
		{name: "missing status", values: map[string]interface{}{"cpu_psi_some_avg10": float64(0)}},
		{name: "missing observation time", values: map[string]interface{}{"cpu_psi_some_avg10": float64(0), "cpu_psi_some_avg10_status": "measured"}},
		{name: "nan", values: map[string]interface{}{"cpu_psi_some_avg10": math.NaN(), "cpu_psi_some_avg10_status": "measured"}},
		{name: "infinite", values: map[string]interface{}{"cpu_psi_some_avg10": math.Inf(1), "cpu_psi_some_avg10_status": "measured"}},
		{name: "negative", values: map[string]interface{}{"cpu_psi_some_avg10": float64(-1), "cpu_psi_some_avg10_status": "measured"}},
		{name: "psi above range", values: map[string]interface{}{"cpu_psi_some_avg10": float64(101), "cpu_psi_some_avg10_status": "measured"}},
		{name: "ratio above range", values: map[string]interface{}{"compaction_failure_ratio": float64(1.1), "compaction_failure_ratio_status": "measured"}},
		{name: "fractional order", values: map[string]interface{}{"fragmentation_max_free_order": float64(2.5), "fragmentation_status": "measured"}},
		{name: "unknown status", values: map[string]interface{}{"cpu_psi_some_avg10": float64(0), "cpu_psi_some_avg10_status": "green"}},
		{name: "wrong status type", values: map[string]interface{}{"cpu_psi_some_avg10": float64(0), "cpu_psi_some_avg10_status": true}},
		{name: "empty status", values: map[string]interface{}{"cpu_psi_some_avg10": float64(0), "cpu_psi_some_avg10_status": ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := "cpu_psi_some_avg10"
			if tc.name == "ratio above range" {
				key = "compaction_failure_ratio"
			}
			if tc.name == "fractional order" {
				key = "fragmentation_max_free_order"
			}
			statusKey := key + "_status"
			if key == "fragmentation_max_free_order" {
				statusKey = "fragmentation_status"
			}
			state := pressureState(&collectors.MetricData{Values: tc.values}, key, statusKey, "")
			if state.Status != "failed" || state.Value != 0 {
				t.Fatalf("invalid evidence projected as %+v", state)
			}
		})
	}
}

func TestPressureStatePreservesUnitsSourceTimestampAndMeasuredZero(t *testing.T) {
	when := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ key, statusKey, sourceKey, source, units string }{
		{"swap_in_per_second", "swap_in_per_second_status", "paging_provenance", "linux /proc/vmstat", "pages per second"},
		{"cpu_psi_some_avg10", "cpu_psi_some_avg10_status", "cpu_psi_provenance", "linux /proc/pressure/cpu", "percent"},
		{"fragmentation_low_order_share", "fragmentation_status", "fragmentation_provenance", "linux /proc/buddyinfo", "ratio"},
		{"fragmentation_max_free_order", "fragmentation_status", "fragmentation_provenance", "linux /proc/buddyinfo", "order"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			state := pressureState(&collectors.MetricData{Timestamp: when, Values: map[string]interface{}{
				tc.key: float64(0), tc.statusKey: "measured", tc.sourceKey: tc.source,
			}}, tc.key, tc.statusKey, "")
			if state.Status != "measured" || state.Value != 0 || state.Units != tc.units || state.Provenance != tc.source || !state.ObservedAt.Equal(when) {
				t.Fatalf("measured evidence = %+v", state)
			}
		})
	}
}

func TestPopulatePressureDetailsKeepsCollectorMetadataBySignalFamily(t *testing.T) {
	data := &collectors.MetricData{Timestamp: time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC), Values: map[string]interface{}{
		"swap_in_per_second": float64(2), "swap_in_per_second_status": "measured", "paging_provenance": "linux /proc/vmstat",
		"fragmentation_max_free_order": float64(4), "fragmentation_low_order_share": float64(.25), "fragmentation_status": "measured", "fragmentation_provenance": "linux /proc/buddyinfo",
		"compact_stall_per_second": float64(3), "compact_stall_rate_status": "measured",
	}}
	memory := &models.MemoryMetrics{}
	populatePressureDetails(memory, data)
	if got := memory.Paging.SwapInPerSecond; got.Status != "measured" || got.Units != "pages per second" || got.Provenance != "linux /proc/vmstat" {
		t.Fatalf("paging detail = %+v", got)
	}
	if got := memory.Fragmentation.MaxFreeOrder; got.Status != "measured" || got.Units != "order" || got.Provenance != "linux /proc/buddyinfo" {
		t.Fatalf("fragmentation detail = %+v", got)
	}
	if got := memory.Fragmentation.CompactionRates["compact_stall"]; got.Status != "measured" || got.Units != "operations per second" || got.Provenance != "linux /proc/buddyinfo" {
		t.Fatalf("compaction detail = %+v", got)
	}
}
