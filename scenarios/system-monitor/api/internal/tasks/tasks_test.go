package tasks_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

const (
	needsComputer = tasksv1.TaskState_TASK_STATE_NEEDS_COMPUTER
	waitsFor      = tasksv1.TaskState_TASK_STATE_WAITING_FOR_COMPUTER
	planned       = tasksv1.TaskState_TASK_STATE_PLANNED
	running       = tasksv1.TaskState_TASK_STATE_RUNNING
	done          = tasksv1.TaskState_TASK_STATE_DONE
	failed        = tasksv1.TaskState_TASK_STATE_FAILED
	stopped       = tasksv1.TaskState_TASK_STATE_STOPPED
)

func total(c *computer) (n int) {
	for _, times := range c.starts {
		n += times
	}
	return n
}

func TestATaskForAComputerThatIsOffIsSentOnceWhenItReturns(t *testing.T) {
	w := newWorld(t, "mac")
	mac := w.computers["mac"]
	mac.node.Online = false
	task := w.plan("k", "node:mac", command(now()))
	if task.State != waitsFor || task.HoldDetail != "Waiting for mac" {
		t.Fatalf("while it is off: %v %q", task.State, task.HoldDetail)
	}
	if again := w.plan("k", "node:mac", command(now())); again.Id != task.Id {
		t.Fatal("pressing twice made two tasks")
	}
	w.turn()
	w.restart()
	mac.node.Online = true
	// The first answer is lost on the way back.
	mac.deaf = true
	w.turn()
	w.state(task.Id, waitsFor)
	mac.deaf = false
	w.turn()
	w.turn()
	w.state(task.Id, planned)
	if total(mac) != 1 {
		t.Fatalf("queued %d times, want once", total(mac))
	}
	mac.work(w.now, nil)
	w.turn()
	w.state(task.Id, done)
}

func TestAnAbsentComputersTaskKeepsItsLastStateAndSaysSo(t *testing.T) {
	w := newWorld(t, "mac")
	mac := w.computers["mac"]
	task := w.plan("k", "node:mac", command(now()))
	mac.begin(w.now)
	seen := w.state(task.Id, running)
	mac.node.Online = false
	w.now = w.now.Add(time.Hour)
	list := w.list()
	if len(list.UnreadComputerIds) != 1 || list.UnreadComputerIds[0] != "node:mac" {
		t.Fatalf("unread = %v", list.UnreadComputerIds)
	}
	if !slices.Equal(list.ReadComputerIds, []string{"node:here"}) {
		t.Errorf("read = %v, want only what answered", list.ReadComputerIds)
	}
	got := list.Tasks[0]
	if got.State != running || !got.Stale || !got.ObservedAt.AsTime().Equal(seen.ObservedAt.AsTime()) {
		t.Fatalf("away: %v stale=%v observed %v, want the last known state and when", got.State, got.Stale, got.ObservedAt.AsTime())
	}
	// Stopping it is remembered and done when the computer is back.
	if got := w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_Stop{Stop: true}}); !strings.Contains(got.HoldDetail, "when mac answers") {
		t.Fatalf("hold = %q", got.HoldDetail)
	}
	mac.node.Online = true
	w.turn()
	w.state(task.Id, stopped)
}

func TestMovingNeverRunsATaskTwice(t *testing.T) {
	w := newWorld(t, "mac")
	mac, here := w.computers["mac"], w.computers["here"]
	move := func(id string) (*tasksv1.Task, error) {
		return w.change(&tasksv1.UpdateTaskRequest{Id: id, Action: &tasksv1.UpdateTaskRequest_Move{Move: &tasksv1.MoveTo{ComputerId: "node:here"}}})
	}
	task := w.plan("a", "node:mac", command(when(w.now.Add(time.Hour))))

	mac.node.Online = false
	if _, err := move(task.Id); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("moved away from a computer that may still run it: %v", err)
	}
	mac.node.Online = true
	got, err := move(task.Id)
	if err != nil || got.ComputerId != "node:here" || got.State != planned || total(here) != 1 {
		t.Fatalf("move = %v, %v", got, err)
	}
	w.now = w.now.Add(2 * time.Hour)
	if ran := mac.work(w.now, nil); len(ran) != 0 {
		t.Fatalf("it still runs on the old computer: %v", ran)
	}

	begun := w.plan("b", "node:mac", command(now()))
	mac.begin(w.now)
	if _, err := move(begun.Id); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("moved a running task: %v", err)
	}

	mac.node.Online = false
	unsent := w.plan("c", "node:mac", command(now()))
	if got, err := move(unsent.Id); err != nil || got.ComputerId != "node:here" {
		t.Fatalf("a task that was never sent can go elsewhere: %v", err)
	}
}

func TestARefusedMoveLeavesTheTaskWhereItWas(t *testing.T) {
	w := newWorld(t, "mac")
	w.computers["here"].refuses = "not while I am away"
	task := w.plan("k", "node:mac", command(when(w.now.Add(time.Hour))))
	_, err := w.change(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_Move{Move: &tasksv1.MoveTo{ComputerId: "node:here"}}})
	if err == nil || !strings.Contains(err.Error(), "not while I am away") {
		t.Fatalf("err = %v", err)
	}
	w.turn()
	if got := w.state(task.Id, planned); got.ComputerId != "node:mac" || !got.StartsAt.AsTime().Equal(task.StartsAt.AsTime()) {
		t.Fatalf("after the refusal: %v", got)
	}
}

func TestARefusalLeavesNoTaskBehind(t *testing.T) {
	w := newWorld(t, "mac")
	plan := func(who tasks.Caller, id string, spec *tasksv1.TaskSpec) error {
		_, err := w.service.Plan(context.Background(), who, &tasksv1.PlanTaskRequest{IdempotencyKey: t.Name() + id + time.Now().String(), Spec: spec, ComputerId: id})
		return err
	}
	mac := w.computers["mac"]
	mac.node.Scopes = []string{"system-monitor:read", "system-monitor:write", "vrooli-bridge:read", "vrooli-bridge:write"}
	if err := plan(someone, "node:mac", command(now())); connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "full control") {
		t.Errorf("a typed command without full control: %v", err)
	}
	website := &tasksv1.TaskSpec{KindId: "website", Inputs: map[string]string{"folder": "/srv/site"}, When: now()}
	if err := plan(someone, "node:mac", website); err != nil {
		t.Errorf("a ready-made kind needs only operate: %v", err)
	}
	robot := tasks.Caller{Who: &tasksv1.Who{Kind: "agent", Id: "bot"}}
	if err := plan(robot, "node:mac", website); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("an agent sent a task away: %v", err)
	}
	w.computers["here"].refuses = "agents are not allowed here"
	if err := plan(robot, "node:here", command(now())); err == nil || !strings.Contains(err.Error(), "not allowed here") {
		t.Errorf("this computer's own refusal: %v", err)
	}
	if n := len(w.list().Tasks); n != 1 {
		t.Errorf("%d tasks, want only the one that was accepted", n)
	}
}

// The other computer keeps the name in its own list, where "this computer"
// would be the wrong one.
func TestSomeoneWithoutProofIsNamedByWhereTheyAre(t *testing.T) {
	w := newWorld(t, "mac")
	who := tasks.Caller{Who: &tasksv1.Who{Kind: "person", Name: tasks.SomeoneHere}}
	for id, want := range map[string]string{"here": "Someone at this computer", "mac": "Someone at another computer"} {
		if _, err := w.service.Plan(context.Background(), who, &tasksv1.PlanTaskRequest{IdempotencyKey: id, Spec: command(now()), ComputerId: "node:" + id}); err != nil {
			t.Fatal(err)
		}
		if got := w.computers[id].askedBy; got != want {
			t.Errorf("%s was told %q, want %q", id, got, want)
		}
	}
}

// An offer shows the price of what is reviewed next, so both ask for the same.
func TestAnOfferIsAskedForAsItWillBeReviewed(t *testing.T) {
	w := newWorld(t)
	ready := 5 * time.Minute
	w.compute.offers = []*rentalv1.Offer{{Id: "cheap", UsuallyReadyIn: durationpb.New(ready)}}
	tonight := time.Date(2026, 3, 2, 23, 0, 0, 0, time.UTC)
	always := command(now())
	always.AlwaysOn = true
	for name, c := range map[string]struct {
		spec   *tasksv1.TaskSpec
		starts time.Time
		later  bool
	}{
		"now":                          {command(now()), w.now.Add(ready), false},
		"at eleven tonight":            {command(when(tonight)), tonight, true},
		"sooner than a computer is up": {command(when(w.now.Add(2 * time.Minute))), w.now.Add(ready), true},
		"always on":                    {always, w.now.Add(ready), false},
	} {
		found, err := w.service.Places(context.Background(), someone, &tasksv1.FindPlacesRequest{Spec: c.spec, IncludeOffers: true, TaskId: "task-1"})
		if err != nil {
			t.Fatal(err)
		}
		offer := found[slices.IndexFunc(found, func(p *tasksv1.Placement) bool { return p.Id == "cheap" })]
		rent, asked := offer.RentalChange.GetRent(), w.compute.asked
		if !proto.Equal(asked.GetForTasks(), rent.GetForTasks()) || !proto.Equal(asked.GetStartAt(), rent.GetStartAt()) || asked.GetKeep() != rent.GetKeep() {
			t.Errorf("%s: asked %v, to be reviewed %v", name, asked, rent)
		}
		if !c.spec.AlwaysOn && (len(rent.GetForTasks().GetTaskIds()) != 1 || rent.GetForTasks().GetAtMost().AsDuration() < 10*time.Minute) {
			t.Errorf("%s: priced for %v", name, rent.GetForTasks())
		}
		if (rent.GetStartAt() != nil) != c.later || c.later && !rent.GetStartAt().AsTime().Equal(c.spec.When.GetAt().AsTime()) {
			t.Errorf("%s: the computer is wanted for %v", name, rent.GetStartAt())
		}
		if got := offer.StartsAt.AsTime(); !got.Equal(c.starts) {
			t.Errorf("%s: shown to start at %v, want %v", name, got, c.starts)
		}
	}
}

// A week of nights across the change to summer time, with one left out.
func TestAWeekOfNights(t *testing.T) {
	w := newWorld(t, "mac")
	mac := w.computers["mac"]
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	w.now = time.Date(2027, 3, 11, 18, 0, 0, 0, zone)
	spec := command(when(time.Date(2027, 3, 12, 2, 30, 0, 0, zone)))
	spec.Repeat = &tasksv1.Repeat{Rule: tasksv1.RepeatRule_REPEAT_RULE_DAILY, TimeZone: "America/New_York"}
	task := w.plan("k", "node:mac", spec)
	var nights []string
	for end := w.now.AddDate(0, 0, 7); w.now.Before(end); {
		w.now = w.now.Add(30 * time.Minute)
		if len(mac.work(w.now, nil)) > 0 {
			nights = append(nights, w.now.In(zone).Format("Mon 15:04"))
			if len(nights) == 1 {
				w.service.Turn(context.Background())
				// Skipped, brought back, and skipped again.
				got := w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_SkipNext{SkipNext: true}})
				skipped := got.Spec.Repeat.Skipped[0]
				got = w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_RestoreRound{RestoreRound: skipped}})
				if !got.StartsAt.AsTime().Equal(skipped.AsTime()) {
					t.Fatalf("restored round starts %v, want %v", got.StartsAt.AsTime(), skipped.AsTime())
				}
				w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_SkipNext{SkipNext: true}})
			}
		}
		w.service.Turn(context.Background())
	}
	// 2:30 does not exist on Sunday the 14th; that night's round is not lost.
	want := "Fri 02:30, Sun 03:30, Mon 02:30, Tue 02:30, Wed 02:30, Thu 02:30"
	if got := strings.Join(nights, ", "); got != want {
		t.Fatalf("nights = %s\nwant     %s", got, want)
	}
	got := w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_StopRepeating{StopRepeating: true}})
	if got.State != done || got.PastRuns != 6 && got.PastRuns != 0 || len(got.NextRounds) != 0 {
		t.Fatalf("after stopping: %v", got)
	}
	w.now = w.now.AddDate(0, 0, 2)
	if ran := mac.work(w.now, nil); len(ran) != 0 {
		t.Fatal("it repeated after it was stopped")
	}
}

func TestNightsMissedWhileOffAreCaughtUpOnce(t *testing.T) {
	w := newWorld(t, "mac")
	mac := w.computers["mac"]
	mac.node.Online = false
	spec := command(when(w.now.Add(time.Hour)))
	spec.Repeat = &tasksv1.Repeat{Rule: tasksv1.RepeatRule_REPEAT_RULE_DAILY, TimeZone: "UTC"}
	task := w.plan("k", "node:mac", spec)
	w.now = w.now.AddDate(0, 0, 3).Add(2 * time.Hour)
	mac.node.Online = true
	ran := 0
	for range 5 {
		w.turn()
		ran += len(mac.work(w.now, nil))
	}
	if ran != 1 {
		t.Fatalf("ran %d times after three missed nights, want one", ran)
	}
	if next := w.state(task.Id, planned).StartsAt.AsTime(); next.Sub(w.now) > 24*time.Hour || next.Before(w.now) {
		t.Fatalf("next = %v", next)
	}
}

func TestTheSameChangeTwiceIsOneChange(t *testing.T) {
	w := newWorld(t, "mac")
	mac := w.computers["mac"]
	spec := command(now())
	spec.TimeLimit = durationpb.New(time.Hour)
	task := w.plan("k", "node:mac", spec)
	mac.begin(w.now)
	longer := &tasksv1.UpdateTaskRequest{Id: task.Id, IdempotencyKey: "longer", Action: &tasksv1.UpdateTaskRequest_KeepGoing{KeepGoing: durationpb.New(time.Hour)}}
	w.must(longer)
	w.must(longer)
	for _, job := range mac.jobs {
		if job.LimitSeconds != 7200 {
			t.Fatalf("limit = %v s, want one hour more", job.LimitSeconds)
		}
	}
	mac.jobs[task.Id+".1"].State, mac.jobs[task.Id+".1"].CompletedAt = "failed", w.now.Format(time.RFC3339)
	again := &tasksv1.UpdateTaskRequest{Id: task.Id, IdempotencyKey: "retry", Action: &tasksv1.UpdateTaskRequest_Retry{Retry: true}}
	w.must(again)
	w.turn()
	w.must(again)
	w.turn()
	if total(mac) != 2 {
		t.Fatalf("%d runs after one retry, want 2", total(mac))
	}
	if _, err := w.change(&tasksv1.UpdateTaskRequest{Id: task.Id, IdempotencyKey: "retry", Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("one key for two changes: %v", err)
	}
}

// Past its time a task is a choice to make. Once a person has kept it going the
// choice is made, and it comes back only when the added time runs short too.
func TestKeepingASlowTaskGoingSettlesTheChoice(t *testing.T) {
	w := newWorld(t, "mac")
	mac := w.computers["mac"]
	spec := command(now())
	spec.TimeLimit = durationpb.New(15 * time.Minute) // Ten are expected.
	task := w.plan("k", "node:mac", spec)
	mac.begin(w.now)
	w.turn()
	w.now = w.now.Add(11 * time.Minute)
	w.turn()
	if got := w.state(task.Id, running); got.TimeLeft == nil {
		t.Fatal("past its time, and nothing to choose")
	}
	w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_KeepGoing{KeepGoing: durationpb.New(time.Hour)}})
	kept := w.state(task.Id, running)
	started := kept.StartedAt.AsTime()
	if kept.TimeLeft != nil || !kept.EndsAt.AsTime().Equal(started.Add(75*time.Minute)) {
		t.Fatalf("after keeping it: %v left, done by %v", kept.TimeLeft.AsDuration(), kept.EndsAt.AsTime().Sub(started))
	}
	w.now = started.Add(71 * time.Minute)
	w.turn()
	if got := w.state(task.Id, running); got.TimeLeft.AsDuration() <= 0 {
		t.Fatal("the added time is nearly over, and nothing to choose")
	}
}

// A long task has hours beyond its expected time. A shorter addition than that
// is still a choice made.
func TestKeepingALongTaskGoingSettlesTheChoice(t *testing.T) {
	w := newWorld(t, "mac")
	mac := w.computers["mac"]
	spec := command(now())
	spec.Need.Expected, spec.TimeLimit = durationpb.New(8*time.Hour), durationpb.New(10*time.Hour)
	task := w.plan("k", "node:mac", spec)
	mac.begin(w.now)
	w.turn()
	w.now = w.now.Add(9*time.Hour + 30*time.Minute)
	w.turn()
	if got := w.state(task.Id, running); got.TimeLeft == nil {
		t.Fatal("past its time, and nothing to choose")
	}
	w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_KeepGoing{KeepGoing: durationpb.New(time.Hour)}})
	kept := w.state(task.Id, running)
	if kept.TimeLeft != nil {
		t.Fatalf("kept, it still asks: %v left", kept.TimeLeft.AsDuration())
	}
	w.now = kept.StartedAt.AsTime().Add(10*time.Hour + 50*time.Minute)
	w.turn()
	if got := w.state(task.Id, running); got.TimeLeft.AsDuration() <= 0 {
		t.Fatal("the added time is nearly over, and nothing to choose")
	}
}

func TestRunningOutOfMemorySaysWhatToLookFor(t *testing.T) {
	w := newWorld(t, "mac")
	mac := w.computers["mac"]
	task := w.plan("k", "node:mac", command(now()))
	mac.work(w.now, func(job *capacityv1.QueuedJob) {
		job.State, job.FailureKind, job.Peak = "failed", "out_of_memory", &capacityv1.DeferredDemand{RamBytes: 9 * gib}
	})
	w.turn()
	got := w.state(task.Id, failed)
	if got.Failure.Kind != "out_of_memory" || got.Failure.PeakBytes != 9*gib || got.Suggested.GetMemoryBytes() != 12*gib {
		t.Fatalf("failure = %v, suggested = %v; want the next size above 9 GiB", got.Failure, got.Suggested)
	}
	need, err := w.service.Estimate(context.Background(), &tasksv1.EstimateRequest{Command: command(nil).Command})
	if err != nil || need.MemoryBytes < 12*gib || need.Basis != tasksv1.NeedBasis_NEED_BASIS_LAST_RUNS || need.Runs != 1 {
		t.Fatalf("next estimate = %v, %v", need, err)
	}
	// Trying a bigger computer asks what can be rented at that size, as it does
	// for any new task.
	bigger := command(now())
	bigger.Need = got.Suggested
	if _, err := w.service.Places(context.Background(), someone, &tasksv1.FindPlacesRequest{Spec: bigger, IncludeOffers: true}); err != nil {
		t.Fatal(err)
	}
	if asked := w.compute.asked; asked.GetNeed().GetMemoryBytes() != 12*gib || len(asked.GetForTasks().GetTaskIds()) != 1 || asked.GetForTasks().GetTaskIds()[0] == task.Id {
		t.Fatalf("asked for %v, want 12 GiB for a task of its own", asked)
	}
}

func TestEstimatesLearnFromWhatRunsUsed(t *testing.T) {
	w := newWorld(t, "mac")
	mac := w.computers["mac"]
	guess, err := w.service.Estimate(context.Background(), &tasksv1.EstimateRequest{Command: command(nil).Command})
	if err != nil || guess.Basis != tasksv1.NeedBasis_NEED_BASIS_GUESS || guess.Runs != 0 {
		t.Fatalf("first estimate = %v, %v", guess, err)
	}
	for i, peak := range []int64{5, 6, 5} {
		w.plan(string(rune('a'+i)), "node:mac", command(now()))
		mac.work(w.now, func(job *capacityv1.QueuedJob) {
			job.Peak = &capacityv1.DeferredDemand{RamBytes: peak * gib, CpuMilli: 1500}
			job.CompletedAt = w.now.Add(20 * time.Minute).Format(time.RFC3339)
		})
		w.turn()
	}
	need, err := w.service.Estimate(context.Background(), &tasksv1.EstimateRequest{Command: command(nil).Command})
	if err != nil {
		t.Fatal(err)
	}
	if gb := float64(need.MemoryBytes) / float64(gib); need.Runs != 3 || gb < 6 || gb > 7.2 || need.Cores != 1.5 || need.Expected.AsDuration() != 20*time.Minute {
		t.Fatalf("estimate = %v; want a little above the most it used, over 3 runs", need)
	}
	named, err := w.service.Estimate(context.Background(), &tasksv1.EstimateRequest{KindId: "other", Command: command(nil).Command})
	if err != nil || !proto.Equal(named, need) {
		t.Fatalf("the same command under its kind's own id = %v, %v; want %v", named, err, need)
	}
}

// People see where work fits while they are still choosing. Only what will run
// has to be complete.
func TestWorkStillBeingChosenHasPlacesButCannotBePlanned(t *testing.T) {
	w := newWorld(t)
	w.compute.offers = []*rentalv1.Offer{{Id: "cheap"}}
	need := command(nil).Need
	for name, c := range map[string]struct {
		spec    *tasksv1.TaskSpec
		missing string
	}{
		"a render without its scene": {&tasksv1.TaskSpec{KindId: "render", Need: need, When: now()}, "choose: Blender scene"},
		"a build without its folder": {&tasksv1.TaskSpec{KindId: "build", Need: need, When: now()}, "choose: Project folder"},
		"nothing typed yet":          {&tasksv1.TaskSpec{Need: need, When: now()}, "type a command"},
		"only spaces typed":          {&tasksv1.TaskSpec{Need: need, When: now(), Command: &tasksv1.Command{Argv: []string{" "}}}, "type a command"},
		"no time chosen":             {command(nil), "say when"},
		"a size and nothing else":    {&tasksv1.TaskSpec{Need: need}, "type a command"},
		"a kind and nothing else":    {&tasksv1.TaskSpec{KindId: "build"}, "choose: Project folder"},
		"always on, not yet typed":   {&tasksv1.TaskSpec{Need: need, AlwaysOn: true}, "type a command"},
	} {
		found, err := w.service.Places(context.Background(), someone, &tasksv1.FindPlacesRequest{Spec: c.spec, IncludeOffers: true})
		if err != nil {
			t.Errorf("%s: no places: %v", name, err)
			continue
		}
		for _, id := range []string{"node:here", "cheap"} {
			i := slices.IndexFunc(found, func(p *tasksv1.Placement) bool { return p.Id == id })
			if i < 0 || !found[i].Fits && (len(found[i].Short) != 1 || found[i].Short[0].Kind != "program") {
				t.Errorf("%s: %s in %v, want room unless its program is missing", name, id, found)
			}
		}
		_, err = w.service.Plan(context.Background(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: name, Spec: c.spec, ComputerId: "node:here"})
		if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), c.missing) {
			t.Errorf("%s was planned: %v, want %q", name, err, c.missing)
		}
	}
	for name, spec := range map[string]*tasksv1.TaskSpec{
		"nothing":            nil,
		"an unknown kind":    {KindId: "alchemy", Need: need, When: now()},
		"a need of nothing":  {Need: &tasksv1.Need{Expected: need.Expected}, When: now()},
		"a size, not a time": {Need: &tasksv1.Need{Cores: 1}, When: now()},
	} {
		if _, err := w.service.Places(context.Background(), someone, &tasksv1.FindPlacesRequest{Spec: spec}); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s has places: %v", name, err)
		}
	}
}

func TestWhatRunsAllTheTimeStartsNowUnlessATimeIsGiven(t *testing.T) {
	w := newWorld(t)
	spec := command(nil)
	spec.AlwaysOn = true
	atOnce := w.plan("k", "node:here", spec)
	w.computers["here"].begin(w.now)
	w.turn()
	w.state(atOnce.Id, tasksv1.TaskState_TASK_STATE_ALWAYS_ON)

	at := w.now.Add(3 * time.Hour)
	spec.When = when(at)
	if later := w.state(w.plan("l", "node:here", spec).Id, planned); !later.StartsAt.AsTime().Equal(at) {
		t.Fatalf("starts %v, want the time that was given", later.StartsAt.AsTime())
	}
}

func TestPlacesSayWhatIsShortAndNeverSuggestPayingWhileSomethingFreeWorks(t *testing.T) {
	w := newWorld(t, "small", "full", "away", "locked", "rented")
	w.computers["here"].memory, w.computers["here"].free = 2*gib, 2*gib
	w.computers["small"].memory, w.computers["small"].free = 2*gib, 2*gib
	w.computers["full"].free = gib
	w.computers["away"].node.Online = false
	w.computers["locked"].node.Scopes = []string{"system-monitor:read", "vrooli-bridge:read"}
	list, _ := w.compute.Computers(context.Background(), someone)
	for _, c := range list {
		if c.NodeId == "rented" {
			c.Id, c.Tenure = "rental:1", computersv1.Tenure_TENURE_UNTIL
			c.Rental = &computersv1.RentalTerms{LatestEndAt: timestamppb.New(w.now.Add(5 * time.Hour))}
		}
	}
	w.compute.computers = list
	w.compute.offers = []*rentalv1.Offer{{Id: "sold", Stock: rentalv1.Stock_STOCK_SOLD_OUT}, {Id: "cheap"}, {Id: "dear"}}
	find := func(spec *tasksv1.TaskSpec) map[string]*tasksv1.Placement {
		t.Helper()
		found, err := w.service.Places(context.Background(), someone, &tasksv1.FindPlacesRequest{Spec: spec, IncludeOffers: true})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]*tasksv1.Placement{}
		for _, p := range found {
			out[p.Id] = p
		}
		return out
	}
	got := find(command(now()))
	for id, kind := range map[string]string{"node:small": "memory", "node:full": "memory", "node:away": "answering", "node:locked": "permission"} {
		if p := got[id]; p.Fits || len(p.Short) != 1 || p.Short[0].Kind != kind {
			t.Errorf("%s = %v, want short of %s", id, p, kind)
		}
	}
	if s := got["node:small"].Short[0]; s.Needs != float64(4*gib) || s.Has != float64(2*gib) {
		t.Errorf("small is short %v of %v, want the whole computer's size", s.Has, s.Needs)
	}
	if s := got["node:full"].Short[0]; s.Has != float64(gib) {
		t.Errorf("full has %v, want what is free", s.Has)
	}
	if p := got["rental:1"]; !p.Fits || !p.Suggested || !p.Cheapest || got["cheap"].Suggested {
		t.Errorf("a computer already paid for is the one to choose: %v", p)
	}
	if got["sold"].Fits || !got["cheap"].Fits || got["cheap"].RentalChange.GetRent().GetForTasks().GetTaskIds()[0] == "" {
		t.Errorf("offers = %v, %v", got["sold"], got["cheap"])
	}

	long := command(now())
	long.Need.Expected = durationpb.New(6 * time.Hour)
	got = find(long)
	if p := got["rental:1"]; !p.Fits || p.Suggested || p.RentalChange.GetChangeEnd() == nil || p.Short[0].Kind != "ends_first" {
		t.Errorf("a rental that ends first needs a priced change: %v", p)
	}
	if !got["cheap"].Suggested {
		t.Error("nothing free fits, so the cheapest offer is the one to choose")
	}
}

// The figures are those of a loaded computer with 60 GB, as its engine gave them.
func TestAShortageNamesWhatIsInTheWay(t *testing.T) {
	deny := func(refusal string) func(*capacityv1.JobPoolDecision) {
		return func(d *capacityv1.JobPoolDecision) { d.Verdict, d.Refusal = "deny", refusal }
	}
	fromItsLoad := func(d *capacityv1.JobPoolDecision) {
		d.Warnings = []string{"load average is used as a conservative proxy"}
	}
	for name, c := range map[string]struct {
		free     int64
		cpu, ram func(*capacityv1.JobPoolDecision)
		// short is empty when it fits.
		short string
	}{
		"programs wait for memory, 26 GB is free": {free: 26, ram: deny("pressured"), short: "memory_pressure"},
		"programs wait for memory, 2 GB is free":  {free: 2, ram: deny("pressured"), short: "memory"},
		"nobody can say if programs wait":         {free: 26, ram: deny("unsensed"), short: "unknown"},
		"a no without a reason, 26 GB is free":    {free: 26, ram: deny(""), short: "unknown"},
		"2 GB is free":                            {free: 2, ram: deny("insufficient"), short: "memory"},
		"the processor is judged by the load":     {free: 26, cpu: fromItsLoad},
		"by the load, and programs wait as well":  {free: 26, cpu: fromItsLoad, ram: deny("pressured"), short: "memory_pressure"},
	} {
		w := newWorld(t)
		here := w.computers["here"]
		here.memory, here.free, here.cpu, here.ram = 60*gib, c.free*gib, c.cpu, c.ram
		w.compute.offers = []*rentalv1.Offer{{Id: "cx23"}}
		found, err := w.service.Places(context.Background(), someone, &tasksv1.FindPlacesRequest{Spec: command(now()), IncludeOffers: true})
		if err != nil {
			t.Fatal(err)
		}
		got := found[0]
		if c.short == "" {
			if !got.Fits || !got.Suggested || !got.StartsAt.AsTime().Equal(w.now) || found[1].Suggested {
				t.Errorf("%s: %v, want it now and before anything that costs money", name, found)
			}
			continue
		}
		if got.Fits || len(got.Short) != 1 || got.Short[0].Kind != c.short {
			t.Errorf("%s: %v, want short of %s", name, got, c.short)
			continue
		}
		if s := got.Short[0]; s.Needs != 0 && s.Needs <= s.Has {
			t.Errorf("%s: needs %v and has %v, which is no reason", name, s.Needs, s.Has)
		}
	}
}

// A person looks at what ending a computer does while it is still on.
func TestAComputerAboutToGoIsNoPlaceToMoveTo(t *testing.T) {
	w := newWorld(t, "first", "second")
	w.computers["here"].memory, w.computers["here"].free = gib, gib
	w.compute.computers = nil
	for _, id := range []string{"first", "second"} {
		w.compute.computers = append(w.compute.computers, &computersv1.Computer{Id: "rental:" + id, Name: id, NodeId: id, Tenure: computersv1.Tenure_TENURE_KEPT, HasSystemMonitor: true})
	}
	find := func(leaving string) (ids []string, chosen string) {
		t.Helper()
		found, err := w.service.Places(context.Background(), someone, &tasksv1.FindPlacesRequest{Spec: command(now()), LeavingComputerId: leaving})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range found {
			ids = append(ids, p.Id)
			if p.Suggested {
				chosen = p.Id
			}
		}
		return ids, chosen
	}
	for _, unset := range []string{"", "rental:unknown"} {
		if ids, chosen := find(unset); len(ids) != 2 || chosen != "rental:first" {
			t.Errorf("leaving %q: %v, chosen %q; want both, and the first", unset, ids, chosen)
		}
	}
	if ids, chosen := find("rental:first"); len(ids) != 1 || chosen != "rental:second" {
		t.Errorf("%v, chosen %q; want only the one that stays", ids, chosen)
	}
}

func TestOnlyTheKindAPersonTypesIsMarked(t *testing.T) {
	list, err := newWorld(t).service.Kinds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var typed []*tasksv1.TaskKind
	for _, kind := range list {
		if kind.Typed {
			typed = append(typed, kind)
		}
	}
	if len(typed) != 1 || len(typed[0].Inputs) != 0 {
		t.Fatalf("typed kinds = %v, want one without inputs", typed)
	}
}

func TestATaskAndItsRentalAreMadeTogetherOrNotAtAll(t *testing.T) {
	w := newWorld(t)
	rent := func(key string) (*tasksv1.Task, error) {
		return w.service.Plan(context.Background(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: key, Spec: command(now()), RentalDigest: "reviewed"})
	}
	w.compute.refuse = "over your monthly limit"
	if _, err := rent("a"); err == nil || !strings.Contains(err.Error(), "monthly limit") || len(w.list().Tasks) != 0 {
		t.Fatalf("a refused rental left something behind: %v", err)
	}
	w.compute.refuse = ""
	// The page shows the new price on this code. Any other would have the person
	// press again on a review that no longer counts.
	w.compute.moved = true
	if _, err := rent("moved"); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("a price that moved since the review: %v", err)
	}
	if left, err := w.service.List(context.Background(), someone, &tasksv1.ListTasksRequest{}); err != nil || len(left.Tasks) != 0 {
		t.Fatalf("a price that moved left something behind: %v, %v", left, err)
	}
	w.compute.moved = false
	w.compute.next = &rentalv1.Operation{Id: "op", ComputerId: "rental:9", State: rentalv1.OperationState_OPERATION_STATE_WORKING,
		Change: &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{Name: "Big one", Term: &rentalv1.Rent_ForTasks{ForTasks: &rentalv1.ForTasks{TaskIds: []string{"task-named"}}}}}}}
	// The rental is made and the answer is lost.
	w.compute.silent = true
	if _, err := rent("b"); connect.CodeOf(err) != connect.CodeUnavailable || len(w.list().Tasks) != 0 {
		t.Fatalf("an unanswered rental: %v", err)
	}
	w.compute.silent = false
	task, err := rent("b")
	if err != nil || task.Id != "task-named" || task.ComputerId != "rental:9" || task.OperationId != "op" || task.State != waitsFor || w.compute.applied != 1 {
		t.Fatalf("pressing again = %v, %v, rented %d times", task, err, w.compute.applied)
	}
	// The computer joins, and the task goes there with a limit.
	c := w.add("cloud", false)
	w.compute.computers = []*computersv1.Computer{{Id: "rental:9", Name: "Big one", NodeId: "cloud"}}
	w.service.FollowRentals(context.Background())
	w.turn()
	w.state(task.Id, planned)
	if job := c.jobs[task.Id+".1"]; job == nil || job.LimitSeconds != 750 {
		t.Fatalf("job on the rented computer = %v, want a limit a quarter above ten minutes", job)
	}
}

func TestAComputerThatIsGoneGivesItsTasksBack(t *testing.T) {
	w := newWorld(t, "mac")
	later := w.plan("later", "node:mac", command(when(w.now.Add(time.Hour))))
	busy := w.plan("busy", "node:mac", command(now()))
	mac := w.computers["mac"]
	mac.jobs[busy.Id+".1"].State, mac.jobs[busy.Id+".1"].StartedAt = "running", w.now.Format(time.RFC3339)
	w.turn()
	delete(w.computers, "mac")
	w.computers["here"].free, w.computers["here"].memory = gib, gib
	w.turn()
	if got := w.state(busy.Id, failed); got.Failure.Kind != "computer_lost" || !strings.HasPrefix(got.Failure.Detail, "Mac is no longer connected. It may ") {
		t.Fatalf("failure = %v", got.Failure)
	}
	w.state(later.Id, needsComputer)

	big := w.add("big", false)
	task := w.plan("again", "node:big", command(when(w.now.Add(time.Hour))))
	w.computers["here"].free, w.computers["here"].memory = 64*gib, 64*gib
	delete(w.computers, "big")
	w.turn()
	w.turn()
	if got := w.state(task.Id, planned); got.ComputerId != "node:here" || total(big) != 1 {
		t.Fatalf("it went to %s, want the free computer where it fits", got.ComputerId)
	}
}

// onRental is a world with a rental "rental:1" on the node "cloud", where
// nothing else has room.
func onRental(t *testing.T) *world {
	w := newWorld(t)
	w.add("cloud", false)
	w.computers["here"].memory, w.computers["here"].free = gib, gib
	w.compute.computers = []*computersv1.Computer{{Id: "rental:1", Name: "Graphics box", NodeId: "cloud", Tenure: computersv1.Tenure_TENURE_UNTIL, HasSystemMonitor: true}}
	return w
}

// starts has the rental begin a task, as its own queue does.
func (w *world) starts(task *tasksv1.Task) {
	w.t.Helper()
	job := w.computers["cloud"].jobs[task.Id+".1"]
	job.State, job.StartedAt = "running", w.now.Format(time.RFC3339)
	w.turn()
	if got := w.get(task.Id); got.State != running && got.State != tasksv1.TaskState_TASK_STATE_ALWAYS_ON {
		w.t.Fatalf("state = %v, want it running on the rental", got.State)
	}
}

// ends takes the rental away. Bridge goes on listing its node, as one that is off.
func (w *world) ends(state computersv1.ComputerState) {
	if c := w.computers["cloud"]; c != nil {
		c.node.Online = false
	}
	w.compute.computers = []*computersv1.Computer{{Id: "node:here", Name: "here", NodeId: "here", ThisComputer: true, HasSystemMonitor: true, Tenure: computersv1.Tenure_TENURE_OWNED}}
	w.compute.ended = map[string]computersv1.ComputerState{"rental:1": state}
}

func (w *world) follow() {
	w.service.FollowRentals(context.Background())
	w.turn()
}

func TestATaskWhoseRentalEndedStartsOver(t *testing.T) {
	const gone = computersv1.ComputerState_COMPUTER_STATE_ENDED
	w := onRental(t)
	busy, later := w.plan("busy", "rental:1", command(now())), w.plan("later", "rental:1", command(when(w.now.Add(time.Hour))))
	w.starts(busy)

	// Nobody says it ended: it may be back in a minute.
	w.ends(computersv1.ComputerState_COMPUTER_STATE_ENDING)
	w.follow()
	w.compute.ended, w.compute.mute = nil, errors.New("connection refused")
	w.follow()
	if got := w.state(busy.Id, running); !got.Stale {
		t.Fatalf("nothing confirms that it still runs, and the task does not say so: %v", got)
	}

	w.compute.mute = nil
	w.ends(gone)
	w.follow()
	for _, id := range []string{busy.Id, later.Id} {
		if got := w.state(id, needsComputer); got.ComputerId != "" || got.Failure != nil {
			t.Fatalf("it still belongs to the computer that is gone: %v", got)
		} else if got.HoldDetail != "The rental of Graphics box ended" {
			t.Errorf("it says %q for having no computer", got.HoldDetail)
		}
	}
	w.computers["here"].memory, w.computers["here"].free = 64*gib, 64*gib
	got := w.must(&tasksv1.UpdateTaskRequest{Id: busy.Id, Action: &tasksv1.UpdateTaskRequest_Move{Move: &tasksv1.MoveTo{ComputerId: "node:here"}}})
	if got.State != planned || got.Failure != nil || total(w.computers["here"]) != 1 {
		t.Fatalf("it does not start over on the next computer: %v", got)
	}
}

// A computer rented only for a task ends again by itself when it cannot be made
// to take one. Its rental is refused first, and its server is gone later.
func TestATaskSaysThatItsRentalCouldNotTakeIt(t *testing.T) {
	w := onRental(t)
	never := w.plan("never", "rental:1", command(when(w.now.Add(time.Hour))))
	w.ends(computersv1.ComputerState_COMPUTER_STATE_ENDED)
	w.compute.endedBy = "cannot_take_tasks"
	w.follow()
	if got := w.state(never.Id, needsComputer); got.HoldDetail != "Graphics box could not take tasks, so its rental ended" {
		t.Errorf("after its end it says %q", got.HoldDetail)
	}

	w.compute.next = &rentalv1.Operation{Id: "op", ComputerId: "rental:2", State: rentalv1.OperationState_OPERATION_STATE_WORKING,
		Change: &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{Name: "Second", Term: &rentalv1.Rent_ForTasks{ForTasks: &rentalv1.ForTasks{TaskIds: []string{"task-second"}}}}}}}
	if _, err := w.service.Plan(context.Background(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: "second", Spec: command(now()), RentalDigest: "reviewed"}); err != nil {
		t.Fatal(err)
	}
	w.compute.next.State, w.compute.next.Reason = rentalv1.OperationState_OPERATION_STATE_REFUSED, "It could not take tasks, so it ended again."
	w.follow()
	if got := w.state("task-second", needsComputer); got.HoldDetail != w.compute.next.Reason {
		t.Errorf("after the refusal it says %q", got.HoldDetail)
	}
}

func TestOnlyWhatWasPlannedOnARentalMovesByItself(t *testing.T) {
	w := onRental(t)
	site := command(now())
	site.AlwaysOn, site.Need.Expected = true, nil
	weekly := command(when(w.now.Add(time.Minute)))
	weekly.Repeat = &tasksv1.Repeat{Rule: tasksv1.RepeatRule_REPEAT_RULE_WEEKLY, TimeZone: "UTC"}
	begun := map[string]*tasksv1.Task{"once": w.plan("once", "rental:1", command(now())), "site": w.plan("site", "rental:1", site), "weekly": w.plan("weekly", "rental:1", weekly)}
	later := w.plan("later", "rental:1", command(when(w.now.Add(time.Hour))))
	for _, task := range begun {
		w.starts(task)
	}
	w.compute.next = &rentalv1.Operation{Id: "op", ComputerId: "rental:2", State: rentalv1.OperationState_OPERATION_STATE_DONE,
		Change: &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{Name: "Second", Term: &rentalv1.Rent_ForTasks{ForTasks: &rentalv1.ForTasks{TaskIds: []string{"task-second"}}}}}}}
	if _, err := w.service.Plan(context.Background(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: "second", Spec: command(now()), RentalDigest: "reviewed"}); err != nil {
		t.Fatal(err)
	}
	w.computers["here"].memory, w.computers["here"].free = 64*gib, 64*gib
	w.ends(computersv1.ComputerState_COMPUTER_STATE_ENDED)
	w.compute.ended["rental:2"] = computersv1.ComputerState_COMPUTER_STATE_ENDED
	w.follow()
	if got := w.state(later.Id, planned); got.ComputerId != "node:here" || !got.StartsAt.AsTime().Equal(later.StartsAt.AsTime()) {
		t.Errorf("what was planned there: %v, want it on the free computer at its own time", got)
	}
	begun["never got going"] = &tasksv1.Task{Id: "task-second"}
	for name, task := range begun {
		if got := w.get(task.Id); got.State != needsComputer || got.ComputerId != "" {
			t.Errorf("%s: %v, want it to wait until a person says where", name, got)
		}
	}
	if total(w.computers["here"]) != 1 || w.compute.applied != 1 {
		t.Fatalf("%d tasks went here and %d computers were rented", total(w.computers["here"]), w.compute.applied)
	}
}

// A rental can lose its server long before it ends. One that is parked comes
// back, and its tasks wait for it.
func TestTasksLeaveAServerThatWillNotBeBack(t *testing.T) {
	const parked, parking, charging, returning = computersv1.ComputerState_COMPUTER_STATE_PARKED, computersv1.ComputerState_COMPUTER_STATE_PARKING, computersv1.ComputerState_COMPUTER_STATE_STILL_CHARGING, computersv1.ComputerState_COMPUTER_STATE_RETURNING
	gone, there := timestamppb.Now(), (*timestamppb.Timestamp)(nil)
	server := func(at *timestamppb.Timestamp) *rentalv1.GoneFact {
		return &rentalv1.GoneFact{Kind: "server", ConfirmedGoneAt: at}
	}
	image := func(at *timestamppb.Timestamp) *rentalv1.GoneFact {
		return &rentalv1.GoneFact{Kind: "image", ConfirmedGoneAt: at}
	}
	for name, c := range map[string]struct {
		state computersv1.ComputerState
		had   []*rentalv1.GoneFact
		want  tasksv1.TaskState
	}{
		"its disk is still charged":        {charging, []*rentalv1.GoneFact{server(gone), {Kind: "disk"}}, needsComputer},
		"so is an image it once came from": {charging, []*rentalv1.GoneFact{server(gone), image(gone), {Kind: "disk"}}, needsComputer},
		"its server is still charged":      {charging, []*rentalv1.GoneFact{server(there)}, running},
		"one of its two servers is gone":   {charging, []*rentalv1.GoneFact{server(gone), server(there)}, running},
		"it is about to be parked":         {charging, []*rentalv1.GoneFact{server(gone), image(there)}, running},
		"nothing says what it had":         {charging, nil, running},
		"its image is being saved":         {parking, []*rentalv1.GoneFact{server(there)}, waitsFor},
		"parked":                           {parked, []*rentalv1.GoneFact{server(gone), image(there)}, waitsFor},
		"on its way back":                  {returning, []*rentalv1.GoneFact{server(gone), image(there)}, waitsFor},
	} {
		t.Run(name, func(t *testing.T) {
			w := onRental(t)
			busy, later := w.plan("busy", "rental:1", command(now())), w.plan("later", "rental:1", command(when(w.now.Add(time.Hour))))
			w.starts(busy)
			w.computers["here"].memory, w.computers["here"].free = 64*gib, 64*gib
			w.computers["cloud"].node.Online = false
			w.compute.computers[0].State, w.compute.gone = c.state, c.had
			w.follow()
			w.state(busy.Id, c.want)
			if leaves := c.want == needsComputer; (w.get(later.Id).ComputerId != "rental:1") != leaves {
				t.Errorf("what was planned there: %v", w.get(later.Id))
			}
		})
	}
}

func TestATaskGoesOnWithItsParkedComputer(t *testing.T) {
	w := onRental(t)
	busy := w.plan("busy", "rental:1", command(now()))
	w.starts(busy)
	cloud := w.computers["cloud"]
	cloud.node.Online, w.compute.computers[0].State = false, computersv1.ComputerState_COMPUTER_STATE_PARKED
	w.follow()
	if got := w.state(busy.Id, waitsFor); !strings.Contains(got.HoldDetail, "Graphics box is parked") {
		t.Fatalf("it does not say what it waits for: %v", got)
	}
	cloud.node.Online, w.compute.computers[0].State = true, computersv1.ComputerState_COMPUTER_STATE_ON
	w.follow()
	if got := w.state(busy.Id, running); got.ComputerId != "rental:1" || got.Stale || total(cloud) != 1 {
		t.Fatalf("back on its own computer: %v, started %d times", got, total(cloud))
	}
}

func TestATaskOnARentalThatWasLostSaysSo(t *testing.T) {
	w := onRental(t)
	busy := w.plan("busy", "rental:1", command(now()))
	w.starts(busy)
	w.ends(computersv1.ComputerState_COMPUTER_STATE_NOT_ANSWERING)
	delete(w.computers, "cloud")
	w.follow()
	if got := w.state(busy.Id, failed); got.Failure.Kind != "computer_lost" {
		t.Fatalf("failure = %v", got.Failure)
	}
}

// The first record is one that a queue without failure kinds left behind.
func TestATaskNobodySawEndIsNotCalledFailed(t *testing.T) {
	for name, record := range map[string]*capacityv1.QueuedJob{
		"a queue without failure kinds": {Reason: "lease expired on the final attempt (1/1)"},
		"a queue with them":             {Reason: "its runner stopped answering on the final attempt (1 of 1)", FailureKind: "lease_lost"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, "mac")
			task := w.plan("long", "node:mac", command(now()))
			job := w.computers["mac"].jobs[task.Id+".1"]
			job.State, job.Reason, job.FailureKind, job.CompletedAt = "failed", record.Reason, record.FailureKind, w.now.Format(time.RFC3339)
			w.turn()
			got := w.state(task.Id, failed).Failure
			if got.Kind != "computer_lost" || got.Detail != "It may have finished, or may still be running. Running it again may do the work twice." {
				t.Fatalf("failure = %v", got)
			}
			w.now = w.now.Add(time.Hour)
			w.turn()
			if total(w.computers["mac"]) != 1 {
				t.Fatalf("started %d times without being asked", total(w.computers["mac"]))
			}
		})
	}
}

func TestATaskThatDidFailSaysWhy(t *testing.T) {
	w := newWorld(t, "mac")
	task := w.plan("broken", "node:mac", command(now()))
	job := w.computers["mac"].jobs[task.Id+".1"]
	job.State, job.Reason, job.CompletedAt = "failed", "exit status 3", w.now.Format(time.RFC3339)
	w.turn()
	if got := w.state(task.Id, failed).Failure; got.Kind == "computer_lost" || got.Detail != "exit status 3" {
		t.Fatalf("failure = %v", got)
	}
}

type otherApp struct{ err error }

func (otherApp) App() string { return "scenario-to-cloud" }
func (o otherApp) Tasks(context.Context, tasks.Place) ([]*tasksv1.Task, error) {
	return []*tasksv1.Task{{Id: "app:site", State: tasksv1.TaskState_TASK_STATE_ALWAYS_ON}}, o.err
}

func TestAnAppThatCannotBeReadIsNamed(t *testing.T) {
	w := newWorld(t)
	w.restart(otherApp{})
	if list := w.list(); len(list.Tasks) != 1 || list.Tasks[0].OwnerApp != "scenario-to-cloud" || len(list.UnreadApps) != 0 {
		t.Fatalf("list = %v", list)
	}
	w.restart(otherApp{err: errors.New("down")})
	if list := w.list(); len(list.UnreadApps) != 1 || list.UnreadApps[0] != "scenario-to-cloud" {
		t.Fatalf("an unread app is not named: %v", list)
	}
}

// Moving off a computer waits until every app's work was read, so an app that
// is not there must not hold it up, and one that is only off must.
func TestOnlyAnInstalledAppCanBeUnread(t *testing.T) {
	const app = "scenario-to-cloud"
	repo, home := repocontracttest.NewRepoFixture(t), t.TempDir()
	repo.WriteRepoContract(t)
	t.Setenv("VROOLI_SOURCE_ROOT", "")
	t.Setenv("VROOLI_ROOT", repo.Root)
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
	if root, err := repocontract.ResolveRepoRoot(); err != nil || root != repo.Root {
		t.Fatalf("the test looks in %s, %v", root, err)
	}
	contract, err := repocontract.LoadDefault(repo.Root)
	if err != nil {
		t.Fatal(err)
	}
	apps, err := contract.AppsRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	named := func(when string, want int) {
		t.Helper()
		w := newWorld(t)
		w.service = tasks.New(tasks.Options{DB: w.db, Fleet: w, Compute: w.compute, Sources: []tasks.Source{otherApp{err: errors.New("no answer")}}, Installed: tasks.InstalledHere})
		for _, who := range []tasks.Caller{someone, {Who: &tasksv1.Who{Kind: "agent", Id: "run-1"}}} {
			list, err := w.service.List(context.Background(), who, &tasksv1.ListTasksRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if len(list.UnreadApps) != want {
				t.Errorf("%s, a %s is told unread = %v, want %d", when, who.Who.Kind, list.UnreadApps, want)
			}
		}
	}
	named("not installed", 0)
	pointer := filepath.Join(apps, app, repocontract.AppPointerFile)
	repocontracttest.WriteFile(t, pointer, "damaged")
	named("installed, but its files are damaged", 1)
	if err := os.Remove(pointer); err != nil {
		t.Fatal(err)
	}
	repo.WriteScenarioStub(t, app)
	named("installed and off", 1)
}

func TestATrialEndsAfterFiveMinutesWithAMeasurement(t *testing.T) {
	w := newWorld(t, "mac")
	mac := w.computers["mac"]
	spec := command(nil)
	spec.Need.Expected = durationpb.New(3 * time.Hour)
	trial, err := w.service.StartTrial(context.Background(), someone, &tasksv1.StartTrialRequest{IdempotencyKey: "k", Spec: spec, ComputerId: "node:mac"})
	if err != nil {
		t.Fatal(err)
	}
	job := mac.jobs[trial.Id]
	if job.LimitSeconds != 300 {
		t.Fatalf("limit = %v", job.LimitSeconds)
	}
	job.State, job.FailureKind, job.StartedAt, job.CompletedAt = "failed", "time_limit", w.now.Format(time.RFC3339), w.now.Add(5*time.Minute).Format(time.RFC3339)
	job.Peak = &capacityv1.DeferredDemand{RamBytes: 7 * gib}
	trial, err = w.service.GetTrial(context.Background(), trial.Id)
	if err != nil || trial.State != "measured" || trial.Measured.MemoryBytes != 7*gib || trial.Failure != nil {
		t.Fatalf("trial = %v, %v", trial, err)
	}
}

func TestAListOfThirtyComputersDoesNotWaitForTheDeadOnes(t *testing.T) {
	w := newWorld(t)
	for i := range 29 {
		id := fmt.Sprintf("pc%d", i)
		w.add(id, false)
		w.plan(id, "node:"+id, command(now()))
	}
	w.computers["pc3"].hangs, w.computers["pc7"].hangs = true, true
	began := time.Now()
	list := w.list()
	if took := time.Since(began); took > 4*time.Second || len(list.Tasks) != 29 || len(list.UnreadComputerIds) != 2 {
		t.Fatalf("%d tasks, unread %v, after %v", len(list.Tasks), list.UnreadComputerIds, took)
	}
	stale := 0
	for _, task := range list.Tasks {
		if task.Stale {
			stale++
		}
	}
	if stale != 2 {
		t.Fatalf("%d old answers, want the two computers that did not answer", stale)
	}
	began = time.Now()
	if w.list(); time.Since(began) > time.Second {
		t.Fatalf("the next list waited for them again: %v", time.Since(began))
	}
}

// A person who has not signed in plans on their own computer. What rents asks
// them to sign in, and leaves nothing behind.
func TestOnlyRentingAsksForASignIn(t *testing.T) {
	w := newWorld(t, "tower")
	w.with(&tasks.ComputeManager{
		Resolve: func(context.Context, string) (string, error) { return "", errors.New("nothing may be sent") },
		Session: func(context.Context) (string, error) { return "Bearer stored", nil },
	})
	w.plan("mine", "node:tower", command(now()))
	_, err := w.service.Plan(context.Background(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: "rents", Spec: command(now()), RentalDigest: "reviewed"})
	if connect.CodeOf(err) != connect.CodeUnauthenticated || !strings.Contains(err.Error(), "sign in to rent") {
		t.Fatalf("renting without a sign-in: %v", err)
	}
	listed, err := w.service.List(context.Background(), someone, &tasksv1.ListTasksRequest{})
	if err != nil || len(listed.Tasks) != 1 {
		t.Fatalf("%d tasks are listed, %v", len(listed.GetTasks()), err)
	}
}

// Compute Manager learns late that System Monitor runs on a new rental. The
// rental itself knows.
func TestARentalWhoseQueueAnswersTakesTasks(t *testing.T) {
	for _, bare := range []bool{false, true} {
		w := onRental(t)
		w.compute.computers[0].HasSystemMonitor, w.computers["cloud"].bare = false, bare
		found, err := w.service.Places(context.Background(), someone, &tasksv1.FindPlacesRequest{Spec: command(now())})
		if err != nil || len(found) != 1 {
			t.Fatalf("%v, %v", found, err)
		}
		if found[0].Fits == bare || bare && found[0].Short[0].Kind != "program" {
			t.Errorf("without System Monitor %t: %v", bare, found[0])
		}
	}
}
