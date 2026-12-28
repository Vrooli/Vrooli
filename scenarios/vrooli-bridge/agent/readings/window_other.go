//go:build !windows

package readings

import "os/exec"

func hideWindow(*exec.Cmd) {}
