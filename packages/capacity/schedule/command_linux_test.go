package schedule

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/platform-go"
	capacity "github.com/vrooli/vrooli/packages/capacity"
)

func unitHarness(t *testing.T, containment platform.Containment) (*harness, CommandExecutor) {
	t.Helper()
	if reason := platform.UserBusUnavailable(); reason != "" {
		t.Skip(reason)
	}
	if _, err := exec.LookPath("systemd-run"); err != nil {
		t.Skip(err)
	}
	executor := CommandExecutor{LogDir: t.TempDir(), KillGrace: time.Second, LimitGrace: 5 * time.Second, Containment: containment,
		UnitPrefix: "vrooli-test-" + NewID("q")}
	return newHarness(t, harnessOptions{Admission: &fakeAdmission{}, Executor: executor, Kinds: []string{KindCommand}, Parallel: true}), executor
}

// smallSlice is a pretend computer with 80 MB of memory and no swap.
func smallSlice(t *testing.T) string {
	t.Helper()
	slice := "vrooli-test-" + strings.ReplaceAll(NewID("small"), "-", "") + ".slice"
	manager := func(args ...string) {
		t.Helper()
		if out, err := userManager(context.Background(), args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v: %s", args, err, out)
		}
	}
	manager("set-property", "--runtime", slice, "MemoryMax=80M", "MemorySwapMax=0")
	t.Cleanup(func() { manager("stop", slice); manager("revert", slice) })
	return slice
}

func TestKernelMemoryKillIsReported(t *testing.T) {
	h, _ := unitHarness(t, platform.Containment{Slice: smallSlice(t)})
	// The shell survives its child and ends with a status of its own, as build
	// tools do: only the kernel's record says why.
	h.submit(t, commandJob("hog", `tail -c 400000000 /dev/zero | tail -c 390000000 >/dev/null; exit 3`, func(j *Job) { j.MaxAttempts = 1 }))
	h.mustTick(t)
	job := h.job(t, "hog")
	if job.State != StateFailed || job.FailureKind != FailureOutOfMemory {
		t.Fatalf("job = %s %q (%s), want out_of_memory", job.State, job.FailureKind, job.LastReason)
	}
}

func TestCommandFailuresAreTyped(t *testing.T) {
	h, _ := unitHarness(t, platform.Containment{})
	once := func(j *Job) { j.MaxAttempts = 1 }
	h.submit(t,
		commandJob("gpu", `echo "torch.OutOfMemoryError: CUDA out of memory. Tried to allocate 2.00 GiB" >&2; exit 1`, once),
		commandJob("plain", `exit 4`, once),
		// Something ended it with SIGKILL and left no evidence of memory.
		commandJob("killed", `kill -9 $$`, once),
	)
	h.mustTick(t)
	for id, want := range map[string]struct {
		kind FailureKind
		code int
	}{"gpu": {FailureOutOfGPUMemory, 1}, "plain": {FailureCommand, 4}, "killed": {FailureCommand, 137}} {
		job := h.job(t, id)
		if job.FailureKind != want.kind || job.ExitCode == nil || *job.ExitCode != want.code {
			t.Errorf("%s = %q exit %v (%s), want %q exit %d", id, job.FailureKind, job.ExitCode, job.LastReason, want.kind, want.code)
		}
	}
}

func TestCommandPeaksCoverTheWholeTree(t *testing.T) {
	h, _ := unitHarness(t, platform.Containment{})
	// Two processes hold about 100 MB each at the same time.
	hold := `python3 -c "import time; b=bytearray(100_000_000); time.sleep(2)"`
	h.submit(t, commandJob("tree", hold+` & `+hold+` & wait`))
	h.mustTick(t)
	job := h.job(t, "tree")
	if job.State != StateCompleted || job.Peak.RAMBytes < 200_000_000 || job.Peak.RAMBytes > 400_000_000 {
		t.Fatalf("job = %s peak %d (%s), want both processes counted", job.State, job.Peak.RAMBytes, job.LastReason)
	}
	if job.Peak.CPUMilli <= 0 || job.Peak.VRAMBytes != 0 {
		t.Fatalf("peak = %+v, want CPU measured and no GPU claimed", job.Peak)
	}
}

func TestTimeLimitLetsACommandSaveItsWork(t *testing.T) {
	h, _ := unitHarness(t, platform.Containment{})
	saved, ready := filepath.Join(t.TempDir(), "saved"), filepath.Join(t.TempDir(), "ready")
	h.submit(t, commandJob("train", `trap 'sleep 1.5; echo done > `+saved+`; exit 0' TERM; echo > `+ready+`; while :; do sleep 0.1; done`, func(j *Job) { j.LimitSeconds = 60 }))
	p := h.scheduler.pass(context.Background())
	eventually(t, "the command runs", func() bool { _, err := os.Stat(ready); return err == nil })
	h.clock.Advance(2 * time.Minute)
	p.started.Wait()
	if job := h.job(t, "train"); job.FailureKind != FailureTimeLimit {
		t.Fatalf("job = %s %q (%s)", job.State, job.FailureKind, job.LastReason)
	}
	if _, err := os.Stat(saved); err != nil {
		t.Fatal("it was forced to stop before it could save")
	}
}

// A runner that dies leaves its command running in a unit of its own. The next
// runner ends it before the job can start again.
func TestALostRunnersCommandIsStoppedBeforeItRunsAgain(t *testing.T) {
	h, executor := unitHarness(t, platform.Containment{})
	pidFile := filepath.Join(t.TempDir(), "pid")
	h.submit(t, commandJob("job", "true", func(j *Job) { j.Demand = capacity.Demand{RAMBytes: 1 << 20} }))
	if _, err := h.store.Lease(context.Background(), LeaseOptions{JobIDs: []string{"job"}, Owner: "dead", TTL: time.Minute}); err != nil {
		t.Fatal(err)
	}
	// A runner can start without a login shell. Use its real launch path so
	// the orphan belongs to the same user manager that will reap it.
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	unit := executor.unit("job")
	cmd := exec.Command("sh", "-c", `echo $$ > "$1"; exec sleep 600`, "orphan", pidFile)
	orphan, _, err := startObserved(context.Background(), cmd, Process{Unit: unit})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stopUnit(context.Background(), unit) })
	go func() { _ = orphan.Wait() }()
	pid := waitForPID(t, pidFile)
	h.clock.Advance(2 * time.Minute)
	if result := h.mustTick(t); result.Ran != 1 {
		t.Fatalf("tick = %+v, want the job run again", result)
	}
	if err := waitGone(pid, 2*time.Second); err != nil {
		t.Fatal(err)
	}
}
