package process

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestActivitiesKnowThisProcessAndItsWork(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("this system does not say what its processes do")
	}
	for start := time.Now(); time.Since(start) < 100*time.Millisecond; { // work enough to be counted
	}
	processes, err := Activities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	self := processes[os.Getpid()]
	if self.Parent != os.Getppid() || self.CPU <= 0 || self.Program == "" {
		t.Fatalf("this process = %+v, want parent %d and some work", self, os.Getppid())
	}
}

func TestOwnerIsTheNearestKnownParent(t *testing.T) {
	processes := map[int]Activity{10: {PID: 10, Parent: 1}, 11: {PID: 11, Parent: 10}, 12: {PID: 12, Parent: 11}, 20: {PID: 20, Parent: 21}, 21: {PID: 21, Parent: 20}}
	roots := map[int]string{10: "notes", 11: "reader"}
	for pid, want := range map[int]string{10: "notes", 11: "reader", 12: "reader", 20: "", 99: ""} {
		if got := Owner(processes, roots, pid); got != want {
			t.Errorf("Owner(%d) = %q, want %q", pid, got, want)
		}
	}
}

func TestParseWhatPSPrints(t *testing.T) {
	processes := parsePS("  42     1   1:02.50 /Applications/Some App.app/Contents/MacOS/Some App\n  43    42 1-02:03:04 ps\nbroken\n")
	if got := processes[42]; got.Parent != 1 || got.CPU != 62500*time.Millisecond || got.Program != "Some App" {
		t.Errorf("process 42 = %+v", got)
	}
	if got := processes[43].CPU; got != 26*time.Hour+3*time.Minute+4*time.Second {
		t.Errorf("process 43 worked %s", got)
	}
}
