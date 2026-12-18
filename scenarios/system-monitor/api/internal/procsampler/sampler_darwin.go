//go:build darwin

package procsampler

import (
	"bytes"
	"context"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/darwinsys"
	"golang.org/x/sys/unix"
)

// darwinSampler uses the kernel's KERN_PROC table. It does not shell out and
// retains parent/child identity, which is the part of the process contract
// investigations need for genealogy and zombie analysis.
type darwinSampler struct {
	delta *cpuDeltaTracker
	now   func() time.Time
}

func NewSampler() Sampler {
	return &darwinSampler{delta: newCPUDeltaTracker(), now: time.Now}
}

func (s *darwinSampler) Sample(ctx context.Context) ([]ProcessSample, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	samples := make([]ProcessSample, 0, len(procs))
	for _, proc := range procs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rawComm := proc.Proc.P_comm[:]
		if end := bytes.IndexByte(rawComm, 0); end >= 0 {
			rawComm = rawComm[:end]
		}
		comm := strings.TrimSpace(string(rawComm))
		startTicks := uint64(proc.Proc.P_starttime.Sec)*1_000_000 + uint64(proc.Proc.P_starttime.Usec)/1_000
		sample := ProcessSample{
			PID:            int(proc.Proc.P_pid),
			PPID:           int(proc.Eproc.Ppid),
			StartTimeTicks: startTicks,
			Comm:           comm,
			State:          darwinProcessState(proc.Proc.P_stat),
			MetricsStatus:  "measured",
			MetricsReason:  "macOS KERN_PROC + proc_pid_rusage + proc_pidinfo",
			RSSKB:          int64(proc.Eproc.Xrssize) * int64(unix.Getpagesize()/1024),
			utime:          proc.Proc.P_uticks,
			stime:          proc.Proc.P_sticks,
		}
		if task, taskErr := darwinsys.ProcPIDTaskInfo(sample.PID); taskErr == nil {
			sample.Threads = int(task.ThreadNum)
		}
		info, rusageErr := darwinsys.ProcPIDRusage(sample.PID)
		applyDarwinRusage(&sample, info, rusageErr)
		// proc_pid_rusage reports cumulative CPU time in nanoseconds. Fall
		// back to it when kinfo_proc ticks are zero so CPU ranking works on
		// current macOS kernels.
		if rusageErr == nil && sample.utime == 0 && sample.stime == 0 {
			sample.utime = info.UserTime / 10_000_000
			sample.stime = info.SystemTime / 10_000_000
		}
		samples = append(samples, sample)
	}
	s.sortAndDelta(samples)
	return samples, nil
}

func (s *darwinSampler) sortAndDelta(samples []ProcessSample) {
	s.delta.apply(samples, s.now())
	sortByCPUDesc(samples)
}

// darwinProcessState maps XNU's numeric process state constants onto the
// canonical single-letter states used by the cross-platform process contract.
func darwinProcessState(stat int8) string {
	switch stat {
	case 1: // SIDL
		return "I"
	case 2: // SRUN
		return "R"
	case 3: // SSLEEP
		return "S"
	case 4: // SSTOP
		return "T"
	case 5: // SZOMB
		return "Z"
	default:
		return "?"
	}
}
