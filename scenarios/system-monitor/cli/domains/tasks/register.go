// Package tasks is the command line for the one list of tasks on every
// computer.
package tasks

import (
	"context"
	"crypto/rand"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Register exposes the task commands.
func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	client, baseURL := cliapp.NewConnectHTTPClient(core)
	return group(tasksconnect.NewTaskServiceClient(client, baseURL))
}

var (
	taskID = cliapp.Positional{Name: "id", Description: "Task id", Required: true}
	digest = cliapp.Flag{Name: "rental-digest", Description: "Digest of the reviewed rental change this needs"}
	key    = cliapp.Flag{Name: "key", Description: "Names this request. Sending the same key again changes nothing more"}
	start  = cliapp.Flag{Name: "when", Description: "now, quiet, or a time such as '2027-01-31 22:00'"}
	needs  = []cliapp.Flag{
		{Name: "cores", Description: "Processor cores it needs"},
		{Name: "memory", Description: "Memory it needs, such as 8GB"},
		{Name: "gpu-memory", Description: "Graphics memory it needs, such as 12GB"},
		{Name: "takes", Description: "How long it is expected to run, such as 90m"},
	}
	what = append([]cliapp.Flag{
		{Name: "kind", Description: "Ready-made kind, from tasks kinds"},
		{Name: "input", Description: "A value for the kind, as name=value", Repeated: true},
		{Name: "title", Description: "What to call it"},
		{Name: "dir", Description: "Folder a typed command runs in"},
		{Name: "send", Description: "Folder on this computer to send with it"},
		{Name: "return", Description: "Folder on this computer its files come back to"},
		{Name: "limit", Description: "Stop it after this long, such as 3h"},
		{Name: "every", Description: "Repeat it", Values: []string{"day", "weekday", "week"}},
		{Name: "time-zone", Description: "Time zone a repeating task keeps its hour in. This computer's when left out"},
		{Name: "always-on", Description: "It never ends by itself", Bool: true},
		start,
	}, needs...)
	typed = []cliapp.Positional{{Name: "command", Description: "Command to run, after --", Repeated: true}}
)

func group(client tasksconnect.TaskServiceClient) cliapp.SubcommandGroup {
	h := &handlers{client: client}
	change := func(name, description string, positionals []cliapp.Positional, flags []cliapp.Flag, action func(cliapp.RunContext, *tasksv1.UpdateTaskRequest) error) cliapp.Command {
		return cliapp.Command{Name: name, Description: description,
			Args:   cliapp.ArgSchema{Positionals: append([]cliapp.Positional{taskID}, positionals...), Flags: append(flags, key)},
			RunCtx: func(ctx cliapp.RunContext) error { return h.update(ctx, action) }}
	}
	simple := func(name, description string, set func(*tasksv1.UpdateTaskRequest)) cliapp.Command {
		return change(name, description, nil, nil, func(_ cliapp.RunContext, req *tasksv1.UpdateTaskRequest) error { set(req); return nil })
	}
	return cliapp.SubcommandGroup{
		Name: "tasks", Description: "Plan and follow tasks on any of your computers", NeedsAPI: true,
		Subcommands: []cliapp.Command{
			{Name: "list", Description: "List tasks on every computer", RunCtx: h.list, Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
				{Name: "computer", Description: "Only this computer"},
				{Name: "from", Description: "Only tasks from this time"}, {Name: "to", Description: "Only tasks up to this time"}}}},
			{Name: "get", Description: "Show one task", RunCtx: h.get, Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{taskID}}},
			{Name: "kinds", Description: "List what can be run, and what each needs", RunCtx: h.kinds},
			{Name: "estimate", Description: "Say what a task would need, and how that is known", RunCtx: h.estimate, Args: cliapp.ArgSchema{Positionals: typed, Flags: what}},
			{Name: "places", Description: "Find where a task would fit, or what is short", RunCtx: h.places, Args: cliapp.ArgSchema{Positionals: typed, Flags: append([]cliapp.Flag{
				{Name: "task", Description: "Look for another place for this task"},
				{Name: "offers", Description: "Also show computers to rent", Bool: true}}, what...)}},
			{Name: "plan", Description: "Plan a task", RunCtx: h.plan, Args: cliapp.ArgSchema{Positionals: typed, Flags: append([]cliapp.Flag{
				{Name: "computer", Description: "Where to run it, from tasks places. 'this' is this computer"}, digest, key}, what...)}},
			change("move", "Move a task to another computer", []cliapp.Positional{{Name: "computer", Description: "Computer id, from tasks places", Required: true}},
				append([]cliapp.Flag{start, digest}, needs...), move),
			change("reschedule", "Start a task at another time", nil, []cliapp.Flag{{Name: "when", Description: start.Description, Required: true}, digest}, func(ctx cliapp.RunContext, req *tasksv1.UpdateTaskRequest) error {
				when, err := whenOf(ctx.Flag("when"))
				req.Action = &tasksv1.UpdateTaskRequest_Reschedule{Reschedule: when}
				return err
			}),
			simple("now", "Start a task as soon as there is room", func(r *tasksv1.UpdateTaskRequest) {
				r.Action = &tasksv1.UpdateTaskRequest_StartNow{StartNow: true}
			}),
			simple("stop", "Ask a running task to stop, then stop it", func(r *tasksv1.UpdateTaskRequest) { r.Action = &tasksv1.UpdateTaskRequest_Stop{Stop: true} }),
			simple("cancel", "Cancel a planned task", func(r *tasksv1.UpdateTaskRequest) { r.Action = &tasksv1.UpdateTaskRequest_Cancel{Cancel: true} }),
			simple("skip", "Leave out the next round of a repeating task", func(r *tasksv1.UpdateTaskRequest) {
				r.Action = &tasksv1.UpdateTaskRequest_SkipNext{SkipNext: true}
			}),
			change("restore", "Bring a skipped round back", []cliapp.Positional{{Name: "round", Description: "Start of the skipped round", Required: true}}, nil, func(ctx cliapp.RunContext, req *tasksv1.UpdateTaskRequest) error {
				at, err := timeOf(ctx.Positional("round"))
				req.Action = &tasksv1.UpdateTaskRequest_RestoreRound{RestoreRound: timestamppb.New(at)}
				return err
			}),
			simple("stop-repeating", "Run no more rounds of a repeating task", func(r *tasksv1.UpdateTaskRequest) {
				r.Action = &tasksv1.UpdateTaskRequest_StopRepeating{StopRepeating: true}
			}),
			change("keep-going", "Let a running task run longer", []cliapp.Positional{{Name: "longer", Description: "How much longer, such as 1h", Required: true}}, []cliapp.Flag{digest}, func(ctx cliapp.RunContext, req *tasksv1.UpdateTaskRequest) error {
				longer, err := durationOf(ctx.Positional("longer"))
				req.Action = &tasksv1.UpdateTaskRequest_KeepGoing{KeepGoing: longer}
				return err
			}),
			simple("retry", "Run a failed or stopped task again. One we lost track of may do its work twice", func(r *tasksv1.UpdateTaskRequest) { r.Action = &tasksv1.UpdateTaskRequest_Retry{Retry: true} }),
			{Name: "rental-change", Description: "Show the rental change that a wish would need", RunCtx: h.rentalChange, Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{taskID}, Flags: []cliapp.Flag{
				{Name: "longer", Description: "Run this much longer, such as 1h"}, start,
				{Name: "restore", Description: "Bring back the skipped round at this time"},
				{Name: "now", Description: "Start now", Bool: true},
				{Name: "go-on", Description: "Go on renting for it next month", Bool: true}}}},
			{Name: "trial", Description: "Run a task for up to five minutes to measure what it uses", RunCtx: h.trial, Args: cliapp.ArgSchema{Positionals: typed, Flags: append([]cliapp.Flag{
				{Name: "computer", Description: "Where to try it. 'this' is this computer", Default: "this"}, key}, what...)}},
			{Name: "trial-result", Description: "Show what a trial measured", RunCtx: h.trialResult, Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Description: "Trial id", Required: true}}}},
		},
	}
}

type handlers struct {
	client tasksconnect.TaskServiceClient
}

// keyOf names one request, so that sending it again is safe.
func keyOf(ctx cliapp.RunContext) string {
	if given := ctx.Flag("key"); given != "" {
		return given
	}
	return "cli-" + rand.Text()
}

// again says how to repeat a request whose answer may have been lost.
func again(action, key string, err error) error {
	wrapped := cliapp.WrapAPIError(action, err, nil)
	if code := connect.CodeOf(err); code == connect.CodeUnavailable || code == connect.CodeDeadlineExceeded || code == connect.CodeUnknown {
		return fmt.Errorf("%w\nIt may have been done. To ask again safely, repeat the command with --key %s", wrapped, key)
	}
	return wrapped
}

func (h *handlers) list(ctx cliapp.RunContext) error {
	req := &tasksv1.ListTasksRequest{ComputerId: ctx.Flag("computer")}
	for name, field := range map[string]**timestamppb.Timestamp{"from": &req.From, "to": &req.To} {
		if raw := ctx.Flag(name); raw != "" {
			at, err := timeOf(raw)
			if err != nil {
				return err
			}
			*field = timestamppb.New(at)
		}
	}
	resp, err := h.client.ListTasks(context.Background(), connect.NewRequest(req))
	if err != nil {
		return cliapp.WrapAPIError("list tasks", err, nil)
	}
	return renderTasks(ctx, resp.Msg)
}

func (h *handlers) get(ctx cliapp.RunContext) error {
	resp, err := h.client.GetTask(context.Background(), connect.NewRequest(&tasksv1.GetTaskRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return cliapp.WrapAPIError("get task", err, nil)
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{Summary: []string{taskLine(resp.Msg.Task)}, ResultsHeading: "Details", Results: details(resp.Msg.Task)})
}

func (h *handlers) kinds(ctx cliapp.RunContext) error {
	resp, err := h.client.ListKinds(context.Background(), connect.NewRequest(&tasksv1.ListKindsRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("list kinds", err, nil)
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{Summary: []string{fmt.Sprintf("%d kinds.", len(resp.Msg.Kinds))}, ResultsHeading: "Kinds", Results: kindLines(resp.Msg.Kinds)})
}

func (h *handlers) estimate(ctx cliapp.RunContext) error {
	spec, err := specOf(ctx)
	if err != nil {
		return err
	}
	resp, err := h.client.Estimate(context.Background(), connect.NewRequest(&tasksv1.EstimateRequest{KindId: spec.KindId, Inputs: spec.Inputs, Command: spec.Command}))
	if err != nil {
		return cliapp.WrapAPIError("estimate", err, nil)
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{Summary: []string{needLine(resp.Msg.Need)}})
}

func (h *handlers) places(ctx cliapp.RunContext) error {
	req := &tasksv1.FindPlacesRequest{TaskId: ctx.Flag("task"), IncludeOffers: ctx.BoolFlag("offers")}
	var err error
	if req.TaskId != "" && ctx.Flag("kind") == "" && len(ctx.Positionals("command")) == 0 {
		found, err := h.client.GetTask(context.Background(), connect.NewRequest(&tasksv1.GetTaskRequest{Id: req.TaskId}))
		if err != nil {
			return cliapp.WrapAPIError("get task", err, nil)
		}
		req.Spec = found.Msg.Task.GetSpec()
	} else if req.Spec, err = specOf(ctx); err != nil {
		return err
	}
	resp, err := h.client.FindPlaces(context.Background(), connect.NewRequest(req))
	if err != nil {
		return cliapp.WrapAPIError("find places", err, nil)
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{Summary: []string{placesSummary(resp.Msg.Placements)}, ResultsHeading: "Places", Results: placeLines(resp.Msg.Placements)})
}

func (h *handlers) plan(ctx cliapp.RunContext) error {
	spec, err := specOf(ctx)
	if err != nil {
		return err
	}
	req := &tasksv1.PlanTaskRequest{IdempotencyKey: keyOf(ctx), Spec: spec, ComputerId: ctx.Flag("computer"), RentalDigest: ctx.Flag("rental-digest")}
	resp, err := h.client.PlanTask(context.Background(), connect.NewRequest(req))
	if err != nil {
		return again("plan task", req.IdempotencyKey, err)
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{Result: []string{taskLine(resp.Msg.Task)}, NextCommand: []string{"system-monitor tasks get " + resp.Msg.Task.GetId()}})
}

func (h *handlers) update(ctx cliapp.RunContext, action func(cliapp.RunContext, *tasksv1.UpdateTaskRequest) error) error {
	req := &tasksv1.UpdateTaskRequest{Id: ctx.Positional("id"), IdempotencyKey: keyOf(ctx)}
	if ctx.FlagDeclared("rental-digest") {
		req.RentalDigest = ctx.Flag("rental-digest")
	}
	if err := action(ctx, req); err != nil {
		return err
	}
	resp, err := h.client.UpdateTask(context.Background(), connect.NewRequest(req))
	if err != nil {
		return again("change task", req.IdempotencyKey, err)
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{Result: []string{taskLine(resp.Msg.Task)}})
}

func (h *handlers) rentalChange(ctx cliapp.RunContext) error {
	req := &tasksv1.FindRentalChangeRequest{TaskId: ctx.Positional("id")}
	longer, when, round := ctx.Flag("longer"), ctx.Flag("when"), ctx.Flag("restore")
	given := 0
	for _, wish := range []bool{longer != "", when != "", round != "", ctx.BoolFlag("now"), ctx.BoolFlag("go-on")} {
		if wish {
			given++
		}
	}
	switch {
	case given != 1:
		return fmt.Errorf("give one of --longer, --when, --restore, --now and --go-on")
	case ctx.BoolFlag("now"):
		req.Wish = &tasksv1.FindRentalChangeRequest_StartNow{StartNow: true}
	case ctx.BoolFlag("go-on"):
		req.Wish = &tasksv1.FindRentalChangeRequest_GoOn{GoOn: true}
	case round != "":
		value, err := timeOf(round)
		if err != nil {
			return err
		}
		req.Wish = &tasksv1.FindRentalChangeRequest_RestoreRound{RestoreRound: timestamppb.New(value)}
	case longer != "":
		value, err := durationOf(longer)
		if err != nil {
			return err
		}
		req.Wish = &tasksv1.FindRentalChangeRequest_KeepGoing{KeepGoing: value}
	default:
		value, err := whenOf(when)
		if err != nil {
			return err
		}
		req.Wish = &tasksv1.FindRentalChangeRequest_Reschedule{Reschedule: value}
	}
	resp, err := h.client.FindRentalChange(context.Background(), connect.NewRequest(req))
	if err != nil {
		return cliapp.WrapAPIError("find rental change", err, nil)
	}
	line := "Its computer already has the time."
	if resp.Msg.RentalChange != nil {
		line = "Its rental must change first. Review the change in Compute Manager, then pass its digest."
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{Summary: []string{line}})
}

func (h *handlers) trial(ctx cliapp.RunContext) error {
	spec, err := specOf(ctx)
	if err != nil {
		return err
	}
	req := &tasksv1.StartTrialRequest{IdempotencyKey: keyOf(ctx), Spec: spec, ComputerId: ctx.Flag("computer")}
	resp, err := h.client.StartTrial(context.Background(), connect.NewRequest(req))
	if err != nil {
		return again("start trial", req.IdempotencyKey, err)
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{Result: []string{trialLine(resp.Msg.Trial)}, NextCommand: []string{"system-monitor tasks trial-result " + resp.Msg.Trial.GetId()}})
}

func (h *handlers) trialResult(ctx cliapp.RunContext) error {
	resp, err := h.client.GetTrial(context.Background(), connect.NewRequest(&tasksv1.GetTrialRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return cliapp.WrapAPIError("get trial", err, nil)
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{Summary: []string{trialLine(resp.Msg.Trial)}})
}

func move(ctx cliapp.RunContext, req *tasksv1.UpdateTaskRequest) error {
	to := &tasksv1.MoveTo{ComputerId: ctx.Positional("computer")}
	var err error
	if raw := ctx.Flag("when"); raw != "" {
		if to.When, err = whenOf(raw); err != nil {
			return err
		}
	}
	to.Need, err = needOf(ctx)
	req.Action = &tasksv1.UpdateTaskRequest_Move{Move: to}
	return err
}
