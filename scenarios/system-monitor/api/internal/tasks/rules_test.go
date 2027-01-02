package tasks_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

func (w *world) planAs(who tasks.Caller, id string, spec *tasksv1.TaskSpec) (*tasksv1.Task, error) {
	return w.service.Plan(context.Background(), who, &tasksv1.PlanTaskRequest{IdempotencyKey: w.t.Name() + time.Now().String(), Spec: spec, ComputerId: id})
}

// later is the next look of the running service, after some time.
func (w *world) later(d time.Duration) {
	w.t.Helper()
	w.now = w.now.Add(d)
	w.follow()
	w.turn()
}

// passes lets time go by the way it does: one look every few seconds.
func (w *world) passes(d time.Duration) (ran []string) {
	w.t.Helper()
	for end := w.now.Add(d); w.now.Before(end); {
		w.later(5 * time.Second)
		for _, c := range w.computers {
			ran = append(ran, c.work(w.now, nil)...)
		}
	}
	return ran
}

func (w *world) sets(id string, p *computersv1.Preferences) {
	w.compute.set = map[string]*computersv1.Preferences{id: p}
}

var noTasks = &computersv1.Preferences{NeverRunTasks: true}

// The switch for running tasks counts for a task that is new, and for one that
// waited since before it was turned off.
func TestAComputerSetToNeverRunTasksGetsNone(t *testing.T) {
	w := newWorld(t, "mac")
	running := w.plan("running", "node:mac", command(now()))
	w.computers["mac"].begin(w.now)
	planned := w.plan("before", "node:mac", command(when(w.now.Add(time.Hour))))
	w.sets("mac", noTasks)
	_, err := w.planAs(someone, "node:mac", command(now()))
	if err == nil || !strings.Contains(err.Error(), "run no tasks") || !strings.Contains(err.Error(), "Compute Manager") {
		t.Errorf("a new task is not told where that is set: %v", err)
	}
	if _, err := w.service.StartTrial(context.Background(), someone, &tasksv1.StartTrialRequest{IdempotencyKey: "try", Spec: command(now()), ComputerId: "node:mac"}); err == nil {
		t.Error("a short try got past the switch")
	}
	w.later(time.Minute)
	if left := w.computers["mac"].left(); len(left) != 1 || !strings.HasPrefix(left[0], running.Id) {
		t.Errorf("its queue still has %v, want only what runs", left)
	}
	if got := w.get(planned.Id); got.State != tasksv1.TaskState_TASK_STATE_WAITING_FOR_COMPUTER || got.Hold != "permission" || !strings.Contains(got.HoldDetail, "It can run tasks") {
		t.Errorf("before its time it is %s and says %q", got.State, got.HoldDetail)
	}
	if ran := w.passes(2 * time.Hour); len(ran) != 0 {
		t.Errorf("%v ran on a computer set to run none", ran)
	}
	if got := w.get(planned.Id); got.State != tasksv1.TaskState_TASK_STATE_FAILED || !strings.Contains(got.Failure.GetDetail(), "run no tasks") {
		t.Errorf("at its time it is %s and says %v", got.State, got.Failure)
	}
	if _, err := w.planAs(someone, "node:here", command(now())); err != nil {
		t.Errorf("another computer: %v", err)
	}
}

func TestATaskGoesOnWhenTasksAreAllowedAgain(t *testing.T) {
	w := newWorld(t, "mac")
	w.plan("k", "node:mac", command(when(w.now.Add(time.Hour))))
	w.sets("mac", noTasks)
	w.passes(10 * time.Minute)
	w.sets("mac", nil)
	if ran := w.passes(2 * time.Hour); len(ran) != 1 {
		t.Errorf("ran = %v, want it once", ran)
	}
}

// Without an answer, what was last said counts, and otherwise a person's task
// goes on.
func TestAPersonsTaskDoesNotNeedComputeManager(t *testing.T) {
	w := newWorld(t, "mac")
	w.compute.unlisted = errors.New("no answer")
	if _, err := w.planAs(someone, "node:mac", command(now())); err != nil {
		t.Errorf("nothing was ever said about that computer: %v", err)
	}
	w.compute.unlisted = nil
	w.sets("mac", noTasks)
	w.later(time.Minute)
	w.compute.unlisted = errors.New("no answer")
	w.later(time.Hour)
	if _, err := w.planAs(someone, "node:mac", command(now())); err == nil {
		t.Error("a task went to a computer last known to run none")
	}
}

// A no before its time costs a repeating task no rounds.
func TestARepeatingTaskKeepsItsRoundsWhileItIsRefused(t *testing.T) {
	w := newWorld(t, "mac")
	first := w.now.Add(time.Hour)
	task := w.plan("k", "node:mac", everyDay(first))
	w.sets("mac", noTasks)
	w.passes(10 * time.Minute)
	if got := w.get(task.Id); len(got.NextRounds) == 0 || !got.NextRounds[0].AsTime().Equal(first) {
		t.Fatalf("its next rounds are %v, want the first at %s", got.NextRounds, first)
	}
	w.passes(time.Hour)
	if got := w.get(task.Id); !got.NextRounds[0].AsTime().Equal(first.Add(24*time.Hour)) || !strings.Contains(got.Failure.GetDetail(), "run no tasks") {
		t.Errorf("after the refused round: next %v, says %v", got.NextRounds[0].AsTime(), got.Failure)
	}
	w.sets("mac", nil)
	if ran := w.passes(24 * time.Hour); len(ran) != 1 {
		t.Errorf("%d rounds ran the next day, want 1", len(ran))
	}
}

// This computer's queue has its own switch for agents. Nobody else is asked, and
// the refusal says where that switch is.
func TestAgentsOnThisComputerAskOnlyItsQueue(t *testing.T) {
	bot := tasks.Caller{Who: &tasksv1.Who{Kind: "agent", Id: "bot"}}
	w := newWorld(t)
	w.compute.unlisted = errors.New("no answer")
	task, err := w.planAs(bot, "node:here", command(when(w.now.Add(time.Hour))))
	if err != nil {
		t.Fatal(err)
	}
	for _, job := range w.computers["here"].jobs {
		job.Hold, job.Reason = "permission", "agents may not run tasks on this computer (the agent_tasks setting is off)"
	}
	w.turn()
	if got := w.get(task.Id); got.Hold != "permission" || !strings.Contains(got.HoldDetail, "Tasks from agents") {
		t.Errorf("held as %q, says %q", got.Hold, got.HoldDetail)
	}
}

// Someone reads "isn't answering" only when that is so.
func TestATaskSaysWhetherItsComputerIsAwayOrRefuses(t *testing.T) {
	w := newWorld(t, "mac")
	mac := w.computers["mac"]
	mac.node.Online = false
	task := w.plan("k", "node:mac", command(when(w.now.Add(time.Hour))))
	w.later(time.Minute)
	if got := w.get(task.Id); got.Hold != "" {
		t.Errorf("a computer that is off holds it for %q", got.Hold)
	}
	mac.node.Online, mac.refuses = true, "the disk is full"
	w.later(time.Minute)
	if got := w.get(task.Id); got.Hold != "error" || !strings.Contains(got.HoldDetail, "disk is full") {
		t.Errorf("a computer that said no: %q, %q", got.Hold, got.HoldDetail)
	}
}
