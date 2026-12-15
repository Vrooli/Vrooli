package convert

import (
	metricspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func metricValue(s models.MetricState, _ float64) *metricspb.MetricValue {
	if s.Status == "" {
		s.Status = "not_yet_sampled"
		s.Reason = "observation state was not provided"
	}
	value := &metricspb.MetricValue{
		Provenance:             s.Provenance,
		Units:                  s.Units,
		CycleId:                s.CycleID,
		FreshnessSeconds:       s.FreshnessSeconds,
		FreshnessBudgetSeconds: s.FreshnessBudgetSeconds,
	}
	if !s.ObservedAt.IsZero() {
		value.ObservedAt = timestamppb.New(s.ObservedAt)
	}
	switch s.Status {
	case "measured":
		value.State = &metricspb.MetricValue_Measured{Measured: s.Value}
	case "unsupported":
		if s.Reason == "" {
			s.Reason = "metric is not supported on this host"
		}
		value.State = &metricspb.MetricValue_UnsupportedReason{UnsupportedReason: s.Reason}
	case "stale":
		value.State = &metricspb.MetricValue_StaleReason{StaleReason: s.Reason}
	case "not_yet_sampled":
		value.State = &metricspb.MetricValue_NotYetSampledReason{NotYetSampledReason: s.Reason}
	default:
		if s.Reason == "" {
			s.Reason = "metric collection failed"
		}
		value.State = &metricspb.MetricValue_FailedError{FailedError: s.Reason}
	}
	return value
}

func MetricsResponseToProto(m *models.MetricsResponse) *metricspb.MetricsResponse {
	if m == nil {
		return nil
	}
	gpuState := m.GPUState
	if gpuState.Status == "" && m.GPUUsage == nil {
		gpuState = models.MetricState{Status: "unsupported", Reason: "GPU collector unavailable"}
	}
	pb := &metricspb.MetricsResponse{
		CycleId:                   m.CycleID,
		CpuUsage:                  m.CPUUsage,
		MemoryUsage:               m.MemoryUsage,
		TcpConnections:            int32(m.TCPConnections),
		GpuUsage:                  m.GPUUsage,
		Timestamp:                 timestamppb.New(m.Timestamp),
		Cpu:                       metricValue(m.CPUState, m.CPUUsage),
		Memory:                    metricValue(m.MemoryState, m.MemoryUsage),
		KernelMemory:              kernelMemoryToProto(m.KernelMemory),
		Connections:               metricValue(m.ConnectionsState, float64(m.TCPConnections)),
		Gpu:                       metricValue(gpuState, dereferenceFloat(m.GPUUsage)),
		GpuProcesses:              metricValue(m.GPUProcessesState, 0),
		Disk:                      metricValue(m.DiskState, m.DiskUsage),
		SwapTraffic:               metricValue(m.SwapTrafficState, 0),
		MajorFaults:               metricValue(m.MajorFaultsState, 0),
		FragmentationIndex:        metricValue(m.FragmentationIndexState, 0),
		NetworkBandwidthIn:        metricValue(m.NetworkBandwidthIn, 0),
		NetworkBandwidthOut:       metricValue(m.NetworkBandwidthOut, 0),
		NetworkInterfaces:         networkInterfaceSliceToProto(m.NetworkInterfaces),
		ProcessTotalCount:         metricValue(m.ProcessTotalCount, m.ProcessTotalCount.Value),
		ProcessZombieCount:        metricValue(m.ProcessZombieCount, m.ProcessZombieCount.Value),
		ProcessHighThreadCount:    metricValue(m.ProcessHighThreadCount, m.ProcessHighThreadCount.Value),
		ProcessLeakCandidateCount: metricValue(m.ProcessLeakCandidateCount, m.ProcessLeakCandidateCount.Value),
	}
	pb.Cpu = metricValue(m.CPUState, m.CPUUsage)
	pb.Memory = metricValue(m.MemoryState, m.MemoryUsage)
	pb.Connections = metricValue(m.ConnectionsState, float64(m.TCPConnections))
	pb.Gpu = metricValue(gpuState, dereferenceFloat(m.GPUUsage))
	pb.Disk = metricValue(m.DiskState, m.DiskUsage)
	return pb
}

func dereferenceFloat(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

func MetricsTimelineResponseToProto(m *models.MetricsTimelineResponse) *metricspb.MetricsTimelineResponse {
	return TimelineView(m, models.TimelineFull)
}

// TimelineView skips device, process and kernel conversions for fleet cards.
func TimelineView(m *models.MetricsTimelineResponse, view models.TimelineView) *metricspb.MetricsTimelineResponse {
	if m == nil {
		return nil
	}
	value := metricValue
	if view == models.TimelineChart || view == models.TimelineNetwork {
		value = func(state models.MetricState, fallback float64) *metricspb.MetricValue {
			return chartValue(metricValue(state, fallback))
		}
	}
	samples := make([]*metricspb.MetricTimelineSample, len(m.Samples))
	for i, s := range m.Samples {
		if view == models.TimelineFleet {
			samples[i] = &metricspb.MetricTimelineSample{CycleId: s.CycleID, Timestamp: timestamppb.New(s.Timestamp), Cpu: metricValue(s.CPUState, s.CPUUsage), Memory: metricValue(s.MemoryState, s.MemoryUsage)}
			continue
		}
		// A cycle can omit a slower collector entirely. Preserve absence instead
		// of turning the nil legacy scalar into a measured zero.
		var gpu *metricspb.MetricValue
		if s.GPUState.Status != "" || s.GPUUsage != nil {
			gpu = value(s.GPUState, dereferenceFloat(s.GPUUsage))
		}
		var diskUsage *metricspb.MetricValue
		if s.DiskUsageState.Status != "" {
			diskUsage = value(s.DiskUsageState, s.DiskUsage)
		}
		var diskReadRate, diskWriteRate *metricspb.MetricValue
		if s.DiskReadRateState.Status != "" {
			diskReadRate = value(s.DiskReadRateState, s.DiskReadRateState.Value)
		}
		if s.DiskWriteRateState.Status != "" {
			diskWriteRate = value(s.DiskWriteRateState, s.DiskWriteRateState.Value)
		}
		samples[i] = &metricspb.MetricTimelineSample{
			CycleId:                     s.CycleID,
			Timestamp:                   timestamppb.New(s.Timestamp),
			CpuUsage:                    s.CPUUsage,
			MemoryUsage:                 s.MemoryUsage,
			TcpConnections:              int32(s.TCPConnections),
			GpuUsage:                    s.GPUUsage,
			SwapUsage:                   s.SwapUsage,
			Cpu:                         value(s.CPUState, s.CPUUsage),
			Memory:                      value(s.MemoryState, s.MemoryUsage),
			KernelMemory:                kernelMemoryToProto(s.KernelMemory),
			Connections:                 value(s.ConnectionsState, float64(s.TCPConnections)),
			Gpu:                         gpu,
			Swap:                        value(s.SwapState, dereferenceFloat(s.SwapUsage)),
			DiskUsage:                   diskUsage,
			DiskReadRate:                diskReadRate,
			DiskWriteRate:               diskWriteRate,
			SwapTraffic:                 value(s.SwapTrafficState, 0),
			MajorFaults:                 value(s.MajorFaultsState, 0),
			FragmentationIndex:          value(s.FragmentationIndexState, 0),
			CpuContextSwitchesPerSecond: value(s.CPUContextSwitchesPerSecond, 0),
			CpuInterruptsPerSecond:      value(s.CPUInterruptsPerSecond, 0),
			CpuNormalizedLoad_1:         value(s.CPUNormalizedLoad1, 0),
			CpuNormalizedLoad_5:         value(s.CPUNormalizedLoad5, 0),
			CpuRunQueueDepth:            value(s.CPURunQueueDepth, 0),
			CpuStallSomeAvg10:           value(s.CPUStallSomeAvg10, 0),
			CpuStallFullAvg10:           value(s.CPUStallFullAvg10, 0),
			CpuCoreImbalanceIndex:       value(s.CPUCoreImbalanceIndex, 0),
			CpuModeIowait:               value(s.CPUModeIowait, 0),
			CpuModeSteal:                value(s.CPUModeSteal, 0),
			NetworkEstablishedRate:      value(s.NetworkEstablishedRate, 0),
			NetworkTimeWaitRate:         value(s.NetworkTimeWaitRate, 0),
			NetworkCloseWaitRate:        value(s.NetworkCloseWaitRate, 0),
			NetworkBandwidthIn:          value(s.NetworkBandwidthIn, 0),
			NetworkBandwidthOut:         value(s.NetworkBandwidthOut, 0),
			NetworkInterfaces:           timelineInterfaces(s.NetworkInterfaces, view),
			ProcessTotalCount:           value(s.ProcessTotalCount, s.ProcessTotalCount.Value),
			ProcessZombieCount:          value(s.ProcessZombieCount, s.ProcessZombieCount.Value),
			ProcessHighThreadCount:      value(s.ProcessHighThreadCount, s.ProcessHighThreadCount.Value),
			ProcessLeakCandidateCount:   value(s.ProcessLeakCandidateCount, s.ProcessLeakCandidateCount.Value),
		}
	}
	response := &metricspb.MetricsTimelineResponse{
		WindowSeconds:         int32(m.WindowSeconds),
		SampleIntervalSeconds: int32(m.SampleIntervalSeconds),
		Samples:               samples,
	}
	if !m.WindowStart.IsZero() {
		response.WindowStart = timestamppb.New(m.WindowStart)
	}
	if !m.WindowEnd.IsZero() {
		response.WindowEnd = timestamppb.New(m.WindowEnd)
	}
	return response
}

func DetailedMetricsToProto(m *models.DetailedMetrics) *metricspb.DetailedMetrics {
	if m == nil {
		return nil
	}
	pb := &metricspb.DetailedMetrics{
		CpuDetails:     cpuMetricsToProto(m.CPUDetails),
		MemoryDetails:  memoryMetricsToProto(m.MemoryDetails),
		NetworkDetails: networkMetricsToProto(m.NetworkDetails),
		SystemDetails:  systemHealthToProto(m.SystemDetails),
		Timestamp:      timestamppb.New(m.Timestamp),
	}
	if m.GPUDetails != nil {
		pb.GpuDetails = gpuMetricsToProto(m.GPUDetails)
	}
	return pb
}

func ProcessMonitorDataToProto(m *models.ProcessMonitorData) *metricspb.ProcessMonitorData {
	if m == nil {
		return nil
	}
	var processHealth *metricspb.ProcessHealthInfo
	if m.ProcessHealth != nil {
		processHealth = processHealthInfoToProto(*m.ProcessHealth)
	}
	result := &metricspb.ProcessMonitorData{
		ProcessHealth:  processHealth,
		ResourceMatrix: processInfoSliceToProto(m.ResourceMatrix),
	}
	if !m.Timestamp.IsZero() {
		result.Timestamp = timestamppb.New(m.Timestamp)
	}
	return result
}

func InfrastructureMonitorDataToProto(m *models.InfrastructureMonitorData) *metricspb.InfrastructureMonitorData {
	if m == nil {
		return nil
	}
	return &metricspb.InfrastructureMonitorData{
		DatabasePools:   connectionPoolSliceToProto(m.DatabasePools),
		HttpClientPools: connectionPoolSliceToProto(m.HTTPClientPools),
		MessageQueues:   messageQueueInfoToProto(m.MessageQueues),
		StorageIo:       storageIOInfoToProto(m.StorageIO),
		Timestamp:       timestamppb.New(m.Timestamp),
	}
}

func DiskDetailResponseToProto(m *models.DiskDetailResponse) *metricspb.DiskDetailResponse {
	if m == nil {
		return nil
	}
	return &metricspb.DiskDetailResponse{
		Partitions:     diskPartitionInfoSliceToProto(m.Partitions),
		ActiveMount:    m.ActiveMount,
		Depth:          int32(m.Depth),
		TopDirectories: diskUsageEntrySliceToProto(m.TopDirectories),
		LargestFiles:   diskUsageEntrySliceToProto(m.LargestFiles),
		Notes:          m.Notes,
		Timestamp:      timestamppb.New(m.Timestamp),
	}
}

func ProcessTimelineResponseToProto(windowSeconds int, owner string, top int, rank string, entries []repository.ProcessTimelineEntry) *metricspb.ProcessTimelineResponse {
	pbEntries := make([]*metricspb.ProcessTimelineEntry, 0, len(entries))
	for _, e := range entries {
		row := &metricspb.ProcessTimelineEntry{
			Owner:               e.Owner,
			Comm:                e.Comm,
			Pid:                 int32(e.PID),
			Aggregated:          e.Aggregated,
			CpuPct:              e.CPUPct,
			CpuSeconds:          e.CPUSeconds,
			MaxCpuPct:           e.MaxCPUPct,
			RssKb:               e.RSSKB,
			SwapKb:              e.SwapKB,
			SwapMeasuredSamples: e.SwapMeasuredSamples,
			SwapUnknownSamples:  e.SwapUnknownSamples,
			SampleCount:         e.SampleCount,
		}
		if !e.FirstSeen.IsZero() {
			row.FirstSeen = timestamppb.New(e.FirstSeen)
		}
		if !e.LastSeen.IsZero() {
			row.LastSeen = timestamppb.New(e.LastSeen)
		}
		if !e.SwapCoverageStart.IsZero() {
			row.SwapCoverageStart = timestamppb.New(e.SwapCoverageStart)
		}
		if !e.SwapCoverageEnd.IsZero() {
			row.SwapCoverageEnd = timestamppb.New(e.SwapCoverageEnd)
		}
		pbEntries = append(pbEntries, row)
	}
	response := &metricspb.ProcessTimelineResponse{
		WindowSeconds: int32(windowSeconds),
		Owner:         owner,
		Top:           int32(top),
		Count:         int32(len(pbEntries)),
		Entries:       pbEntries,
		Rank:          rank,
	}
	for _, e := range entries {
		if !e.FirstSeen.IsZero() && (response.CoveredStart == nil || e.FirstSeen.Before(response.CoveredStart.AsTime())) {
			response.CoveredStart = timestamppb.New(e.FirstSeen)
		}
		if !e.LastSeen.IsZero() && (response.CoveredEnd == nil || e.LastSeen.After(response.CoveredEnd.AsTime())) {
			response.CoveredEnd = timestamppb.New(e.LastSeen)
		}
	}
	return response
}

func cpuMetricsToProto(m models.CPUMetrics) *metricspb.CPUMetrics {
	return &metricspb.CPUMetrics{
		Usage:                     m.Usage,
		TopProcesses:              processInfoSliceToProto(m.TopProcesses),
		TopCpuSecondsProcesses:    processInfoSliceToProto(m.TopCPUSecondsProcesses),
		LoadAverage:               m.LoadAverage,
		UsageState:                metricValue(m.UsageState, m.Usage),
		ContextSwitchesPerSecond:  metricValue(m.ContextSwitchesPerSecond, 0),
		InterruptsPerSecond:       metricValue(m.InterruptsPerSecond, 0),
		LoadAverageState:          metricValue(m.LoadAverageState, 0),
		NormalizedLoad_1:          metricValue(m.NormalizedLoad1, 0),
		NormalizedLoad_5:          metricValue(m.NormalizedLoad5, 0),
		RunQueueDepth:             metricValue(m.RunQueueDepth, 0),
		CpuPsiSomeAvg10:           metricValue(m.StallSomeAvg10, 0),
		CpuPsiFullAvg10:           metricValue(m.StallFullAvg10, 0),
		ModeBreakdown:             metricStateMapToProto(m.ModeBreakdown),
		PerCoreUtilization:        metricStateMapToProto(m.PerCoreUtilization),
		CoreImbalanceIndex:        metricValue(m.CoreImbalanceIndex, 0),
		QuotaThrottling:           metricValue(m.QuotaThrottling, 0),
		FrequencyDerateRatio:      metricValue(m.FrequencyDerateRatio, 0),
		ThermalThrottleEvidence:   metricValue(m.ThermalThrottleEvidence, 0),
		ThermalTripPointCelsius:   metricValue(m.ThermalTripPointCelsius, 0),
		ThermalTemperatureCelsius: metricValue(m.ThermalTemperatureCelsius, 0),
		ForkRate:                  metricValue(m.ForkRate, 0),
	}
}

func metricStateMapToProto(states map[string]models.MetricState) map[string]*metricspb.MetricValue {
	result := make(map[string]*metricspb.MetricValue, len(states))
	for key, state := range states {
		result[key] = metricValue(state, 0)
	}
	return result
}

func memoryMetricsToProto(m models.MemoryMetrics) *metricspb.MemoryMetrics {
	pb := &metricspb.MemoryMetrics{
		Usage:              m.Usage,
		UsageState:         metricValue(m.UsageState, m.Usage),
		TopProcesses:       processInfoSliceToProto(m.TopProcesses),
		TopPagingProcesses: processInfoSliceToProto(m.TopPagingProcesses),
		SwapUsage:          swapInfoToProto(m.SwapUsage),
		DiskUsage:          diskInfoToProto(m.DiskUsage),
		Paging:             pagingMetricsToProto(m.Paging),
		Fragmentation:      fragmentationMetricsToProto(m.Fragmentation),
		MemoryPressure:     MemoryPressureToProto(m.MemoryPressure),
		KernelMemory:       kernelMemoryToProto(m.KernelMemory),
	}
	return pb
}

func kernelMemoryToProto(m *models.KernelMemoryMetrics) *metricspb.KernelMemoryMetrics {
	if m == nil {
		return nil
	}
	return &metricspb.KernelMemoryMetrics{
		SlabBytes: metricValue(m.SlabBytes, 0), ReclaimableBytes: metricValue(m.ReclaimableBytes, 0),
		UnreclaimableBytes: metricValue(m.UnreclaimableBytes, 0), HostTotalBytes: metricValue(m.HostTotalBytes, 0),
	}
}

// MemoryPressureToProto projects the memory-pressure reading. Every signal
// keeps its state; unsupported signals never become zero.
func MemoryPressureToProto(m *models.MemoryPressure) *metricspb.MemoryPressureReading {
	if m == nil {
		return nil
	}
	pb := &metricspb.MemoryPressureReading{
		Level:              m.Level,
		LevelSource:        m.LevelSource,
		LevelReason:        m.LevelReason,
		Signals:            metricStateMapToProto(m.Signals),
		ContributorsStatus: m.ContributorsStatus,
		ContributorsReason: m.ContributorsReason,
		Platform:           m.Platform,
	}
	if !m.ObservedAt.IsZero() {
		pb.ObservedAt = timestamppb.New(m.ObservedAt)
	}
	for _, c := range m.Contributors {
		pb.Contributors = append(pb.Contributors, &metricspb.MemoryPressureContributor{
			Pid:                  int32(c.PID),
			Name:                 c.Name,
			Owner:                c.Owner,
			MajorFaultsPerSecond: c.MajorFaultsPerSecond,
			FaultStatus:          c.FaultStatus,
			FaultCounter:         c.FaultCounter,
			SwapKb:               c.SwapKB,
			SwapStatus:           c.SwapStatus,
			RssKb:                c.RSSKB,
		})
	}
	return pb
}

func pagingMetricsToProto(m models.PagingMetrics) *metricspb.PagingMetrics {
	return &metricspb.PagingMetrics{
		SwapInPerSecond:           metricValue(m.SwapInPerSecond, 0),
		SwapOutPerSecond:          metricValue(m.SwapOutPerSecond, 0),
		SwapTrafficPagesPerSecond: metricValue(m.SwapTrafficPagesPerSecond, 0),
		MajorFaultsPerSecond:      metricValue(m.MajorFaultsPerSecond, 0),
		PageFaultsPerSecond:       metricValue(m.PageFaultsPerSecond, 0),
	}
}

func fragmentationMetricsToProto(m models.FragmentationMetrics) *metricspb.FragmentationMetrics {
	rates := make(map[string]*metricspb.MetricValue, len(m.CompactionRates))
	for name, value := range m.CompactionRates {
		rates[name] = metricValue(value, 0)
	}
	return &metricspb.FragmentationMetrics{
		MaxFreeOrder:           metricValue(m.MaxFreeOrder, 0),
		LowOrderShare:          metricValue(m.LowOrderShare, 0),
		CompactionFailureRatio: metricValue(m.CompactionFailureRatio, 0),
		CompactionRates:        rates,
		Buddyinfo:              m.Buddyinfo,
	}
}

func networkMetricsToProto(m models.NetworkMetrics) *metricspb.NetworkMetrics {
	pb := &metricspb.NetworkMetrics{
		TcpStates:             tcpConnectionStatesToProto(m.TCPStates),
		PortUsage:             portUsageInfoToProto(m.PortUsage),
		NetworkStats:          networkStatisticsToProto(m.NetworkStats),
		ConnectionPools:       connectionPoolSliceToProto(m.ConnectionPools),
		EstablishedRate:       metricValue(m.EstablishedRate, 0),
		TimeWaitRate:          metricValue(m.TimeWaitRate, 0),
		CloseWaitRate:         metricValue(m.CloseWaitRate, 0),
		ConnectionsOpenedRate: metricValue(m.ConnectionsOpenedRate, 0),
		ConnectionsClosedRate: metricValue(m.ConnectionsClosedRate, 0),
		Interfaces:            networkInterfaceSliceToProto(m.Interfaces),
		Endpoints:             networkEndpointSliceToProto(m.Endpoints),
		Capabilities:          networkCapabilitiesToProto(m.Capabilities),
		Verdict:               networkVerdictToProto(m.Verdict),
		BandwidthIn:           metricValue(m.BandwidthIn, 0),
		BandwidthOut:          metricValue(m.BandwidthOut, 0),
	}
	if m.Ownership != nil {
		pb.Ownership = networkOwnershipToProto(*m.Ownership)
	}
	return pb
}

func networkInterfaceSliceToProto(ms []models.NetworkInterface) []*metricspb.NetworkInterface {
	result := make([]*metricspb.NetworkInterface, len(ms))
	for i, m := range ms {
		result[i] = &metricspb.NetworkInterface{
			Name: m.Name, HardwareAddress: m.HardwareAddress, Up: m.Up,
			ReceivedBytes: metricValue(m.ReceivedBytes, 0), TransmittedBytes: metricValue(m.TransmittedBytes, 0),
			ReceivedPackets: metricValue(m.ReceivedPackets, 0), TransmittedPackets: metricValue(m.TransmittedPackets, 0),
			ReceiveErrors: metricValue(m.ReceiveErrors, 0), TransmitErrors: metricValue(m.TransmitErrors, 0),
			ReceiveDrops: metricValue(m.ReceiveDrops, 0), TransmitDrops: metricValue(m.TransmitDrops, 0),
			ReceiveBytesPerSecond: metricValue(m.ReceiveBytesPerSecond, 0), TransmitBytesPerSecond: metricValue(m.TransmitBytesPerSecond, 0),
			ReceivePacketsPerSecond: metricValue(m.ReceivePacketsPerSecond, 0), TransmitPacketsPerSecond: metricValue(m.TransmitPacketsPerSecond, 0),
		}
	}
	return result
}

func networkOwnershipToProto(m models.NetworkOwnership) *metricspb.NetworkOwnership {
	owners := make([]*metricspb.NetworkOwner, len(m.Owners))
	for i, owner := range m.Owners {
		owners[i] = &metricspb.NetworkOwner{Pid: int32(owner.PID), ProcessName: owner.ProcessName, ServiceName: owner.ServiceName, Connections: int32(owner.Connections)}
	}
	return &metricspb.NetworkOwnership{Owners: owners, TotalConnections: int32(m.TotalConnections), AttributedConnections: int32(m.AttributedConnections), AttributionCoveragePercent: m.AttributionCoveragePercent, Truncated: m.Truncated, Reason: m.Reason, Provenance: m.Provenance}
}

func networkEndpointSliceToProto(ms []models.NetworkEndpoint) []*metricspb.NetworkEndpoint {
	result := make([]*metricspb.NetworkEndpoint, len(ms))
	for i, m := range ms {
		result[i] = &metricspb.NetworkEndpoint{Scope: m.Scope, Direction: m.Direction, Port: int32(m.Port), Connections: int32(m.Connections), AgeSeconds: metricValue(m.AgeSeconds, 0), RedactedAddress: m.RedactedAddress}
	}
	return result
}

func networkCapabilitiesToProto(m models.NetworkCapabilities) *metricspb.NetworkCapabilities {
	return &metricspb.NetworkCapabilities{TcpStates: metricValue(m.TCPStates, 0), InterfaceCounters: metricValue(m.InterfaceCounters, 0), TransportCounters: metricValue(m.TransportCounters, 0), Ownership: metricValue(m.Ownership, 0), Endpoints: metricValue(m.Endpoints, 0)}
}

func networkVerdictToProto(m models.NetworkVerdict) *metricspb.NetworkVerdict {
	return &metricspb.NetworkVerdict{State: m.State, Summary: m.Summary, Reasons: m.Reasons}
}

func networkDiagnosticOwnershipToProto(m *models.NetworkOwnership) *metricspb.NetworkOwnership {
	if m == nil {
		return nil
	}
	return networkOwnershipToProto(*m)
}

func NetworkDiagnosticSnapshotToProto(m *models.NetworkDiagnosticSnapshot) *metricspb.NetworkDiagnosticSnapshot {
	if m == nil {
		return nil
	}
	endpoints := networkEndpointSliceToProto(m.Endpoints)
	return &metricspb.NetworkDiagnosticSnapshot{
		Ownership: networkDiagnosticOwnershipToProto(m.Ownership), Endpoints: endpoints,
		InventoryConnections: int32(m.InventoryConnections), Truncated: m.Truncated,
		DurationMs: m.DurationMilliseconds, FailureReason: m.FailureReason,
	}
}

func systemHealthToProto(m models.SystemHealth) *metricspb.SystemHealth {
	pb := &metricspb.SystemHealth{
		FileDescriptors:     fileDescriptorInfoToProto(m.FileDescriptors),
		ServiceDependencies: serviceHealthSliceToProto(m.ServiceDependencies),
		Certificates:        certificateInfoSliceToProto(m.Certificates),
	}
	if m.InotifyWatchers != nil {
		pb.InotifyWatchers = inotifyWatcherInfoToProto(m.InotifyWatchers)
	}
	pb.ApiProcessGoroutines = int32(m.APIProcessGoroutines)
	return pb
}

func gpuMetricsToProto(m *models.GPUMetrics) *metricspb.GPUMetrics {
	if m == nil {
		return nil
	}
	return &metricspb.GPUMetrics{
		Summary:          gpuSummaryToProto(m.Summary),
		Devices:          gpuDeviceMetricsSliceToProto(m.Devices),
		Errors:           m.Errors,
		DriverVersion:    m.Driver,
		PrimaryModel:     m.Model,
		UtilizationState: metricValue(m.UtilizationState, m.Summary.AverageUtilizationPercent),
		TemperatureState: metricValue(m.TemperatureState, m.Summary.AverageTemperatureC),
		MemoryUsedState:  metricValue(m.MemoryUsedState, m.Summary.UsedMemoryMB),
		MemoryTotalState: metricValue(m.MemoryTotalState, m.Summary.TotalMemoryMB),
	}
}

func gpuSummaryToProto(m models.GPUSummary) *metricspb.GPUSummary {
	return &metricspb.GPUSummary{
		TotalUtilizationPercent:   m.TotalUtilizationPercent,
		AverageUtilizationPercent: m.AverageUtilizationPercent,
		TotalMemoryMb:             m.TotalMemoryMB,
		UsedMemoryMb:              m.UsedMemoryMB,
		AverageTemperatureC:       m.AverageTemperatureC,
		DeviceCount:               int32(m.DeviceCount),
	}
}

func gpuDeviceMetricsSliceToProto(ms []models.GPUDeviceMetrics) []*metricspb.GPUDeviceMetrics {
	result := make([]*metricspb.GPUDeviceMetrics, len(ms))
	for i, m := range ms {
		pb := &metricspb.GPUDeviceMetrics{
			Index:                    int32(m.Index),
			Uuid:                     m.UUID,
			Name:                     m.Name,
			UtilizationPercent:       m.Utilization,
			MemoryUtilizationPercent: m.MemoryUtilization,
			MemoryUsedMb:             m.MemoryUsedMB,
			MemoryTotalMb:            m.MemoryTotalMB,
			Processes:                gpuProcessInfoSliceToProto(m.Processes),
		}
		if m.TemperatureC != nil {
			pb.TemperatureC = m.TemperatureC
		}
		if m.FanSpeedPercent != nil {
			pb.FanSpeedPercent = m.FanSpeedPercent
		}
		if m.PowerDrawW != nil {
			pb.PowerDrawW = m.PowerDrawW
		}
		if m.PowerLimitW != nil {
			pb.PowerLimitW = m.PowerLimitW
		}
		if m.SMClockMHz != nil {
			pb.SmClockMhz = m.SMClockMHz
		}
		if m.MemoryClockMHz != nil {
			pb.MemoryClockMhz = m.MemoryClockMHz
		}
		result[i] = pb
	}
	return result
}

func gpuProcessInfoSliceToProto(ms []models.GPUProcessInfo) []*metricspb.GPUProcessInfo {
	result := make([]*metricspb.GPUProcessInfo, len(ms))
	for i, m := range ms {
		pb := &metricspb.GPUProcessInfo{
			Pid:           int32(m.PID),
			ProcessName:   m.ProcessName,
			MemoryUsedMb:  m.MemoryUsedMB,
			GpuInstanceId: m.GPUInstanceID,
		}
		if m.SMUtilization != nil {
			pb.SmUtilizationPercent = m.SMUtilization
		}
		result[i] = pb
	}
	return result
}

func diskPartitionInfoSliceToProto(ms []models.DiskPartitionInfo) []*metricspb.DiskPartitionInfo {
	result := make([]*metricspb.DiskPartitionInfo, len(ms))
	for i, m := range ms {
		result[i] = &metricspb.DiskPartitionInfo{
			Device:                 m.Device,
			MountPoint:             m.MountPoint,
			FilesystemType:         m.FilesystemType,
			SizeBytes:              m.SizeBytes,
			SizeHuman:              m.SizeHuman,
			UsedBytes:              m.UsedBytes,
			UsedHuman:              m.UsedHuman,
			AvailableBytes:         m.AvailableBytes,
			AvailableHuman:         m.AvailableHuman,
			UsePercent:             m.UsePercent,
			Status:                 m.Status,
			Reason:                 m.Reason,
			Provenance:             m.Provenance,
			FreshnessBudgetSeconds: m.FreshnessBudgetSeconds,
		}
		if !m.ObservedAt.IsZero() {
			result[i].ObservedAt = timestamppb.New(m.ObservedAt)
		}
	}
	return result
}

func diskUsageEntrySliceToProto(ms []models.DiskUsageEntry) []*metricspb.DiskUsageEntry {
	result := make([]*metricspb.DiskUsageEntry, len(ms))
	for i, m := range ms {
		result[i] = &metricspb.DiskUsageEntry{
			Path:      m.Path,
			SizeBytes: m.SizeBytes,
			SizeHuman: m.SizeHuman,
			Category:  m.Category,
		}
	}
	return result
}

func processInfoSliceToProto(ms []models.ProcessInfo) []*metricspb.ProcessInfo {
	result := make([]*metricspb.ProcessInfo, len(ms))
	for i, m := range ms {
		result[i] = &metricspb.ProcessInfo{
			Pid:                  int32(m.PID),
			Name:                 m.Name,
			CpuPercent:           m.CPUPercent,
			MemoryMb:             m.MemoryMB,
			Connections:          int32(m.Connections),
			Threads:              int32(m.Threads),
			FileDescriptors:      int32(m.FDs),
			Status:               m.Status,
			Goroutines:           int32(m.Goroutines),
			SwapKb:               m.SwapKB,
			MajorFaultsPerSecond: m.MajorFaultsPerSecond,
			CpuSeconds:           m.CPUSeconds,
			CpuSecondsState:      metricValue(m.CPUSecondsState, m.CPUSeconds),
		}
	}
	return result
}

func tcpConnectionStatesToProto(m models.TCPConnectionStates) *metricspb.TCPConnectionStates {
	return &metricspb.TCPConnectionStates{
		Established: int32(m.Established),
		TimeWait:    int32(m.TimeWait),
		CloseWait:   int32(m.CloseWait),
		FinWait1:    int32(m.FinWait1),
		FinWait2:    int32(m.FinWait2),
		SynSent:     int32(m.SynSent),
		SynRecv:     int32(m.SynRecv),
		Closing:     int32(m.Closing),
		LastAck:     int32(m.LastAck),
		Listen:      int32(m.Listen),
		Total:       int32(m.Total),
	}
}

func connectionPoolSliceToProto(ms []models.ConnectionPool) []*metricspb.ConnectionPool {
	result := make([]*metricspb.ConnectionPool, len(ms))
	for i, m := range ms {
		result[i] = &metricspb.ConnectionPool{
			Name:     m.Name,
			Active:   int32(m.Active),
			Idle:     int32(m.Idle),
			MaxSize:  int32(m.MaxSize),
			Waiting:  int32(m.Waiting),
			Healthy:  m.Healthy,
			LeakRisk: m.LeakRisk,
		}
	}
	return result
}

func networkStatisticsToProto(m models.NetworkStatistics) *metricspb.NetworkStatistics {
	return &metricspb.NetworkStatistics{
		BandwidthInMbps:  m.BandwidthInMbps,
		BandwidthOutMbps: m.BandwidthOutMbps,
		PacketLoss:       m.PacketLoss,
		DnsSuccessRate:   m.DNSSuccessRate,
		DnsLatencyMs:     m.DNSLatencyMs,
	}
}

func portUsageInfoToProto(m models.PortUsageInfo) *metricspb.PortUsageInfo {
	result := &metricspb.PortUsageInfo{
		Used:       int32(m.Used),
		Total:      int32(m.Total),
		Status:     m.Status,
		Reason:     m.Reason,
		Provenance: m.Provenance,
	}
	if !m.ObservedAt.IsZero() {
		result.ObservedAt = timestamppb.New(m.ObservedAt)
	}
	return result
}

func fileDescriptorInfoToProto(m models.FileDescriptorInfo) *metricspb.FileDescriptorInfo {
	result := &metricspb.FileDescriptorInfo{
		Status:     m.Status,
		Reason:     m.Reason,
		Provenance: m.Provenance,
		Used:       int32(m.Used),
		Max:        int32(m.Max),
		Percent:    m.Percent,
	}
	if !m.ObservedAt.IsZero() {
		result.ObservedAt = timestamppb.New(m.ObservedAt)
	}
	return result
}

func serviceHealthSliceToProto(ms []models.ServiceHealth) []*metricspb.ServiceHealth {
	result := make([]*metricspb.ServiceHealth, len(ms))
	for i, m := range ms {
		result[i] = &metricspb.ServiceHealth{
			Name:      m.Name,
			Status:    m.Status,
			LatencyMs: m.LatencyMs,
			LastCheck: timestamppb.New(m.LastCheck),
			Endpoint:  m.Endpoint,
		}
	}
	return result
}

func certificateInfoSliceToProto(ms []models.CertificateInfo) []*metricspb.CertificateInfo {
	result := make([]*metricspb.CertificateInfo, len(ms))
	for i, m := range ms {
		result[i] = &metricspb.CertificateInfo{
			Domain:       m.Domain,
			DaysToExpiry: int32(m.DaysToExpiry),
			Status:       m.Status,
		}
	}
	return result
}

func inotifyWatcherInfoToProto(m *models.InotifyWatcherInfo) *metricspb.InotifyWatcherInfo {
	if m == nil {
		return nil
	}
	result := &metricspb.InotifyWatcherInfo{
		Supported:        m.Supported,
		Status:           m.Status,
		Reason:           m.Reason,
		Provenance:       m.Provenance,
		WatchesUsed:      int32(m.WatchesUsed),
		WatchesMax:       int32(m.WatchesMax),
		WatchesPercent:   m.WatchesPercent,
		InstancesUsed:    int32(m.InstancesUsed),
		InstancesMax:     int32(m.InstancesMax),
		InstancesPercent: m.InstancesPercent,
	}
	if !m.ObservedAt.IsZero() {
		result.ObservedAt = timestamppb.New(m.ObservedAt)
	}
	return result
}

func swapInfoToProto(m models.SwapInfo) *metricspb.SwapInfo {
	return &metricspb.SwapInfo{
		Used:    m.Used,
		Total:   m.Total,
		Percent: m.Percent,
		State:   metricValue(m.State, m.Percent),
	}
}

func diskInfoToProto(m models.DiskInfo) *metricspb.DiskInfo {
	result := &metricspb.DiskInfo{
		Used:                   m.Used,
		Total:                  m.Total,
		Percent:                m.Percent,
		Available:              m.Available,
		Status:                 m.Status,
		Reason:                 m.Reason,
		Provenance:             m.Provenance,
		FreshnessBudgetSeconds: m.FreshnessBudgetSeconds,
	}
	if !m.ObservedAt.IsZero() {
		result.ObservedAt = timestamppb.New(m.ObservedAt)
	}
	return result
}

func processHealthInfoToProto(m models.ProcessHealthInfo) *metricspb.ProcessHealthInfo {
	return &metricspb.ProcessHealthInfo{
		TotalProcesses:         int32(m.TotalProcesses),
		ZombieProcesses:        processInfoSliceToProto(m.ZombieProcesses),
		HighThreadCount:        processInfoSliceToProto(m.HighThreadCount),
		LeakCandidates:         processInfoSliceToProto(m.LeakCandidates),
		ZombieCount:            metricValue(m.ZombieCount, m.ZombieCount.Value),
		LeakCandidateCount:     metricValue(m.LeakCandidateCount, m.LeakCandidateCount.Value),
		TotalProcessCount:      metricValue(m.TotalProcessCount, m.TotalProcessCount.Value),
		HighThreadProcessCount: metricValue(m.HighThreadProcessCount, m.HighThreadProcessCount.Value),
	}
}

func messageQueueInfoToProto(m models.MessageQueueInfo) *metricspb.MessageQueueInfo {
	return &metricspb.MessageQueueInfo{
		RedisPubsub: &metricspb.RedisPubSubInfo{
			Subscribers:      int32(m.RedisPubSub.Subscribers),
			Channels:         int32(m.RedisPubSub.Channels),
			SubscribersState: metricValue(m.RedisPubSub.SubscribersState, float64(m.RedisPubSub.Subscribers)),
			ChannelsState:    metricValue(m.RedisPubSub.ChannelsState, float64(m.RedisPubSub.Channels)),
		},
		BackgroundJobs: &metricspb.BackgroundJobsInfo{
			Pending:      int32(m.BackgroundJobs.Pending),
			Active:       int32(m.BackgroundJobs.Active),
			Failed:       int32(m.BackgroundJobs.Failed),
			PendingState: metricValue(m.BackgroundJobs.PendingState, float64(m.BackgroundJobs.Pending)),
			ActiveState:  metricValue(m.BackgroundJobs.ActiveState, float64(m.BackgroundJobs.Active)),
			FailedState:  metricValue(m.BackgroundJobs.FailedState, float64(m.BackgroundJobs.Failed)),
		},
	}
}

func storageIOInfoToProto(m models.StorageIOInfo) *metricspb.StorageIOInfo {
	if m.ReadRate.Status == "" {
		m.ReadRate = models.MetricState{Status: "unsupported", Reason: "Disk read rate has no measured source"}
	}
	if m.WriteRate.Status == "" {
		m.WriteRate = models.MetricState{Status: "unsupported", Reason: "Disk write rate has no measured source"}
	}
	if m.QueueDepthState.Status == "" {
		m.QueueDepthState = models.MetricState{Status: "unsupported", Reason: "Disk queue depth has no measured source", Units: "requests"}
	}
	if m.IOWaitState.Status == "" {
		m.IOWaitState = models.MetricState{Status: "unsupported", Reason: "Disk I/O wait has no measured source", Units: "%"}
	}
	return &metricspb.StorageIOInfo{
		ReadRate:            metricValue(m.ReadRate, m.ReadMBPerSec),
		WriteRate:           metricValue(m.WriteRate, m.WriteMBPerSec),
		DiskQueueDepthState: metricValue(m.QueueDepthState, m.DiskQueueDepth),
		IoWaitState:         metricValue(m.IOWaitState, m.IOWaitPercent),
		DiskQueueDepth:      measuredScalar(m.QueueDepthState),
		IoWaitPercent:       measuredScalar(m.IOWaitState),
		ReadMbPerSec:        measuredScalar(m.ReadRate),
		WriteMbPerSec:       measuredScalar(m.WriteRate),
	}
}

func measuredScalar(state models.MetricState) float64 {
	if state.Status != "measured" {
		return 0
	}
	return state.Value
}

// Chart samples already identify their cycle. Retain the typed state, units
// and source observation time, including any individual failure reasons.
func chartValue(v *metricspb.MetricValue) *metricspb.MetricValue {
	if v == nil {
		return nil
	}
	return &metricspb.MetricValue{State: v.State, Units: v.Units, ObservedAt: v.ObservedAt}
}

// InterfaceRates applies the same projection to local and older remote peers.
func InterfaceRates(name string, rx, tx, rxPackets, txPackets *metricspb.MetricValue) *metricspb.NetworkInterface {
	return &metricspb.NetworkInterface{Name: name, ReceiveBytesPerSecond: chartValue(rx), TransmitBytesPerSecond: chartValue(tx), ReceivePacketsPerSecond: chartValue(rxPackets), TransmitPacketsPerSecond: chartValue(txPackets)}
}

func timelineInterfaces(rows []models.NetworkInterface, view models.TimelineView) []*metricspb.NetworkInterface {
	switch view {
	case models.TimelineChart:
		return nil
	case models.TimelineNetwork:
		out := make([]*metricspb.NetworkInterface, len(rows))
		for i, nic := range rows {
			out[i] = InterfaceRates(nic.Name, metricValue(nic.ReceiveBytesPerSecond, 0), metricValue(nic.TransmitBytesPerSecond, 0), metricValue(nic.ReceivePacketsPerSecond, 0), metricValue(nic.TransmitPacketsPerSecond, 0))
		}
		return out
	default:
		return networkInterfaceSliceToProto(rows)
	}
}
