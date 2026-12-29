package hostinventory

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/shell/shelltest"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestNvidiaProcessObservationReplacesPreviousRowsAndQualifiesAbsence(t *testing.T) {
	const command = "nvidia-smi pmon -s m -c 1"
	for _, test := range []struct {
		name, output, wantStatus string
		err                      error
		wantRows                 int
	}{
		{name: "new-process", output: "# gpu pid type fb ccpm command\n0 42 C 214 - python\n", wantStatus: "ok", wantRows: 1},
		{name: "complete-empty", output: "# gpu pid type fb ccpm command\n", wantStatus: "ok"},
		{name: "empty-nonzero-tool-convention", output: "No running processes found", err: errors.New("exit status 1"), wantStatus: "ok"},
		{name: "failure", err: errors.New("permission denied"), wantStatus: "failed"},
		{name: "partial", output: "# gpu pid type fb ccpm command\n42 C 214 - python\n0 bad C 1 - broken\n", wantStatus: "incomplete"},
	} {
		t.Run(test.name, func(t *testing.T) {
			now := time.Date(2026, 10, 16, 20, 0, 0, 0, time.UTC)
			commands := &shelltest.Fake{Outputs: map[string][]byte{command: []byte(test.output)}, Errors: map[string]error{command: test.err}}
			collector := Collector{Commands: commands, GOOS: "linux"}
			snapshot := Snapshot{GPUs: []GPU{{Index: 0, UUID: "GPU-test"}}, GPUProcesses: []GPUProcess{{PID: 10, UsedBytes: 100}}, ProbeStatuses: map[string]string{"nvidia_gpu_processes": "ok"}, FieldProvenance: map[string]Provenance{}}
			collector.collectNvidiaGPUProcesses(context.Background(), &snapshot, now)
			if len(snapshot.GPUProcesses) != test.wantRows || snapshot.ProbeStatuses["nvidia_gpu_processes"] != test.wantStatus {
				t.Fatalf("stale rows or unqualified absence: %+v", snapshot)
			}
			if test.wantRows > 0 && snapshot.GPUProcesses[0].PID != 42 {
				t.Fatalf("old process retained: %+v", snapshot.GPUProcesses)
			}
			if test.wantStatus == "ok" && snapshot.FieldProvenance["gpu_processes"].ObservedAt != now {
				t.Fatalf("missing current successful observation witness: %+v", snapshot.FieldProvenance)
			}
			if !reflect.DeepEqual(commands.Calls(), []string{command}) {
				t.Fatalf("dynamic observation recollected unrelated facts: %v", commands.Calls())
			}
		})
	}
}

func TestNvidiaProcessObservationUsesProbeCompletionTime(t *testing.T) {
	const command = "nvidia-smi pmon -s m -c 1"
	started := time.Date(2026, 10, 16, 20, 0, 0, 0, time.UTC)
	completed := started.Add(2 * time.Second)
	commands := &shelltest.Fake{Outputs: map[string][]byte{command: []byte("# gpu pid type fb ccpm command\n0 42 C 214 - python\n")}}
	collector := Collector{Commands: commands, Clock: testenv.NewClock(completed), GOOS: "linux"}
	snapshot := Snapshot{GPUs: []GPU{{Index: 0, UUID: "GPU-test"}}, ProbeStatuses: map[string]string{}, FieldProvenance: map[string]Provenance{}}
	collector.collectNvidiaGPUProcesses(context.Background(), &snapshot, started)
	if got := snapshot.FieldProvenance["gpu_processes"].ObservedAt; !got.Equal(completed) {
		t.Fatalf("GPU process observation time = %s, want probe completion %s", got, completed)
	}
}

func TestRefreshNvidiaGPUProcessesReusesStableFactsWithoutMutatingCachedSnapshot(t *testing.T) {
	const query = "nvidia-smi pmon -s m -c 1"
	now := time.Date(2026, 10, 16, 20, 0, 0, 0, time.UTC)
	cached := Snapshot{GPUs: []GPU{{Index: 3, UUID: "GPU-current", Name: "stable identity"}}, RuntimeTools: map[string]Tool{ToolNvidiaSMI: {Present: true}}, GPUProcesses: []GPUProcess{{PID: 10, UsedBytes: 100}}, ProbeStatuses: map[string]string{"nvidia_gpu": "ok", "nvidia_gpu_processes": "ok"}, FieldProvenance: map[string]Provenance{"gpu_processes": {ObservedAt: now.Add(-time.Minute)}}, Warnings: []string{"retained static warning"}}
	before, _ := json.Marshal(cached)
	commands := &shelltest.Fake{Outputs: map[string][]byte{query: []byte("# gpu pid type fb ccpm command\n3 42 C 214 - python\n")}}
	got, err := (Collector{Commands: commands, Clock: testenv.NewClock(now), GOOS: "linux"}).RefreshNvidiaGPUProcesses(context.Background(), cached)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(cached)
	if string(before) != string(after) {
		t.Fatalf("refresh mutated reusable cached facts: %s", after)
	}
	if len(got.GPUProcesses) != 1 || got.GPUProcesses[0].PID != 42 || got.GPUProcesses[0].GPUIndex != 3 {
		t.Fatalf("current process was not joined to stable identity: %+v", got.GPUProcesses)
	}
	if !reflect.DeepEqual(got.GPUs, cached.GPUs) || got.ProbeStatuses["nvidia_gpu"] != "ok" || got.FieldProvenance["gpu_processes"].ObservedAt != now {
		t.Fatalf("static facts changed or observation is stale: %+v", got)
	}
	if !reflect.DeepEqual(commands.Calls(), []string{query, memoryUsedQuery}) {
		t.Fatalf("unrelated inventory work: %v", commands.Calls())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Collector{Commands: commands}).RefreshNvidiaGPUProcesses(ctx, cached); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
	if len(commands.Calls()) != 2 {
		t.Fatal("canceled refresh still invoked the tool")
	}
}

const memoryUsedQuery = "nvidia-smi --query-gpu=index,uuid,memory.used,memory.free --format=csv,noheader,nounits"

// The cached host facts can be minutes old. Admission must see the memory a
// model has just taken or just released, so the refresh re-reads memory in use
// for each GPU and leaves the cached facts untouched.
func TestRefreshReplacesCachedGPUMemoryUsedWithACurrentReading(t *testing.T) {
	const processes = "nvidia-smi pmon -s m -c 1"
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	gpu := func(index int, usedMiB uint64) GPU {
		return GPU{Index: index, UUID: []string{"GPU-0", "GPU-1"}[index], Source: SourceNvidiaSMI, VRAMBytes: 16 << 30, VRAMUsedBytes: usedMiB << 20, VRAMTotalStatus: "measured", VRAMUsedStatus: "measured"}
	}
	cached := Snapshot{GPUs: []GPU{gpu(0, 8420), gpu(1, 100)}, RuntimeTools: map[string]Tool{ToolNvidiaSMI: {Present: true}}, ProbeStatuses: map[string]string{}, FieldProvenance: map[string]Provenance{}}
	empty := []byte("# gpu pid type fb ccpm command\n")

	t.Run("current reading wins", func(t *testing.T) {
		commands := &shelltest.Fake{Outputs: map[string][]byte{processes: empty, memoryUsedQuery: []byte("0, GPU-0, 512, 15424\n1, GPU-1, 100, 16284\n")}}
		got, err := (Collector{Commands: commands, Clock: testenv.NewClock(now), GOOS: "linux"}).RefreshNvidiaGPUProcesses(context.Background(), cached)
		if err != nil {
			t.Fatal(err)
		}
		if got.GPUs[0].VRAMReservedBytes != 448<<20 || got.GPUs[0].DedicatedVRAMUsedBytes() != 512<<20 || got.GPUs[1].DedicatedVRAMUsedBytes() != 100<<20 {
			t.Fatalf("refreshed memory in use = %d, %d; want 512 MiB and 100 MiB", got.GPUs[0].VRAMUsedBytes, got.GPUs[1].VRAMUsedBytes)
		}
		if cached.GPUs[0].VRAMUsedBytes != 8420<<20 {
			t.Fatal("refresh mutated the cached facts")
		}
		if !got.FieldProvenance["gpu_memory_used"].ObservedAt.Equal(now) {
			t.Fatalf("no witness for the current reading: %+v", got.FieldProvenance)
		}
	})
	t.Run("a failed reading keeps the cached value and says so", func(t *testing.T) {
		commands := &shelltest.Fake{Outputs: map[string][]byte{processes: empty}, Errors: map[string]error{memoryUsedQuery: errors.New("driver busy")}}
		got, err := (Collector{Commands: commands, Clock: testenv.NewClock(now), GOOS: "linux"}).RefreshNvidiaGPUProcesses(context.Background(), cached)
		if err != nil {
			t.Fatal(err)
		}
		if got.GPUs[0].VRAMUsedBytes != 8420<<20 || len(got.Warnings) == 0 {
			t.Fatalf("failed refresh: used %d warnings %v; want the cached value and a warning", got.GPUs[0].VRAMUsedBytes, got.Warnings)
		}
		if _, used := got.GPUs[0].MeasuredVRAM(); used != nil {
			t.Fatal("cached occupancy admitted as current after driver failure")
		}
		if _, witnessed := got.FieldProvenance["gpu_memory_used"]; witnessed {
			t.Fatal("a failed reading must not be witnessed as current")
		}
	})
	for _, reading := range []string{"0, GPU-0, 512, 15424\nbroken\n", "0, GPU-0, 512, 15424\n1, GPU-1, 412, 23\n1, GPU-1, 3, 23\n", "0, GPU-0, 512, 15424\n1, GPU-1, 17592186044416, 1\n", "0, GPU-0, 512, 15424\n1, GPU-replacement, 3, 16381\n"} {
		t.Run("a missing, duplicate or overflowing counter has no authority", func(t *testing.T) {
			commands := &shelltest.Fake{Outputs: map[string][]byte{processes: empty, memoryUsedQuery: []byte(reading)}}
			got, err := (Collector{Commands: commands, Clock: testenv.NewClock(now), GOOS: "linux"}).RefreshNvidiaGPUProcesses(context.Background(), cached)
			if err != nil {
				t.Fatal(err)
			}
			if got.GPUs[0].VRAMUsedBytes != 512<<20 || got.GPUs[1].VRAMUsedBytes != 100<<20 || len(got.Warnings) == 0 {
				t.Fatalf("partial refresh = %+v warnings %v", got.GPUs, got.Warnings)
			}
			if _, used := got.GPUs[1].MeasuredVRAM(); used != nil {
				t.Fatal("partial reading gave stale occupancy admission authority")
			}
		})
	}
}

func TestLiveTelemetryRefreshesCountersAndOccupancyInTwoCommands(t *testing.T) {
	const counters = "nvidia-smi --query-gpu=index,name,uuid,driver_version,utilization.gpu,utilization.memory,memory.total,memory.used,temperature.gpu,fan.speed,power.draw,power.limit,clocks.sm,clocks.mem --format=csv,noheader,nounits"
	const processes = "nvidia-smi pmon -s m -c 1"
	cmd := &shelltest.Fake{Outputs: map[string][]byte{
		counters:  []byte("0, RTX, GPU-1, 555, 30, 15, 24564, 1024, 60, N/A, 170, 450, 2100, 10000\n"),
		processes: []byte("# gpu pid type fb ccpm command\n0 42 C 214 - python\n"),
	}}
	c := Collector{Commands: cmd, GOOS: "linux"}
	s, err := c.CollectNvidiaTelemetry(context.Background())
	if err != nil || len(s.GPUs) != 1 || s.GPUs[0].UtilizationPercent != 30 || len(s.GPUProcesses) != 1 || s.GPUProcesses[0].GPUUUID != "GPU-1" || s.FieldProvenance["gpus"].ObservedAt.IsZero() {
		t.Fatalf("missing live counters or attribution: %+v %v", s, err)
	}
	if !reflect.DeepEqual(cmd.Calls(), []string{counters, processes}) {
		t.Fatalf("unexpected probes %v", cmd.Calls())
	}
	cmd.Errors = map[string]error{counters: errors.New("device unavailable")}
	if s, err = c.CollectNvidiaTelemetry(context.Background()); err == nil || len(s.GPUs) > 0 {
		t.Fatal("failed read reused prior counters")
	}
}
