package services

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/maputil"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

// Re-export maputil functions as package-level aliases for backward compatibility
// within the services package. These delegate to the shared maputil package.
var (
	getFloat64Value = maputil.GetFloat64
	getIntValue     = maputil.GetInt
	getInt64Value   = maputil.GetInt64
	getFloat64Slice = maputil.GetFloat64Slice
	getStringValue  = maputil.GetString
	getBoolValue    = maputil.GetBool
)

func metricStateNotYetSampled(reason string, observedAt time.Time) models.MetricState {
	return models.MetricState{Status: "not_yet_sampled", Reason: reason, ObservedAt: observedAt}
}

func notYetSampledState(reason, units string, observedAt time.Time) models.MetricState {
	state := metricStateNotYetSampled(reason, observedAt)
	state.Units = units
	return state
}

func completeMetricObservation(state *models.MetricState, cycleID string, collectedAt time.Time) {
	if state == nil {
		return
	}
	state.CycleID = cycleID
	if state.Status == "measured" && state.ObservedAt.IsZero() {
		state.ObservedAt = collectedAt
	}
}

func metricState(data *collectors.MetricData, key, unavailableReason string) models.MetricState {
	state := models.MetricState{Status: "not_yet_sampled", Reason: unavailableReason}
	state.Units = metricUnits(data, key)
	if data == nil {
		return state
	}
	state.ObservedAt = data.Timestamp
	if rawObservedAt, present := data.Values[key+"_observed_at"]; present {
		observedAt, ok := metricObservedAt(rawObservedAt)
		if !ok || observedAt.IsZero() {
			state.Status, state.Reason = "failed", fmt.Sprintf("collector returned an invalid observation time for %s", key)
			return state
		}
		state.ObservedAt = observedAt
	}
	if data.Tags != nil {
		state.Provenance = data.Tags["source"]
		state.CycleID = data.Tags["cycle_id"]
	}
	if state.Provenance == "" {
		state.Provenance = "system-monitor/" + data.CollectorName
	}
	explicitStatus := false
	statusKey, reasonKey := key+"_status", key+"_reason"
	if data.CollectorName == "network" && strings.HasSuffix(key, "_rate_per_second") {
		statusKey = strings.TrimSuffix(key, "_per_second") + "_status"
		reasonKey = strings.TrimSuffix(key, "_per_second") + "_reason"
		state.Units = "connections/second"
	}
	// CPU and other multi-signal collectors carry independent states beside
	// each value. Prefer that envelope over the collector-wide status so an
	// unavailable signal cannot be mistaken for an unmeasured generic value.
	statusValue, signalStatusPresent := data.Values[statusKey]
	if signalStatusPresent {
		status, ok := statusValue.(string)
		if !ok || status == "" {
			state.Status, state.Reason = "failed", fmt.Sprintf("collector returned an invalid state for %s", key)
			return state
		}
		state.Status = status
		explicitStatus = true
	}
	if reason, ok := data.Values[reasonKey].(string); ok && reason != "" {
		state.Reason = reason
	}
	if provenance, ok := data.Values[key+"_provenance"].(string); ok && provenance != "" {
		state.Provenance = provenance
	} else if data.CollectorName == "network" && strings.HasSuffix(key, "_rate_per_second") {
		if provenance, ok := data.Values["tcp_rate_provenance"].(string); ok && provenance != "" {
			state.Provenance = provenance
		}
	}
	groupStatusValue, groupStatusPresent := data.Values["status"]
	if !signalStatusPresent && groupStatusPresent {
		status, ok := groupStatusValue.(string)
		if !ok || status == "" {
			state.Status, state.Reason = "failed", fmt.Sprintf("collector returned an invalid state for %s", key)
			return state
		}
		state.Status = status
		explicitStatus = true
	}
	if state.Status == "stale" {
		if _, hasOriginalObservationTime := data.Values[key+"_observed_at"]; !hasOriginalObservationTime {
			state.ObservedAt = time.Time{}
		}
	} else if explicitStatus && state.Status != "measured" {
		state.ObservedAt = time.Time{}
	}
	if reason, ok := data.Values["reason"].(string); ok && reason != "" {
		if _, hasSignalReason := data.Values[reasonKey]; !hasSignalReason {
			state.Reason = reason
		}
	}
	if errText, ok := data.Values["error"].(string); ok && errText != "" {
		state.Reason = errText
	}
	// An explicit unsupported/failed status is authoritative. Collectors may
	// retain a zero-valued compatibility field alongside the state, but that
	// field must never turn an unavailable measurement into a false reading.
	if explicitStatus && state.Status != "measured" && state.Status != "not_yet_sampled" && state.Status != "stale" && state.Status != "unsupported" && state.Status != "failed" {
		unknownStatus := state.Status
		state.Status = "failed"
		state.Reason = fmt.Sprintf("collector returned unknown state %q for %s", unknownStatus, key)
		state.Value = 0
		return state
	}
	if explicitStatus && state.Status != "measured" {
		if state.Reason == "" {
			state.Reason = fmt.Sprintf("collector did not measure %s", key)
		}
		return state
	}
	value, ok := numericMetricValue(data.Values[key])
	if ok {
		if state.ObservedAt.IsZero() {
			state.Status = "failed"
			state.Reason = fmt.Sprintf("collector returned %s without an observation time", key)
			state.Value = 0
			return state
		}
		if math.IsNaN(value) || math.IsInf(value, 0) || !metricValueInDomain(key, value) {
			state.Status = "failed"
			state.Reason = fmt.Sprintf("collector returned an invalid %s value", key)
			state.Value = 0
			return state
		}
		state.Status, state.Value, state.Reason = "measured", value, ""
		return state
	}
	if state.Status == "measured" {
		state.Status = "failed"
	}
	if state.Reason == "" {
		state.Reason = fmt.Sprintf("collector did not return %s", key)
	}
	return state
}

func metricObservedAt(value interface{}) (time.Time, bool) {
	switch observedAt := value.(type) {
	case time.Time:
		return observedAt, !observedAt.IsZero()
	case string:
		parsed, err := time.Parse(time.RFC3339Nano, observedAt)
		return parsed, err == nil && !parsed.IsZero()
	default:
		return time.Time{}, false
	}
}

func numericMetricValue(raw interface{}) (float64, bool) {
	switch value := raw.(type) {
	case float64:
		return value, true
	case float32:
		return float64(value), true
	case int:
		return float64(value), true
	case int32:
		return float64(value), true
	case int64:
		return float64(value), true
	case uint:
		return float64(value), true
	case uint32:
		return float64(value), true
	case uint64:
		return float64(value), true
	default:
		return 0, false
	}
}

func validMetricStatus(status string) bool {
	switch status {
	case "measured", "not_yet_sampled", "stale", "unsupported", "failed":
		return true
	default:
		return false
	}
}

func metricValueInDomain(key string, value float64) bool {
	if strings.HasSuffix(key, "_percent") || key == "usage_percent" || key == "gpu_usage" || key == "memory_usage" || key == "disk_usage" {
		return value >= 0 && value <= 100
	}
	if strings.HasSuffix(key, "_ratio") {
		return value >= 0 && value <= 1
	}
	if key == "quota_throttling" || key == "core_imbalance_index" {
		return value >= 0 && value <= 100
	}
	if key == "tcp_connections" || key == "run_queue_depth" || key == "thermal_throttle_evidence" || key == "fork_rate" {
		return value >= 0
	}
	if key == "thermal_temperature_celsius" || key == "thermal_trip_point_celsius" {
		return value >= -273.15
	}
	return true
}

func metricUnits(data *collectors.MetricData, key string) string {
	if data != nil && data.Tags != nil && data.Tags["units"] != "" {
		return data.Tags["units"]
	}
	if key == "tcp_connections" {
		return "count"
	}
	if key == "average_temperature_c" {
		return "celsius"
	}
	if key == "used_memory_mb" || key == "total_memory_mb" {
		return "megabytes"
	}
	if strings.HasSuffix(key, "_percent") || key == "gpu_usage" || key == "memory_usage" || key == "disk_usage" {
		return "percent"
	}
	switch key {
	case "context_switches_per_second", "interrupts_per_second", "fork_rate":
		return "per second"
	case "run_queue_depth":
		return "processes"
	case "normalized_load_1", "normalized_load_5":
		return "load/core"
	case "load_average":
		return "load"
	case "quota_throttling":
		return "count and percent"
	case "frequency_derate_ratio":
		return "ratio"
	case "core_imbalance_index":
		return "percentage points"
	case "thermal_throttle_evidence":
		return "count"
	case "thermal_trip_point_celsius", "thermal_temperature_celsius":
		return "celsius"
	}
	return "unknown"
}

func diskMetricState(data *collectors.MetricData) models.MetricState {
	state := metricState(data, "usage", "disk collector did not return usage")
	state.Units = "percent"
	if data == nil {
		return state
	}
	usage, ok := data.Values["usage"].(map[string]interface{})
	if !ok {
		return state
	}
	if status, _ := usage["status"].(string); status != "" {
		state.Status = status
		if reason, _ := usage["reason"].(string); reason != "" {
			state.Reason = reason
		}
		if status != "measured" {
			if status != "unsupported" && status != "failed" && status != "stale" && status != "not_yet_sampled" {
				state.Status = "failed"
				state.Reason = fmt.Sprintf("disk collector returned unknown state %q", status)
			} else if state.Reason == "" {
				state.Reason = "disk collector did not measure usage"
			}
			return state
		}
	}
	percent, ok := numericMetricValue(usage["percent"])
	if data.Timestamp.IsZero() {
		state.Status, state.Value, state.Reason = "failed", 0, "disk usage observation has no timestamp"
		return state
	}
	if !ok || math.IsNaN(percent) || math.IsInf(percent, 0) || percent < 0 || percent > 100 {
		state.Status, state.Value, state.Reason = "failed", 0, "disk usage percent is missing or outside 0–100"
		return state
	}
	state.Status, state.Value, state.Reason = "measured", percent, ""
	return state
}
