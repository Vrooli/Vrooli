//go:build !windows

package process

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	platform "github.com/vrooli/platform-go"
)

func TestATestCannotStopWhatItDidNotStart(t *testing.T) {
	// The parent of this test program is alive and was not started by it.
	stranger := os.Getppid()
	group, err := syscall.Getpgid(stranger)
	if err != nil {
		t.Fatal(err)
	}
	for name, stop := range map[string]func() error{
		"one":            func() error { return Stop(stranger, false) },
		"one, for sure":  func() error { return Stop(stranger, true) },
		"by signal":      func() error { return Signal(stranger, syscall.SIGTERM) },
		"its group":      func() error { return StopGroup(group, true) },
		"the test's own": func() error { return Stop(os.Getpid(), true) },
	} {
		if err := stop(); !errors.Is(err, ErrNotStartedByTest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if handle, err := OpenHandle(stranger); err == nil {
		defer handle.Close()
		if err := handle.Signal(true); !errors.Is(err, ErrNotStartedByTest) {
			t.Errorf("by its handle: %v", err)
		}
	}
	if !IsPIDRunning(stranger) {
		t.Fatal("the stranger was stopped")
	}
}

func TestATestStopsWhatItStarted(t *testing.T) {
	child := exec.Command("sleep", "60")
	if err := platform.ConfigureCommand(child, platform.ProcessOptions{Detached: true}); err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if err := StopGroup(child.Process.Pid, true); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()

	// Its own parent is gone, so only its environment still says whose it is.
	said, err := exec.Command("sh", "-c", "sleep 60 >/dev/null 2>&1 & echo $!").Output()
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := strconv.Atoi(strings.TrimSpace(string(said)))
	if err != nil {
		t.Fatal(err)
	}
	if err := Stop(orphan, true); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); IsPIDRunning(orphan); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it still runs")
		}
	}
}

func TestAnEndedServiceIsNotLeftAsADeadChild(t *testing.T) {
	service := exec.Command("true")
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	pid := service.Process.Pid
	Collect(service)
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it is still in the list of processes")
		}
	}
}
