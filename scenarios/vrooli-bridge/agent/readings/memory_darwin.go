//go:build darwin

package readings

import (
	"context"
	"os/exec"
	"time"

	"golang.org/x/sys/unix"
)

// Memory follows Activity Monitor's "Memory Used": application memory, wired
// and compressed. Cached files do not count. vm_stat is the cgo-free way to
// those counters.
func (hostSource) Memory() (Usage, bool) {
	total, err := unix.SysctlUint64("hw.memsize")
	if err != nil || total == 0 {
		return Usage{}, false
	}
	usage := Usage{Total: int64(total)} // #nosec G115 -- installed memory is far below 8 EiB.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/vm_stat").Output()
	if err == nil {
		if used, ok := parseVMStat(string(out)); ok && used <= usage.Total {
			usage.Used = &used
		}
	}
	return usage, true
}
