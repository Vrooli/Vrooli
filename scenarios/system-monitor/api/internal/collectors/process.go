package collectors

import (
	"context"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/procsampler"
)

// ProcessCollector collects process metrics
type ProcessCollector struct {
	BaseCollector
	forkRate forkRateTracker
}

var (
	topProcessSamplerMu sync.Mutex
	topProcessSampler   procsampler.Sampler = procsampler.NewSampler()
)

func SetTopProcessSampler(sampler procsampler.Sampler) {
	topProcessSamplerMu.Lock()
	defer topProcessSamplerMu.Unlock()
	if sampler == nil {
		topProcessSampler = procsampler.NewSampler()
		return
	}
	topProcessSampler = sampler
}

// NewProcessCollector creates a new process collector
func NewProcessCollector() *ProcessCollector {
	return &ProcessCollector{
		BaseCollector: NewBaseCollector("process", 20*time.Second),
	}
}

// Collect gathers process metrics. Zombie and high-thread results are computed
// once here and reused for the health summary — previously getProcessHealth
// re-shelled both queries, doubling the forks per cycle.
func (c *ProcessCollector) Collect(ctx context.Context) (*MetricData, error) {
	if collectorOS != runtime.GOOS {
		return unsupportedMetricData(c.GetName(), "process"), nil
	}
	samples, err := currentProcessSamples(ctx)
	if err != nil {
		if err == procsampler.ErrUnsupported {
			return unsupportedMetricData(c.GetName(), "process"), nil
		}
		return &MetricData{
			CollectorName: c.GetName(),
			Timestamp:     time.Now(),
			Type:          "process",
			Values: map[string]interface{}{
				"status": "failed",
				"reason": "native process table unavailable: " + err.Error(),
			},
		}, nil
	}
	totalProcesses := len(samples)
	zombieProcesses, zombieCount := zombieProcessesFromSamples(samples)
	highThreadProcesses := highThreadProcessesFromSamples(samples)
	highThreadCount := highThreadProcessCount(samples)
	processHealth := c.processHealth(samples, totalProcesses, zombieCount, highThreadProcesses)
	zombieStatus, zombieReason := zombieStateCapability(collectorOS)
	processHealth["zombie_count_status"] = zombieStatus
	if zombieReason != "" {
		processHealth["zombie_count_reason"] = zombieReason
	}
	topSamples := rankProcessSamples(samples, 10, func(a, b procsampler.ProcessSample) bool {
		if a.CPUPct != b.CPUPct {
			return a.CPUPct > b.CPUPct
		}
		return a.RSSKB > b.RSSKB
	})
	topProcesses := cpuProcessDetails(topSamples)

	now := time.Now()
	values := map[string]interface{}{
		"total_count":             totalProcesses,
		"zombie_processes":        zombieProcesses,
		"high_thread_count":       highThreadProcesses,
		"high_thread_count_total": highThreadCount,
		"top_by_cpu":              topProcesses,
		"process_health":          processHealth,
	}
	// Process-creation rate. A fork storm is invisible in total_count because
	// the processes are short-lived: the population stays flat while the host
	// burns its CPU in the kernel creating and reaping them.
	for key, value := range forkRateValues(&c.forkRate, readForkRate(), now) {
		values[key] = value
	}

	return &MetricData{
		CollectorName: c.GetName(),
		Timestamp:     now,
		Type:          "process",
		Values:        values,
	}, nil
}

func currentProcessSamples(ctx context.Context) ([]procsampler.ProcessSample, error) {
	topProcessSamplerMu.Lock()
	defer topProcessSamplerMu.Unlock()
	return topProcessSampler.Sample(ctx)
}

func zombieProcessesFromSamples(samples []procsampler.ProcessSample) ([]map[string]interface{}, int) {
	zombies := make([]map[string]interface{}, 0)
	count := 0
	for _, sample := range samples {
		if sample.State != "Z" && sample.State != "z" {
			continue
		}
		count++
		if len(zombies) < 10 {
			zombies = append(zombies, map[string]interface{}{
				"pid":    sample.PID,
				"name":   sample.Comm,
				"status": "zombie",
			})
		}
	}
	return zombies, count
}

func highThreadProcessesFromSamples(samples []procsampler.ProcessSample) []map[string]interface{} {
	ordered := append([]procsampler.ProcessSample(nil), samples...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Threads > ordered[j].Threads })
	processes := make([]map[string]interface{}, 0)
	for _, sample := range ordered {
		if sample.Threads <= 20 {
			continue
		}
		process := map[string]interface{}{
			"pid":     sample.PID,
			"name":    sample.Comm,
			"threads": sample.Threads,
		}
		if sample.MetricsStatus == "measured" {
			process["cpu_percent"] = sample.CPUPct
			process["memory_mb"] = float64(sample.RSSKB) / 1024
		}
		processes = append(processes, process)
		if len(processes) >= 5 {
			break
		}
	}
	return processes
}

func highThreadProcessCount(samples []procsampler.ProcessSample) int {
	count := 0
	for _, sample := range samples {
		if sample.Threads > 20 {
			count++
		}
	}
	return count
}

// processHealth builds the health summary from the measurements and process
// snapshot already computed in Collect; it does not scan the process table
// again to answer the critical-process presence checks.
func (c *ProcessCollector) processHealth(samples []procsampler.ProcessSample, totalProcesses, zombieCount int, highThread []map[string]interface{}) map[string]interface{} {
	health := map[string]interface{}{
		"status":             "healthy",
		"total_count":        totalProcesses,
		"zombie_count":       zombieCount,
		"high_thread_count":  len(highThread),
		"critical_processes": criticalProcessesFromSamples(samples),
	}

	if zombieCount > 5 || len(highThread) > 10 {
		health["status"] = "warning"
	}

	return health
}

func zombieStateCapability(osName string) (status, reason string) {
	switch osName {
	case "linux", "darwin":
		return "measured", ""
	case "windows":
		return "unsupported", "Windows process snapshots do not expose the Unix zombie state"
	default:
		return "unsupported", "native process state is unavailable for this platform"
	}
}

// criticalProcessNames are the processes whose presence is reported in the
// health summary.
var criticalProcessNames = []string{
	"postgres",
	"redis-server",
	"node",
	"system-monitor-api",
}

// criticalProcessesFromSamples reports presence from the collector cycle's
// process table snapshot, so every metric in the cycle describes the same set.
func criticalProcessesFromSamples(samples []procsampler.ProcessSample) []map[string]interface{} {
	running := make(map[string]struct{}, len(samples))
	for _, sample := range samples {
		if sample.Comm != "" {
			running[sample.Comm] = struct{}{}
		}
	}
	status := make([]map[string]interface{}, 0, len(criticalProcessNames))
	for _, process := range criticalProcessNames {
		status = append(status, map[string]interface{}{
			"name":    process,
			"running": runningContains(running, process),
		})
	}
	return status
}

// runningContains reports whether any running command name contains the target
// substring (matching pgrep -f's loose semantics for names like "redis-server"
// that ps may truncate).
func runningContains(set map[string]struct{}, target string) bool {
	for name := range set {
		if name == target || strings.Contains(name, target) || strings.Contains(target, name) {
			return true
		}
	}
	return false
}

// GetResourceLeakCandidates identifies processes that might have resource leaks
func GetResourceLeakCandidates() []map[string]interface{} {
	// Leak candidates require historical process observations. Do not invent
	// candidates when that evidence has not been collected.
	return nil
}

func topProcessSamples(limit int, less func(a, b procsampler.ProcessSample) bool) ([]procsampler.ProcessSample, error) {
	if limit <= 0 {
		return nil, nil
	}
	topProcessSamplerMu.Lock()
	defer topProcessSamplerMu.Unlock()
	samples, err := topProcessSampler.Sample(context.Background())
	if err != nil {
		if err == procsampler.ErrUnsupported {
			return []procsampler.ProcessSample{}, nil
		}
		return nil, err
	}
	return rankProcessSamples(samples, limit, less), nil
}

func rankProcessSamples(samples []procsampler.ProcessSample, limit int, less func(a, b procsampler.ProcessSample) bool) []procsampler.ProcessSample {
	if limit <= 0 {
		return nil
	}
	filtered := make([]procsampler.ProcessSample, 0, len(samples))
	for _, sample := range samples {
		if sample.MetricsStatus != "unsupported" {
			filtered = append(filtered, sample)
		}
	}
	samples = filtered
	sort.SliceStable(filtered, func(i, j int) bool {
		return less(filtered[i], filtered[j])
	})
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered
}

func memoryPercent(rssKB, totalKB int64) float64 {
	if rssKB <= 0 || totalKB <= 0 {
		return 0
	}
	return float64(rssKB) / float64(totalKB) * 100
}
