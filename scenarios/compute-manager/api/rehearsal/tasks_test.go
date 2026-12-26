//go:build rehearsal && linux

package rehearsal

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const gigabyte = 1 << 30

func command(title string, need *tasksv1.Need, argv ...string) *tasksv1.TaskSpec {
	return &tasksv1.TaskSpec{Title: title, Command: &tasksv1.Command{Argv: argv}, Need: need, When: &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}}
}

func little() *tasksv1.Need {
	return &tasksv1.Need{Cores: 0.1, MemoryBytes: gigabyte / 16, Expected: durationpb.New(time.Minute), Basis: tasksv1.NeedBasis_NEED_BASIS_TYPED}
}

func (t *town) places(spec *tasksv1.TaskSpec) []*tasksv1.Placement {
	t.Helper()
	return must[*connect.Response[tasksv1.FindPlacesResponse]](t)(t.tasks.FindPlaces(t.Context(), connect.NewRequest(&tasksv1.FindPlacesRequest{Spec: spec, IncludeOffers: true}))).Msg.GetPlacements()
}

func (t *town) plan(req *tasksv1.PlanTaskRequest) *tasksv1.Task {
	t.Helper()
	req.IdempotencyKey = uuid.NewString()
	return must[*connect.Response[tasksv1.PlanTaskResponse]](t)(t.tasks.PlanTask(t.Context(), connect.NewRequest(req))).Msg.GetTask()
}

func (t *town) task(id string) *tasksv1.Task {
	t.Helper()
	return must[*connect.Response[tasksv1.GetTaskResponse]](t)(t.tasks.GetTask(t.Context(), connect.NewRequest(&tasksv1.GetTaskRequest{Id: id}))).Msg.GetTask()
}

// change does one thing to a task.
func (t *town) change(id string, req *tasksv1.UpdateTaskRequest) *tasksv1.Task {
	t.Helper()
	req.Id, req.IdempotencyKey = id, uuid.NewString()
	return must[*connect.Response[tasksv1.UpdateTaskResponse]](t)(t.tasks.UpdateTask(t.Context(), connect.NewRequest(req))).Msg.GetTask()
}

func (t *town) planned() []*tasksv1.Task {
	t.Helper()
	return must[*connect.Response[tasksv1.ListTasksResponse]](t)(t.tasks.ListTasks(t.Context(), connect.NewRequest(&tasksv1.ListTasksRequest{}))).Msg.GetTasks()
}

// startsOver waits until a task let go of a computer that ended. It goes to a
// free computer where it fits, or waits for one, and is never lost.
func (t *town) startsOver(id, ended string) {
	t.Helper()
	var last *tasksv1.Task
	defer func() {
		if t.Failed() {
			t.Logf("the task is %v", last)
		}
	}()
	t.until("the task to leave the computer that ended", time.Minute, func() bool { last = t.task(id); return last.GetComputerId() != ended })
	switch last.GetState() {
	case tasksv1.TaskState_TASK_STATE_FAILED, tasksv1.TaskState_TASK_STATE_STOPPED:
		t.Errorf("a task whose computer was ended is lost: %v", last)
	}
	if on := last.GetComputerId(); on != "" && t.computer(on).GetRental() != nil {
		t.Errorf("it went to a computer that costs money: %v", last)
	}
}

func (t *town) becomes(id string, state tasksv1.TaskState, within time.Duration) *tasksv1.Task {
	t.Helper()
	var last *tasksv1.Task
	defer func() {
		if last.GetState() != state {
			t.Logf("the task is %v", last)
		}
	}()
	t.until("the task to be "+state.String(), within, func() bool {
		last = t.task(id)
		return last.GetState() == state
	})
	return last
}

// studio is the computer the person sits at.
func (t *town) studio() string {
	t.Helper()
	var id string
	t.until("this computer to be listed", 20*time.Second, func() bool {
		for _, c := range t.list() {
			if c.GetThisComputer() {
				id = c.GetId()
			}
		}
		return id != ""
	})
	return id
}

func at(when time.Time) *tasksv1.When {
	return &tasksv1.When{Start: &tasksv1.When_At{At: timestamppb.New(when)}}
}

func TestPlanning(real *testing.T) {
	p := ready(real)
	p.startMonitor()
	studio := p.studio()

	guess := must[*connect.Response[tasksv1.EstimateResponse]](p)(p.tasks.Estimate(p.Context(), connect.NewRequest(&tasksv1.EstimateRequest{Command: &tasksv1.Command{Argv: []string{"/usr/bin/never-ran"}}}))).Msg.GetNeed()
	if guess.GetBasis() != tasksv1.NeedBasis_NEED_BASIS_GUESS {
		p.Errorf("a guess is called %v", guess.GetBasis())
	}

	// A free computer that can do it comes before any that costs money.
	proof := filepath.Join(p.home("home"), "ran")
	name := `"><img src=x onerror=boom()>`
	spec := command(name, little(), "/bin/sh", "-c", "echo ran >> "+proof)
	var short []*tasksv1.Shortage
	p.until("this computer to have room for it", time.Minute, func() bool {
		all := p.places(spec)
		at := slices.IndexFunc(all, func(place *tasksv1.Placement) bool { return place.GetId() == studio })
		if at < 0 || !all[at].GetFits() {
			if at >= 0 && len(short) == 0 {
				short = all[at].GetShort()
				p.Logf("this computer is short of %v", short)
			}
			return false
		}
		for _, place := range all {
			if place.GetSuggested() != (place.GetId() == studio) {
				p.Errorf("%s: suggested is %v", place.GetId(), place.GetSuggested())
			}
		}
		return true
	})
	id := p.plan(&tasksv1.PlanTaskRequest{Spec: spec, ComputerId: studio}).GetId()
	done := p.becomes(id, tasksv1.TaskState_TASK_STATE_DONE, time.Minute)
	if done.GetSpec().GetTitle() != name {
		p.Errorf("its name became %q", done.GetSpec().GetTitle())
	}
	if ran := string(must[[]byte](p)(os.ReadFile(proof))); ran != "ran\n" {
		p.Errorf("it ran as %q", ran)
	}

	// One that repeats: skip a round, bring it back, end the series.
	first := time.Now().Add(26 * time.Hour).Truncate(time.Minute)
	nightly := command("Backup", little(), "/bin/true")
	nightly.When, nightly.Repeat = at(first), &tasksv1.Repeat{Rule: tasksv1.RepeatRule_REPEAT_RULE_DAILY, TimeZone: "Europe/Amsterdam"}
	id = p.plan(&tasksv1.PlanTaskRequest{Spec: nightly, ComputerId: studio}).GetId()
	starts := func(what string, want time.Time) {
		p.Helper()
		if got := p.task(id).GetStartsAt().AsTime(); !got.Equal(want) {
			p.Errorf("%s: it starts at %v, not %v", what, got, want)
		}
	}
	starts("planned", first)
	p.change(id, &tasksv1.UpdateTaskRequest{Action: &tasksv1.UpdateTaskRequest_SkipNext{SkipNext: true}})
	starts("one skipped", first.AddDate(0, 0, 1))
	p.change(id, &tasksv1.UpdateTaskRequest{Action: &tasksv1.UpdateTaskRequest_RestoreRound{RestoreRound: timestamppb.New(first)}})
	starts("brought back", first)
	p.change(id, &tasksv1.UpdateTaskRequest{Action: &tasksv1.UpdateTaskRequest_StopRepeating{StopRepeating: true}})
	if left := p.task(id); left.GetSpec().GetRepeat() != nil && left.GetState() == tasksv1.TaskState_TASK_STATE_PLANNED {
		p.Errorf("it still repeats: %v", left)
	}
	p.agree()
}

func TestATrialMeasures(real *testing.T) {
	p := ready(real)
	p.startMonitor()
	spec := command("Try it", &tasksv1.Need{Cores: 0.1, MemoryBytes: gigabyte / 4, Expected: durationpb.New(time.Minute), Basis: tasksv1.NeedBasis_NEED_BASIS_GUESS},
		"/bin/sh", "-c", "x=$(head -c 60000000 /dev/zero | tr '\\0' a); sleep 20; echo ${#x}")
	id := must[*connect.Response[tasksv1.StartTrialResponse]](p)(p.tasks.StartTrial(p.Context(), connect.NewRequest(&tasksv1.StartTrialRequest{IdempotencyKey: uuid.NewString(), Spec: spec, ComputerId: p.studio()}))).Msg.GetTrial().GetId()
	var trial *tasksv1.Trial
	p.until("the trial to measure", 90*time.Second, func() bool {
		trial = must[*connect.Response[tasksv1.GetTrialResponse]](p)(p.tasks.GetTrial(p.Context(), connect.NewRequest(&tasksv1.GetTrialRequest{Id: id}))).Msg.GetTrial()
		return trial.GetMeasured() != nil && trial.GetState() != "running"
	})
	if m := trial.GetMeasured(); m.GetBasis() != tasksv1.NeedBasis_NEED_BASIS_MEASURED || m.GetMemoryBytes() < 50_000_000 || m.GetMemoryBytes() > gigabyte {
		p.Errorf("60 MB was measured as %v", m)
	}
}

// hour is a task that takes an hour.
func hour(name string, when *tasksv1.When) *tasksv1.TaskSpec {
	spec := command(name, &tasksv1.Need{Cores: 1, MemoryBytes: gigabyte, Expected: durationpb.New(time.Hour), Basis: tasksv1.NeedBasis_NEED_BASIS_TYPED}, "/bin/true")
	spec.When = when
	return spec
}

// rentFor picks the place that is suggested, reviews its rental and plans the
// task there.
func (p person) rentFor(spec *tasksv1.TaskSpec) (*tasksv1.Task, *rentalv1.Review) {
	p.Helper()
	why := "none is shown"
	for _, place := range p.places(spec) {
		if place.GetOffer().GetProviderId() == hetzner && !place.GetFits() {
			why = must[*rentalv1.Review](p)(p.review(place.GetRentalChange())).GetGateReason()
		}
		if place.GetOffer().GetProviderId() != hetzner || !place.GetFits() {
			continue
		}
		seen := must[*rentalv1.Review](p)(p.review(place.GetRentalChange()))
		if seen.GetAtMost().GetMicros() != place.GetAtMost().GetMicros() {
			p.Errorf("the place says at most %v, its review %v", place.GetAtMost(), seen.GetAtMost())
		}
		return p.plan(&tasksv1.PlanTaskRequest{Spec: spec, RentalDigest: seen.GetDigest()}), seen
	}
	p.Fatalf("nothing at Hetzner can be rented for this task: %s", why)
	return nil, nil
}

// While nothing can bring System Monitor to a new computer, no task could ever
// start there. So renting one for a task is refused before the press, and the
// provider hears nothing. Renting for oneself goes on.
func TestNoRentalForATaskItCouldNotRun(real *testing.T) {
	p := ready(real)
	p.startMonitor()
	p.studio()
	spec := hour("Train the voice model", &tasksv1.When{Start: &tasksv1.When_Now{Now: true}})
	at := slices.IndexFunc(p.places(spec), func(place *tasksv1.Placement) bool { return place.GetOffer().GetProviderId() == hetzner })
	if at < 0 {
		p.Fatal("Hetzner's computers are not shown for a task")
	}
	if place := p.places(spec)[at]; place.GetFits() || place.GetOffer().GetGate() != rentalv1.Gate_GATE_CANNOT {
		p.Errorf("the place is offered, with %v against it", place.GetOffer().GetGate())
	}
	forTasks := &rentalv1.ForTasks{TaskIds: []string{uuid.NewString()}, Expected: durationpb.New(time.Hour)}
	change := &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: small, Name: "Voice model", Term: &rentalv1.Rent_ForTasks{ForTasks: forTasks}}}}
	p.refused("renting for a task", change, rentalv1.Gate_GATE_CANNOT)
	if seen := must[*rentalv1.Review](p)(p.review(change)); seen.GetGateCode() != "no_tasks_yet" {
		p.Errorf("the reason is %q", seen.GetGateCode())
	}
	// A yes to the task itself rents nothing either.
	seen := must[*rentalv1.Review](p)(p.review(change))
	if made, err := p.tasks.PlanTask(p.Context(), connect.NewRequest(&tasksv1.PlanTaskRequest{IdempotencyKey: uuid.NewString(), Spec: spec, RentalDigest: seen.GetDigest()})); err == nil {
		p.Errorf("the task was planned on a computer that cannot be rented: %v", made.Msg.GetTask())
	}
	if made := p.cloud(hetzner); len(made.Machines)+len(made.Addresses) > 0 {
		p.Errorf("the provider was asked for %v and %v", made.Machines, made.Addresses)
	}
	id := p.rented(small, "For myself", 5*time.Hour)
	p.do(endNow(id))
	p.receipt(id, time.Minute)
	p.agree()
}

func TestATaskGetsItsOwnComputer(real *testing.T) {
	p := ready(real)
	p.rentsForTasks()
	p.startMonitor()
	p.studio()
	task, seen := p.rentFor(hour("Train the voice model", &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}))
	id := task.GetComputerId()
	p.until("its server to exist", 30*time.Second, func() bool { return len(p.cloud(hetzner).Machines) == 1 })
	p.becomes(task.GetId(), tasksv1.TaskState_TASK_STATE_WAITING_FOR_COMPUTER, 20*time.Second)
	c := p.computer(id)
	if !c.GetRental().GetEndsWhenTasksFinish() || c.GetRental().GetAtMost().GetMicros() > seen.GetAtMost().GetMicros() {
		p.Errorf("agreed to %v, and the computer says %v", seen.GetAtMost(), c.GetRental())
	}
	p.do(endNow(id))
	p.receipt(id, time.Minute)
	p.startsOver(task.GetId(), id)
	p.agree()
}

// A new rental runs a typed command as soon as it is there. Nobody says yes on
// it, sets anything up or signs in there first.
func TestAFreshRentalRunsACommand(real *testing.T) {
	p := ready(real)
	p.rentsForTasks()
	p.startMonitor()
	p.studio()
	p.install.works.Store(true)
	spec := command("Website tests", &tasksv1.Need{Cores: 1, MemoryBytes: gigabyte, Expected: durationpb.New(10 * time.Minute), Basis: tasksv1.NeedBasis_NEED_BASIS_TYPED}, "/bin/sh", "-c", "echo ran >> $HOME/ran")
	spec.When = &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}
	task, _ := p.rentFor(spec)
	id := task.GetComputerId()
	defer func() {
		if p.Failed() {
			p.Logf("the computer: %v\nthe task: %v", p.computer(id), p.task(task.GetId()))
		}
	}()
	p.becomes(task.GetId(), tasksv1.TaskState_TASK_STATE_DONE, 90*time.Second)
	files, _ := filepath.Glob(filepath.Join(p.home("server-*"), "ran"))
	if len(files) != 1 {
		p.Errorf("it ran on %d servers", len(files))
	}
	if here, err := os.ReadFile(filepath.Join(p.home("home"), "ran")); err == nil {
		p.Errorf("it ran here: %q", here)
	}
	// It was rented for this task, so it ends with it.
	p.receipt(id, 2*time.Minute)
	p.agree()
}

// Three rentals where System Monitor will not start. One is for a task and
// never manages, so it ends by itself. One is for a task and manages the second
// time. One is the person's own, and stays until they say otherwise.
func TestRentalsThatCannotTakeTasks(real *testing.T) {
	p := person{town: buildTown(real, true)}
	p.hands = byAPI{p.town}
	p.connect(hetzner)
	p.setLimit("EUR", 50)
	told := p.startHub()
	p.rentsForTasks()
	p.startMonitor()
	studio := p.studio()
	p.install.works.Store(true)
	now := &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}
	need := &tasksv1.Need{Cores: 1, MemoryBytes: gigabyte, Expected: durationpb.New(10 * time.Minute), Basis: tasksv1.NeedBasis_NEED_BASIS_TYPED}

	p.install.fails.Store(-1)
	hopeless := command("Voice model", need, "/bin/true")
	hopeless.When = now
	task, seen := p.rentFor(hopeless)
	ends := task.GetComputerId()
	p.joins(ends)
	if says(seen, "ends_without_tasks") == nil {
		p.Errorf("it may end by itself, and the review only says %v", seen.GetConsequences())
	}
	review := must[*rentalv1.Review](p)(p.review(keep(small, "For myself")))
	mine := must[*rentalv1.Operation](p)(p.apply(review.GetDigest(), uuid.NewString())).GetComputerId()
	p.joins(mine)
	p.install.fails.Store(1)
	once := command("Website tests", need, "/bin/true")
	once.When = now
	second, _ := p.rentFor(once)
	p.joins(second.GetComputerId())

	p.becomes(second.GetId(), tasksv1.TaskState_TASK_STATE_DONE, 9*time.Minute)
	p.receipt(second.GetComputerId(), 2*time.Minute)

	// Ten minutes after it joined, for real.
	gone := p.receipt(ends, 13*time.Minute)
	if gone.GetEndedBy() != "cannot_take_tasks" || gone.GetFiles().GetState() != "none" || gone.GetCost().GetMicros() > seen.GetAtMost().GetMicros() {
		p.Errorf("agreed to at most %v, and its receipt is %v", seen.GetAtMost(), gone)
	}
	made := must[*connect.Response[rentalv1.ListOperationsResponse]](p)(p.rentals.ListOperations(p.Context(), connect.NewRequest(&rentalv1.ListOperationsRequest{ComputerId: ends}))).Msg.GetOperations()
	if !slices.ContainsFunc(made, func(op *rentalv1.Operation) bool {
		return op.GetChange().GetRent() != nil && op.GetState() == rentalv1.OperationState_OPERATION_STATE_REFUSED && op.GetReasonCode() == "took_no_tasks" && op.GetReasonDetail() != ""
	}) {
		p.Errorf("nothing says why it ended: %v", made)
	}
	// The person's own computer has room, and costs nothing.
	if done := p.becomes(task.GetId(), tasksv1.TaskState_TASK_STATE_DONE, time.Minute); done.GetComputerId() != studio {
		p.Errorf("its task should go on at home, and it ran on %s", done.GetComputerName())
	}

	if c := p.computer(mine); c.GetSetup().GetState() != "failed" || c.GetSetup().GetReason() == "" {
		p.Errorf("the person's own computer says %v about its setup", c.GetSetup())
	}
	homes, _ := filepath.Glob(p.home("server-*"))
	for _, home := range homes {
		if err := os.Remove(filepath.Join(home, monitorFails)); err != nil && !os.IsNotExist(err) {
			p.Fatal(err)
		}
	}
	_, err := p.computers.SetUpComputer(p.Context(), connect.NewRequest(&computersv1.SetUpComputerRequest{Id: mine, What: "system_monitor"}))
	check(p, err)
	p.until("trying again to work", 2*time.Minute, func() bool { return p.computer(mine).GetHasSystemMonitor() })

	// Notices go out once a minute.
	for end := time.Now().Add(65 * time.Second); time.Now().Before(end); {
		pause()
	}
	all := told.about("Voice model has ended")
	// Where its task goes next is not known here, so it may not say.
	if len(all) != 1 || !strings.HasSuffix(all[0], ": It could not take tasks, so it ended again.") {
		p.Errorf("the person was told of its end %q", all)
	}
	// Nothing can save files here, so the same trouble lasts from start to end.
	// The person's own computer stays on, and without an end nothing is lost at one.
	for name, want := range map[string]int{"Voice model": 1, "For myself": 0} {
		if all := told.about(name + " may lose its files"); len(all) != want {
			p.Errorf("the person was told %d times that %s may lose its files: %q", len(all), name, all)
		}
	}
	rented := 0
	for _, c := range p.cloud(hetzner).Charges {
		if c.Kind == "server" {
			rented++
		}
	}
	if rented != 3 {
		p.Errorf("%d servers were rented, not 3", rented)
	}
	p.do(endNow(mine))
	p.receipt(mine, time.Minute)
	p.agree()
}

// Ending a rental while its task runs says which one, and the task waits for
// another computer.
func TestEndingWhileATaskRuns(real *testing.T) {
	p := ready(real)
	p.rentsForTasks()
	p.startMonitor()
	p.studio()
	p.install.works.Store(true)
	spec := command("Website tests", &tasksv1.Need{Cores: 1, MemoryBytes: gigabyte, Expected: durationpb.New(10 * time.Minute), Basis: tasksv1.NeedBasis_NEED_BASIS_TYPED}, "/bin/sleep", "600")
	spec.When = &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}
	task, _ := p.rentFor(spec)
	id := task.GetComputerId()
	p.becomes(task.GetId(), tasksv1.TaskState_TASK_STATE_RUNNING, 90*time.Second)
	seen := must[*rentalv1.Review](p)(p.review(endNow(id)))
	if !slices.ContainsFunc(seen.GetConsequences(), func(c *rentalv1.Consequence) bool { return c.GetSubjectId() == task.GetId() }) {
		p.Errorf("the review does not name the task that runs: %v", seen.GetConsequences())
	}
	p.do(endNow(id))
	p.receipt(id, time.Minute)
	p.startsOver(task.GetId(), id)
	p.agree()
}

// What is planned on a rental goes where the review says once it ends.
func TestEndingWithPlans(real *testing.T) {
	p := ready(real)
	p.rentsForTasks()
	p.startMonitor()
	studio := p.studio()
	p.install.works.Store(true)
	seen := must[*rentalv1.Review](p)(p.review(keep(small, "Test runner")))
	id := must[*rentalv1.Operation](p)(p.apply(seen.GetDigest(), uuid.NewString())).GetComputerId()
	p.joined(id)
	plans := map[string]string{}
	for title, in := range map[string]time.Duration{"Website tests": 26 * time.Hour, "Check ten browsers": 27 * time.Hour} {
		spec := command(title, little(), "/bin/true")
		spec.When = at(time.Now().Add(in))
		p.until("the rental to be offered for "+title, 30*time.Second, func() bool {
			return slices.ContainsFunc(p.places(spec), func(one *tasksv1.Placement) bool { return one.GetId() == id && one.GetFits() })
		})
		plans[title] = p.plan(&tasksv1.PlanTaskRequest{Spec: spec, ComputerId: id}).GetId()
	}
	seen = must[*rentalv1.Review](p)(p.review(endNow(id)))
	for title, task := range plans {
		if !slices.ContainsFunc(seen.GetConsequences(), func(c *rentalv1.Consequence) bool {
			return c.GetKind() == "task_moves" && c.GetSubjectId() == task && c.GetSubject() == title && c.GetDestination() == "Studio PC"
		}) {
			p.Errorf("%s has somewhere to go, and the review says %v", title, seen.GetConsequences())
		}
	}
	check(p, func() error { _, err := p.apply(seen.GetDigest(), uuid.NewString()); return err }())
	p.receipt(id, time.Minute)
	for title, task := range plans {
		p.until(title+" to be planned on Studio PC", time.Minute, func() bool {
			now := p.task(task)
			return now.GetComputerId() == studio && now.GetState() == tasksv1.TaskState_TASK_STATE_PLANNED
		})
	}
	p.agree()
}

func TestTheLimitStopsATasksComputer(real *testing.T) {
	p := ready(real)
	p.rentsForTasks()
	p.startMonitor()
	p.setLimit("EUR", 0.001)
	spec := hour("Too much", &tasksv1.When{Start: &tasksv1.When_Now{Now: true}})
	for _, place := range p.places(spec) {
		if place.GetOffer().GetProviderId() != hetzner {
			continue
		}
		seen := must[*rentalv1.Review](p)(p.review(place.GetRentalChange()))
		if place.GetFits() || seen.GetGate() != rentalv1.Gate_GATE_OVER_LIMIT {
			p.Errorf("%s fits is %v, and its review says %v", place.GetId(), place.GetFits(), seen.GetGate())
		}
		if _, err := p.tasks.PlanTask(p.Context(), connect.NewRequest(&tasksv1.PlanTaskRequest{IdempotencyKey: uuid.NewString(), Spec: spec, RentalDigest: seen.GetDigest()})); err == nil {
			p.Errorf("%s was rented past the limit", place.GetId())
		}
		break
	}
	if left := p.planned(); len(left) != 0 {
		p.Errorf("a refused rental left %v", left)
	}
	p.agree()
}

func TestARentalKeepsItsTasksTime(real *testing.T) {
	p := ready(real)
	p.rentsForTasks()
	p.startMonitor()
	p.studio()
	tonight := time.Now().Add(6 * time.Hour).Truncate(time.Minute)
	task, _ := p.rentFor(hour("Tonight", at(tonight)))
	id, due := task.GetComputerId(), p.due().GetDue().GetMicros()
	// early is how long before its task the one rented computer starts.
	early := func() time.Duration {
		var held []*computersv1.Computer
		for _, c := range p.list() {
			if c.GetRental() != nil {
				held = append(held, c)
			}
		}
		if len(held) != 1 {
			return -1
		}
		id = held[0].GetId()
		return p.task(task.GetId()).GetStartsAt().AsTime().Sub(held[0].GetRental().GetStartsAt().AsTime())
	}
	ahead := early()
	if ahead <= 0 || ahead > time.Hour {
		p.Errorf("its computer starts %v before it, and needs minutes to be ready", ahead)
	}

	later := &tasksv1.FindRentalChangeRequest{TaskId: task.GetId(), Wish: &tasksv1.FindRentalChangeRequest_Reschedule{Reschedule: at(tonight.Add(time.Hour))}}
	moves := must[*connect.Response[tasksv1.FindRentalChangeResponse]](p)(p.tasks.FindRentalChange(p.Context(), connect.NewRequest(later))).Msg.GetRentalChange()
	req := &tasksv1.UpdateTaskRequest{Action: &tasksv1.UpdateTaskRequest_Reschedule{Reschedule: at(tonight.Add(time.Hour))}}
	if moves != nil {
		seen := must[*rentalv1.Review](p)(p.review(moves))
		req.RentalDigest = seen.GetDigest()
	}
	p.change(task.GetId(), req)
	if at := p.task(task.GetId()).GetStartsAt().AsTime(); !at.Equal(tonight.Add(time.Hour)) {
		p.Errorf("the task starts at %v", at)
	}
	if now := early(); now != ahead {
		p.Errorf("its computer started %v before it, and after the move %v. The list has %v", ahead, now, p.list())
	}
	if now := p.due().GetDue().GetMicros(); now != due {
		p.Errorf("an hour later costs %d, not %d", now, due)
	}

	p.until("the task to say a computer is rented for it", time.Minute, func() bool {
		return p.task(task.GetId()).GetHoldDetail() == "A computer is rented for it then"
	})

	p.change(task.GetId(), &tasksv1.UpdateTaskRequest{Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}})
	p.until("no task, no rental and no charge", 30*time.Second, func() bool {
		return p.due().GetDue().GetMicros() == 0 && !slices.ContainsFunc(p.list(), func(c *computersv1.Computer) bool { return c.GetId() == id })
	})
	if n := len(p.cloud(hetzner).Writes); n != 0 {
		p.Errorf("the provider was asked %d times", n)
	}
	p.agree()
}

// atticTakes joins a second computer with its own System Monitor and queue, and
// waits until this task could run there.
func (p person) atticTakes(spec *tasksv1.TaskSpec) string {
	p.Helper()
	p.monitorAt("attic")
	p.startQueue("attic")
	attic := "node:" + p.joinAttic()
	var place *tasksv1.Placement
	p.Cleanup(func() {
		if p.Failed() {
			p.Logf("Attic as a place: %v", place)
		}
	})
	// Joining is the yes to everything there, a typed command too. Only System
	// Monitor has to be there.
	p.until("the button for System Monitor", 40*time.Second, func() bool {
		_, err := p.computers.SetUpComputer(p.Context(), connect.NewRequest(&computersv1.SetUpComputerRequest{Id: attic, What: "system_monitor"}))
		return err == nil
	})
	p.until("Attic to take tasks", time.Minute, func() bool {
		place = nil
		for _, one := range p.places(spec) {
			if one.GetId() == attic {
				place = one
			}
		}
		return place.GetFits()
	})
	return attic
}

// Two computers, each with its own System Monitor and queue. The other one is
// off when its task is taken back, and comes on again later.
func TestMovingATask(real *testing.T) {
	p := ready(real)
	p.startMonitor()
	studio := p.studio()
	ran := func(home string) string {
		raw, _ := os.ReadFile(filepath.Join(p.home(home), "ran"))
		return string(raw)
	}
	spec := command("Website tests", little(), "/bin/sh", "-c", "echo ran >> $HOME/ran")
	attic := p.atticTakes(spec)
	first := p.plan(&tasksv1.PlanTaskRequest{Spec: spec, ComputerId: attic})
	p.becomes(first.GetId(), tasksv1.TaskState_TASK_STATE_DONE, time.Minute)
	if ran("attic") != "ran\n" || ran("home") != "" {
		p.Errorf("it ran %q on Attic and %q here", ran("attic"), ran("home"))
	}

	spec.When = at(time.Now().Add(20 * time.Hour))
	later := p.plan(&tasksv1.PlanTaskRequest{Spec: spec, ComputerId: attic})
	p.becomes(later.GetId(), tasksv1.TaskState_TASK_STATE_PLANNED, 20*time.Second)
	moved := p.change(later.GetId(), &tasksv1.UpdateTaskRequest{Action: &tasksv1.UpdateTaskRequest_Move{Move: &tasksv1.MoveTo{ComputerId: studio, When: at(time.Now())}}})
	if moved.GetComputerId() != studio {
		p.Errorf("it moved to %s", moved.GetComputerId())
	}
	p.becomes(later.GetId(), tasksv1.TaskState_TASK_STATE_DONE, time.Minute)
	if ran("attic") != "ran\n" || ran("home") != "ran\n" {
		p.Errorf("after the move it ran %q on Attic and %q here", ran("attic"), ran("home"))
	}

	// While Attic is off nobody knows whether it has begun, so the task stays
	// there. It can be taken back once Attic answers.
	spec.When = at(time.Now().Add(20 * time.Hour))
	last := p.plan(&tasksv1.PlanTaskRequest{Spec: spec, ComputerId: attic})
	p.becomes(last.GetId(), tasksv1.TaskState_TASK_STATE_PLANNED, 20*time.Second)
	p.agent.kill()
	p.until("Attic to be known as off", time.Minute, func() bool { return p.computer(attic).GetState() != computersv1.ComputerState_COMPUTER_STATE_ON })
	back := func() error {
		_, err := p.tasks.UpdateTask(p.Context(), connect.NewRequest(&tasksv1.UpdateTaskRequest{Id: last.GetId(), IdempotencyKey: uuid.NewString(),
			Action: &tasksv1.UpdateTaskRequest_Move{Move: &tasksv1.MoveTo{ComputerId: studio, When: at(time.Now())}}}))
		return err
	}
	if err := back(); err == nil || !strings.Contains(err.Error(), "twice") {
		p.Errorf("moving it away from a computer that is off: %v", err)
	}
	if now := p.task(last.GetId()); now.GetComputerId() != attic || !now.GetStale() {
		p.Errorf("while Attic is off the task is %v", now)
	}
	p.comeOn()
	p.until("the task to come back", time.Minute, func() bool { return back() == nil })
	p.becomes(last.GetId(), tasksv1.TaskState_TASK_STATE_DONE, time.Minute)
	if ran("attic") != "ran\n" || ran("home") != "ran\nran\n" {
		p.Errorf("after coming back it ran %q on Attic and %q here", ran("attic"), ran("home"))
	}
	p.agree()
}
