package repository

import (
	"math"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestHydratePressureMetricsPreservesStateUnitsSourceAndTime(t *testing.T) {
	at := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	response := &models.MetricsResponse{}
	HydrateMetricObservation(response, "pressure-cycle", at, "pressure", map[string]interface{}{
		"cpu_psi_some_avg10": float64(0), "cpu_psi_some_avg10_status": "measured", "cpu_psi_provenance": "linux /proc/pressure/cpu",
		"swap_traffic_pages_per_second": float64(0), "swap_traffic_rate_status": "measured", "paging_provenance": "linux /proc/vmstat",
		"pgmajfault_per_second": float64(3), "pgmajfault_rate_status": "measured", "pgmajfault_rate_reason": "",
		"fragmentation_max_free_order": float64(4), "fragmentation_status": "measured", "fragmentation_provenance": "linux /proc/buddyinfo",
	})
	for name, got := range map[string]models.MetricState{
		"CPU PSI":       response.CPUStallSomeAvg10,
		"swap traffic":  response.SwapTrafficState,
		"major faults":  response.MajorFaultsState,
		"fragmentation": response.FragmentationIndexState,
	} {
		if got.Status != "measured" || got.CycleID != "pressure-cycle" || !got.ObservedAt.Equal(at) || got.Provenance == "" || got.Units == "" {
			t.Errorf("%s history evidence = %+v", name, got)
		}
	}
	if response.CPUStallSomeAvg10.Units != "percent" || response.CPUStallSomeAvg10.Provenance != "linux /proc/pressure/cpu" || response.SwapTrafficState.Units != "pages per second" || response.MajorFaultsState.Units != "faults per second" || response.FragmentationIndexState.Units != "order" {
		t.Fatalf("pressure history metadata mismatch: cpu=%+v swap=%+v faults=%+v fragmentation=%+v", response.CPUStallSomeAvg10, response.SwapTrafficState, response.MajorFaultsState, response.FragmentationIndexState)
	}
}

func TestHydratePressureMetricsNeverPromotesInvalidStoredEvidence(t *testing.T) {
	at := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		values map[string]interface{}
		want   string
	}{
		{"failed with zero placeholder", map[string]interface{}{"swap_traffic_pages_per_second": float64(0), "swap_traffic_rate_status": "failed", "swap_traffic_rate_reason": "collector read failed"}, "failed"},
		{"stale with zero placeholder", map[string]interface{}{"cpu_psi_some_avg10": float64(0), "cpu_psi_some_avg10_status": "stale", "cpu_psi_some_avg10_reason": "old sample"}, "stale"},
		{"unknown status", map[string]interface{}{"cpu_psi_some_avg10": float64(0), "cpu_psi_some_avg10_status": "healthy"}, "failed"},
		{"wrong status type", map[string]interface{}{"cpu_psi_some_avg10": float64(0), "cpu_psi_some_avg10_status": true}, "failed"},
		{"psi out of range", map[string]interface{}{"cpu_psi_some_avg10": float64(101), "cpu_psi_some_avg10_status": "measured"}, "failed"},
		{"fractional fragmentation order", map[string]interface{}{"fragmentation_max_free_order": float64(2.5), "fragmentation_status": "measured"}, "failed"},
		{"measured missing scalar", map[string]interface{}{"cpu_psi_some_avg10_status": "measured"}, "failed"},
		{"measured missing time", map[string]interface{}{"cpu_psi_some_avg10": float64(0), "cpu_psi_some_avg10_status": "measured"}, "failed"},
		{"nonfinite scalar", map[string]interface{}{"cpu_psi_some_avg10": math.NaN(), "cpu_psi_some_avg10_status": "measured"}, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "measured missing time" {
				at = time.Time{}
			} else {
				at = time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
			}
			response := &models.MetricsResponse{}
			HydrateMetricObservation(response, "cycle", at, "pressure", tc.values)
			state := response.CPUStallSomeAvg10
			if tc.name == "failed with zero placeholder" {
				state = response.SwapTrafficState
			}
			if tc.name == "fractional fragmentation order" {
				state = response.FragmentationIndexState
			}
			if state.Status != tc.want || state.Value != 0 {
				t.Fatalf("hydrated pressure state = %+v, want %s without numeric value", state, tc.want)
			}
		})
	}
}

func TestHydrateCPUModeHistoryHonorsStatusAndObservationWitness(t *testing.T) {
	at := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	valid := &models.MetricsResponse{}
	HydrateMetricObservation(valid, "cpu-cycle", at, "cpu", map[string]interface{}{
		"mode_breakdown": map[string]interface{}{"iowait": float64(0)}, "mode_breakdown_status": "measured", "mode_breakdown_provenance": "linux /proc/stat",
	})
	if valid.CPUModeIowait.Status != "measured" || valid.CPUModeIowait.Value != 0 || valid.CPUModeIowait.Units != "percent" || valid.CPUModeIowait.Provenance != "linux /proc/stat" || !valid.CPUModeIowait.ObservedAt.Equal(at) {
		t.Fatalf("valid CPU mode history = %+v", valid.CPUModeIowait)
	}
	for _, tc := range []struct {
		name   string
		at     time.Time
		values map[string]interface{}
		want   string
	}{
		{"failed placeholder", at, map[string]interface{}{"mode_breakdown": map[string]interface{}{"iowait": float64(0)}, "mode_breakdown_status": "failed"}, "failed"},
		{"unknown status", at, map[string]interface{}{"mode_breakdown": map[string]interface{}{"iowait": float64(0)}, "mode_breakdown_status": "healthy"}, "failed"},
		{"out of range", at, map[string]interface{}{"mode_breakdown": map[string]interface{}{"iowait": float64(101)}, "mode_breakdown_status": "measured"}, "failed"},
		{"missing timestamp", time.Time{}, map[string]interface{}{"mode_breakdown": map[string]interface{}{"iowait": float64(0)}, "mode_breakdown_status": "measured"}, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := &models.MetricsResponse{}
			HydrateMetricObservation(response, "cpu-cycle", tc.at, "cpu", tc.values)
			if response.CPUModeIowait.Status != tc.want || response.CPUModeIowait.Value != 0 {
				t.Fatalf("CPU mode history = %+v; want %s without measurement value", response.CPUModeIowait, tc.want)
			}
		})
	}
}

func TestStoredPrimaryMetricFailsClosedOnInvalidStatusValueAndTime(t *testing.T) {
	at := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		collector string
		at        time.Time
		values    map[string]interface{}
		want      string
	}{
		{"unknown status", "cpu", at, map[string]interface{}{"usage_percent": float64(0), "status": "healthy"}, "failed"},
		{"wrong status type", "cpu", at, map[string]interface{}{"usage_percent": float64(0), "status": true}, "failed"},
		{"empty status", "cpu", at, map[string]interface{}{"usage_percent": float64(0), "status": ""}, "failed"},
		{"explicit failure with zero", "cpu", at, map[string]interface{}{"usage_percent": float64(0), "status": "failed"}, "failed"},
		{"timestamp missing", "cpu", time.Time{}, map[string]interface{}{"usage_percent": float64(0), "status": "measured"}, "failed"},
		{"percentage out of range", "gpu", at, map[string]interface{}{"total_usage_percent": float64(101), "status": "measured"}, "failed"},
		{"fractional connection count", "network", at, map[string]interface{}{"tcp_connections": float64(2.5), "status": "measured"}, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := storedMetricState("cycle", tc.at, tc.collector, tc.values)
			if state.Status != tc.want || state.Value != 0 {
				t.Fatalf("stored primary state = %+v; want %s without healthy value", state, tc.want)
			}
		})
	}
}

func TestHydrateSecondarySignalsPreservesStatusUnitsAndValidDomains(t *testing.T) {
	at := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		collector string
		key       string
		statusKey string
		value     interface{}
		status    interface{}
		want      string
		wantValue float64
		units     string
	}{
		{"network failed placeholder", "network", "established_rate_per_second", "established_rate_status", float64(0), "failed", "failed", 0, "connections/second"},
		{"network signed drain", "network", "established_rate_per_second", "established_rate_status", float64(-2), "measured", "measured", -2, "connections/second"},
		{"network malformed status", "network", "established_rate_per_second", "established_rate_status", float64(0), true, "failed", 0, "connections/second"},
		{"CPU load negative", "cpu", "normalized_load_1", "normalized_load_1_status", float64(-1), "measured", "failed", 0, "load/core"},
		{"CPU run queue fraction", "cpu", "run_queue_depth", "run_queue_depth_status", float64(1.5), "measured", "failed", 0, "processes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := &models.MetricsResponse{}
			HydrateMetricObservation(response, "cycle", at, tc.collector, map[string]interface{}{
				tc.key: tc.value, tc.statusKey: tc.status, tc.key + "_provenance": "fixture/native source",
			})
			var state models.MetricState
			switch tc.key {
			case "established_rate_per_second":
				state = response.NetworkEstablishedRate
			case "normalized_load_1":
				state = response.CPUNormalizedLoad1
			case "run_queue_depth":
				state = response.CPURunQueueDepth
			}
			if state.Status != tc.want || state.Value != tc.wantValue || state.Units != tc.units || state.Provenance != "fixture/native source" {
				t.Fatalf("hydrated state = %+v; want %s %s with source witness", state, tc.want, tc.units)
			}
		})
	}
}

func TestHydrateBandwidthDiskRateAndGPUProcessStatesFailClosed(t *testing.T) {
	at := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	t.Run("bandwidth timestamp missing", func(t *testing.T) {
		response := &models.MetricsResponse{}
		HydrateMetricObservation(response, "cycle", time.Time{}, "network", map[string]interface{}{
			"bandwidth": map[string]interface{}{"in_mbps": float64(0)}, "bandwidth_in_status": "measured",
		})
		if response.NetworkBandwidthIn.Status != "failed" || response.NetworkBandwidthIn.Value != 0 {
			t.Fatalf("bandwidth = %+v", response.NetworkBandwidthIn)
		}
	})
	t.Run("bandwidth malformed status", func(t *testing.T) {
		response := &models.MetricsResponse{}
		HydrateMetricObservation(response, "cycle", at, "network", map[string]interface{}{
			"bandwidth": map[string]interface{}{"in_mbps": float64(0)}, "bandwidth_in_status": true,
		})
		if response.NetworkBandwidthIn.Status != "failed" || response.NetworkBandwidthIn.Value != 0 {
			t.Fatalf("bandwidth = %+v", response.NetworkBandwidthIn)
		}
	})
	t.Run("disk rate negative", func(t *testing.T) {
		response := &models.MetricsResponse{}
		HydrateMetricObservation(response, "cycle", at, "disk_io", map[string]interface{}{
			"read_rate": float64(-1), "read_rate_status": "measured", "read_rate_units": "MB/s",
		})
		if response.DiskReadRateState.Status != "failed" || response.DiskReadRateState.Value != 0 {
			t.Fatalf("disk rate = %+v", response.DiskReadRateState)
		}
	})
	t.Run("GPU unsupported count hidden", func(t *testing.T) {
		response := &models.MetricsResponse{}
		HydrateMetricObservation(response, "cycle", at, "gpu", map[string]interface{}{
			"processes_count": float64(5), "processes_status": "unsupported",
		})
		if response.GPUProcessesState.Status != "unsupported" || response.GPUProcessesState.Value != 0 {
			t.Fatalf("GPU process state = %+v", response.GPUProcessesState)
		}
	})
	t.Run("GPU measurement requires source", func(t *testing.T) {
		response := &models.MetricsResponse{}
		HydrateMetricObservation(response, "cycle", at, "gpu", map[string]interface{}{
			"processes_count": float64(5), "processes_status": "ok", "processes_observed_at": at.Format(time.RFC3339Nano),
		})
		if response.GPUProcessesState.Status != "failed" || response.GPUProcessesState.Value != 0 {
			t.Fatalf("GPU process state = %+v", response.GPUProcessesState)
		}
	})
	t.Run("GPU stale inventory retains source time", func(t *testing.T) {
		observedAt := at.Add(-time.Minute)
		response := &models.MetricsResponse{}
		HydrateMetricObservation(response, "cycle", at, "gpu", map[string]interface{}{
			"processes_count": float64(5), "processes_status": "stale",
			"processes_observed_at": observedAt.Format(time.RFC3339Nano),
		})
		if response.GPUProcessesState.Status != "stale" || !response.GPUProcessesState.ObservedAt.Equal(observedAt) || response.GPUProcessesState.Value != 0 {
			t.Fatalf("GPU stale state = %+v", response.GPUProcessesState)
		}
		missingTime := &models.MetricsResponse{}
		HydrateMetricObservation(missingTime, "cycle", at, "gpu", map[string]interface{}{"processes_status": "stale"})
		if missingTime.GPUProcessesState.Status != "stale" || !missingTime.GPUProcessesState.ObservedAt.IsZero() {
			t.Fatalf("GPU stale state without source time = %+v", missingTime.GPUProcessesState)
		}
	})
	t.Run("primary stale metric retains source time", func(t *testing.T) {
		observedAt := at.Add(-time.Minute)
		response := &models.MetricsResponse{}
		HydrateMetricObservation(response, "cycle", at, "gpu", map[string]interface{}{
			"status": "stale", "total_usage_percent_status": "stale",
			"total_usage_percent_observed_at": observedAt.Format(time.RFC3339Nano),
		})
		if response.GPUState.Status != "stale" || !response.GPUState.ObservedAt.Equal(observedAt) || response.GPUUsage != nil {
			t.Fatalf("GPU stale primary state = %+v, usage=%v", response.GPUState, response.GPUUsage)
		}
		memory := &models.MetricsResponse{}
		HydrateMetricObservation(memory, "cycle", at, "memory", map[string]interface{}{
			"status": "stale", "source": "linux /proc/meminfo",
			"usage_percent_status":      "stale",
			"usage_percent_observed_at": observedAt.Format(time.RFC3339Nano),
		})
		if memory.MemoryState.Status != "stale" || !memory.MemoryState.ObservedAt.Equal(observedAt) || memory.MemoryState.Provenance != "linux /proc/meminfo" {
			t.Fatalf("stale memory primary state = %+v", memory.MemoryState)
		}
		missingTime := &models.MetricsResponse{}
		HydrateMetricObservation(missingTime, "cycle", at, "memory", map[string]interface{}{"status": "stale"})
		if missingTime.MemoryState.Status != "stale" || !missingTime.MemoryState.ObservedAt.IsZero() {
			t.Fatalf("stale primary state without source time = %+v", missingTime.MemoryState)
		}
	})
	t.Run("GPU primary state follows its signal envelope", func(t *testing.T) {
		for _, tc := range []struct {
			name, status string
			want         string
			hasValue     bool
		}{
			{"measured zero", "measured", "measured", true},
			{"unsupported zero", "unsupported", "unsupported", false},
			{"invalid status", "healthy", "failed", false},
		} {
			response := &models.MetricsResponse{}
			HydrateMetricObservation(response, "gpu-cycle", at, "gpu", map[string]interface{}{
				"total_usage_percent": 0.0, "total_usage_percent_status": tc.status,
				"total_usage_percent_observed_at": at.Format(time.RFC3339Nano),
			})
			if response.GPUState.Status != tc.want || (response.GPUUsage != nil) != tc.hasValue {
				t.Errorf("%s hydrated state=%+v usage=%v", tc.name, response.GPUState, response.GPUUsage)
			}
		}
	})
	t.Run("stale signal retains source time", func(t *testing.T) {
		observedAt := at.Add(-time.Minute)
		response := &models.MetricsResponse{}
		HydrateMetricObservation(response, "cycle", at, "cpu", map[string]interface{}{
			"normalized_load_1_status":      "stale",
			"normalized_load_1_reason":      "host snapshot refresh failed",
			"normalized_load_1_observed_at": observedAt,
		})
		if response.CPUNormalizedLoad1.Status != "stale" || !response.CPUNormalizedLoad1.ObservedAt.Equal(observedAt) {
			t.Fatalf("CPU stale signal = %+v", response.CPUNormalizedLoad1)
		}
	})
}
