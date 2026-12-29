package tasks

import (
	"context"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/schedule"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func stamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// holds are the queue's reasons in the words of the task contract.
var holds = map[string]string{
	"notDue": "not_due", "busyAhead": "busy_ahead", "noRoom": "no_room", "downtime": "downtime", "permission": "permission", "error": "error",
}

// holdDetail is the queue's own reason, except where a person needs to know what
// to change.
func holdDetail(hold, reason string) string {
	if hold == "permission" {
		return sentence(AgentsOff)
	}
	return reason
}

// view is a task as people see it. silent says its computer did not answer
// this time, so what is shown is what it last said.
func (s *Service) view(t *task, runs []*run, past int32, silent func(Place) bool) *tasksv1.Task {
	out := &tasksv1.Task{
		Id: t.ID, Spec: proto.Clone(t.Spec).(*tasksv1.TaskSpec), Who: t.Who, ComputerId: t.Place.ComputerID, ComputerName: t.Place.Name,
		OperationId: t.OperationID, PastRuns: past, CreatedAt: stamp(t.CreatedAt),
	}
	now := s.now()
	r := first(runs)
	if t.repeats() && !t.Canceled {
		out.NextRounds = s.rounds(t, r, now)
	}
	if t.OperationID != "" && t.OperationState == int32(rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER) {
		out.State = tasksv1.TaskState_TASK_STATE_WAITING_FOR_ANSWER
		return out
	}
	out.DoneOnComputerId = s.doneOn(context.Background(), runs)
	if r == nil || r.Phase == settled && t.Place.ComputerID == "" && !t.Canceled {
		out.State = tasksv1.TaskState_TASK_STATE_NEEDS_COMPUTER
		if len(runs) > 0 {
			out.HoldDetail = sentence(runs[0].Refusal) // Why it has none any more.
		}
		return out
	}
	defer s.viewFiles(out, runs)
	quiet := silent(r.Place)
	if parked := s.parkedAs(r.Place); r.Phase != settled && parked != "" && (r.Phase == waiting || quiet) {
		s.viewWaiting(out, t, r, false)
		out.HoldDetail = t.Place.Name + " is " + parked + ". This goes on when it is back"
	} else if r.Phase == waiting && (t.awaits() || t.OperationState == heldOperation && !t.Place.joined()) {
		s.viewAwaiting(out, t, r)
	} else if r.Phase == waiting {
		s.viewWaiting(out, t, r, quiet)
	} else {
		viewJob(out, t.Spec, r, now)
		out.Stale = quiet && r.Phase != settled
	}
	if note := s.replacedNote(context.Background(), r, runs, wantsFiles(t.Spec)); note != "" && out.HoldDetail == "" {
		out.HoldDetail = note
	}
	if r.Wanted == cancel && r.Phase != settled {
		out.HoldDetail = "It will be stopped when " + t.Place.Name + " answers"
	}
	if !r.began() {
		// A round that has not started yet shows how the last one went.
		for _, before := range runs {
			if before != r && before.Phase == settled && !before.withdrawn() && before.Wanted != startOver && before.Wanted != superseded {
				out.Failure, out.Measured, out.Suggested = failure(before), used(before), suggested(t.Spec, before)
				out.FinishedAt = stamp(at(before.Job.GetCompletedAt()))
				break
			}
		}
	}
	return out
}

// parkedAs says how far a computer is with being parked or coming back. Empty
// is neither.
func (s *Service) parkedAs(p Place) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.parked[p.ComputerID]
}

func (s *Service) viewWaiting(out *tasksv1.Task, t *task, r *run, quiet bool) {
	out.State = tasksv1.TaskState_TASK_STATE_WAITING_FOR_COMPUTER
	out.ObservedAt, out.Stale = stamp(r.ObservedAt), quiet
	if r.Start == string(schedule.StartAt) {
		out.StartsAt = stamp(r.Round)
		out.EndsAt = stamp(r.Round.Add(t.Spec.GetNeed().GetExpected().AsDuration()))
	}
	switch {
	case !t.Place.joined():
		out.HoldDetail = "Waiting for " + t.Place.Name + " to start"
	case r.Refusal != "":
		// It answered and said no, or a setting does. That is not being away.
		out.Hold, out.HoldDetail = r.hold(), sentence(r.Refusal)
	default:
		out.HoldDetail = "Waiting for " + t.Place.Name
	}
}

// viewJob is what a computer's queue said.
func viewJob(out *tasksv1.Task, spec *tasksv1.TaskSpec, r *run, now time.Time) {
	job := r.Job
	out.ObservedAt = stamp(r.ObservedAt)
	began, finished := at(job.GetStartedAt()), at(job.GetCompletedAt())
	expected := time.Duration(job.GetRunSeconds() * float64(time.Second))
	out.StartedAt, out.FinishedAt = stamp(began), stamp(finished)
	if r.Phase == settled && job == nil {
		out.State = tasksv1.TaskState_TASK_STATE_FAILED
		if r.Wanted == cancel {
			out.State = tasksv1.TaskState_TASK_STATE_STOPPED
		}
		out.Failure = failure(r)
		return
	}
	switch schedule.State(job.GetState()) {
	case schedule.StateCompleted:
		out.State = tasksv1.TaskState_TASK_STATE_DONE
	case schedule.StateFailed:
		out.State = tasksv1.TaskState_TASK_STATE_FAILED
	case schedule.StateCanceled:
		out.State = tasksv1.TaskState_TASK_STATE_STOPPED
	case schedule.StateRunning:
		out.State = tasksv1.TaskState_TASK_STATE_RUNNING
		if spec.GetAlwaysOn() {
			out.State = tasksv1.TaskState_TASK_STATE_ALWAYS_ON
			return
		}
		viewRunning(out, spec, job, began, expected, now)
		return
	default:
		out.State = tasksv1.TaskState_TASK_STATE_PLANNED
		out.StartedAt = nil
		out.Hold, out.HoldDetail = holds[job.GetHold()], holdDetail(job.GetHold(), job.GetReason())
		if out.Hold == "busy_ahead" && r.Start == string(schedule.StartQuiet) {
			out.Hold = "quiet"
		}
		if due := at(job.GetDue()); r.Start == string(schedule.StartAt) || due.After(now) {
			out.StartsAt = stamp(due)
			if !spec.GetAlwaysOn() && !due.IsZero() {
				out.EndsAt = stamp(due.Add(expected))
			}
		}
		return
	}
	out.EndsAt = out.FinishedAt
	out.Failure, out.Measured, out.Suggested = failure(r), used(r), suggested(spec, r)
}

// viewRunning says when a running task is done. TimeLeft marks one that is past
// its expected time, which is a choice for a person: keep it, or let it stop.
// Keeping it going settles that until the new end is close: as close as the
// first one was to the expected time, or the last quarter of what was added if
// that is shorter.
func viewRunning(out *tasksv1.Task, spec *tasksv1.TaskSpec, job *capacityv1.QueuedJob, began time.Time, expected time.Duration, now time.Time) {
	if began.IsZero() {
		return
	}
	end := began.Add(expected)
	limit := time.Duration(job.GetLimitSeconds() * float64(time.Second))
	if limit > 0 && (now.After(end) || limit < expected) {
		end = began.Add(limit)
		left := max(0, end.Sub(now))
		first := limitOf(spec, true).AsDuration()
		warn := first - expected
		if added := limit - first; added > time.Second {
			warn = min(warn, added/4)
		}
		if limit < expected || left <= warn+time.Second {
			out.TimeLeft = durationpb.New(left)
		}
	}
	out.EndsAt = stamp(end)
}

func (s *Service) rounds(t *task, r *run, now time.Time) []*timestamppb.Timestamp {
	rule, err := newRule(t.Spec.GetRepeat(), t.FirstRound)
	if err != nil {
		return nil
	}
	const shown = 7
	var out []*timestamppb.Timestamp
	after := now
	if r != nil && r.Phase != settled {
		if !r.began() && r.Start != string(schedule.StartNow) {
			out = append(out, stamp(r.Round))
		}
		after = latest(now, r.Round)
	}
	for _, round := range rule.next(after, shown-len(out)) {
		out = append(out, stamp(round))
	}
	return out
}

// lost says that nobody saw how a failed run ended.
func lost(job *capacityv1.QueuedJob) bool {
	// A queue that knows no failure kinds says it only in its reason. That half
	// can go once no computer runs such a queue any more. It is only for what
	// people read: what runs next is decided by the failure kind alone.
	return job.GetFailureKind() == string(schedule.FailureLeaseLost) ||
		job.GetFailureKind() == "" && strings.HasPrefix(job.GetReason(), "lease expired")
}

// failure says why a run did not work, or nil.
func failure(r *run) *tasksv1.Failure {
	job := r.Job
	if job == nil {
		if r.Refusal == "" {
			return nil
		}
		return &tasksv1.Failure{Kind: "refused", Detail: sentence(r.Refusal)}
	}
	if schedule.State(job.GetState()) != schedule.StateFailed {
		return nil
	}
	out := &tasksv1.Failure{Kind: job.GetFailureKind(), Detail: job.GetReason(), ExitCode: job.GetExitCode()}
	if lost(job) {
		out.Kind, out.Detail = "computer_lost", "It may have finished, or may still be running. Running it again may do the work twice."
		if job.GetCompletedAt() == "" {
			// No queue closed this record. Its reason is ours, and meant for people.
			out.Detail = sentence(job.GetReason()) + ". " + out.Detail
		}
		return out
	}
	switch schedule.FailureKind(out.Kind) {
	case schedule.FailureOutOfMemory:
		out.PeakBytes = job.GetPeak().GetRamBytes()
	case schedule.FailureOutOfGPUMemory:
		out.PeakBytes = job.GetPeak().GetVramBytes()
	}
	return out
}

// used is what a run took at most. Nothing measured is nil, not zero.
func used(r *run) *tasksv1.Need {
	began, finished := at(r.Job.GetStartedAt()), at(r.Job.GetCompletedAt())
	if began.IsZero() || finished.Before(began) || r.Job.GetPeak() == nil {
		return nil
	}
	peak := r.Job.GetPeak()
	return &tasksv1.Need{
		Cores: float64(peak.GetCpuMilli()) / 1000, MemoryBytes: peak.GetRamBytes(), GpuMemoryBytes: peak.GetVramBytes(),
		Expected: durationpb.New(finished.Sub(began)), Basis: tasksv1.NeedBasis_NEED_BASIS_MEASURED, Runs: 1,
	}
}

const gib = int64(1) << 30

// sizes are the amounts of memory computers come with.
var sizes = []int64{1, 2, 4, 8, 12, 16, 24, 32, 48, 64, 80, 96, 128, 192, 256, 384, 512, 768, 1024, 2048}

// nextSize is the first size above an amount that was not enough.
func nextSize(amount int64) int64 {
	for _, size := range sizes {
		if size*gib > amount {
			return size * gib
		}
	}
	return amount * 2
}

// suggested is what to look for after a run ended for want of memory.
func suggested(spec *tasksv1.TaskSpec, r *run) *tasksv1.Need {
	out := proto.Clone(spec.GetNeed()).(*tasksv1.Need)
	if schedule.State(r.Job.GetState()) != schedule.StateFailed {
		return nil
	}
	switch schedule.FailureKind(r.Job.GetFailureKind()) {
	case schedule.FailureOutOfMemory:
		out.MemoryBytes = nextSize(max(r.Job.GetDemand().GetRamBytes(), r.Job.GetPeak().GetRamBytes()))
	case schedule.FailureOutOfGPUMemory:
		out.GpuMemoryBytes = nextSize(max(r.Job.GetDemand().GetVramBytes(), r.Job.GetPeak().GetVramBytes()))
	default:
		return nil
	}
	out.Basis, out.Runs = tasksv1.NeedBasis_NEED_BASIS_LAST_RUNS, 1
	return out
}

func measured(t *task, r *run) *measurement {
	began, finished := at(r.Job.GetStartedAt()), at(r.Job.GetCompletedAt())
	if began.IsZero() || finished.IsZero() || schedule.State(r.Job.GetState()) == schedule.StateCanceled {
		// Stopped half way, it says nothing about how much a whole run takes.
		return nil
	}
	peak, demand := r.Job.GetPeak(), r.Job.GetDemand()
	return &measurement{
		RunID: r.ID, Kind: t.Spec.GetKindId(), Series: seriesOf(t.Spec), Failure: failure(r).GetKind(), Seconds: finished.Sub(began).Seconds(),
		AskedMemory: demand.GetRamBytes(), AskedGPUMemory: demand.GetVramBytes(),
		CPUMilli: peak.GetCpuMilli(), Memory: peak.GetRamBytes(), GPUMemory: peak.GetVramBytes(), FinishedAt: finished,
	}
}

func cloneTask(t *tasksv1.Task) *tasksv1.Task { return proto.Clone(t).(*tasksv1.Task) }
