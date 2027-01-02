//go:build !linux

package benchmarks

import "os/exec"

func configureSupervisorChild(*exec.Cmd) {}
