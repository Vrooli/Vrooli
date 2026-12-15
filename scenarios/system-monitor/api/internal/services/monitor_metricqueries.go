package services

import (
	"context"
	"fmt"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

func (s *MonitorService) GetCurrentMetrics(ctx context.Context) (*models.MetricsResponse, error) {
	// Get latest metrics from repository
	metrics, err := s.repo.GetLatestMetrics(ctx)
	if err != nil {
		// Fallback to real-time collection
		return s.GetCurrentMetricsFresh(ctx)
	}
	s.markStale(metrics)
	return metrics, nil
}

func (s *MonitorService) markStale(metrics *models.MetricsResponse) {
	if metrics == nil {
		return
	}
	stale := 0
	type stateSource struct {
		state     *models.MetricState
		collector string
	}
	states := []stateSource{
		{&metrics.CPUState, "cpu"}, {&metrics.MemoryState, "memory"}, {&metrics.ConnectionsState, "network"}, {&metrics.GPUState, "gpu"}, {&metrics.DiskState, "disk"},
		{&metrics.DiskReadRateState, "disk_io"}, {&metrics.DiskWriteRateState, "disk_io"},
		{&metrics.CPUContextSwitchesPerSecond, "cpu"}, {&metrics.CPUInterruptsPerSecond, "cpu"},
		{&metrics.CPUNormalizedLoad1, "cpu"}, {&metrics.CPUNormalizedLoad5, "cpu"}, {&metrics.CPURunQueueDepth, "cpu"},
		{&metrics.CPUStallSomeAvg10, "pressure"}, {&metrics.CPUStallFullAvg10, "pressure"}, {&metrics.CPUCoreImbalanceIndex, "cpu"},
		{&metrics.CPUModeIowait, "cpu"}, {&metrics.CPUModeSteal, "cpu"},
		{&metrics.NetworkEstablishedRate, "network"}, {&metrics.NetworkTimeWaitRate, "network"}, {&metrics.NetworkCloseWaitRate, "network"},
		{&metrics.NetworkBandwidthIn, "network"}, {&metrics.NetworkBandwidthOut, "network"},
		{&metrics.GPUProcessesState, "gpu"}, {&metrics.SwapState, "memory"}, {&metrics.SwapTrafficState, "pressure"},
		{&metrics.MajorFaultsState, "pressure"}, {&metrics.FragmentationIndexState, "pressure"},
		{&metrics.ProcessTotalCount, "process"}, {&metrics.ProcessZombieCount, "process"},
		{&metrics.ProcessHighThreadCount, "process"}, {&metrics.ProcessLeakCandidateCount, "process"},
	}
	if metrics.KernelMemory != nil {
		states = append(states, stateSource{&metrics.KernelMemory.SlabBytes, "memory"}, stateSource{&metrics.KernelMemory.ReclaimableBytes, "memory"},
			stateSource{&metrics.KernelMemory.UnreclaimableBytes, "memory"}, stateSource{&metrics.KernelMemory.HostTotalBytes, "memory"})
	}
	for i := range metrics.NetworkInterfaces {
		iface := &metrics.NetworkInterfaces[i]
		states = append(states,
			stateSource{&iface.ReceivedBytes, "network"}, stateSource{&iface.TransmittedBytes, "network"},
			stateSource{&iface.ReceivedPackets, "network"}, stateSource{&iface.TransmittedPackets, "network"},
			stateSource{&iface.ReceiveErrors, "network"}, stateSource{&iface.TransmitErrors, "network"},
			stateSource{&iface.ReceiveDrops, "network"}, stateSource{&iface.TransmitDrops, "network"},
			stateSource{&iface.ReceiveBytesPerSecond, "network"}, stateSource{&iface.TransmitBytesPerSecond, "network"},
			stateSource{&iface.ReceivePacketsPerSecond, "network"}, stateSource{&iface.TransmitPacketsPerSecond, "network"},
		)
	}
	for _, source := range states {
		state := source.state
		interval := s.EffectiveCollectionInterval()
		if collector, ok := s.collectors.Get(source.collector); ok && collector.GetInterval() > 0 {
			interval = collector.GetInterval()
		}
		if interval <= 0 {
			interval = 20 * time.Second
		}
		state.FreshnessBudgetSeconds = (2 * interval).Seconds()
		if state.Status != "measured" {
			continue
		}
		if state.ObservedAt.IsZero() {
			state.Status = "failed"
			state.Reason = "measured observation is missing its timestamp"
			state.Value = 0
			continue
		}
		age := s.clock.Now().Sub(state.ObservedAt)
		if age < 0 {
			state.Status = "failed"
			state.Reason = "measured observation timestamp is in the future"
			state.Value = 0
			continue
		}
		state.FreshnessSeconds = age.Seconds()
		if age > 2*interval {
			state.Status = "stale"
			state.Reason = fmt.Sprintf("last observation is older than %s", 2*interval)
			stale++
		}
	}
	s.mu.Lock()
	s.lastStaleMetricCount = stale
	s.mu.Unlock()
}

func (s *MonitorService) markNetworkDetailsStale(network *models.NetworkMetrics, data *collectors.MetricData) {
	if network == nil || data == nil {
		return
	}
	interval := s.EffectiveCollectionInterval()
	if collector, ok := s.collectors.Get("network"); ok && collector.GetInterval() > 0 {
		interval = collector.GetInterval()
	}
	if interval <= 0 {
		interval = 20 * time.Second
	}
	now := s.clock.Now()
	states := []*models.MetricState{
		&network.BandwidthIn, &network.BandwidthOut,
		&network.EstablishedRate, &network.TimeWaitRate, &network.CloseWaitRate,
		&network.ConnectionsOpenedRate, &network.ConnectionsClosedRate,
		&network.Capabilities.TCPStates, &network.Capabilities.InterfaceCounters,
		&network.Capabilities.TransportCounters, &network.Capabilities.Ownership, &network.Capabilities.Endpoints,
	}
	for i := range network.Interfaces {
		iface := &network.Interfaces[i]
		states = append(states, &iface.ReceivedBytes, &iface.TransmittedBytes, &iface.ReceivedPackets, &iface.TransmittedPackets,
			&iface.ReceiveErrors, &iface.TransmitErrors, &iface.ReceiveDrops, &iface.TransmitDrops,
			&iface.ReceiveBytesPerSecond, &iface.TransmitBytesPerSecond,
			&iface.ReceivePacketsPerSecond, &iface.TransmitPacketsPerSecond)
	}
	for _, state := range states {
		state.FreshnessBudgetSeconds = (2 * interval).Seconds()
		if state.Status != "measured" {
			continue
		}
		if state.ObservedAt.IsZero() {
			state.Status, state.Value, state.Reason = "failed", 0, "measured observation is missing its timestamp"
			continue
		}
		age := now.Sub(state.ObservedAt)
		if age < 0 {
			state.Status, state.Value, state.Reason = "failed", 0, "network observation timestamp is in the future"
			continue
		}
		state.FreshnessSeconds = age.Seconds()
		if age > 2*interval {
			state.Status = "stale"
			state.Reason = fmt.Sprintf("last network observation is older than %s", 2*interval)
		}
	}
}

// GetCurrentMetricsFresh performs on-demand metric collection using existing collectors.
func (s *MonitorService) GetCurrentMetricsFresh(ctx context.Context) (*models.MetricsResponse, error) {
	_ = ctx // retained for interface compatibility; sampling is scheduler-owned
	s.mu.RLock()
	if s.latestSnapshot != nil {
		copy := *s.latestSnapshot
		s.mu.RUnlock()
		s.markStale(&copy)
		return &copy, nil
	}
	s.mu.RUnlock()
	now := s.clock.Now()
	return &models.MetricsResponse{
		Timestamp:        now,
		CPUState:         notYetSampledState("CPU has not been sampled yet", "percent", now),
		MemoryState:      notYetSampledState("memory has not been sampled yet", "percent", now),
		ConnectionsState: notYetSampledState("network has not been sampled yet", "count", now),
		GPUState:         notYetSampledState("GPU has not been sampled yet", "percent", now),
		DiskState:        notYetSampledState("disk has not been sampled yet", "percent", now),
	}, nil
}

func (s *MonitorService) collectFromRegistry(ctx context.Context, name string) (*collectors.MetricData, error) {
	collector, ok := s.collectors.Get(name)
	if !ok || !collector.IsEnabled() {
		return nil, nil
	}
	return collector.Collect(ctx)
}

// GetPressureSnapshot performs a bounded fresh read of the pressure collector.
// Unsupported/degraded hosts return an explicit unavailable snapshot instead of
// an error so callers can make a safe fail-closed recovery decision.
func (s *MonitorService) GetPressureSnapshot(ctx context.Context) (*models.PressureSnapshot, error) {
	data, err := s.collectFromRegistry(ctx, "pressure")
	if err != nil {
		return nil, err
	}
	snapshot := &models.PressureSnapshot{Timestamp: s.clock.Now(), Memory: map[string]map[string]float64{}}
	if data == nil {
		snapshot.DegradedReason = "pressure collector is disabled"
		return snapshot, nil
	}
	snapshot.Timestamp = data.Timestamp
	if available, ok := data.Values["available"].(bool); ok {
		snapshot.Available = available
	}
	if reason, ok := data.Values["degraded_reason"].(string); ok {
		snapshot.DegradedReason = reason
	}
	if memory, ok := data.Values["memory"].(map[string]map[string]float64); ok {
		snapshot.Memory = memory
	}
	snapshot.OOMKillCount = pressureInt64(data.Values["oom_kill_count"])
	snapshot.OOMCount = pressureInt64(data.Values["oom_count"])
	return snapshot, nil
}

// GetGPUHistory returns the persisted low-cardinality GPU summary timeline.
func (s *MonitorService) GetGPUHistory(ctx context.Context, window time.Duration) (*models.GPUHistory, error) {
	if window <= 0 {
		window = time.Hour
	}
	end := s.clock.Now()
	start := s.boundedHistoryStart(end, window)
	utilization, err := s.repo.GetHistoricalMetrics(ctx, "total_usage_percent", repository.TimeRange{StartTime: start, EndTime: end})
	if err != nil {
		return nil, err
	}
	vram, err := s.repo.GetHistoricalMetrics(ctx, "used_memory_mb", repository.TimeRange{StartTime: start, EndTime: end})
	if err != nil {
		return nil, err
	}
	return &models.GPUHistory{Start: start, End: end, Utilization: gpuHistoryPoints(utilization), VRAMUsedMB: gpuHistoryPoints(vram)}, nil
}

// GetPressureHistory returns retained PSI and OOM counter evidence over a
// bounded time window. It is read-only and does not collect or scan processes.
func (s *MonitorService) GetPressureHistory(ctx context.Context, window time.Duration) (*models.PressureHistory, error) {
	if window <= 0 {
		window = time.Hour
	}
	end := s.clock.Now()
	start := s.boundedHistoryStart(end, window)
	rangeFilter := repository.TimeRange{StartTime: start, EndTime: end}
	some, err := s.repo.GetHistoricalMetrics(ctx, "memory_psi_some_avg10", rangeFilter)
	if err != nil {
		return nil, err
	}
	full, err := s.repo.GetHistoricalMetrics(ctx, "memory_psi_full_avg10", rangeFilter)
	if err != nil {
		return nil, err
	}
	oomKills, err := s.repo.GetHistoricalMetrics(ctx, "oom_kill_count", rangeFilter)
	if err != nil {
		return nil, err
	}
	return &models.PressureHistory{Start: start, End: end, SomeAvg10: gpuHistoryPoints(some), FullAvg10: gpuHistoryPoints(full), OOMKillCount: gpuHistoryPoints(oomKills)}, nil
}

// boundedHistoryStart limits forensic history reads to the repository's
// default cycle budget. The returned start is also exposed in the response,
// so a caller can see when a requested window was shortened.
func (s *MonitorService) boundedHistoryStart(end time.Time, window time.Duration) time.Time {
	s.mu.RLock()
	interval := s.metricInterval
	s.mu.RUnlock()
	if interval <= 0 {
		interval = 20 * time.Second
	}
	maxWindow := time.Duration(repository.DefaultMetricsLimit) * interval
	if window > maxWindow {
		window = maxWindow
	}
	return end.Add(-window)
}

func gpuHistoryPoints(points []repository.MetricDataPoint) []models.GPUHistoryPoint {
	out := make([]models.GPUHistoryPoint, 0, len(points))
	for _, point := range points {
		out = append(out, models.GPUHistoryPoint{Timestamp: point.Timestamp, Value: point.Value})
	}
	return out
}

func pressureInt64(value interface{}) int64 {
	switch v := value.(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	default:
		return 0
	}
}

// GetMetricsTimeline retrieves a windowed timeline of metric samples.
func (s *MonitorService) GetMetricsTimeline(ctx context.Context, windowSeconds, sampleIntervalSeconds int) (*models.MetricsTimelineResponse, error) {
	return s.GetMetricsTimelineView(ctx, windowSeconds, sampleIntervalSeconds, models.TimelineFull)
}

func (s *MonitorService) GetMetricsTimelineView(ctx context.Context, windowSeconds, sampleIntervalSeconds int, view models.TimelineView) (*models.MetricsTimelineResponse, error) {
	if windowSeconds <= 0 {
		windowSeconds = 120
	}
	// Anchor automatic chart buckets to fixed UTC boundaries. Refreshing a
	// chart then changes only its partial edges, without moving completed
	// observations between buckets. Keep legacy and explicit intervals intact.
	align := sampleIntervalSeconds <= 0 && (view == models.TimelineChart || view == models.TimelineNetwork)
	if sampleIntervalSeconds <= 0 {
		budget := repository.DefaultMetricsLimit
		if align {
			budget--
		} // two partial edge buckets can occupy one extra slot
		sampleIntervalSeconds = max(5, 1+(windowSeconds-1)/budget)
	}

	now := s.clock.Now()
	start := now.Add(-time.Duration(windowSeconds) * time.Second)
	interval := time.Duration(sampleIntervalSeconds) * time.Second
	// Return at most the newest 1000 buckets, and report the effective window
	// when a requested interval would exceed that bound.
	if int64(windowSeconds) > int64(sampleIntervalSeconds)*repository.DefaultMetricsLimit {
		maxWindow := time.Duration(int64(sampleIntervalSeconds)*repository.DefaultMetricsLimit) * time.Second
		start = now.Add(-maxWindow)
		windowSeconds = int(maxWindow / time.Second)
	}
	var buckets []repository.TimeRange
	for end := now; end.After(start); {
		begin := end.Add(-interval)
		if align && end.Equal(now) {
			begin = end.Add(-time.Nanosecond).Truncate(interval)
		}
		if begin.Before(start) {
			begin = start
		}
		buckets = append(buckets, repository.TimeRange{StartTime: begin, EndTime: end})
		end = begin
	}
	for i, j := 0, len(buckets)-1; i < j; i, j = i+1, j-1 {
		buckets[i], buckets[j] = buckets[j], buckets[i]
	}

	results, err := s.repo.GetMetrics(ctx, repository.MetricsFilter{
		TimeRange: repository.TimeRange{
			StartTime: start,
			EndTime:   now,
		},
		SampleBuckets: buckets,
		TimelineView:  view,
	})
	if err != nil {
		return nil, err
	}

	samples := make([]models.MetricTimelineSample, 0, len(results))
	for _, m := range results {
		samples = append(samples, models.MetricTimelineSample{
			CycleID:                     m.CycleID,
			Timestamp:                   m.Timestamp,
			CPUUsage:                    m.CPUUsage,
			MemoryUsage:                 m.MemoryUsage,
			TCPConnections:              m.TCPConnections,
			GPUUsage:                    m.GPUUsage,
			SwapUsage:                   m.SwapUsage,
			DiskUsage:                   m.DiskUsage,
			DiskUsageState:              m.DiskState,
			DiskReadRateState:           m.DiskReadRateState,
			DiskWriteRateState:          m.DiskWriteRateState,
			CPUState:                    m.CPUState,
			CPUContextSwitchesPerSecond: m.CPUContextSwitchesPerSecond,
			CPUInterruptsPerSecond:      m.CPUInterruptsPerSecond,
			CPUNormalizedLoad1:          m.CPUNormalizedLoad1,
			CPUNormalizedLoad5:          m.CPUNormalizedLoad5,
			CPURunQueueDepth:            m.CPURunQueueDepth,
			CPUStallSomeAvg10:           m.CPUStallSomeAvg10,
			CPUStallFullAvg10:           m.CPUStallFullAvg10,
			CPUCoreImbalanceIndex:       m.CPUCoreImbalanceIndex,
			CPUModeIowait:               m.CPUModeIowait,
			CPUModeSteal:                m.CPUModeSteal,
			MemoryState:                 m.MemoryState,
			KernelMemory:                m.KernelMemory,
			ConnectionsState:            m.ConnectionsState,
			GPUState:                    m.GPUState,
			SwapState:                   m.SwapState,
			SwapTrafficState:            m.SwapTrafficState,
			MajorFaultsState:            m.MajorFaultsState,
			FragmentationIndexState:     m.FragmentationIndexState,
			NetworkEstablishedRate:      m.NetworkEstablishedRate,
			NetworkTimeWaitRate:         m.NetworkTimeWaitRate,
			NetworkCloseWaitRate:        m.NetworkCloseWaitRate,
			NetworkBandwidthIn:          m.NetworkBandwidthIn,
			NetworkBandwidthOut:         m.NetworkBandwidthOut,
			NetworkInterfaces:           m.NetworkInterfaces,
			ProcessTotalCount:           m.ProcessTotalCount,
			ProcessZombieCount:          m.ProcessZombieCount,
			ProcessHighThreadCount:      m.ProcessHighThreadCount,
			ProcessLeakCandidateCount:   m.ProcessLeakCandidateCount,
		})
	}

	return &models.MetricsTimelineResponse{
		WindowStart:           start,
		WindowEnd:             now,
		WindowSeconds:         windowSeconds,
		SampleIntervalSeconds: sampleIntervalSeconds,
		Samples:               samples,
	}, nil
}

// GetDetailedMetrics retrieves comprehensive system metrics
