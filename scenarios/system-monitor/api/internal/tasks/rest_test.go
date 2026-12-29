package tasks_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/folders/carrier"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

// left are the jobs a computer's queue would still start or go on with.
func (c *computer) left() (ids []string) {
	for id, job := range c.jobs {
		if job.State == "queued" || job.State == "running" {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (w *world) rest() *tasksv1.RestTasksResponse {
	w.t.Helper()
	said, err := w.service.Rest(context.Background(), someone, "rental:1")
	if err != nil {
		w.t.Fatal(err)
	}
	if said.Resting != (len(said.Ending) == 0) {
		w.t.Fatalf("resting is %t with %v still ending", said.Resting, said.Ending)
	}
	return said
}

func (w *world) isParking() {
	w.compute.computers[0].State = computersv1.ComputerState_COMPUTER_STATE_PARKING
}

func ids(tasks []*tasksv1.RestingTask) (out []string) {
	for _, t := range tasks {
		out = append(out, t.Id)
	}
	return out
}

// parks saves an image the way Compute Manager does, and takes the server away.
func (w *world) parks() {
	w.t.Helper()
	w.isParking()
	for range 3 {
		if w.rest().Resting {
			break
		}
		w.follow()
	}
	if left := w.computers["cloud"].left(); !w.rest().Resting || len(left) != 0 {
		w.t.Fatalf("%v would be in the image", left)
	}
	// The server goes on for a while after its image is saved.
	w.follow()
	if left := w.computers["cloud"].left(); len(left) != 0 {
		w.t.Fatalf("%v came after the image was saved", left)
	}
	// Without its server it is no computer of Bridge's any more.
	c := w.compute.computers[0]
	w.away = w.computers["cloud"]
	delete(w.computers, "cloud")
	c.State, c.NodeId = computersv1.ComputerState_COMPUTER_STATE_PARKED, ""
	w.follow()
}

// isBack makes a server from the image. It is on for a while before it joins,
// and Bridge takes it for a computer it never saw.
func (w *world) isBack() {
	c := w.compute.computers[0]
	for _, state := range []computersv1.ComputerState{computersv1.ComputerState_COMPUTER_STATE_RETURNING, computersv1.ComputerState_COMPUTER_STATE_ON} {
		c.State = state
		w.follow()
	}
	w.away.node.ID, c.NodeId = "cloud again", "cloud again"
	w.computers["cloud again"] = w.away
	w.follow()
}

func everyDay(at time.Time) *tasksv1.TaskSpec {
	spec := command(when(at))
	spec.Repeat = &tasksv1.Repeat{Rule: tasksv1.RepeatRule_REPEAT_RULE_DAILY, TimeZone: "UTC"}
	return spec
}

func TestParkedTasksRunOnceWhenTheirComputerIsBack(t *testing.T) {
	w := onRental(t)
	cloud := w.computers["cloud"]
	busy := w.plan("busy", "rental:1", command(now()))
	w.starts(busy)
	missed := w.plan("missed", "rental:1", command(when(w.now.Add(time.Hour))))
	every := w.plan("every", "rental:1", everyDay(w.now.Add(2*time.Hour)))
	far := w.plan("far", "rental:1", command(when(w.now.Add(30*24*time.Hour))))
	w.parks()
	if got := w.state(busy.Id, waitsFor); !strings.Contains(got.HoldDetail, "Graphics box is parked") || got.FinishedAt != nil || got.Failure != nil {
		t.Errorf("it does not say what it waits for: %v", got)
	}
	if got := w.state(missed.Id, waitsFor); !got.StartsAt.AsTime().Equal(missed.Spec.When.GetAt().AsTime()) {
		t.Errorf("its time is shown as %v", got.StartsAt)
	}

	w.now = w.now.Add(3*24*time.Hour + 30*time.Minute)
	before := total(cloud)
	w.isBack()
	if n := total(cloud) - before; n != 4 {
		t.Fatalf("%d jobs were sent for 4 tasks: %v", n, cloud.left())
	}
	ran := cloud.work(w.now, nil)
	w.turn()
	w.turn()
	if len(ran) != 3 {
		t.Errorf("%v ran, want each task whose time came once", ran)
	}
	for _, id := range []string{busy.Id, missed.Id} {
		w.state(id, done)
	}
	if next := w.state(every.Id, planned).StartsAt.AsTime(); !next.Equal(every.Spec.When.GetAt().AsTime().Add(3 * 24 * time.Hour)) {
		t.Errorf("its next round is at %v", next)
	}
	w.state(far.Id, planned)
	w.now = w.now.Add(time.Hour)
	w.turn()
	if again := cloud.work(w.now, nil); len(again) != 0 {
		t.Errorf("%v ran twice", again)
	}
}

// Nothing a person changes while a computer is parked waits for that computer.
func TestATaskCanBeChangedWhileItsComputerIsParked(t *testing.T) {
	w := onRental(t)
	cloud, here := w.computers["cloud"], w.computers["here"]
	here.memory, here.free = 32*gib, 32*gib
	soon := command(when(w.now.Add(time.Hour)))
	busy, busyToo := w.plan("busy", "rental:1", command(now())), w.plan("busy too", "rental:1", command(now()))
	w.starts(busy)
	w.starts(busyToo)
	off, elsewhere, later, skipped := w.plan("off", "rental:1", soon), w.plan("elsewhere", "rental:1", soon), w.plan("later", "rental:1", soon), w.plan("skipped", "rental:1", everyDay(w.now.Add(time.Hour)))
	w.parks()

	for _, task := range []*tasksv1.Task{busy, off} {
		w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}})
	}
	for _, task := range []*tasksv1.Task{busyToo, elsewhere} {
		moved := w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_Move{Move: &tasksv1.MoveTo{ComputerId: "node:here"}}})
		if moved.ComputerId != "node:here" || moved.State != planned {
			t.Errorf("moved to %s, %v", moved.ComputerId, moved.State)
		}
	}
	next := w.now.Add(5 * 24 * time.Hour)
	w.must(&tasksv1.UpdateTaskRequest{Id: later.Id, Action: &tasksv1.UpdateTaskRequest_Reschedule{Reschedule: when(next)}})
	w.must(&tasksv1.UpdateTaskRequest{Id: skipped.Id, Action: &tasksv1.UpdateTaskRequest_SkipNext{SkipNext: true}})
	if got := here.left(); len(got) != 2 {
		t.Errorf("%v wait here, want the two that moved", got)
	}

	w.now = w.now.Add(2 * time.Hour)
	w.isBack()
	if ran := cloud.work(w.now, nil); len(ran) != 0 {
		t.Errorf("%v ran after the return, though it was cancelled, moved or given another time", ran)
	}
	if got := w.state(later.Id, planned).StartsAt.AsTime(); !got.Equal(next) {
		t.Errorf("it starts at %v", got)
	}
	w.state(busy.Id, stopped)
}

func TestTasksGoOnWhenParkingFails(t *testing.T) {
	w := onRental(t)
	busy := w.plan("busy", "rental:1", command(now()))
	w.starts(busy)
	w.isParking()
	w.rest()
	w.compute.computers[0].State = computersv1.ComputerState_COMPUTER_STATE_ON
	// The list Compute Manager gave a moment ago does not know of the parking.
	w.service.FollowRentals(context.Background())
	w.service.Turn(context.Background())
	if left := w.computers["cloud"].left(); len(left) != 0 {
		t.Fatalf("%v went back at once", left)
	}
	w.isParking()
	if said := w.rest(); !slices.Equal(ids(said.Ending), []string{busy.Id}) || said.Ending[0].Title != "Count" {
		t.Errorf("it says %v, want the task named while it saves its work", said)
	}
	w.restart()
	w.follow()
	if said := w.rest(); !said.Resting || !slices.Equal(ids(said.StartsOver), []string{busy.Id}) {
		t.Errorf("it says %v, want to hear that the task starts over", said)
	}
	if left := w.computers["cloud"].left(); len(left) != 0 {
		t.Fatalf("%v was sent to a computer that is being parked", left)
	}
	w.compute.computers[0].State = computersv1.ComputerState_COMPUTER_STATE_ON
	w.follow()
	if left := w.computers["cloud"].left(); len(left) != 1 {
		t.Fatalf("%v is in its queue, want the task back", left)
	}
	w.state(busy.Id, planned)
}

func TestAComputerThatDoesNotAnswerCannotBeRested(t *testing.T) {
	w := onRental(t)
	w.plan("later", "rental:1", command(when(w.now.Add(time.Hour))))
	w.isParking()
	w.computers["cloud"].node.Online = false
	if _, err := w.service.Rest(context.Background(), someone, "rental:1"); err == nil || !strings.Contains(err.Error(), "does not answer") {
		t.Fatalf("err = %v, want a no: its queue would be in the image", err)
	}
	w.computers["cloud"].node.Online = true
	agent := tasks.Caller{Who: &tasksv1.Who{Kind: "agent", Id: "run-1"}}
	if _, err := w.service.Rest(context.Background(), agent, "rental:1"); err == nil {
		t.Error("an agent took a person's tasks off a computer")
	}
}

// What a task saved in its folder before it was parked may be the only copy.
func TestAnInterruptedTaskKeepsItsFolder(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		w := onRental(t)
		b := w.withBridge()
		spec, _ := withFolder(t)
		busy := w.plan("busy", "rental:1", spec)
		_, sent := b.only(t, "send")
		sent.State = carrier.Sent
		w.turn()
		cloud := w.computers["cloud"]
		dir := cloud.dir
		w.starts(busy)
		w.parks()
		if canceled {
			w.must(&tasksv1.UpdateTaskRequest{Id: busy.Id, Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}})
		}
		w.isBack()
		w.turn()
		if len(b.removed) != 0 {
			t.Fatalf("canceled %t: its folder was removed", canceled)
		}
		if canceled {
			if id, _ := b.only(t, "return"); b.asked[id].There != "task-"+busy.Id+".1" || b.asked[id].NodeID != "cloud again" {
				t.Errorf("%q comes home from %q, want the folder it worked in, from where it is now", b.asked[id].There, b.asked[id].NodeID)
			}
			continue
		}
		if again := cloud.dir; dir == "" || again != dir || len(cloud.left()) != 1 {
			t.Errorf("it starts over in %q, want %q", again, dir)
		}
	}
}

// The order to bring files home by the end was for a server that is gone. The
// one made from its image gets its own.
func TestAComputerThatIsBackIsAskedAgainForItsFiles(t *testing.T) {
	w := onRental(t)
	b := w.withBridge()
	w.compute.computers[0].Rental = &computersv1.RentalTerms{RentalId: "1", EndsAt: timestamppb.New(w.now.Add(6 * time.Hour))}
	spec, _ := withFolder(t)
	busy := w.plan("busy", "rental:1", spec)
	_, sent := b.only(t, "send")
	sent.State = carrier.Sent
	w.turn()
	w.starts(busy)
	w.turn()
	first, prepared := b.only(t, "return")
	prepared.State, prepared.Reason = carrier.Waiting, "prepared"
	w.turn()
	w.parks()
	w.isBack()
	w.away.begin(w.now)
	w.turn()
	w.turn()
	var orders []string
	for key, back := range b.asked {
		if back.NodeID == "cloud again" {
			orders = append(orders, key)
		}
	}
	if len(orders) != 1 || orders[0] == first {
		t.Fatalf("its files are asked for with %v, after %q", orders, first)
	}
	if slices.Contains(b.called, first) {
		t.Error("files were called home from a server that is gone")
	}
}

// A person who ended a rental chooses where interrupted work starts over.
func TestAnInterruptedTaskWaitsWhenItsParkedComputerIsEnded(t *testing.T) {
	w := onRental(t)
	w.computers["here"].memory, w.computers["here"].free = 32*gib, 32*gib
	busy := w.plan("busy", "rental:1", command(now()))
	w.starts(busy)
	w.parks()
	w.ends(computersv1.ComputerState_COMPUTER_STATE_ENDED)
	w.follow()
	if got := w.state(busy.Id, needsComputer); got.ComputerId != "" {
		t.Errorf("it went to %s by itself", got.ComputerId)
	}
	if left := w.computers["here"].left(); len(left) != 0 {
		t.Errorf("%v started elsewhere", left)
	}
}

func TestAnAnswerThatIsLostDoesNotCountAsRested(t *testing.T) {
	w := onRental(t)
	cloud := w.computers["cloud"]
	cloud.deaf = true
	w.plan("lost", "rental:1", command(when(w.now.Add(time.Hour))))
	w.isParking()
	if _, err := w.service.Rest(context.Background(), someone, "rental:1"); err == nil {
		t.Fatal("it counts as rested, and its queue may have the task")
	}
	cloud.deaf = false
	w.follow()
	if said := w.rest(); !said.Resting || len(cloud.left()) != 0 {
		t.Fatalf("it says %v, left %v", said, cloud.left())
	}
}

// Compute Manager has the owner's yes. Without it a call changes nothing.
func TestOnlyAComputerThatIsBeingParkedIsRested(t *testing.T) {
	w := onRental(t)
	w.plan("later", "rental:1", command(when(w.now.Add(time.Hour))))
	before := w.computers["cloud"].left()
	for state, mute := range map[computersv1.ComputerState]error{
		computersv1.ComputerState_COMPUTER_STATE_ON: nil, computersv1.ComputerState_COMPUTER_STATE_ENDING: nil,
		computersv1.ComputerState_COMPUTER_STATE_PARKING: errors.New("Compute Manager is off"),
	} {
		w.compute.computers[0].State, w.compute.mute = state, mute
		if _, err := w.service.Rest(context.Background(), someone, "rental:1"); err == nil {
			t.Errorf("%v (%v): its tasks were taken off it", state, mute)
		}
	}
	w.compute.mute = nil
	w.compute.computers[0].State = computersv1.ComputerState_COMPUTER_STATE_ON
	w.follow()
	if left := w.computers["cloud"].left(); len(before) != 1 || !slices.Equal(left, before) {
		t.Errorf("%v is in its queue, want %v", left, before)
	}
}

// What a computer's queue still has counts, not what this app remembers.
func TestTheQueueItselfSaysWhatIsLeft(t *testing.T) {
	w := onRental(t)
	cloud := w.computers["cloud"]
	over := w.plan("over", "rental:1", command(now()))
	cloud.work(w.now, nil)
	w.turn()
	w.state(over.Id, done)
	for _, job := range cloud.jobs {
		job.State, job.CompletedAt = "queued", "" // It lost its last minutes.
	}
	cloud.jobs["by-hand"] = &capacityv1.QueuedJob{Id: "by-hand", State: "running"}
	// A person has to hear before they park what would run twice.
	w.follow()
	var listed []string
	for _, task := range w.list().Tasks {
		if strings.HasPrefix(task.Id, "queue:") && task.ComputerId == "rental:1" {
			listed = append(listed, task.Id)
		}
	}
	w.isParking()
	if said := w.rest(); said.Resting || !slices.Equal(ids(said.Ending), []string{over.Id}) {
		t.Errorf("it says %v while the queue has the task", said)
	}
	if said := w.rest(); !said.Resting || len(said.Staying) != 1 || !slices.Equal(ids(said.Staying), listed) {
		t.Errorf("it says %v, want to hear that what the list showed stays: %v", said, listed)
	}
	if left := cloud.left(); !slices.Equal(left, []string{"by-hand"}) {
		t.Errorf("%v is left, want the work of that computer itself untouched", left)
	}
}

func TestATrialIsNotInTheImage(t *testing.T) {
	w := onRental(t)
	cloud := w.computers["cloud"]
	try := func(key string) error {
		_, err := w.service.StartTrial(context.Background(), someone, &tasksv1.StartTrialRequest{IdempotencyKey: key, Spec: command(now()), ComputerId: "rental:1"})
		return err
	}
	if err := try("runs"); err != nil {
		t.Fatal(err)
	}
	cloud.begin(w.now)
	running := cloud.left()
	cloud.deaf = true
	if err := try("lost"); err == nil {
		t.Fatal("nobody heard that it started")
	}
	cloud.deaf = false
	for _, id := range cloud.left() {
		if !slices.Contains(running, id) {
			delete(cloud.jobs, id) // It is still on its way.
		}
	}
	w.isParking()
	if said := w.rest(); len(said.Ending) != 2 {
		t.Errorf("it says %v, want both trials named", said)
	}
	if err := try("lost"); err == nil {
		t.Error("a trial was sent to a computer that is being parked")
	}
	w.now = w.now.Add(2 * time.Minute)
	if said := w.rest(); !said.Resting || len(cloud.left()) != 0 {
		t.Errorf("it says %v, left %v", said, cloud.left())
	}
}
