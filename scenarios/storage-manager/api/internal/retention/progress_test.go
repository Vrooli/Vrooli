package retention

import (
	"testing"
	"time"
)

func TestProgressSeparatesIncompleteFromComplete(t *testing.T) {
	p := StartProgress()
	defer p.Close()
	p.begin("demo", "scratch", time.Now())
	first := LiveProgress()
	p.finish(Result{Incomplete: true, DurationMS: 105})
	p.begin("demo", "other", time.Now())
	p.finish(Result{DurationMS: 5})
	s := LiveProgress()
	if first.CurrentEntry != "scratch" || first.Incomplete != 0 || s.CurrentEntry != "" || s.Incomplete != 1 || s.Completed != 1 || s.SlowestMS != 105 || s.SlowestEntry != "scratch" {
		t.Fatalf("first=%+v last=%+v", first, s)
	}
	next := StartProgress()
	p.Close()
	if LiveProgress() == nil {
		t.Fatal("old completion cleared a new run")
	}
	next.Close()
	if LiveProgress() != nil {
		t.Fatal("stale progress")
	}
}
