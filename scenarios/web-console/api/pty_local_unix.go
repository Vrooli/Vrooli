//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	platform "github.com/vrooli/platform-go"
	"web-console/internal/config"
	"web-console/internal/pty"

	creackpty "github.com/creack/pty/v2"
)

// localPTYAvailable is a compile-time platform seam. The implementation file
// itself is selected by the build, so this is only a truthful descriptor hook,
// not a runtime capability switch.
func localPTYAvailable() bool { return true }

// realPTY wraps a creack/pty process.
type realPTY struct {
	ptmx *os.File
	cmd  *exec.Cmd
}

func (p *realPTY) Read(buf []byte) (int, error) { return p.ptmx.Read(buf) }

// WriteInput writes bytes directly to the PTY master. For the standard
// (non-tmux) backend, keystroke and paste are indistinguishable at the
// kernel level — they end up in the same pipe either way.
func (p *realPTY) WriteInput(data []byte, _ pty.InputKind) error {
	_, err := p.ptmx.Write(data)
	return err
}
func (p *realPTY) Close() error { return p.ptmx.Close() }

func (p *realPTY) SetSize(cols, rows uint16) error {
	return creackpty.Setsize(p.ptmx, &creackpty.Winsize{Rows: rows, Cols: cols})
}

func (p *realPTY) Kill() error {
	if p.cmd.Process != nil {
		return p.cmd.Process.Kill()
	}
	return nil
}

func (p *realPTY) ExitCode() int {
	return exitCodeOnce(p.cmd)
}

// ProbeReady is a no-op for the standard PTY: pty.StartWithSize has already
// opened the master/slave pair synchronously, so the next Write will reach
// the shell without any additional handshake.
func (p *realPTY) ProbeReady(_ context.Context) error { return nil }

func (p *realPTY) CurrentDir(_ context.Context) (string, error) {
	if p.cmd == nil || p.cmd.Process == nil {
		cwd, err := filepath.Abs(config.ResolveWorkingDir())
		if err != nil {
			return config.ResolveWorkingDir(), nil
		}
		return cwd, nil
	}
	return platform.ProcessWorkingDir(p.cmd.Process.Pid)
}

// defaultPTYFactory starts a real shell process with a PTY.
func defaultPTYFactory(spec pty.LaunchSpec) (pty.PTY, error) {
	cmd := exec.Command(spec.Shell)
	// Filter Claude Code env vars first, then ensure TERM is set.
	// This prevents nested session detection when users run `claude` in
	// web-console terminals, even if the server was started from Claude Code.
	baseEnvironment := buildBaseSessionEnv(spec)
	environment, workingDir, err := prepareSessionEnvironment(baseEnvironment, resolveLaunchDir(spec))
	if err != nil {
		return nil, fmt.Errorf("resolve PTY launch context: %w", err)
	}
	cmd.Env = environment
	cmd.Dir = workingDir
	ptmx, err := creackpty.StartWithSize(cmd, &creackpty.Winsize{Rows: spec.Rows, Cols: spec.Cols})
	if err != nil {
		return nil, fmt.Errorf("failed to start PTY: %w", err)
	}
	return &realPTY{ptmx: ptmx, cmd: cmd}, nil
}

// resolveLaunchDir gives both PTY backends the same working-directory rule.
func resolveLaunchDir(spec pty.LaunchSpec) string {
	if strings.TrimSpace(spec.WorkingDir) != "" {
		return spec.WorkingDir
	}
	return config.ResolveWorkingDir()
}

// exitCodeOnce returns an exec.Cmd's exit code without calling Wait twice.
// ProcessState is populated by Wait, and a second Wait can panic on some Go
// platforms.
func exitCodeOnce(cmd *exec.Cmd) int {
	if cmd == nil {
		return -1
	}
	if cmd.ProcessState != nil {
		return cmd.ProcessState.ExitCode()
	}
	if err := cmd.Wait(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode()
		}
		return -1
	}
	return 0
}
