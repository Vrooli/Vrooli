package review

import (
	"context"
	"log"

	"connectrpc.com/connect"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"
	"personal-planner/internal/estimates"
	r "personal-planner/internal/review"
)

type (
	Deps struct {
		Service    r.Service
		Learning   r.Learning
		Estimates  r.Estimates
		Priorities r.Priorities
		Reminders  Reminders
		Logger     *log.Logger
	}
	connectHandler struct{ deps Deps }
)

func NewConnectHandler(d Deps) *connectHandler {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	return &connectHandler{deps: d}
}

func (h *connectHandler) GetDailySummary(c context.Context, req *connect.Request[v.GetDailySummaryRequest]) (*connect.Response[v.GetDailySummaryResponse], error) {
	x, e := h.deps.Service.Daily(c, req.Msg.LocalDate)
	if e != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, e)
	}
	return connect.NewResponse(&v.GetDailySummaryResponse{Summary: toProto(x)}), nil
}

func (h *connectHandler) GetWeeklySummary(c context.Context, req *connect.Request[v.GetWeeklySummaryRequest]) (*connect.Response[v.GetWeeklySummaryResponse], error) {
	x, e := h.deps.Service.Weekly(c, req.Msg.WeekStartLocalDate)
	if e != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, e)
	}
	return connect.NewResponse(&v.GetWeeklySummaryResponse{Summary: weeklyToProto(x)}), nil
}

func (h *connectHandler) GetReflection(c context.Context, req *connect.Request[v.GetReflectionRequest]) (*connect.Response[v.GetReflectionResponse], error) {
	x, e := h.deps.Service.Reflection(c, req.Msg.LocalDate)
	if e != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, e)
	}
	return connect.NewResponse(&v.GetReflectionResponse{Reflection: reflectionToProto(x)}), nil
}

func (h *connectHandler) SaveReflection(c context.Context, req *connect.Request[v.SaveReflectionRequest]) (*connect.Response[v.SaveReflectionResponse], error) {
	x, e := h.deps.Service.SaveReflection(c, req.Msg.LocalDate, req.Msg.Text)
	if e != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, e)
	}
	return connect.NewResponse(&v.SaveReflectionResponse{Reflection: reflectionToProto(x)}), nil
}

func (h *connectHandler) CloseDay(c context.Context, req *connect.Request[v.CloseDayRequest]) (*connect.Response[v.CloseDayResponse], error) {
	summary, reflection, e := h.deps.Service.CloseDay(c, req.Msg.LocalDate, req.Msg.ReflectionText)
	if e != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, e)
	}
	return connect.NewResponse(&v.CloseDayResponse{Summary: toProto(summary), Reflection: reflectionToProto(reflection)}), nil
}

func (h *connectHandler) ListEstimateRatios(c context.Context, req *connect.Request[v.ListEstimateRatiosRequest]) (*connect.Response[v.ListEstimateRatiosResponse], error) {
	report, offer, e := h.deps.Estimates.Ratios(c, int(req.Msg.Weeks))
	if e != nil {
		return nil, h.reviewError(e)
	}
	return connect.NewResponse(ratiosToProto(report, offer)), nil
}

func (h *connectHandler) GetEstimatePadding(c context.Context, _ *connect.Request[v.GetEstimatePaddingRequest]) (*connect.Response[v.GetEstimatePaddingResponse], error) {
	padding, e := h.deps.Estimates.Padding(c)
	if e != nil {
		return nil, h.reviewError(e)
	}
	return connect.NewResponse(&v.GetEstimatePaddingResponse{Padding: paddingToProto(padding)}), nil
}

func (h *connectHandler) SetEstimatePadding(c context.Context, req *connect.Request[v.SetEstimatePaddingRequest]) (*connect.Response[v.SetEstimatePaddingResponse], error) {
	choices := make([]estimates.PaddingChoice, 0, len(req.Msg.Choices))
	for _, choice := range req.Msg.Choices {
		choices = append(choices, estimates.PaddingChoice{Kind: choice.Kind, Enabled: choice.Enabled, DismissOffer: choice.DismissOffer})
	}
	padding, e := h.deps.Estimates.SetPadding(c, choices, req.Msg.ExpectedRevision)
	if e != nil {
		return nil, h.reviewError(e)
	}
	return connect.NewResponse(&v.SetEstimatePaddingResponse{Padding: paddingToProto(padding)}), nil
}

func (h *connectHandler) GetWeeklyPriorities(c context.Context, req *connect.Request[v.GetWeeklyPrioritiesRequest]) (*connect.Response[v.GetWeeklyPrioritiesResponse], error) {
	priorities, e := h.deps.Priorities.Get(c, req.Msg.LocalDate)
	if e != nil {
		return nil, h.reviewError(e)
	}
	return connect.NewResponse(&v.GetWeeklyPrioritiesResponse{Priorities: prioritiesToProto(priorities)}), nil
}

func (h *connectHandler) SetWeeklyPriorities(c context.Context, req *connect.Request[v.SetWeeklyPrioritiesRequest]) (*connect.Response[v.SetWeeklyPrioritiesResponse], error) {
	items := make([]r.WeeklyPriority, 0, len(req.Msg.Items))
	for _, item := range req.Msg.Items {
		items = append(items, r.WeeklyPriority{Kind: item.Kind, ID: item.Id})
	}
	priorities, e := h.deps.Priorities.Set(c, req.Msg.LocalDate, items, req.Msg.ExpectedRevision)
	if e != nil {
		return nil, h.reviewError(e)
	}
	return connect.NewResponse(&v.SetWeeklyPrioritiesResponse{Priorities: prioritiesToProto(priorities)}), nil
}
