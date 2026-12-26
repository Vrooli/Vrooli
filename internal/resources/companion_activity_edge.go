package resources

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/process"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
)

func whisperEdgeProcessOwned(pid int, bin, socket string, declaredArgs []string) bool {
	return activityEdgeProcessOwned(pid, bin, socket, declaredArgs)
}

func activityEdgeProcessOwned(pid int, bin, socket string, declaredArgs []string) bool {
	expected := append(append([]string(nil), declaredArgs...), "--control-socket", socket)
	return activityEdgeProcessMatches(pid, bin, expected)
}

func activityEdgeProcessMatches(pid int, bin string, expected []string) bool {
	if pid <= 1 {
		return false
	}
	executable, executableErr := platform.ProcessExecutablePath(pid)
	command, commandErr := platform.ProcessCommandLine(pid)
	if executableErr != nil || commandErr != nil || filepath.Clean(strings.TrimSuffix(executable, " (deleted)")) != filepath.Clean(bin) {
		return false
	}
	for _, arg := range expected {
		if arg == "" || strings.ContainsAny(arg, " \t\r\n") {
			return false
		}
	}
	actual := strings.Fields(command)
	return len(actual) == len(expected)+1 && strings.Join(actual[1:], " ") == strings.Join(expected, " ")
}

// gracefullyRetireLegacyActivityEdge handles only the transition where the
// verified stable edge predates its control socket. SIGTERM asks its HTTP
// server to stop accepting and finish in-flight requests; we proceed only when
// the exact owned process exits and records a clean shutdown marker.
func gracefullyRetireLegacyActivityEdge(resourceName string, companion ResourceCompanion, servicePID int) error {
	dir, err := resolveCompanionDir(resourceName)
	if err != nil {
		return err
	}
	pidPath := filepath.Join(dir, companion.Name+".pid")
	pid, ok := readCompanionPID(pidPath)
	if !ok || pid <= 1 || !process.IsPIDRunning(pid) {
		return fmt.Errorf("%s activity edge is not a live tracked process; cannot prove graceful completion: %w", resourceName, errActivityEdgeNotRunning)
	}
	incarnation, err := managedServiceProcessIncarnation(pid)
	if err != nil {
		return fmt.Errorf("%s activity edge incarnation is unavailable: %w", resourceName, err)
	}
	if incarnation == "" {
		return fmt.Errorf("%s activity edge incarnation is empty", resourceName)
	}
	socket := filepath.Join(dir, "activity-edge.control.sock")
	if _, err := os.Lstat(socket); err == nil || !os.IsNotExist(err) {
		return fmt.Errorf("%s activity-edge control socket changed during legacy recovery", resourceName)
	}
	bin, err := exec.LookPath(companion.Command)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(bin) {
		bin, err = filepath.Abs(bin)
		if err != nil {
			return err
		}
	}
	legacyArgs := append(append([]string(nil), companion.Args...), "--parent-pid", strconv.Itoa(servicePID))
	if !activityEdgeProcessMatches(pid, bin, legacyArgs) {
		return fmt.Errorf("%s activity edge PID %d does not match the exact legacy executable and argv", resourceName, pid)
	}
	logPath := filepath.Join(dir, companion.Name+".log")
	before, err := os.Stat(logPath)
	if err != nil {
		return fmt.Errorf("read %s activity-edge log before graceful retirement: %w", resourceName, err)
	}
	currentIncarnation, err := managedServiceProcessIncarnation(pid)
	if err != nil || currentIncarnation != incarnation || !process.IsPIDRunning(pid) || !activityEdgeProcessMatches(pid, bin, legacyArgs) {
		return fmt.Errorf("%s activity edge owner changed before graceful signal", resourceName)
	}
	if err := terminateCompanion(pid); err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	for process.IsPIDRunning(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if process.IsPIDRunning(pid) {
		return fmt.Errorf("%s activity edge PID %d did not exit after graceful signal", resourceName, pid)
	}
	if runtime.GOOS == "linux" {
		if err := verifyCompanionPIDAbsentFromScope(resourceName, companion.Name, servicePID, pid); err != nil {
			return fmt.Errorf("verify %s activity edge left its canonical scope: %w", resourceName, err)
		}
	}
	after, err := os.ReadFile(logPath)
	if err != nil || int64(len(after)) < before.Size() {
		return fmt.Errorf("%s activity-edge log changed during graceful retirement", resourceName)
	}
	newLog := after[before.Size():]
	if !cleanActivityEdgeShutdown(newLog) {
		return fmt.Errorf("%s activity edge exited without a clean graceful-shutdown receipt", resourceName)
	}
	clearCompanionCrashState(dir, companion.Name)
	_ = os.Remove(filepath.Join(dir, companion.Name+".state"))
	if err := os.Remove(pidPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func cleanActivityEdgeShutdown(log []byte) bool {
	return bytes.Contains(log, []byte("activity-edge exit: reason=signal sig=terminated")) &&
		!bytes.Contains(log, []byte("activity-edge exit: reason=signal sig=terminated shutdown_error="))
}

func resourceActivityEdgeCompanion(manifest ResourceManifest) (ResourceCompanion, bool) {
	for _, companion := range manifest.Companions {
		if companion.Name == manifestpkg.ActivityEdgeCompanionName {
			return companion, true
		}
	}
	return ResourceCompanion{}, false
}

// errActivityEdgeNotRunning marks a drain that found no tracked edge process.
var errActivityEdgeNotRunning = errors.New("activity edge is not running")

func drainActivityEdgeForRestart(ctx context.Context, manifest ResourceManifest, servicePID int) error {
	return drainActivityEdgeForRestartWith(
		func() error { return controlResourceActivityEdge(ctx, manifest.Name, "drain") },
		func() error {
			companion, ok := resourceActivityEdgeCompanion(manifest)
			if !ok || !companion.Required {
				return fmt.Errorf("activity-edge control socket is missing and no required owner is declared")
			}
			return retireActivityEdgeUnlessAbsent(
				func() error { return gracefullyRetireLegacyActivityEdge(manifest.Name, companion, servicePID) },
				func() (bool, error) { return activityEdgeAbsent(manifest.Name, companion, servicePID) },
			)
		},
	)
}

// retireActivityEdgeUnlessAbsent lets stop and restart proceed when the edge
// is already gone: with no tracked process, no control socket and no edge in
// its scope, nothing is serving, so there is nothing to drain.
func retireActivityEdgeUnlessAbsent(retire func() error, absent func() (bool, error)) error {
	err := retire()
	if err == nil || !errors.Is(err, errActivityEdgeNotRunning) {
		return err
	}
	gone, checkErr := absent()
	if checkErr != nil {
		return errors.Join(err, checkErr)
	}
	if !gone {
		return fmt.Errorf("%w; an untracked edge process remains in its scope", err)
	}
	return nil
}

// activityEdgeAbsent reports whether no edge process remains in the
// companion scope, and clears the stale tracking files when none does.
func activityEdgeAbsent(resourceName string, companion ResourceCompanion, servicePID int) (bool, error) {
	bin, err := exec.LookPath(companion.Command)
	if err != nil {
		return false, err
	}
	pid, err := findExistingCompanion(resourceName, companion, bin, servicePID)
	if err != nil || pid > 1 {
		return false, err
	}
	dir, err := resolveCompanionDir(resourceName)
	if err != nil {
		return false, err
	}
	for _, name := range []string{companion.Name + ".pid", companion.Name + ".state"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			return false, err
		}
	}
	return true, nil
}

func drainActivityEdgeForRestartWith(control, retireLegacy func() error) error {
	if control == nil {
		return fmt.Errorf("activity-edge drain owner is unavailable")
	}
	if err := control(); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("drain activity edge: %w", err)
	}
	if retireLegacy == nil {
		return fmt.Errorf("activity-edge control socket is missing and no legacy retirement owner is available")
	}
	if err := retireLegacy(); err != nil {
		return fmt.Errorf("recover missing activity-edge control socket: %w", err)
	}
	return nil
}

func companionLaunchArgs(resourceName string, c ResourceCompanion, dir string, parentPID int) []string {
	args := append([]string{}, c.Args...)
	if hasStableActivityEdge(resourceName) && c.Name == "activity-edge" {
		return append(args, "--control-socket", filepath.Join(dir, "activity-edge.control.sock"))
	}
	if parentPID > 1 {
		args = append(args, "--parent-pid", strconv.Itoa(parentPID))
	}
	return args
}

func hasStableActivityEdge(resourceName string) bool {
	switch resourceName {
	case "whisper", "reranker", "ollama", "kyutai-stt", "nemotron-stt":
		return true
	default:
		return false
	}
}
