package androidadb

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestParseCPUTimesAndPercentages(t *testing.T) {
	before, ok := parseCPUTimes("cpu  33514 8777 42053 375887 8364 0 431 0 0 0\ncpu0 1 2 3 4 5 6 7 8 9 10\n")
	require.True(t, ok)
	// One second later: 50 more user ticks, 100 more idle ticks, 50 more system.
	after := before
	after.user += 50
	after.idle += 100
	after.system += 50
	var cpu strategy.CPUPerformance
	applyCPUPercentages(&cpu, before, after)
	require.NotNil(t, cpu.BusyPercent)
	require.InDelta(t, 50.0, *cpu.BusyPercent, 0.01, "150 busy of 200 total ticks is 50%%")
	require.InDelta(t, 50.0, *cpu.IdlePercent, 0.01)
	require.InDelta(t, 25.0, *cpu.UserPercent, 0.01)
	require.InDelta(t, 25.0, *cpu.SystemPercent, 0.01)
}

func TestParseCPUTimesRejectsUnrelatedLines(t *testing.T) {
	_, ok := parseCPUTimes("intr 12345\nctxt 999\n")
	require.False(t, ok)
}

func TestApplyLoadAverageExplainsRunningThreads(t *testing.T) {
	var cpu strategy.CPUPerformance
	applyLoadAverage(&cpu, "56.85 54.92 40.45 2/2208 10697\n")
	require.NotNil(t, cpu.Load1)
	require.InDelta(t, 56.85, *cpu.Load1, 0.001)
	require.Equal(t, 2, *cpu.RunningThreads)
	require.Equal(t, 2208, *cpu.TotalThreads)
}

func TestCountUninterruptible(t *testing.T) {
	data := "STAT\nD\nD<\nR\nS\n D\n\n"
	count, ok := countUninterruptible(data)
	require.True(t, ok)
	require.Equal(t, 3, count)
}

func TestParseMeminfo(t *testing.T) {
	mem, ok := parseMeminfo("MemTotal:        1831784 kB\nMemFree:          164392 kB\nMemAvailable:     732476 kB\nBuffers:            3316 kB\nCached:           546672 kB\nSwapTotal:        819196 kB\nSwapFree:         615676 kB\n")
	require.True(t, ok)
	require.EqualValues(t, 1831784, *mem.TotalKB)
	require.EqualValues(t, 732476, *mem.AvailableKB)
	require.EqualValues(t, 819196, *mem.SwapTotalKB)
	require.EqualValues(t, 615676, *mem.SwapFreeKB)
}

func TestParseDataVolumePrefersDataMount(t *testing.T) {
	df := "Filesystem       1K-blocks    Used Available Use% Mounted on\n/dev/block/dm-17   7118776 5159308   1812012  75% /data/user/0\n"
	storage, ok := parseDataVolume(df)
	require.True(t, ok)
	require.EqualValues(t, 7118776, *storage.TotalKB)
	require.EqualValues(t, 1812012, *storage.FreeKB)
	require.NotNil(t, storage.UsedPercent)
	require.InDelta(t, 72.5, *storage.UsedPercent, 0.2)
}

func TestParseThermalStatus(t *testing.T) {
	level, ok := parseThermalStatus("Thermal Status: 0\nCached temperatures:\n")
	require.True(t, ok)
	require.Equal(t, 0, level)
	require.Equal(t, "light", thermalStatusName(1))
	_, ok = parseThermalStatus("no status here")
	require.False(t, ok)
}

func TestParseTopProcessesUsesLastIteration(t *testing.T) {
	top := strings.Join([]string{
		"Tasks: 384 total,   1 running, 383 sleeping",
		"  Mem:  1831784K total",
		"400%cpu  10%user   0%nice  10%sys 380%idle",
		"   PID %CPU  RES[CMDLINE]",
		"   100 99.0 500M first_iteration_hog",
		"   297  0.0  68M zygote",
		"Tasks: 384 total,   1 running, 383 sleeping",
		"  Mem:  1831784K total",
		"400%cpu  10%user   0%nice  10%sys 380%idle",
		"   PID %CPU  RES[CMDLINE]",
		"   297  0.5  68M zygote",
		"   817  2.0 158M system_server",
		"   100 12.5 500M com.netflix.ninja",
		"  9589  1.0 142M com.google.android.webview:sandboxed_process0",
		"",
	}, "\n")
	procs := parseTopProcesses(top)
	require.Len(t, procs, 4, "only the final iteration is parsed")
	require.Equal(t, 100, procs[2].PID)
	require.Equal(t, "com.netflix.ninja", procs[2].Package)
	require.InDelta(t, 12.5, *procs[2].CPUPercent, 0.001)
	require.EqualValues(t, 500*1024, *procs[2].RSSKB)
	require.Equal(t, "com.google.android.webview", procs[3].Package, "a secondary process maps to its package")
	require.Empty(t, procs[0].Package, "a kernel/zygote process has no package")
}

func TestRankProcessesKeepsBothCPUAndMemoryConsumers(t *testing.T) {
	processes := []strategy.ProcessPerformance{
		{PID: 1, Command: "cpu-hog", CPUPercent: ptrFloat(40), RSSKB: ptrInt64(1000)},
		{PID: 2, Command: "mem-hog", CPUPercent: ptrFloat(0), RSSKB: ptrInt64(500_000)},
		{PID: 3, Command: "small", CPUPercent: ptrFloat(1), RSSKB: ptrInt64(2000)},
	}
	ranked := rankProcesses(processes, 1)
	require.Len(t, ranked, 2, "top-N CPU plus top-N memory")
	ids := []int{ranked[0].PID, ranked[1].PID}
	require.Contains(t, ids, 1)
	require.Contains(t, ids, 2, "the idle memory hog is retained")
}

func TestObservePerformanceAssemblesSnapshot(t *testing.T) {
	runner := newQueuedRunner()
	runner.push("adb -s tv shell cat /proc/stat", []byte("cpu  100 0 100 800 0 0 0 0 0 0\n"))
	runner.push("adb -s tv shell cat /proc/stat", []byte("cpu  150 0 150 900 0 0 0 0 0 0\n"))
	runner.push("adb -s tv shell top -b -n 2 -d 2 -m 500 -o PID,%CPU,RES,CMDLINE", []byte(strings.Join([]string{
		"   PID %CPU  RES[CMDLINE]",
		"   817  5.0 158M system_server",
	}, "\n")))
	runner.push("adb -s tv shell nproc", []byte("4\n"))
	runner.push("adb -s tv shell cat /proc/loadavg", []byte("56.85 54.92 40.45 2/2208 10697\n"))
	runner.push("adb -s tv shell ps -A -o STAT", []byte("STAT\nD\nD\nR\nS\n"))
	runner.push("adb -s tv shell cat /proc/meminfo", []byte("MemTotal: 1000 kB\nMemAvailable: 100 kB\nSwapTotal: 200 kB\nSwapFree: 100 kB\n"))
	runner.push("adb -s tv shell df -k /data", []byte("Filesystem 1K-blocks Used Available Use% Mounted on\n/dev/block/dm-17 1000 900 100 90% /data\n"))
	runner.push("adb -s tv shell dumpsys thermalservice", []byte("Thermal Status: 2\n"))
	runner.push("adb -s tv shell cat /proc/uptime", []byte("1240.97 3979.45\n"))
	// This vendor build omits topResumedActivity; the collector must fall back
	// to the mResumedActivity line.
	runner.push("adb -s tv shell dumpsys activity activities", []byte("    mResumedActivity: ActivityRecord{x u0 com.netflix.ninja/.MainActivity t1}\n"))

	adapter := NewWithRunner(runner, "tv")
	snap, err := adapter.ObservePerformance(context.Background(), strategy.PerformanceQuery{TopN: 5})
	require.NoError(t, err)
	require.NotNil(t, snap.CPU)
	require.Equal(t, 4, snap.CPU.Cores)
	require.NotNil(t, snap.CPU.BusyPercent)
	require.InDelta(t, 50.0, *snap.CPU.BusyPercent, 0.01, "100 busy of 200 ticks")
	require.Equal(t, 2, *snap.CPU.UninterruptibleThreads)
	require.NotNil(t, snap.Memory)
	require.EqualValues(t, 100, *snap.Memory.AvailableKB)
	require.NotNil(t, snap.Storage)
	require.NotNil(t, snap.Thermal)
	require.Equal(t, 2, *snap.Thermal.StatusLevel)
	require.Equal(t, "com.netflix.ninja", snap.ForegroundPackage)
	require.Len(t, snap.Processes, 1)
}

// queuedRunner returns one queued response per exact command, in order, so a
// command that is issued twice (two /proc/stat reads) can differ between calls.
type queuedRunner struct {
	mu     sync.Mutex
	queues map[string][][]byte
	calls  []string
}

func newQueuedRunner() *queuedRunner {
	return &queuedRunner{queues: map[string][][]byte{}}
}

func (r *queuedRunner) push(call string, out []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.queues[call] = append(r.queues[call], out)
}

func (r *queuedRunner) next(call string) ([]byte, bool) {
	queue := r.queues[call]
	if len(queue) == 0 {
		return nil, false
	}
	r.queues[call] = queue[1:]
	return queue[0], true
}

func (r *queuedRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	out, _ := r.next(call)
	return out, nil
}

func (r *queuedRunner) RunBounded(ctx context.Context, name string, _ int, args ...string) ([]byte, error) {
	return r.Run(ctx, name, args...)
}

func ptrInt64(v int64) *int64 { return &v }
