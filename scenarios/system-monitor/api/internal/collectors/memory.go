package collectors

import (
	"context"
	"errors"
	"math"
	"runtime"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/procsampler"
)

// MemoryCollector collects memory metrics
type MemoryCollector struct {
	BaseCollector
	snapshots SnapshotProvider
}

// NewMemoryCollector creates a new memory collector
func NewMemoryCollector() *MemoryCollector {
	return &MemoryCollector{
		BaseCollector: NewBaseCollector("memory", 10*time.Second),
		snapshots:     defaultSnapshotProvider(),
	}
}

// SetSnapshotProvider injects the shared host-inventory provider.
func (c *MemoryCollector) SetSnapshotProvider(p SnapshotProvider) {
	if p != nil {
		c.snapshots = p
	}
}

// Collect gathers memory metrics
func (c *MemoryCollector) Collect(ctx context.Context) (*MetricData, error) {
	if collectorOS != runtime.GOOS {
		return unsupportedMetricData(c.GetName(), "memory"), nil
	}
	snapshot, snapshotErr := c.snapshots.Snapshot(ctx)
	reading := collectPlatformMemory(ctx, c, snapshot)
	collectedAt := time.Now()
	observedAt := collectedAt
	if runtime.GOOS == "linux" {
		observedAt = snapshot.FieldProvenance["memory.total_bytes"].ObservedAt
		if reading.status == "measured" && observedAt.IsZero() {
			reading.status = "failed"
			reading.reason = "Linux memory observation is missing its source timestamp"
		} else if reading.status == "measured" && observedAt.After(collectedAt) {
			reading.status = "failed"
			reading.reason = "Linux memory source timestamp is in the future"
		} else if reading.status == "measured" && collectedAt.Sub(observedAt) > c.GetInterval()*2 {
			reading.status = "stale"
			reading.reason = "Linux memory observation exceeded two collection intervals"
		}
	}
	topProcesses, _ := GetTopProcessesByMemory(5)
	values := map[string]interface{}{"top_processes": topProcesses}
	for key, value := range kernelMemoryValues(snapshot, snapshotErr, runtime.GOOS) {
		values[key] = value
	}
	if errors.Is(snapshotErr, ErrStaleHostSnapshot) {
		reading.status = "stale"
		reading.reason = "host memory snapshot refresh failed; showing its last observation time"
		observedAt = snapshot.FieldProvenance["memory.total_bytes"].ObservedAt
	}
	values["usage_percent_status"] = reading.status
	values["usage_percent_provenance"] = reading.provenance
	if reading.reason != "" {
		values["usage_percent_reason"] = reading.reason
	}
	if !observedAt.IsZero() && (reading.status == "measured" || reading.status == "stale") {
		values["usage_percent_observed_at"] = observedAt
	}
	if reading.status == "measured" {
		values["usage_percent"] = reading.usage
		for key, value := range reading.details {
			values[key] = value
		}
		values["swap"] = reading.swap
	}
	if reading.status != "" {
		values["status"] = reading.status
	}
	if reading.reason != "" {
		values["reason"] = reading.reason
	}
	swapStatus, swapReason := reading.status, reading.reason
	swapProvenance, swapObservedAt := reading.provenance, observedAt
	var swapPercent float64
	if reading.status == "measured" {
		swapTotal, totalOK := numericValue(reading.swap["total"])
		swapPercent, _ = numericValue(reading.swap["percent"])
		if swapStatusRaw, _ := reading.swap["status"].(string); swapStatusRaw == "failed" {
			swapStatus = "failed"
			swapReason, _ = reading.swap["reason"].(string)
			swapObservedAt = time.Time{}
		} else if reading.swap == nil || !totalOK || swapTotal <= 0 || math.IsNaN(swapPercent) || math.IsInf(swapPercent, 0) || swapPercent < 0 || swapPercent > 100 {
			swapStatus, swapReason, swapObservedAt = "unsupported", "native swap capacity is not configured or not comparable on this platform", time.Time{}
		} else {
			swapReason = ""
		}
	} else if reading.status == "stale" {
		swapTotal, totalOK := numericValue(reading.swap["total"])
		if swapStatusRaw, _ := reading.swap["status"].(string); swapStatusRaw == "failed" {
			swapStatus = "failed"
			swapReason, _ = reading.swap["reason"].(string)
			swapObservedAt = time.Time{}
		} else if reading.swap == nil || !totalOK || swapTotal <= 0 {
			swapStatus, swapReason, swapObservedAt = "unsupported", "native swap capacity is not configured or not comparable on this platform", time.Time{}
		} else {
			swapReason = "native swap observation exceeded its freshness budget"
		}
	} else if reading.status == "" {
		swapStatus, swapReason, swapObservedAt = "unsupported", "native swap-capacity backend is unavailable", time.Time{}
	}
	values["swap_used_percent_status"] = swapStatus
	values["swap_used_percent_provenance"] = swapProvenance
	if swapReason != "" {
		values["swap_used_percent_reason"] = swapReason
	}
	if swapStatus == "measured" {
		values["swap_used_percent"] = swapPercent
		values["swap_used_percent_observed_at"] = swapObservedAt
	} else if swapStatus == "stale" && !swapObservedAt.IsZero() {
		values["swap_used_percent_observed_at"] = swapObservedAt
	}

	return &MetricData{
		CollectorName: c.GetName(),
		Timestamp:     collectedAt,
		Type:          "memory",
		Values:        values,
		Tags: map[string]string{
			"os":     collectorOS,
			"source": reading.provenance,
		},
	}, nil
}

func numericValue(value interface{}) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case int32:
		return float64(number), true
	default:
		return 0, false
	}
}

// getMemoryUsage returns memory usage percentage
func (c *MemoryCollector) getMemoryUsage(snapshot hostinventory.Snapshot) float64 {
	total := snapshot.Memory.TotalBytes
	available := snapshot.Memory.AvailableBytes
	if total <= 0 {
		return 0.0
	}
	usage := (float64(total-available) / float64(total)) * 100.0
	if usage < 0 {
		return 0.0
	}
	return usage
}

// getMemoryDetails returns detailed memory information
func (c *MemoryCollector) getMemoryDetails(snapshot hostinventory.Snapshot) map[string]int64 {
	details := map[string]int64{
		"total":     0,
		"used":      0,
		"available": 0,
		"cached":    0,
		"buffers":   0,
	}

	details["total"] = bytesToInt64(snapshot.Memory.TotalBytes)
	details["available"] = bytesToInt64(snapshot.Memory.AvailableBytes)
	details["buffers"] = bytesToInt64(snapshot.Memory.BuffersBytes)
	details["cached"] = bytesToInt64(snapshot.Memory.CachedBytes)
	if details["total"] > 0 {
		details["used"] = details["total"] - details["available"]
	}

	return details
}

// getSwapUsage returns swap usage information
func (c *MemoryCollector) getSwapUsage(snapshot hostinventory.Snapshot) map[string]interface{} {
	swapInfo := map[string]interface{}{
		"used":    int64(0),
		"total":   int64(0),
		"percent": float64(0),
	}

	total := bytesToInt64(snapshot.Swap.TotalBytes)
	free := bytesToInt64(snapshot.Swap.FreeBytes)
	if snapshot.Swap.FreeBytes > snapshot.Swap.TotalBytes {
		swapInfo["status"] = "failed"
		swapInfo["reason"] = "native swap free bytes exceeded total capacity"
		swapInfo["total"] = total
		return swapInfo
	}
	used := total - free

	swapInfo["total"] = total
	swapInfo["used"] = used
	if total > 0 {
		swapInfo["percent"] = float64(used) / float64(total) * 100
	}

	return swapInfo
}

// GetTopProcessesByMemory returns top processes by memory usage
func GetTopProcessesByMemory(limit int) ([]map[string]interface{}, error) {
	samples, err := topProcessSamples(limit, func(a, b procsampler.ProcessSample) bool {
		if a.RSSKB != b.RSSKB {
			return a.RSSKB > b.RSSKB
		}
		return a.CPUPct > b.CPUPct
	})
	if err != nil {
		return nil, err
	}

	totalKB := totalMemoryKB()
	processes := make([]map[string]interface{}, 0, len(samples))
	for _, sample := range samples {
		processes = append(processes, map[string]interface{}{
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

	return processes, nil
}

// GetTopProcessesByPaging ranks processes by observed paging cost rather than
// by resident size, exposing swapped-out and faulting processes hidden by RSS.
func GetTopProcessesByPaging(limit int) ([]map[string]interface{}, error) {
	samples, err := topProcessSamples(limit, func(a, b procsampler.ProcessSample) bool {
		if a.MajorFaultsPerSecond != b.MajorFaultsPerSecond {
			return a.MajorFaultsPerSecond > b.MajorFaultsPerSecond
		}
		return a.SwapKB > b.SwapKB
	})
	if err != nil {
		return nil, err
	}
	result := make([]map[string]interface{}, 0, len(samples))
	for _, sample := range samples {
		result = append(result, map[string]interface{}{
			"pid": sample.PID, "name": sample.Comm,
			"swap_kb":                 sample.SwapKB,
			"major_faults_per_second": sample.MajorFaultsPerSecond,
			"metrics_status":          sample.MetricsStatus,
			"metrics_reason":          sample.MetricsReason,
		})
	}
	return result, nil
}

func bytesToInt64(value uint64) int64 {
	if value > uint64(^uint64(0)>>1) {
		return int64(^uint64(0) >> 1)
	}
	return int64(value)
}
