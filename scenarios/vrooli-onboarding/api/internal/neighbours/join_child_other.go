//go:build !linux

package neighbours

import "os/exec"

// configureChild leaves child lifetime to the platform service manager on
// systems without a parent-death signal.
func configureChild(*exec.Cmd) {}
