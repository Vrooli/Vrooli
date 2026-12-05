package work

import (
	"context"
	"log"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/schedule"

	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"

	"personal-planner/internal/work"
	"personal-planner/internal/workdeps"
)

type (
	Deps struct {
		Service         work.Service
		Dependencies    work.DependencyCommands
		SessionPolicies work.SessionPolicyCommands
		Clock           schedule.Clock
		Logger          *log.Logger
	}
	connectHandler struct{ deps Deps }
)

func NewConnectHandler(deps Deps) *connectHandler {
	if deps.Logger == nil {
		deps.Logger = log.Default()
	}
	if deps.Clock == nil {
		deps.Clock = schedule.System()
	}
	return &connectHandler{deps: deps}
}

func (h *connectHandler) ListWorkItems(ctx context.Context, req *connect.Request[workv1.ListWorkItemsRequest]) (*connect.Response[workv1.ListWorkItemsResponse], error) {
	scope := work.ListScope(req.Msg.Scope)
	items, err := h.deps.Service.List(ctx, int(req.Msg.Limit), scope)
	if err != nil {
		h.deps.Logger.Printf("work.ListWorkItems: %v", err)
		return nil, work.ToConnectError(err)
	}
	var readiness map[string]workdeps.Readiness
	if scope == work.ScopeActive {
		ids := make([]string, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		readiness, err = h.deps.Dependencies.Readiness(ctx, ids)
		if err != nil {
			return nil, work.ToConnectError(err)
		}
	}
	out := &workv1.ListWorkItemsResponse{WorkItems: make([]*workv1.WorkItem, 0, len(items))}
	for _, item := range items {
		entry, err := domainToProto(item)
		if err != nil {
			return nil, err
		}
		if restriction, ok := readiness[item.ID]; ok {
			entry.Readiness = &workv1.WorkReadiness{Blocked: restriction.Blocked}
			if !restriction.ReadyAfter.IsZero() {
				entry.Readiness.ReadyAfter = restriction.ReadyAfter.Format(time.RFC3339Nano)
			}
		}
		out.WorkItems = append(out.WorkItems, entry)
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) CreateWorkItem(ctx context.Context, req *connect.Request[workv1.CreateWorkItemRequest]) (*connect.Response[workv1.CreateWorkItemResponse], error) {
	item, err := h.deps.Service.Create(ctx, work.CreateInput{
		Title: req.Msg.Title, Description: req.Msg.Description, RemainingMinutes: int(req.Msg.RemainingMinutes),
		SourceLabel: req.Msg.SourceLabel, IdempotencyKey: req.Msg.IdempotencyKey,
	})
	if err != nil {
		return nil, work.ToConnectError(err)
	}
	out, err := domainToProto(item)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&workv1.CreateWorkItemResponse{WorkItem: out}), nil
}

func (h *connectHandler) GetWorkItem(ctx context.Context, req *connect.Request[workv1.GetWorkItemRequest]) (*connect.Response[workv1.GetWorkItemResponse], error) {
	item, err := h.deps.Service.Get(ctx, req.Msg.Id)
	if err != nil {
		return nil, work.ToConnectError(err)
	}
	out, err := domainToProto(item)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&workv1.GetWorkItemResponse{WorkItem: out}), nil
}

func (h *connectHandler) GetTodayPlan(ctx context.Context, _ *connect.Request[workv1.GetTodayPlanRequest]) (*connect.Response[workv1.GetTodayPlanResponse], error) {
	plan, err := h.deps.Service.TodayPlan(ctx)
	if err != nil {
		h.deps.Logger.Printf("work.GetTodayPlan: %v", err)
		return nil, work.ToConnectError(err)
	}
	plan, err = h.deps.Dependencies.FilterToday(ctx, plan, h.deps.Clock.Now())
	if err != nil {
		return nil, work.ToConnectError(err)
	}

	out, err := todayPlanToProto(plan)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(out), nil
}
