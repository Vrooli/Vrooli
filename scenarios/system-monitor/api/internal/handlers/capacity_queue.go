package handlers

// DOC: docs/reference/api-endpoints.md#capacity

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/kinds"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
	capacitypb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/convert"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

// JobQueue is this computer's own queue. Home selects whose; empty is the
// invoking user's.
type JobQueue interface {
	Defer(context.Context, capacityapp.DeferRequest) (capacityapp.DeferOutput, error)
	QueueJobs(ctx context.Context, home string, ids []string) ([]schedule.Job, error)
	QueueShow(ctx context.Context, home, id string) (capacityapp.QueueJobDetail, error)
	QueueReschedule(ctx context.Context, home, id string, start schedule.StartMode, after time.Time) (schedule.Job, error)
	QueueExtend(ctx context.Context, home, id string, limit time.Duration) (schedule.Job, error)
	QueueCancel(ctx context.Context, home, id string) (schedule.Job, error)
	QueueWithdraw(ctx context.Context, home, id string) (schedule.Job, error)
}

// WithQueue gives the handler a queue in another home.
func (h *CapacityHandler) WithQueue(queue JobQueue, home string) *CapacityHandler {
	h.queue, h.home = queue, home
	return h
}

// maxJobsRead bounds how many records one read may ask for by id.
const maxJobsRead = 500

// QueueJob queues a command its caller wrote.
func (h *CapacityHandler) QueueJob(ctx context.Context, req *connect.Request[capacitypb.QueueJobRequest]) (*connect.Response[capacitypb.QueueJobResponse], error) {
	in := req.Msg
	if len(in.GetCommand()) == 0 || strings.TrimSpace(in.GetCommand()[0]) == "" {
		return nil, connectError(apierrors.Validation("command", "say what to run"))
	}
	if demand := in.GetDemand(); demand.GetRamBytes() <= 0 && demand.GetCpuMilli() <= 0 && demand.GetVramBytes() <= 0 {
		return nil, connectError(apierrors.Validation("demand", "say how much memory, processor or graphics memory it needs"))
	}
	if in.GetRunSeconds() <= 0 {
		return nil, connectError(apierrors.Validation("run_seconds", "say how long it should take"))
	}
	job, err := h.submit(ctx, in, req.Header().Get("X-Agent-Identity-Token") != "", func(r *capacityapp.DeferRequest) {
		r.Argv, r.Dir = in.GetCommand(), in.GetDir()
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&capacitypb.QueueJobResponse{Job: job}), nil
}

// QueueKindJob queues a ready-made kind. A command or folder beside it is
// refused rather than ignored: the caller may hold no right to send one.
func (h *CapacityHandler) QueueKindJob(ctx context.Context, req *connect.Request[capacitypb.QueueKindJobRequest]) (*connect.Response[capacitypb.QueueKindJobResponse], error) {
	in := req.Msg.GetJob()
	if len(in.GetCommand()) > 0 || in.GetDir() != "" {
		return nil, connectError(apierrors.Validation("command", "a ready-made kind brings its own command"))
	}
	if kind, ok := kinds.Get(req.Msg.GetKindId()); !ok || kind.Typed {
		return nil, connectError(apierrors.Validation("kind_id", "this computer has no such ready-made kind"))
	}
	job, err := h.submit(ctx, in, req.Header().Get("X-Agent-Identity-Token") != "", func(r *capacityapp.DeferRequest) {
		r.Kind, r.Inputs = req.Msg.GetKindId(), req.Msg.GetInputs()
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&capacitypb.QueueKindJobResponse{Job: job}), nil
}

func (h *CapacityHandler) submit(ctx context.Context, in *capacitypb.QueueJobRequest, byAgent bool, what func(*capacityapp.DeferRequest)) (*capacitypb.QueuedJob, error) {
	id := strings.TrimSpace(in.GetId())
	if id == "" || id != in.GetId() || len(id) > 200 {
		return nil, connectError(apierrors.Validation("id", "a job needs an id, so sending it twice runs it once"))
	}
	askedBy := in.GetAskedByKind()
	if byAgent {
		// The caller's own proof outranks what the request says about it.
		askedBy = schedule.AskedByAgent
	}
	if askedBy != "person" && askedBy != schedule.AskedByAgent {
		return nil, connectError(apierrors.Validation("asked_by_kind", "say who asked: person or agent"))
	}
	start, after, err := startOf(in.GetStart(), in.GetNotBefore())
	if err != nil {
		return nil, err
	}
	demand := in.GetDemand()
	request := capacityapp.DeferRequest{
		HomeDir: h.home, ID: id, Owner: in.GetOwner(), Series: in.GetSeries(),
		Demand: sharedcapacity.Demand{RAMBytes: demand.GetRamBytes(), CPUMilli: demand.GetCpuMilli(), VRAMBytes: demand.GetVramBytes(), GPUUUID: demand.GetGpuUuid()},
		Start:  start, After: after, AskedByKind: askedBy, AskedBy: in.GetAskedBy(),
		// Whoever sent it decides about a second try, with its first failure
		// in view.
		Attempts: 1,
	}
	for name, seconds := range map[string]float64{"run_seconds": in.GetRunSeconds(), "limit_seconds": in.GetLimitSeconds()} {
		if !validSeconds(seconds) {
			return nil, connectError(apierrors.Validation(name, "is not a time"))
		}
	}
	request.Run, request.Limit = duration(in.GetRunSeconds()), duration(in.GetLimitSeconds())
	what(&request)
	out, err := h.queue.Defer(ctx, request)
	if err != nil {
		return nil, queueError(err)
	}
	return convert.QueuedJobToProto(out.Job, out.Created), nil
}

// ControlJob reads or changes one job. Every action names the state it wants,
// so a caller that never heard the answer can send it again.
func (h *CapacityHandler) ControlJob(ctx context.Context, req *connect.Request[capacitypb.ControlJobRequest]) (*connect.Response[capacitypb.ControlJobResponse], error) {
	in := req.Msg
	if strings.TrimSpace(in.GetId()) == "" {
		return nil, connectError(apierrors.Validation("id", "name a job"))
	}
	var job schedule.Job
	var err error
	switch in.GetAction() {
	case "get":
		detail, showErr := h.queue.QueueShow(ctx, h.home, in.GetId())
		if showErr != nil {
			return nil, queueError(showErr)
		}
		out := convert.QueuedJobToProto(detail.Job, false)
		out.OutputTail = detail.Tail
		return connect.NewResponse(&capacitypb.ControlJobResponse{Job: out}), nil
	case "cancel":
		job, err = h.queue.QueueCancel(ctx, h.home, in.GetId())
	case "withdraw":
		job, err = h.queue.QueueWithdraw(ctx, h.home, in.GetId())
	case "start_now":
		job, err = h.queue.QueueReschedule(ctx, h.home, in.GetId(), schedule.StartNow, time.Time{})
	case "reschedule":
		start, after, parseErr := startOf(in.GetStart(), in.GetNotBefore())
		if parseErr != nil {
			return nil, parseErr
		}
		if start == schedule.StartNow {
			return nil, connectError(apierrors.Validation("start", "choose quiet or at"))
		}
		job, err = h.queue.QueueReschedule(ctx, h.home, in.GetId(), start, after)
	case "extend":
		if in.GetLimitSeconds() <= 0 || !validSeconds(in.GetLimitSeconds()) {
			return nil, connectError(apierrors.Validation("limit_seconds", "say how long it may run in all"))
		}
		job, err = h.queue.QueueExtend(ctx, h.home, in.GetId(), duration(in.GetLimitSeconds()))
	default:
		return nil, connectError(apierrors.Validation("action", "must be cancel, withdraw, reschedule, start_now, extend or get"))
	}
	if err != nil {
		return nil, queueError(err)
	}
	return connect.NewResponse(&capacitypb.ControlJobResponse{Job: convert.QueuedJobToProto(job, false)}), nil
}

// GetCapacityQueue returns the queue, and in the same read the records a
// caller knows by id.
func (h *CapacityHandler) GetCapacityQueue(ctx context.Context, req *connect.Request[capacitypb.GetCapacityQueueRequest]) (*connect.Response[capacitypb.GetCapacityQueueResponse], error) {
	if len(req.Msg.GetIds()) > maxJobsRead {
		return nil, connectError(apierrors.Validation("ids", "asks for more than 500 jobs"))
	}
	queue, err := h.capacity.Queue(ctx)
	if err != nil {
		return nil, connectError(apierrors.Internal("failed to read the deferred-work queue", err))
	}
	out := convert.CapacityQueueToProto(queue)
	if ids := slices.Compact(slices.Sorted(slices.Values(req.Msg.GetIds()))); len(ids) > 0 {
		jobs, err := h.queue.QueueJobs(ctx, h.home, ids)
		if err != nil {
			return nil, connectError(apierrors.Internal("failed to read the deferred-work queue", err))
		}
		for _, job := range jobs {
			out.Jobs = append(out.Jobs, convert.QueuedJobToProto(job, false))
		}
	}
	return connect.NewResponse(out), nil
}

func startOf(start, notBefore string) (schedule.StartMode, time.Time, error) {
	var at time.Time
	if notBefore != "" {
		var err error
		if at, err = time.Parse(time.RFC3339, notBefore); err != nil {
			return "", at, connectError(apierrors.Validation("not_before", "is not a time (RFC3339)"))
		}
	}
	mode := schedule.StartMode(start)
	if !mode.Valid() {
		return "", at, connectError(apierrors.Validation("start", "must be now, quiet or at"))
	}
	if (mode == schedule.StartAt) == at.IsZero() && mode != schedule.StartQuiet {
		return "", at, connectError(apierrors.Validation("not_before", "goes with a start at a time, and only with that"))
	}
	return mode, at, nil
}

func validSeconds(seconds float64) bool {
	return !math.IsNaN(seconds) && seconds >= 0 && seconds <= 366*24*3600
}

func duration(seconds float64) time.Duration { return time.Duration(seconds * float64(time.Second)) }

// queueError keeps the queue's own words, which are written for people, and
// gives a caller on another computer a code to act on.
func queueError(err error) error {
	code := connect.CodeInternal
	switch {
	case errors.Is(err, schedule.ErrJobNotFound):
		code = connect.CodeNotFound
	case errors.Is(err, capacityapp.ErrAgentsNotAllowed):
		return connect.NewError(connect.CodePermissionDenied, errors.New(tasks.AgentsOff))
	case errors.Is(err, kinds.ErrInput), errors.Is(err, kinds.ErrNotInstalled), errors.Is(err, schedule.ErrNotLeasable):
		code = connect.CodeFailedPrecondition
	case errors.Is(err, schedule.ErrInvalidJob):
		code = connect.CodeInvalidArgument
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return connectError(err)
	}
	return connect.NewError(code, err)
}
