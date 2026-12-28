package readings

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type fakeSource struct {
	mu       sync.Mutex
	busy     float64
	total    float64
	readable bool
}

func (f *fakeSource) CPUTimes() (float64, float64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.busy, f.total = f.busy+1, f.total+4
	return f.busy, f.total, f.readable
}
func (f *fakeSource) Cores() (float64, bool) { return 8, f.readable }
func (f *fakeSource) Memory() (Usage, bool) {
	used := int64(3)
	return Usage{Used: &used, Total: 16}, f.readable
}
func (f *fakeSource) Disk() (Usage, bool)             { return Usage{Total: 100}, f.readable }
func (f *fakeSource) GPU(context.Context) (GPU, bool) { return GPU{}, false }

func TestTakeReportsUseOverTheInterval(t *testing.T) {
	r := NewWithSource(&fakeSource{readable: true})
	r.baseline()
	r.take(context.Background())
	got := r.Latest()
	require.InDelta(t, 25, got.GetCpuPercent(), 0.01)
	require.EqualValues(t, 3, got.GetMemoryUsedBytes())
	require.EqualValues(t, 16, got.GetMemoryTotalBytes())
	require.EqualValues(t, 100, got.GetDiskTotalBytes())
}

func TestWhatCannotBeReadIsAbsentNotZero(t *testing.T) {
	r := NewWithSource(&fakeSource{})
	r.baseline()
	r.take(context.Background())
	got := r.Latest()
	require.NotNil(t, got)
	require.Nil(t, got.CpuPercent)
	require.Nil(t, got.MemoryUsedBytes)
	require.Nil(t, got.DiskUsedBytes)
	require.Nil(t, got.GpuMemoryUsedBytes)
}

func TestAnOldReadingIsNotSent(t *testing.T) {
	r := NewWithSource(&fakeSource{readable: true})
	now := time.Now()
	r.now = func() time.Time { return now }
	r.take(context.Background())
	require.NotNil(t, r.Latest())
	now = now.Add(staleAfter + time.Second)
	require.Nil(t, r.Latest())
}

func TestPaceFollowsTheControlPlaneWithinBounds(t *testing.T) {
	r := NewWithSource(&fakeSource{})
	require.Equal(t, IdlePace, r.Pace())
	r.SetPace(10 * time.Second)
	require.Equal(t, 10*time.Second, r.Pace())
	r.SetPace(time.Millisecond)
	require.Equal(t, minPace, r.Pace())
	r.SetPace(0)
	require.Equal(t, IdlePace, r.Pace())
}

func TestRunTakesAFirstReadingSoon(t *testing.T) {
	r := NewWithSource(&fakeSource{readable: true})
	r.warmup = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	require.Eventually(t, func() bool { return r.Latest().GetCpuPercent() > 0 }, time.Second, time.Millisecond)
}

func TestParseVMStatCountsWhatCannotBeDropped(t *testing.T) {
	out := `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                                3000.
Pages wired down:                           100.
Pages purgeable:                             10.
File-backed pages:                         9999.
Anonymous pages:                            500.
Pages occupied by compressor:                40.
`
	used, ok := parseVMStat(out)
	require.True(t, ok)
	require.EqualValues(t, (500-10+100+40)*16384, used)

	_, ok = parseVMStat("Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free: 1.\n")
	require.False(t, ok)
}

func TestParseNvidiaSMI(t *testing.T) {
	gpu, ok := parseNvidiaSMI("RTX 4090, 1024, 24564\nRTX 4090, 0, 24564\n")
	require.True(t, ok)
	require.Equal(t, "2 × RTX 4090", gpu.Name)
	require.EqualValues(t, 1024<<20, *gpu.Used)
	require.EqualValues(t, 2*24564<<20, gpu.Total)

	gpu, ok = parseNvidiaSMI("Tesla, [N/A], 8192\n")
	require.True(t, ok)
	require.Nil(t, gpu.Used)

	_, ok = parseNvidiaSMI("")
	require.False(t, ok)
}
