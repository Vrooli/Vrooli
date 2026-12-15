package collectors

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestCollectorsDoNotFabricateNonLinuxMetrics(t *testing.T) {
	originalOS := collectorOS
	collectorOS = "darwin"
	t.Cleanup(func() { collectorOS = originalOS })

	collectors := []Collector{
		NewNetworkCollector(),
		NewProcessCollector(),
	}
	for _, collector := range collectors {
		data, err := collector.Collect(context.Background())
		if err != nil {
			t.Fatalf("%s returned error: %v", collector.GetName(), err)
		}
		if got := data.Values["status"]; got != "unsupported" {
			t.Errorf("%s status = %v, want unsupported", collector.GetName(), got)
		}
		if _, fabricated := data.Values["usage_percent"]; fabricated {
			t.Errorf("%s returned fabricated usage values", collector.GetName())
		}
	}
}

func TestDiskCollectorUsesNativeFilesystemBackend(t *testing.T) {
	collector := NewDiskCollector()
	data, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatalf("disk collection failed: %v", err)
	}
	usage, ok := data.Values["usage"].(map[string]interface{})
	if !ok {
		t.Fatalf("disk usage has type %T, want map", data.Values["usage"])
	}
	if usage["status"] == "failed" {
		t.Fatalf("disk usage failed: %v", usage["reason"])
	}
	if percent, ok := usage["percent"].(float64); !ok || percent < 0 || percent > 100 {
		t.Fatalf("disk percent = %#v, want measured percentage", usage["percent"])
	}
	if _, exists := data.Values["io_stats"]; exists {
		t.Fatalf("disk collector still exposes the unused placeholder I/O path: %#v", data.Values["io_stats"])
	}
}

// TestCPUCollector_Collect tests CPU metrics collection
func TestCPUCollector_Collect(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		collector := NewCPUCollector()
		ctx := context.Background()

		metrics, err := collector.Collect(ctx)
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}

		if metrics == nil {
			t.Fatal("Expected metrics, got nil")
		}

		// Validate metric data structure
		if metrics.CollectorName != "cpu" {
			t.Errorf("Expected collector name 'cpu', got %s", metrics.CollectorName)
		}

		if metrics.Type != "cpu" {
			t.Errorf("Expected type 'cpu', got %s", metrics.Type)
		}

		// Validate values
		if metrics.Values == nil {
			t.Fatal("Expected values map, got nil")
		}

		// The first CPU delta is intentionally not a numeric measurement. The
		// collector must expose the reason rather than fabricate a zero.
		if got := metrics.Values["status"]; got != "not_yet_sampled" {
			t.Fatalf("first sample status = %v, want not_yet_sampled", got)
		}
		if _, exists := metrics.Values["usage_percent"]; exists {
			t.Fatal("first CPU sample must not expose a fabricated usage_percent")
		}

		// Stable metadata is available even before the first delta.
		requiredFields := []string{"cores", "status", "reason"}
		for _, field := range requiredFields {
			if _, exists := metrics.Values[field]; !exists {
				t.Errorf("Expected field %s in values", field)
			}
		}

		time.Sleep(20 * time.Millisecond)
		metrics, err = collector.Collect(ctx)
		if err != nil {
			t.Fatalf("second CPU collection failed: %v", err)
		}
		if metrics.Values["status"] == "not_yet_sampled" {
			time.Sleep(20 * time.Millisecond)
			metrics, err = collector.Collect(ctx)
			if err != nil {
				t.Fatalf("retry CPU collection failed: %v", err)
			}
		}
		if metrics.Values["status"] != "measured" {
			t.Fatalf("second valid sample status = %v, want measured", metrics.Values["status"])
		}
		for _, field := range []string{"usage_percent", "context_switches_per_second"} {
			if _, exists := metrics.Values[field]; !exists {
				t.Errorf("measured sample missing field %s", field)
			}
		}
		loadStatus, ok := metrics.Values["load_average_status"].(string)
		if !ok || loadStatus == "" {
			t.Fatalf("load average has no explicit state: %#v", metrics.Values)
		}
		if loadStatus == "measured" {
			if _, exists := metrics.Values["load_average"]; !exists {
				t.Fatal("load average marked measured without a value")
			}
		} else if _, exists := metrics.Values["load_average"]; exists {
			t.Fatalf("unavailable load average leaked a value with status %s", loadStatus)
		}

		// Validate CPU usage range
		if usage, ok := metrics.Values["usage_percent"].(float64); ok {
			if usage < 0 || usage > 100 {
				t.Errorf("Invalid CPU usage: %f (expected 0-100)", usage)
			}
		}

		// Validate cores count
		if cores, ok := metrics.Values["cores"].(int); ok {
			if cores != runtime.NumCPU() {
				t.Errorf("Expected %d cores, got %d", runtime.NumCPU(), cores)
			}
		}
	})

	t.Run("ContextCancellation", func(t *testing.T) {
		collector := NewCPUCollector()
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // Cancel immediately

		// Collector should still work but context is cancelled
		_, err := collector.Collect(ctx)
		// Note: Current implementation doesn't check context, but it should complete
		if err != nil {
			t.Logf("Collector returned error with cancelled context: %v", err)
		}
	})

	t.Run("MultipleCollections", func(t *testing.T) {
		collector := NewCPUCollector()
		ctx := context.Background()

		// Collect multiple times to test state management
		for i := 0; i < 3; i++ {
			metrics, err := collector.Collect(ctx)
			if err != nil {
				t.Errorf("Collection %d failed: %v", i, err)
			}
			if metrics == nil {
				t.Errorf("Collection %d returned nil metrics", i)
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
}

// TestMemoryCollector_Collect tests memory metrics collection
func TestMemoryCollector_Collect(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		collector := NewMemoryCollector()
		ctx := context.Background()

		metrics, err := collector.Collect(ctx)
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}

		if metrics == nil {
			t.Fatal("Expected metrics, got nil")
		}

		if metrics.CollectorName != "memory" {
			t.Errorf("Expected collector name 'memory', got %s", metrics.CollectorName)
		}

		// Validate values
		if metrics.Values == nil {
			t.Fatal("Expected values map, got nil")
		}

		// Check for common memory fields
		expectedFields := []string{"used_percent", "total", "used", "available"}
		for _, field := range expectedFields {
			if _, exists := metrics.Values[field]; !exists {
				t.Logf("Field %s not found in values (may be platform-specific)", field)
			}
		}
	})

	t.Run("MemoryUsageRange", func(t *testing.T) {
		collector := NewMemoryCollector()
		ctx := context.Background()

		metrics, err := collector.Collect(ctx)
		if err != nil {
			t.Fatalf("Failed to collect metrics: %v", err)
		}

		// Validate memory usage is within valid range
		if usedPercent, ok := metrics.Values["used_percent"].(float64); ok {
			if usedPercent < 0 || usedPercent > 100 {
				t.Errorf("Invalid memory usage: %f (expected 0-100)", usedPercent)
			}
		}
	})
}

// TestDiskCollector_Collect tests disk metrics collection
func TestDiskCollector_Collect(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assertCollectorBasics(t, NewDiskCollector(), "disk")
	})

	t.Run("DiskStats", func(t *testing.T) {
		metrics := mustCollectMetrics(t, NewDiskCollector())
		t.Logf("Disk metrics values: %+v", metrics.Values)
	})
}

func TestDiskCollector_NoSteadyForks(t *testing.T) {
	if runtime.GOOS != "linux" {
		repocontracttest.SkipPlatform(t, "disk collector reads /proc/statfs only on linux")
	}

	c := NewDiskCollector()
	forks := countCommandForks(t, func() error {
		_, err := c.Collect(context.Background())
		return err
	})
	if forks != 0 {
		t.Errorf("disk collection forked %d times, want 0", forks)
	}
}

// TestNetworkCollector_Collect tests network metrics collection
func TestNetworkCollector_Collect(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assertCollectorBasics(t, NewNetworkCollector(), "network")
	})

	t.Run("NetworkInterfaces", func(t *testing.T) {
		metrics := mustCollectMetrics(t, NewNetworkCollector())
		t.Logf("Network metrics values: %+v", metrics.Values)
	})
}

func TestNetworkCollector_NilPlatformValuesRemainAnnotatable(t *testing.T) {
	reading := platformNetworkReading{status: "failed", reason: "native probe unavailable"}
	values := networkReadingValues(reading)

	if values["status"] != "failed" || values["reason"] != "native probe unavailable" {
		t.Fatalf("annotated values = %#v, want preserved failure state", values)
	}
}

func TestNetworkReadingValuesPersistsNativeSource(t *testing.T) {
	values := networkReadingValues(networkReading(map[string]interface{}{"tcp_connections": 0}, "linux procfs and netlink"))
	if values["source"] != "linux procfs and netlink" {
		t.Fatalf("network observation source = %#v, want persisted native source", values["source"])
	}
}

func TestNetworkCollector_NoSteadyForks(t *testing.T) {
	if runtime.GOOS != "linux" {
		repocontracttest.SkipPlatform(t, "network collector reads /proc only on linux")
	}

	c := NewNetworkCollector()
	forks := countCommandForks(t, func() error {
		_, err := c.Collect(context.Background())
		return err
	})
	if forks != 0 {
		t.Errorf("network collection forked %d times, want 0", forks)
	}
}

func countCommandForks(t *testing.T, collect func() error) int {
	t.Helper()

	var mu sync.Mutex
	forks := 0

	orig := commandOutput
	defer func() { commandOutput = orig }()
	commandOutput = func(_ context.Context, _ time.Duration, name string, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		forks++
		return []byte(""), nil
	}

	if err := collect(); err != nil {
		t.Fatalf("collect: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	return forks
}

type testCollector interface {
	Collect(context.Context) (*MetricData, error)
}

func assertCollectorBasics(t *testing.T, collector testCollector, wantName string) {
	t.Helper()

	metrics := mustCollectMetrics(t, collector)
	if metrics.CollectorName != wantName {
		t.Errorf("Expected collector name %q, got %s", wantName, metrics.CollectorName)
	}
}

func mustCollectMetrics(t *testing.T, collector testCollector) *MetricData {
	t.Helper()

	metrics, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatalf("Failed to collect metrics: %v", err)
	}
	if metrics == nil {
		t.Fatal("Expected metrics, got nil")
	}
	if metrics.Values == nil {
		t.Fatal("Expected values map, got nil")
	}
	return metrics
}

func TestParseNetDevLine(t *testing.T) {
	name, stats, ok := parseNetDevLine("  eth0: 100 2 3 4 0 0 0 0 900 8 7 6 0 0 0 0")
	if !ok {
		t.Fatal("parseNetDevLine returned !ok")
	}
	if name != "eth0" {
		t.Fatalf("name = %q, want eth0", name)
	}
	if stats.bytesRecv != 100 || stats.packetsRecv != 2 || stats.errorsIn != 3 || stats.droppedIn != 4 {
		t.Fatalf("recv stats parsed incorrectly: %+v", stats)
	}
	if stats.bytesSent != 900 || stats.packetsSent != 8 || stats.errorsOut != 7 || stats.droppedOut != 6 {
		t.Fatalf("sent stats parsed incorrectly: %+v", stats)
	}

	for name, line := range map[string]string{
		"malformed counter": "eth0: 100 2 broken 4 0 0 0 0 900 8 7 6 0 0 0 0",
		"negative counter":  "eth0: 100 2 3 4 0 0 0 0 900 8 7 -1 0 0 0 0",
		"overflow counter":  "eth0: 100 2 3 4 0 0 0 0 9223372036854775808 8 7 6 0 0 0 0",
	} {
		t.Run(name, func(t *testing.T) {
			if _, got, ok := parseNetDevLine(line); ok {
				t.Fatalf("invalid native counter row accepted as %+v", got)
			}
		})
	}
}

func TestAggregateNetDevStatsUsesEveryInterfaceAndFailsClosed(t *testing.T) {
	const header = "Inter-| Receive | Transmit\n face |bytes packets errs drop fifo frame compressed multicast|bytes packets errs drop fifo frame compressed multicast\n"
	t.Run("sums loopback and multiple physical or virtual rows", func(t *testing.T) {
		got, err := aggregateNetDevStats(context.Background(), header+
			"    lo: 10 1 2 3 0 0 0 0 20 4 5 6 0 0 0 0\n"+
			"  eth0: 100 10 20 30 0 0 0 0 200 40 50 60 0 0 0 0\n"+
			"  br0: 1000 100 200 300 0 0 0 0 2000 400 500 600 0 0 0 0\n")
		if err != nil {
			t.Fatal(err)
		}
		want := netDevStats{bytesRecv: 1110, packetsRecv: 111, errorsIn: 222, droppedIn: 333, bytesSent: 2220, packetsSent: 444, errorsOut: 555, droppedOut: 666}
		if got != want {
			t.Fatalf("aggregate = %+v, want %+v", got, want)
		}
	})

	t.Run("one invalid row invalidates the aggregate", func(t *testing.T) {
		_, err := aggregateNetDevStats(context.Background(), header+
			"eth0: 10 1 0 0 0 0 0 0 20 2 0 0 0 0 0 0\n"+
			"veth0: 10 1 -1 0 0 0 0 0 20 2 0 0 0 0 0 0\n")
		if err == nil {
			t.Fatal("invalid interface row must not be omitted from the aggregate")
		}
	})

	t.Run("sum overflow fails", func(t *testing.T) {
		_, err := aggregateNetDevStats(context.Background(), header+
			"eth0: 9223372036854775807 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0\n"+
			"eth1: 1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0\n")
		if err == nil {
			t.Fatal("overflowing interface sum must fail")
		}
	})

	t.Run("cancelled read fails", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := aggregateNetDevStats(ctx, header+"eth0: 1 0 0 0 0 0 0 0 1 0 0 0 0 0 0 0\n"); err == nil {
			t.Fatal("cancelled aggregation must fail")
		}
	})
}

func TestNetDevSnapshotRejectsIncompleteHeaders(t *testing.T) {
	for _, raw := range []string{"", "Inter-| Receive", "Inter-| Receive\n face |bytes packets"} {
		t.Run(fmt.Sprintf("input-%d", len(raw)), func(t *testing.T) {
			if _, err := aggregateNetDevStats(context.Background(), raw); err == nil {
				t.Fatal("incomplete snapshot must not produce aggregate counters")
			}
			if rows, err := netDevInterfacesFromRaw(context.Background(), raw, newCounterRateTracker(), time.Minute); err == nil || rows != nil {
				t.Fatalf("incomplete snapshot returned rows=%v err=%v", rows, err)
			}
		})
	}
}

func TestAddNativeInterfaceCounterRejectsWraparound(t *testing.T) {
	max := uint64(^uint64(0) >> 1)
	if got, err := addNativeInterfaceCounter(0, max); err != nil || uint64(got) != max {
		t.Fatalf("max valid counter sum = %d, %v", got, err)
	}
	for _, tc := range []struct {
		name    string
		current int64
		next    uint64
	}{
		{name: "native value exceeds signed range", next: max + 1},
		{name: "aggregate addition overflows", current: int64(max), next: 1},
		{name: "invalid negative current", current: -1, next: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := addNativeInterfaceCounter(tc.current, tc.next); err == nil {
				t.Fatalf("sum = %d, want overflow failure", got)
			}
		})
	}
}

// TestProcessCollector_Collect tests process metrics collection
func TestProcessCollector_Collect(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		collector := NewProcessCollector()
		ctx := context.Background()

		metrics, err := collector.Collect(ctx)
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}

		if metrics == nil {
			t.Fatal("Expected metrics, got nil")
		}

		if metrics.CollectorName != "process" {
			t.Errorf("Expected collector name 'process', got %s", metrics.CollectorName)
		}
	})

	t.Run("ProcessCount", func(t *testing.T) {
		collector := NewProcessCollector()
		ctx := context.Background()

		metrics, err := collector.Collect(ctx)
		if err != nil {
			t.Fatalf("Failed to collect metrics: %v", err)
		}

		// Process metrics should contain process count
		if metrics.Values == nil {
			t.Fatal("Expected values map, got nil")
		}

		if processCount, ok := metrics.Values["total_processes"].(int); ok {
			if processCount < 1 {
				t.Errorf("Expected at least 1 process, got %d", processCount)
			}
		}

		// The process monitor service reads the count from process_health,
		// while the collector also exposes it at the top level. Keep both
		// contracts populated from the same sample count.
		totalCount, ok := metrics.Values["total_count"].(int)
		if !ok || totalCount < 1 {
			t.Fatalf("expected positive top-level total_count, got %#v", metrics.Values["total_count"])
		}
		health, ok := metrics.Values["process_health"].(map[string]interface{})
		if !ok {
			t.Fatalf("expected process_health map, got %#v", metrics.Values["process_health"])
		}
		healthTotal, ok := health["total_count"].(int)
		if !ok || healthTotal != totalCount {
			t.Errorf("expected process_health.total_count %d to match top-level total_count, got %#v", totalCount, health["total_count"])
		}
		zombieCount, ok := health["zombie_count"].(int)
		if !ok || zombieCount < 0 {
			t.Fatalf("expected a nonnegative measured zombie count, got %#v", health["zombie_count"])
		}
		zombieDetails, ok := metrics.Values["zombie_processes"].([]map[string]interface{})
		if !ok || len(zombieDetails) > 10 || zombieCount < len(zombieDetails) {
			t.Errorf("zombie count/details contract violated: total=%d details=%#v", zombieCount, metrics.Values["zombie_processes"])
		}
	})
}

// TestGPUCollector_Collect tests GPU metrics collection
func TestGPUCollector_Collect(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		collector := NewGPUCollector()
		ctx := context.Background()

		metrics, err := collector.Collect(ctx)
		// GPU may not be available, so error is acceptable
		if err != nil {
			t.Logf("GPU collection returned error (may be unavailable): %v", err)
			return
		}

		if metrics == nil {
			t.Fatal("Expected metrics, got nil")
		}

		if metrics.CollectorName != "gpu" {
			t.Errorf("Expected collector name 'gpu', got %s", metrics.CollectorName)
		}
	})
}

func TestAdaptGPUInventory(t *testing.T) {
	temp := 63.0
	snapshot := hostinventory.Snapshot{
		GPUs: []hostinventory.GPU{{
			Index:              0,
			UUID:               "GPU-1",
			Name:               "NVIDIA RTX 4090",
			DriverVersion:      "555.42",
			VRAMBytes:          24564 * 1024 * 1024,
			VRAMUsedBytes:      2048 * 1024 * 1024,
			UtilizationPercent: 42,
			UtilizationStatus:  "measured", MemoryUtilizationStatus: "measured",
			VRAMTotalStatus: "measured", VRAMUsedStatus: "measured", TemperatureStatus: "measured",
			TemperatureC: &temp,
		}},
		GPUProcesses: []hostinventory.GPUProcess{{
			GPUUUID:     "GPU-1",
			PID:         123,
			ProcessName: "python",
			UsedBytes:   512 * 1024 * 1024,
		}},
	}

	devices, summary, driver, model := adaptGPUInventory(snapshot)
	if driver != "555.42" || model != "NVIDIA RTX 4090" {
		t.Fatalf("driver/model = %q/%q", driver, model)
	}
	if summary.DeviceCount != 1 || summary.UsedMemoryMB != 2048 || summary.TotalMemoryMB != 24564 {
		t.Fatalf("summary = %#v", summary)
	}
	if len(devices) != 1 {
		t.Fatalf("devices = %#v", devices)
	}
	want := models.GPUProcessInfo{PID: 123, ProcessName: "python", MemoryUsedMB: 512}
	if len(devices[0].Processes) != 1 || devices[0].Processes[0] != want {
		t.Fatalf("processes = %#v", devices[0].Processes)
	}
}

type fixedHostSnapshot struct{ snapshot hostinventory.Snapshot }

func (p fixedHostSnapshot) Snapshot(context.Context) (hostinventory.Snapshot, error) {
	return p.snapshot, nil
}

func TestGPUCollectorRefreshesDynamicProcessOccupancyBeforeProjection(t *testing.T) {
	at := time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC)
	collector := &GPUCollector{
		BaseCollector: NewBaseCollector("gpu", time.Second),
		snapshots: fixedHostSnapshot{snapshot: hostinventory.Snapshot{
			GPUs:         []hostinventory.GPU{{Index: 0, UUID: "GPU-test", Name: "test", VRAMBytes: 8 << 30, Source: "nvidia-smi", UtilizationStatus: "measured", MemoryUtilizationStatus: "measured", VRAMTotalStatus: "measured", VRAMUsedStatus: "measured"}},
			RuntimeTools: map[string]hostinventory.Tool{"nvidia-smi": {Present: true}},
			FieldProvenance: map[string]hostinventory.Provenance{
				"gpus": {ObservedAt: at},
			},
		}},
		refreshProcesses: func(_ context.Context, snapshot hostinventory.Snapshot) (hostinventory.Snapshot, error) {
			snapshot.GPUProcesses = []hostinventory.GPUProcess{{GPUIndex: 0, GPUUUID: "GPU-test", PID: 42, ProcessName: "sd-cli", UsedBytes: 256 << 20}}
			snapshot.ProbeStatuses = map[string]string{"nvidia_gpu_processes": "ok", "nvidia_gpu": "ok"}
			snapshot.FieldProvenance = map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: at}}
			return snapshot, nil
		},
	}
	data, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	devices, ok := data.Values["devices"].([]models.GPUDeviceMetrics)
	if !ok || len(devices) != 1 || len(devices[0].Processes) != 1 || devices[0].Processes[0].PID != 42 {
		t.Fatalf("fresh process projection = %#v, want exact GPU consumer PID 42", data.Values["devices"])
	}
	if data.Values["processes_status"] != "ok" || data.Values["processes_count"] != 1 || data.Values["processes_observed_at"] != at.Format(time.RFC3339Nano) {
		t.Fatalf("process witness = status %v at %v, want fresh complete witness", data.Values["processes_status"], data.Values["processes_observed_at"])
	}
}

// TestBaseCollector tests base collector functionality
func TestBaseCollector(t *testing.T) {
	t.Run("GetName", func(t *testing.T) {
		collector := NewBaseCollector("test", 5*time.Second)
		if collector.GetName() != "test" {
			t.Errorf("Expected name 'test', got %s", collector.GetName())
		}
	})

	t.Run("Interval", func(t *testing.T) {
		interval := 10 * time.Second
		collector := NewBaseCollector("test", interval)
		if collector.interval != interval {
			t.Errorf("Expected interval %v, got %v", interval, collector.interval)
		}
	})

	t.Run("Enabled", func(t *testing.T) {
		collector := NewBaseCollector("test", 5*time.Second)
		if !collector.IsEnabled() {
			t.Error("Expected collector to be enabled by default")
		}

		collector.SetEnabled(false)
		if collector.IsEnabled() {
			t.Error("Expected collector to be disabled after SetEnabled(false)")
		}

		collector.SetEnabled(true)
		if !collector.IsEnabled() {
			t.Error("Expected collector to be enabled after SetEnabled(true)")
		}
	})
}

// TestGetTopProcessesByCPU tests top processes retrieval
func TestGetTopProcessesByCPU(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		processes, err := GetTopProcessesByCPU(5)

		if runtime.GOOS != "linux" {
			// Should return empty slice on non-Linux
			if err != nil {
				t.Errorf("Expected no error on non-Linux, got %v", err)
			}
			if processes == nil {
				t.Error("Expected empty slice, got nil")
			}
			return
		}

		// On Linux, should return processes
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}

		if processes == nil {
			t.Fatal("Expected processes slice, got nil")
		}

		// Validate process structure
		for i, proc := range processes {
			if proc == nil {
				t.Errorf("Process %d is nil", i)
				continue
			}

			// Check required fields
			requiredFields := []string{"pid", "name", "cpu_percent", "mem_percent", "threads"}
			for _, field := range requiredFields {
				if _, exists := proc[field]; !exists {
					t.Errorf("Process %d missing field %s", i, field)
				}
			}
		}
	})

	t.Run("LimitRespected", func(t *testing.T) {
		limit := 3
		processes, err := GetTopProcessesByCPU(limit)

		if runtime.GOOS != "linux" {
			return // Skip on non-Linux
		}

		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}

		if len(processes) > limit {
			t.Errorf("Expected at most %d processes, got %d", limit, len(processes))
		}
	})
}

// Benchmark tests
func BenchmarkCPUCollector_Collect(b *testing.B) {
	collector := NewCPUCollector()
	ctx := context.Background()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := collector.Collect(ctx)
		if err != nil {
			b.Fatalf("Collect failed: %v", err)
		}
	}
}

func BenchmarkMemoryCollector_Collect(b *testing.B) {
	collector := NewMemoryCollector()
	ctx := context.Background()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := collector.Collect(ctx)
		if err != nil {
			b.Fatalf("Collect failed: %v", err)
		}
	}
}

func BenchmarkGetTopProcessesByCPU(b *testing.B) {
	if runtime.GOOS != "linux" {
		b.Skip("Benchmark only runs on Linux")
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := GetTopProcessesByCPU(10)
		if err != nil {
			b.Fatalf("GetTopProcessesByCPU failed: %v", err)
		}
	}
}

func TestNetworkBandwidthStateStartsPendingInsteadOfMeasuredZero(t *testing.T) {
	collector := NewNetworkCollector()
	values := collector.bandwidthStateValues()
	if values["bandwidth_in_status"] != "not_yet_sampled" || values["bandwidth_out_status"] != "not_yet_sampled" {
		t.Fatalf("initial bandwidth states = %#v, want pending", values)
	}
	if values["bandwidth_in_reason"] == "" || values["bandwidth_out_reason"] == "" {
		t.Fatalf("pending bandwidth lacks reason: %#v", values)
	}
	collector.bandwidthStatus, collector.bandwidthReason = "failed", "counter reset"
	values = collector.bandwidthStateValues()
	if values["bandwidth_in_status"] != "failed" || values["bandwidth_in_reason"] != "counter reset" {
		t.Fatalf("failed bandwidth state = %#v", values)
	}
}

func TestNetworkBandwidthDoesNotBridgeLongCollectionGap(t *testing.T) {
	collector := NewNetworkCollector()
	t0 := time.Unix(100, 0)
	collector.bandwidthFromCounters(1000, 2000, t0)
	collector.bandwidthFromCounters(5000, 6000, t0.Add(21*time.Second))
	if collector.bandwidthStatus != "not_yet_sampled" || collector.bandwidthReason == "" {
		t.Fatalf("bandwidth after long gap = %q (%q), want pending with a reason", collector.bandwidthStatus, collector.bandwidthReason)
	}
	collector.bandwidthFromCounters(7000, 8000, t0.Add(22*time.Second))
	if collector.bandwidthStatus != "measured" {
		t.Fatalf("bandwidth after re-baseline = %q (%q), want measured", collector.bandwidthStatus, collector.bandwidthReason)
	}
}
