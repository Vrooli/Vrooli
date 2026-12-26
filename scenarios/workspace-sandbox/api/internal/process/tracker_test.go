package process

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/vrooli/api-core/schedule"
)

type trackerOwnedHandleFixture struct {
	mu        sync.Mutex
	pid       int
	done      chan struct{}
	waitCalls int
	exit      ProcessExit
}

func (h *trackerOwnedHandleFixture) PID() int { return h.pid }
func (h *trackerOwnedHandleFixture) Wait(ctx context.Context) (ProcessExit, error) {
	h.mu.Lock()
	h.waitCalls++
	h.mu.Unlock()
	select {
	case <-h.done:
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.exit, nil
	case <-ctx.Done():
		return ProcessExit{}, ctx.Err()
	}
}
func (h *trackerOwnedHandleFixture) Kill() error { return h.KillProcessGroup() }
func (h *trackerOwnedHandleFixture) KillProcessGroup() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.done:
	default:
		h.exit = ProcessExit{ExitCode: -1, Signal: int(syscall.SIGKILL)}
		close(h.done)
	}
	return nil
}
func (h *trackerOwnedHandleFixture) finish(exit ProcessExit) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.exit = exit
	close(h.done)
}

func TestTrackerOwnsHandleReaperAndPublishesExitBeforeCallback(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	handle := &trackerOwnedHandleFixture{pid: os.Getpid(), done: make(chan struct{})}
	callback := make(chan struct{})
	tracked, err := tracker.TrackHandle(sandboxID, handle, "fixture", "session")
	if err != nil {
		t.Fatalf("TrackHandle: %v", err)
	}
	if tracked.handle != handle {
		t.Fatal("tracker did not retain the starter-owned handle")
	}
	handle.mu.Lock()
	waitsBeforeReaper := handle.waitCalls
	handle.mu.Unlock()
	if waitsBeforeReaper != 0 {
		t.Fatal("TrackHandle started Wait before caller finished attaching process metadata")
	}
	if err := tracker.StartReaper(sandboxID, handle.PID(), func(int, int, bool) {
		if tracked.Status() != "exited" {
			t.Error("exit callback ran before tracker published terminal state")
		}
		close(callback)
	}); err != nil {
		t.Fatalf("StartReaper: %v", err)
	}
	if err := tracker.StartReaper(sandboxID, handle.PID(), nil); err != nil {
		t.Fatalf("idempotent StartReaper: %v", err)
	}
	handle.finish(ProcessExit{ExitCode: 23})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	info, err := tracker.WaitForExit(ctx, sandboxID, handle.PID())
	if err != nil || info == nil || info.ExitCode != 23 {
		t.Fatalf("WaitForExit = %+v, %v", info, err)
	}
	if tracked.handle != nil {
		t.Fatal("tracker retained a completed process handle after Wait")
	}
	select {
	case <-callback:
	case <-ctx.Done():
		t.Fatal("exit callback was not delivered")
	}
	handle.mu.Lock()
	waits := handle.waitCalls
	handle.mu.Unlock()
	if waits != 1 {
		t.Fatalf("handle Wait calls = %d, want exactly one owner", waits)
	}
}

// [REQ:REQ-P0-009] Test process tracking basic operations
func TestTrackerBasicOperations(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()

	// Start a simple sleep process
	cmd := exec.Command("sleep", "10")
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start sleep process: %v", err)
	}
	pid := cmd.Process.Pid
	defer func() {
		if err := cmd.Process.Kill(); err != nil {
			t.Logf("failed to kill process: %v", err)
		}
	}()

	// Track it
	proc, err := tracker.Track(sandboxID, pid, "sleep 10", "session-1")
	if err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	if proc.PID != pid {
		t.Errorf("expected PID %d, got %d", pid, proc.PID)
	}

	if proc.SandboxID != sandboxID {
		t.Error("sandbox ID mismatch")
	}

	if proc.Command != "sleep 10" {
		t.Errorf("expected command 'sleep 10', got '%s'", proc.Command)
	}

	if proc.SessionID != "session-1" {
		t.Errorf("expected session ID 'session-1', got '%s'", proc.SessionID)
	}
}

// [REQ:REQ-P0-009] Test process running detection
func TestTrackedProcessIsRunning(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()

	// Start a sleep process
	cmd := exec.Command("sleep", "10")
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start sleep: %v", err)
	}
	defer func() {
		if err := cmd.Process.Kill(); err != nil {
			t.Logf("failed to kill process: %v", err)
		}
	}()

	proc, err := tracker.Track(sandboxID, cmd.Process.Pid, "sleep", "")
	if err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	// Should be running
	if !proc.IsRunning() {
		t.Error("process should be running")
	}

	// Kill it
	if err := cmd.Process.Kill(); err != nil {
		t.Logf("failed to kill process: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			t.Fatalf("wait failed: %v", err)
		}
	}

	// Should not be running anymore
	// Give a moment for the OS to update state
	time.Sleep(100 * time.Millisecond)

	if proc.IsRunning() {
		t.Error("process should not be running after kill")
	}
}

func TestTrackedProcessExitReceiptOverridesReusedPID(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	proc, err := tracker.Track(sandboxID, os.Getpid(), "old-process", "")
	if err != nil {
		t.Fatalf("Track failed: %v", err)
	}
	if !proc.IsRunning() {
		t.Fatal("current process should initially satisfy the tracked PID")
	}

	// Simulate a PID reused by a different live process: the recorded process
	// has an authoritative exit receipt, while this test process still exists.
	tracker.RecordExit(sandboxID, proc.PID, ExitInfo{ExitCode: 0, StoppedAt: time.Now()})
	if proc.IsRunning() {
		t.Fatal("a recorded terminal process must not become running when its PID exists again")
	}
	if got := tracker.GetActiveCount(sandboxID); got != 0 {
		t.Fatalf("active process count = %d, want 0 after exit receipt", got)
	}
}

func TestTrackedProcessRejectsReusedPIDIncarnation(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process birth identity is available from procfs on Linux")
	}
	tracker := NewTracker(schedule.System())
	proc, err := tracker.Track(uuid.New(), os.Getpid(), "prior-incarnation", "")
	if err != nil {
		t.Fatalf("Track failed: %v", err)
	}
	if !proc.IsRunning() {
		t.Fatal("current process should match its captured PID incarnation")
	}
	proc.processStartTicks++ // Simulate the same PID belonging to a newer process.
	if proc.IsRunning() {
		t.Fatal("a different process birth identity must not satisfy the tracked PID")
	}
}

// [REQ:REQ-P0-009] Test GetProcesses returns all tracked processes
func TestGetProcesses(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()

	// Track some fake processes (using current PID as they'll be "running")
	pid := os.Getpid()
	if _, err := tracker.Track(sandboxID, pid, "process1", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}
	if _, err := tracker.Track(sandboxID, pid, "process2", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}
	if _, err := tracker.Track(sandboxID, pid, "process3", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	procs := tracker.GetProcesses(sandboxID)
	if len(procs) != 3 {
		t.Errorf("expected 3 processes, got %d", len(procs))
	}
}

// [REQ:REQ-P0-009] Test GetRunningProcesses filters correctly
func TestGetRunningProcesses(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()

	// Track current process (running)
	if _, err := tracker.Track(sandboxID, os.Getpid(), "running", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	// Track a fake non-existent process
	if _, err := tracker.Track(sandboxID, 999999, "not-running", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	running := tracker.GetRunningProcesses(sandboxID)
	if len(running) != 1 {
		t.Errorf("expected 1 running process, got %d", len(running))
	}

	if len(running) > 0 && running[0].Command != "running" {
		t.Error("wrong process returned as running")
	}
}

// [REQ:REQ-P0-009] Test KillAll method exists and doesn't panic
// Note: Full process kill testing is done in integration tests.
func TestKillAll(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	ctx := context.Background()

	// Track a process that doesn't exist (dead)
	if _, err := tracker.Track(sandboxID, 999999, "fake", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	// KillAll should handle dead processes gracefully
	killed, errs := tracker.KillAll(ctx, sandboxID)

	// Should have 0 killed (process already dead) and 0 errors
	if killed != 0 {
		t.Errorf("expected 0 killed for dead process, got %d", killed)
	}
	if len(errs) != 0 {
		t.Logf("errors (may be expected): %v", errs)
	}
}

// Wait has reaped the child, but the owner has not delivered its exit receipt.
// Kernel liveness is not an exit code and must not win the RecordExit race.
func TestKillAllPreservesDelayedActualExit(t *testing.T) {
	reaped := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	clk := &reapedClock{Clock: schedule.System(), ctx: ctx, reaped: reaped}
	tracker := NewTracker(clk)
	id := uuid.New()
	cmd := exec.Command("sleep", "30")
	cmd.SysProcAttr = NewProcessGroupSysProcAttr()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = KillProcessGroupByPID(cmd.Process.Pid) })
	if _, err := tracker.Track(id, cmd.Process.Pid, "sleep", ""); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = cmd.Wait()
		close(reaped)
	}()
	if _, errs := tracker.KillAll(ctx, id); len(errs) != 0 {
		t.Fatal(errs)
	}
	if got := tracker.GetExitInfo(id, cmd.Process.Pid); got != nil {
		t.Fatalf("termination invented exit evidence before the reaper delivered it: %+v", got)
	}
	status := cmd.ProcessState.Sys().(syscall.WaitStatus)
	tracker.RecordExit(id, cmd.Process.Pid, ExitInfo{ExitCode: cmd.ProcessState.ExitCode(), Signal: int(status.Signal())})
	if got := tracker.GetExitInfo(id, cmd.Process.Pid); got == nil || got.Signal != int(syscall.SIGTERM) {
		t.Fatalf("actual SIGTERM exit was lost: %+v", got)
	}
}

func TestDrainKillsChildAfterTrackedLeaderExits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX process groups are required")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	id := uuid.New()
	tracker := NewTrackerWithConfig(TrackerConfig{GracePeriod: 30 * time.Millisecond, KillWait: 30 * time.Millisecond}, schedule.System())
	marker := filepath.Join(t.TempDir(), "writes")
	cmd := exec.Command("sh", "-c", `while :; do echo x >> "$1"; sleep 0.02; done & exit 0`, "leader", marker)
	cmd.SysProcAttr = NewProcessGroupSysProcAttr()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pgid := cmd.Process.Pid
	runnerPGID, _ := sysGetpgid(os.Getpid())
	if pgid <= 1 || pgid == runnerPGID {
		t.Fatalf("unsafe test process group %d", pgid)
	}
	t.Cleanup(func() {
		if pgid > 1 && pgid != runnerPGID {
			_ = sysKill(-pgid, syscall.SIGKILL)
		}
	})
	if _, err := tracker.Track(id, cmd.Process.Pid, cmd.String(), ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		if info, err := os.Stat(marker); err == nil && info.Size() > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("child did not begin writing")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("leader failed before exiting: %v", err)
	}
	state := cmd.ProcessState
	tracker.RecordExit(id, cmd.Process.Pid, ExitInfo{ExitCode: state.ExitCode()})
	recorded := tracker.GetExitInfo(id, cmd.Process.Pid)
	if recorded == nil || recorded.ExitCode != 0 {
		t.Fatalf("missing actual leader exit evidence: %+v", recorded)
	}

	if err := tracker.Drain(ctx, id); err != nil {
		t.Fatalf("Drain failed: %v", err)
	}
	stoppedSize, err := os.Stat(marker)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	finalSize, err := os.Stat(marker)
	if err != nil {
		t.Fatal(err)
	}
	if finalSize.Size() != stoppedSize.Size() {
		t.Fatalf("child kept writing after Drain: size %d -> %d", stoppedSize.Size(), finalSize.Size())
	}
	if got := tracker.GetExitInfo(id, cmd.Process.Pid); got == nil || got.ExitCode != 0 || got.StoppedAt != recorded.StoppedAt {
		t.Fatalf("Drain changed recorded leader exit evidence: before=%+v after=%+v", recorded, got)
	}
}

type reapedClock struct {
	schedule.Clock
	ctx    context.Context
	reaped <-chan struct{}
}

func (c *reapedClock) Sleep(time.Duration) {
	select {
	case <-c.reaped:
	case <-c.ctx.Done():
	}
}

// [REQ:REQ-P0-009] Test KillProcess method exists and handles edge cases
// Note: Full process kill testing is done in integration tests.
func TestKillProcess(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	ctx := context.Background()

	// Track a dead process
	if _, err := tracker.Track(sandboxID, 999999, "dead", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	// KillProcess should handle dead processes gracefully
	err := tracker.KillProcess(ctx, sandboxID, 999999)
	// No error expected for already-dead process
	if err != nil {
		t.Logf("KillProcess on dead process: %v (may be expected)", err)
	}

	// Test killing process not in sandbox tracking
	err = tracker.KillProcess(ctx, sandboxID, 888888)
	if err == nil {
		t.Error("expected error for process not in sandbox tracking")
	}
}

// [REQ:REQ-P0-009] Test Cleanup removes tracking data
func TestCleanup(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()

	if _, err := tracker.Track(sandboxID, os.Getpid(), "test", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	procs := tracker.GetProcesses(sandboxID)
	if len(procs) != 1 {
		t.Error("expected 1 process before cleanup")
	}

	tracker.Cleanup(sandboxID)

	procs = tracker.GetProcesses(sandboxID)
	if len(procs) != 0 {
		t.Error("expected 0 processes after cleanup")
	}
}

// [REQ:REQ-P0-009] Test GetAllStats aggregates correctly
func TestGetAllStats(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandbox1 := uuid.New()
	sandbox2 := uuid.New()

	// Track processes in two sandboxes
	if _, err := tracker.Track(sandbox1, os.Getpid(), "proc1", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}
	if _, err := tracker.Track(sandbox1, os.Getpid(), "proc2", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}
	if _, err := tracker.Track(sandbox2, os.Getpid(), "proc3", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	// Add a dead process
	if _, err := tracker.Track(sandbox2, 999999, "dead", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	stats := tracker.GetAllStats()

	if stats.TotalTracked != 4 {
		t.Errorf("expected 4 total tracked, got %d", stats.TotalTracked)
	}

	if stats.TotalRunning != 3 {
		t.Errorf("expected 3 total running, got %d", stats.TotalRunning)
	}

	if stats.SandboxesWithProcesses != 2 {
		t.Errorf("expected 2 sandboxes with processes, got %d", stats.SandboxesWithProcesses)
	}
}

// [REQ:REQ-P0-009] Test Session workflow
func TestSessionWorkflow(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	ctx := context.Background()

	// Start a session
	session := tracker.StartSession(sandboxID)
	if session.ID == "" {
		t.Error("session should have an ID")
	}
	if session.SandboxID != sandboxID {
		t.Error("session sandbox ID mismatch")
	}

	// Track a process in the session (use current PID for simplicity)
	proc, err := tracker.TrackInSession(session, os.Getpid(), "test-process")
	if err != nil {
		t.Fatalf("TrackInSession failed: %v", err)
	}

	if proc.SessionID != session.ID {
		t.Error("process should have session ID")
	}

	if len(session.Processes) != 1 {
		t.Errorf("session should have 1 process, got %d", len(session.Processes))
	}

	// End session without killing (killProcesses=false since we're tracking ourselves)
	err = tracker.EndSession(ctx, session, false)
	if err != nil {
		t.Errorf("EndSession failed: %v", err)
	}

	if session.EndedAt == nil {
		t.Error("session should have EndedAt set")
	}
}

// [REQ:REQ-P0-009] Test GetActiveCount
func TestGetActiveCount(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()

	// Initially zero
	if tracker.GetActiveCount(sandboxID) != 0 {
		t.Error("expected 0 active count initially")
	}

	// Track current process
	if _, err := tracker.Track(sandboxID, os.Getpid(), "test", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	if tracker.GetActiveCount(sandboxID) != 1 {
		t.Errorf("expected 1 active count, got %d", tracker.GetActiveCount(sandboxID))
	}

	// Track dead process
	if _, err := tracker.Track(sandboxID, 999999, "dead", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	// Still just 1 active
	if tracker.GetActiveCount(sandboxID) != 1 {
		t.Errorf("expected 1 active count (dead process not counted), got %d", tracker.GetActiveCount(sandboxID))
	}
}

// [REQ:REQ-P0-009] WaitForProcess returns the structured exit info
// recorded by the driver's wait reaper via RecordExit.
func TestWaitForProcess(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	ctx := context.Background()

	cmd := exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start process: %v", err)
	}
	pid := cmd.Process.Pid

	if _, err := tracker.Track(sandboxID, pid, "true", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	if err := cmd.Wait(); err != nil {
		t.Fatalf("wait failed: %v", err)
	}

	// Simulate the driver's wait reaper recording exit info.
	tracker.RecordExit(sandboxID, pid, ExitInfo{ExitCode: 0, StoppedAt: time.Now()})

	proc, err := tracker.WaitForProcess(ctx, sandboxID, pid, 5*time.Second)
	if err != nil {
		t.Errorf("WaitForProcess failed: %v", err)
	}
	if proc.StoppedAt == nil {
		t.Error("process should have StoppedAt set")
	}
	if proc.ExitCode == nil {
		t.Error("process should have ExitCode set")
	}
	if info := tracker.GetExitInfo(sandboxID, pid); info == nil || info.ExitCode != 0 {
		t.Errorf("GetExitInfo: want exitCode=0, got %v", info)
	}
}

// WaitForProcess times out when the wait reaper never records exit info.
func TestWaitForProcessTimeout(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	ctx := context.Background()

	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start process: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
	}()

	if _, err := tracker.Track(sandboxID, cmd.Process.Pid, "sleep", ""); err != nil {
		t.Fatalf("Track failed: %v", err)
	}

	_, err := tracker.WaitForProcess(ctx, sandboxID, cmd.Process.Pid, 100*time.Millisecond)
	if err == nil {
		t.Error("expected timeout error when no RecordExit happens")
	}
}

// RecordExit unblocks ExitChannel subscribers and is idempotent.
func TestRecordExit_IdempotentAndNotifies(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	pid := 12345
	if _, err := tracker.Track(sandboxID, pid, "fake", ""); err != nil {
		t.Fatalf("Track: %v", err)
	}

	exitCh := tracker.ExitChannel(sandboxID, pid)
	select {
	case <-exitCh:
		t.Fatal("ExitChannel should not be closed before RecordExit")
	default:
	}

	tracker.RecordExit(sandboxID, pid, ExitInfo{ExitCode: 7, Signal: 9, OOMKilled: true, StoppedAt: time.Now()})

	select {
	case <-exitCh:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("ExitChannel did not close after RecordExit")
	}

	info := tracker.GetExitInfo(sandboxID, pid)
	if info == nil {
		t.Fatal("GetExitInfo returned nil")
	}
	if info.ExitCode != 7 || info.Signal != 9 || !info.OOMKilled {
		t.Errorf("ExitInfo = %+v; want code=7 sig=9 oom=true", *info)
	}

	// Idempotent — second call should not panic or change state.
	tracker.RecordExit(sandboxID, pid, ExitInfo{ExitCode: 99})
	if info2 := tracker.GetExitInfo(sandboxID, pid); info2.ExitCode != 7 {
		t.Errorf("second RecordExit changed exit code; got %d", info2.ExitCode)
	}
}

// TestWaitForExit_BlocksUntilRecordExit verifies the channel semantics:
// WaitForExit must wait for RecordExit to fire and return the populated
// ExitInfo. This is the foundation that StreamProcessLogs relies on to
// stop racing fast-failing processes (the bug where bwrap chdir errors
// made `event: exit` go missing).
func TestWaitForExit_BlocksUntilRecordExit(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	pid := 24680
	if _, err := tracker.Track(sandboxID, pid, "fake", ""); err != nil {
		t.Fatalf("Track: %v", err)
	}

	// In the normal case, the wait reaper records exit a moment after
	// the process terminates. Simulate that with a short delay.
	go func() {
		time.Sleep(40 * time.Millisecond)
		tracker.RecordExit(sandboxID, pid, ExitInfo{ExitCode: 1})
	}()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	info, err := tracker.WaitForExit(ctx, sandboxID, pid)
	if err != nil {
		t.Fatalf("WaitForExit: %v", err)
	}
	if info == nil || info.ExitCode != 1 {
		t.Fatalf("WaitForExit returned %+v; want ExitCode=1", info)
	}
}

// TestWaitForExit_ReturnsImmediatelyForAlreadyExited covers the path
// where StreamProcessLogs attaches *after* the wait reaper has already
// recorded exit info — it should not block.
func TestWaitForExit_ReturnsImmediatelyForAlreadyExited(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	pid := 13579
	if _, err := tracker.Track(sandboxID, pid, "fake", ""); err != nil {
		t.Fatalf("Track: %v", err)
	}
	tracker.RecordExit(sandboxID, pid, ExitInfo{ExitCode: 42})

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()
	info, err := tracker.WaitForExit(ctx, sandboxID, pid)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("WaitForExit: %v", err)
	}
	if info == nil || info.ExitCode != 42 {
		t.Fatalf("WaitForExit returned %+v; want ExitCode=42", info)
	}
	if elapsed > 50*time.Millisecond {
		t.Errorf("WaitForExit took %v; should return ~immediately", elapsed)
	}
}

// TestWaitForExit_ContextDeadline guards against silent hangs when the
// reaper genuinely never fires — caller must see ctx.Err().
func TestWaitForExit_ContextDeadline(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	pid := 11111
	if _, err := tracker.Track(sandboxID, pid, "fake", ""); err != nil {
		t.Fatalf("Track: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()

	info, err := tracker.WaitForExit(ctx, sandboxID, pid)
	if err == nil {
		t.Fatalf("expected ctx error, got info=%+v", info)
	}
	if info != nil {
		t.Errorf("info = %+v; want nil on timeout", info)
	}
}

// TestWaitForExit_UntrackedProcess guards the not-found path.
func TestWaitForExit_UntrackedProcess(t *testing.T) {
	tracker := NewTracker(schedule.System())
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := tracker.WaitForExit(ctx, uuid.New(), 99999)
	if err == nil {
		t.Fatal("expected error for untracked PID; got nil")
	}
}

// SetStdin / WriteStdin / CloseStdin form a one-shot pipe contract.
func TestStdinPipeContract(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	pid := 22222
	if _, err := tracker.Track(sandboxID, pid, "fake", ""); err != nil {
		t.Fatalf("Track: %v", err)
	}

	// Without SetStdin, WriteStdin should fail.
	if _, err := tracker.WriteStdin(sandboxID, pid, []byte("oops")); err == nil {
		t.Error("WriteStdin without stdin pipe should fail")
	}

	r, w := io.Pipe()
	defer r.Close()
	if err := tracker.SetStdin(sandboxID, pid, w); err != nil {
		t.Fatalf("SetStdin: %v", err)
	}

	got := make(chan []byte, 1)
	go func() {
		buf, _ := io.ReadAll(r)
		got <- buf
	}()

	n, err := tracker.WriteStdin(sandboxID, pid, []byte("hello stdin"))
	if err != nil {
		t.Fatalf("WriteStdin: %v", err)
	}
	if n != len("hello stdin") {
		t.Errorf("WriteStdin n = %d; want %d", n, len("hello stdin"))
	}
	if err := tracker.CloseStdin(sandboxID, pid); err != nil {
		t.Errorf("CloseStdin: %v", err)
	}

	select {
	case payload := <-got:
		if string(payload) != "hello stdin" {
			t.Errorf("read = %q; want hello stdin", string(payload))
		}
	case <-time.After(time.Second):
		t.Fatal("io.Pipe reader didn't see write before timeout")
	}

	// CloseStdin is idempotent.
	if err := tracker.CloseStdin(sandboxID, pid); err != nil {
		t.Errorf("second CloseStdin: %v", err)
	}
}

// [REQ:REQ-P0-009] Test KillProcess returns error for unknown process
func TestKillProcessNotFound(t *testing.T) {
	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	ctx := context.Background()

	err := tracker.KillProcess(ctx, sandboxID, 999999)
	if err == nil {
		t.Error("expected error for unknown process")
	}
}
