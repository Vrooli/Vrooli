//go:build windows

package benchmarks

import (
	"os/exec"
	"time"
)

// configureProcessGroup gives Windows the same cancellation bound. The
// platform process owner terminates the adapter when the context ends.
func configureProcessGroup(cmd *exec.Cmd) {
	cmd.WaitDelay = 2 * time.Second
}
