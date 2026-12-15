package collectors

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/procsampler"
)

// CPUCollector collects CPU metrics
type CPUCollector struct {
	BaseCollector
	mu            sync.Mutex
	snapshots     SnapshotProvider
	deviceGraphs  DeviceGraphProvider
	rates         *counterRateTracker
	platformState platformCPUState
}

// NewCPUCollector creates a new CPU collector
func NewCPUCollector() *CPUCollector {
	return &CPUCollector{
		BaseCollector: NewBaseCollector("cpu", 10*time.Second),
		snapshots:     defaultSnapshotProvider(),
		rates:         newCounterRateTracker(),
	}
}

// SetSnapshotProvider injects the shared host-inventory provider so a cycle
// probes the host once across the cpu/memory/gpu collectors.
func (c *CPUCollector) SetSnapshotProvider(p SnapshotProvider) {
	if p != nil {
		c.snapshots = p
	}
}

// SetDeviceGraphProvider shares the cached thermal/device observation with the
// CPU lane; CPU collection must not trigger a second sensor enumeration.
func (c *CPUCollector) SetDeviceGraphProvider(p DeviceGraphProvider) {
	if p != nil {
		c.deviceGraphs = p
	}
}

// Collect gathers CPU metrics
func (c *CPUCollector) Collect(ctx context.Context) (*MetricData, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	snapshot, snapshotErr := c.snapshots.Snapshot(ctx)
	reading := collectPlatformCPU(ctx, c, snapshot)
	if reading.values == nil {
		reading.values = map[string]interface{}{}
	}
	if c.deviceGraphs != nil {
		thermal := c.deviceGraphs.DeviceGraph(ctx).SummarizeThermal()
		if reading.values == nil {
			reading.values = map[string]interface{}{}
		}
		thermalStatus, thermalReason := thermal.Status, thermal.Reason
		thermalObservedAt := thermal.ObservedAt
		if thermalStatus == "measured" {
			switch {
			case thermalObservedAt.IsZero():
				thermalStatus, thermalReason = "failed", "thermal observation is missing its source timestamp"
			case thermalObservedAt.After(time.Now()):
				thermalStatus, thermalReason = "failed", "thermal observation timestamp is in the future"
			case time.Since(thermalObservedAt) > 2*c.GetInterval():
				thermalStatus, thermalReason = "stale", "cached thermal observation exceeded two CPU collection intervals"
			}
		}
		reading.values["thermal_temperature_celsius_status"] = thermalStatus
		reading.values["thermal_temperature_celsius_reason"] = thermalReason
		reading.values["thermal_temperature_celsius_provenance"] = thermal.Provenance
		reading.values["thermal_temperature_celsius_observed_at"] = thermalObservedAt
		reading.values["thermal_trip_point_celsius_provenance"] = thermal.Provenance
		reading.values["thermal_trip_point_celsius_observed_at"] = thermalObservedAt
		if thermalStatus == "measured" {
			reading.values["thermal_temperature_celsius"] = thermal.TemperatureC
			if thermal.TripPointC > thermal.TemperatureC {
				reading.values["thermal_trip_point_celsius_status"] = "measured"
				reading.values["thermal_trip_point_celsius"] = thermal.TripPointC
			} else {
				reading.values["thermal_trip_point_celsius_status"] = "unsupported"
				reading.values["thermal_trip_point_celsius_reason"] = "thermal sensors expose no trip point"
			}
		} else {
			reading.values["thermal_trip_point_celsius_status"] = thermalStatus
			reading.values["thermal_trip_point_celsius_reason"] = thermalReason
		}
		reading.values["thermal_throttle_evidence_status"] = "unsupported"
		reading.values["thermal_throttle_evidence_reason"] = "thermal temperature is not a CPU throttle counter"
		reading.values["thermal_throttle_evidence_provenance"] = "no native CPU thermal throttle counter backend"
	} else {
		reading.values["thermal_temperature_celsius_status"] = "unsupported"
		reading.values["thermal_temperature_celsius_reason"] = "shared device graph provider is unavailable"
		reading.values["thermal_temperature_celsius_provenance"] = "system-monitor/device-graph"
		reading.values["thermal_trip_point_celsius_status"] = "unsupported"
		reading.values["thermal_trip_point_celsius_reason"] = "shared device graph provider is unavailable"
		reading.values["thermal_trip_point_celsius_provenance"] = "system-monitor/device-graph"
		reading.values["thermal_throttle_evidence_status"] = "unsupported"
		reading.values["thermal_throttle_evidence_reason"] = "no native CPU thermal throttle counter backend"
		reading.values["thermal_throttle_evidence_provenance"] = "no native CPU thermal throttle counter backend"
	}
	markHostSnapshotSignalsStale(reading.values, snapshot, snapshotErr, c.GetInterval()*2, time.Now())
	cores := snapshot.CPU.Cores
	goarch := snapshot.Arch
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	goos := snapshot.OS
	if goos == "" {
		goos = "unknown"
	}

	data := &MetricData{
		CollectorName: c.GetName(),
		Timestamp:     time.Now(),
		Type:          "cpu",
		Values: map[string]interface{}{
			"cores": cores,
		},
		Tags: map[string]string{
			"arch":   goarch,
			"os":     goos,
			"source": reading.provenance,
		},
	}
	if reading.status != "" {
		data.Values["status"] = reading.status
	}
	if reading.reason != "" {
		data.Values["reason"] = reading.reason
	}
	if reading.status == "measured" {
		data.Values["usage_percent"] = reading.usage
	}
	for key, value := range reading.values {
		data.Values[key] = value
	}
	ensureCPUObservationStates(data.Values, reading)
	return data, nil
}

func markHostSnapshotSignalsStale(values map[string]interface{}, snapshot hostinventory.Snapshot, snapshotErr error, maxAge time.Duration, now time.Time) {
	if values == nil {
		return
	}
	observedAt := snapshot.FieldProvenance["load"].ObservedAt
	for _, key := range []string{"load_average", "normalized_load_1", "normalized_load_5", "run_queue_depth", "total_processes"} {
		status, hasStatus := values[key+"_status"].(string)
		_, hasValue := values[key]
		if !hasValue && (!hasStatus || status != "measured") {
			continue
		}
		if hasStatus && status != "measured" {
			delete(values, key)
			continue
		}
		resultStatus, reason := "measured", ""
		switch {
		case errors.Is(snapshotErr, ErrStaleHostSnapshot):
			resultStatus, reason = "stale", "host load snapshot refresh failed; showing its last observation time"
		case observedAt.IsZero():
			resultStatus, reason = "failed", "host load observation is missing its source timestamp"
		case observedAt.After(now):
			resultStatus, reason = "failed", "host load observation timestamp is in the future"
		case maxAge > 0 && now.Sub(observedAt) > maxAge:
			resultStatus, reason = "stale", "host load observation exceeded two collection intervals"
		}
		if resultStatus != "measured" {
			delete(values, key)
			values[key+"_status"] = resultStatus
			values[key+"_reason"] = reason
		}
		if !observedAt.IsZero() {
			values[key+"_observed_at"] = observedAt
		}
	}
}

func ensureCPUObservationStates(values map[string]interface{}, reading platformCPUReading) {
	for _, signal := range cpuSignalCatalog {
		statusKey := signal.Key + "_status"
		if _, exists := values[statusKey]; exists {
			continue
		}
		if _, exists := values[signal.Key]; exists {
			values[statusKey] = "measured"
			values[signal.Key+"_provenance"] = reading.provenance
			continue
		}
		if signal.Key == "usage_percent" {
			values[statusKey] = reading.status
			values[signal.Key+"_provenance"] = reading.provenance
			if reading.reason != "" {
				values[signal.Key+"_reason"] = reading.reason
			}
			continue
		}
		values[statusKey] = "unsupported"
		values[signal.Key+"_reason"] = "CPU signal backend is not enabled in this collector build"
		values[signal.Key+"_provenance"] = reading.provenance
	}
}

// getTopProcessesByCPU returns top processes by CPU usage
func GetTopProcessesByCPU(limit int) ([]map[string]interface{}, error) {
	samples, err := topProcessSamples(limit, func(a, b procsampler.ProcessSample) bool {
		if a.CPUPct != b.CPUPct {
			return a.CPUPct > b.CPUPct
		}
		return a.RSSKB > b.RSSKB
	})
	if err != nil {
		return nil, err
	}
	return cpuProcessDetails(samples), nil
}

func cpuProcessDetails(samples []procsampler.ProcessSample) []map[string]interface{} {
	totalKB := totalMemoryKB()
	processes := make([]map[string]interface{}, 0, len(samples))
	for _, sample := range samples {
		processes = append(processes, map[string]interface{}{
			"pid":                sample.PID,
			"name":               sample.Comm,
			"cpu_percent":        sample.CPUPct,
			"mem_percent":        memoryPercent(sample.RSSKB, totalKB),
			"threads":            sample.Threads,
			"cpu_seconds":        sample.CPUSeconds,
			"cpu_seconds_status": sample.CPUSecondsStatus,
			"cpu_seconds_reason": sample.CPUSecondsReason,
		})
	}

	return processes
}

// GetTopProcessesByCPUSeconds ranks the same sampled process set by cumulative
// CPU time in the last sampling interval. It is intentionally separate from
// instantaneous CPU ranking so a steady low-percentage burner remains visible.
func GetTopProcessesByCPUSeconds(limit int) ([]map[string]interface{}, error) {
	samples, err := topProcessSamples(limit, func(a, b procsampler.ProcessSample) bool {
		if a.CPUSeconds != b.CPUSeconds {
			return a.CPUSeconds > b.CPUSeconds
		}
		return a.CPUPct > b.CPUPct
	})
	if err != nil {
		return nil, err
	}
	processes := make([]map[string]interface{}, 0, len(samples))
	for _, sample := range samples {
		processes = append(processes, map[string]interface{}{
			"pid": sample.PID, "name": sample.Comm, "cpu_percent": sample.CPUPct,
			"cpu_seconds": sample.CPUSeconds, "cpu_seconds_status": sample.CPUSecondsStatus,
			"cpu_seconds_reason": sample.CPUSecondsReason, "threads": sample.Threads,
		})
	}
	return processes, nil
}
