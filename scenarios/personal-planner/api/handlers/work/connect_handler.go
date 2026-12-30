package work

import (
	"context"
	"log"
	"time"

	"connectrpc.com/connect"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/shared"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"

	"personal-planner/internal/work"
	"personal-planner/internal/workdeps"
)

type (
	Deps struct {
		Store           *work.Store
		Dependencies    work.DependencyCommands
		SessionPolicies work.SessionPolicyCommands
		Logger          *log.Logger
	}
	connectHandler struct{ deps Deps }
)

func NewConnectHandler(deps Deps) *connectHandler {
	if deps.Logger == nil {
		deps.Logger = log.Default()
	}
	return &connectHandler{deps: deps}
}

// fail maps a domain error and logs only failures the owner cannot act on.
func (h *connectHandler) fail(method string, err error) error {
	mapped := work.ToConnectError(err)
	if connect.CodeOf(mapped) == connect.CodeInternal {
		h.deps.Logger.Printf("work.%s: %v", method, err)
	}
	return mapped
}

func (h *connectHandler) ListWorkItems(ctx context.Context, req *connect.Request[workv1.ListWorkItemsRequest]) (*connect.Response[workv1.ListWorkItemsResponse], error) {
	scope := work.ListScope(req.Msg.Scope)
	items, err := h.deps.Store.List(ctx, int(req.Msg.Limit), scope)
	if err != nil {
		return nil, h.fail("ListWorkItems", err)
	}
	var readiness map[string]workdeps.Readiness
	if scope == work.ScopeActive {
		ids := make([]string, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		readiness, err = h.deps.Dependencies.Readiness(ctx, ids)
		if err != nil {
			return nil, h.fail("ListWorkItems", err)
		}
	}
	out := &workv1.ListWorkItemsResponse{WorkItems: make([]*workv1.WorkItem, 0, len(items))}
	for _, item := range items {
		entry, err := domainToProto(item)
		if err != nil {
			return nil, err
		}
		if restriction, ok := readiness[item.ID]; ok {
			entry.Readiness = &sharedv1.WorkReadiness{Blocked: restriction.Blocked}
			if !restriction.ReadyAfter.IsZero() {
				entry.Readiness.ReadyAfter = restriction.ReadyAfter.Format(time.RFC3339Nano)
			}
		}
		out.WorkItems = append(out.WorkItems, entry)
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) CreateWorkItem(ctx context.Context, req *connect.Request[workv1.CreateWorkItemRequest]) (*connect.Response[workv1.CreateWorkItemResponse], error) {
	item, err := h.deps.Store.Create(ctx, work.CreateInput{
		Title: req.Msg.Title, Description: req.Msg.Description, RemainingMinutes: int(req.Msg.RemainingMinutes),
		SourceLabel: req.Msg.SourceLabel, IdempotencyKey: req.Msg.IdempotencyKey,
	})
	if err != nil {
		return nil, h.fail("CreateWorkItem", err)
	}
	out, err := domainToProto(item)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&workv1.CreateWorkItemResponse{WorkItem: out}), nil
}

func (h *connectHandler) GetWorkItem(ctx context.Context, req *connect.Request[workv1.GetWorkItemRequest]) (*connect.Response[workv1.GetWorkItemResponse], error) {
	item, err := h.deps.Store.Get(ctx, req.Msg.Id)
	if err != nil {
		return nil, h.fail("GetWorkItem", err)
	}
	steps, err := h.deps.Store.Steps(ctx, item.ID)
	if err != nil {
		return nil, h.fail("GetWorkItem", err)
	}
	out, err := domainToProto(item)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&workv1.GetWorkItemResponse{WorkItem: out, Steps: stepsToProto(steps)}), nil
}

func (h *connectHandler) CaptureWork(ctx context.Context, req *connect.Request[workv1.CaptureWorkRequest]) (*connect.Response[workv1.CaptureWorkResponse], error) {
	in := req.Msg
	capture := work.CaptureInput{
		Title: in.Title, Description: in.Description, RemainingMinutes: int(in.RemainingMinutes), Kind: KindFromProto(in.Kind),
		DueDate: in.DueDate, GoalID: in.GoalId, IdempotencyKey: in.IdempotencyKey,
	}
	if p := in.Placement; p != nil {
		capture.Placement = &work.Placement{LocalDate: p.LocalDate}
		if p.StartMinutes != nil {
			start := int(*p.StartMinutes)
			capture.Placement.StartMinutes = &start
		}
	}
	result, err := h.deps.Store.Capture(ctx, capture)
	if err != nil {
		return nil, h.fail("CaptureWork", err)
	}
	item, err := domainToProto(result.Item)
	if err != nil {
		return nil, err
	}
	out := &workv1.CaptureWorkResponse{WorkItem: item, UndoToken: result.UndoToken}
	if result.Reservation != nil {
		if out.Reservation, err = ReservationToProto(*result.Reservation); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) UpdateWorkItem(ctx context.Context, req *connect.Request[workv1.UpdateWorkItemRequest]) (*connect.Response[workv1.WorkCommandResponse], error) {
	in := req.Msg
	update := work.UpdateInput{ID: in.Id, ExpectedRevision: in.ExpectedRevision, Title: in.Title, Description: in.Description,
		DueDate: in.DueDate, GoalID: in.GoalId}
	if in.Kind != nil {
		kind := KindFromProto(*in.Kind)
		update.Kind = &kind
	}
	item, err := h.deps.Store.Update(ctx, update)
	return h.respond("UpdateWorkItem", work.CommandResult{Item: item}, err)
}

func (h *connectHandler) SetWorkEstimate(ctx context.Context, req *connect.Request[workv1.SetWorkEstimateRequest]) (*connect.Response[workv1.WorkCommandResponse], error) {
	item, err := h.deps.Store.SetEstimate(ctx, req.Msg.Id, int(req.Msg.RemainingMinutes), req.Msg.Reason, req.Msg.ExpectedRevision)
	return h.respond("SetWorkEstimate", work.CommandResult{Item: item}, err)
}

func (h *connectHandler) CompleteWork(ctx context.Context, req *connect.Request[workv1.CompleteWorkRequest]) (*connect.Response[workv1.WorkCommandResponse], error) {
	item, token, err := h.deps.Store.Complete(ctx, req.Msg.Id, req.Msg.ExpectedRevision)
	return h.respond("CompleteWork", work.CommandResult{Item: item, UndoToken: token}, err)
}

func (h *connectHandler) ReopenWork(ctx context.Context, req *connect.Request[workv1.ReopenWorkRequest]) (*connect.Response[workv1.WorkCommandResponse], error) {
	item, err := h.deps.Store.Reopen(ctx, req.Msg.Id, req.Msg.ExpectedRevision)
	return h.respond("ReopenWork", work.CommandResult{Item: item}, err)
}

func (h *connectHandler) SnoozeWork(ctx context.Context, req *connect.Request[workv1.SnoozeWorkRequest]) (*connect.Response[workv1.WorkCommandResponse], error) {
	result, err := h.deps.Store.Snooze(ctx, work.SnoozeInput{ID: req.Msg.Id, ExpectedRevision: req.Msg.ExpectedRevision,
		Until: req.Msg.GetUntilDate(), Someday: req.Msg.GetSomeday(), Reason: req.Msg.Reason})
	return h.respond("SnoozeWork", result, err)
}

func (h *connectHandler) DropWork(ctx context.Context, req *connect.Request[workv1.DropWorkRequest]) (*connect.Response[workv1.WorkCommandResponse], error) {
	result, err := h.deps.Store.Drop(ctx, req.Msg.Id, req.Msg.ExpectedRevision)
	return h.respond("DropWork", result, err)
}

func (h *connectHandler) UndoWorkCommand(ctx context.Context, req *connect.Request[workv1.UndoWorkCommandRequest]) (*connect.Response[workv1.WorkCommandResponse], error) {
	item, err := h.deps.Store.Undo(ctx, req.Msg.UndoToken)
	return h.respond("UndoWorkCommand", work.CommandResult{Item: item}, err)
}

func (h *connectHandler) ReplaceWorkSteps(ctx context.Context, req *connect.Request[workv1.ReplaceWorkStepsRequest]) (*connect.Response[workv1.WorkStepsResponse], error) {
	steps := make([]work.Step, 0, len(req.Msg.Steps))
	for _, step := range req.Msg.Steps {
		steps = append(steps, work.Step{ID: step.Id, Title: step.Title, Done: step.Done})
	}
	item, saved, err := h.deps.Store.ReplaceSteps(ctx, req.Msg.WorkItemId, req.Msg.ExpectedRevision, steps)
	return h.stepsResponse("ReplaceWorkSteps", item, saved, err)
}

func (h *connectHandler) SetWorkStepDone(ctx context.Context, req *connect.Request[workv1.SetWorkStepDoneRequest]) (*connect.Response[workv1.WorkStepsResponse], error) {
	item, saved, err := h.deps.Store.SetStepDone(ctx, req.Msg.WorkItemId, req.Msg.StepId, req.Msg.Done)
	return h.stepsResponse("SetWorkStepDone", item, saved, err)
}

func (h *connectHandler) ListWorkHistory(ctx context.Context, req *connect.Request[workv1.ListWorkHistoryRequest]) (*connect.Response[workv1.ListWorkHistoryResponse], error) {
	entries, err := h.deps.Store.History(ctx, req.Msg.WorkItemId)
	if err != nil {
		return nil, h.fail("ListWorkHistory", err)
	}
	out, err := historyToProto(entries)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) respond(method string, result work.CommandResult, err error) (*connect.Response[workv1.WorkCommandResponse], error) {
	if err != nil {
		return nil, h.fail(method, err)
	}
	out, err := commandResponse(result)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) stepsResponse(method string, item work.WorkItem, steps []work.Step, err error) (*connect.Response[workv1.WorkStepsResponse], error) {
	if err != nil {
		return nil, h.fail(method, err)
	}
	out, err := domainToProto(item)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&workv1.WorkStepsResponse{WorkItem: out, Steps: stepsToProto(steps)}), nil
}
