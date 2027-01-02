package rental

import (
	"strings"
	"testing"
	"time"
)

// A package that did not arrive is asked for again, by itself, while there is still time to set System Monitor up. A paid server does
// not wait for its end because one transfer failed. Where it can't arrive, a
// computer rented only for tasks ends early, and a person's own stays.
func TestAPackageThatDidNotArriveIsSentAgain(t *testing.T) { // [REQ:COMPUTEM-P0-002]
	start := func(t *testing.T, undelivered int) (*world, *Operation) {
		w := newWorld(t)
		w.Tasks, w.setup.is = &fakeTasks{tasks: []Task{{ID: "a", Title: "Render"}}}, Program{State: ProgramDone}
		w.bridge.undelivered = undelivered
		op, _ := w.do(rentForTasks(smallOffer, 4*time.Hour, nil, "a"))
		return w, op
	}

	t.Run("it arrives the second time", func(t *testing.T) {
		w, op := start(t, 1)
		w.pass(monitorSetup + 5*time.Minute)
		w.want(op.RentalID, On)
		if w.bridge.starts != 2 || !w.bridge.asked.Rented || !w.bridge.asked.AppsOnly {
			t.Fatalf("joined %d times, asking %+v", w.bridge.starts, w.bridge.asked)
		}
		if len(w.setup.asked) == 0 {
			t.Fatal("System Monitor was never started")
		}
		if got, _ := w.Operation(t.Context(), person, op.ID); got.Code != "" {
			t.Fatalf("%v %q", got.State, got.Code)
		}
	})

	t.Run("it never arrives", func(t *testing.T) {
		w, op := start(t, 1000)
		w.pass(monitorSetup - 3*time.Minute)
		w.want(op.RentalID, On)
		w.Engine = w.restart(w.DB)
		w.pass(15 * time.Minute)
		r := w.want(op.RentalID, Ended)
		if r.EndedBy != ByNoTasks || len(w.setup.asked) != 0 {
			t.Fatalf("ended by %q, started %v", r.EndedBy, w.setup.asked)
		}
		if w.bridge.starts < 3 || w.bridge.starts > 8 {
			t.Fatalf("joined %d times", w.bridge.starts)
		}
		if got, _ := w.Operation(t.Context(), person, op.ID); got.Code != "took_no_tasks" || !strings.Contains(got.Detail, "did not arrive") {
			t.Fatalf("%v %q %q", got.State, got.Code, got.Detail)
		}
	})

	t.Run("for a person", func(t *testing.T) {
		w := newWorld(t)
		w.bridge.undelivered = 1000
		op, _ := w.do(rentFor(smallOffer, 4*time.Hour))
		w.pass(monitorSetup + 5*time.Minute)
		sent := w.bridge.starts
		w.pass(time.Hour)
		w.want(op.RentalID, On)
		if sent < 3 || w.bridge.starts != sent {
			t.Fatalf("joined %d times, then %d", sent, w.bridge.starts)
		}
	})
}
