//go:build !windows

package schedule

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	capacity "github.com/vrooli/vrooli/packages/capacity"
)

// commandHarness runs command jobs through the real CommandExecutor with a
// fake start answer.
func commandHarness(t *testing.T, admission *fakeAdmission) (*harness, CommandExecutor) {
	t.Helper()
	executor := CommandExecutor{LogDir: filepath.Join(t.TempDir(), "logs", "deferred"), KillGrace: 200 * time.Millisecond,
		Environ: func() []string { return []string{"PATH=" + os.Getenv("PATH"), "RUNNER_VAR=runner"} }}
	h := newHarness(t, harnessOptions{Policy: Policy{Mode: ModeOn}, Admission: admission, Executor: executor, Kinds: []string{KindCommand}})
	return h, executor
}

func commandJob(id, script string, mutate ...func(*Job)) Job {
	job := Job{
		ID: id, Kind: KindCommand, Owner: "test", Tier: TierBatch,
		Demand:   capacity.Demand{RAMBytes: 64 << 20},
		Estimate: Estimate{Seconds: 1},
		Command:  &Command{Argv: []string{"sh", "-c", script}, Env: map[string]string{"JOB_VAR": "job"}},
	}
	for _, apply := range mutate {
		apply(&job)
	}
	return job
}

func readLog(t *testing.T, executor CommandExecutor, id string) string {
	t.Helper()
	raw, err := os.ReadFile(executor.LogPath(id))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	return string(raw)
}

// (a) A command held with busyAhead stays queued with its reason and its
// attempts untouched, and runs once the start answer changes.
func TestCommandJobHeldBusyAheadThenRuns(t *testing.T) {
	admission := &fakeAdmission{}
	reason := "other work is expected to need vram during the run: forecast 6 GiB + this job 9 GiB exceeds 12 GiB"
	admission.push(hold("busyAhead", reason), hold("busyAhead", reason))
	h, executor := commandHarness(t, admission)
	h.submit(t, commandJob("held", "echo ran"))

	for i := 0; i < 2; i++ {
		if result := h.mustTick(t); result.Ran != 0 || result.Held != 1 {
			t.Fatalf("tick %d = %+v, want the job held", i, result)
		}
		job := h.job(t, "held")
		if job.State != StateQueued || job.Hold != "busyAhead" || job.LastReason != reason || job.Attempts != 0 {
			t.Fatalf("job = %s hold=%q reason=%q attempts=%d, want queued busyAhead with no attempt", job.State, job.Hold, job.LastReason, job.Attempts)
		}
	}
	if _, err := os.Stat(executor.LogPath("held")); !os.IsNotExist(err) {
		t.Fatalf("a held command ran (log stat err %v)", err)
	}
	if result := h.mustTick(t); result.Ran != 1 {
		t.Fatalf("tick = %+v, want the job to run when the answer changes", result)
	}
	if job := h.job(t, "held"); job.State != StateCompleted || job.Attempts != 1 || job.Hold != "" {
		t.Fatalf("job = %+v, want completed on its first attempt", job)
	}
	if log := readLog(t, executor, "held"); !strings.Contains(log, "ran\n") {
		t.Fatalf("log = %q, want the command's output", log)
	}
}

// (b) A self-admitting command is asked without admission, and the queue
// holds no lease for it while it runs.
func TestSelfAdmittingCommandIsStartedWithoutAdmission(t *testing.T) {
	broker := &fakeStartBroker{answer: capacity.Start{Run: true}, lease: &fakeCapacityLease{}}
	admission, _ := NewBrokerAdmission(broker, "")
	executor := CommandExecutor{LogDir: t.TempDir()}
	h := newHarness(t, harnessOptions{Policy: Policy{Mode: ModeOn}, Admission: admission, Executor: executor, Kinds: []string{KindCommand}})
	h.submit(t, commandJob("self", "true", func(j *Job) { j.SelfAdmits = true; j.Demand = capacity.Demand{VRAMBytes: 9 << 30} }))
	if result := h.mustTick(t); result.Ran != 1 {
		t.Fatalf("tick = %+v", result)
	}
	if len(broker.calls) != 1 || broker.calls[0].admit {
		t.Fatalf("calls = %+v, want one start question with admit=false", broker.calls)
	}
	if broker.lease.heartbeats != 0 || broker.lease.released {
		t.Fatal("the queue touched a lease for work that admits itself")
	}
}

// (c) The child sees the deferred markers; exit 0 completes, 75 waits again
// without an attempt, anything else uses an attempt.
func TestCommandExitStatuses(t *testing.T) {
	h, executor := commandHarness(t, &fakeAdmission{})
	h.submit(t,
		commandJob("ok", `echo "deferred=$`+"VROOLI_CAPACITY_DEFERRED"+` id=$`+EnvDeferredJobID+` attempt=$`+EnvDeferredAttempt+` job=$JOB_VAR runner=$RUNNER_VAR"`),
		commandJob("later", "exit 75"),
		commandJob("broken", "echo boom >&2; exit 1"),
	)
	h.mustTick(t)

	if job := h.job(t, "ok"); job.State != StateCompleted {
		t.Fatalf("ok = %s (%s)", job.State, job.LastReason)
	}
	if log := readLog(t, executor, "ok"); !strings.Contains(log, "deferred=1 id=ok attempt=1 job=job runner=runner") {
		t.Fatalf("log = %q, want the deferred markers, job id, attempt and both environments", log)
	}
	later := h.job(t, "later")
	if later.State != StateDeferred || later.Attempts != 0 || !strings.Contains(later.LastReason, "want of capacity") {
		t.Fatalf("later = %s attempts=%d reason=%q, want deferred with the attempt given back", later.State, later.Attempts, later.LastReason)
	}
	broken := h.job(t, "broken")
	if broken.State != StateDeferred || broken.Attempts != 1 || !strings.Contains(broken.LastReason, "exit status 1") {
		t.Fatalf("broken = %s attempts=%d reason=%q, want a failed attempt", broken.State, broken.Attempts, broken.LastReason)
	}
	if log := readLog(t, executor, "broken"); !strings.Contains(log, "boom") || !strings.Contains(log, "exit 1") {
		t.Fatalf("log = %q, want stderr and the exit status appended", log)
	}
}

// (d) Stopping the runner kills the command's whole process tree; the job is
// leased again after its lease expires, with its attempt counted.
func TestRunnerCancellationKillsTheTreeAndTheJobIsRequeued(t *testing.T) {
	h, executor := commandHarness(t, &fakeAdmission{})
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	// The grandchild ignores SIGTERM, so only the forced group kill stops it.
	h.submit(t, commandJob("long", `sh -c 'trap "" TERM; echo $$ > `+pidFile+`; while :; do sleep 1; done' & wait`))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := h.scheduler.Tick(ctx); done <- err }()
	grandchild := waitForPID(t, pidFile)
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the tick did not return after cancellation")
	}
	// The tree is stopped before the tick returns.
	if err := waitGone(grandchild, 100*time.Millisecond); err != nil {
		t.Fatalf("grandchild %d survived the runner: %v", grandchild, err)
	}
	job := h.job(t, "long")
	if job.State != StateRunning || job.Attempts != 1 {
		t.Fatalf("job = %s attempts=%d, want its lease left to expire", job.State, job.Attempts)
	}
	if log := readLog(t, executor, "long"); !strings.Contains(log, "stopped after") {
		t.Fatalf("log = %q, want the stop recorded", log)
	}

	h.clock.Advance(DefaultLeaseTTL + time.Second)
	// The second attempt runs a command that ends, so the test can see it finish.
	if _, err := h.store.db.Exec(`UPDATE schedule_jobs SET command = ? WHERE job_id = 'long'`, `{"argv":["true"]}`); err != nil {
		t.Fatal(err)
	}
	result := h.mustTick(t)
	if result.Recovered != 1 || result.Ran != 1 {
		t.Fatalf("tick = %+v, want the expired lease recovered and the job run again", result)
	}
	if job := h.job(t, "long"); job.State != StateCompleted || job.Attempts != 2 {
		t.Fatalf("job = %s attempts=%d, want completed on attempt 2", job.State, job.Attempts)
	}
}

func waitForPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the command never started its grandchild")
	return 0
}

// waitGone waits until pid is dead: gone, or a zombie its new parent has not
// reaped yet.
func waitGone(pid int, within time.Duration) error {
	deadline := time.Now().Add(within)
	for {
		if processDead(pid) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("process %d is still running", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func processDead(pid int) bool {
	if stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		return len(fields) > 0 && (fields[0] == "Z" || fields[0] == "X")
	} else if _, statErr := os.Stat("/proc/self/stat"); statErr == nil {
		return true
	}
	return syscall.Kill(pid, 0) == syscall.ESRCH
}
