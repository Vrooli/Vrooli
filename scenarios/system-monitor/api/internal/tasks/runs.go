package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/schedule"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

const (
	// sendAgain is how long to wait before asking a computer that did not
	// answer again.
	sendAgain = 20 * time.Second
	// inFlight is how long an unanswered send may still arrive.
	inFlight = time.Minute
	owner    = "system-monitor"
)

func target(p Place) string {
	if p.Local {
		return ""
	}
	return p.NodeID
}

func at(text string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}
	}
	return t
}

func ended(job *capacityv1.QueuedJob) bool {
	return schedule.State(job.GetState()).Terminal()
}

// send hands a run to its computer. The run's id is recorded as tried first,
// so whatever happens to the answer, the same id is used again and the
// computer runs it once. The caller holds the task's lock.
func (s *Service) send(ctx context.Context, t *task, r *run) error {
	node, err := s.node(ctx, r.Place)
	if err != nil {
		return err
	}
	if !node.Online {
		return errAway
	}
	if rests, err := s.resting(ctx, r.Place); err != nil || rests {
		return errors.Join(errAway, err)
	}
	var refused *Refusal
	no := s.allowed(ctx, t.Who, r.Place, lately)
	switch {
	case t.Who.GetKind() == agent && !r.Place.Local:
		refused = &Refusal{Detail: "agents cannot send tasks to other computers yet"}
	case no != nil && r.mayBeThere():
		// It was sent before, and that answer never came.
		return s.standDown(ctx, t, r, no)
	case errors.As(no, &refused):
	case no != nil:
		r.Refusal = no.Error()
		return errors.Join(errAway, s.db.save(ctx, s.now(), saving{runs: []*run{r}}))
	case !node.may(effectOf(t.Spec)):
		refused = &Refusal{Detail: needsLevel(r.Place, t.Spec)}
	default:
		dir, ready, err := s.filesBefore(ctx, t, r)
		if errors.As(err, &refused) {
			break
		}
		if err != nil || !ready {
			return err
		}
		r.TriedAt = s.now()
		if err := s.db.save(ctx, s.now(), saving{runs: []*run{r}}); err != nil {
			return err
		}
		job, err := s.submit(ctx, target(r.Place), r.ID, t, r.Start, r.Round, dir)
		if err == nil {
			return s.db.save(ctx, s.now(), s.observe(t, r, job))
		}
		if !errors.As(err, &refused) {
			r.Refusal = "it did not answer when the task was sent"
			return errors.Join(errAway, s.db.save(ctx, s.now(), saving{runs: []*run{r}}))
		}
	}
	return s.refuse(ctx, t, r, refused)
}

// hold is what keeps a run waiting here although its computer answers, in the
// words of the task contract. Empty is a computer that does not answer.
func (r *run) hold() string {
	switch {
	case r.Refusal == neverRuns.Detail, r.Refusal == agentsMayNo.Detail:
		return "permission"
	case r.TriedAt.IsZero() && !r.ObservedAt.IsZero():
		return "error"
	}
	return ""
}

// refuse takes in that a run may not run where it was to go. Before its time
// that can still change, so it waits. At its time the no is final.
func (s *Service) refuse(ctx context.Context, t *task, r *run, no *Refusal) error {
	r.Refusal, r.ObservedAt, r.TriedAt = no.Detail, s.now(), time.Time{}
	v := saving{runs: []*run{r}}
	if !r.Round.After(s.now()) {
		v = s.settle(t, r)
	}
	if err := s.db.save(ctx, s.now(), v); err != nil {
		return err
	}
	return no
}

func (s *Service) submit(ctx context.Context, nodeID, id string, t *task, start string, round time.Time, dir string) (*capacityv1.QueuedJob, error) {
	need := t.Spec.GetNeed()
	job := &capacityv1.QueueJobRequest{
		Id: id, Owner: owner, Series: seriesOf(t.Spec),
		Demand:     &capacityv1.DeferredDemand{RamBytes: need.GetMemoryBytes(), CpuMilli: int64(need.GetCores() * 1000), VramBytes: need.GetGpuMemoryBytes()},
		RunSeconds: need.GetExpected().AsDuration().Seconds(), LimitSeconds: limitOf(t.Spec, t.OperationID != "").AsDuration().Seconds(),
		Start: start, AskedByKind: t.Who.GetKind(), AskedBy: t.Who.GetName(),
	}
	if nodeID != "" && job.AskedBy == SomeoneHere {
		job.AskedBy = someoneThere
	}
	if t.Spec.GetAlwaysOn() && job.RunSeconds <= 0 {
		job.RunSeconds = (24 * time.Hour).Seconds()
	}
	if start != string(schedule.StartNow) && !round.IsZero() {
		job.NotBefore = round.UTC().Format(time.RFC3339)
	}
	if typed(t.Spec) {
		job.Command, job.Dir = t.Spec.GetCommand().GetArgv(), inFolder(dir, t.Spec.GetCommand().GetDir())
		out := &capacityv1.QueueJobResponse{}
		err := s.fleet.Call(ctx, nodeID, capacityconnect.CapacityServiceQueueJobProcedure, job, out)
		return answered(out.GetJob(), err)
	}
	out := &capacityv1.QueueKindJobResponse{}
	err := s.fleet.Call(ctx, nodeID, capacityconnect.CapacityServiceQueueKindJobProcedure, &capacityv1.QueueKindJobRequest{Job: job, KindId: t.Spec.GetKindId(), Inputs: inputsIn(dir, t.Spec)}, out)
	return answered(out.GetJob(), err)
}

// answered refuses to take an empty answer for a record.
func answered(job *capacityv1.QueuedJob, err error) (*capacityv1.QueuedJob, error) {
	if err == nil && job.GetId() == "" {
		return nil, errors.New("the answer names no job")
	}
	return job, err
}

func (s *Service) control(ctx context.Context, p Place, in *capacityv1.ControlJobRequest) (*capacityv1.QueuedJob, error) {
	out := &capacityv1.ControlJobResponse{}
	err := s.fleet.Call(ctx, target(p), capacityconnect.CapacityServiceControlJobProcedure, in, out)
	return answered(out.GetJob(), err)
}

// observe takes in what a run's computer said about it.
func (s *Service) observe(t *task, r *run, job *capacityv1.QueuedJob) saving {
	r.Phase, r.Job, r.ObservedAt, r.Refusal = sent, job, s.now(), ""
	if ended(job) {
		return s.settle(t, r)
	}
	return saving{runs: []*run{r}}
}

// settle ends a run, and starts what follows it: the next round of a repeating
// task, or another start of something that should never have ended.
func (s *Service) settle(t *task, r *run) saving {
	r.Phase = settled
	if r.Wanted == superseded {
		// Another run took its place. It starts nothing and counts for nothing.
		return saving{runs: []*run{r}}
	}
	if r.cutShort() && !t.Canceled {
		return s.again(t, r, saving{runs: []*run{r}})
	}
	v := saving{runs: []*run{r}, measured: measured(t, r)}
	if t.Canceled || r.Wanted == withdraw {
		return v
	}
	if t.repeats() {
		return s.plannedAfter(t, r, v)
	} else if t.Spec.GetAlwaysOn() && r.Job.GetFailureKind() == string(schedule.FailureLeaseLost) {
		v.runs = append(v.runs, s.newRun(t, r, string(schedule.StartNow), s.now()))
	}
	return v
}

// nextRound is the first round after a moment. Rounds missed while a computer
// was off are not caught up one by one: one late run stands for them.
func (s *Service) nextRound(t *task, previous *run, after time.Time) *run {
	rule, err := newRule(t.Spec.GetRepeat(), t.FirstRound)
	if err != nil {
		warn("a repeating task has a rule that cannot be read", err, "task", t.ID)
		return nil
	}
	round := rule.after(after)
	if round.IsZero() {
		return nil
	}
	start := string(schedule.StartAt)
	if t.Spec.GetWhen().GetQuiet() {
		start = string(schedule.StartQuiet)
	}
	next := s.newRun(t, previous, start, round)
	if t.Approval != "" {
		// Each round is rented its own computer. This one's is not there yet.
		next.Place = Place{}
	}
	return next
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// read asks one computer for its queue and for the runs known by id.
func (s *Service) read(ctx context.Context, p Place, ids []string) (*capacityv1.GetCapacityQueueResponse, error) {
	out := &capacityv1.GetCapacityQueueResponse{}
	// A computer answers for at most this many at once.
	const most = 500
	for start := 0; start == 0 || start < len(ids); start += most {
		part := &capacityv1.GetCapacityQueueResponse{}
		if err := s.fleet.Call(ctx, target(p), capacityconnect.CapacityServiceGetCapacityQueueProcedure, &capacityv1.GetCapacityQueueRequest{Ids: ids[start:min(start+most, len(ids))]}, part); err != nil {
			return nil, err
		}
		part.Jobs = append(out.GetJobs(), part.GetJobs()...)
		out = part
	}
	return out, nil
}

// fresh brings a run up to date before a person changes it, when its computer
// answers. The caller holds the task's lock.
func (s *Service) fresh(ctx context.Context, t *task, r *run) {
	if r == nil || !r.mayBeThere() {
		return
	}
	if node, err := s.node(ctx, r.Place); err != nil || !node.Online {
		return
	}
	queue, err := s.read(ctx, r.Place, []string{r.ID})
	if err != nil {
		return
	}
	if err := s.learn(ctx, t, r, queue); err != nil {
		warn("a task's state could not be kept", err, "task", t.ID)
	}
}

// learn records what a computer's answer says about one run.
func (s *Service) learn(ctx context.Context, t *task, r *run, queue *capacityv1.GetCapacityQueueResponse) error {
	i := slices.IndexFunc(queue.GetJobs(), func(job *capacityv1.QueuedJob) bool { return job.GetId() == r.ID })
	switch {
	case i >= 0:
		return s.db.save(ctx, s.now(), s.observe(t, r, queue.GetJobs()[i]))
	case r.Phase == sent:
		// A computer never forgets an id it was given, so its queue was lost.
		r.Refusal, r.ObservedAt = "", s.now()
		r.Job.State, r.Job.FailureKind, r.Job.Reason = string(schedule.StateFailed), string(schedule.FailureLeaseLost), t.Place.Name+" no longer knows this task"
		return s.db.save(ctx, s.now(), s.settle(t, r))
	}
	return nil
}

var (
	errBegan = errors.New("it has already started")
	errMaybe = errors.New("may already have it")
)

// takeBack removes a run from its computer only if it has not started, so
// moving a task never runs it twice. The caller holds the task's lock.
func (s *Service) takeBack(ctx context.Context, t *task, r *run) error {
	if r == nil || r.Phase == settled {
		return nil
	}
	if err := s.pull(ctx, t, r); err != nil {
		return err
	}
	r.Refusal = "" // What went wrong before is not why it leaves.
	return s.db.save(ctx, s.now(), saving{runs: []*run{r}})
}

// pull does what takeBack does, and leaves it to the caller to save the run.
func (s *Service) pull(ctx context.Context, t *task, r *run) error {
	wanted := r.Wanted
	r.Wanted = withdraw
	if r.mayBeThere() {
		job, err := s.control(ctx, r.Place, &capacityv1.ControlJobRequest{Id: r.ID, Action: "withdraw"})
		var refused *Refusal
		switch {
		case err == nil && ended(job):
			r.Job, r.ObservedAt = job, s.now()
		case err == nil:
			r.Wanted = wanted
			return errBegan
		case errors.As(err, &refused):
			r.Wanted = wanted
			phase := r.Phase
			s.fresh(ctx, t, r)
			if r.Job != nil && (phase == sent || r.Phase != waiting) {
				return errBegan
			}
			if s.now().Sub(r.TriedAt) < inFlight {
				return errMaybe
			}
			r.Wanted = withdraw
		default:
			r.Wanted = wanted
			return fmt.Errorf("%w: %w", errMaybe, errAway)
		}
	}
	r.Phase = settled
	return nil
}

// callOff stops a run wherever it is. A computer that does not answer is told
// when it returns. The caller holds the task's lock.
func (s *Service) callOff(ctx context.Context, t *task, r *run) error {
	if r == nil || r.Phase == settled {
		return nil
	}
	r.Wanted = cancel
	if !r.mayBeThere() {
		return s.db.save(ctx, s.now(), s.settle(t, r))
	}
	if err := s.db.save(ctx, s.now(), saving{runs: []*run{r}}); err != nil {
		return err
	}
	job, err := s.control(ctx, r.Place, &capacityv1.ControlJobRequest{Id: r.ID, Action: "cancel"})
	if err == nil {
		return s.db.save(ctx, s.now(), s.observe(t, r, job))
	}
	var refused *Refusal
	if errors.As(err, &refused) && r.Phase == waiting && s.now().Sub(r.TriedAt) >= inFlight {
		// It was asked, does not know the run, and no send is on its way.
		return s.db.save(ctx, s.now(), s.settle(t, r))
	}
	s.soon()
	return nil
}

func seriesOf(spec *tasksv1.TaskSpec) string {
	kind, name := spec.GetKindId(), spec.GetKindId()
	if typed(spec) {
		// Its kind may be named or left empty, and it is the same work.
		kind, name = "", "typed"
	}
	what := &tasksv1.TaskSpec{KindId: kind, Inputs: spec.GetInputs(), Command: spec.GetCommand()}
	return "task/" + name + "/" + digestOf(what)[:12]
}
