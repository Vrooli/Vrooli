package services

import (
	"math"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestMetricStateMapRequiresMeasuredEnvelopeAndValidPercentages(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values map[string]interface{}
		want   string
	}{
		{"missing status", map[string]interface{}{"mode_breakdown": map[string]float64{"user": 0}}, "failed"},
		{"failed status", map[string]interface{}{"mode_breakdown": map[string]float64{"user": 0}, "mode_breakdown_status": "failed"}, "failed"},
		{"unknown status", map[string]interface{}{"mode_breakdown": map[string]float64{"user": 0}, "mode_breakdown_status": "healthy"}, "failed"},
		{"nonfinite mode", map[string]interface{}{"mode_breakdown": map[string]float64{"user": math.NaN()}, "mode_breakdown_status": "measured"}, "failed"},
		{"out of range core", map[string]interface{}{"per_core_utilization": map[string]float64{"cpu0": 101}, "per_core_utilization_status": "measured"}, "failed"},
		{"missing measured time", map[string]interface{}{"mode_breakdown": map[string]float64{"user": 0}, "mode_breakdown_status": "measured"}, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := "mode_breakdown"
			if tc.name == "out of range core" {
				key = "per_core_utilization"
			}
			observedAt := time.Time{}
			if tc.name == "nonfinite mode" || tc.name == "out of range core" {
				observedAt = time.Unix(100, 0)
			}
			got := metricStateMap(&collectors.MetricData{Timestamp: observedAt, Values: tc.values}, key, "unavailable")
			state := got["_state"]
			if tc.name == "nonfinite mode" || tc.name == "out of range core" {
				state = got["user"]
				if tc.name == "out of range core" {
					state = got["cpu0"]
				}
			}
			if state.Status != tc.want || state.Value != 0 {
				t.Fatalf("projected map = %#v; state=%+v want %s without numeric healthy value", got, state, tc.want)
			}
		})
	}
}

func TestGPUDetailProjectionKeepsMeasuredZeroAndUnavailableState(t *testing.T) {
	observedAt := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	data := &collectors.MetricData{
		CollectorName: "gpu",
		Timestamp:     observedAt,
		Tags:          map[string]string{"source": "hostinventory/nvidia_gpu"},
		Values: map[string]interface{}{
			"total_usage_percent":               float64(0),
			"total_usage_percent_status":        "measured",
			"total_usage_percent_observed_at":   observedAt,
			"average_temperature_c":             float64(0),
			"average_temperature_c_status":      "measured",
			"average_temperature_c_observed_at": observedAt,
			"used_memory_mb":                    float64(0), "used_memory_mb_status": "measured", "used_memory_mb_observed_at": observedAt,
			"total_memory_mb": float64(0), "total_memory_mb_status": "measured", "total_memory_mb_observed_at": observedAt,
		},
	}
	var detailed models.DetailedMetrics
	populateGPUDetails(&detailed, data)
	if detailed.GPUDetails == nil || detailed.GPUDetails.UtilizationState.Status != "measured" || detailed.GPUDetails.UtilizationState.Value != 0 {
		t.Fatalf("measured zero utilization state = %#v", detailed.GPUDetails)
	}
	if detailed.GPUDetails.TemperatureState.Status != "measured" || detailed.GPUDetails.TemperatureState.Value != 0 || detailed.GPUDetails.TemperatureState.Units != "celsius" {
		t.Fatalf("measured zero temperature state = %#v", detailed.GPUDetails.TemperatureState)
	}
	if detailed.GPUDetails.MemoryUsedState.Status != "measured" || detailed.GPUDetails.MemoryUsedState.Value != 0 || detailed.GPUDetails.MemoryTotalState.Status != "measured" || detailed.GPUDetails.MemoryTotalState.Value != 0 {
		t.Fatalf("measured zero GPU memory state = %#v", detailed.GPUDetails)
	}

	data.Values = map[string]interface{}{
		"total_usage_percent_status":        "stale",
		"total_usage_percent_reason":        "cached GPU inventory expired",
		"total_usage_percent_observed_at":   observedAt,
		"average_temperature_c_status":      "stale",
		"average_temperature_c_reason":      "cached GPU inventory expired",
		"average_temperature_c_observed_at": observedAt,
		"used_memory_mb_status":             "stale", "used_memory_mb_reason": "cached GPU inventory expired", "used_memory_mb_observed_at": observedAt,
		"total_memory_mb_status": "stale", "total_memory_mb_reason": "cached GPU inventory expired", "total_memory_mb_observed_at": observedAt,
		"devices": []models.GPUDeviceMetrics{{Index: 0, Utilization: 92}},
	}
	populateGPUDetails(&detailed, data)
	if detailed.GPUDetails.UtilizationState.Status != "stale" || detailed.GPUDetails.UtilizationState.Value != 0 || len(detailed.GPUDetails.Devices) != 0 {
		t.Fatalf("stale GPU telemetry remained visible as current: %#v", detailed.GPUDetails)
	}
}

func TestGPUDetailFreshnessRejectsExpiredAndFutureObservations(t *testing.T) {
	now := time.Date(2026, 12, 8, 15, 1, 0, 0, time.UTC)
	for _, tc := range []struct {
		name       string
		observedAt time.Time
		want       string
	}{
		{"expired", now.Add(-time.Minute), "stale"},
		{"future", now.Add(time.Second), "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			metrics := &models.GPUMetrics{UtilizationState: models.MetricState{Status: "measured", Value: 50, ObservedAt: tc.observedAt}, TemperatureState: models.MetricState{Status: "measured", Value: 60, ObservedAt: tc.observedAt}, Devices: []models.GPUDeviceMetrics{{Index: 0, Utilization: 50}}}
			markGPUDetailsStale(metrics, &collectors.MetricData{}, now, 15*time.Second)
			if metrics.UtilizationState.Status != tc.want || metrics.UtilizationState.Value != 0 || metrics.TemperatureState.Status != tc.want || metrics.TemperatureState.Value != 0 || len(metrics.Devices) != 0 {
				t.Fatalf("expired GPU details remained healthy: %+v", metrics)
			}
		})
	}
}

func TestDetailedMetricFreshnessBudgetsFollowCollectorCadence(t *testing.T) {
	detailed := &models.DetailedMetrics{
		CPUDetails: models.CPUMetrics{
			UsageState:     models.MetricState{Status: "measured"},
			StallSomeAvg10: models.MetricState{Status: "measured"},
			ModeBreakdown:  map[string]models.MetricState{"user": {Status: "measured"}},
			ForkRate:       models.MetricState{Status: "measured"},
		},
		MemoryDetails: models.MemoryMetrics{
			UsageState: models.MetricState{Status: "measured"},
			Paging:     models.PagingMetrics{SwapTrafficPagesPerSecond: models.MetricState{Status: "measured"}},
		},
	}
	applyDetailedMetricFreshnessBudgets(detailed, func(collector string) float64 {
		return map[string]float64{"cpu": 30, "pressure": 10, "process": 60, "memory": 20}[collector]
	})
	for name, state := range map[string]models.MetricState{
		"CPU":               detailed.CPUDetails.UsageState,
		"CPU pressure":      detailed.CPUDetails.StallSomeAvg10,
		"CPU mode":          detailed.CPUDetails.ModeBreakdown["user"],
		"process fork rate": detailed.CPUDetails.ForkRate,
		"memory":            detailed.MemoryDetails.UsageState,
		"paging":            detailed.MemoryDetails.Paging.SwapTrafficPagesPerSecond,
	} {
		if state.FreshnessBudgetSeconds <= 0 {
			t.Errorf("%s freshness budget = %v, want its positive collector limit", name, state.FreshnessBudgetSeconds)
		}
	}
	if detailed.CPUDetails.UsageState.FreshnessBudgetSeconds != 30 || detailed.CPUDetails.StallSomeAvg10.FreshnessBudgetSeconds != 10 || detailed.CPUDetails.ForkRate.FreshnessBudgetSeconds != 60 {
		t.Fatalf("collector-specific budgets collapsed: CPU=%+v pressure=%+v process=%+v", detailed.CPUDetails.UsageState, detailed.CPUDetails.StallSomeAvg10, detailed.CPUDetails.ForkRate)
	}
}

func TestCPULoadProjectionKeepsStatusAuthoritativeAndRejectsInvalidArrays(t *testing.T) {
	for _, tc := range []struct {
		name string
		data map[string]interface{}
	}{
		{"unknown explicit state", map[string]interface{}{"load_average": []float64{0, 0, 0}, "load_average_status": "healthy"}},
		{"nonfinite load", map[string]interface{}{"load_average": []float64{math.Inf(1)}, "load_average_status": "measured"}},
		{"negative load", map[string]interface{}{"load_average": []float64{-1}, "load_average_status": "measured"}},
		{"missing measured vector", map[string]interface{}{"load_average_status": "measured"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := cpuLoadState(&collectors.MetricData{Values: tc.data})
			if got.Status != "failed" || got.Value != 0 {
				t.Fatalf("CPU load state = %+v, want failed with no numeric value", got)
			}
		})
	}
}

func TestPopulateCPUDetailsSeparatesThermalTemperatureFromThrottleCounter(t *testing.T) {
	collectedAt := time.Date(2026, 12, 8, 5, 0, 0, 0, time.UTC)
	sensorAt := collectedAt.Add(-2 * time.Second)
	cpuData := &collectors.MetricData{
		CollectorName: "cpu",
		Timestamp:     collectedAt,
		Tags:          map[string]string{"source": "linux/proc/stat"},
		Values: map[string]interface{}{
			"thermal_temperature_celsius":             78.5,
			"thermal_temperature_celsius_status":      "measured",
			"thermal_temperature_celsius_observed_at": sensorAt,
			"thermal_temperature_celsius_provenance":  "cached device graph thermal sensors",
			"thermal_trip_point_celsius":              95.0,
			"thermal_trip_point_celsius_status":       "measured",
			"thermal_trip_point_celsius_observed_at":  sensorAt,
			"thermal_throttle_evidence_status":        "unsupported",
			"thermal_throttle_evidence_reason":        "thermal temperature is not a CPU throttle counter",
			"thermal_throttle_evidence_provenance":    "no native CPU thermal throttle counter backend",
		},
	}
	detailed := &models.DetailedMetrics{}
	populateCPUDetails(detailed, cpuData, nil, nil, nil)

	temperature := detailed.CPUDetails.ThermalTemperatureCelsius
	if temperature.Status != "measured" || temperature.Value != 78.5 || temperature.Units != "celsius" || temperature.Provenance != "cached device graph thermal sensors" || !temperature.ObservedAt.Equal(sensorAt) {
		t.Fatalf("thermal temperature = %+v", temperature)
	}
	throttle := detailed.CPUDetails.ThermalThrottleEvidence
	if throttle.Status != "unsupported" || throttle.Value != 0 || throttle.Reason == "" {
		t.Fatalf("thermal throttle counter = %+v, want unsupported with reason and no value", throttle)
	}
}

func TestPopulateMemoryDetailsCarriesTypedUsageEvidence(t *testing.T) {
	when := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)
	data := &collectors.MetricData{
		CollectorName: "memory",
		Timestamp:     when,
		Tags:          map[string]string{"source": "linux/proc/meminfo", "cycle_id": "mem-1", "units": "percent"},
		Values:        map[string]interface{}{"usage_percent": 0.0, "status": "measured"},
	}
	detailed := &models.DetailedMetrics{}
	populateMemoryDetails(detailed, data, nil, nil, nil, nil)
	state := detailed.MemoryDetails.UsageState
	if state.Status != "measured" || state.Value != 0 || state.Units != "percent" || state.Provenance != "linux/proc/meminfo" || state.CycleID != "mem-1" || !state.ObservedAt.Equal(when) {
		t.Fatalf("memory usage evidence = %+v", state)
	}

	missing := models.DetailedMetrics{}
	populateMemoryDetails(&missing, nil, nil, nil, nil, nil)
	if missing.MemoryDetails.UsageState.Status != "not_yet_sampled" || !missing.MemoryDetails.UsageState.ObservedAt.IsZero() {
		t.Fatalf("missing memory usage = %+v, want pending with no timestamp", missing.MemoryDetails.UsageState)
	}
}

func TestPopulateMemoryDetailsPreservesFilesystemAvailableBytes(t *testing.T) {
	detailed := &models.DetailedMetrics{}
	disk := &collectors.MetricData{Values: map[string]interface{}{
		"usage": map[string]interface{}{
			"used": int64(700), "total": int64(1000), "percent": float64(70), "available": int64(250),
			"status": "measured", "provenance": "native statfs", "observed_at": time.Unix(100, 0),
		},
	}}
	mem := &collectors.MetricData{Values: map[string]interface{}{}}
	populateMemoryDetails(detailed, mem, disk, nil, nil, nil)
	if got := detailed.MemoryDetails.DiskUsage.Available; got == nil || *got != 250 {
		t.Fatalf("available bytes = %v, want native available value 250", got)
	}
	if got := detailed.MemoryDetails.DiskUsage; got.Status != "measured" || got.Used != 700 || got.Total != 1000 || got.Percent != 70 || got.Provenance != "native statfs" || !got.ObservedAt.Equal(time.Unix(100, 0)) {
		t.Fatalf("disk usage evidence = %+v", got)
	}
}

func TestMarkDiskDetailsStaleFailsClosedOutsideFreshnessWindow(t *testing.T) {
	now := time.Date(2026, 12, 8, 16, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name       string
		observedAt time.Time
		want       string
	}{
		{name: "fresh", observedAt: now.Add(-59 * time.Second), want: "measured"},
		{name: "stale", observedAt: now.Add(-61 * time.Second), want: "stale"},
		{name: "missing time", want: "failed"},
		{name: "future time", observedAt: now.Add(time.Second), want: "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := models.DiskInfo{Status: "measured", ObservedAt: tc.observedAt}
			markDiskDetailsStale(&info, now, 30*time.Second)
			if info.Status != tc.want {
				t.Fatalf("disk status = %q, want %q (%+v)", info.Status, tc.want, info)
			}
			if info.FreshnessBudgetSeconds != 60 {
				t.Fatalf("disk freshness budget = %v, want two 30-second intervals", info.FreshnessBudgetSeconds)
			}
			if tc.want != "measured" && info.Reason == "" {
				t.Fatalf("non-current disk evidence has no explanation: %+v", info)
			}
		})
	}
}

func TestMarkDiskPartitionsStaleFailsClosedOutsideFreshnessWindow(t *testing.T) {
	now := time.Date(2026, 12, 9, 16, 0, 0, 0, time.UTC)
	partitions := []models.DiskPartitionInfo{
		{MountPoint: "/fresh", Status: "measured", ObservedAt: now.Add(-59 * time.Second)},
		{MountPoint: "/stale", Status: "measured", ObservedAt: now.Add(-61 * time.Second)},
		{MountPoint: "/missing-time", Status: "measured"},
		{MountPoint: "/future", Status: "measured", ObservedAt: now.Add(time.Second)},
		{MountPoint: "/unsupported", Status: "unsupported", Reason: "no native source"},
	}
	markDiskPartitionsStale(partitions, now, 30*time.Second)
	want := []string{"measured", "stale", "failed", "failed", "unsupported"}
	for i, state := range want {
		if partitions[i].Status != state || partitions[i].FreshnessBudgetSeconds != 60 {
			t.Errorf("partition %s = %+v, want state %s with a 60-second budget", partitions[i].MountPoint, partitions[i], state)
		}
		if state != "measured" && state != "unsupported" && partitions[i].Reason == "" {
			t.Errorf("partition %s has no failure explanation", partitions[i].MountPoint)
		}
	}
}

func TestPopulateMemoryDetailsDoesNotPromoteMissingInvalidOrFailedFreeSpace(t *testing.T) {
	for _, tc := range []struct {
		name  string
		usage map[string]interface{}
		want  bool
	}{
		{name: "missing", usage: map[string]interface{}{"used": int64(700), "total": int64(1000)}},
		{name: "invalid type", usage: map[string]interface{}{"available": "250"}},
		{name: "negative", usage: map[string]interface{}{"available": int64(-1)}},
		{name: "failed measurement", usage: map[string]interface{}{"available": int64(0), "status": "failed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			detailed := &models.DetailedMetrics{}
			populateMemoryDetails(detailed,
				&collectors.MetricData{Values: map[string]interface{}{}},
				&collectors.MetricData{Values: map[string]interface{}{"usage": tc.usage}},
				nil, nil, nil)
			if got := detailed.MemoryDetails.DiskUsage.Available != nil; got != tc.want {
				t.Fatalf("available presence = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestPopulateMemoryDetailsSuppressesFailedDiskCapacityValues(t *testing.T) {
	detailed := &models.DetailedMetrics{}
	populateMemoryDetails(detailed,
		&collectors.MetricData{Values: map[string]interface{}{}},
		&collectors.MetricData{Values: map[string]interface{}{"usage": map[string]interface{}{
			"used": int64(700), "total": int64(1000), "percent": float64(70), "available": int64(300),
			"status": "failed", "reason": "statfs denied", "provenance": "native statfs",
		}}}, nil, nil, nil)
	got := detailed.MemoryDetails.DiskUsage
	if got.Status != "failed" || got.Reason != "statfs denied" || got.Provenance != "native statfs" || got.Used != 0 || got.Total != 0 || got.Percent != 0 || got.Available != nil {
		t.Fatalf("failed disk capacity leaked numeric values: %+v", got)
	}
}
