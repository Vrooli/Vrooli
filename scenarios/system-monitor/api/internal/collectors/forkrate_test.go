package collectors

import (
	"testing"
	"time"
)

func TestForkRateTrackerNeedsTwoSamples(t *testing.T) {
	var tracker forkRateTracker
	base := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)

	if _, ok := tracker.observe(1000, base); ok {
		t.Fatal("first sample reported a rate; there is no interval to divide by yet")
	}
	rate, ok := tracker.observe(1600, base.Add(2*time.Second))
	if !ok {
		t.Fatal("second sample did not produce a rate")
	}
	if rate != 300 {
		t.Fatalf("rate=%v, want 300", rate)
	}
}

// A counter that goes backwards means the host rebooted. Reporting the wrapped
// delta would invent an enormous spike out of a reboot.
func TestForkRateTrackerRejectsCounterReset(t *testing.T) {
	var tracker forkRateTracker
	base := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	tracker.observe(9_000_000, base)
	if _, ok := tracker.observe(12, base.Add(time.Second)); ok {
		t.Fatal("counter reset reported a rate")
	}
	// The reset sample becomes the new baseline rather than being discarded.
	rate, ok := tracker.observe(112, base.Add(2*time.Second))
	if !ok || rate != 100 {
		t.Fatalf("rate=%v ok=%v, want 100 and true after re-baselining", rate, ok)
	}
}

func TestForkRateTrackerIgnoresZeroInterval(t *testing.T) {
	var tracker forkRateTracker
	base := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	tracker.observe(10, base)
	if _, ok := tracker.observe(20, base); ok {
		t.Fatal("zero elapsed time produced a rate instead of being skipped")
	}
}

// The first cycle must be explicitly pending, never a silent zero: "0 forks/sec"
// and "no rate yet" are opposite diagnoses during an incident.
func TestForkRateValuesMarksFirstCyclePending(t *testing.T) {
	var tracker forkRateTracker
	base := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	reading := forkRateReading{total: 500, supported: true, provenance: "test"}

	first := forkRateValues(&tracker, reading, base)
	if first["fork_rate_pending"] != true || first["fork_rate_primed"] != false {
		t.Fatalf("first cycle not marked pending: %v", first)
	}
	if first["fork_rate_status"] != "measured" {
		t.Fatalf("status=%v, want measured", first["fork_rate_status"])
	}

	second := forkRateValues(&tracker, forkRateReading{total: 1500, supported: true, provenance: "test"}, base.Add(time.Second))
	if second["fork_rate_pending"] != false || second["fork_rate_primed"] != true {
		t.Fatalf("second cycle still pending: %v", second)
	}
	if second["forks_per_second"] != float64(1000) {
		t.Fatalf("forks_per_second=%v, want 1000", second["forks_per_second"])
	}
}

func TestForkRateValuesReportsUnsupported(t *testing.T) {
	var tracker forkRateTracker
	values := forkRateValues(&tracker, forkRateUnsupported("no counter here"), time.Now())
	if values["fork_rate_status"] != "unsupported" {
		t.Fatalf("status=%v, want unsupported", values["fork_rate_status"])
	}
	if _, present := values["forks_per_second"]; present {
		t.Fatal("unsupported reading emitted a rate value; absence must not read as zero")
	}
}

func TestCounterRateTrackerTracksNamedCountersAndResetsHonestly(t *testing.T) {
	tracker := newCounterRateTracker()
	t0 := time.Unix(100, 0)
	if _, ok := tracker.observe("pswpin", 10, t0); ok {
		t.Fatal("first sample must be pending")
	}
	if _, ok := tracker.observe("pswpout", 20, t0); ok {
		t.Fatal("each counter must have its own first sample")
	}
	rate, ok := tracker.observe("pswpin", 16, t0.Add(2*time.Second))
	if !ok || rate != 3 {
		t.Fatalf("rate = %v, ok = %v, want 3 true", rate, ok)
	}
	if _, ok := tracker.observe("pswpin", 1, t0.Add(3*time.Second)); ok {
		t.Fatal("decreasing counter must be pending")
	}
	if _, ok := tracker.observe("pswpout", 21, t0); ok {
		t.Fatal("zero interval must be pending")
	}
}

func TestCounterRateTrackerTracksGaugeDecreases(t *testing.T) {
	tracker := newCounterRateTracker()
	t0 := time.Unix(100, 0)
	if _, ok := tracker.observeGauge("tcp:time_wait", 100, t0); ok {
		t.Fatal("first gauge sample must be pending")
	}
	rate, ok := tracker.observeGauge("tcp:time_wait", 40, t0.Add(2*time.Second))
	if !ok || rate != -30 {
		t.Fatalf("rate = %v, ok = %v, want -30 true", rate, ok)
	}
}

func TestCounterRateTrackerDoesNotBridgeLongCollectionGap(t *testing.T) {
	tracker := newCounterRateTracker()
	t0 := time.Unix(100, 0)
	if _, ok := tracker.observeGaugeWithin("tcp:established", 10, t0, 20*time.Second); ok {
		t.Fatal("first gauge sample must be pending")
	}
	if _, ok := tracker.observeGaugeWithin("tcp:established", 40, t0.Add(21*time.Second), 20*time.Second); ok {
		t.Fatal("long collector gap was reported as a current rate")
	}
	rate, ok := tracker.observeGaugeWithin("tcp:established", 42, t0.Add(22*time.Second), 20*time.Second)
	if !ok || rate != 2 {
		t.Fatalf("rate after re-baseline = %v, ok=%v; want 2 and true", rate, ok)
	}

	if _, ok := tracker.observeWithin("interface:rx", 100, t0, 20*time.Second); ok {
		t.Fatal("first counter sample must be pending")
	}
	if _, ok := tracker.observeWithin("interface:rx", 900, t0.Add(21*time.Second), 20*time.Second); ok {
		t.Fatal("long counter gap was reported as a current rate")
	}
	rate, ok = tracker.observeWithin("interface:rx", 920, t0.Add(22*time.Second), 20*time.Second)
	if !ok || rate != 20 {
		t.Fatalf("counter rate after re-baseline = %v, ok=%v; want 20 and true", rate, ok)
	}
}

func TestCounterRateTrackerAcceptsExactGapLimitAndRejectsOneNanosecondOver(t *testing.T) {
	tracker := newCounterRateTracker()
	t0 := time.Unix(100, 0)
	limit := 20 * time.Second
	tracker.observeGaugeWithin("tcp:time_wait", 10, t0, limit)
	if _, ok := tracker.observeGaugeWithin("tcp:time_wait", 12, t0.Add(limit), limit); !ok {
		t.Fatal("sample exactly at freshness boundary should be measured")
	}
	if _, ok := tracker.observeGaugeWithin("tcp:time_wait", 14, t0.Add(2*limit+time.Nanosecond), limit); ok {
		t.Fatal("sample one nanosecond beyond freshness boundary should re-baseline")
	}
}

func TestCounterRateValuesOmitsUnmeasuredRate(t *testing.T) {
	tracker := newCounterRateTracker()
	values := counterRateValues(tracker, "pgmajfault", 4, time.Unix(1, 0))
	if _, ok := values["pgmajfault_per_second"]; ok {
		t.Fatal("first sample must not emit a numeric rate")
	}
	if values["pgmajfault_rate_status"] != "not_yet_sampled" {
		t.Fatalf("status = %#v, want not_yet_sampled", values["pgmajfault_rate_status"])
	}
	if values["pgmajfault_rate_pending"] != true {
		t.Fatalf("pending = %#v, want true", values["pgmajfault_rate_pending"])
	}
	second := counterRateValues(tracker, "pgmajfault", 8, time.Unix(3, 0))
	if second["pgmajfault_rate_status"] != "measured" {
		t.Fatalf("second status = %#v, want measured", second["pgmajfault_rate_status"])
	}
}
