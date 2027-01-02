package services

// DOC: docs/concepts/ARCHITECTURE.md#memory-pressure

import (
	"context"
	"errors"
	"runtime"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/procsampler"
)

// memoryPressureContributorLimit bounds attribution to the few processes an
// operator can act on.
const memoryPressureContributorLimit = 5

// GetKernelMemory returns the existing scheduler-owned observation without
// starting another collection. Individual fields carry their own availability.
func (s *MonitorService) GetKernelMemory(ctx context.Context) (*models.KernelMemoryMetrics, error) {
	snapshot, err := s.GetCurrentMetricsFresh(ctx)
	if err != nil {
		return nil, err
	}
	return snapshot.KernelMemory, nil
}

// GetMemoryPressure returns the scheduler-owned memory-pressure reading. When
// the level is elevated or critical it attaches the top paging contributors
// from the shared process sampler, with scenario ownership attributed.
func (s *MonitorService) GetMemoryPressure(ctx context.Context) (*models.MemoryPressure, error) {
	data := s.latestCollectorSnapshot()["pressure"]
	if data == nil {
		return &models.MemoryPressure{
			Level:              collectors.MemoryPressureUnknown,
			LevelSource:        "system-monitor/pressure",
			LevelReason:        "the pressure collector has not sampled yet",
			Platform:           runtime.GOOS,
			Signals:            map[string]models.MetricState{},
			ContributorsStatus: "not_requested",
			ObservedAt:         s.clock.Now(),
		}, nil
	}
	reading, ok := data.Values["memory_pressure"].(collectors.MemoryPressureReading)
	if !ok {
		return nil, errors.New("pressure collector payload has no memory-pressure reading")
	}
	result := MemoryPressureFromReading(reading)
	s.applyMemoryPressureFreshness(result)
	if collectors.LevelRank(result.Level) < collectors.LevelRank(collectors.MemoryPressureElevated) {
		result.ContributorsStatus = "not_requested"
		result.ContributorsReason = "contributors are attributed only at elevated or critical pressure"
		return result, nil
	}
	if s.sampler == nil {
		result.ContributorsStatus = "unsupported"
		result.ContributorsReason = "no process sampler is configured"
		return result, nil
	}
	s.mu.RLock()
	samples := append([]procsampler.ProcessSample(nil), s.latestProcessSamples...)
	sampledAt := s.latestProcessSamplesAt
	sampleStatus := s.latestProcessSamplesStatus
	sampleReason := s.latestProcessSamplesReason
	interval := s.procSampleEvery
	s.mu.RUnlock()
	if sampledAt.IsZero() {
		result.ContributorsStatus = "not_yet_sampled"
		result.ContributorsReason = "the scheduled process sampler has not produced a snapshot yet"
		return result, nil
	}
	if sampleStatus == "unsupported" {
		result.ContributorsStatus = "unsupported"
		result.ContributorsReason = sampleReason
		return result, nil
	}
	if sampleStatus == "failed" {
		result.ContributorsStatus = "failed"
		result.ContributorsReason = sampleReason
		return result, nil
	}
	if interval <= 0 {
		interval = 20 * time.Second
	}
	age := s.clock.Now().Sub(sampledAt)
	if age < -5*time.Second {
		result.ContributorsStatus = "failed"
		result.ContributorsReason = "the scheduled process snapshot is implausibly future-dated"
		return result, nil
	}
	if age > 2*interval {
		result.ContributorsStatus = "stale"
		result.ContributorsReason = "the scheduled process snapshot is older than two process-sampling intervals"
		return result, nil
	}
	result.Contributors = MemoryPressureContributors(samples, memoryPressureContributorLimit)
	result.ContributorsStatus = "measured"
	if len(result.Contributors) == 0 {
		result.ContributorsReason = "no process has a measured fault rate or swapped memory yet"
	}
	return result, nil
}

func (s *MonitorService) applyMemoryPressureFreshness(result *models.MemoryPressure) {
	if result == nil {
		return
	}
	now := s.clock.Now()
	if result.ObservedAt.IsZero() {
		result.Level = collectors.MemoryPressureUnknown
		result.LevelReason = "memory-pressure reading is missing its observation time"
		markPressureSignalsUnavailable(result, "failed", result.LevelReason)
		return
	}
	age := now.Sub(result.ObservedAt)
	if age < -5*time.Second {
		result.Level = collectors.MemoryPressureUnknown
		result.LevelReason = "memory-pressure reading is implausibly future-dated"
		markPressureSignalsUnavailable(result, "failed", result.LevelReason)
		return
	}
	if age < 0 {
		age = 0
	}
	limit := s.memoryPressureFreshnessLimit()
	stale := age > limit
	for name, state := range result.Signals {
		state.FreshnessSeconds = age.Seconds()
		state.FreshnessBudgetSeconds = limit.Seconds()
		if stale && state.Status == collectors.SignalMeasured {
			state.Status = "stale"
			state.Reason = "last observation is older than the memory-pressure freshness limit"
		}
		result.Signals[name] = state
	}
	if stale {
		result.Level = collectors.MemoryPressureUnknown
		result.LevelSource = "system-monitor/pressure"
		result.LevelReason = "memory-pressure reading is stale: last observed " + age.Round(time.Second).String() + "; freshness limit " + limit.String()
		return
	}
	if result.LevelSource == "" || result.LevelReason == "" || collectors.LevelRank(result.Level) == 0 && result.Level != collectors.MemoryPressureUnknown {
		result.Level = collectors.MemoryPressureUnknown
		result.LevelSource = "system-monitor/pressure"
		result.LevelReason = "memory-pressure verdict is missing a valid level, source, or deciding reason"
	}
}

func (s *MonitorService) memoryPressureFreshnessLimit() time.Duration {
	interval := s.EffectiveCollectionInterval()
	if s.collectors != nil {
		if collector, ok := s.collectors.Get("pressure"); ok && collector.GetInterval() > 0 {
			interval = collector.GetInterval()
		}
	}
	if interval <= 0 {
		interval = 10 * time.Second
	}
	return 2 * interval
}

func markPressureSignalsUnavailable(result *models.MemoryPressure, status, reason string) {
	for name, state := range result.Signals {
		if state.Status == collectors.SignalMeasured {
			state.Status = status
			state.Reason = reason
			result.Signals[name] = state
		}
	}
}

// MemoryPressureFromReading projects a collector reading onto the API model.
func MemoryPressureFromReading(reading collectors.MemoryPressureReading) *models.MemoryPressure {
	result := &models.MemoryPressure{
		Level:       reading.Level,
		LevelSource: reading.LevelSource,
		LevelReason: reading.LevelReason,
		Platform:    reading.Platform,
		Signals:     make(map[string]models.MetricState, len(reading.Signals)),
		ObservedAt:  reading.ObservedAt,
	}
	for name, signal := range reading.Signals {
		result.Signals[name] = models.MetricState{
			Status:     signal.Status,
			Value:      signal.Value,
			Reason:     signal.Reason,
			Provenance: signal.Provenance,
			Units:      signal.Units,
			ObservedAt: reading.ObservedAt,
		}
	}
	return result
}

// MemoryPressureContributors ranks samples by measured fault rate, then
// swapped memory, and maps them to the API model with owner attribution.
func MemoryPressureContributors(samples []procsampler.ProcessSample, limit int) []models.MemoryPressureContributor {
	ranked := procsampler.RankPagingContributors(samples, limit)
	out := make([]models.MemoryPressureContributor, 0, len(ranked))
	for _, sample := range ranked {
		owner := sample.Owner
		if owner == "" {
			owner = procsampler.OwnerUnknown
		}
		faultStatus := sample.FaultStatus
		if faultStatus == "" {
			faultStatus = procsampler.FaultUnsupported
		}
		swapStatus := sample.SwapStatus
		if swapStatus == "" {
			swapStatus = "unsupported"
		}
		out = append(out, models.MemoryPressureContributor{
			PID:                  sample.PID,
			Name:                 sample.Comm,
			Owner:                owner,
			MajorFaultsPerSecond: sample.MajorFaultsPerSecond,
			FaultStatus:          faultStatus,
			FaultCounter:         sample.FaultCounter,
			SwapKB:               sample.SwapKB,
			SwapStatus:           swapStatus,
			RSSKB:                sample.RSSKB,
		})
	}
	return out
}
