package collectors

import (
	"context"
	"errors"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

// GPUCollector adapts shared host inventory GPU facts into system-monitor metrics.
type GPUCollector struct {
	BaseCollector
	snapshots        SnapshotProvider
	refreshProcesses func(context.Context, hostinventory.Snapshot) (hostinventory.Snapshot, error)
}

// NewGPUCollector constructs a GPU collector. The collector is disabled when the
// shared host inventory reports no NVIDIA probe tool.
func NewGPUCollector() *GPUCollector {
	collector := &GPUCollector{
		BaseCollector:    NewBaseCollector("gpu", 15*time.Second),
		snapshots:        defaultSnapshotProvider(),
		refreshProcesses: hostinventory.RefreshNvidiaGPUProcesses,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	snapshot, err := hostinventory.Collect(ctx)
	if err != nil || !snapshot.RuntimeTools["nvidia-smi"].Present {
		collector.SetEnabled(false)
	}

	return collector
}

// SetSnapshotProvider injects the shared host-inventory provider.
func (c *GPUCollector) SetSnapshotProvider(p SnapshotProvider) {
	if p != nil {
		c.snapshots = p
	}
}

// Collect retrieves GPU metrics. When no GPUs are present, the collector emits an
// empty metric payload with a descriptive warning so downstream consumers can
// surface the absence without relying on mock data.
func (c *GPUCollector) Collect(ctx context.Context) (*MetricData, error) {
	if !c.IsEnabled() {
		return unsupportedMetricData(c.GetName(), "gpu"), nil
	}

	snapshot, err := c.snapshots.Snapshot(ctx)
	if err != nil {
		if errors.Is(err, ErrStaleHostSnapshot) {
			observedAt := snapshot.FieldProvenance["gpus"].ObservedAt
			values := map[string]interface{}{
				"status":                       "stale",
				"reason":                       "GPU inventory refresh failed; showing its last observation time",
				"total_usage_percent_status":   "stale",
				"total_usage_percent_reason":   "cached GPU inventory could not be refreshed",
				"average_temperature_c_status": "stale",
				"average_temperature_c_reason": "cached GPU inventory could not be refreshed",
				"used_memory_mb_status":        "stale",
				"used_memory_mb_reason":        "cached GPU inventory could not be refreshed",
				"total_memory_mb_status":       "stale",
				"total_memory_mb_reason":       "cached GPU inventory could not be refreshed",
				"processes_status":             "stale",
				"processes_reason":             "cached GPU process inventory could not be refreshed",
				"processes_provenance":         "hostinventory/nvidia_gpu_processes",
			}
			if !observedAt.IsZero() {
				values["total_usage_percent_observed_at"] = observedAt
				values["average_temperature_c_observed_at"] = observedAt
				values["used_memory_mb_observed_at"] = observedAt
				values["total_memory_mb_observed_at"] = observedAt
			}
			if processObservedAt := snapshot.FieldProvenance["gpu_processes"].ObservedAt; !processObservedAt.IsZero() {
				values["processes_observed_at"] = processObservedAt.UTC().Format(time.RFC3339Nano)
			}
			return &MetricData{CollectorName: c.GetName(), Timestamp: observedAt, Type: "gpu", Values: values, Tags: map[string]string{"source": "hostinventory/nvidia_gpu"}}, nil
		}
		return nil, err
	}
	// The shared host inventory intentionally caches stable device facts. GPU
	// process occupancy changes much faster, so refresh just that bounded probe
	// before attributing VRAM to process-timeline owners or evaluating placement.
	if c.refreshProcesses != nil {
		snapshot, err = c.refreshProcesses(ctx, snapshot)
		if err != nil {
			return nil, err
		}
	}
	devices, summary, driverVersion, primaryModel := adaptGPUInventory(snapshot)
	if summary.DeviceCount == 0 {
		data := unsupportedMetricData(c.GetName(), "gpu")
		data.Values["reason"] = "native device identity does not provide GPU utilization or dedicated memory telemetry"
		return data, nil
	}
	warnings := append([]string{}, snapshot.Warnings...)
	if snapshot.ProbeStatuses["nvidia_gpu"] == "not_present" {
		warnings = append(warnings, "nvidia-smi binary not found")
	}

	utilizationStatus, utilizationReason := gpuAggregateStatus(snapshot.GPUs, func(g hostinventory.GPU) string { return g.UtilizationStatus }, false)
	usedStatus, usedReason := gpuAggregateStatus(snapshot.GPUs, func(g hostinventory.GPU) string { return g.VRAMUsedStatus }, true)
	totalStatus, totalReason := gpuAggregateStatus(snapshot.GPUs, func(g hostinventory.GPU) string { return g.VRAMTotalStatus }, true)
	temperatureStatus, temperatureReason := gpuTemperatureAggregateStatus(snapshot.GPUs)
	values := map[string]interface{}{
		"devices":                      devices,
		"summary":                      summary,
		"driver_version":               driverVersion,
		"primary_model":                primaryModel,
		"total_usage_percent":          summary.AverageUtilizationPercent,
		"device_count":                 summary.DeviceCount,
		"average_usage_percent":        summary.AverageUtilizationPercent,
		"total_memory_mb":              summary.TotalMemoryMB,
		"used_memory_mb":               summary.UsedMemoryMB,
		"average_temperature_c":        summary.AverageTemperatureC,
		"total_usage_percent_status":   utilizationStatus,
		"used_memory_mb_status":        usedStatus,
		"total_memory_mb_status":       totalStatus,
		"average_temperature_c_status": temperatureStatus,
	}
	if utilizationReason != "" {
		values["total_usage_percent_reason"] = utilizationReason
	}
	if usedReason != "" {
		values["used_memory_mb_reason"] = usedReason
	}
	if totalReason != "" {
		values["total_memory_mb_reason"] = totalReason
	}
	if temperatureReason != "" {
		values["average_temperature_c_reason"] = temperatureReason
	}
	observedAt := snapshot.FieldProvenance["gpus"].ObservedAt
	if !observedAt.IsZero() {
		values["total_usage_percent_observed_at"] = observedAt
		values["average_temperature_c_observed_at"] = observedAt
		values["used_memory_mb_observed_at"] = observedAt
		values["total_memory_mb_observed_at"] = observedAt
	}
	// Zero per-process VRAM proves absence only when this inventory probe
	// completed successfully. Carry its provenance into the persisted metric.
	values["processes_status"] = snapshot.ProbeStatuses["nvidia_gpu_processes"]
	values["processes_provenance"] = "hostinventory/nvidia_gpu_processes"
	values["processes_count"] = len(snapshot.GPUProcesses)
	if observed, ok := snapshot.FieldProvenance["gpu_processes"]; ok {
		values["processes_observed_at"] = observed.ObservedAt.UTC().Format(time.RFC3339Nano)
	}
	if len(warnings) > 0 {
		values["warnings"] = warnings
	}

	return &MetricData{
		CollectorName: c.GetName(),
		Timestamp:     observedAt,
		Type:          "gpu",
		Values:        values,
	}, nil
}

func adaptGPUInventory(snapshot hostinventory.Snapshot) ([]models.GPUDeviceMetrics, models.GPUSummary, string, string) {
	var devices []models.GPUDeviceMetrics
	var summary models.GPUSummary
	var driverVersion string
	var primaryModel string
	var tempSamples, utilizationSamples, memorySamples int

	processesByUUID := map[string][]models.GPUProcessInfo{}
	for _, process := range snapshot.GPUProcesses {
		processesByUUID[process.GPUUUID] = append(processesByUUID[process.GPUUUID], models.GPUProcessInfo{
			PID:          process.PID,
			ProcessName:  process.ProcessName,
			MemoryUsedMB: float64(process.UsedBytes) / 1024 / 1024,
		})
	}

	for _, gpu := range snapshot.GPUs {
		if gpu.Source == hostinventory.SourceNativeDevice || gpu.Source == hostinventory.SourceDarwinUnifiedMemory || gpu.Source == hostinventory.SourceSystemProfiler || gpu.Source == hostinventory.SourceWMIC {
			continue
		}
		summary.DeviceCount++
		device := models.GPUDeviceMetrics{
			Index:             gpu.Index,
			UUID:              gpu.UUID,
			Name:              gpu.Name,
			Utilization:       gpu.UtilizationPercent,
			MemoryUtilization: gpu.MemoryUtilizationPercent,
			MemoryUsedMB:      float64(gpu.DedicatedVRAMUsedBytes()) / 1024 / 1024,
			MemoryTotalMB:     float64(gpu.DedicatedVRAMBytes()) / 1024 / 1024,
			TemperatureC:      gpu.TemperatureC,
			FanSpeedPercent:   gpu.FanSpeedPercent,
			PowerDrawW:        gpu.PowerDrawW,
			PowerLimitW:       gpu.PowerLimitW,
			SMClockMHz:        gpu.SMClockMHz,
			MemoryClockMHz:    gpu.MemoryClockMHz,
			Processes:         processesByUUID[gpu.UUID],
		}
		if driverVersion == "" {
			driverVersion = gpu.DriverVersion
		}
		if primaryModel == "" {
			primaryModel = gpu.Name
		}

		if gpu.UtilizationStatus == "measured" {
			summary.TotalUtilizationPercent += device.Utilization
			utilizationSamples++
		}
		if gpu.VRAMTotalStatus == "measured" && gpu.VRAMUsedStatus == "measured" {
			summary.TotalMemoryMB += device.MemoryTotalMB
			summary.UsedMemoryMB += device.MemoryUsedMB
			memorySamples++
		}
		if gpu.TemperatureStatus == "measured" && device.TemperatureC != nil {
			summary.AverageTemperatureC += *device.TemperatureC
			tempSamples++
		}
		if gpu.UtilizationStatus == "measured" && gpu.MemoryUtilizationStatus == "measured" && gpu.VRAMTotalStatus == "measured" && gpu.VRAMUsedStatus == "measured" {
			devices = append(devices, device)
		}
	}

	if utilizationSamples > 0 {
		summary.AverageUtilizationPercent = summary.TotalUtilizationPercent / float64(utilizationSamples)
	}
	if tempSamples > 0 {
		summary.AverageTemperatureC = summary.AverageTemperatureC / float64(tempSamples)
	}
	if memorySamples != summary.DeviceCount {
		summary.TotalMemoryMB, summary.UsedMemoryMB = 0, 0
	}

	return devices, summary, driverVersion, primaryModel
}

func gpuTelemetrySource(g hostinventory.GPU) bool {
	return g.Source != hostinventory.SourceNativeDevice && g.Source != hostinventory.SourceDarwinUnifiedMemory && g.Source != hostinventory.SourceSystemProfiler && g.Source != hostinventory.SourceWMIC
}

func gpuAggregateStatus(gpus []hostinventory.GPU, state func(hostinventory.GPU) string, requireAll bool) (string, string) {
	seen, measured, failed, unsupported := 0, 0, 0, 0
	for _, gpu := range gpus {
		if !gpuTelemetrySource(gpu) {
			continue
		}
		seen++
		switch state(gpu) {
		case "measured":
			measured++
		case "failed":
			failed++
		default:
			unsupported++
		}
	}
	if seen == 0 {
		return "unsupported", "GPU telemetry is unavailable from this inventory source"
	}
	if requireAll && measured != seen {
		if failed > 0 {
			return "failed", "one or more GPU measurements were invalid"
		}
		return "unsupported", "not every GPU supports this measurement"
	}
	if measured > 0 {
		if measured != seen {
			return "measured", "average includes only devices with valid utilization telemetry"
		}
		return "measured", ""
	}
	if failed > 0 {
		return "failed", "GPU measurement was invalid"
	}
	return "unsupported", "GPU measurement is not supported by this device"
}

func gpuTemperatureAggregateStatus(gpus []hostinventory.GPU) (string, string) {
	return gpuAggregateStatus(gpus, func(g hostinventory.GPU) string { return g.TemperatureStatus }, false)
}
