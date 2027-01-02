package collectors

import (
	"context"
	"sort"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/procsampler"
)

// ProcessRankings keeps every view of a detail response on one observation.
type ProcessRankings struct {
	CPU, CPUSeconds, Memory, Paging []models.ProcessInfo
}

func GetProcessRankings(ctx context.Context, limit int) (ProcessRankings, error) {
	samples, err := currentProcessSamples(ctx)
	if err != nil {
		return ProcessRankings{}, err
	}

	rows := func(before func(a, b procsampler.ProcessSample) bool) []models.ProcessInfo {
		ranked := rankProcessSamples(samples, limit, before)
		result := make([]models.ProcessInfo, len(ranked))
		for i, sample := range ranked {
			result[i] = models.ProcessInfo{
				PID: sample.PID, Name: sample.Comm, CPUPercent: sample.CPUPct, MemoryMB: float64(sample.RSSKB) / 1024,
				Threads: sample.Threads, SwapKB: sample.SwapKB, MajorFaultsPerSecond: sample.MajorFaultsPerSecond,
				CPUSeconds:      sample.CPUSeconds,
				CPUSecondsState: models.MetricState{Status: sample.CPUSecondsStatus, Value: sample.CPUSeconds, Reason: sample.CPUSecondsReason, Units: "seconds"},
			}
		}
		return result
	}
	return ProcessRankings{CPU: rows(byCPU), CPUSeconds: rows(byCPUSeconds), Memory: rows(byMemory), Paging: rows(byPaging)}, nil
}

func byCPU(a, b procsampler.ProcessSample) bool {
	if a.CPUPct != b.CPUPct {
		return a.CPUPct > b.CPUPct
	}
	return a.RSSKB > b.RSSKB
}

func GetTopProcessesByCPU(limit int) ([]map[string]interface{}, error) {
	samples, err := currentProcessSamples(context.Background())
	if err != nil && err != procsampler.ErrUnsupported {
		return nil, err
	}
	return processDetails(rankProcessSamples(samples, limit, byCPU), totalMemoryKB()), nil
}

func byCPUSeconds(a, b procsampler.ProcessSample) bool {
	if a.CPUSeconds != b.CPUSeconds {
		return a.CPUSeconds > b.CPUSeconds
	}
	return a.CPUPct > b.CPUPct
}

func byMemory(a, b procsampler.ProcessSample) bool {
	if a.RSSKB != b.RSSKB {
		return a.RSSKB > b.RSSKB
	}
	return a.CPUPct > b.CPUPct
}

func GetTopProcessesByMemory(limit int) ([]map[string]interface{}, error) {
	samples, err := currentProcessSamples(context.Background())
	if err != nil && err != procsampler.ErrUnsupported {
		return nil, err
	}
	return processDetails(rankProcessSamples(samples, limit, byMemory), totalMemoryKB()), nil
}

func byPaging(a, b procsampler.ProcessSample) bool {
	if a.MajorFaultsPerSecond != b.MajorFaultsPerSecond {
		return a.MajorFaultsPerSecond > b.MajorFaultsPerSecond
	}
	return a.SwapKB > b.SwapKB
}

func processDetails(samples []procsampler.ProcessSample, totalKB int64) []map[string]interface{} {
	processes := make([]map[string]interface{}, 0, len(samples))
	for _, sample := range samples {
		processes = append(processes, map[string]interface{}{
			"threads":                 sample.Threads,
			"cpu_seconds":             sample.CPUSeconds,
			"cpu_seconds_status":      sample.CPUSecondsStatus,
			"cpu_seconds_reason":      sample.CPUSecondsReason,
			"pid":                     sample.PID,
			"name":                    sample.Comm,
			"cpu_percent":             sample.CPUPct,
			"mem_percent":             memoryPercent(sample.RSSKB, totalKB),
			"memory_mb":               float64(sample.RSSKB) / 1024,
			"swap_kb":                 sample.SwapKB,
			"major_faults_per_second": sample.MajorFaultsPerSecond,
			"metrics_status":          sample.MetricsStatus,
			"metrics_reason":          sample.MetricsReason,
		})
	}

	return processes
}

// The dashboard needs five rows. Keep only the stable leading subset, without
// sorting or copying the complete process table for every ranking.
func rankProcessSamples(samples []procsampler.ProcessSample, limit int, before func(a, b procsampler.ProcessSample) bool) []procsampler.ProcessSample {
	if limit <= 0 {
		return nil
	}
	best := make([]procsampler.ProcessSample, 0, min(limit, len(samples)))
	for _, sample := range samples {
		if sample.MetricsStatus == "unsupported" || (len(best) == limit && !before(sample, best[limit-1])) {
			continue
		}
		i := sort.Search(len(best), func(i int) bool { return before(sample, best[i]) })
		if len(best) < limit {
			best = append(best, sample)
		}
		copy(best[i+1:], best[i:])
		best[i] = sample
	}
	return best
}
