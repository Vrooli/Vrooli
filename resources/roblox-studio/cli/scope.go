package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const studioSlice = "vrooli-services.slice"

func studioScopeUnit(prefix string) string {
	digest := sha256.Sum256([]byte(prefix))
	return fmt.Sprintf("vrooli-service-resource-roblox-studio-%x.scope", digest[:8])
}

func scopedWineCommand(wine *exec.Cmd, unit string, log *os.File) *exec.Cmd {
	// A scope preserves the launching desktop's environment and file handles.
	// systemd-run moves itself before exec, so Wine and its descendants enter
	// the resource's cgroup before they can allocate or fork.
	args := []string{"--user", "--scope", "--quiet", "--unit=" + unit, "--slice=" + studioSlice,
		"-p", "Before=vrooli-agents.slice", "-p", "MemoryHigh=8G", "-p", "MemoryMax=10G", "-p", "MemorySwapMax=2G",
		"--", wine.Path}
	cmd := exec.Command("systemd-run", append(args, wine.Args[1:]...)...)
	cmd.Dir, cmd.Env = wine.Dir, wine.Env
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd
}

func (s studio) startScopedWine(wine *exec.Cmd, log *os.File) error {
	if wine.Err != nil {
		return wine.Err
	}
	prefix, err := filepath.EvalSymlinks(s.prefix)
	if err != nil {
		return fmt.Errorf("resolve managed Wine prefix: %w", err)
	}
	unit := studioScopeUnit(prefix)
	cmd := scopedWineCommand(wine, unit, log)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start Wine in the user systemd scope: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	cgroup := fmt.Sprintf("/proc/%d/cgroup", cmd.Process.Pid)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	for {
		if data, err := os.ReadFile(cgroup); err == nil && inStudioScope(string(data), unit) {
			return nil
		}
		select {
		case err := <-done:
			if err == nil {
				err = errors.New("Wine exited before its scope could be verified")
			}
			return fmt.Errorf("launch in %s: %w (see %s)", unit, err, log.Name())
		case <-timeout.C:
			_ = cmd.Process.Kill()
			return fmt.Errorf("timed out verifying Wine placement in %s (see %s)", unit, log.Name())
		case <-ticker.C:
		}
	}
}

func inStudioScope(cgroups, unit string) bool {
	for line := range strings.SplitSeq(cgroups, "\n") {
		if path, unified := strings.CutPrefix(line, "0::"); unified {
			return strings.HasSuffix(path, "/"+studioSlice+"/"+unit)
		}
	}
	return false
}
