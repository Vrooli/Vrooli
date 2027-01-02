package cliutil

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
)

var errRefreshLockUnavailable = errors.New("background refresh launch is already claimed")

// refreshInBackground starts the owner refresh for a stale CLI without waiting
// for it. It is best effort and silent (unless VROOLI_CLI_DEBUG_STALE is set):
// the invoking command is latency-bound and must run the current binary
// whatever happens here.
//
// Launch decisions are deduplicated per CLI by a cross-platform exclusive
// lock on a state file. The timestamp suppresses repeated launches during the
// cooldown; the owner refresh command serializes the actual build. A started
// refresh is best effort and never delays the latency-bound caller.
func (c *StaleChecker) refreshInBackground(spec FreshnessSpec) {
	cmd, _, err := c.refreshCommand(spec)
	if err != nil {
		c.debugRefresh("background refresh unavailable: %v\n", err)
		return
	}

	stateDir := c.refreshStateDir()
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		c.debugRefresh("background refresh state dir unavailable: %v\n", err)
		return
	}
	base := filepath.Join(stateDir, c.refreshKey())

	lock, acquired, err := acquireRefreshLock(base + ".lock")
	if err != nil {
		c.debugRefresh("background refresh lock unavailable: %v\n", err)
		return
	}
	if !acquired {
		c.debugRefresh("background refresh already running\n")
		return
	}
	// The lock serializes the launch decision and cooldown stamp. The owner
	// refresh command has its own build admission lock, so this short-lived
	// launch gate does not need to be inherited by the child process.
	defer lock.Close()

	if last, ok := readRefreshStamp(lock); ok && time.Since(last) < c.refreshCooldown() {
		c.debugRefresh("background refresh skipped: last launch %s ago\n", time.Since(last).Round(time.Second))
		return
	}
	logFile, err := os.OpenFile(base+".log", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		c.debugRefresh("background refresh log unavailable: %v\n", err)
		return
	}
	defer logFile.Close()

	cmd.Stdin = nil
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	detachProcess(cmd)

	if err := c.backgroundStarter()(cmd); err != nil {
		c.debugRefresh("background refresh did not start: %v\n", err)
		return
	}
	// Cool down only after a process actually started. Failed log creation or
	// process creation must remain immediately retryable on the next hook call.
	if err := writeRefreshStamp(lock, time.Now()); err != nil {
		c.debugRefresh("background refresh stamp unavailable: %v\n", err)
	}
	c.debugRefresh("started background refresh of %s CLI (log %s)\n", c.appLabel(), base+".log")
}

type refreshLock struct {
	file    *os.File
	release func()
}

func (l *refreshLock) Close() error {
	if l == nil {
		return nil
	}
	if l.release != nil {
		l.release()
	}
	if l.file != nil {
		return l.file.Close()
	}
	return nil
}

// acquireRefreshLock holds a cross-platform, nonblocking lock only while a
// caller decides whether to launch a refresh. The managed CLI installer owns
// build serialization for the refresh process itself.
func acquireRefreshLock(path string) (*refreshLock, bool, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	release, err := lockRefreshFile(file)
	if err != nil {
		_ = file.Close()
		if errors.Is(err, errRefreshLockUnavailable) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &refreshLock{file: file, release: release}, true, nil
}

func (c *StaleChecker) backgroundStarter() func(*exec.Cmd) error {
	if c.BackgroundStarter != nil {
		return c.BackgroundStarter
	}
	return func(cmd *exec.Cmd) error {
		if err := cmd.Start(); err != nil {
			return err
		}
		return cmd.Process.Release()
	}
}

func (c *StaleChecker) debugRefresh(format string, args ...interface{}) {
	if truthy(os.Getenv(debugStaleEnvVar)) {
		c.log("[%s] "+format, append([]interface{}{c.appLabel()}, args...)...)
	}
}

func (c *StaleChecker) refreshCooldown() time.Duration {
	if c.RefreshCooldown > 0 {
		return c.RefreshCooldown
	}
	return defaultRefreshCooldown
}

func (c *StaleChecker) refreshStateDir() string {
	if strings.TrimSpace(c.RefreshStateDir) != "" {
		return c.RefreshStateDir
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if logsDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyLogs); err == nil {
			return filepath.Join(logsDir, "cli-refresh")
		}
	}
	return filepath.Join(os.TempDir(), "vrooli-cli-refresh")
}

// refreshKey names the lock and log of one installed CLI.
func (c *StaleChecker) refreshKey() string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '.':
			return r
		}
		return '_'
	}, c.InstallKind+"-"+c.InstallName)
}

// The lock file doubles as the record of the last launch: its content is the
// launch time, so an empty file means "never launched".
func readRefreshStamp(lock *refreshLock) (time.Time, bool) {
	if lock == nil || lock.file == nil {
		return time.Time{}, false
	}
	buf := make([]byte, 64)
	n, _ := lock.file.ReadAt(buf, 0)
	stamp, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(buf[:n])))
	return stamp, err == nil
}

func writeRefreshStamp(lock *refreshLock, at time.Time) error {
	if lock == nil || lock.file == nil {
		return errors.New("refresh lock is unavailable")
	}
	if err := lock.file.Truncate(0); err != nil {
		return err
	}
	_, err := fmt.Fprint(lock.file, at.UTC().Format(time.RFC3339Nano))
	return err
}
