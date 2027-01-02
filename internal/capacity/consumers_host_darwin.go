//go:build darwin && cgo

package capacity

/*
#cgo LDFLAGS: -lproc
#include <libproc.h>
#include <sys/proc_info.h>
#include <sys/resource.h>
#include <errno.h>
#include <string.h>
#include <stdint.h>

static int vrooli_process_path(int pid, char *buf, int len) {
	if (len <= 0) return 0;
	buf[0] = 0;
	if (proc_pidpath(pid, buf, (uint32_t)len) <= 0) return 0;
	buf[len - 1] = 0;
	return 1;
}

static int vrooli_process_usage(int pid, uint64_t *threads, uint64_t *rss, uint64_t *cpu_ns) {
	struct proc_taskinfo ti;
	memset(&ti, 0, sizeof(ti));
	int n = proc_pidinfo(pid, PROC_PIDTASKINFO, 0, &ti, sizeof(ti));
	if (n != sizeof(ti)) return errno ? errno : EIO;
	struct rusage_info_v0 ru;
	memset(&ru, 0, sizeof(ru));
	int have_rusage = proc_pid_rusage(pid, RUSAGE_INFO_V0, (rusage_info_t *)&ru) == 0;
	*threads = (uint64_t)ti.pti_threadnum;
	*rss = have_rusage && ru.ri_resident_size > 0 ? ru.ri_resident_size : ti.pti_resident_size;
	*cpu_ns = have_rusage ? ru.ri_user_time + ru.ri_system_time : ti.pti_total_user + ti.pti_total_system;
	return 0;
}
*/
import "C"

import (
	"bytes"
	"context"
	"strings"

	"golang.org/x/sys/unix"
)

func darwinProcessExecutable(pid int) string {
	var buf [4096]C.char
	if C.vrooli_process_path(C.int(pid), &buf[0], C.int(len(buf))) == 0 {
		return ""
	}
	return C.GoString(&buf[0])
}

// HostScopes reads macOS processes through XNU's process table and libproc.
// macOS has no cgroups; processes with the same executable basename are
// grouped into one host unit so the Workloads page can still attribute CPU and
// memory without pretending they are Linux cgroup scopes.
type HostScopes struct{}

func (HostScopes) Scopes(ctx context.Context) ([]ScopeUse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	usage := make([]darwinProcessUsage, 0, len(procs))
	for _, proc := range procs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		pid := int(proc.Proc.P_pid)
		raw := proc.Proc.P_comm[:]
		if end := bytes.IndexByte(raw, 0); end >= 0 {
			raw = raw[:end]
		}
		comm := strings.TrimSpace(string(raw))
		if executable := darwinProcessExecutable(pid); executable != "" {
			comm = executable
		}
		if comm == "" {
			continue
		}
		item := darwinProcessUsage{PID: pid, Name: comm, Tasks: -1, ResidentBytes: -1, CPUMicros: -1}
		var threads, rss, cpuNS C.uint64_t
		if rc := C.vrooli_process_usage(C.int(pid), &threads, &rss, &cpuNS); rc == 0 {
			item.Tasks = int64(threads)
			item.ResidentBytes = int64(rss)
			// cumulated nanoseconds -> microseconds for Consumers' delta math.
			item.CPUMicros = int64(cpuNS / 1000)
			item.Readable = true
		} else {
			pages := int64(proc.Eproc.Xrssize)
			if pages > 0 {
				item.ResidentBytes = pages * int64(unix.Getpagesize())
			}
		}
		usage = append(usage, item)
	}
	return aggregateDarwinProcesses(usage), nil
}

// ScopeOf names the synthetic unit a process belongs to.
func (HostScopes) ScopeOf(pid int) (string, bool) {
	if pid <= 0 {
		return "", false
	}
	proc, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || proc == nil {
		return "", false
	}
	raw := proc.Proc.P_comm[:]
	if end := bytes.IndexByte(raw, 0); end >= 0 {
		raw = raw[:end]
	}
	name := strings.TrimSpace(string(raw))
	if executable := darwinProcessExecutable(pid); executable != "" {
		name = executable
	}
	scopePath := darwinScopePath(name)
	return scopePath, scopePath != ""
}
