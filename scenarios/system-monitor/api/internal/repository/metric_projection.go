package repository

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

// NumericMetricValue reads a numeric value from a collector payload, including
// dotted nested paths such as "swap.used". JSON-backed storage and the in-memory
// repository may represent integral bytes with different numeric Go types.
func NumericMetricValue(values map[string]interface{}, path string) (float64, bool) {
	var value interface{} = values
	for _, part := range strings.Split(path, ".") {
		object, ok := value.(map[string]interface{})
		if !ok {
			return 0, false
		}
		value, ok = object[part]
		if !ok {
			return 0, false
		}
	}
	return numeric(value)
}

// HistoricalMetricValue rejects explicitly non-measured observations before
// charting. GPU summary fields require an explicit state even for legacy rows;
// a numeric zero without its observation envelope is ambiguous.
func HistoricalMetricValue(values map[string]interface{}, path string) (float64, bool) {
	if raw, exists := values[path+"_status"]; exists {
		status, ok := raw.(string)
		if !ok || status != "measured" {
			return 0, false
		}
	} else if path == "total_usage_percent" || path == "used_memory_mb" || path == "total_memory_mb" || path == "average_temperature_c" {
		return 0, false
	}
	return NumericMetricValue(values, path)
}

// HydrateMetricObservation projects one collector payload into the stable API
// response. Both storage engines use this so persistence format cannot change
// metric semantics.
func HydrateMetricObservation(response *models.MetricsResponse, cycleID string, observedAt time.Time, collector string, values map[string]interface{}) {
	state := storedMetricState(cycleID, observedAt, collector, values)
	switch collector {
	case "cpu":
		response.CPUState = state
		if state.Status == "measured" {
			response.CPUUsage = numericValue(values["usage_percent"])
		}
		response.CPUContextSwitchesPerSecond = signalMetricState(cycleID, observedAt, collector, values, "context_switches_per_second")
		response.CPUInterruptsPerSecond = signalMetricState(cycleID, observedAt, collector, values, "interrupts_per_second")
		response.CPUNormalizedLoad1 = signalMetricState(cycleID, observedAt, collector, values, "normalized_load_1")
		response.CPUNormalizedLoad5 = signalMetricState(cycleID, observedAt, collector, values, "normalized_load_5")
		response.CPURunQueueDepth = signalMetricState(cycleID, observedAt, collector, values, "run_queue_depth")
		response.CPUCoreImbalanceIndex = signalMetricState(cycleID, observedAt, collector, values, "core_imbalance_index")
		response.CPUModeIowait = cpuModeMetricState(cycleID, observedAt, values, "iowait")
		response.CPUModeSteal = cpuModeMetricState(cycleID, observedAt, values, "steal")
	case "memory":
		response.KernelMemory = KernelMemoryFromValues(values, cycleID, observedAt)
		response.MemoryState = state
		response.SwapState = signalMetricState(cycleID, observedAt, collector, values, "swap_used_percent")
		if _, hasTypedState := values["swap_used_percent_status"]; !hasTypedState && response.SwapState.Status != "measured" {
			// Keep previously persisted memory payloads readable. Legacy swap is
			// admissible only when the enclosing memory cycle and swap capacity
			// were measured; new observations always use the typed signal above.
			if swap, ok := values["swap"].(map[string]interface{}); ok && state.Status == "measured" {
				if total, totalOK := numeric(swap["total"]); totalOK && total > 0 {
					if percent, percentOK := numeric(swap["percent"]); percentOK && percent >= 0 && percent <= 100 {
						response.SwapState = models.MetricState{Status: "measured", Value: percent, Provenance: "system-monitor/memory.swap", Units: "percent", CycleID: cycleID, ObservedAt: observedAt}
					}
				}
			}
		}
		if state.Status == "measured" {
			response.MemoryUsage = numericValue(values["usage_percent"])
		}
		if response.SwapState.Status == "measured" {
			value := response.SwapState.Value
			response.SwapUsage = &value
		}
	case "network":
		response.ConnectionsState = state
		response.NetworkEstablishedRate = signalMetricState(cycleID, observedAt, collector, values, "established_rate_per_second")
		response.NetworkTimeWaitRate = signalMetricState(cycleID, observedAt, collector, values, "time_wait_rate_per_second")
		response.NetworkCloseWaitRate = signalMetricState(cycleID, observedAt, collector, values, "close_wait_rate_per_second")
		response.NetworkBandwidthIn = networkBandwidthMetricState(cycleID, observedAt, values, "in_mbps", "bandwidth_in")
		response.NetworkBandwidthOut = networkBandwidthMetricState(cycleID, observedAt, values, "out_mbps", "bandwidth_out")
		response.NetworkInterfaces = networkInterfacesFromValues(cycleID, observedAt, values)
		if state.Status == "measured" {
			response.TCPConnections = int(numericValue(values["tcp_connections"]))
		}
	case "gpu":
		response.GPUState = state
		response.GPUProcessesState = gpuProcessesMetricState(cycleID, observedAt, values)
		if usage, measured := numericLookup(values, "total_usage_percent"); measured && state.Status == "measured" {
			response.GPUUsage = &usage
		}
	case "disk":
		response.DiskState = state
		if usage, ok := values["usage"].(map[string]interface{}); ok && state.Status == "measured" {
			response.DiskUsage = numericValue(usage["percent"])
		}
	case "disk_io":
		response.DiskReadRateState = diskRateMetricState(cycleID, observedAt, values, "read_rate")
		response.DiskWriteRateState = diskRateMetricState(cycleID, observedAt, values, "write_rate")
	case "pressure":
		response.CPUStallSomeAvg10 = pressureMetricState(cycleID, observedAt, collector, values, "cpu_psi_some_avg10", "cpu_psi_status", "cpu_psi_reason")
		response.CPUStallFullAvg10 = pressureMetricState(cycleID, observedAt, collector, values, "cpu_psi_full_avg10", "cpu_psi_status", "cpu_psi_reason")
		response.SwapTrafficState = pressureMetricState(cycleID, observedAt, collector, values, "swap_traffic_pages_per_second", "swap_traffic_rate_status", "swap_traffic_rate_reason")
		response.MajorFaultsState = pressureMetricState(cycleID, observedAt, collector, values, "pgmajfault_per_second", "pgmajfault_rate_status", "pgmajfault_rate_reason")
		response.FragmentationIndexState = pressureMetricState(cycleID, observedAt, collector, values, "fragmentation_max_free_order", "fragmentation_status", "fragmentation_reason")
	case "process":
		response.ProcessTotalCount, response.ProcessZombieCount, response.ProcessHighThreadCount, response.ProcessLeakCandidateCount = ProcessCountStates(cycleID, observedAt, values)
	}
}

// ProcessCountStates projects the typed process summary once so current and
// historical consumers apply identical status, value, source, unit and time
// validation.
func ProcessCountStates(cycleID string, observedAt time.Time, values map[string]interface{}) (total, zombie, highThread, leak models.MetricState) {
	if rawTime, present := values["process_snapshot_observed_at"]; present {
		if parsed, ok := storedInterfaceTime(rawTime); ok {
			observedAt = parsed
		} else {
			observedAt = time.Time{}
		}
	}
	health, _ := values["process_health"].(map[string]interface{})
	provenance, _ := values["source"].(string)
	if provenance == "" {
		provenance = "system-monitor/process"
	}
	total = processCountState(cycleID, observedAt, provenance, health, "total_count", "", "", "process snapshot did not report a total process count")
	zombie = processCountState(cycleID, observedAt, provenance, health, "zombie_count", "zombie_count_status", "zombie_count_reason", "process snapshot did not report a zombie count")
	highThread = processCountState(cycleID, observedAt, provenance, values, "high_thread_count_total", "high_thread_count_status", "high_thread_count_reason", "process snapshot did not report a high-thread process count")
	leak = models.MetricState{Status: "unsupported", Reason: "resource leak candidate detection is not implemented", Provenance: provenance, Units: "processes", CycleID: cycleID, ObservedAt: observedAt}
	if status, ok := values["status"].(string); ok && status != "" && status != "measured" {
		reason, _ := values["reason"].(string)
		if !validStoredStatus(status) {
			status, reason = "failed", "process collector returned an invalid snapshot status"
		}
		if reason == "" {
			reason = "process snapshot is unavailable"
		}
		state := models.MetricState{Status: status, Reason: reason, Provenance: provenance, Units: "processes", CycleID: cycleID, ObservedAt: observedAt}
		return state, state, state, state
	}
	return total, zombie, highThread, leak
}

func processCountState(cycleID string, observedAt time.Time, provenance string, values map[string]interface{}, key, statusKey, reasonKey, missingReason string) models.MetricState {
	state := models.MetricState{Status: "not_yet_sampled", Reason: missingReason, Provenance: provenance, Units: "processes", CycleID: cycleID, ObservedAt: observedAt}
	if values == nil {
		return state
	}
	if reasonKey != "" {
		if reason, ok := values[reasonKey].(string); ok && reason != "" {
			state.Reason = reason
		}
	}
	if statusKey != "" {
		if rawStatus, exists := values[statusKey]; exists {
			status, ok := rawStatus.(string)
			if !ok || !validStoredStatus(status) {
				state.Status, state.Reason = "failed", "process collector returned an invalid observation status"
				return state
			}
			state.Status = status
		}
	}
	raw, hasValue := values[key]
	value, numericValue := numeric(raw)
	if state.Status == "unsupported" || state.Status == "failed" || state.Status == "stale" || state.Status == "not_yet_sampled" && !hasValue {
		return state
	}
	if !hasValue {
		if explicit := statusKey != "" && state.Status == "measured"; explicit {
			state.Status, state.Reason = "failed", "process collector marked a missing count measured"
		}
		return state
	}
	if !numericValue || value < 0 || math.IsNaN(value) || math.IsInf(value, 0) || math.Trunc(value) != value {
		state.Status, state.Value, state.Reason = "failed", 0, "process collector marked an invalid process count measured"
		return state
	}
	if state.Status == "not_yet_sampled" {
		state.Status = "measured"
	}
	if state.Status != "measured" {
		return state
	}
	if state.ObservedAt.IsZero() {
		state.Status, state.Value, state.Reason = "failed", 0, "process snapshot observation time is missing or malformed"
		return state
	}
	state.Value, state.Reason = value, ""
	return state
}

func networkInterfacesFromValues(cycleID string, cycleTime time.Time, values map[string]interface{}) []models.NetworkInterface {
	var rows []map[string]interface{}
	switch raw := values["interfaces"].(type) {
	case []map[string]interface{}:
		rows = raw
	case []interface{}:
		for _, item := range raw {
			if row, ok := item.(map[string]interface{}); ok {
				rows = append(rows, row)
			}
		}
	default:
		return nil
	}
	interfaces := make([]models.NetworkInterface, 0, len(rows))
	for _, row := range rows {
		name, _ := row["name"].(string)
		if name == "" {
			continue
		}
		up, _ := row["up"].(bool)
		hardwareAddress, _ := row["hardware_address"].(string)
		provenance, _ := row["provenance"].(string)
		if provenance == "" {
			provenance, _ = values["source"].(string)
		}
		observedAt := cycleTime
		if rawTime, exists := row["observed_at"]; exists {
			if rowTime, ok := storedInterfaceTime(rawTime); ok {
				observedAt = rowTime
			} else {
				observedAt = time.Time{}
			}
		}
		iface := models.NetworkInterface{Name: name, HardwareAddress: hardwareAddress, Up: up}
		iface.ReceivedBytes = interfaceMetricState(cycleID, observedAt, provenance, row, "received_bytes", "bytes", false)
		iface.TransmittedBytes = interfaceMetricState(cycleID, observedAt, provenance, row, "transmitted_bytes", "bytes", false)
		iface.ReceivedPackets = interfaceMetricState(cycleID, observedAt, provenance, row, "received_packets", "packets", false)
		iface.TransmittedPackets = interfaceMetricState(cycleID, observedAt, provenance, row, "transmitted_packets", "packets", false)
		iface.ReceiveErrors = interfaceMetricState(cycleID, observedAt, provenance, row, "receive_errors", "errors", false)
		iface.TransmitErrors = interfaceMetricState(cycleID, observedAt, provenance, row, "transmit_errors", "errors", false)
		iface.ReceiveDrops = interfaceMetricState(cycleID, observedAt, provenance, row, "receive_drops", "drops", false)
		iface.TransmitDrops = interfaceMetricState(cycleID, observedAt, provenance, row, "transmit_drops", "drops", false)
		iface.ReceiveBytesPerSecond = interfaceMetricState(cycleID, observedAt, provenance, row, "received_bytes_per_second", "bytes/second", true)
		iface.TransmitBytesPerSecond = interfaceMetricState(cycleID, observedAt, provenance, row, "transmitted_bytes_per_second", "bytes/second", true)
		iface.ReceivePacketsPerSecond = interfaceMetricState(cycleID, observedAt, provenance, row, "received_packets_per_second", "packets/second", true)
		iface.TransmitPacketsPerSecond = interfaceMetricState(cycleID, observedAt, provenance, row, "transmitted_packets_per_second", "packets/second", true)
		interfaces = append(interfaces, iface)
	}
	return interfaces
}

func interfaceMetricState(cycleID string, observedAt time.Time, provenance string, row map[string]interface{}, key, units string, isRate bool) models.MetricState {
	state := models.MetricState{Status: "not_yet_sampled", Reason: "interface observation was not reported", Provenance: provenance, Units: units, CycleID: cycleID, ObservedAt: observedAt}
	statusKey := key + "_status"
	if isRate {
		statusKey = strings.TrimSuffix(key, "_per_second") + "_rate_status"
	}
	if rawStatus, exists := row[statusKey]; exists {
		status, ok := rawStatus.(string)
		if !ok || !validStoredStatus(status) {
			state.Status, state.Reason = "failed", "interface collector returned an invalid observation status"
			return state
		}
		state.Status = status
	} else if !isRate {
		if _, exists := row[key]; exists {
			state.Status = "measured"
		}
	}
	if reason, ok := row[strings.TrimSuffix(statusKey, "_status")+"_reason"].(string); ok && reason != "" {
		state.Reason = reason
	}
	value, hasValue := numeric(row[key])
	if state.Status != "measured" {
		if isRate && !hasValue && state.Reason == "interface observation was not reported" {
			state.Reason = "rate requires two valid interface counter samples"
		}
		return state
	}
	if !hasValue || value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		state.Status, state.Value, state.Reason = "failed", 0, "interface collector marked an invalid numeric observation measured"
		return state
	}
	if observedAt.IsZero() {
		state.Status, state.Value, state.Reason = "failed", 0, "interface measurement has no observation time"
		return state
	}
	state.Value, state.Reason = value, ""
	return state
}

func storedInterfaceTime(raw interface{}) (time.Time, bool) {
	switch value := raw.(type) {
	case time.Time:
		return value, !value.IsZero()
	case string:
		parsed, err := time.Parse(time.RFC3339Nano, value)
		return parsed, err == nil
	default:
		return time.Time{}, false
	}
}

func networkBandwidthMetricState(cycleID string, observedAt time.Time, values map[string]interface{}, valueKey, signal string) models.MetricState {
	state := models.MetricState{Status: "not_yet_sampled", Reason: "bandwidth rate has not been sampled", Provenance: "system-monitor/network", Units: "Mbps", CycleID: cycleID, ObservedAt: observedAt}
	if source, ok := values["source"].(string); ok && source != "" {
		state.Provenance = source
	}
	statusKey, reasonKey := signal+"_status", signal+"_reason"
	statusRaw, explicitStatus := values[statusKey]
	if explicitStatus {
		status, valid := statusRaw.(string)
		if !valid || status == "" || !validStoredStatus(status) {
			state.Status, state.Reason = "failed", "collector returned an invalid bandwidth status"
			return state
		}
		state.Status = status
	}
	if reason, ok := values[reasonKey].(string); ok && reason != "" {
		state.Reason = reason
	}
	bandwidth, _ := values["bandwidth"].(map[string]interface{})
	value, valid := numericLookup(bandwidth, valueKey)
	if explicitStatus && state.Status != "measured" {
		state.ObservedAt = time.Time{}
		return state
	}
	if !valid || value < 0 {
		if state.Status == "measured" || valid {
			state.Status, state.Reason = "failed", "collector marked bandwidth measured without a valid nonnegative rate"
		}
		return state
	}
	if observedAt.IsZero() {
		state.Status, state.Reason = "failed", "bandwidth observation has no timestamp"
		return state
	}
	state.Status, state.Value, state.Reason = "measured", value, ""
	return state
}

func gpuProcessesMetricState(cycleID string, cycleTime time.Time, values map[string]interface{}) models.MetricState {
	state := models.MetricState{Status: "unsupported", Reason: "GPU process inventory was not reported", Provenance: "system-monitor/gpu", Units: "processes", CycleID: cycleID, ObservedAt: cycleTime}
	statusRaw, statusPresent := values["processes_status"]
	if !statusPresent {
		return state
	}
	status, validStatus := statusRaw.(string)
	if !validStatus || status == "" {
		state.Status, state.Reason = "failed", "GPU process inventory returned an invalid status"
		return state
	}
	if reason, ok := values["processes_reason"].(string); ok && reason != "" {
		state.Reason = reason
	}
	provenance, hasProvenance := values["processes_provenance"].(string)
	if hasProvenance && provenance != "" {
		state.Provenance = provenance
	} else {
		hasProvenance = false
	}
	if raw, present := values["processes_observed_at"]; present {
		encoded, valid := raw.(string)
		parsed, err := time.Parse(time.RFC3339Nano, encoded)
		if !valid || encoded == "" || err != nil {
			state.Status, state.Reason = "failed", "GPU process inventory observation time is invalid"
			return state
		}
		state.ObservedAt = parsed
	} else if status == "stale" {
		state.ObservedAt = time.Time{}
	}
	if status != "ok" {
		if status == "unsupported" || status == "failed" || status == "stale" || status == "not_yet_sampled" {
			state.Status = status
			if state.Reason == "" {
				state.Reason = "GPU process inventory probe status: " + status
			}
		} else {
			state.Status, state.Reason = "failed", "GPU process inventory returned an unknown status"
		}
		return state
	}
	count, measured := numericLookup(values, "processes_count")
	if !measured || math.Trunc(count) != count || count < 0 || state.ObservedAt.IsZero() || !hasProvenance {
		state.Status, state.Value, state.Reason = "failed", 0, "GPU process inventory is missing a valid count, source, or observation time"
		return state
	}
	state.Status, state.Value, state.Reason = "measured", count, ""
	return state
}

// GPUProcessesMetricState projects the dynamic GPU process inventory witness
// for service-owned metric snapshots and alert evaluation.
func GPUProcessesMetricState(cycleID string, cycleTime time.Time, values map[string]interface{}) models.MetricState {
	return gpuProcessesMetricState(cycleID, cycleTime, values)
}

func diskRateMetricState(cycleID string, cycleTime time.Time, values map[string]interface{}, key string) models.MetricState {
	state := models.MetricState{
		Status:     "not_yet_sampled",
		Reason:     "disk throughput has not been sampled",
		Provenance: "system-monitor/disk_io",
		Units:      "MB/s",
		CycleID:    cycleID,
	}
	statusRaw, explicitStatus := values[key+"_status"]
	if explicitStatus {
		status, valid := statusRaw.(string)
		if !valid || status == "" || !validStoredStatus(status) {
			state.Status, state.Reason = "failed", "collector returned an invalid disk throughput status"
			return state
		}
		state.Status = status
	}
	if reason, ok := values[key+"_reason"].(string); ok && reason != "" {
		state.Reason = reason
	}
	if source, ok := values[key+"_provenance"].(string); ok && source != "" {
		state.Provenance = source
	}
	if units, ok := values[key+"_units"].(string); ok && units != "" {
		state.Units = units
	}
	if rawTime, hasTime := values[key+"_observed_at"]; hasTime {
		encoded, valid := rawTime.(string)
		if !valid || encoded == "" {
			state.Status, state.Reason = "failed", "disk throughput observation time is malformed"
			return state
		}
		parsed, err := time.Parse(time.RFC3339Nano, encoded)
		if err != nil {
			state.Status, state.Reason = "failed", "disk throughput observation time is malformed"
			return state
		}
		state.ObservedAt = parsed
	}
	if explicitStatus && state.Status != "measured" {
		if state.Status != "stale" {
			state.ObservedAt = time.Time{}
		}
		return state
	}
	value, measured := numericLookup(values, key)
	if !measured || value < 0 {
		if state.Status == "measured" || measured {
			state.Status, state.Reason = "failed", "disk throughput was marked measured without a valid nonnegative value"
		}
		state.ObservedAt = time.Time{}
		return state
	}
	if state.ObservedAt.IsZero() {
		state.ObservedAt = cycleTime
	}
	if state.Units != "MB/s" || state.ObservedAt.IsZero() {
		state.Status, state.Value, state.Reason = "failed", 0, "disk throughput has incompatible units or no observation time"
		state.ObservedAt = time.Time{}
		return state
	}
	state.Status, state.Value, state.Reason = "measured", value, ""
	return state
}

func storedMetricState(cycleID string, observedAt time.Time, collector string, values map[string]interface{}) models.MetricState {
	state := models.MetricState{
		Status:     "failed",
		Reason:     "collector did not return a measurement",
		Provenance: "system-monitor/" + collector,
		Units:      metricUnits(collector),
		CycleID:    cycleID,
		ObservedAt: observedAt,
	}
	if source, ok := values["source"].(string); ok && source != "" {
		state.Provenance = source
	}
	if collector == "network" {
		if source, ok := values["tcp_connections_provenance"].(string); ok && source != "" {
			state.Provenance = source
		} else if source, ok := values["tcp_states_provenance"].(string); ok && source != "" {
			state.Provenance = source
		}
	}
	primaryKey := map[string]string{"cpu": "usage_percent", "memory": "usage_percent", "gpu": "total_usage_percent"}[collector]
	statusRaw, statusPresent := values["status"]
	if primaryKey != "" {
		if signalStatus, exists := values[primaryKey+"_status"]; exists {
			statusRaw, statusPresent = signalStatus, true
		}
	}
	if statusPresent {
		status, valid := statusRaw.(string)
		if !valid || status == "" || !validStoredStatus(status) {
			state.Status, state.Reason = "failed", "collector returned an invalid primary metric status"
			return state
		}
		state.Status = status
	}
	if reason, ok := values["reason"].(string); ok && reason != "" {
		state.Reason = reason
	}
	if primaryKey != "" {
		applyStoredObservationTime(&state, values, primaryKey)
		if reason, ok := values[primaryKey+"_reason"].(string); ok && reason != "" {
			state.Reason = reason
		}
	}
	if !statusPresent && hasStoredMeasurement(collector, values) {
		state.Status = "measured"
	}
	if state.Status == "" {
		state.Status = "failed"
	}
	if state.Status == "measured" {
		value, valid := storedMeasurement(collector, values)
		if observedAt.IsZero() {
			state.Status = "failed"
			state.Reason = "collector marked the primary metric measured without an observation time"
		} else if !valid {
			state.Status = "failed"
			state.Reason = "collector marked the primary metric measured without a finite in-range value"
		} else {
			state.Value, state.Reason = value, ""
		}
	}
	return state
}

func hasStoredMeasurement(collector string, values map[string]interface{}) bool {
	switch collector {
	case "cpu", "memory":
		_, ok := numericLookup(values, "usage_percent")
		return ok
	case "network":
		_, ok := numericLookup(values, "tcp_connections")
		return ok
	case "gpu":
		_, ok := numericLookup(values, "total_usage_percent")
		return ok
	case "disk":
		usage, ok := values["usage"].(map[string]interface{})
		if !ok {
			return false
		}
		_, measured := numericLookup(usage, "percent")
		return measured
	default:
		return false
	}
}

func storedMeasurementValue(collector string, values map[string]interface{}) float64 {
	switch collector {
	case "cpu", "memory":
		return numericValue(values["usage_percent"])
	case "network":
		return numericValue(values["tcp_connections"])
	case "gpu":
		return numericValue(values["total_usage_percent"])
	case "disk":
		usage, _ := values["usage"].(map[string]interface{})
		return numericValue(usage["percent"])
	default:
		return 0
	}
}

func storedMeasurement(collector string, values map[string]interface{}) (float64, bool) {
	if !hasStoredMeasurement(collector, values) {
		return 0, false
	}
	value := storedMeasurementValue(collector, values)
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return 0, false
	}
	if collector == "network" && math.Trunc(value) != value {
		return 0, false
	}
	if collector != "network" && value > 100 {
		return 0, false
	}
	return value, true
}

func signalMetricState(cycleID string, observedAt time.Time, collector string, values map[string]interface{}, key string) models.MetricState {
	statusKey, reasonKey := key+"_status", key+"_reason"
	if collector == "network" && strings.HasSuffix(key, "_per_second") {
		statusKey = strings.TrimSuffix(key, "_per_second") + "_status"
		reasonKey = strings.TrimSuffix(key, "_per_second") + "_reason"
	}
	state := models.MetricState{
		Status:     "not_yet_sampled",
		Reason:     "rate has not been sampled",
		Provenance: "system-monitor/" + collector,
		Units:      signalMetricUnits(collector, key),
		CycleID:    cycleID,
		ObservedAt: observedAt,
	}
	if source, ok := values[key+"_provenance"].(string); ok && source != "" {
		state.Provenance = source
	} else if collector == "network" && strings.HasSuffix(key, "_rate_per_second") {
		if source, ok := values["tcp_rate_provenance"].(string); ok && source != "" {
			state.Provenance = source
		} else if source, ok := values["source"].(string); ok && source != "" {
			state.Provenance = source
		}
	} else if source, ok := values["source"].(string); ok && source != "" {
		state.Provenance = source
	}
	statusRaw, explicitStatus := values[statusKey]
	if explicitStatus {
		status, valid := statusRaw.(string)
		if !valid || status == "" || !validStoredStatus(status) {
			state.Status, state.Reason = "failed", "collector returned an invalid signal status"
			state.ObservedAt = time.Time{}
			return state
		}
		state.Status = status
	}
	if reason, ok := values[reasonKey].(string); ok && reason != "" {
		state.Reason = reason
	}
	applyStoredObservationTime(&state, values, key)
	if state.Status == "failed" && state.Reason == "signal observation time is malformed" {
		return state
	}
	value, hasValue := numericLookup(values, key)
	if explicitStatus && state.Status != "measured" {
		return state
	}
	if state.Status == "measured" {
		if !hasValue || !validSignalMetricValue(collector, key, value) {
			state.Status, state.Reason = "failed", "collector marked rate measured without a valid numeric value"
			return state
		}
	} else if !hasValue {
		return state
	} else if !validSignalMetricValue(collector, key, value) {
		state.Status, state.Value, state.Reason = "failed", 0, "collector returned an invalid signal value"
		return state
	}
	if observedAt.IsZero() {
		state.Status, state.Value, state.Reason = "failed", 0, "signal observation has no timestamp"
		return state
	}
	state.Status, state.Value, state.Reason = "measured", value, ""
	return state
}

func applyStoredObservationTime(state *models.MetricState, values map[string]interface{}, key string) {
	raw, present := values[key+"_observed_at"]
	if !present {
		if state.Status != "measured" {
			state.ObservedAt = time.Time{}
		}
		return
	}
	var observedAt time.Time
	switch value := raw.(type) {
	case time.Time:
		observedAt = value
	case string:
		parsed, err := time.Parse(time.RFC3339Nano, value)
		if err == nil {
			observedAt = parsed
		}
	}
	if observedAt.IsZero() {
		state.Status, state.Value, state.Reason = "failed", 0, "signal observation time is malformed"
		return
	}
	state.ObservedAt = observedAt
}

func signalMetricUnits(collector, key string) string {
	if collector == "network" {
		return "connections/second"
	}
	switch key {
	case "usage_percent", "swap_used_percent":
		return "percent"
	case "context_switches_per_second", "interrupts_per_second":
		return "per second"
	case "normalized_load_1", "normalized_load_5":
		return "load/core"
	case "core_imbalance_index":
		return "percentage points"
	case "run_queue_depth":
		return "processes"
	default:
		return "unknown"
	}
}

func validSignalMetricValue(collector, key string, value float64) bool {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return false
	}
	if collector == "network" {
		return true // signed connection deltas indicate drain as well as growth
	}
	if value < 0 {
		return false
	}
	if strings.HasSuffix(key, "_percent") && value > 100 {
		return false
	}
	if key == "run_queue_depth" {
		return math.Trunc(value) == value
	}
	return true
}

func cpuModeMetricState(cycleID string, observedAt time.Time, values map[string]interface{}, mode string) models.MetricState {
	state := models.MetricState{
		Status:     "not_yet_sampled",
		Reason:     "CPU mode breakdown has not been sampled",
		Provenance: "system-monitor/cpu",
		Units:      "percent",
		CycleID:    cycleID,
		ObservedAt: observedAt,
	}
	if source, ok := values["mode_breakdown_provenance"].(string); ok && source != "" {
		state.Provenance = source
	} else if source, ok := values["source"].(string); ok && source != "" {
		state.Provenance = source
	}
	statusRaw, explicitStatus := values["mode_breakdown_status"]
	if explicitStatus {
		status, valid := statusRaw.(string)
		if !valid || status == "" || !validStoredStatus(status) {
			state.Status, state.Reason = "failed", "collector returned an invalid CPU mode status"
			return state
		}
		state.Status = status
		if reason, ok := values["mode_breakdown_reason"].(string); ok && reason != "" {
			state.Reason = reason
		}
		if status != "measured" {
			return state
		}
	}
	var value float64
	var found bool
	switch breakdown := values["mode_breakdown"].(type) {
	case map[string]interface{}:
		value, found = numericLookup(breakdown, mode)
	case map[string]float64:
		value, found = breakdown[mode]
	}
	if !found || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 100 {
		if state.Status == "measured" || found {
			state.Status, state.Value, state.Reason = "failed", 0, "CPU mode value is missing or outside 0–100"
		}
		return state
	}
	if observedAt.IsZero() {
		state.Status, state.Value, state.Reason = "failed", 0, "CPU mode observation has no timestamp"
		return state
	}
	state.Status, state.Value, state.Reason = "measured", value, ""
	return state
}

func pressureMetricState(cycleID string, observedAt time.Time, collector string, values map[string]interface{}, valueKey, statusKey, reasonKey string) models.MetricState {
	if _, hasSignalStatus := values[valueKey+"_status"]; hasSignalStatus {
		statusKey, reasonKey = valueKey+"_status", valueKey+"_reason"
	}
	state := models.MetricState{
		Status:     "not_yet_sampled",
		Provenance: "system-monitor/" + collector,
		Units:      pressureMetricUnits(valueKey),
		CycleID:    cycleID,
		ObservedAt: observedAt,
	}
	if source, ok := values[valueKey+"_provenance"].(string); ok && source != "" {
		state.Provenance = source
	} else if strings.Contains(valueKey, "cpu_psi_") {
		if source, ok := values["cpu_psi_provenance"].(string); ok && source != "" {
			state.Provenance = source
		}
	} else if valueKey == "fragmentation_max_free_order" {
		if source, ok := values["fragmentation_provenance"].(string); ok && source != "" {
			state.Provenance = source
		}
	} else if source, ok := values["paging_provenance"].(string); ok && source != "" {
		state.Provenance = source
	}
	statusRaw, explicitStatus := values[statusKey]
	if explicitStatus {
		status, valid := statusRaw.(string)
		if !valid || status == "" || !validStoredStatus(status) {
			state.Status, state.Reason = "failed", "collector returned an invalid pressure signal status"
			return state
		}
		state.Status = status
	}
	if reason, ok := values[reasonKey].(string); ok && reason != "" {
		state.Reason = reason
	}
	if explicitStatus && state.Status != "measured" {
		return state
	}
	value, measured := numericLookup(values, valueKey)
	if !measured || !validPressureMetricValue(valueKey, value) {
		if state.Status == "measured" || measured {
			state.Status, state.Value, state.Reason = "failed", 0, "collector returned a missing or invalid pressure signal value"
		}
		return state
	}
	if observedAt.IsZero() {
		state.Status, state.Value, state.Reason = "failed", 0, "pressure signal has no observation time"
		return state
	}
	state.Status, state.Value, state.Reason = "measured", value, ""
	return state
}

func pressureMetricUnits(key string) string {
	switch {
	case strings.Contains(key, "cpu_psi_"):
		return "percent"
	case key == "fragmentation_max_free_order":
		return "order"
	case strings.Contains(key, "fault"):
		return "faults per second"
	default:
		return "pages per second"
	}
}

func validStoredStatus(status string) bool {
	switch status {
	case "measured", "not_yet_sampled", "stale", "unsupported", "failed":
		return true
	default:
		return false
	}
}

func validPressureMetricValue(key string, value float64) bool {
	if value < 0 {
		return false
	}
	if strings.Contains(key, "cpu_psi_") {
		return value <= 100
	}
	if key == "fragmentation_max_free_order" {
		return math.Trunc(value) == value
	}
	return true
}

func metricUnits(collector string) string {
	if collector == "network" {
		return "count"
	}
	return "percent"
}

func numericLookup(values map[string]interface{}, key string) (float64, bool) {
	value, ok := values[key]
	if !ok {
		return 0, false
	}
	return numeric(value)
}

func numeric(value interface{}) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, !math.IsNaN(number) && !math.IsInf(number, 0)
	case float32:
		converted := float64(number)
		return converted, !math.IsNaN(converted) && !math.IsInf(converted, 0)
	case int:
		return float64(number), true
	case int32:
		return float64(number), true
	case int64:
		return float64(number), true
	case uint:
		return float64(number), true
	case uint32:
		return float64(number), true
	case uint64:
		return float64(number), true
	case json.Number:
		parsed, err := strconv.ParseFloat(string(number), 64)
		return parsed, err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
	default:
		return 0, false
	}
}

func numericValue(value interface{}) float64 {
	number, _ := numeric(value)
	return number
}
