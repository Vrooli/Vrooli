package services

import (
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

func populateCPUDetails(detailed *models.DetailedMetrics, cpuData, processData *collectors.MetricData, topCPUProcs, topCPUSecondsProcs []models.ProcessInfo) {
	if cpuData == nil {
		return
	}

	detailed.CPUDetails = models.CPUMetrics{
		Usage:                     getFloat64Value(cpuData.Values, "usage_percent"),
		LoadAverage:               getFloat64Slice(cpuData.Values, "load_average"),
		UsageState:                metricState(cpuData, "usage_percent", "CPU has not been measured"),
		ContextSwitchesPerSecond:  metricState(cpuData, "context_switches_per_second", "context-switch counter rate has not been sampled"),
		InterruptsPerSecond:       metricState(cpuData, "interrupts_per_second", "interrupt counter rate has not been sampled"),
		NormalizedLoad1:           metricState(cpuData, "normalized_load_1", "normalized load is unavailable"),
		NormalizedLoad5:           metricState(cpuData, "normalized_load_5", "normalized load is unavailable"),
		RunQueueDepth:             metricState(cpuData, "run_queue_depth", "run-queue depth is unavailable"),
		ModeBreakdown:             metricStateMap(cpuData, "mode_breakdown", "CPU mode accounting is unavailable"),
		PerCoreUtilization:        metricStateMap(cpuData, "per_core_utilization", "per-core utilization is unavailable"),
		CoreImbalanceIndex:        metricState(cpuData, "core_imbalance_index", "core imbalance is unavailable"),
		QuotaThrottling:           metricState(cpuData, "quota_throttling", "CPU quota throttling is unavailable"),
		FrequencyDerateRatio:      metricState(cpuData, "frequency_derate_ratio", "CPU frequency backend is unavailable"),
		ThermalThrottleEvidence:   metricState(cpuData, "thermal_throttle_evidence", "thermal attribution is unavailable"),
		ThermalTripPointCelsius:   metricState(cpuData, "thermal_trip_point_celsius", "thermal trip point is unavailable"),
		ThermalTemperatureCelsius: metricState(cpuData, "thermal_temperature_celsius", "thermal temperature is unavailable"),
		ForkRate:                  metricState(processData, "fork_rate", "fork-rate counter is unavailable"),
	}
	for name, state := range detailed.CPUDetails.ModeBreakdown {
		state.Units = "percent by mode"
		detailed.CPUDetails.ModeBreakdown[name] = state
	}
	for name, state := range detailed.CPUDetails.PerCoreUtilization {
		state.Units = "percent/core"
		detailed.CPUDetails.PerCoreUtilization[name] = state
	}
	for _, thermalState := range []*models.MetricState{
		&detailed.CPUDetails.ThermalTemperatureCelsius,
		&detailed.CPUDetails.ThermalTripPointCelsius,
	} {
		if !thermalState.ObservedAt.IsZero() {
			thermalState.FreshnessSeconds = time.Since(thermalState.ObservedAt).Seconds()
			if thermalState.FreshnessSeconds < 0 {
				thermalState.Status = "failed"
				thermalState.Value = 0
				thermalState.Reason = "thermal observation timestamp is in the future"
			}
		}
	}
	detailed.CPUDetails.LoadAverageState = cpuLoadState(cpuData)

	detailed.CPUDetails.TopProcesses = topCPUProcs
	detailed.CPUDetails.TopCPUSecondsProcesses = topCPUSecondsProcs
}

// applyDetailedMetricFreshnessBudgets carries the configured collector cadence
// to every live typed reading. Consumers can then age the observation between
// server refreshes without guessing a global timeout.
func applyDetailedMetricFreshnessBudgets(detailed *models.DetailedMetrics, budgetFor func(string) float64) {
	if detailed == nil || budgetFor == nil {
		return
	}
	set := func(collector string, states ...*models.MetricState) {
		budget := budgetFor(collector)
		for _, state := range states {
			if state != nil {
				state.FreshnessBudgetSeconds = budget
			}
		}
	}
	cpu := &detailed.CPUDetails
	set("cpu", &cpu.UsageState, &cpu.ContextSwitchesPerSecond, &cpu.InterruptsPerSecond, &cpu.LoadAverageState,
		&cpu.NormalizedLoad1, &cpu.NormalizedLoad5, &cpu.RunQueueDepth, &cpu.CoreImbalanceIndex,
		&cpu.QuotaThrottling, &cpu.FrequencyDerateRatio, &cpu.ThermalThrottleEvidence,
		&cpu.ThermalTripPointCelsius, &cpu.ThermalTemperatureCelsius)
	for _, states := range []map[string]models.MetricState{cpu.ModeBreakdown, cpu.PerCoreUtilization} {
		for key, state := range states {
			state.FreshnessBudgetSeconds = budgetFor("cpu")
			states[key] = state
		}
	}
	set("process", &cpu.ForkRate)
	set("pressure", &cpu.StallSomeAvg10, &cpu.StallFullAvg10)

	memory := &detailed.MemoryDetails
	set("memory", &memory.UsageState, &memory.SwapUsage.State)
	set("pressure", &memory.Paging.SwapInPerSecond, &memory.Paging.SwapOutPerSecond,
		&memory.Paging.SwapTrafficPagesPerSecond, &memory.Paging.MajorFaultsPerSecond,
		&memory.Paging.PageFaultsPerSecond, &memory.Fragmentation.MaxFreeOrder,
		&memory.Fragmentation.LowOrderShare, &memory.Fragmentation.CompactionFailureRatio)
	for key, state := range memory.Fragmentation.CompactionRates {
		state.FreshnessBudgetSeconds = budgetFor("pressure")
		memory.Fragmentation.CompactionRates[key] = state
	}
	if memory.KernelMemory != nil {
		set("memory", &memory.KernelMemory.SlabBytes, &memory.KernelMemory.ReclaimableBytes,
			&memory.KernelMemory.UnreclaimableBytes, &memory.KernelMemory.HostTotalBytes)
	}
	if memory.MemoryPressure != nil {
		for key, state := range memory.MemoryPressure.Signals {
			state.FreshnessBudgetSeconds = budgetFor("pressure")
			memory.MemoryPressure.Signals[key] = state
		}
	}
}

func metricStateMap(data *collectors.MetricData, key, reason string) map[string]models.MetricState {
	result := map[string]models.MetricState{}
	if data == nil {
		return result
	}
	if raw, ok := data.Values[key].(map[string]float64); ok {
		status := ""
		statusValue, signalStatusPresent := data.Values[key+"_status"]
		if signalStatusPresent {
			var valid bool
			status, valid = statusValue.(string)
			if !valid || !validMetricStatus(status) {
				result["_state"] = metricState(data, key, reason)
				return result
			}
		} else if groupStatusValue, groupStatusPresent := data.Values["status"]; groupStatusPresent {
			var valid bool
			status, valid = groupStatusValue.(string)
			if !valid || !validMetricStatus(status) {
				result["_state"] = metricState(data, key, reason)
				return result
			}
		} else {
			result["_state"] = models.MetricState{Status: "failed", Reason: "collector omitted the signal status", Provenance: data.Tags["source"], Units: "percent", ObservedAt: data.Timestamp}
			return result
		}
		if status != "measured" {
			result["_state"] = metricState(data, key, reason)
			return result
		}
		if data.Timestamp.IsZero() {
			result["_state"] = models.MetricState{Status: "failed", Reason: "collector returned the signal without an observation time", Provenance: data.Tags["source"], Units: "percent"}
			return result
		}
		for name, value := range raw {
			state := models.MetricState{Status: "measured", Value: value, Units: "percent", Provenance: data.Tags["source"], ObservedAt: data.Timestamp}
			if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 100 {
				state.Status, state.Value, state.Reason = "failed", 0, "collector returned an invalid percentage"
			}
			result[name] = state
		}
	}
	if len(result) == 0 {
		result["_state"] = metricState(data, key, reason)
	}
	return result
}

func cpuLoadState(data *collectors.MetricData) models.MetricState {
	state := models.MetricState{Status: "not_yet_sampled", Reason: "load average is unavailable", Units: "load"}
	if data == nil {
		return state
	}
	state.ObservedAt = data.Timestamp
	if data.Tags != nil {
		state.Provenance = data.Tags["source"]
		state.CycleID = data.Tags["cycle_id"]
	}
	if state.Provenance == "" {
		state.Provenance = "system-monitor/cpu"
	}
	if rawObservedAt, present := data.Values["load_average_observed_at"]; present {
		observedAt, ok := metricObservedAt(rawObservedAt)
		if !ok || observedAt.IsZero() {
			state.Status, state.Reason = "failed", "collector returned an invalid observation time for load_average"
			return state
		}
		state.ObservedAt = observedAt
	}
	if rawStatus, present := data.Values["load_average_status"]; present {
		status, ok := rawStatus.(string)
		if !ok || !validMetricStatus(status) {
			state.Status, state.Reason = "failed", "collector returned an unknown state for load_average"
			return state
		}
		state.Status = status
	}
	if reason, ok := data.Values["load_average_reason"].(string); ok && reason != "" {
		state.Reason = reason
	}
	if provenance, ok := data.Values["load_average_provenance"].(string); ok && provenance != "" {
		state.Provenance = provenance
	}
	if state.Status != "measured" {
		if state.Status != "not_yet_sampled" && state.Status != "stale" && state.Status != "unsupported" && state.Status != "failed" {
			state.Status = "failed"
		}
		if state.ObservedAt.IsZero() {
			return state
		}
		if state.Status != "stale" {
			state.ObservedAt = time.Time{}
		}
		return state
	}
	if state.ObservedAt.IsZero() {
		state.Status, state.Value, state.Reason = "failed", 0, "collector returned load_average without an observation time"
		return state
	}
	loads, ok := data.Values["load_average"].([]float64)
	if !ok || len(loads) == 0 {
		state.Status, state.Value, state.Reason = "failed", 0, "collector marked load average measured but returned no values"
		return state
	}
	for _, load := range loads {
		if math.IsNaN(load) || math.IsInf(load, 0) || load < 0 {
			state.Status, state.Value, state.Reason = "failed", 0, "collector returned an invalid load average"
			return state
		}
	}
	state.Value, state.Units, state.Reason = loads[0], "load", ""
	return state
}

// populateMemoryDetails fills the memory section of detailed (including disk
// usage, which is stored under MemoryMetrics in proto).
func populateMemoryDetails(detailed *models.DetailedMetrics, memData, diskData, pressureData *collectors.MetricData, topMemProcs, topPagingProcs []models.ProcessInfo) {
	detailed.MemoryDetails.UsageState = metricState(memData, "usage_percent", "memory collector did not return usage")
	if memData == nil {
		return
	}

	detailed.MemoryDetails = models.MemoryMetrics{
		Usage:        getFloat64Value(memData.Values, "usage_percent"),
		UsageState:   metricState(memData, "usage_percent", "memory collector did not return usage"),
		KernelMemory: repository.KernelMemoryFromValues(memData.Values, "", memData.Timestamp),
	}
	detailed.MemoryDetails.SwapUsage.State = metricState(memData, "swap_used_percent", "memory collector did not return swap usage")

	if swapInfo, ok := memData.Values["swap"].(map[string]interface{}); ok {
		detailed.MemoryDetails.SwapUsage = models.SwapInfo{
			Used:    getInt64Value(swapInfo, "used"),
			Total:   getInt64Value(swapInfo, "total"),
			Percent: getFloat64Value(swapInfo, "percent"),
			State:   detailed.MemoryDetails.SwapUsage.State,
		}
	}

	detailed.MemoryDetails.TopProcesses = topMemProcs
	detailed.MemoryDetails.TopPagingProcesses = topPagingProcs
	populatePressureDetails(&detailed.MemoryDetails, pressureData)

	if diskData == nil {
		return
	}
	if diskUsage, ok := diskData.Values["usage"].(map[string]interface{}); ok {
		info := models.DiskInfo{
			Status:     getStringValue(diskUsage, "status"),
			Reason:     getStringValue(diskUsage, "reason"),
			Provenance: getStringValue(diskUsage, "provenance"),
			ObservedAt: mapObservationTime(diskUsage["observed_at"]),
		}
		if info.Status == "" {
			info.Status, info.Reason = "failed", "collector omitted disk usage observation state"
		}
		if info.Status == "measured" {
			info.Used = getInt64Value(diskUsage, "used")
			info.Total = getInt64Value(diskUsage, "total")
			info.Percent = getFloat64Value(diskUsage, "percent")
			if raw, exists := diskUsage["available"]; exists {
				var available int64
				valid := true
				switch value := raw.(type) {
				case int64:
					available = value
				case int:
					available = int64(value)
				case float64:
					if value < 0 || value > math.MaxInt64 || value != math.Trunc(value) {
						valid = false
					} else {
						available = int64(value)
					}
				default:
					valid = false
				}
				if valid && available >= 0 {
					info.Available = &available
				}
			}
		}
		detailed.MemoryDetails.DiskUsage = info
	}
}

func populatePressureDetails(memory *models.MemoryMetrics, data *collectors.MetricData) {
	if data == nil {
		return
	}
	// Cross-platform aliases published by the paging seam: Linux maps
	// pswpin/pswpout/pgmajfault/pgfault, macOS maps host_statistics64
	// swapins/swapouts/faults, and an alias a platform cannot measure
	// carries an explicit unsupported status.
	memory.Paging = models.PagingMetrics{
		SwapInPerSecond:           pressureState(data, "swap_in_per_second", "", ""),
		SwapOutPerSecond:          pressureState(data, "swap_out_per_second", "", ""),
		SwapTrafficPagesPerSecond: pressureState(data, "swap_traffic_pages_per_second", "swap_traffic_rate_status", "swap_traffic_rate_reason"),
		MajorFaultsPerSecond:      pressureState(data, "major_faults_per_second", "", ""),
		PageFaultsPerSecond:       pressureState(data, "page_faults_per_second", "", ""),
	}
	fragmentation := models.FragmentationMetrics{
		MaxFreeOrder:           pressureState(data, "fragmentation_max_free_order", "fragmentation_status", "fragmentation_reason"),
		LowOrderShare:          pressureState(data, "fragmentation_low_order_share", "fragmentation_status", "fragmentation_reason"),
		CompactionFailureRatio: pressureState(data, "compaction_failure_ratio", "compaction_failure_ratio_status", "compaction_failure_ratio_reason"),
		CompactionRates:        make(map[string]models.MetricState),
	}
	if histogram, ok := data.Values["buddyinfo"].(map[string]string); ok {
		fragmentation.Buddyinfo = histogram
	}
	for key := range data.Values {
		if strings.HasSuffix(key, "_per_second") && strings.HasPrefix(key, "compact_") {
			fragmentation.CompactionRates[strings.TrimSuffix(key, "_per_second")] = pressureState(data, key, strings.TrimSuffix(key, "_per_second")+"_rate_status", strings.TrimSuffix(key, "_per_second")+"_rate_reason")
		}
	}
	memory.Fragmentation = fragmentation
}

func pressureState(data *collectors.MetricData, valueKey, statusKey, reasonKey string) models.MetricState {
	state := models.MetricState{Status: "not_yet_sampled", Reason: "signal has not been sampled", Provenance: "system-monitor/pressure", Units: pressureUnits(valueKey), ObservedAt: data.Timestamp}
	if _, hasSignalStatus := data.Values[valueKey+"_status"]; hasSignalStatus {
		statusKey = valueKey + "_status"
		reasonKey = valueKey + "_reason"
	}
	statusValue, statusPresent := data.Values[statusKey]
	invalidStatus := false
	if statusPresent {
		status, valid := statusValue.(string)
		switch {
		case !valid || status == "":
			state.Status = "failed"
			state.Reason = "collector returned a missing or invalid signal status"
			invalidStatus = true
		case !validMetricStatus(status):
			state.Status = "failed"
			state.Reason = "collector returned an unknown signal status"
			invalidStatus = true
		default:
			state.Status = status
		}
	}
	if reason, ok := data.Values[reasonKey].(string); ok && reason != "" {
		state.Reason = reason
	}
	if source, ok := data.Values[valueKey+"_provenance"].(string); ok && source != "" {
		state.Provenance = source
	} else if strings.Contains(valueKey, "psi_") {
		if source, ok := data.Values["cpu_psi_provenance"].(string); ok && source != "" {
			state.Provenance = source
		}
	} else if strings.HasPrefix(valueKey, "fragmentation_") || strings.HasPrefix(valueKey, "compact_") || strings.Contains(valueKey, "compaction_") {
		if source, ok := data.Values["fragmentation_provenance"].(string); ok && source != "" {
			state.Provenance = source
		}
	} else if source, ok := data.Values["paging_provenance"].(string); ok && source != "" {
		state.Provenance = source
	} else if data.Tags["source"] != "" {
		state.Provenance = data.Tags["source"]
	}
	if !statusPresent {
		state.Status = "failed"
		state.Reason = "collector omitted the signal status"
		return state
	}
	if invalidStatus {
		return state
	}
	value, hasValue := data.Values[valueKey].(float64)
	if statusPresent && state.Status != "measured" {
		return state
	}
	if !hasValue || math.IsNaN(value) || math.IsInf(value, 0) || !validPressureValue(valueKey, value) {
		state.Status = "failed"
		if state.Reason == "" || state.Reason == "signal has not been sampled" {
			state.Reason = "collector returned a missing or invalid signal value"
		}
		return state
	}
	if data.Timestamp.IsZero() {
		state.Status, state.Reason = "failed", "collector returned the signal without an observation time"
		return state
	}
	state.Status, state.Value, state.Reason = "measured", value, ""
	return state
}

func pressureUnits(key string) string {
	switch {
	case strings.Contains(key, "psi_"):
		return "percent"
	case key == "fragmentation_max_free_order":
		return "order"
	case strings.Contains(key, "ratio") || strings.Contains(key, "share"):
		return "ratio"
	case strings.Contains(key, "swap_"):
		return "pages per second"
	case strings.Contains(key, "faults_"):
		return "faults per second"
	case strings.Contains(key, "compact_"):
		return "operations per second"
	default:
		return "per second"
	}
}

func validPressureValue(key string, value float64) bool {
	if value < 0 {
		return false
	}
	if strings.Contains(key, "psi_") {
		return value <= 100
	}
	if strings.Contains(key, "ratio") || strings.Contains(key, "share") {
		return value <= 1
	}
	if key == "fragmentation_max_free_order" {
		return math.Trunc(value) == value
	}
	return true
}

// populateNetworkDetails fills the network section of detailed from the network collector data.
func populateNetworkDetails(detailed *models.DetailedMetrics, netData *collectors.MetricData) {
	if netData == nil {
		detailed.NetworkDetails.Verdict = models.NetworkVerdict{State: "unavailable", Summary: "Network evidence is unavailable", Reasons: []string{"network collector returned no data"}}
		return
	}

	provenance := netData.Tags["source"]
	if provenance == "" {
		provenance = "native network collector"
	}
	detailed.NetworkDetails.Capabilities = models.NetworkCapabilities{
		TCPStates:         networkCapabilityState(netData, "tcp_states", provenance),
		InterfaceCounters: networkCapabilityState(netData, "interface_counters", provenance),
		TransportCounters: models.MetricState{Status: "unsupported", Reason: "host does not expose cumulative transport open/close counters", Provenance: "native collector"},
		Ownership:         models.MetricState{Status: "not_yet_sampled", Reason: "bounded attribution runs only for an on-demand diagnostic", Provenance: "diagnostic RPC"},
		Endpoints:         models.MetricState{Status: "not_yet_sampled", Reason: "bounded endpoint inventory runs only for an on-demand diagnostic", Provenance: "diagnostic RPC"},
	}

	if states, ok := netData.Values["tcp_states"].(map[string]int); ok && detailed.NetworkDetails.Capabilities.TCPStates.Status == "measured" && validTCPStateInventory(states) {
		detailed.NetworkDetails.TCPStates = models.TCPConnectionStates{
			Established: states["established"],
			TimeWait:    states["time_wait"],
			CloseWait:   states["close_wait"],
			FinWait1:    states["fin_wait1"],
			FinWait2:    states["fin_wait2"],
			SynSent:     states["syn_sent"],
			SynRecv:     states["syn_recv"],
			Closing:     states["closing"],
			LastAck:     states["last_ack"],
			NewSynRecv:  states["new_syn_recv"],
			Listen:      states["listen"],
			Total:       states["total"],
		}
	}
	if detailed.NetworkDetails.Capabilities.TCPStates.Status == "measured" {
		if states, ok := netData.Values["tcp_states"].(map[string]int); !ok || !validTCPStateInventory(states) {
			detailed.NetworkDetails.Capabilities.TCPStates.Status = "failed"
			detailed.NetworkDetails.Capabilities.TCPStates.Value = 0
			detailed.NetworkDetails.Capabilities.TCPStates.Reason = "collector returned an incomplete or invalid TCP state inventory"
		}
	}

	detailed.NetworkDetails.PortUsage = models.PortUsageInfo{
		Status:     "unsupported",
		Reason:     "the collector cannot reliably measure available ephemeral TCP port capacity",
		Provenance: provenance,
		ObservedAt: netData.Timestamp,
	}
	if portUsage, ok := netData.Values["port_usage"].(map[string]interface{}); ok {
		status, _ := portUsage["status"].(string)
		reason, _ := portUsage["reason"].(string)
		if status == "measured" {
			used, usedOK := exactNonnegativeInt(portUsage["used"])
			total, totalOK := exactNonnegativeInt(portUsage["total"])
			if usedOK && totalOK && total > 0 {
				state := models.MetricState{Status: status, Value: float64(used), Provenance: provenance, ObservedAt: netData.Timestamp}
				requireNetworkObservationTime(&state, netData.Timestamp)
				detailed.NetworkDetails.PortUsage = models.PortUsageInfo{Status: state.Status, Reason: state.Reason, Provenance: provenance, ObservedAt: netData.Timestamp}
				if state.Status == "measured" {
					detailed.NetworkDetails.PortUsage.Used, detailed.NetworkDetails.PortUsage.Total = int(used), int(total)
				}
			} else {
				detailed.NetworkDetails.PortUsage.Status = "failed"
				detailed.NetworkDetails.PortUsage.Reason = "collector returned invalid ephemeral port counts"
			}
		} else if status == "failed" || status == "unsupported" || status == "stale" {
			detailed.NetworkDetails.PortUsage.Status = status
			if reason != "" {
				detailed.NetworkDetails.PortUsage.Reason = reason
			}
		}
	}

	if bw, ok := netData.Values["bandwidth"].(map[string]interface{}); ok {
		detailed.NetworkDetails.NetworkStats = models.NetworkStatistics{
			BandwidthInMbps:  getFloat64Value(bw, "in_mbps"),
			BandwidthOutMbps: getFloat64Value(bw, "out_mbps"),
		}
	}
	detailed.NetworkDetails.BandwidthIn = networkBandwidthState(netData, "in_mbps", "bandwidth_in")
	detailed.NetworkDetails.BandwidthOut = networkBandwidthState(netData, "out_mbps", "bandwidth_out")

	// Attribution is present only when the collector judged the connection count
	// alarming enough to walk /proc, so its absence is expected and not an error.
	if attribution, ok := netData.Values["socket_owners"].(collectors.SocketAttribution); ok {
		owners := make([]models.SocketOwnerInfo, 0, len(attribution.Owners))
		for _, owner := range attribution.Owners {
			owners = append(owners, models.SocketOwnerInfo{PID: owner.PID, Name: owner.Comm, Connections: owner.Count})
		}
		detailed.NetworkDetails.SocketOwners = &models.SocketOwnership{
			Owners:     owners,
			Attributed: attribution.Attributed,
			Total:      attribution.Total,
			Supported:  attribution.Supported,
			Reason:     attribution.Reason,
		}
		detailed.NetworkDetails.Ownership = &models.NetworkOwnership{
			TotalConnections: attribution.Total, AttributedConnections: attribution.Attributed,
			AttributionCoveragePercent: coveragePercent(attribution.Attributed, attribution.Total),
			Truncated:                  attribution.Truncated, Reason: attribution.Reason, Provenance: "bounded /proc diagnostic",
		}
		detailed.NetworkDetails.Capabilities.Ownership = models.MetricState{Status: "measured", Value: 1, Reason: "bounded attribution evidence available", Provenance: "diagnostic RPC", ObservedAt: netData.Timestamp}
	}

	detailed.NetworkDetails.EstablishedRate = networkRateState(netData.Values, "established_rate_per_second")
	detailed.NetworkDetails.TimeWaitRate = networkRateState(netData.Values, "time_wait_rate_per_second")
	detailed.NetworkDetails.CloseWaitRate = networkRateState(netData.Values, "close_wait_rate_per_second")
	for _, state := range []*models.MetricState{&detailed.NetworkDetails.EstablishedRate, &detailed.NetworkDetails.TimeWaitRate, &detailed.NetworkDetails.CloseWaitRate} {
		witnessNetworkState(state, netData, "connections/second")
	}
	detailed.NetworkDetails.ConnectionsOpenedRate = models.MetricState{Status: "unsupported", Reason: "no native cumulative open counter", Units: "connections/second"}
	detailed.NetworkDetails.ConnectionsClosedRate = models.MetricState{Status: "unsupported", Reason: "no native cumulative close counter", Units: "connections/second"}
	witnessNetworkState(&detailed.NetworkDetails.ConnectionsOpenedRate, netData, "connections/second")
	witnessNetworkState(&detailed.NetworkDetails.ConnectionsClosedRate, netData, "connections/second")
	if rows, ok := netData.Values["interfaces"].([]map[string]interface{}); ok {
		for _, row := range rows {
			iface := models.NetworkInterface{
				Name: getStringValue(row, "name"), Up: getBoolValue(row, "up"),
				ReceivedBytes: networkCounterState(row, "received_bytes", "bytes"), TransmittedBytes: networkCounterState(row, "transmitted_bytes", "bytes"),
				ReceivedPackets: networkCounterState(row, "received_packets", "packets"), TransmittedPackets: networkCounterState(row, "transmitted_packets", "packets"),
				ReceiveErrors: networkCounterState(row, "receive_errors", "errors"), TransmitErrors: networkCounterState(row, "transmit_errors", "errors"),
				ReceiveDrops: networkCounterState(row, "receive_drops", "drops"), TransmitDrops: networkCounterState(row, "transmit_drops", "drops"),
				ReceiveBytesPerSecond: networkRateState(row, "received_bytes_per_second"), TransmitBytesPerSecond: networkRateState(row, "transmitted_bytes_per_second"),
				ReceivePacketsPerSecond: networkRateState(row, "received_packets_per_second"), TransmitPacketsPerSecond: networkRateState(row, "transmitted_packets_per_second"),
			}
			for _, state := range []*models.MetricState{&iface.ReceivedBytes, &iface.TransmittedBytes, &iface.ReceivedPackets, &iface.TransmittedPackets, &iface.ReceiveErrors, &iface.TransmitErrors, &iface.ReceiveDrops, &iface.TransmitDrops} {
				witnessNetworkState(state, netData, state.Units)
			}
			witnessNetworkState(&iface.ReceiveBytesPerSecond, netData, "bytes/second")
			witnessNetworkState(&iface.TransmitBytesPerSecond, netData, "bytes/second")
			witnessNetworkState(&iface.ReceivePacketsPerSecond, netData, "packets/second")
			witnessNetworkState(&iface.TransmitPacketsPerSecond, netData, "packets/second")
			detailed.NetworkDetails.Interfaces = append(detailed.NetworkDetails.Interfaces, iface)
		}
	} else if detailed.NetworkDetails.Capabilities.InterfaceCounters.Status == "measured" {
		detailed.NetworkDetails.Capabilities.InterfaceCounters = models.MetricState{Status: "failed", Reason: "collector marked interface counters measured but returned no interface inventory", Provenance: provenance, ObservedAt: netData.Timestamp}
	}

	detailed.NetworkDetails.Verdict = models.NetworkVerdict{State: "warning", Summary: "Network evidence is partial", Reasons: []string{"transport open/close counters are unsupported on this host"}}
	if detailed.NetworkDetails.Capabilities.TCPStates.Status == "unavailable" && detailed.NetworkDetails.Capabilities.InterfaceCounters.Status == "unavailable" {
		detailed.NetworkDetails.Verdict = models.NetworkVerdict{State: "unavailable", Summary: "Network evidence is unavailable", Reasons: []string{"native TCP and interface collectors failed"}}
	}
}

func networkBandwidthState(data *collectors.MetricData, valueKey, signal string) models.MetricState {
	state := models.MetricState{Status: "not_yet_sampled", Reason: "bandwidth rate has not been sampled", Provenance: data.Tags["source"], Units: "Mbps", ObservedAt: data.Timestamp}
	if state.Provenance == "" {
		state.Provenance = "native network collector"
	}
	if status, ok := data.Values[signal+"_status"].(string); ok && status != "" {
		state.Status = status
	}
	if reason, ok := data.Values[signal+"_reason"].(string); ok && reason != "" {
		state.Reason = reason
	}
	if state.Status == "" {
		if outer, ok := data.Values["status"].(string); ok && outer != "measured" {
			state.Status = outer
		}
	}
	bw, _ := data.Values["bandwidth"].(map[string]interface{})
	value, exists := numericMetricValue(bw[valueKey])
	if state.Status == "measured" {
		if !exists || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			state.Status, state.Reason = "failed", "collector marked bandwidth measured without a valid nonnegative rate"
		} else {
			state.Value, state.Reason = value, ""
		}
	}
	requireNetworkObservationTime(&state, data.Timestamp)
	return state
}

func validTCPStateInventory(states map[string]int) bool {
	maxInt := int(^uint(0) >> 1)
	total := 0
	for _, key := range []string{"established", "time_wait", "close_wait", "fin_wait1", "fin_wait2", "syn_sent", "syn_recv", "closing", "last_ack", "new_syn_recv", "listen"} {
		value, present := states[key]
		if !present || value < 0 {
			return false
		}
		if value > maxInt-total {
			return false
		}
		total += value
	}
	reportedTotal, present := states["total"]
	return present && reportedTotal >= 0 && reportedTotal == total
}

func exactNonnegativeInt(value interface{}) (int64, bool) {
	const maxInt64 = int64(^uint64(0) >> 1)
	maxInt := int64(^uint(0) >> 1)
	valid := func(v int64) (int64, bool) { return v, v >= 0 && v <= maxInt }
	switch v := value.(type) {
	case int:
		return valid(int64(v))
	case int32:
		return valid(int64(v))
	case int64:
		return valid(v)
	case uint:
		if uint64(v) > uint64(maxInt) {
			return 0, false
		}
		return int64(v), true
	case uint32:
		return valid(int64(v))
	case uint64:
		if v > uint64(maxInt) {
			return 0, false
		}
		return int64(v), true
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || math.Trunc(f) != f || f >= float64(maxInt64) || f > float64(maxInt) {
			return 0, false
		}
		return int64(f), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || math.Trunc(v) != v || v >= float64(maxInt64) || v > float64(maxInt) {
			return 0, false
		}
		return int64(v), true
	default:
		return 0, false
	}
}

func witnessNetworkState(state *models.MetricState, data *collectors.MetricData, units string) {
	if state == nil || data == nil {
		return
	}
	state.Units = units
	if state.Provenance == "" {
		state.Provenance = data.Tags["source"]
		if state.Provenance == "" {
			state.Provenance = "native network collector"
		}
	}
	if state.ObservedAt.IsZero() {
		state.ObservedAt = data.Timestamp
	}
	requireNetworkObservationTime(state, state.ObservedAt)
}

func requireNetworkObservationTime(state *models.MetricState, observedAt time.Time) {
	if state == nil || state.Status != "measured" {
		return
	}
	if observedAt.IsZero() {
		state.Status, state.Value, state.Reason = "failed", 0, "collector omitted the network observation time"
	}
}

func networkCapabilityState(data *collectors.MetricData, key, provenance string) models.MetricState {
	statusKey, reasonKey := key+"_status", key+"_reason"
	valueKey := key
	if key == "tcp_states" {
		statusKey, reasonKey = "tcp_states_status", "tcp_states_reason"
	}
	status, _ := data.Values[statusKey].(string)
	reason, _ := data.Values[reasonKey].(string)
	if key == "tcp_states" {
		if detail, ok := data.Values["tcp_states"].(map[string]string); ok {
			if status == "" {
				status = detail["status"]
			}
			if reason == "" {
				reason = detail["reason"]
			}
		}
	}
	if key == "interface_counters" {
		status, _ = data.Values["interface_counters_status"].(string)
		reason, _ = data.Values["interface_counters_reason"].(string)
	}
	if status == "" {
		outer, _ := data.Values["status"].(string)
		if outer != "measured" {
			status = outer
		}
	}
	if reason == "" {
		reason, _ = data.Values["reason"].(string)
	}
	if status == "" {
		if key == "tcp_states" {
			if _, ok := data.Values["tcp_states"].(map[string]int); ok {
				status = "measured"
			}
		}
		if key == "interface_counters" {
			if _, ok := data.Values["interfaces"].([]map[string]interface{}); ok {
				status = "measured"
			}
		}
	}
	state := models.MetricState{Status: "not_yet_sampled", Reason: "collector has not reported this capability", Provenance: provenance, Units: "capability", ObservedAt: data.Timestamp}
	if source, ok := data.Values[key+"_provenance"].(string); ok && source != "" {
		state.Provenance = source
	}
	if status != "" {
		state.Status = status
	}
	if reason != "" {
		state.Reason = reason
	}
	if state.Status == "" {
		state.Status = "failed"
	}
	if state.Status == "measured" {
		if key == "tcp_states" {
			if _, ok := data.Values[valueKey].(map[string]int); !ok {
				state.Status, state.Reason = "failed", "collector marked TCP states measured but returned no valid inventory"
			}
		} else if _, ok := data.Values["interfaces"].([]map[string]interface{}); !ok {
			state.Status, state.Reason = "failed", "collector marked interface counters measured but returned no valid inventory"
		}
	}
	requireNetworkObservationTime(&state, data.Timestamp)
	return state
}

func coveragePercent(attributed, total int) float64 {
	if total <= 0 {
		return 0
	}
	coverage := float64(attributed) * 100 / float64(total)
	if coverage > 100 {
		return 100
	}
	return coverage
}

func networkRateState(values map[string]interface{}, key string) models.MetricState {
	statusKey := strings.TrimSuffix(key, "_per_second") + "_status"
	reasonKey := strings.TrimSuffix(key, "_per_second") + "_reason"
	if strings.HasSuffix(key, "_bytes_per_second") {
		statusKey = strings.TrimSuffix(key, "_per_second") + "_rate_status"
		reasonKey = strings.TrimSuffix(key, "_per_second") + "_rate_reason"
	}
	state := models.MetricState{Status: "not_yet_sampled", Reason: "requires two consecutive samples", Units: "per second"}
	if source, ok := values["provenance"].(string); ok {
		state.Provenance = source
	}
	if strings.HasPrefix(key, "established_") || strings.HasPrefix(key, "time_wait_") || strings.HasPrefix(key, "close_wait_") {
		if source, ok := values["tcp_rate_provenance"].(string); ok && source != "" {
			state.Provenance = source
		}
	}
	if observedAt, ok := values["observed_at"].(time.Time); ok {
		state.ObservedAt = observedAt
	}
	if strings.HasPrefix(key, "established_") || strings.HasPrefix(key, "time_wait_") || strings.HasPrefix(key, "close_wait_") {
		state.Units = "connections/second"
	}
	if strings.HasSuffix(key, "_bytes_per_second") {
		state.Units = "bytes/second"
	}
	if status, ok := values[statusKey].(string); ok && status != "" {
		state.Status = status
	}
	if reason, ok := values[reasonKey].(string); ok && reason != "" {
		state.Reason = reason
	}
	var value float64
	valid := false
	switch raw := values[key].(type) {
	case float64:
		value, valid = raw, true
	case int64:
		value, valid = float64(raw), true
	case int:
		value, valid = float64(raw), true
	}
	signedGaugeRate := strings.HasPrefix(key, "established_") || strings.HasPrefix(key, "time_wait_") || strings.HasPrefix(key, "close_wait_")
	if state.Status == "measured" {
		if !valid || math.IsNaN(value) || math.IsInf(value, 0) || (!signedGaugeRate && value < 0) {
			state.Status, state.Reason = "failed", "collector reported an invalid numeric observation"
		} else {
			state.Value, state.Reason = value, ""
		}
	} else if state.Status == "not_yet_sampled" && valid && math.IsNaN(value) == false && math.IsInf(value, 0) == false && (signedGaugeRate || value >= 0) {
		if _, explicit := values[statusKey]; !explicit {
			state.Status, state.Value, state.Reason = "measured", value, ""
		}
	}
	return state
}

func networkCounterState(values map[string]interface{}, key, units string) models.MetricState {
	state := networkRateState(values, key)
	state.Units = units
	if _, present := values[key]; present && state.Status == "not_yet_sampled" {
		state.Status, state.Reason = "failed", "collector returned an invalid numeric counter"
	}
	return state
}

// populateSystemDetails fills the system section of detailed (file descriptors
// and inotify watchers) from the disk collector data.
func populateSystemDetails(detailed *models.DetailedMetrics, diskData *collectors.MetricData) {
	detailed.SystemDetails.APIProcessGoroutines = runtime.NumGoroutine()
	if diskData == nil {
		return
	}

	if fdInfo, ok := diskData.Values["file_descriptors"].(map[string]interface{}); ok {
		info := models.FileDescriptorInfo{
			Status:     getStringValue(fdInfo, "status"),
			Reason:     getStringValue(fdInfo, "reason"),
			Provenance: getStringValue(fdInfo, "provenance"),
			ObservedAt: mapObservationTime(fdInfo["observed_at"]),
		}
		if info.Status == "" {
			info.Status, info.Reason = "failed", "collector omitted file descriptor observation state"
		}
		if info.Status == "measured" {
			info.Used = getIntValue(fdInfo, "used")
			info.Max = getIntValue(fdInfo, "max")
			info.Percent = getFloat64Value(fdInfo, "percent")
		}
		detailed.SystemDetails.FileDescriptors = info
	}

	if inotifyInfo, ok := diskData.Values["inotify_watchers"].(map[string]interface{}); ok {
		info := models.InotifyWatcherInfo{
			Supported:  getBoolValue(inotifyInfo, "supported"),
			Status:     getStringValue(inotifyInfo, "status"),
			Reason:     getStringValue(inotifyInfo, "reason"),
			Provenance: getStringValue(inotifyInfo, "provenance"),
			ObservedAt: mapObservationTime(inotifyInfo["observed_at"]),
		}
		if info.Status == "" {
			info.Status, info.Reason = "failed", "collector omitted inotify observation state"
		}
		if info.Status == "measured" {
			info.WatchesUsed = getIntValue(inotifyInfo, "watches_used")
			info.WatchesMax = getIntValue(inotifyInfo, "watches_max")
			info.WatchesPercent = getFloat64Value(inotifyInfo, "watches_percent")
			info.InstancesUsed = getIntValue(inotifyInfo, "instances_used")
			info.InstancesMax = getIntValue(inotifyInfo, "instances_max")
			info.InstancesPercent = getFloat64Value(inotifyInfo, "instances_percent")
		}
		detailed.SystemDetails.InotifyWatchers = &info
	}
}

func mapObservationTime(value interface{}) time.Time {
	switch observedAt := value.(type) {
	case time.Time:
		return observedAt
	case string:
		parsed, err := time.Parse(time.RFC3339Nano, observedAt)
		if err == nil {
			return parsed
		}
	}
	return time.Time{}
}

// populateGPUDetails fills the GPU section of detailed from the gpu collector data.
func populateGPUDetails(detailed *models.DetailedMetrics, gpuData *collectors.MetricData) {
	if gpuData == nil {
		return
	}

	metrics := models.GPUMetrics{}
	metrics.UtilizationState = metricState(gpuData, "total_usage_percent", "GPU utilization is unavailable")
	metrics.TemperatureState = metricState(gpuData, "average_temperature_c", "GPU temperature is unavailable")
	metrics.MemoryUsedState = metricState(gpuData, "used_memory_mb", "GPU memory usage is unavailable")
	metrics.MemoryTotalState = metricState(gpuData, "total_memory_mb", "GPU memory capacity is unavailable")
	if summary, ok := gpuData.Values["summary"].(models.GPUSummary); ok {
		metrics.Summary = summary
	}
	if devices, ok := gpuData.Values["devices"].([]models.GPUDeviceMetrics); ok && metrics.UtilizationState.Status == "measured" {
		metrics.Devices = devices
	}
	if driver, ok := gpuData.Values["driver_version"].(string); ok {
		metrics.Driver = driver
	}
	if model, ok := gpuData.Values["primary_model"].(string); ok {
		metrics.Model = model
	}
	if warnings, ok := gpuData.Values["warnings"].([]string); ok {
		metrics.Errors = warnings
	}
	detailed.GPUDetails = &metrics
}

func markGPUDetailsStale(metrics *models.GPUMetrics, data *collectors.MetricData, now time.Time, interval time.Duration) {
	if metrics == nil || data == nil {
		return
	}
	if interval <= 0 {
		interval = 20 * time.Second
	}
	for _, state := range []*models.MetricState{&metrics.UtilizationState, &metrics.TemperatureState, &metrics.MemoryUsedState, &metrics.MemoryTotalState} {
		state.FreshnessBudgetSeconds = (2 * interval).Seconds()
		if state.Status != "measured" {
			continue
		}
		if state.ObservedAt.IsZero() || now.Before(state.ObservedAt) {
			state.Status = "failed"
			state.Reason = "GPU observation has an invalid timestamp"
			state.Value = 0
			continue
		}
		state.FreshnessSeconds = now.Sub(state.ObservedAt).Seconds()
		if now.Sub(state.ObservedAt) > 2*interval {
			state.Status = "stale"
			state.Reason = "GPU observation is older than the collection freshness window"
			state.Value = 0
		}
	}
	if metrics.UtilizationState.Status != "measured" {
		metrics.Devices = nil
	}
}

// markDiskDetailsStale prevents a cached filesystem capacity from looking
// current after the disk collector has missed two of its collection windows.
func markDiskDetailsStale(info *models.DiskInfo, now time.Time, interval time.Duration) {
	if info == nil {
		return
	}
	if interval <= 0 {
		interval = 30 * time.Second
	}
	info.FreshnessBudgetSeconds = (2 * interval).Seconds()
	if info.Status != "measured" {
		return
	}
	if info.ObservedAt.IsZero() || now.Before(info.ObservedAt) {
		info.Status = "failed"
		info.Reason = "disk observation has an invalid timestamp"
		return
	}
	if now.Sub(info.ObservedAt) > 2*interval {
		info.Status = "stale"
		info.Reason = "disk observation is older than two collection intervals"
	}
}

func markDiskPartitionsStale(partitions []models.DiskPartitionInfo, now time.Time, interval time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	budget := (2 * interval).Seconds()
	for i := range partitions {
		partition := &partitions[i]
		partition.FreshnessBudgetSeconds = budget
		if partition.Status != "measured" {
			continue
		}
		if partition.ObservedAt.IsZero() || now.Before(partition.ObservedAt) {
			partition.Status, partition.Reason = "failed", "volume observation has an invalid timestamp"
			continue
		}
		if now.Sub(partition.ObservedAt) > 2*interval {
			partition.Status, partition.Reason = "stale", "volume observation is older than two collection intervals"
		}
	}
}
