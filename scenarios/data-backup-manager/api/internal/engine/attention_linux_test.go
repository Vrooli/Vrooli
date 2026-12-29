package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"data-backup-manager/internal/failures"
	"data-backup-manager/internal/makeway"
)

// standIn is a resource-kopia that runs script.
func standIn(t *testing.T, script string) ExecRunner {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "resource-kopia")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	return ExecRunner{Binary: binary}
}

var hasty = Patience{Quiet: 400 * time.Millisecond, Blocked: time.Minute}

func TestADiskThatNoLongerAnswersIsBusyAndNotDamaged(t *testing.T) {
	r := standIn(t, "exec sleep 60\n")
	began := time.Now()
	_, err := r.run(WithPatience(t.Context(), hasty), []string{"repo", "stats"})
	if err == nil || time.Since(began) > 10*time.Second {
		t.Fatalf("err=%v after %s", err, time.Since(began))
	}
	if cause := failures.Classify(err); cause.Code != failures.DestinationBusy {
		t.Fatalf("cause = %+v for %v", cause, err)
	}
}

// Another program may hold the lock for days. Its waiter looks at the clock and
// at the lock again and again, which is not getting on.
func TestACommandThatOnlyWaitsForALockIsEnded(t *testing.T) {
	lock, err := os.Create(filepath.Join(t.TempDir(), "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	_, err = asCommand(t, "lock", lock.Name()).run(WithPatience(t.Context(), Patience{Quiet: 2 * time.Second, Blocked: time.Minute}), nil)
	if !failures.TooSlow(err) || time.Since(began) > 20*time.Second {
		t.Fatalf("err=%v after %s", err, time.Since(began))
	}
}

// How long a command lasts that never ends by itself, under the patience every
// look at a repository gets.
func TestHowLongACommandMayGetNowhere(t *testing.T) {
	for name, c := range map[string]struct {
		does func(after time.Duration) (activity, bool)
		ends time.Duration // Zero is never.
	}{
		"it reads from a slow disk": {does: func(after time.Duration) (activity, bool) {
			return activity{processes: 1, fetched: uint64(after / time.Minute)}, true
		}},
		"it waits for a lock and looks at it every second": {ends: 10 * time.Minute, does: func(after time.Duration) (activity, bool) {
			return activity{processes: 1, read: uint64(after / time.Second * 20), computed: after / 1000}, true
		}},
		"others keep the disk busy for half an hour": {does: func(after time.Duration) (activity, bool) {
			return activity{processes: 1, fetched: uint64(after / (30 * time.Minute)), onDisk: true}, true
		}},
		"the disk never answers again": {ends: time.Hour, does: func(time.Duration) (activity, bool) {
			return activity{processes: 1, onDisk: true}, true
		}},
		"it gets the disk, and then waits for a lock": {ends: 40 * time.Minute, does: func(after time.Duration) (activity, bool) {
			return activity{processes: 1, onDisk: after < 30*time.Minute}, true
		}},
		"it can't be seen": {ends: time.Hour, does: func(time.Duration) (activity, bool) { return activity{}, false }},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, limit := context.WithTimeoutCause(t.Context(), 24*time.Hour, nil)
				defer limit()
				ctx, a := attend(ctx)
				defer a.end()
				began := time.Now()
				a.watching.Go(func() { a.watch(ForALook, func() (activity, bool) { return c.does(time.Since(began)) }) })
				<-ctx.Done()
				lasted := time.Since(began)
				if want := cmp.Or(c.ends, 24*time.Hour); lasted < want-time.Minute || lasted > want+time.Minute {
					t.Fatalf("it lasted %s, want about %s", lasted, want)
				}
				if !failures.TooSlow(context.Cause(ctx)) {
					t.Fatalf("cause = %v", context.Cause(ctx))
				}
			})
		})
	}
}

func TestAProcessThatWaitsForTheDiskIsSeenToWait(t *testing.T) {
	cmd := asCommand(t, "disk", "20s").command(t.Context(), "x")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Cancel(); _ = cmd.Wait() }()
	// Starting reads from the disk as well, but not for this long.
	for inARow, deadline := 0, time.Now().Add(15*time.Second); inARow < 10; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it was not seen to wait")
		}
		if now, seen := processActivity(cmd.Process.Pid); seen && now.onDisk {
			inARow++
		} else {
			inARow = 0
		}
	}
}

// asCommand is a resource-kopia that runs TestAsCommand of this program.
func asCommand(t *testing.T, waitsFor, how string) ExecRunner {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBM_TEST_WAITS_FOR", waitsFor)
	t.Setenv("DBM_TEST_HOW", how)
	return standIn(t, "exec '"+self+"' -test.run='^TestAsCommand$'\n")
}

func TestAsCommand(t *testing.T) {
	how := os.Getenv("DBM_TEST_HOW")
	switch os.Getenv("DBM_TEST_WAITS_FOR") {
	case "lock":
		lock, err := os.Open(how)
		if err != nil {
			t.Fatal(err)
		}
		for syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			time.Sleep(100 * time.Millisecond)
		}
	case "disk":
		// The kernel shows a thread that waits for its vfork child as it shows
		// one that waits for storage: in a sleep that nothing interrupts.
		held, err := time.ParseDuration(how)
		if err != nil {
			t.Fatal(err)
		}
		sleep := syscall.NsecToTimespec(int64(held))
		runtime.LockOSThread()
		child, _, failed := syscall.RawSyscall(syscall.SYS_CLONE, syscall.CLONE_VFORK|uintptr(syscall.SIGCHLD), 0, 0)
		if failed != 0 {
			t.Fatal(failed)
		}
		if child == 0 {
			_, _, _ = syscall.RawSyscall(syscall.SYS_NANOSLEEP, uintptr(unsafe.Pointer(&sleep)), 0, 0)
			_, _, _ = syscall.RawSyscall(syscall.SYS_EXIT, 0, 0, 0)
		}
		fmt.Println("read")
	default:
		t.Skip("only a command of the tests above")
	}
}

func TestACommandEndsForABackupAndSaysSo(t *testing.T) {
	r := standIn(t, "exec sleep 60\n")
	disks := makeway.New()
	ctx, end := disks.Background(t.Context(), "usb")
	defer end()
	ended := make(chan error, 1)
	go func() { _, err := r.run(ctx, []string{"snapshot", "restore"}); ended <- err }()
	time.Sleep(100 * time.Millisecond)
	defer disks.Backup("usb")()
	select {
	case err := <-ended:
		if !errors.Is(err, makeway.ErrGaveWay) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it went on during the backup")
	}
}

func TestResourceKopiaNeverHoldsACommandForItsOwnRebuild(t *testing.T) {
	t.Setenv(latencyBound, "0")
	out, err := standIn(t, "echo \"$"+latencyBound+"\"\n").run(t.Context(), nil)
	if err != nil || strings.TrimSpace(string(out)) != "1" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestTheReasonOfAFailureSurvivesLongProgress(t *testing.T) {
	_, err := standIn(t, "i=0\nwhile [ $i -lt 3000 ]; do echo \"hashing file $i of many\" >&2; i=$((i+1)); done\necho 'the real reason' >&2\nexit 3\n").run(t.Context(), nil)
	if err == nil || !strings.HasSuffix(strings.TrimSpace(err.Error()), "the real reason") || len(err.Error()) > 3*edgeBytes {
		t.Fatalf("error of %d bytes", len(err.Error()))
	}
}

func TestRepoStatusEndedByItsOwnLimitIsSlowness(t *testing.T) {
	k := &KopiaCLI{Runner: runnerFunc(func(...string) ([]byte, error) {
		return nil, errors.New("resource-kopia [repo status]: exit status 1: Error: kopia repository status --json: signal: killed")
	})}
	if _, err := k.RepoStatus(t.Context(), "elements"); !failures.TooSlow(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestRegisteredPathComesFromResourceKopiasList(t *testing.T) {
	k := &KopiaCLI{Runner: runnerFunc(func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") != "repo list --json" {
			t.Fatalf("args = %v", args)
		}
		return []byte(`[{"name":"cloud","backend":"s3"},{"name":"usb","backend":"filesystem","path":"/mnt/usb/store"},{"name":"moved","backend":"filesystem","path":"/mnt/usb/moved","reconnect":true}]`), nil
	})}
	for name, want := range map[string]string{"usb": "/mnt/usb/store", "cloud": "", "other": "", "moved": ""} {
		if got, err := k.RepoRegisteredPath(t.Context(), name); err != nil || got != want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

type runnerFunc func(...string) ([]byte, error)

func (f runnerFunc) Run(_ context.Context, args ...string) ([]byte, error) { return f(args...) }

func TestActivityCountsWhatIsReadAndNotWhatAWaiterNeeds(t *testing.T) {
	quiet := 10 * time.Minute
	before := activity{processes: 1, fetched: 10, read: 10, computed: time.Second}
	for name, c := range map[string]struct {
		change func(*activity)
		moved  bool
	}{
		"nothing":                         {func(*activity) {}, false},
		"a waiter's own reads":            {func(a *activity) { a.read += 20_000 }, false},
		"a waiter's own processor time":   {func(a *activity) { a.computed += time.Second }, false},
		"one block from the disk":         {func(a *activity) { a.fetched += 4096 }, true},
		"much from memory or the network": {func(a *activity) { a.read += 2 << 20 }, true},
		"an index is put together":        {func(a *activity) { a.computed += time.Minute }, true},
		"the next process":                {func(a *activity) { a.processes = 2 }, true},
	} {
		now := before
		c.change(&now)
		if got := now.since(before, quiet); got != c.moved {
			t.Errorf("%s: moved = %v", name, got)
		}
	}
}
