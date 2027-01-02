// Package readings takes a machine's four basics (processor, memory, graphics
// memory and main-volume storage) for the heartbeat. It samples on its own
// goroutine, so a slow source never holds a heartbeat back. A value that
// cannot be read is left out: a zero would be shown as a fact.
package readings

import (
	"context"
	"sync"
	"time"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	// IdlePace is how often a reading is taken while nobody looks.
	IdlePace = time.Minute
	// minPace bounds what a control plane can ask for.
	minPace = 5 * time.Second
	// warmup separates the first two processor counters, so the first reading
	// already has a percentage.
	warmup = 2 * time.Second
	// staleAfter is how long a reading stays worth sending when sampling has
	// stopped producing new ones.
	staleAfter = 3 * IdlePace
)

// Usage is one capacity: how much of it is in use and how big it is. Known
// parts are non-nil and non-zero respectively.
type Usage struct {
	Used  *int64
	Total int64
}

// GPU is what the graphics driver reports. Machines whose graphics share main
// memory report none.
type GPU struct {
	Name string
	Usage
}

// Source reads the machine. Each method answers only what it could read.
type Source interface {
	// CPUTimes returns cumulative busy and total processor seconds.
	CPUTimes() (busy, total float64, ok bool)
	Cores() (float64, bool)
	Memory() (Usage, bool)
	Disk() (Usage, bool)
	GPU(context.Context) (GPU, bool)
}

// Reader keeps the newest reading at the pace the control plane asks for.
type Reader struct {
	source Source
	now    func() time.Time
	warmup time.Duration

	mu       sync.Mutex
	pace     time.Duration
	latest   *sharedv1.BasicReading
	takenAt  time.Time
	paceSet  chan struct{}
	busy     float64
	total    float64
	counters bool
}

// New returns a Reader over this machine.
func New() *Reader { return NewWithSource(hostSource{}) }

// NewWithSource returns a Reader over the given source.
func NewWithSource(source Source) *Reader {
	return &Reader{source: source, now: time.Now, warmup: warmup, pace: IdlePace, paceSet: make(chan struct{}, 1)}
}

// Run samples until ctx ends.
func (r *Reader) Run(ctx context.Context) {
	r.baseline()
	timer := time.NewTimer(r.warmup)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.paceSet:
		case <-timer.C:
			r.take(ctx)
		}
		r.mu.Lock()
		wait, taken := r.pace, r.takenAt
		r.mu.Unlock()
		if !taken.IsZero() {
			wait -= r.now().Sub(taken)
		} else {
			wait = r.warmup
		}
		timer.Reset(max(wait, 0))
	}
}

// SetPace changes how often readings are taken. Zero or less restores the idle
// pace.
func (r *Reader) SetPace(pace time.Duration) {
	switch {
	case pace <= 0:
		pace = IdlePace
	case pace < minPace:
		pace = minPace
	}
	r.mu.Lock()
	changed := pace != r.pace
	r.pace = pace
	r.mu.Unlock()
	if !changed {
		return
	}
	select {
	case r.paceSet <- struct{}{}:
	default:
	}
}

// Pace is the current sampling interval.
func (r *Reader) Pace() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pace
}

// Latest is the newest reading, or nil when there is none worth sending. The
// caller must not change it.
func (r *Reader) Latest() *sharedv1.BasicReading {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.latest == nil || r.now().Sub(r.takenAt) > staleAfter {
		return nil
	}
	return r.latest
}

func (r *Reader) baseline() {
	busy, total, ok := r.source.CPUTimes()
	r.busy, r.total, r.counters = busy, total, ok
}

// take builds one reading. Only Run calls it, so the processor counters need no
// lock.
func (r *Reader) take(ctx context.Context) {
	at := r.now().UTC()
	out := &sharedv1.BasicReading{TakenAt: timestamppb.New(at)}
	if busy, total, ok := r.source.CPUTimes(); ok {
		if r.counters && total > r.total {
			percent := min(max((busy-r.busy)/(total-r.total)*100, 0), 100)
			out.CpuPercent = &percent
		}
		r.busy, r.total, r.counters = busy, total, true
	} else {
		r.counters = false
	}
	if cores, ok := r.source.Cores(); ok {
		out.CpuCores = cores
	}
	if memory, ok := r.source.Memory(); ok {
		out.MemoryUsedBytes, out.MemoryTotalBytes = memory.Used, memory.Total
	}
	if disk, ok := r.source.Disk(); ok {
		out.DiskUsedBytes, out.DiskTotalBytes = disk.Used, disk.Total
	}
	if gpu, ok := r.source.GPU(ctx); ok {
		out.GpuName, out.GpuMemoryUsedBytes, out.GpuMemoryTotalBytes = gpu.Name, gpu.Used, gpu.Total
	}
	r.mu.Lock()
	r.latest, r.takenAt = out, at
	r.mu.Unlock()
}
