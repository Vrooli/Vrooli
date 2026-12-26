package services

import (
	"math"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestMetricStateExplicitFailureWinsOverLegacyValue(t *testing.T) {
	state := metricState(&collectors.MetricData{
		CollectorName: "cpu",
		Timestamp:     time.Unix(100, 0),
		Values: map[string]interface{}{
			"usage_percent": 0.0,
			"status":        "failed",
			"reason":        "not_yet_sampled",
		},
	}, "usage_percent", "CPU has not been sampled yet")

	if state.Status != "failed" || state.Value != 0 || state.Reason != "not_yet_sampled" {
		t.Fatalf("metricState() = %#v, want failed state with reason and no measured value", state)
	}
}

func TestDiskMetricStatePreservesNestedFailure(t *testing.T) {
	state := diskMetricState(&collectors.MetricData{
		CollectorName: "disk",
		Values: map[string]interface{}{
			"usage": map[string]interface{}{
				"percent": 0.0,
				"status":  "failed",
				"reason":  "statfs unavailable",
			},
		},
	})

	if state.Status != "failed" || state.Value != 0 || state.Reason != "statfs unavailable" {
		t.Fatalf("diskMetricState() = %#v, want nested failed state", state)
	}
}

func TestDiskMetricStateFailsClosedForUnavailableAndInvalidUsage(t *testing.T) {
	for _, status := range []string{"not_yet_sampled", "stale", "unsupported", "failed"} {
		t.Run(status, func(t *testing.T) {
			state := diskMetricState(&collectors.MetricData{Values: map[string]interface{}{
				"usage": map[string]interface{}{"percent": 50.0, "status": status, "reason": "fixture"},
			}})
			if state.Status != status || state.Value != 0 {
				t.Fatalf("diskMetricState() = %#v, want %s without a number", state, status)
			}
		})
	}
	for _, percent := range []float64{math.NaN(), math.Inf(1), -1, 100.1} {
		state := diskMetricState(&collectors.MetricData{Values: map[string]interface{}{
			"usage": map[string]interface{}{"percent": percent, "status": "measured"},
		}})
		if state.Status != "failed" || state.Value != 0 {
			t.Errorf("diskMetricState(%v) = %#v, want failed invalid observation", percent, state)
		}
	}
	state := diskMetricState(&collectors.MetricData{Values: map[string]interface{}{
		"usage": map[string]interface{}{"percent": float64(42), "status": "measured"},
	}})
	if state.Status != "failed" || state.Value != 0 || state.Reason == "" {
		t.Fatalf("timestamp-free disk observation projected as %+v", state)
	}
}

func TestMetricStateUsesPerSignalCPUEnvelope(t *testing.T) {
	state := metricState(&collectors.MetricData{
		CollectorName: "cpu",
		Values: map[string]interface{}{
			"status":                      "measured",
			"quota_throttling_status":     "unsupported",
			"quota_throttling_reason":     "no cgroup CPU limit applies",
			"quota_throttling_provenance": "cgroup v2 cpu.max",
		},
	}, "quota_throttling", "quota unavailable")
	if state.Status != "unsupported" || state.Reason != "no cgroup CPU limit applies" || state.Value != 0 {
		t.Fatalf("metricState() = %#v, want per-signal unsupported state", state)
	}
}

func TestMetricStatePreservesExplicitUnavailableStatesAndDoesNotInventFreshness(t *testing.T) {
	at := time.Unix(100, 0)
	for _, status := range []string{"not_yet_sampled", "stale", "unsupported", "failed"} {
		t.Run(status, func(t *testing.T) {
			state := metricState(&collectors.MetricData{
				CollectorName: "cpu",
				Timestamp:     at,
				Values: map[string]interface{}{
					"usage_percent":        37.0,
					"usage_percent_status": status,
					"usage_percent_reason": "fixture reason",
				},
			}, "usage_percent", "not sampled")
			wantObservedAt := time.Time{}
			if state.Status != status || state.Value != 0 || state.Reason != "fixture reason" || !state.ObservedAt.Equal(wantObservedAt) {
				t.Fatalf("metricState() = %#v, want preserved %s state without a numeric value", state, status)
			}
		})
	}

	missing := metricState(nil, "usage_percent", "not sampled")
	if missing.Status != "not_yet_sampled" || !missing.ObservedAt.IsZero() {
		t.Fatalf("missing observation = %#v, want not-yet-sampled with no fabricated observation time", missing)
	}
}

func TestMetricStateUsesSignalObservationTimeInsteadOfCollectionTime(t *testing.T) {
	collectedAt := time.Unix(200, 0)
	observedAt := time.Unix(100, 0)
	state := metricState(&collectors.MetricData{
		CollectorName: "cpu",
		Timestamp:     collectedAt,
		Values: map[string]interface{}{
			"load_average_status":      "stale",
			"load_average_reason":      "cached snapshot could not be refreshed",
			"load_average_observed_at": observedAt,
		},
	}, "load_average", "load unavailable")
	if state.Status != "stale" || !state.ObservedAt.Equal(observedAt) || state.ObservedAt.Equal(collectedAt) {
		t.Fatalf("metricState() = %#v, want stale state at its original observation time", state)
	}

	invalid := metricState(&collectors.MetricData{
		CollectorName: "memory",
		Timestamp:     collectedAt,
		Values: map[string]interface{}{
			"usage_percent_status":      "stale",
			"usage_percent_observed_at": "not-a-timestamp",
		},
	}, "usage_percent", "memory unavailable")
	if invalid.Status != "failed" || invalid.Value != 0 {
		t.Fatalf("invalid signal timestamp projected as %#v", invalid)
	}
}

func TestCompleteMetricObservationPreservesOriginalStaleTime(t *testing.T) {
	observedAt := time.Unix(100, 0)
	collectedAt := time.Unix(200, 0)
	stale := &models.MetricState{Status: "stale", ObservedAt: observedAt}
	completeMetricObservation(stale, "cycle-2", collectedAt)
	if stale.CycleID != "cycle-2" || !stale.ObservedAt.Equal(observedAt) {
		t.Fatalf("stale observation = %#v, want cycle-2 with original source time", stale)
	}
	missing := &models.MetricState{Status: "not_yet_sampled"}
	completeMetricObservation(missing, "cycle-2", collectedAt)
	if !missing.ObservedAt.IsZero() {
		t.Fatalf("not-yet-sampled state has a fabricated observation time: %v", missing.ObservedAt)
	}
}

func TestMetricStateRejectsNonFiniteAndOutOfDomainValues(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), -1, 100.1} {
		state := metricState(&collectors.MetricData{
			CollectorName: "cpu",
			Timestamp:     time.Unix(100, 0),
			Values:        map[string]interface{}{"usage_percent": value},
		}, "usage_percent", "not sampled")
		if state.Status != "failed" || state.Value != 0 || state.Reason == "" {
			t.Errorf("metricState(%v) = %#v, want failed invalid observation", value, state)
		}
	}
	zero := metricState(&collectors.MetricData{
		CollectorName: "cpu", Timestamp: time.Unix(100, 0), Values: map[string]interface{}{"usage_percent": 0.0},
	}, "usage_percent", "not sampled")
	if zero.Status != "measured" || zero.Value != 0 {
		t.Fatalf("measured zero = %#v, want a valid measured zero", zero)
	}
}

func TestMetricStateValidatesCPUUnitsDomains(t *testing.T) {
	for key, values := range map[string][]float64{
		"frequency_derate_ratio": {-0.1, 1.1},
		"quota_throttling":       {-1, 100.1},
		"core_imbalance_index":   {-1, 100.1},
	} {
		for _, value := range values {
			data := &collectors.MetricData{Timestamp: time.Unix(100, 0), Values: map[string]interface{}{key: value, key + "_status": "measured"}}
			if state := metricState(data, key, "unavailable"); state.Status != "failed" || state.Value != 0 {
				t.Errorf("%s=%v projected as %+v", key, value, state)
			}
		}
	}
}

func TestMeasuredMetricRequiresObservationTime(t *testing.T) {
	for _, data := range []*collectors.MetricData{
		{CollectorName: "cpu", Values: map[string]interface{}{"usage_percent": float64(0), "usage_percent_status": "measured"}},
		{CollectorName: "cpu", Values: map[string]interface{}{"usage_percent": float64(0), "status": "measured"}},
	} {
		state := metricState(data, "usage_percent", "unavailable")
		if state.Status != "failed" || state.Value != 0 {
			t.Errorf("timestamp-free measurement projected as %+v", state)
		}
	}
}

func TestMetricStateRejectsMalformedStatusEvenWithNumericValue(t *testing.T) {
	for _, status := range []interface{}{"green", "", true, 1} {
		state := metricState(&collectors.MetricData{CollectorName: "cpu", Values: map[string]interface{}{
			"usage_percent": float64(0), "usage_percent_status": status,
		}}, "usage_percent", "not sampled")
		if state.Status != "failed" || state.Value != 0 || state.Reason == "" {
			t.Errorf("malformed explicit status %v projected as %+v", status, state)
		}
	}
	state := metricState(&collectors.MetricData{CollectorName: "cpu", Values: map[string]interface{}{
		"usage_percent": float64(0), "status": false,
	}}, "usage_percent", "not sampled")
	if state.Status != "failed" || state.Value != 0 {
		t.Fatalf("malformed group status projected as %+v", state)
	}
}

func TestNetworkRateMetricStateHonorsCollectorRateEnvelope(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		value        float64
		want         string
	}{
		{"pending placeholder", "not_yet_sampled", 0, "not_yet_sampled"},
		{"failed placeholder", "failed", 0, "failed"},
		{"signed drain", "measured", -1, "measured"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := metricState(&collectors.MetricData{CollectorName: "network", Timestamp: time.Unix(100, 0), Values: map[string]interface{}{
				"established_rate_status":     tc.status,
				"established_rate_per_second": tc.value,
			}}, "established_rate_per_second", "rate unavailable")
			if state.Status != tc.want {
				t.Fatalf("state = %+v, want %s", state, tc.want)
			}
			if state.Units != "connections/second" {
				t.Errorf("units = %q", state.Units)
			}
		})
	}
}

func TestMetricUnitsDistinguishLoadAndThermalSignals(t *testing.T) {
	if got := metricUnits(nil, "load_average"); got != "load" {
		t.Fatalf("load_average unit = %q, want load", got)
	}
	if got := metricUnits(nil, "normalized_load_1"); got != "load/core" {
		t.Fatalf("normalized load unit = %q, want load/core", got)
	}
	if got := metricUnits(nil, "thermal_throttle_evidence"); got != "count" {
		t.Fatalf("thermal evidence unit = %q, want count", got)
	}
	if got := metricUnits(nil, "thermal_temperature_celsius"); got != "celsius" {
		t.Fatalf("thermal temperature unit = %q, want celsius", got)
	}
	for key, want := range map[string]string{
		"total_usage_percent":       "percent",
		"core_imbalance_index":      "percentage points",
		"quota_throttling":          "count and percent",
		"some_unmapped_observation": "unknown",
	} {
		if got := metricUnits(nil, key); got != want {
			t.Errorf("%s unit = %q, want %q", key, got, want)
		}
	}
}

func TestThermalTemperatureDomainRejectsValuesBelowAbsoluteZero(t *testing.T) {
	if metricValueInDomain("thermal_temperature_celsius", -300) {
		t.Fatal("accepted a temperature below absolute zero")
	}
	if !metricValueInDomain("thermal_temperature_celsius", -20) {
		t.Fatal("rejected a valid sub-zero Celsius temperature")
	}
}
