package hostinventory

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// DefaultCPUUtilizationWindow is how long the busy counters are watched. The
// kernel counts in 10 ms jiffies, so 100 ms still resolves a few percent on a
// 4-core host and far finer on larger ones, while adding at most this much to a
// capacity snapshot (less when the other probes are slow anyway).
const DefaultCPUUtilizationWindow = 100 * time.Millisecond

const cpuUtilizationSource = "linux procfs /proc/stat"

// cpuTimes are the cumulative jiffy counters of the aggregate "cpu" line.
type cpuTimes struct {
	busy   uint64
	idle   uint64
	iowait uint64
}

func (t cpuTimes) total() uint64 { return t.busy + t.idle + t.iowait }

// parseCPUTimes reads the aggregate cpu line of /proc/stat:
// cpu user nice system idle iowait irq softirq steal guest guest_nice.
// guest and guest_nice are already inside user and nice, so they are not added
// again. iowait is idle time with a task waiting on I/O: it is kept apart from
// busy so blocked tasks are never mistaken for used cores.
func parseCPUTimes(stat string) (cpuTimes, error) {
	for _, line := range strings.Split(stat, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "cpu" {
			continue
		}
		if len(fields) < 5 {
			return cpuTimes{}, errors.New("/proc/stat cpu line has too few fields")
		}
		values := make([]uint64, 8)
		for i := 0; i < len(values) && i+1 < len(fields); i++ {
			v, err := strconv.ParseUint(fields[i+1], 10, 64)
			if err != nil {
				return cpuTimes{}, fmt.Errorf("parse /proc/stat cpu field %d: %w", i+1, err)
			}
			values[i] = v
		}
		user, nice, system, idle, iowait, irq, softirq, steal := values[0], values[1], values[2], values[3], values[4], values[5], values[6], values[7]
		return cpuTimes{busy: user + nice + system + irq + softirq + steal, idle: idle, iowait: iowait}, nil
	}
	return cpuTimes{}, errors.New("/proc/stat has no aggregate cpu line")
}

// utilizationBetween turns two counter readings into busy and iowait fractions.
func utilizationBetween(first, second cpuTimes, window time.Duration, at time.Time) (CPUUtilization, error) {
	if second.busy < first.busy || second.idle < first.idle || second.iowait < first.iowait {
		return CPUUtilization{}, errors.New("/proc/stat cpu counters went backwards")
	}
	total := second.total() - first.total()
	if total == 0 {
		return CPUUtilization{}, errors.New("/proc/stat cpu counters did not advance over the sample window")
	}
	return CPUUtilization{
		Busy:       float64(second.busy-first.busy) / float64(total),
		IOWait:     float64(second.iowait-first.iowait) / float64(total),
		WindowMS:   window.Milliseconds(),
		Source:     cpuUtilizationSource,
		ObservedAt: at,
	}, nil
}

// CPUSampler measures CPU utilization from two /proc/stat readings. Begin takes
// the first reading and returns immediately, so the caller can run its other
// probes while the window elapses; Finish waits out whatever is left of the
// window, then takes the second reading. Nothing here sleeps longer than the
// window, and it never blocks past ctx.
type CPUSampler struct {
	Files  FileReader
	Clock  interface{ Now() time.Time }
	Sleep  func(ctx context.Context, d time.Duration) error
	Window time.Duration
}

// CPUSample is an in-flight measurement.
type CPUSample struct {
	sampler CPUSampler
	first   cpuTimes
	started time.Time
	err     error
}

func contextSleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type realNow struct{}

func (realNow) Now() time.Time { return time.Now() }

func (s CPUSampler) withDefaults() CPUSampler {
	if s.Files == nil {
		s.Files = osFileReader{}
	}
	if s.Clock == nil {
		s.Clock = realNow{}
	}
	if s.Sleep == nil {
		s.Sleep = contextSleep
	}
	if s.Window <= 0 {
		s.Window = DefaultCPUUtilizationWindow
	}
	return s
}

// Begin takes the first reading. On a host without /proc/stat the sample
// reports that on Finish; it is never a zero.
func (s CPUSampler) Begin() *CPUSample {
	s = s.withDefaults()
	sample := &CPUSample{sampler: s, started: s.Clock.Now()}
	if runtime.GOOS != "linux" && s.Files == (osFileReader{}) {
		sample.err = fmt.Errorf("CPU utilization is not measured on %s", runtime.GOOS)
		return sample
	}
	data, err := s.Files.ReadFile("/proc/stat")
	if err != nil {
		sample.err = fmt.Errorf("read /proc/stat: %w", err)
		return sample
	}
	sample.first, sample.err = parseCPUTimes(string(data))
	return sample
}

// Finish completes the window and returns the measurement.
func (c *CPUSample) Finish(ctx context.Context) (CPUUtilization, error) {
	if c.err != nil {
		return CPUUtilization{}, c.err
	}
	s := c.sampler
	if remaining := s.Window - s.Clock.Now().Sub(c.started); remaining > 0 {
		if err := s.Sleep(ctx, remaining); err != nil {
			return CPUUtilization{}, err
		}
	}
	data, err := s.Files.ReadFile("/proc/stat")
	if err != nil {
		return CPUUtilization{}, fmt.Errorf("read /proc/stat: %w", err)
	}
	second, err := parseCPUTimes(string(data))
	if err != nil {
		return CPUUtilization{}, err
	}
	window := s.Clock.Now().Sub(c.started)
	if window < s.Window {
		window = s.Window
	}
	return utilizationBetween(c.first, second, window, s.Clock.Now())
}
