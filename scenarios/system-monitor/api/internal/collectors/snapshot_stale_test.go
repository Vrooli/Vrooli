//go:build linux

package collectors

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

type fixedHostSnapshotProvider struct {
	snapshot hostinventory.Snapshot
	err      error
}

func (p fixedHostSnapshotProvider) Snapshot(context.Context) (hostinventory.Snapshot, error) {
	return p.snapshot, p.err
}

func TestMemoryCollectorKeepsStaleSnapshotOutOfCurrentValues(t *testing.T) {
	observedAt := time.Unix(100, 0)
	snapshot := hostinventory.Snapshot{
		Memory: hostinventory.Memory{TotalBytes: 1000, AvailableBytes: 400},
		FieldProvenance: map[string]hostinventory.Provenance{
			"memory.total_bytes": {ObservedAt: observedAt, Source: "linux procfs"},
		},
	}
	collector := NewMemoryCollector()
	collector.SetSnapshotProvider(fixedHostSnapshotProvider{snapshot: snapshot, err: errors.Join(ErrStaleHostSnapshot, context.DeadlineExceeded)})
	data, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data.Values["status"] != "stale" || data.Values["usage_percent_observed_at"] != observedAt {
		t.Fatalf("memory state = %#v, want stale with original observation time", data.Values)
	}
	if _, ok := data.Values["usage_percent"]; ok {
		t.Fatalf("stale memory value surfaced as current: %#v", data.Values)
	}
	for _, key := range []string{"kernel_slab_bytes_status", "kernel_host_total_bytes_status"} {
		if data.Values[key] != "stale" {
			t.Errorf("%s = %v, want stale", key, data.Values[key])
		}
	}
}

func TestMemoryCollectorRejectsExpiredSuccessfulSnapshot(t *testing.T) {
	observedAt := time.Now().Add(-30 * time.Second)
	snapshot := hostinventory.Snapshot{
		Memory: hostinventory.Memory{TotalBytes: 1000, AvailableBytes: 400},
		FieldProvenance: map[string]hostinventory.Provenance{
			"memory.total_bytes": {ObservedAt: observedAt, Source: "linux procfs"},
		},
	}
	collector := NewMemoryCollector()
	collector.SetSnapshotProvider(fixedHostSnapshotProvider{snapshot: snapshot})
	data, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data.Values["usage_percent_status"] != "stale" || data.Values["usage_percent_observed_at"] != observedAt {
		t.Fatalf("expired memory state = %#v, want stale with original source time", data.Values)
	}
	if _, ok := data.Values["usage_percent"]; ok {
		t.Fatalf("expired memory observation surfaced as current: %#v", data.Values)
	}
}

func TestCPUCollectorMarksCachedLoadSignalsStaleWithoutHidingCurrentCPU(t *testing.T) {
	observedAt := time.Unix(100, 0)
	snapshot := hostinventory.Snapshot{
		OS:            "linux",
		Load:          hostinventory.Load{Load1: 1.5, Load5: 1.2, Load15: 1.0, RunningProcs: 2},
		ProbeStatuses: map[string]string{"load": "ok"},
		FieldProvenance: map[string]hostinventory.Provenance{
			"load": {ObservedAt: observedAt, Source: "linux procfs"},
		},
	}
	collector := NewCPUCollector()
	collector.SetSnapshotProvider(fixedHostSnapshotProvider{snapshot: snapshot, err: errors.Join(ErrStaleHostSnapshot, context.DeadlineExceeded)})
	data, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data.Values["load_average_status"] != "stale" || data.Values["load_average_observed_at"] != observedAt {
		t.Fatalf("load state = %#v, want stale with original observation time", data.Values)
	}
	if _, ok := data.Values["load_average"]; ok {
		t.Fatalf("stale load value surfaced as current: %#v", data.Values)
	}
	if data.Values["usage_percent_status"] == "stale" {
		t.Fatal("independently sampled /proc/stat CPU utilization was incorrectly marked stale")
	}
}

func TestCPUCollectorRejectsExpiredLoadSignalsAndPreservesFreshOnes(t *testing.T) {
	now := time.Now()
	oldAt := now.Add(-30 * time.Second)
	values := map[string]interface{}{
		"load_average": []float64{1, 1, 1}, "load_average_status": "measured",
		"normalized_load_1": 0.5, "normalized_load_1_status": "measured",
	}
	snapshot := hostinventory.Snapshot{FieldProvenance: map[string]hostinventory.Provenance{"load": {ObservedAt: oldAt}}}
	markHostSnapshotSignalsStale(values, snapshot, nil, 20*time.Second, now)
	if values["load_average_status"] != "stale" || values["normalized_load_1_status"] != "stale" {
		t.Fatalf("expired load states = %#v", values)
	}
	if _, ok := values["load_average"]; ok {
		t.Fatalf("expired load value surfaced as current: %#v", values)
	}
	if values["load_average_observed_at"] != oldAt {
		t.Fatalf("load observation time = %v, want %v", values["load_average_observed_at"], oldAt)
	}

	fresh := map[string]interface{}{"load_average": []float64{1, 1, 1}, "load_average_status": "measured"}
	freshAt := now.Add(-time.Second)
	markHostSnapshotSignalsStale(fresh, hostinventory.Snapshot{FieldProvenance: map[string]hostinventory.Provenance{"load": {ObservedAt: freshAt}}}, nil, 20*time.Second, now)
	if fresh["load_average_status"] != "measured" || fresh["load_average_observed_at"] != freshAt {
		t.Fatalf("fresh load observation = %#v", fresh)
	}
}
