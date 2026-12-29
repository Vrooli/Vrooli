package process

import (
	"context"
	"time"
)

// Activity is what one process is and how much it has worked since it began.
type Activity struct {
	PID, Parent int
	// Program is the file name of what it runs, without its folder.
	Program string
	// CPU is the processor time it used so far, over all cores.
	CPU time.Duration
}

// Activities reads every process this user may look at, by process id. An error
// means nobody knows, which is not the same as nothing runs.
func Activities(ctx context.Context) (map[int]Activity, error) { return readActivities(ctx) }

// Owner walks up from a process to the first one that `roots` knows and
// returns what it is known as. A process that belongs to none gives "".
func Owner(processes map[int]Activity, roots map[int]string, pid int) string {
	for range len(processes) + 1 { // a broken parent chain cannot loop forever
		if owner, ok := roots[pid]; ok {
			return owner
		}
		process, ok := processes[pid]
		if !ok || process.Parent <= 0 || process.Parent == pid {
			return ""
		}
		pid = process.Parent
	}
	return ""
}
