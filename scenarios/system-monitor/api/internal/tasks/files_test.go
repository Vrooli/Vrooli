package tasks_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/folders/carrier"
	"github.com/vrooli/api-core/nodereach"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

// bridge carries folders in name only. The test says how each one goes.
type bridge struct {
	moves  map[string]*artifactsv1.FolderTransfer // by key
	asked  map[string]carrier.Return
	begun  map[string]int
	called []string
	// removed are the sent folders that were to be taken away.
	removed []string
	// fails is why files do not come home.
	fails  string
	away   bool
	refuse string
}

func (b *bridge) begin(key, node string, state artifactsv1.FolderState, reason string) (*artifactsv1.FolderTransfer, error) {
	if b.away {
		return nil, errors.New("no route")
	}
	if b.refuse != "" {
		return nil, &nodereach.Error{Kind: nodereach.ErrMissingScope, Final: true, Detail: b.refuse}
	}
	if b.moves[key] == nil {
		b.moves[key] = &artifactsv1.FolderTransfer{Id: key, NodeId: node, State: state, Reason: reason}
		b.begun[key]++
	}
	return b.moves[key], nil
}

func (b *bridge) Send(_ context.Context, key, node, here, there string, _ folders.IfThere) (*artifactsv1.FolderTransfer, error) {
	t, err := b.begin(key, node, carrier.Sending, "")
	if err == nil {
		t.HerePath, t.TherePath = here, "/srv/files/"+there
	}
	return t, err
}

func (b *bridge) Return(_ context.Context, r carrier.Return) (*artifactsv1.FolderTransfer, error) {
	state, reason := carrier.Returning, ""
	if !r.LeaveAt.IsZero() {
		state, reason = carrier.Waiting, "prepared"
	}
	if _, known := b.asked[r.Key]; !known {
		b.asked[r.Key] = r
	}
	return b.begin(r.Key, r.NodeID, state, reason)
}

func (b *bridge) StartReturn(_ context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	b.called = append(b.called, id)
	if t := b.moves[id]; t.State == carrier.Waiting {
		t.State, t.Reason = carrier.Returning, ""
	}
	return b.moves[id], nil
}

func (b *bridge) ChangeReturn(_ context.Context, id string, leaveAt time.Time, standby string, _ int64) (*artifactsv1.FolderTransfer, error) {
	r := b.asked[id]
	r.LeaveAt, r.Standby = leaveAt, standby
	b.asked[id] = r
	return b.moves[id], nil
}

func (b *bridge) Status(_ context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	return b.moves[id], nil
}

func (b *bridge) Cancel(_ context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	b.moves[id].State, b.moves[id].Reason = carrier.Failed, "cancelled"
	return b.moves[id], nil
}

func (b *bridge) RemoveSent(_ context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	if b.away {
		return nil, errors.New("no route")
	}
	b.removed = append(b.removed, id)
	return b.moves[id], nil
}

func (w *world) withBridge() *bridge {
	b := &bridge{moves: map[string]*artifactsv1.FolderTransfer{}, asked: map[string]carrier.Return{}, begun: map[string]int{}}
	w.service = tasks.New(tasks.Options{DB: w.db, Fleet: w, Compute: w.compute, Folders: b, Now: func() time.Time { return w.now }})
	return b
}

func (b *bridge) only(t *testing.T, end string) (string, *artifactsv1.FolderTransfer) {
	t.Helper()
	for key, move := range b.moves {
		if strings.HasSuffix(key, ":"+end) {
			return key, move
		}
	}
	t.Fatalf("no %s was asked for: %v", end, b.moves)
	return "", nil
}

func withFolder(t *testing.T) (*tasksv1.TaskSpec, string) {
	t.Helper()
	send, back := t.TempDir(), filepath.Join(t.TempDir(), "results")
	if err := os.WriteFile(filepath.Join(send, "scene.blend"), make([]byte, 1000), 0o644); err != nil {
		t.Fatal(err)
	}
	spec := command(now())
	spec.Command.Dir = "render"
	spec.Files = &tasksv1.Files{SendPath: send, ReturnPath: back}
	return spec, back
}

func (w *world) files(id, state, place string) *tasksv1.Task {
	w.t.Helper()
	task := w.get(id)
	if f := task.Spec.Files; f.State != state || f.Place != place {
		w.t.Fatalf("files are %q at %q, want %q at %q", f.State, f.Place, state, place)
	}
	return task
}

func TestAFolderGoesBeforeTheTaskAndComesBackAfterIt(t *testing.T) {
	w := newWorld(t, "far")
	b := w.withBridge()
	spec, back := withFolder(t)
	task := w.plan("k", "node:far", spec)
	if task.Spec.Files.SendBytes != 1000 {
		t.Fatalf("it measures %d bytes", task.Spec.Files.SendBytes)
	}
	w.turn()
	if w.files(task.Id, "sending", ""); len(w.computers["far"].jobs) != 0 {
		t.Fatal("the task was started before its files were there")
	}
	_, sent := b.only(t, "send")
	sent.State = carrier.Sent
	w.turn()
	if w.files(task.Id, "sent", ""); len(w.computers["far"].jobs) != 1 {
		t.Fatal("its files are there and it does not run")
	}
	if len(b.moves) != 1 {
		t.Fatal("that computer stays, so nothing has to come back before the end")
	}
	w.computers["far"].work(w.now, nil)
	w.turn()
	w.turn()
	key, returned := b.only(t, "return")
	if r := b.asked[key]; r.Here != back || r.NodeID != "far" || r.IfThere != folders.IfThereKeepBoth || !r.LeaveAt.IsZero() {
		t.Fatalf("%+v", r)
	}
	w.files(task.Id, "returning", "")
	w.state(task.Id, tasksv1.TaskState_TASK_STATE_DONE)
	returned.State = carrier.Home
	w.turn()
	w.files(task.Id, "home", "")
	for key, n := range b.begun {
		if n != 1 {
			t.Fatalf("%s started %d times", key, n)
		}
	}
}

func TestARentalKnowsWhenItsFilesMustLeaveBeforeThisComputerGoesOff(t *testing.T) {
	w := newWorld(t, "rented", "watcher")
	b := w.withBridge()
	end := w.now.Add(3 * time.Hour)
	rental := &computersv1.RentalTerms{RentalId: "r1", EndsAt: timestamppb.New(end)}
	w.compute.computers = []*computersv1.Computer{
		{Id: "node:here", NodeId: "here", Name: "here", ThisComputer: true, HasSystemMonitor: true},
		{Id: "node:watcher", NodeId: "watcher", Name: "Harbor", IsWatcher: true, HasSystemMonitor: true},
		{Id: "node:rented", NodeId: "rented", Name: "rented", Rental: rental, HasSystemMonitor: true},
	}
	spec, _ := withFolder(t)
	task := w.plan("k", "node:rented", spec)
	_, sent := b.only(t, "send")
	sent.State = carrier.Sent
	w.turn()
	w.computers["rented"].begin(w.now)
	w.turn()
	key, returned := b.only(t, "return")
	r := b.asked[key]
	if r.Standby != "watcher" || !r.LeaveAt.Before(end) || r.LeaveAt.Before(end.Add(-time.Hour)) {
		t.Fatalf("it leaves at %v for %q, and the rental ends at %v", r.LeaveAt, r.Standby, end)
	}
	w.files(task.Id, "sent", "")

	rental.EndsAt = timestamppb.New(end.Add(time.Hour))
	returned.Bytes = 20 << 30
	w.turn()
	w.turn()
	if later := b.asked[key].LeaveAt; !later.After(r.LeaveAt) || end.Add(time.Hour).Sub(later) < carrier.Takes(20<<30) {
		t.Fatalf("the rental got an hour longer and holds 20 GB, and they leave at %v", later)
	}

	returned.State, returned.Reason, returned.PlaceName = carrier.Waiting, "held", "Harbor"
	w.turn()
	w.files(task.Id, "waiting", "Harbor")
	returned.State, returned.Reason, returned.PlaceName = carrier.Home, "", ""
	w.turn()
	w.files(task.Id, "home", "")
}

func TestAFinishedTaskStaysFinishedWhenItsFilesDoNot(t *testing.T) {
	w := newWorld(t, "far")
	b := w.withBridge()
	spec, _ := withFolder(t)
	task := w.plan("k", "node:far", spec)
	_, sent := b.only(t, "send")
	sent.State = carrier.Sent
	w.turn()
	w.computers["far"].work(w.now, nil)
	w.turn()
	w.turn()
	_, returned := b.only(t, "return")
	returned.State, returned.Reason = carrier.Failed, "no_room"
	w.turn()
	w.files(task.Id, "failed", "")
	w.state(task.Id, tasksv1.TaskState_TASK_STATE_DONE)
}

func TestAFolderThatCannotBeSentStopsTheTask(t *testing.T) {
	w := newWorld(t, "far")
	b := w.withBridge()
	spec, _ := withFolder(t)
	spec.Files.SendPath = filepath.Join(t.TempDir(), "not-there")
	if _, err := w.service.Plan(context.Background(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: "a", Spec: spec, ComputerId: "node:far"}); err == nil {
		t.Fatal("a folder that is not there was accepted")
	}
	spec, _ = withFolder(t)
	b.refuse = "that computer only shows itself"
	if _, err := w.service.Plan(context.Background(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: "b", Spec: spec, ComputerId: "node:far"}); err == nil {
		t.Fatal("a refusal was not told")
	}
	b.refuse, b.away = "", true
	if _, err := w.service.Plan(context.Background(), someone, &tasksv1.PlanTaskRequest{IdempotencyKey: "c", Spec: spec, ComputerId: "node:far"}); err != nil {
		t.Fatalf("Bridge was away for a moment: %v", err)
	}
	b.away = false
	w.turn()
	b.only(t, "send")
	if len(w.computers["far"].jobs) != 0 {
		t.Fatal("it runs without its files")
	}
}

func TestOnThisComputerTheFolderIsUsedWhereItIs(t *testing.T) {
	w := newWorld(t)
	b := w.withBridge()
	spec, _ := withFolder(t)
	task := w.plan("k", "node:here", spec)
	w.computers["here"].work(w.now, nil)
	w.turn()
	if w.files(task.Id, "home", ""); len(b.moves) != 0 {
		t.Fatal("it was carried to where it already is")
	}
}

func TestCallingATaskOffStopsItsFolder(t *testing.T) {
	w := newWorld(t, "far")
	b := w.withBridge()
	spec, _ := withFolder(t)
	task := w.plan("k", "node:far", spec)
	w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}})
	w.turn()
	if _, sent := b.only(t, "send"); sent.State != carrier.Failed {
		t.Fatalf("it is still on its way: %v", sent.State)
	}
	w.files(task.Id, "none", "")
}

// home runs a task on the far computer and brings its files back.
func (w *world) home(b *bridge, round int) {
	w.t.Helper()
	for range 2 {
		w.turn()
		for key, m := range b.moves {
			if strings.HasSuffix(key, ":send") && m.State == carrier.Sending {
				m.State = carrier.Sent
			}
		}
	}
	w.computers["far"].work(w.now, nil)
	w.turn()
	w.turn()
	for key, m := range b.moves {
		switch {
		case !strings.HasSuffix(key, ":return") || m.State == carrier.Failed:
		case b.fails != "":
			m.State, m.Reason = carrier.Failed, b.fails
		default:
			m.State = carrier.Home
		}
	}
	w.turn()
	w.turn()
	if n := len(b.asked); n != round {
		w.t.Fatalf("%d rounds came home, want %d", n, round)
	}
}

func TestTheFolderOnTheOtherComputerGoesAWeekAfterItsFilesAreHome(t *testing.T) {
	w := newWorld(t, "far")
	b := w.withBridge()
	spec, _ := withFolder(t)
	task := w.plan("k", "node:far", spec)
	w.home(b, 1)
	goes := w.files(task.Id, "home", "").Spec.Files.CopyGoesAt
	if goes == nil || w.now.Add(7*24*time.Hour).Sub(goes.AsTime()).Abs() > 2*time.Minute {
		t.Fatalf("it goes at %v, and it is %v", goes.AsTime(), w.now)
	}
	w.now = goes.AsTime().Add(-time.Minute)
	if w.turn(); len(b.removed) != 0 {
		t.Fatal("it went too early")
	}
	w.now = goes.AsTime().Add(time.Minute)
	b.away = true
	w.turn()
	b.away = false
	w.turn()
	w.turn()
	key, _ := b.only(t, "send")
	if len(b.removed) != 1 || b.removed[0] != key {
		t.Fatalf("removed %v, want only %s", b.removed, key)
	}
	if w.files(task.Id, "home", "").Spec.Files.CopyGoesAt != nil {
		t.Fatal("it still says when the folder goes")
	}
}

func TestAFolderWhoseFilesAreNotHomeStays(t *testing.T) {
	w := newWorld(t, "far")
	b := w.withBridge()
	spec, _ := withFolder(t)
	task := w.plan("k", "node:far", spec)
	w.home(b, 1)
	other, _ := withFolder(t)
	other.Files.ReturnPath = ""
	w.plan("only-sent", "node:far", other)
	broken, _ := withFolder(t)
	lost := w.plan("broken", "node:far", broken)
	for range 5 {
		w.turn()
		for key, m := range b.moves {
			switch {
			case strings.HasSuffix(key, ":send"):
				m.State = carrier.Sent
			case m.State != carrier.Home:
				m.State, m.Reason = carrier.Failed, "no_room"
			}
		}
		w.computers["far"].work(w.now, nil)
	}
	w.turn()
	w.turn()
	w.files(lost.Id, "failed", "")
	w.now = w.now.Add(30 * 24 * time.Hour)
	w.turn()
	w.turn()
	if len(b.removed) != 1 || w.files(task.Id, "home", "") == nil {
		t.Fatalf("removed %v, and only one task's files are home", b.removed)
	}
}

// rounds runs a repeating task once each time and brings its files home.
func (w *world) rounds(b *bridge, n int, every time.Duration) {
	w.t.Helper()
	w.home(b, 1)
	for round := 2; round <= n; round++ {
		w.now = w.now.Add(every)
		w.home(b, round)
	}
}

func repeating(t *testing.T, first time.Time, rule tasksv1.RepeatRule) *tasksv1.TaskSpec {
	spec, _ := withFolder(t)
	spec.When, spec.Repeat = when(first), &tasksv1.Repeat{Rule: rule, TimeZone: "UTC"}
	return spec
}

func (b *bridge) removedRounds() (out []string) {
	for _, key := range b.removed {
		key = strings.TrimSuffix(key, ":send")
		out = append(out, key[strings.LastIndexByte(key, '.')+1:])
	}
	slices.Sort(out)
	return out
}

func TestOlderRoundsGoAWeekAfterTheirFilesAreHomeAndTheLastOneStays(t *testing.T) {
	w := newWorld(t, "far")
	b := w.withBridge()
	task := w.plan("k", "node:far", repeating(t, w.now.Add(time.Minute), tasksv1.RepeatRule_REPEAT_RULE_DAILY))
	w.rounds(b, 10, 24*time.Hour)
	w.now = w.now.Add(time.Hour)
	w.turn()
	// The tenth is just home, so the first three are a week old.
	if got := b.removedRounds(); !slices.Equal(got, []string{"1", "2", "3"}) {
		t.Fatalf("removed rounds %v", got)
	}
	if goes := w.get(task.Id).Spec.Files.CopyGoesAt; goes != nil {
		t.Fatalf("it repeats, so there is always one, and it says %v", goes)
	}
	for _, key := range b.removed {
		if m := b.moves[key]; m == nil || !strings.HasSuffix(key, ":send") || !strings.Contains(key, task.Id) {
			t.Fatalf("%s is not a folder this task made", key)
		}
	}
}

func TestTheLastRoundStaysHoweverLongAgoItWas(t *testing.T) {
	w := newWorld(t, "far")
	b := w.withBridge()
	task := w.plan("k", "node:far", repeating(t, w.now.Add(time.Minute), tasksv1.RepeatRule_REPEAT_RULE_WEEKLY))
	w.rounds(b, 1, 0)
	w.now = w.now.Add(7*24*time.Hour - 2*time.Hour)
	w.computers["far"].node.Online = false // The next round cannot start.
	for range 3 {
		w.now = w.now.Add(5 * 24 * time.Hour)
		w.turn()
	}
	if len(b.removed) != 0 {
		t.Fatalf("the only round there is was removed: %v", b.removedRounds())
	}
	w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}})
	w.computers["far"].node.Online = true
	for range 3 {
		w.turn()
	}
	goes := w.get(task.Id).Spec.Files.CopyGoesAt
	if goes == nil || w.now.Add(7*24*time.Hour).Sub(goes.AsTime()).Abs() > 3*time.Minute || slices.Contains(b.removedRounds(), "1") {
		t.Fatalf("it stopped, says %v, and removed %v", goes, b.removedRounds())
	}
	w.now = goes.AsTime().Add(time.Minute)
	w.turn()
	if !slices.Contains(b.removedRounds(), "1") {
		t.Fatal("it stays for good")
	}
}

func TestARoundWhoseFilesAreNotHomeIsNeverRemoved(t *testing.T) {
	w := newWorld(t, "far")
	b := w.withBridge()
	w.plan("k", "node:far", repeating(t, w.now.Add(time.Minute), tasksv1.RepeatRule_REPEAT_RULE_DAILY))
	w.home(b, 1)
	b.fails = "no_room"
	w.now = w.now.Add(24 * time.Hour)
	w.home(b, 2)
	b.fails = ""
	for round := 3; round <= 12; round++ {
		w.now = w.now.Add(24 * time.Hour)
		w.home(b, round)
	}
	if got := b.removedRounds(); !slices.Contains(got, "1") || slices.Contains(got, "2") || !slices.Contains(got, "3") {
		t.Fatalf("removed rounds %v, and the second never came home", got)
	}
}

func TestARunThatNeverRanLeavesNoFolderBehind(t *testing.T) {
	w := newWorld(t, "far", "near")
	b := w.withBridge()
	spec, _ := withFolder(t)
	spec.When = when(w.now.Add(3 * time.Hour))
	task := w.plan("k", "node:far", spec)
	w.turn()
	first, sent := b.only(t, "send")
	sent.State = carrier.Sent
	w.turn()
	w.must(&tasksv1.UpdateTaskRequest{Id: task.Id, Action: &tasksv1.UpdateTaskRequest_Move{Move: &tasksv1.MoveTo{ComputerId: "node:near"}}})
	for range 3 {
		w.turn()
	}
	if len(b.moves) != 2 || len(b.removed) != 1 || b.removed[0] != first {
		t.Fatalf("carried %d, removed %v, want the first copy", len(b.moves), b.removed)
	}
}
