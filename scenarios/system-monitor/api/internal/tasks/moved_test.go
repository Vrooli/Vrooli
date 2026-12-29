package tasks_test

import (
	"errors"
	"testing"
	"time"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

// smaller rents a second computer that takes over from the first.
func (w *world) smaller() *computer {
	next := w.add("small", false)
	w.compute.computers = append(w.compute.computers, &computersv1.Computer{Id: "rental:2", Name: "Small box", NodeId: "small", Tenure: computersv1.Tenure_TENURE_UNTIL, HasSystemMonitor: true, State: computersv1.ComputerState_COMPUTER_STATE_ON})
	w.compute.computers[0].State, w.compute.computers[0].MovedToId = computersv1.ComputerState_COMPUTER_STATE_ENDING, "rental:2"
	return next
}

// gone takes the first computer away for good.
func (w *world) gone() {
	w.computers["cloud"].node.Online = false
	w.compute.computers = w.compute.computers[1:]
	w.compute.ended = map[string]computersv1.ComputerState{"rental:1": computersv1.ComputerState_COMPUTER_STATE_ENDED}
	w.compute.movedTo = map[string]string{"rental:1": "rental:2"}
}

func TestTasksFollowToTheComputerThatTookOver(t *testing.T) {
	w := onRental(t)
	cloud := w.computers["cloud"]
	// This computer has room too, and nobody chose it.
	w.computers["here"].memory, w.computers["here"].free = 32*gib, 32*gib
	due := w.now.Add(time.Hour)
	busy := w.plan("busy", "rental:1", command(now()))
	w.starts(busy)
	later, every := w.plan("later", "rental:1", command(when(due))), w.plan("every", "rental:1", everyDay(due))
	small := w.smaller()
	w.follow()
	for _, id := range []string{later.Id, every.Id} {
		if got := w.state(id, planned); got.ComputerId != "rental:2" || !got.StartsAt.AsTime().Equal(due) {
			t.Errorf("it is on %s at %v, want the computer that took over, at %v", got.ComputerId, got.StartsAt.AsTime(), due)
		}
	}
	if got := w.state(busy.Id, running); got.ComputerId != "rental:1" || len(cloud.left()) != 1 {
		t.Errorf("it is on %s and %v is left, want it to go on until the server ends", got.ComputerId, cloud.left())
	}

	w.gone()
	w.follow()
	w.turn()
	if got := w.state(busy.Id, planned); got.ComputerId != "rental:2" {
		t.Errorf("it starts over on %s", got.ComputerId)
	}
	w.now = due
	if ran := small.work(w.now, nil); len(ran) != 3 {
		t.Errorf("%v ran, want all three once", ran)
	}
	w.turn()
	w.state(busy.Id, done)
	w.state(later.Id, done)
}

func TestTasksFollowWhenTheOldComputerSaysNothing(t *testing.T) {
	w := onRental(t)
	due := w.now.Add(24 * time.Hour)
	later, off := w.plan("later", "rental:1", command(when(due))), w.plan("off", "rental:1", command(when(due)))
	small := w.smaller()
	w.computers["cloud"].node.Online = false
	w.must(&tasksv1.UpdateTaskRequest{Id: off.Id, Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}})
	w.follow()
	if len(small.left()) != 0 {
		t.Fatalf("%v is planned twice: the old computer still has it", small.left())
	}
	w.gone()
	w.compute.mute = errors.New("Compute Manager is off")
	w.follow()
	if got := w.get(later.Id); got.ComputerId != "rental:1" {
		t.Fatalf("it went to %q before anybody said where", got.ComputerId)
	}
	w.compute.mute = nil
	w.follow()
	if got := w.state(later.Id, planned); got.ComputerId != "rental:2" || !got.StartsAt.AsTime().Equal(due) || len(small.left()) != 1 {
		t.Errorf("it is on %s at %v, and %v waits there", got.ComputerId, got.StartsAt.AsTime(), small.left())
	}
}

// The computer that took over can be gone as well before anything went there.
func TestATaskWaitsWhenTheComputerThatTookOverIsGone(t *testing.T) {
	w := onRental(t)
	busy := w.plan("busy", "rental:1", command(now()))
	w.starts(busy)
	w.smaller()
	w.gone()
	w.compute.computers = nil
	w.compute.ended["rental:2"] = computersv1.ComputerState_COMPUTER_STATE_ENDED
	w.follow()
	if got := w.state(busy.Id, needsComputer); got.ComputerId != "" {
		t.Errorf("it is on %s", got.ComputerId)
	}
}

// Cancelling reached the old computer only after another took over from it.
func TestWhatWasCancelledDoesNotFollow(t *testing.T) {
	w := onRental(t)
	off := w.plan("off", "rental:1", command(when(w.now.Add(time.Hour))))
	w.computers["cloud"].node.Online = false
	w.must(&tasksv1.UpdateTaskRequest{Id: off.Id, Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}})
	small := w.smaller()
	w.computers["cloud"].node.Online = true
	w.follow()
	if left := append(small.left(), w.computers["cloud"].left()...); len(left) != 0 {
		t.Errorf("%v would still run", left)
	}
}
