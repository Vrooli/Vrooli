package goals

import (
	"context"
	"log"

	"connectrpc.com/connect"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals"
	g "personal-planner/internal/goals"
)

type (
	Deps struct {
		Service  g.Service
		Outlooks g.Outlooks
		Logger   *log.Logger
	}
	connectHandler struct{ deps Deps }
)

func NewConnectHandler(d Deps) *connectHandler {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	return &connectHandler{deps: d}
}

func (h *connectHandler) ListGoals(c context.Context, _ *connect.Request[v.ListGoalsRequest]) (*connect.Response[v.ListGoalsResponse], error) {
	xs, e := h.deps.Service.List(c)
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	out := &v.ListGoalsResponse{Goals: make([]*v.Goal, 0, len(xs))}
	for _, x := range xs {
		out.Goals = append(out.Goals, toProto(x))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) CreateGoal(c context.Context, r *connect.Request[v.CreateGoalRequest]) (*connect.Response[v.CreateGoalResponse], error) {
	var measure *g.Measure
	if r.Msg.Measure != nil {
		measure = &g.Measure{Unit: r.Msg.Measure.Unit, TargetAmountMinor: r.Msg.Measure.TargetAmountMinor, CurrencyCode: r.Msg.Measure.CurrencyCode, Basis: r.Msg.Measure.Basis, Recurrence: r.Msg.Measure.Recurrence, Period: r.Msg.Measure.Period}
	}
	x, e := h.deps.Service.Create(c, g.CreateInput{Title: r.Msg.Title, Purpose: r.Msg.Purpose, ProgressMethod: r.Msg.ProgressMethod, TargetBasisPoints: r.Msg.TargetBasisPoints, TargetDate: r.Msg.TargetDate, Measure: measure,
		PaceMinutesPerWeek: r.Msg.PaceMinutesPerWeek, ColorToken: r.Msg.ColorToken})
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	return connect.NewResponse(&v.CreateGoalResponse{Goal: toProto(x)}), nil
}

func (h *connectHandler) UpdateGoalProgress(c context.Context, r *connect.Request[v.UpdateGoalProgressRequest]) (*connect.Response[v.UpdateGoalProgressResponse], error) {
	x, e := h.deps.Service.UpdateProgress(c, r.Msg.Id, r.Msg.ProgressBasisPoints, r.Msg.ExpectedRevision)
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	return connect.NewResponse(&v.UpdateGoalProgressResponse{Goal: toProto(x)}), nil
}

func (h *connectHandler) ListMilestones(c context.Context, r *connect.Request[v.ListMilestonesRequest]) (*connect.Response[v.ListMilestonesResponse], error) {
	xs, e := h.deps.Service.ListMilestones(c, r.Msg.GoalId)
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	out := &v.ListMilestonesResponse{Milestones: make([]*v.Milestone, 0, len(xs))}
	for _, x := range xs {
		out.Milestones = append(out.Milestones, toMilestoneProto(x))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) CreateMilestone(c context.Context, r *connect.Request[v.CreateMilestoneRequest]) (*connect.Response[v.CreateMilestoneResponse], error) {
	x, e := h.deps.Service.CreateMilestone(c, g.CreateMilestoneInput{GoalID: r.Msg.GoalId, Title: r.Msg.Title, Criteria: r.Msg.Criteria, DueDate: r.Msg.DueDate, LinkedWorkItemID: r.Msg.LinkedWorkItemId, PrerequisiteMilestoneIDs: r.Msg.PrerequisiteMilestoneIds})
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	return connect.NewResponse(&v.CreateMilestoneResponse{Milestone: toMilestoneProto(x)}), nil
}

func (h *connectHandler) UpdateMilestoneStatus(c context.Context, r *connect.Request[v.UpdateMilestoneStatusRequest]) (*connect.Response[v.UpdateMilestoneStatusResponse], error) {
	x, e := h.deps.Service.UpdateMilestoneStatus(c, r.Msg.Id, r.Msg.Status, r.Msg.ExpectedRevision)
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	return connect.NewResponse(&v.UpdateMilestoneStatusResponse{Milestone: toMilestoneProto(x)}), nil
}

func (h *connectHandler) UpdateGoal(c context.Context, r *connect.Request[v.UpdateGoalRequest]) (*connect.Response[v.UpdateGoalResponse], error) {
	x, e := h.deps.Service.Update(c, g.UpdateInput{ID: r.Msg.Id, ExpectedRevision: r.Msg.ExpectedRevision, Title: r.Msg.Title, Purpose: r.Msg.Purpose, PaceMinutesPerWeek: r.Msg.PaceMinutesPerWeek, ColorToken: r.Msg.ColorToken})
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	return connect.NewResponse(&v.UpdateGoalResponse{Goal: toProto(x)}), nil
}

func (h *connectHandler) CompleteGoal(c context.Context, r *connect.Request[v.CompleteGoalRequest]) (*connect.Response[v.CompleteGoalResponse], error) {
	x, e := h.deps.Service.Complete(c, r.Msg.Id, r.Msg.Lesson, r.Msg.ExpectedRevision)
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	return connect.NewResponse(&v.CompleteGoalResponse{Goal: toProto(x)}), nil
}

func (h *connectHandler) SetGoalTargetDate(c context.Context, r *connect.Request[v.SetGoalTargetDateRequest]) (*connect.Response[v.SetGoalTargetDateResponse], error) {
	if e := h.deps.Service.SetTargetDate(c, r.Msg.Id, r.Msg.TargetDate, r.Msg.Reason, r.Msg.ExpectedRevision); e != nil {
		return nil, g.ToConnectError(e)
	}
	x, e := h.deps.Service.Get(c, r.Msg.Id)
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	return connect.NewResponse(&v.SetGoalTargetDateResponse{Goal: toProto(x)}), nil
}

func (h *connectHandler) ListGoalTargetDateHistory(c context.Context, r *connect.Request[v.ListGoalTargetDateHistoryRequest]) (*connect.Response[v.ListGoalTargetDateHistoryResponse], error) {
	xs, e := h.deps.Service.ListTargetDateHistory(c, r.Msg.GoalId)
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	out := &v.ListGoalTargetDateHistoryResponse{Changes: make([]*v.GoalTargetDateChange, 0, len(xs))}
	for _, x := range xs {
		out.Changes = append(out.Changes, targetChangeToProto(x))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) ListGoalOutlooks(c context.Context, _ *connect.Request[v.ListGoalOutlooksRequest]) (*connect.Response[v.ListGoalOutlooksResponse], error) {
	xs, e := h.deps.Outlooks.List(c)
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	out := &v.ListGoalOutlooksResponse{Outlooks: make([]*v.GoalOutlook, 0, len(xs))}
	for _, x := range xs {
		out.Outlooks = append(out.Outlooks, outlookToProto(x))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) GetGoalOutlook(c context.Context, r *connect.Request[v.GetGoalOutlookRequest]) (*connect.Response[v.GetGoalOutlookResponse], error) {
	x, e := h.deps.Outlooks.Get(c, r.Msg.GoalId, r.Msg.PaceMinutesPerWeek)
	if e != nil {
		return nil, g.ToConnectError(e)
	}
	return connect.NewResponse(&v.GetGoalOutlookResponse{Outlook: outlookToProto(x)}), nil
}

func toMilestoneProto(m g.Milestone) *v.Milestone {
	return &v.Milestone{Id: m.ID, GoalId: m.GoalID, Title: m.Title, Criteria: m.Criteria, DueDate: m.DueDate, Status: m.Status, Revision: m.Revision, LinkedWorkItemId: m.LinkedWorkItemID, PrerequisiteMilestoneIds: m.PrerequisiteMilestoneIDs}
}
