package hostinventory

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// statLine builds the aggregate cpu line: user nice system idle iowait irq softirq steal.
func statLine(user, nice, system, idle, iowait, irq, softirq, steal uint64) []byte {
	return []byte(fmt.Sprintf("cpu  %d %d %d %d %d %d %d %d 0 0\ncpu0 1 1 1 1 1 1 1 1 0 0\nintr 1\n", user, nice, system, idle, iowait, irq, softirq, steal))
}

// sequenceFiles serves one /proc/stat reading per call, in order.
type sequenceFiles struct {
	readings [][]byte
	calls    int
}

func (s *sequenceFiles) ReadFile(name string) ([]byte, error) {
	if name != "/proc/stat" {
		return nil, fmt.Errorf("unexpected read %s", name)
	}
	if s.calls >= len(s.readings) {
		return nil, fmt.Errorf("no more readings")
	}
	s.calls++
	return s.readings[s.calls-1], nil
}

type fixedClock struct{ now time.Time }

func (c *fixedClock) Now() time.Time { return c.now }

func measure(t *testing.T, first, second []byte) (CPUUtilization, error) {
	t.Helper()
	files := &sequenceFiles{readings: [][]byte{first, second}}
	clk := &fixedClock{now: time.Date(2026, 11, 22, 4, 0, 0, 0, time.UTC)}
	var slept time.Duration
	sampler := CPUSampler{Files: files, Clock: clk, Window: 100 * time.Millisecond, Sleep: func(_ context.Context, d time.Duration) error {
		slept += d
		clk.now = clk.now.Add(d)
		return nil
	}}
	sample := sampler.Begin()
	u, err := sample.Finish(context.Background())
	if err == nil && slept != 100*time.Millisecond {
		t.Fatalf("sampler slept %v, want the full 100ms window when no other work elapsed", slept)
	}
	return u, err
}

// The host the defect was measured on: load average 75-100 on 32 cores while
// the CPUs were mostly idle and 67% of time was iowait. Utilization must read
// busy ~20%, with the iowait reported but not counted as busy.
func TestCPUUtilizationDoesNotCountIOWaitAsBusy(t *testing.T) {
	// Over the window: 12% user, 8% system, 13% idle, 67% iowait.
	first := statLine(1000, 0, 500, 2000, 3000, 0, 0, 0)
	second := statLine(1000+1200, 0, 500+800, 2000+1300, 3000+6700, 0, 0, 0)
	u, err := measure(t, first, second)
	if err != nil {
		t.Fatal(err)
	}
	if u.Busy < 0.199 || u.Busy > 0.201 {
		t.Fatalf("busy = %.3f, want 0.200 (user+system only)", u.Busy)
	}
	if u.IOWait < 0.669 || u.IOWait > 0.671 {
		t.Fatalf("iowait = %.3f, want 0.670", u.IOWait)
	}
	if u.WindowMS != 100 || u.Source == "" {
		t.Fatalf("provenance missing: %+v", u)
	}
}

func TestCPUUtilizationCountsKernelInterruptAndStealButNotGuestTwice(t *testing.T) {
	first := statLine(0, 0, 0, 0, 0, 0, 0, 0)
	// user 10, nice 10, system 10, irq 10, softirq 10, steal 10 = 60 busy; idle 40.
	second := statLine(10, 10, 10, 40, 0, 10, 10, 10)
	u, err := measure(t, first, second)
	if err != nil {
		t.Fatal(err)
	}
	if u.Busy < 0.599 || u.Busy > 0.601 {
		t.Fatalf("busy = %.3f, want 0.600", u.Busy)
	}
}

func TestCPUUtilizationReportsUnmeasurableInputsInsteadOfZero(t *testing.T) {
	same := statLine(5, 0, 5, 5, 0, 0, 0, 0)
	if _, err := measure(t, same, same); err == nil {
		t.Fatal("counters that did not advance must be unmeasured, not 0% busy")
	}
	if _, err := measure(t, statLine(10, 0, 10, 10, 0, 0, 0, 0), statLine(1, 0, 1, 1, 0, 0, 0, 0)); err == nil {
		t.Fatal("counters that went backwards must be unmeasured")
	}
	if _, err := measure(t, []byte("intr 1\n"), []byte("intr 1\n")); err == nil {
		t.Fatal("a /proc/stat without a cpu line must be unmeasured")
	}
}

// Time already spent on other probes counts toward the window, so a snapshot
// that was slow anyway pays nothing extra.
func TestCPUSamplerOnlyWaitsForTheRestOfTheWindow(t *testing.T) {
	files := &sequenceFiles{readings: [][]byte{statLine(0, 0, 0, 0, 0, 0, 0, 0), statLine(10, 0, 0, 90, 0, 0, 0, 0)}}
	clk := &fixedClock{now: time.Date(2026, 11, 22, 4, 0, 0, 0, time.UTC)}
	slept := time.Duration(-1)
	sampler := CPUSampler{Files: files, Clock: clk, Window: 100 * time.Millisecond, Sleep: func(_ context.Context, d time.Duration) error { slept = d; return nil }}
	sample := sampler.Begin()
	clk.now = clk.now.Add(250 * time.Millisecond) // other probes took longer than the window
	if _, err := sample.Finish(context.Background()); err != nil {
		t.Fatal(err)
	}
	if slept != -1 {
		t.Fatalf("sampler slept %v although the window had already elapsed", slept)
	}
}
