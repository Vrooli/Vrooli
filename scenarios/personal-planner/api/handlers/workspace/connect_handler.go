package workspace

import (
	"context"
	"errors"
	"log"

	"connectrpc.com/connect"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	"google.golang.org/protobuf/types/known/timestamppb"

	"personal-planner/internal/httpx"
	d "personal-planner/internal/workspace"
)

type Deps struct {
	Service d.Service
	Logger  *log.Logger
}

type connectHandler struct{ deps Deps }

func NewConnectHandler(x Deps) *connectHandler {
	if x.Logger == nil {
		x.Logger = log.Default()
	}
	return &connectHandler{deps: x}
}

func (h *connectHandler) GetProfile(ctx context.Context, _ *connect.Request[v.GetProfileRequest]) (*connect.Response[v.GetProfileResponse], error) {
	p, err := h.deps.Service.Get(ctx)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	profile, err := profileToProto(p)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v.GetProfileResponse{Profile: profile}), nil
}

func (h *connectHandler) UpdateProfile(ctx context.Context, req *connect.Request[v.UpdateProfileRequest]) (*connect.Response[v.UpdateProfileResponse], error) {
	p, err := h.deps.Service.Update(ctx, d.UpdateInput{
		Timezone: req.Msg.Timezone, WeekStart: req.Msg.WeekStart,
		ReserveMinutes:         int(req.Msg.ReserveMinutes),
		DefaultFlexibleMinutes: int(req.Msg.DefaultFlexibleMinutes),
		FocusSessionMinutes:    int(req.Msg.FocusSessionMinutes), ExpectedRevision: req.Msg.ExpectedRevision,
	})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	profile, err := profileToProto(p)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v.UpdateProfileResponse{Profile: profile}), nil
}

func (h *connectHandler) ListAvailability(ctx context.Context, _ *connect.Request[v.ListAvailabilityRequest]) (*connect.Response[v.ListAvailabilityResponse], error) {
	a, err := h.deps.Service.ListAvailability(ctx)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	windows, exceptions, err := availabilityToProto(a)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v.ListAvailabilityResponse{Windows: windows, Exceptions: exceptions, Revision: a.Revision, DefaultHours: a.DefaultHours}), nil
}

func (h *connectHandler) ReplaceAvailability(ctx context.Context, req *connect.Request[v.ReplaceAvailabilityRequest]) (*connect.Response[v.ReplaceAvailabilityResponse], error) {
	in := d.AvailabilityInput{ExpectedRevision: req.Msg.ExpectedRevision}
	for _, w := range req.Msg.Windows {
		in.Windows = append(in.Windows, d.AvailabilityWindow{ID: w.Id, Weekday: int(w.Weekday), StartMinute: int(w.StartMinute), EndMinute: int(w.EndMinute), Timezone: w.Timezone, EffectiveStartDate: w.EffectiveStartDate, EffectiveEndDate: w.EffectiveEndDate, Priority: int(w.Priority), Revision: w.Revision})
	}
	for _, e := range req.Msg.Exceptions {
		in.Exceptions = append(in.Exceptions, d.AvailabilityException{ID: e.Id, Date: e.Date, StartMinute: int(e.StartMinute), EndMinute: int(e.EndMinute), Kind: e.Kind, Reason: e.Reason, Revision: e.Revision})
	}
	a, err := h.deps.Service.ReplaceAvailability(ctx, in)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	windows, exceptions, err := availabilityToProto(a)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v.ReplaceAvailabilityResponse{Windows: windows, Exceptions: exceptions, Revision: a.Revision, DefaultHours: a.DefaultHours}), nil
}

func availabilityToProto(a d.Availability) ([]*v.AvailabilityWindow, []*v.AvailabilityException, error) {
	windows := make([]*v.AvailabilityWindow, 0, len(a.Windows))
	for _, w := range a.Windows {
		weekday, dayErr := httpx.Int32(w.Weekday, "availability weekday")
		start, startErr := httpx.Int32(w.StartMinute, "availability start minute")
		end, endErr := httpx.Int32(w.EndMinute, "availability end minute")
		priority, priorityErr := httpx.Int32(w.Priority, "availability priority")
		if err := errors.Join(dayErr, startErr, endErr, priorityErr); err != nil {
			return nil, nil, err
		}
		windows = append(windows, &v.AvailabilityWindow{Id: w.ID, Weekday: weekday, StartMinute: start, EndMinute: end, Timezone: w.Timezone, EffectiveStartDate: w.EffectiveStartDate, EffectiveEndDate: w.EffectiveEndDate, Priority: priority, Revision: w.Revision})
	}
	exceptions := make([]*v.AvailabilityException, 0, len(a.Exceptions))
	for _, e := range a.Exceptions {
		start, startErr := httpx.Int32(e.StartMinute, "availability exception start minute")
		end, endErr := httpx.Int32(e.EndMinute, "availability exception end minute")
		if err := errors.Join(startErr, endErr); err != nil {
			return nil, nil, err
		}
		exceptions = append(exceptions, &v.AvailabilityException{Id: e.ID, Date: e.Date, StartMinute: start, EndMinute: end, Kind: e.Kind, Reason: e.Reason, Revision: e.Revision})
	}
	return windows, exceptions, nil
}

func profileToProto(p d.Profile) (*v.PlanningProfile, error) {
	capacity, capacityErr := httpx.Int32(p.DailyCapacityMinutes, "daily capacity")
	reserve, reserveErr := httpx.Int32(p.ReserveMinutes, "reserve minutes")
	focus, focusErr := httpx.Int32(p.FocusSessionMinutes, "default focus minutes")
	if err := errors.Join(capacityErr, reserveErr, focusErr); err != nil {
		return nil, err
	}
	return &v.PlanningProfile{Id: p.ID, Timezone: p.Timezone, WeekStart: p.WeekStart, DailyCapacityMinutes: capacity, ReserveMinutes: reserve, FocusSessionMinutes: focus, Revision: p.Revision, UpdatedAt: timestamppb.New(p.UpdatedAt),
		DefaultFlexibleMinutes: int32(p.DefaultFlexibleMinutes)}, nil
}
