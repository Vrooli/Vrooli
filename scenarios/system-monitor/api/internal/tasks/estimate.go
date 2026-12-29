package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/kinds"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

// KindLister lists the ready-made kinds as one computer can run them.
type KindLister interface {
	Kinds(ctx context.Context) ([]capacityapp.KindView, error)
}

// Kinds lists what people can run, as this computer has it.
func (s *Service) Kinds(ctx context.Context) ([]*tasksv1.TaskKind, error) {
	views, err := s.kinds.Kinds(ctx)
	if err != nil {
		return nil, err
	}
	var out []*tasksv1.TaskKind
	for _, view := range views {
		kind := &tasksv1.TaskKind{
			Id: view.ID, Name: view.Name, Icon: view.Icon, Takes: view.Takes, Gives: view.Gives, AlwaysOn: view.AlwaysOn, Typed: view.Typed, Install: view.Missing,
			Need: needOf(view.Need, time.Duration(view.Seconds*float64(time.Second)), tasksv1.NeedBasis_NEED_BASIS_GUESS),
		}
		for _, input := range view.Inputs {
			shown := &tasksv1.KindInput{Id: input.ID, Label: input.Label, Type: input.Type, Required: input.Required, DefaultValue: input.Default}
			for _, choice := range input.Choices {
				c := &tasksv1.KindChoice{Id: choice.ID, Name: choice.Name}
				if choice.Need != (sharedcapacity.Demand{}) {
					c.Need = needOf(choice.Need, 0, tasksv1.NeedBasis_NEED_BASIS_MODEL_SIZE)
				}
				shown.Choices = append(shown.Choices, c)
			}
			kind.Inputs = append(kind.Inputs, shown)
		}
		out = append(out, kind)
	}
	return out, nil
}

func needOf(d sharedcapacity.Demand, expected time.Duration, basis tasksv1.NeedBasis) *tasksv1.Need {
	need := &tasksv1.Need{Cores: float64(d.CPUMilli) / 1000, MemoryBytes: d.RAMBytes, GpuMemoryBytes: d.VRAMBytes, Basis: basis}
	if expected > 0 {
		need.Expected = durationpb.New(expected)
	}
	return need
}

// Estimate says what a task needs, and what that is based on.
func (s *Service) Estimate(ctx context.Context, req *tasksv1.EstimateRequest) (*tasksv1.Need, error) {
	if _, ok := kinds.Get(req.GetKindId()); req.GetKindId() != "" && !ok {
		return nil, invalid("there is no such kind of task")
	}
	return s.estimate(ctx, &tasksv1.TaskSpec{KindId: req.GetKindId(), Inputs: req.GetInputs(), Command: req.GetCommand()})
}

const (
	// learnFrom is how many past runs count. Older ones say less about today.
	learnFrom = 6
	// room is added to the most a run used, in parts of a hundred, because the
	// next one is never exactly the same.
	room = 10
)

// estimate looks for the closest evidence: the same work before, then the
// chosen model's size, then other work of the same kind, then a guess. A
// model's own size says more about it than a run with another model does.
func (s *Service) estimate(ctx context.Context, spec *tasksv1.TaskSpec) (*tasksv1.Need, error) {
	id := spec.GetKindId()
	if typed(spec) {
		id = "other"
	}
	kind, ok := kinds.Get(id)
	if !ok {
		return nil, invalid("there is no such kind of task")
	}
	guess := needOf(kind.Guess.Demand(), kind.Guess.Expected(), tasksv1.NeedBasis_NEED_BASIS_GUESS)
	same, err := s.db.measured(ctx, "series", seriesOf(spec), learnFrom)
	if err != nil {
		return nil, err
	}
	if need := learned(same, guess); need != nil {
		return need, nil
	}
	if need := s.modelNeed(ctx, kind, spec, guess); need != nil {
		return need, nil
	}
	if !typed(spec) {
		// Two typed commands have nothing in common but being typed.
		alike, err := s.db.measured(ctx, "kind_id", id, learnFrom)
		if err != nil {
			return nil, err
		}
		if need := learned(alike, guess); need != nil {
			return need, nil
		}
	}
	return guess, nil
}

func (s *Service) modelNeed(ctx context.Context, kind kinds.Kind, spec *tasksv1.TaskSpec, guess *tasksv1.Need) *tasksv1.Need {
	if !slices.ContainsFunc(kind.Inputs, func(i kinds.Input) bool { return i.From != "" }) || s.kinds == nil {
		return nil
	}
	listed, err := s.Kinds(ctx)
	if err != nil {
		return nil
	}
	for _, k := range listed {
		for _, input := range k.GetInputs() {
			for _, choice := range input.GetChoices() {
				if k.GetId() != kind.ID || choice.GetNeed() == nil || choice.GetId() != spec.GetInputs()[input.GetId()] {
					continue
				}
				need := proto.Clone(choice.GetNeed()).(*tasksv1.Need)
				need.Cores = max(need.GetCores(), guess.GetCores())
				need.Expected, need.Basis = guess.GetExpected(), tasksv1.NeedBasis_NEED_BASIS_MODEL_SIZE
				return need
			}
		}
	}
	return nil
}

// learned turns past runs into the next one's need. A run that ended for want
// of memory shows that what it had was too little; it says nothing about time.
func learned(past []measurement, guess *tasksv1.Need) *tasksv1.Need {
	var times []float64
	var cpu, memory, gpu, enough, enoughGPU int64
	var runs int32
	for _, m := range past {
		switch schedule.FailureKind(m.Failure) {
		case "":
			times = append(times, m.Seconds)
		case schedule.FailureOutOfMemory:
			enough = max(enough, nextSize(max(m.AskedMemory, m.Memory)))
		case schedule.FailureOutOfGPUMemory:
			enoughGPU = max(enoughGPU, nextSize(max(m.AskedGPUMemory, m.GPUMemory)))
		default:
			// It ended early for another reason, before its peak perhaps.
			continue
		}
		runs++
		cpu, memory, gpu = max(cpu, m.CPUMilli), max(memory, m.Memory), max(gpu, m.GPUMemory)
	}
	if runs == 0 {
		return nil
	}
	need := proto.Clone(guess).(*tasksv1.Need)
	need.Basis, need.Runs = tasksv1.NeedBasis_NEED_BASIS_LAST_RUNS, runs
	if len(times) > 0 {
		slices.Sort(times)
		need.Expected = durationpb.New(time.Duration(times[len(times)/2] * float64(time.Second)).Round(time.Second))
		if need.Expected.AsDuration() < time.Second {
			need.Expected = durationpb.New(time.Second)
		}
	}
	// A zero was not measured, so what the kind usually needs stands.
	if cpu > 0 {
		need.Cores = float64(cpu) / 1000
	}
	if memory = max(withRoom(memory), enough); memory > 0 {
		need.MemoryBytes = memory
	}
	if gpu = max(withRoom(gpu), enoughGPU); gpu > 0 {
		need.GpuMemoryBytes = gpu
	}
	return need
}

func withRoom(bytes int64) int64 { return bytes + bytes/100*room }

// ---- trials ----

const trialTime = 5 * time.Minute

// StartTrial runs a task for up to five minutes and measures the most it used.
func (s *Service) StartTrial(ctx context.Context, who Caller, req *tasksv1.StartTrialRequest) (*tasksv1.Trial, error) {
	key := strings.TrimSpace(req.GetIdempotencyKey())
	if key == "" || len(key) > 200 {
		return nil, invalid("a trial needs a key, so pressing twice runs it once")
	}
	mu := s.lock("trial:" + key)
	mu.Lock()
	defer mu.Unlock()
	digest := digestOf(req, who.Who)
	tr, err := s.db.trialWhere(ctx, "idempotency_key", key)
	if err != nil && !errors.Is(err, errNotFound) {
		return nil, err
	}
	if tr != nil && tr.Digest != digest {
		return nil, invalid("that key belongs to another trial")
	}
	if tr == nil {
		asked := proto.Clone(req.GetSpec()).(*tasksv1.TaskSpec)
		if asked != nil {
			asked.When, asked.Repeat = &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}, nil
		}
		spec, err := s.check(ctx, asked)
		if err != nil {
			return nil, err
		}
		if req.GetComputerId() == "" {
			return nil, invalid("choose a computer to try it on")
		}
		p, err := s.place(ctx, who, req.GetComputerId())
		if err != nil {
			return nil, err
		}
		if err := s.welcome(ctx, who, spec, p); err != nil {
			return nil, err
		}
		if wantsFiles(spec) && !p.Local {
			return nil, cannot("a short try cannot take a folder along. Try it on this computer first")
		}
		if node, err := s.node(ctx, p); err != nil || !node.Online {
			return nil, away("%s is not answering", p.Name)
		}
		if rests, err := s.resting(ctx, p); err != nil || rests {
			return nil, errors.Join(err, cannot("%s is being parked", p.Name))
		}
		spec.AlwaysOn, spec.TimeLimit = false, durationpb.New(trialTime)
		if spec.Need.GetExpected().AsDuration() <= 0 || spec.Need.GetExpected().AsDuration() > trialTime {
			spec.Need.Expected = durationpb.New(trialTime)
		}
		tr = &trial{ID: newID("trial-"), Key: key, Digest: digest, Spec: spec, Place: p, CreatedAt: s.now()}
		if err := s.db.putTrial(ctx, tr); err != nil {
			return nil, err
		}
	}
	if tr.Job == nil {
		// Asked once it is stored, so that parking a computer sees either this
		// trial or none.
		if rests, err := s.resting(ctx, tr.Place); err != nil || rests {
			return nil, errors.Join(err, cannot("that computer is being parked"))
		}
		if err := s.allowed(ctx, who.Who, tr.Place, lately); err != nil {
			return nil, hears(tr.Place, err)
		}
		asked := &task{Spec: tr.Spec, Who: who.Who}
		dir, _, err := s.filesBefore(ctx, asked, &run{ID: tr.ID, Place: tr.Place})
		var job *capacityv1.QueuedJob
		if err == nil {
			job, err = s.submit(ctx, target(tr.Place), tr.ID, asked, string(schedule.StartNow), time.Time{}, dir)
		}
		var refused *Refusal
		if errors.As(err, &refused) {
			return nil, cannot("%s", refused.Detail)
		}
		if err != nil {
			return nil, away("%s did not answer. Press again to see if the trial started", tr.Place.ComputerID)
		}
		tr.Job = job
		if err := s.db.putTrial(ctx, tr); err != nil {
			return nil, err
		}
	}
	return viewTrial(tr), nil
}

// GetTrial reads how a trial is going.
func (s *Service) GetTrial(ctx context.Context, id string) (*tasksv1.Trial, error) {
	tr, err := s.db.trialWhere(ctx, "id", id)
	if errors.Is(err, errNotFound) {
		return nil, notFound()
	}
	if err != nil {
		return nil, err
	}
	if ended(tr.Job) {
		return viewTrial(tr), nil
	}
	queue, err := s.read(ctx, tr.Place, []string{tr.ID})
	if err != nil {
		return nil, away("the computer it runs on is not answering")
	}
	for _, job := range queue.GetJobs() {
		if job.GetId() == tr.ID {
			tr.Job = job
			if err := s.db.putTrial(ctx, tr); err != nil {
				return nil, err
			}
		}
	}
	return viewTrial(tr), nil
}

func viewTrial(tr *trial) *tasksv1.Trial {
	out := &tasksv1.Trial{Id: tr.ID, State: "waiting"}
	r := &run{Phase: settled, Job: tr.Job}
	began := at(tr.Job.GetStartedAt())
	switch schedule.State(tr.Job.GetState()) {
	case schedule.StateRunning:
		out.State = "running"
		if !began.IsZero() {
			out.EndsAt = stamp(began.Add(trialTime))
		}
	case schedule.StateCompleted:
		out.State, out.Measured = "measured", used(r)
	case schedule.StateFailed, schedule.StateCanceled:
		// Being stopped after five minutes is how a trial is meant to end.
		if out.Measured = used(r); tr.Job.GetFailureKind() == string(schedule.FailureTimeLimit) && out.Measured != nil {
			// How long the whole task takes was not seen.
			out.State, out.Measured.Expected = "measured", nil
			return out
		}
		out.State, out.Failure = "failed", failure(r)
	}
	if out.State == "measured" && out.Measured == nil {
		out.State, out.Failure = "failed", &tasksv1.Failure{Kind: "command_failed", Detail: "It ended before anything could be measured"}
	}
	return out
}
