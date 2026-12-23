//go:build !windows

package hosttools

import "os/exec"

// HideWindow is a no-op on non-Windows hosts.
func HideWindow(*exec.Cmd) {}
