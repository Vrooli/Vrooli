package collectors

import (
	"context"
	"errors"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"testing"
	"time"
)

func TestGPUIdentityNeverBecomesMeasuredTelemetry(t *testing.T) {
	for _, source := range []string{hostinventory.SourceNativeDevice, hostinventory.SourceDarwinUnifiedMemory, hostinventory.SourceSystemProfiler, hostinventory.SourceWMIC} {
		t.Run(source, func(t *testing.T) {
			snapshot := hostinventory.Snapshot{GPUs: []hostinventory.GPU{{Name: "observed or historical display", Source: source, VRAMBytes: 16 << 30}}}
			collector := &GPUCollector{BaseCollector: NewBaseCollector("gpu", time.Second), snapshots: &CachedSnapshotProvider{ttl: time.Second, now: time.Now, collect: func(context.Context) (hostinventory.Snapshot, error) { return snapshot, nil }}}
			data, err := collector.Collect(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if data.Values["status"] != "unsupported" {
				t.Fatalf("identity became telemetry: %#v", data.Values)
			}
			if _, ok := data.Values["total_usage_percent"]; ok {
				t.Fatalf("invented zero utilization: %#v", data.Values)
			}
		})
	}
}

type gpuSnapshotProviderFunc func(context.Context) (hostinventory.Snapshot, error)

func (f gpuSnapshotProviderFunc) Snapshot(ctx context.Context) (hostinventory.Snapshot, error) {
	return f(ctx)
}

func TestGPUIdentityDoesNotDiluteMeasuredTelemetry(t *testing.T) {
	snapshot := hostinventory.Snapshot{GPUs: []hostinventory.GPU{
		{Name: "native AMD", Source: hostinventory.SourceNativeDevice},
		{Name: "measured NVIDIA", Source: hostinventory.SourceNvidiaSMI, VRAMBytes: 8 << 30, VRAMTotalStatus: "measured", VRAMUsedStatus: "measured", UtilizationStatus: "measured", MemoryUtilizationStatus: "measured", UtilizationPercent: 60},
	}}
	devices, summary, _, _ := adaptGPUInventory(snapshot)
	if len(devices) != 1 || summary.DeviceCount != 1 || summary.AverageUtilizationPercent != 60 || summary.TotalMemoryMB != 8192 {
		t.Fatalf("mixed identity diluted measurement: %+v / %+v", devices, summary)
	}
}

func TestGPUInvalidVendorFieldsDoNotCreateHealthyRowsOrCapacity(t *testing.T) {
	gpus := []hostinventory.GPU{{
		Name: "NVIDIA with partial telemetry", Source: hostinventory.SourceNvidiaSMI,
		UtilizationStatus: "unsupported", MemoryUtilizationStatus: "failed",
		VRAMTotalStatus: "unsupported", VRAMUsedStatus: "measured",
	}}
	devices, summary, _, _ := adaptGPUInventory(hostinventory.Snapshot{GPUs: gpus})
	utilStatus, _ := gpuAggregateStatus(gpus, func(g hostinventory.GPU) string { return g.UtilizationStatus }, false)
	totalStatus, _ := gpuAggregateStatus(gpus, func(g hostinventory.GPU) string { return g.VRAMTotalStatus }, true)
	if len(devices) != 0 || summary.DeviceCount != 1 || summary.TotalMemoryMB != 0 || summary.UsedMemoryMB != 0 || utilStatus != "unsupported" || totalStatus != "unsupported" {
		t.Fatalf("invalid telemetry projected as healthy: devices=%+v summary=%+v utilization=%s total=%s", devices, summary, utilStatus, totalStatus)
	}
}

func TestGPUCollectorPreservesStaleStateWithoutPublishingCachedTelemetry(t *testing.T) {
	observedAt := time.Unix(100, 0)
	snapshot := hostinventory.Snapshot{
		GPUs:            []hostinventory.GPU{{Name: "cached NVIDIA", Source: hostinventory.SourceNvidiaSMI, VRAMTotalStatus: "measured", VRAMUsedStatus: "measured", UtilizationStatus: "measured", UtilizationPercent: 75}},
		FieldProvenance: map[string]hostinventory.Provenance{"gpus": {ObservedAt: observedAt}},
	}
	collector := &GPUCollector{
		BaseCollector: NewBaseCollector("gpu", time.Second),
		snapshots: gpuSnapshotProviderFunc(func(context.Context) (hostinventory.Snapshot, error) {
			return snapshot, errors.Join(ErrStaleHostSnapshot, context.DeadlineExceeded)
		}),
	}
	data, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data.Values["total_usage_percent_status"] != "stale" || data.Values["total_usage_percent_observed_at"] != observedAt {
		t.Fatalf("GPU status = %#v, want stale with original observation time", data.Values)
	}
	if data.Values["average_temperature_c_status"] != "stale" || data.Values["average_temperature_c_observed_at"] != observedAt {
		t.Fatalf("GPU temperature status = %#v, want stale with original observation time", data.Values)
	}
	if _, ok := data.Values["total_usage_percent"]; ok {
		t.Fatalf("stale GPU telemetry surfaced as current: %#v", data.Values)
	}
}

func TestGPUCollectorPreservesMeasuredZeroTemperature(t *testing.T) {
	observedAt := time.Unix(1_000, 0).UTC()
	zero := 0.0
	collector := &GPUCollector{
		BaseCollector: NewBaseCollector("gpu", time.Second),
		snapshots: fixedHostSnapshot{snapshot: hostinventory.Snapshot{
			GPUs:            []hostinventory.GPU{{Index: 0, UUID: "GPU-zero", Name: "test", Source: hostinventory.SourceNvidiaSMI, VRAMTotalStatus: "measured", VRAMUsedStatus: "measured", UtilizationStatus: "measured", MemoryUtilizationStatus: "measured", TemperatureStatus: "measured", UtilizationPercent: 0, TemperatureC: &zero}},
			FieldProvenance: map[string]hostinventory.Provenance{"gpus": {ObservedAt: observedAt}},
		}},
	}
	data, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data.Values["total_usage_percent_status"] != "measured" || data.Values["total_usage_percent"] != float64(0) {
		t.Fatalf("measured zero utilization lost: %#v", data.Values)
	}
	if data.Values["average_temperature_c_status"] != "measured" || data.Values["average_temperature_c"] != float64(0) {
		t.Fatalf("measured zero temperature lost: %#v", data.Values)
	}
	if data.Values["average_temperature_c_observed_at"] != observedAt || !data.Timestamp.Equal(observedAt) {
		t.Fatalf("GPU observation time was not source time: data=%#v timestamp=%s", data.Values, data.Timestamp)
	}
}
