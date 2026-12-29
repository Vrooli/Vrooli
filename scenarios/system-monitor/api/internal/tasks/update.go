package tasks

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/schedule"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// first is the current run: the newest that was not taken back or replaced.
func first(runs []*run) *run {
	for _, r := range runs {
		if !r.withdrawn() && r.Wanted != superseded {
			return r
		}
	}
	return nil
}

func (s *Service) known(ctx context.Context, id string) (*task, []*run, error) {
	t, err := s.db.task(ctx, id)
	if errors.Is(err, errNotFound) || err == nil && t.renting() {
		return nil, nil, notFound()
	}
	if err != nil {
		return nil, nil, err
	}
	runs, err := s.db.ofTask(ctx, id)
	return t, runs, err
}

// Update makes one change. The same key makes it once, also when the first
// answer never arrived.
func (s *Service) Update(ctx context.Context, who Caller, req *tasksv1.UpdateTaskRequest) (*tasksv1.Task, error) {
	key := strings.TrimSpace(req.GetIdempotencyKey())
	if key == "" || len(key) > 200 {
		return nil, invalid("a change needs a key, so pressing twice changes it once")
	}
	if req.GetAction() == nil {
		return nil, invalid("say what should change")
	}
	if err := s.update(ctx, who, key, req); err != nil {
		return nil, err
	}
	s.soon()
	return s.Get(ctx, who, req.GetId())
}

func (s *Service) update(ctx context.Context, who Caller, key string, req *tasksv1.UpdateTaskRequest) error {
	mu := s.lock(req.GetId())
	mu.Lock()
	defer mu.Unlock()
	t, runs, err := s.known(ctx, req.GetId())
	if err != nil {
		return err
	}
	if who.agent() && (t.Who.GetKind() != agent || t.Who.GetId() != who.Who.GetId()) {
		return denied("an agent can only change a task it asked for")
	}
	r := first(runs)
	s.fresh(ctx, t, r)
	if runs, err = s.db.ofTask(ctx, t.ID); err != nil {
		return err
	}
	r = first(runs)
	u := &updating{Service: s, who: who, task: t, run: r, runs: runs, req: req, key: key}
	if len(runs) > 0 {
		u.newest = runs[0]
	}
	// A relative wish is made absolute once, so a repeat asks for the same.
	detail, err := u.pin()
	first, beginErr := s.db.begin(ctx, change{Key: key, TaskID: t.ID, Digest: digestOf(req, who.Who), Detail: detail}, s.now())
	switch {
	case beginErr != nil:
		return beginErr
	case first.TaskID != t.ID || first.Digest != digestOf(req, who.Who):
		return invalid("that key belongs to another change")
	case first.Done:
		return nil
	}
	if err == nil {
		u.detail = first.Detail
		err = u.apply(ctx)
	}
	if err != nil {
		return errors.Join(err, s.db.forget(ctx, key))
	}
	return nil
}

type updating struct {
	*Service
	who    Caller
	task   *task
	run    *run // the current run, or nil
	newest *run // the last id used
	runs   []*run
	req    *tasksv1.UpdateTaskRequest
	key    string
	detail string
}

func (u *updating) done(ctx context.Context, runs ...*run) error {
	return u.db.save(ctx, u.now(), saving{task: u.task, runs: runs, change: u.key})
}

// over says nothing of the task is planned or running.
func (u *updating) over() bool { return u.run == nil || u.run.Phase == settled }

func (u *updating) began() bool { return u.run != nil && u.run.began() && u.run.Phase != settled }

func (u *updating) name() string {
	if u.task.Place.Name != "" {
		return u.task.Place.Name
	}
	return "its computer"
}

func (u *updating) pin() (string, error) {
	switch action := u.req.GetAction().(type) {
	case *tasksv1.UpdateTaskRequest_KeepGoing:
		if !action.KeepGoing.IsValid() || action.KeepGoing.AsDuration() <= 0 {
			return "", invalid("say how much longer")
		}
		limit, err := keepGoing(u.task, u.run, action.KeepGoing.AsDuration())
		return limit.String(), err
	case *tasksv1.UpdateTaskRequest_SkipNext:
		if !u.task.repeats() {
			return "", cannot("only a repeating task can skip a round")
		}
		rule, err := newRule(u.task.Spec.GetRepeat(), u.task.FirstRound)
		if err != nil {
			return "", err
		}
		next := rule.after(u.now())
		if u.run != nil && u.run.Phase != settled && !u.run.began() {
			next = u.run.Round
		} else if u.run != nil {
			next = rule.after(latest(u.now(), u.run.Round))
		}
		return strconv.FormatInt(next.UnixMilli(), 10), nil
	}
	return "", nil
}

func keepGoing(t *task, r *run, longer time.Duration) (time.Duration, error) {
	if r == nil || !r.began() || r.Phase == settled {
		return 0, cannot("it is not running")
	}
	if r.Job.GetLimitSeconds() <= 0 {
		return 0, cannot("it has no time limit, so it keeps going")
	}
	return time.Duration(r.Job.GetLimitSeconds()*float64(time.Second)) + longer, nil
}

func (u *updating) apply(ctx context.Context) error {
	switch action := u.req.GetAction().(type) {
	case *tasksv1.UpdateTaskRequest_Reschedule:
		return u.reschedule(ctx, action.Reschedule)
	case *tasksv1.UpdateTaskRequest_StartNow:
		return u.startNow(ctx)
	case *tasksv1.UpdateTaskRequest_Move:
		return u.move(ctx, action.Move)
	case *tasksv1.UpdateTaskRequest_Stop:
		if u.task.repeats() && u.began() {
			// This round only. The next one is planned when it has stopped.
			return u.after(ctx, u.callOff(ctx, u.task, u.run))
		}
		return u.cancel(ctx)
	case *tasksv1.UpdateTaskRequest_Cancel:
		return u.cancel(ctx)
	case *tasksv1.UpdateTaskRequest_SkipNext:
		return u.skip(ctx)
	case *tasksv1.UpdateTaskRequest_RestoreRound:
		return u.restore(ctx, action.RestoreRound.AsTime())
	case *tasksv1.UpdateTaskRequest_StopRepeating:
		return u.stopRepeating(ctx)
	case *tasksv1.UpdateTaskRequest_KeepGoing:
		return u.keepGoing(ctx)
	case *tasksv1.UpdateTaskRequest_Retry:
		return u.retry(ctx)
	}
	return invalid("say what should change")
}

func (u *updating) after(ctx context.Context, err error) error {
	if err != nil {
		return err
	}
	return u.done(ctx)
}

// cancel stops it and everything planned for it.
func (u *updating) cancel(ctx context.Context) error {
	if err := u.leaveOut(ctx, &rentalv1.ChangeRounds{LeaveOutRest: true}); err != nil {
		return err
	}
	u.task.Approval = ""
	u.task.Canceled = true
	if err := u.db.save(ctx, u.now(), saving{task: u.task}); err != nil {
		return err
	}
	return u.after(ctx, u.callOff(ctx, u.task, u.run))
}

// explain puts why a planned run could not be taken back in a person's words.
func (u *updating) explain(err error) error {
	switch {
	case errors.Is(err, errBegan):
		return cannot("it has already started")
	case errors.Is(err, errMaybe):
		return away("%s is not answering and may already have this task, so it stays there until it answers. Otherwise it could run twice", sentence(u.name()))
	}
	return err
}

func (u *updating) reschedule(ctx context.Context, when *tasksv1.When) error {
	if err := checkWhen(when); err != nil {
		return err
	}
	if u.began() {
		return cannot("it has already started")
	}
	change, err := u.anotherTime(ctx, u.task, when)
	if err != nil {
		return err
	}
	if change != nil {
		round, err := u.agree(ctx, change, "its computers are rented at other times then")
		if err != nil {
			return err
		}
		u.task.Approval, u.task.Spec.When = change.GetChangeRounds().GetApprovalId(), when
		if u.task.repeats() {
			u.task.FirstRound = round
		}
		return u.awaitAt(ctx, round)
	}
	if u.task.awaits() {
		// Nobody agreed to its next rounds, so only its times change.
		_, round := startOf(when, u.now())
		u.task.Spec.When, u.task.FirstRound = when, round
		if round.Before(u.now()) {
			if next := u.nextRound(u.task, u.newest, u.now()); next != nil {
				round = next.Round
			}
		}
		return u.awaitAt(ctx, round)
	}
	if err := u.afford(ctx, u.who, u.task.Place.ComputerID, u.doneBy(u.task, when), u.req.GetRentalDigest(), u.key); err != nil {
		return err
	}
	u.task.Spec.When = when
	start, round := startOf(when, u.now())
	if u.task.repeats() {
		u.task.FirstRound = round
	}
	return u.runAt(ctx, start, round)
}

// awaitAt gives the coming round another time and its own computer then.
func (u *updating) awaitAt(ctx context.Context, round time.Time) error {
	if err := u.takeBack(ctx, u.task, u.run); err != nil {
		return u.explain(err)
	}
	u.task.await()
	u.task.Canceled = false
	next := u.newRun(u.task, u.newest, string(schedule.StartAt), round)
	return u.done(ctx, next)
}

func (u *updating) startNow(ctx context.Context) error {
	if u.began() {
		return u.done(ctx)
	}
	if change := u.early(u.task, u.run); change != nil {
		coming := u.run.Round
		round, err := u.agree(ctx, change, "starting now rents its computer now")
		if err != nil {
			return err
		}
		if u.task.repeats() {
			u.task.skip(coming)
		}
		return u.awaitAt(ctx, round)
	}
	if err := u.afford(ctx, u.who, u.task.Place.ComputerID, u.now().Add(takes(u.task.Spec, true)), u.req.GetRentalDigest(), u.key); err != nil {
		return err
	}
	round := u.now()
	if u.task.repeats() && !u.over() {
		// It is the coming round, early. The one after it keeps its time.
		round = u.run.Round
	} else if !u.task.repeats() {
		u.task.Spec.When = &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}
	}
	return u.runAt(ctx, string(schedule.StartNow), round)
}

// runAt gives the current run another start, or makes a new run when the last
// one is over.
func (u *updating) runAt(ctx context.Context, start string, round time.Time) error {
	if u.over() {
		if u.task.Place.ComputerID == "" {
			return u.done(ctx)
		}
		u.task.Canceled = false
		return u.done(ctx, u.newRun(u.task, u.newest, start, round))
	}
	r := u.run
	if r.mayBeThere() {
		if err := u.allowed(ctx, u.task.Who, r.Place, 0); err != nil {
			return hears(u.task.Place, err)
		}
		in := &capacityv1.ControlJobRequest{Id: r.ID, Action: "start_now"}
		if start != string(schedule.StartNow) {
			in.Action, in.Start = "reschedule", start
			in.NotBefore = round.UTC().Format(time.RFC3339)
		}
		job, err := u.control(ctx, r.Place, in)
		var refused *Refusal
		if errors.As(err, &refused) {
			return cannot("%s", refused.Detail)
		}
		if err != nil {
			return away("%s is not answering, so this cannot change until it does", sentence(u.name()))
		}
		r.Start, r.Round = start, round
		v := u.observe(u.task, r, job)
		v.task, v.change = u.task, u.key
		return u.db.save(ctx, u.now(), v)
	}
	r.Start, r.Round = start, round
	return u.done(ctx, r)
}

func (u *updating) move(ctx context.Context, to *tasksv1.MoveTo) error {
	replacing := u.began()
	if replacing {
		if err := u.mayReplace(ctx); err != nil {
			return err
		}
		if to.GetComputerId() == "" && u.req.GetRentalDigest() == "" {
			return cannot("choose the computer it starts over on")
		}
	}
	before := *u.task
	before.Spec = proto.Clone(u.task.Spec).(*tasksv1.TaskSpec)
	spec := proto.Clone(u.task.Spec).(*tasksv1.TaskSpec)
	if to.GetNeed() != nil {
		spec.Need = to.GetNeed()
	}
	if to.GetWhen() != nil {
		spec.When = to.GetWhen()
	}
	spec, err := u.check(ctx, spec)
	if err != nil {
		return err
	}
	var next Place
	if to.GetComputerId() != "" {
		if next, err = u.place(ctx, u.who, to.GetComputerId()); err != nil {
			return err
		}
		if err := u.welcome(ctx, u.who, spec, next); err != nil && (next.joined() || u.req.GetRentalDigest() == "") {
			return err
		}
		if replacing && next.same(u.run.Place) {
			return cannot("that is the computer that does not answer")
		}
	}
	probe := &task{Spec: spec}
	start, round := startOf(spec.GetWhen(), u.now())
	if to.GetWhen() == nil && u.run != nil && u.run.Phase != settled {
		start, round = u.run.Start, u.run.Round
	} else if to.GetWhen() == nil && u.task.repeats() {
		if next := u.nextRound(u.task, u.newest, u.now()); next != nil {
			start, round = next.Start, next.Round
		}
	}
	if replacing && to.GetWhen() == nil {
		start = string(schedule.StartNow) // It was running, so it goes on at once.
	}
	done := latest(round, u.now()).Add(takes(probe.Spec, true))
	// It leaves its old computer first. Paying comes after that is certain.
	// A running task cannot leave a silent one, so its run is replaced below.
	if !replacing {
		if err := u.takeBack(ctx, u.task, u.run); err != nil {
			return u.explain(err)
		}
	}
	left := false
	back := func(why error) error {
		restored := before
		v := saving{task: &restored}
		if left {
			// Its own computers were taken back already. Without a new yes there
			// is nowhere for it to run.
			restored.Approval = ""
			restored.await()
			why = errors.Join(why, cannot("nothing is rented for it any more either. Choose where it goes on"))
		} else if u.run != nil && u.run.withdrawn() {
			v.runs = []*run{u.newRun(&restored, u.newest, u.run.Start, u.run.Round)}
		}
		return errors.Join(why, u.db.save(ctx, u.now(), v))
	}
	if to.GetComputerId() != "" {
		// Its own computers are not needed there. A new rent takes them back by
		// itself.
		if u.req.GetRentalDigest() == "" {
			if err := u.afford(ctx, u.who, next.ComputerID, done, "", u.key); err != nil {
				return back(err)
			}
		}
		if err := u.leaveOut(ctx, &rentalv1.ChangeRounds{LeaveOutRest: true}); err != nil {
			return back(err)
		}
		left = before.yes() != ""
	}
	u.task.OperationID, u.task.OperationState, u.task.Approval = "", 0, ""
	if digest := u.req.GetRentalDigest(); digest != "" {
		operation, err := u.Service.apply(ctx, u.who, digest, u.key)
		if err != nil {
			return back(err)
		}
		if to.GetComputerId() == "" || operation.GetChange().GetRent() != nil {
			next = u.rentedPlace(ctx, u.who, to.GetComputerId(), operation)
			u.task.Spec = spec
			if u.task.repeats() && to.GetWhen() != nil {
				u.task.FirstRound = round
			}
			u.task.rentedUnder(operation)
			if at := operation.GetChange().GetRent().GetStartAt(); at != nil {
				round = at.AsTime()
			}
		}
	}
	u.task.Spec, u.task.Place, u.task.Canceled = spec, next, false
	if u.task.repeats() && to.GetWhen() != nil && u.task.Approval == "" {
		u.task.FirstRound = round
	}
	if next.ComputerID == "" {
		return u.done(ctx)
	}
	r := u.newRun(u.task, u.newest, start, round)
	runs := []*run{r}
	wanted := ""
	if replacing {
		// Both or neither: there is never a second run without the first one
		// marked to end.
		wanted, u.run.Wanted = u.run.Wanted, superseded
		runs = append(runs, u.run)
	}
	if err := u.db.save(ctx, u.now(), saving{task: u.task, runs: runs}); err != nil {
		return err
	}
	var refused *Refusal
	if next.joined() {
		if err := u.send(ctx, u.task, r); errors.As(err, &refused) && u.req.GetRentalDigest() == "" {
			u.newest = r
			// A repeating task has its next round by now; it goes back too.
			runs, readErr := u.db.runsWhere(ctx, `task_id = ? AND phase = ?`, u.task.ID, waiting)
			for _, extra := range runs {
				extra.Phase, extra.Wanted = settled, withdraw
				if extra.Seq > u.newest.Seq {
					u.newest = extra
				}
			}
			r.Phase, r.Wanted = settled, withdraw
			if replacing {
				u.run.Wanted = wanted
				runs = append(runs, u.run)
			}
			return errors.Join(back(cannot("%s: %s", next.Name, refused.Detail)), readErr, u.db.save(ctx, u.now(), saving{runs: append(runs, r)}))
		}
	}
	return u.done(ctx)
}

func (u *updating) skip(ctx context.Context) error {
	ms, err := strconv.ParseInt(u.detail, 10, 64)
	if err != nil {
		return err
	}
	round := time.UnixMilli(ms)
	if err := u.leaveOut(ctx, &rentalv1.ChangeRounds{LeaveOut: []*timestamppb.Timestamp{timestamppb.New(round)}}); err != nil {
		return err
	}
	u.task.skip(round)
	return u.replan(ctx, round)
}

func (u *updating) restore(ctx context.Context, round time.Time) error {
	if !u.task.repeats() {
		return cannot("it does not repeat")
	}
	repeat := u.task.Spec.Repeat
	kept := slices.DeleteFunc(slices.Clone(repeat.Skipped), func(at *timestamppb.Timestamp) bool { return at.AsTime().Unix() == round.Unix() })
	if len(kept) == len(repeat.Skipped) {
		return u.done(ctx)
	}
	if !round.After(u.now()) {
		return cannot("that round has passed")
	}
	change, err := u.backAgain(ctx, u.task, round)
	if err != nil {
		return err
	}
	if change != nil {
		if _, err := u.agree(ctx, change, "bringing that round back rents a computer for it"); err != nil {
			return err
		}
	}
	repeat.Skipped = kept
	return u.replan(ctx, time.Time{})
}

// replan replaces the planned round after its rule changed. A round that is
// running is left alone; the one after it follows the new rule.
func (u *updating) replan(ctx context.Context, skipped time.Time) error {
	if u.over() || u.began() {
		return u.done(ctx)
	}
	next := u.nextRound(u.task, u.newest, u.now())
	if next == nil || next.Round.Equal(u.run.Round) && !u.run.Round.Equal(skipped) {
		return u.done(ctx)
	}
	if err := u.takeBack(ctx, u.task, u.run); err != nil {
		return u.explain(err)
	}
	if u.task.Approval != "" {
		u.task.await()
	}
	return u.done(ctx, next)
}

func (u *updating) stopRepeating(ctx context.Context) error {
	if !u.task.repeats() {
		return u.done(ctx)
	}
	if err := u.leaveOut(ctx, &rentalv1.ChangeRounds{LeaveOutRest: true}); err != nil {
		return err
	}
	if u.task.awaits() {
		// What it last did is all there is to show, on the computer it was on.
		for _, r := range u.runs {
			if r.Phase == settled && r.Place.ComputerID != "" && !r.withdrawn() {
				u.task.await()
				u.task.Place = Place{ComputerID: r.Place.ComputerID, Name: "A rented computer"}
				break
			}
		}
	}
	u.task.Approval = ""
	if !u.over() && !u.began() {
		if err := u.takeBack(ctx, u.task, u.run); err != nil {
			return u.explain(err)
		}
	}
	u.task.Spec.Repeat = nil
	return u.done(ctx)
}

func (u *updating) keepGoing(ctx context.Context) error {
	limit, err := time.ParseDuration(u.detail)
	if err != nil {
		return err
	}
	if err := u.afford(ctx, u.who, u.task.Place.ComputerID, at(u.run.Job.GetStartedAt()).Add(limit), u.req.GetRentalDigest(), u.key); err != nil {
		return err
	}
	job, err := u.control(ctx, u.run.Place, &capacityv1.ControlJobRequest{Id: u.run.ID, Action: "extend", LimitSeconds: limit.Seconds()})
	var refused *Refusal
	if errors.As(err, &refused) {
		return cannot("%s", refused.Detail)
	}
	if err != nil {
		return away("%s is not answering, so its limit cannot change until it does", sentence(u.name()))
	}
	v := u.observe(u.task, u.run, job)
	v.change = u.key
	return u.db.save(ctx, u.now(), v)
}

func (u *updating) retry(ctx context.Context) error {
	if u.task.Place.ComputerID == "" {
		return cannot("choose a computer for it first")
	}
	if !u.over() {
		if u.task.repeats() && !u.began() {
			return u.startNow(ctx)
		}
		return cannot("it has not ended yet")
	}
	if err := u.afford(ctx, u.who, u.task.Place.ComputerID, u.now().Add(takes(u.task.Spec, true)), u.req.GetRentalDigest(), u.key); err != nil {
		return err
	}
	u.task.Canceled = false
	start := string(schedule.StartNow)
	if u.task.Spec.GetWhen().GetQuiet() {
		start = string(schedule.StartQuiet)
	}
	return u.done(ctx, u.newRun(u.task, u.newest, start, u.now()))
}
