package tasks_test

import (
	"context"
	"strings"
	"testing"
	"time"

	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

func moveTo(id, computer string) *tasksv1.UpdateTaskRequest {
	return &tasksv1.UpdateTaskRequest{Id: id, Action: &tasksv1.UpdateTaskRequest_Move{Move: &tasksv1.MoveTo{ComputerId: computer}}}
}

// runningOn plans a task on a computer and lets it start there.
func (w *world) runningOn(computerID string, spec *tasksv1.TaskSpec) (*tasksv1.Task, string) {
	w.t.Helper()
	task := w.plan("run "+computerID, "node:"+computerID, spec)
	c := w.computers[computerID]
	c.begin(w.now)
	w.turn()
	w.state(task.Id, running)
	for id := range c.jobs {
		return task, id
	}
	w.t.Fatal("nothing was sent")
	return nil, ""
}

// A person moves a running task off a computer that does not answer. It starts
// over elsewhere, and the old run is ended when that computer answers again,
// also after System Monitor was restarted meanwhile.
func TestARunningTaskStartsOverOffAComputerThatDoesNotAnswer(t *testing.T) { // [REQ:MONITOR-TASKS-001]
	w := newWorld(t, "far", "near")
	far, near := w.computers["far"], w.computers["near"]
	task, old := w.runningOn("far", command(now()))
	far.node.Online = false

	got := w.must(moveTo(task.Id, "node:near"))
	if got.ComputerId != "node:near" || len(near.jobs) != 1 {
		t.Fatalf("on %s, near was sent %d", got.ComputerId, len(near.jobs))
	}
	if !strings.Contains(got.HoldDetail, "far") {
		t.Errorf("it does not say what becomes of the old run: %q", got.HoldDetail)
	}
	w.restart()
	w.turn()
	w.turn()
	if state := far.jobs[old].State; state != "running" {
		t.Fatalf("the old run = %s while its computer cannot be told", state)
	}
	far.node.Online = true
	w.turn()
	w.turn()
	if state := far.jobs[old].State; state != "canceled" {
		t.Fatalf("the old run = %s once its computer answers", state)
	}
	if len(far.jobs) != 1 || len(near.jobs) != 1 {
		t.Fatalf("sent %d times to far and %d to near", len(far.jobs), len(near.jobs))
	}
	near.work(w.now, nil)
	w.turn()
	over := w.state(task.Id, done)
	if over.ComputerId != "node:near" || over.PastRuns != 1 {
		t.Fatalf("on %s with %d finished runs, want one", over.ComputerId, over.PastRuns)
	}
}

// The old run may have finished while nobody could see it. That is said, and
// its result is not counted a second time.
func TestAnOldRunThatFinishedMeanwhileIsSaidAndNotCounted(t *testing.T) {
	w := newWorld(t, "far", "near")
	far, near := w.computers["far"], w.computers["near"]
	repeats := command(now())
	repeats.Repeat = &tasksv1.Repeat{Rule: tasksv1.RepeatRule_REPEAT_RULE_DAILY, TimeZone: "UTC"}
	task, old := w.runningOn("far", repeats)
	far.node.Online = false
	w.must(moveTo(task.Id, "node:near"))
	far.jobs[old].State, far.jobs[old].CompletedAt = "completed", w.now.Format(time.RFC3339)
	far.node.Online = true
	w.turn()
	w.turn()
	if got := w.get(task.Id); !strings.Contains(got.HoldDetail, "had finished on far") {
		t.Fatalf("holds %v %q, want it said that the old run had finished", got.State, got.HoldDetail)
	}
	if len(far.jobs) != 1 || len(near.jobs) != 1 {
		t.Fatalf("an old result started another run: far %d, near %d", len(far.jobs), len(near.jobs))
	}
	near.work(w.now, nil)
	w.turn() // The round is over, and the next one is planned.
	w.turn() // It is sent.
	if got := w.get(task.Id); got.PastRuns != 1 {
		t.Fatalf("%d finished runs, want only the one that replaced it", got.PastRuns)
	}
	if len(near.jobs) != 2 {
		t.Fatalf("%d jobs on near, want this round and the next one", len(near.jobs))
	}
}

func TestOnlyAPersonMovesARunningTaskAndOnlyOffASilentComputer(t *testing.T) {
	w := newWorld(t, "far", "near")
	far, near := w.computers["far"], w.computers["near"]
	refused := func(why string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Fatalf("err = %v, want %q", err, why)
		}
		if len(near.jobs) != 0 {
			t.Fatal("refused, and sent all the same")
		}
	}
	task, _ := w.runningOn("far", command(now()))
	_, err := w.change(moveTo(task.Id, "node:near"))
	refused("it is running", err)

	// It looks online and one answer is lost. That is not yet silence.
	far.deaf = true
	_, err = w.change(moveTo(task.Id, "node:near"))
	refused("only just", err)
	far.deaf = false

	far.node.Online = false
	agent := tasks.Caller{Who: &tasksv1.Who{Kind: "agent", Id: "a", Name: "An agent"}}
	req := moveTo(task.Id, "node:near")
	req.IdempotencyKey = "agent"
	_, err = w.service.Update(context.Background(), agent, req)
	refused("agent", err)
	_, err = w.change(moveTo(task.Id, "node:far"))
	refused("does not answer", err)
	_, err = w.change(moveTo(task.Id, ""))
	refused("choose", err)

	// The other computer says no. Nothing changes.
	near.refuses = "it is full"
	_, err = w.change(moveTo(task.Id, "node:near"))
	refused("it is full", err)
	if got := w.get(task.Id); got.ComputerId != "node:far" || got.State != running || !got.Stale {
		t.Fatalf("after a no it is %v on %s", got.State, got.ComputerId)
	}
	near.refuses = ""

	far.node.Online, far.deaf = true, true
	w.now = w.now.Add(2 * time.Minute)
	got, err := w.change(moveTo(task.Id, "node:near"))
	if err != nil || got.ComputerId != "node:near" {
		t.Fatalf("silent for two minutes: %v %v", got.GetComputerId(), err)
	}

	// The computer of this program is never silent to itself.
	here := w.computers["here"]
	mine := w.plan("mine", "node:here", command(now()))
	here.begin(w.now)
	w.turn()
	here.node.Online = false
	_, err = w.change(moveTo(mine.Id, "node:near"))
	if err == nil || !strings.Contains(err.Error(), "it is running") {
		t.Fatalf("this computer: %v", err)
	}
}

// Each run is replaced once. Taking the replacement back before it starts must
// not bring the old run forward again.
func TestAReplacedRunNeverComesBack(t *testing.T) {
	w := newWorld(t, "far", "near", "third")
	far := w.computers["far"]
	task, old := w.runningOn("far", command(now()))
	far.node.Online = false
	w.must(moveTo(task.Id, "node:near"))
	w.must(moveTo(task.Id, "node:third"))
	got := w.get(task.Id)
	if got.ComputerId != "node:third" || got.State == running {
		t.Fatalf("%v on %s", got.State, got.ComputerId)
	}
	w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}})
	if got := w.get(task.Id); got.State == running || got.ComputerId != "node:third" {
		t.Fatalf("removed: %v on %s", got.State, got.ComputerId)
	}
	far.node.Online = true
	w.turn()
	w.turn()
	if state := far.jobs[old].State; state != "canceled" {
		t.Fatalf("the old run = %s", state)
	}
}
