//go:build !linux

package schedule

import (
	"context"
	"os/exec"

	"github.com/vrooli/platform-go"
)

// startObserved starts cmd as the root of its own process tree. This host has
// no unit to hold the tree in, so only its end is measured.
func startObserved(_ context.Context, cmd *exec.Cmd, _ Process) (*exec.Cmd, tree, error) {
	cmd.SysProcAttr = platform.DetachedProcessAttrs()
	return cmd, nil, cmd.Start()
}

// stopUnit has nothing to stop: a tree here is a process group or a Job
// Object of its runner.
func stopUnit(context.Context, string) error { return nil }
