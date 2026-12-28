package readings

import (
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
)

// hostSource reads this machine through the operating system, without cgo.
type hostSource struct{}

func (hostSource) CPUTimes() (float64, float64, bool) {
	times, err := cpu.Times(false)
	if err != nil || len(times) == 0 {
		return 0, 0, false
	}
	t := times[0]
	// Guest time is already counted in user time.
	total := t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal
	return total - t.Idle - t.Iowait, total, total > 0
}

func (hostSource) Cores() (float64, bool) {
	count, err := cpu.Counts(true)
	return float64(count), err == nil && count > 0
}

func (hostSource) Disk() (Usage, bool) {
	stat, err := disk.Usage(mainVolume())
	if err != nil || stat.Total == 0 {
		return Usage{}, false
	}
	used := int64(stat.Used)                                  // #nosec G115 -- a volume is far below 8 EiB.
	return Usage{Used: &used, Total: int64(stat.Total)}, true // #nosec G115
}
