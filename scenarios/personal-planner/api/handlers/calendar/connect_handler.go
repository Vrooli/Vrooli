package calendar

import (
	"context"
	"log"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/api-core/schedule"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/shared"

	d "personal-planner/internal/calendar"
	"personal-planner/internal/portfoliosync"
)

type Deps struct {
	Service     d.Service
	PreviewJobs *d.SchedulePreviewJobs
	Events      d.EventService
	Logger      *log.Logger
	Clock       schedule.Clock
	// Portfolio refreshes the owner's Portfolio copy before the feed reads
	// it and reports how current its date tags are; nil without Portfolio.
	Portfolio *portfoliosync.Workspace
}
type connectHandler struct{ deps Deps }

func NewConnectHandler(x Deps) *connectHandler {
	if x.Logger == nil {
		x.Logger = log.Default()
	}
	if x.Clock == nil {
		x.Clock = schedule.System()
	}
	return &connectHandler{deps: x}
}

func (h *connectHandler) ListTodayAllocations(ctx context.Context, req *connect.Request[v.ListTodayAllocationsRequest]) (*connect.Response[v.ListTodayAllocationsResponse], error) {
	today, err := h.deps.Service.ListToday(ctx, req.Msg.LocalDate)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	out := &v.ListTodayAllocationsResponse{
		LocalDate: today.LocalDate, Timezone: today.Timezone, ExternalFreshness: today.ExternalFreshness,
		PlannedMinutes:        projection.number(today.PlannedMinutes, "today.planned_minutes"),
		AvailableMinutes:      projection.number(today.AvailableMinutes, "today.available_minutes"),
		BreathingRoomMinutes:  projection.number(today.BreathingRoomMinutes, "today.breathing_room_minutes"),
		ExternalBusyMinutes:   projection.number(today.ExternalBusyMinutes, "today.external_busy_minutes"),
		ExternalEventCount:    projection.number(today.ExternalEventCount, "today.external_event_count"),
		TimedOccupancyMinutes: projection.number(today.TimedOccupancyMinutes, "today.timed_occupancy_minutes"),
		DatedDemandMinutes:    projection.number(today.DatedDemandMinutes, "today.dated_demand_minutes"),
		WholeDay:              projection.capacity(today.WholeDay),
	}
	if today.RemainingToday != nil {
		out.RemainingToday = projection.capacity(*today.RemainingToday)
	}
	for _, a := range today.Allocations {
		out.Allocations = append(out.Allocations, projection.allocation(a))
	}
	if len(today.WorkReadiness) > 0 {
		out.WorkReadiness = make(map[string]*sharedv1.WorkReadiness, len(today.WorkReadiness))
		for id, restriction := range today.WorkReadiness {
			entry := &sharedv1.WorkReadiness{Blocked: restriction.Blocked}
			if !restriction.ReadyAfter.IsZero() {
				entry.ReadyAfter = restriction.ReadyAfter.Format(time.RFC3339Nano)
			}
			out.WorkReadiness[id] = entry
		}
	}
	for _, hold := range today.Holds {
		out.Holds = append(out.Holds, &v.DayHold{
			Id: hold.ID, Title: hold.Title, Kind: hold.Kind, AllDay: hold.AllDay,
			StartMinutes: projection.number(hold.Start, "hold.start_minutes"),
			EndMinutes:   projection.number(hold.End, "hold.end_minutes"),
		})
	}
	return wireResponse(&projection, out)
}

func (projection *wireProjection) capacity(totals d.CapacityTotals) *v.CapacityTotals {
	return &v.CapacityTotals{
		AvailabilityMinutes:      projection.number(totals.AvailabilityMinutes, "capacity.availability_minutes"),
		ProtectedMinutes:         projection.number(totals.ProtectedMinutes, "capacity.protected_minutes"),
		FixedBusyMinutes:         projection.number(totals.FixedBusyMinutes, "capacity.fixed_busy_minutes"),
		PotentialCapacityMinutes: projection.number(totals.PotentialCapacityMinutes, "capacity.potential_capacity_minutes"),
		ReserveMinutes:           projection.number(totals.ReserveMinutes, "capacity.reserve_minutes"),
		AllocatableBudgetMinutes: projection.number(totals.AllocatableBudgetMinutes, "capacity.allocatable_budget_minutes"),
		PlannedOccupancyMinutes:  projection.number(totals.PlannedOccupancyMinutes, "capacity.planned_occupancy_minutes"),
		SafeSpareMinutes:         projection.number(totals.SafeSpareMinutes, "capacity.safe_spare_minutes"),
		UnallocatedRoomMinutes:   projection.number(totals.UnallocatedRoomMinutes, "capacity.unallocated_room_minutes"),
		TimedOccupancyMinutes:    projection.number(totals.TimedOccupancyMinutes, "capacity.timed_occupancy_minutes"),
		DatedDemandMinutes:       projection.number(totals.DatedDemandMinutes, "capacity.dated_demand_minutes"),
		ElapsedOccupancyMinutes:  projection.number(totals.ElapsedOccupancyMinutes, "capacity.elapsed_occupancy_minutes"),
	}
}

func (h *connectHandler) ListAllocations(ctx context.Context, req *connect.Request[v.ListAllocationsRequest]) (*connect.Response[v.ListAllocationsResponse], error) {
	rangeResult, err := h.deps.Service.ListRange(ctx, req.Msg.StartLocalDate, req.Msg.EndLocalDate)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	out := &v.ListAllocationsResponse{}
	for _, a := range rangeResult.Allocations {
		out.Allocations = append(out.Allocations, projection.allocation(a))
	}
	return wireResponse(&projection, out)
}

func (h *connectHandler) CreateAllocation(ctx context.Context, req *connect.Request[v.CreateAllocationRequest]) (*connect.Response[v.CreateAllocationResponse], error) {
	a, err := h.deps.Service.Create(ctx, d.CreateInput{WorkItemID: req.Msg.WorkItemId, LocalDate: req.Msg.LocalDate, StartMinutes: int(req.Msg.StartMinutes), DurationMinutes: int(req.Msg.DurationMinutes), Dated: req.Msg.Dated, IdempotencyKey: req.Msg.IdempotencyKey})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	return wireResponse(&projection, &v.CreateAllocationResponse{Allocation: projection.allocation(a)})
}

func (h *connectHandler) PreviewAllocation(ctx context.Context, req *connect.Request[v.PreviewAllocationRequest]) (*connect.Response[v.PreviewAllocationResponse], error) {
	proposal, err := h.deps.Service.Preview(ctx, d.PreviewInput{WorkItemID: req.Msg.WorkItemId, LocalDate: req.Msg.LocalDate, StartMinutes: int(req.Msg.StartMinutes), DurationMinutes: int(req.Msg.DurationMinutes)})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	out := &v.PlacementProposal{
		Id: proposal.ID, WorkItemId: proposal.WorkItemID, LocalDate: proposal.LocalDate,
		State: proposal.State, Reason: proposal.Reason, BaseRevision: proposal.BaseRevision,
		StartMinutes:    projection.number(proposal.StartMinutes, "proposal.start_minutes"),
		DurationMinutes: projection.number(proposal.DurationMinutes, "proposal.duration_minutes"),
		SetupMinutes:    projection.number(proposal.SetupMinutes, "proposal.setup_minutes"),
	}
	return wireResponse(&projection, &v.PreviewAllocationResponse{Proposal: out})
}

func (h *connectHandler) ApplyAllocationProposal(ctx context.Context, req *connect.Request[v.ApplyAllocationProposalRequest]) (*connect.Response[v.ApplyAllocationProposalResponse], error) {
	a, err := h.deps.Service.ApplyProposal(ctx, d.ApplyProposalInput{ProposalID: req.Msg.ProposalId, ExpectedRevision: req.Msg.ExpectedRevision, IdempotencyKey: req.Msg.IdempotencyKey})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	return wireResponse(&projection, &v.ApplyAllocationProposalResponse{Allocation: projection.allocation(a)})
}

func (h *connectHandler) PreviewSchedule(ctx context.Context, req *connect.Request[v.PreviewScheduleRequest]) (*connect.Response[v.PreviewScheduleResponse], error) {
	proposal, err := h.deps.Service.PreviewSchedule(ctx, d.SchedulePreviewInput{LocalDate: req.Msg.LocalDate, StartMinutes: int(req.Msg.StartMinutes), WorkItemIDs: req.Msg.WorkItemIds, HorizonDays: int(req.Msg.HorizonDays), WorkPolicies: schedulePoliciesFromProto(req.Msg.WorkPolicies)})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	return wireResponse(&projection, &v.PreviewScheduleResponse{Proposal: projection.scheduleProposal(proposal)})
}

func schedulePoliciesFromProto(policies []*v.ScheduleWorkPolicy) []d.ScheduleWorkPolicy {
	out := make([]d.ScheduleWorkPolicy, 0, len(policies))
	for _, p := range policies {
		out = append(out, d.ScheduleWorkPolicy{WorkItemID: p.GetWorkItemId(), MinimumChunkMinutes: int(p.GetMinimumChunkMinutes()), SetupMinutes: int(p.GetSetupMinutes())})
	}
	return out
}

func (projection *wireProjection) scheduleProposal(proposal d.ScheduleProposal) *v.ScheduleProposal {
	out := &v.ScheduleProposal{Id: proposal.ID, LocalDate: proposal.LocalDate, HorizonEnd: proposal.HorizonEnd, BaseRevision: proposal.BaseRevision, State: proposal.State, Reason: proposal.Reason}
	for _, placement := range proposal.Placements {
		out.Placements = append(out.Placements, &v.ProposedPlacement{
			WorkItemId: placement.WorkItemID, Title: placement.Title, LocalDate: placement.LocalDate,
			State: placement.State, Reason: placement.Reason,
			StartMinutes:    projection.number(placement.StartMinutes, "placement.start_minutes"),
			DurationMinutes: projection.number(placement.DurationMinutes, "placement.duration_minutes"),
			SetupMinutes:    projection.number(placement.SetupMinutes, "placement.setup_minutes"),
		})
	}
	return out
}

func (h *connectHandler) ApplyScheduleProposal(ctx context.Context, req *connect.Request[v.ApplyScheduleProposalRequest]) (*connect.Response[v.ApplyScheduleProposalResponse], error) {
	allocations, err := h.deps.Service.ApplyScheduleProposal(ctx, d.ApplyScheduleProposalInput{ProposalID: req.Msg.ProposalId, ExpectedRevision: req.Msg.ExpectedRevision, IdempotencyKey: req.Msg.IdempotencyKey, SelectedWorkItemIDs: req.Msg.SelectedWorkItemIds})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	out := &v.ApplyScheduleProposalResponse{}
	for _, allocation := range allocations {
		out.Allocations = append(out.Allocations, projection.allocation(allocation))
	}
	return wireResponse(&projection, out)
}

func (h *connectHandler) ChangeAllocation(ctx context.Context, req *connect.Request[v.ChangeAllocationRequest]) (*connect.Response[v.ChangeAllocationResponse], error) {
	in := d.ChangeAllocationInput{AllocationID: req.Msg.AllocationId, ExpectedRevision: req.Msg.ExpectedRevision, IdempotencyKey: req.Msg.IdempotencyKey}
	if move := req.Msg.GetMove(); move != nil {
		in.Move = &d.AllocationMove{LocalDate: move.LocalDate, StartMinutes: int(move.StartMinutes)}
	}
	if split := req.Msg.GetSplit(); split != nil {
		in.Split = &d.AllocationSplit{LocalDate: split.LocalDate, StartMinutes: int(split.StartMinutes), DurationMinutes: int(split.DurationMinutes), SetupMinutes: int(split.SetupMinutes)}
	}
	in.Cancel = req.Msg.GetCancel() != nil
	if req.Msg.GetUnpin() != nil {
		in.Unpin = true
	}
	if lock := req.Msg.GetSetLock(); lock != nil {
		in.SetLocked = &lock.Locked
	}
	allocations, err := h.deps.Service.ChangeAllocation(ctx, in)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	out := &v.ChangeAllocationResponse{}
	for _, a := range allocations {
		out.Allocations = append(out.Allocations, projection.allocation(a))
	}
	return wireResponse(&projection, out)
}

func (h *connectHandler) UndoProposal(ctx context.Context, req *connect.Request[v.UndoProposalRequest]) (*connect.Response[v.UndoProposalResponse], error) {
	result, err := h.deps.Service.UndoProposal(ctx, d.UndoProposalInput{ProposalID: req.Msg.ProposalId, IdempotencyKey: req.Msg.IdempotencyKey})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	out := &v.UndoProposalResponse{}
	for _, a := range result.Allocations {
		out.Allocations = append(out.Allocations, projection.allocation(a))
	}
	for _, a := range result.ReversePreview {
		out.ReversePreview = append(out.ReversePreview, projection.allocation(a))
	}
	return wireResponse(&projection, out)
}

func (h *connectHandler) CarryForwardAllocation(ctx context.Context, req *connect.Request[v.CarryForwardAllocationRequest]) (*connect.Response[v.CarryForwardAllocationResponse], error) {
	a, err := h.deps.Service.CarryForward(ctx, d.CarryForwardInput{AllocationID: req.Msg.AllocationId, TargetLocalDate: req.Msg.TargetLocalDate, StartMinutes: optionalMinutes(req.Msg.StartMinutes), ReasonCode: req.Msg.ReasonCode})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	return wireResponse(&projection, &v.CarryForwardAllocationResponse{Allocation: projection.allocation(a)})
}

func (h *connectHandler) ListRoutines(ctx context.Context, _ *connect.Request[v.ListRoutinesRequest]) (*connect.Response[v.ListRoutinesResponse], error) {
	routines, err := h.deps.Service.ListRoutines(ctx)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	out := &v.ListRoutinesResponse{}
	for _, routine := range routines {
		out.Routines = append(out.Routines, projection.routine(routine))
	}
	return wireResponse(&projection, out)
}

func (h *connectHandler) CreateRoutine(ctx context.Context, req *connect.Request[v.CreateRoutineRequest]) (*connect.Response[v.CreateRoutineResponse], error) {
	routine, err := h.deps.Service.CreateRoutine(ctx, d.CreateRoutineInput{Title: req.Msg.Title, Kind: req.Msg.Kind, Timezone: req.Msg.Timezone, StartDate: req.Msg.StartDate, EndDate: req.Msg.EndDate, Weekdays: ints(req.Msg.Weekdays), StartMinute: int(req.Msg.StartMinute), DurationMinutes: int(req.Msg.DurationMinutes), FrequencyPerWeek: int(req.Msg.FrequencyPerWeek)})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	return wireResponse(&projection, &v.CreateRoutineResponse{Routine: projection.routine(routine)})
}

func (h *connectHandler) ListRoutineOccurrences(ctx context.Context, req *connect.Request[v.ListRoutineOccurrencesRequest]) (*connect.Response[v.ListRoutineOccurrencesResponse], error) {
	occurrences, err := h.deps.Service.ListRoutineOccurrences(ctx, req.Msg.StartLocalDate, req.Msg.EndLocalDate)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	out := &v.ListRoutineOccurrencesResponse{}
	for _, occurrence := range occurrences {
		out.Occurrences = append(out.Occurrences, &v.RoutineOccurrence{
			RoutineId: occurrence.RoutineID, Title: occurrence.Title, LocalDate: occurrence.LocalDate,
			Kind: occurrence.Kind, Generated: occurrence.Generated, StartAt: timestamppb.New(occurrence.StartAt),
			TemporalAdjustment: occurrence.TemporalAdjustment,
			StartMinute:        projection.number(occurrence.StartMinute, "occurrence.start_minute"),
			DurationMinutes:    projection.number(occurrence.DurationMinutes, "occurrence.duration_minutes"),
		})
	}
	return wireResponse(&projection, out)
}

func (h *connectHandler) SkipRoutineOccurrence(ctx context.Context, req *connect.Request[v.SkipRoutineOccurrenceRequest]) (*connect.Response[v.SkipRoutineOccurrenceResponse], error) {
	if err := h.deps.Service.SkipRoutineOccurrence(ctx, req.Msg.RoutineId, req.Msg.LocalDate, req.Msg.ExpectedRevision); err != nil {
		return nil, d.ToConnectError(err)
	}
	return connect.NewResponse(&v.SkipRoutineOccurrenceResponse{Skipped: true}), nil
}

func (h *connectHandler) RescheduleRoutineOccurrence(ctx context.Context, req *connect.Request[v.RescheduleRoutineOccurrenceRequest]) (*connect.Response[v.RescheduleRoutineOccurrenceResponse], error) {
	if err := h.deps.Service.RescheduleRoutineOccurrence(ctx, req.Msg.RoutineId, req.Msg.LocalDate, int64(req.Msg.StartMinute), req.Msg.ExpectedRevision); err != nil {
		return nil, d.ToConnectError(err)
	}
	return connect.NewResponse(&v.RescheduleRoutineOccurrenceResponse{Rescheduled: true}), nil
}

func (h *connectHandler) UpdateRoutine(ctx context.Context, req *connect.Request[v.UpdateRoutineRequest]) (*connect.Response[v.UpdateRoutineResponse], error) {
	m := req.Msg
	routine, err := h.deps.Service.UpdateRoutine(ctx, d.UpdateRoutineInput{RoutineID: m.RoutineId, ExpectedRevision: m.ExpectedRevision, CreateRoutineInput: d.CreateRoutineInput{
		Title: m.Title, Kind: m.Kind, Timezone: m.Timezone, StartDate: m.StartDate, EndDate: m.EndDate, Weekdays: ints(m.Weekdays),
		StartMinute: int(m.StartMinute), DurationMinutes: int(m.DurationMinutes), FrequencyPerWeek: int(m.FrequencyPerWeek),
	}})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	return wireResponse(&projection, &v.UpdateRoutineResponse{Routine: projection.routine(routine)})
}

func (h *connectHandler) EndRoutine(ctx context.Context, req *connect.Request[v.EndRoutineRequest]) (*connect.Response[v.EndRoutineResponse], error) {
	routine, err := h.deps.Service.EndRoutine(ctx, req.Msg.RoutineId, req.Msg.ExpectedRevision, req.Msg.LastDate)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	return wireResponse(&projection, &v.EndRoutineResponse{Routine: projection.routine(routine)})
}

func (h *connectHandler) DeleteRoutine(ctx context.Context, req *connect.Request[v.DeleteRoutineRequest]) (*connect.Response[v.DeleteRoutineResponse], error) {
	token, err := h.deps.Service.DeleteRoutine(ctx, req.Msg.RoutineId, req.Msg.ExpectedRevision)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	return connect.NewResponse(&v.DeleteRoutineResponse{UndoToken: token}), nil
}

func (h *connectHandler) UndoDeleteRoutine(ctx context.Context, req *connect.Request[v.UndoDeleteRoutineRequest]) (*connect.Response[v.UndoDeleteRoutineResponse], error) {
	routine, err := h.deps.Service.UndoDeleteRoutine(ctx, req.Msg.UndoToken)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	return wireResponse(&projection, &v.UndoDeleteRoutineResponse{Routine: projection.routine(routine)})
}

func (h *connectHandler) ListEvents(ctx context.Context, req *connect.Request[v.ListEventsRequest]) (*connect.Response[v.ListEventsResponse], error) {
	events, err := h.deps.Events.List(ctx, req.Msg.StartLocalDate, req.Msg.EndLocalDate)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	out := &v.ListEventsResponse{Events: make([]*v.CalendarEvent, 0, len(events))}
	for _, event := range events {
		out.Events = append(out.Events, eventToProto(event))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) GetEvent(ctx context.Context, req *connect.Request[v.GetEventRequest]) (*connect.Response[v.GetEventResponse], error) {
	event, err := h.deps.Events.Get(ctx, req.Msg.EventId)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	return connect.NewResponse(&v.GetEventResponse{Event: eventToProto(event)}), nil
}

func (h *connectHandler) GetEventCommandStatus(ctx context.Context, req *connect.Request[v.GetEventCommandStatusRequest]) (*connect.Response[v.GetEventCommandStatusResponse], error) {
	event, err := h.deps.Events.GetByIdempotencyKey(ctx, req.Msg.IdempotencyKey)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	return connect.NewResponse(&v.GetEventCommandStatusResponse{Event: eventToProto(event)}), nil
}

func (h *connectHandler) CreateEvent(ctx context.Context, req *connect.Request[v.CreateEventRequest]) (*connect.Response[v.CreateEventResponse], error) {
	event, err := h.deps.Events.Create(ctx, d.CreateEventInput{Event: eventFromProto(req.Msg.Event), IdempotencyKey: req.Msg.IdempotencyKey})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	return connect.NewResponse(&v.CreateEventResponse{Event: eventToProto(event)}), nil
}

func (h *connectHandler) UpdateEvent(ctx context.Context, req *connect.Request[v.UpdateEventRequest]) (*connect.Response[v.UpdateEventResponse], error) {
	event := eventFromProto(req.Msg.Event)
	updated, err := h.deps.Events.Update(ctx, d.UpdateEventInput{Event: event, ExpectedRevision: req.Msg.ExpectedRevision})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	return connect.NewResponse(&v.UpdateEventResponse{Event: eventToProto(updated)}), nil
}

func (h *connectHandler) SetEventCanceled(ctx context.Context, req *connect.Request[v.SetEventCanceledRequest]) (*connect.Response[v.SetEventCanceledResponse], error) {
	event, err := h.deps.Events.SetCanceled(ctx, req.Msg.EventId, req.Msg.ExpectedRevision, req.Msg.Canceled)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	return connect.NewResponse(&v.SetEventCanceledResponse{Event: eventToProto(event)}), nil
}

func ints(values []int32) []int {
	out := make([]int, len(values))
	for i, value := range values {
		out[i] = int(value)
	}
	return out
}

func (projection *wireProjection) routine(r d.Routine) *v.Routine {
	days := make([]int32, len(r.Weekdays))
	for i, day := range r.Weekdays {
		days[i] = projection.number(day, "routine.weekday")
	}
	return &v.Routine{
		Id: r.ID, Title: r.Title, Kind: r.Kind, Timezone: r.Timezone, Revision: r.Revision, Active: r.Active,
		StartDate: r.StartDate, EndDate: r.EndDate, Weekdays: days,
		StartMinute:      projection.number(r.StartMinute, "routine.start_minute"),
		DurationMinutes:  projection.number(r.DurationMinutes, "routine.duration_minutes"),
		FrequencyPerWeek: projection.number(r.FrequencyPerWeek, "routine.frequency_per_week"),
	}
}

func eventToProto(event d.Event) *v.CalendarEvent {
	out := &v.CalendarEvent{
		Id: event.ID, Title: event.Title, Subject: event.Subject, Notes: event.Notes, Location: event.Location,
		Availability: event.Availability, Timezone: event.Timezone, AllDay: event.AllDay,
		StartDate: event.StartDate, EndDateExclusive: event.EndDateExclusive, StartAt: event.StartAt, EndAt: event.EndAt,
		Provider: event.Provider, ProviderCalendarId: event.ProviderCalendarID, ProviderEventId: event.ProviderEventID,
		OccurrenceId: event.OccurrenceID, Revision: event.Revision, Canceled: event.Canceled,
		CreatedAt: timestamppb.New(event.CreatedAt), UpdatedAt: timestamppb.New(event.UpdatedAt),
		EventKind: event.EventKind,
	}
	if event.MealOrigin != nil {
		out.MealOrigin = &v.MealOrigin{
			WorkspaceId: event.MealOrigin.WorkspaceID, PlannedDate: event.MealOrigin.PlannedDate,
			Slot: event.MealOrigin.Slot, Purpose: event.MealOrigin.Purpose,
			PlanRevision: event.MealOrigin.PlanRevision, RecipeId: event.MealOrigin.RecipeID,
			RecipeRevision: event.MealOrigin.RecipeRevision, MethodId: event.MealOrigin.MethodID,
			Timezone: event.MealOrigin.Timezone,
		}
	}
	if event.NutritionOrigin != nil {
		out.NutritionOrigin = &v.NutritionOrigin{
			ContractVersion: int32(event.NutritionOrigin.ContractVersion),
			WorkspaceId:     event.NutritionOrigin.WorkspaceID, SourceEventId: event.NutritionOrigin.SourceEventID,
			EventKind: event.NutritionOrigin.EventKind, PlanRevision: event.NutritionOrigin.PlanRevision,
			RecipeId: event.NutritionOrigin.RecipeID, RecipeRevision: event.NutritionOrigin.RecipeRevision,
		}
	}
	return out
}

func eventFromProto(event *v.CalendarEvent) d.Event {
	if event == nil {
		return d.Event{}
	}
	out := d.Event{
		ID: event.Id, Title: event.Title, Subject: event.Subject, Notes: event.Notes, Location: event.Location,
		Availability: event.Availability, Timezone: event.Timezone, AllDay: event.AllDay,
		StartDate: event.StartDate, EndDateExclusive: event.EndDateExclusive, StartAt: event.StartAt, EndAt: event.EndAt,
		Provider: event.Provider, ProviderCalendarID: event.ProviderCalendarId, ProviderEventID: event.ProviderEventId,
		OccurrenceID: event.OccurrenceId, EventKind: event.EventKind,
	}
	if event.MealOrigin != nil {
		out.MealOrigin = &d.MealOrigin{
			WorkspaceID: event.MealOrigin.WorkspaceId, PlannedDate: event.MealOrigin.PlannedDate,
			Slot: event.MealOrigin.Slot, Purpose: event.MealOrigin.Purpose,
			PlanRevision: event.MealOrigin.PlanRevision, RecipeID: event.MealOrigin.RecipeId,
			RecipeRevision: event.MealOrigin.RecipeRevision, MethodID: event.MealOrigin.MethodId,
			Timezone: event.MealOrigin.Timezone,
		}
	}
	if event.NutritionOrigin != nil {
		out.NutritionOrigin = &d.NutritionOrigin{
			ContractVersion: int(event.NutritionOrigin.ContractVersion),
			WorkspaceID:     event.NutritionOrigin.WorkspaceId, SourceEventID: event.NutritionOrigin.SourceEventId,
			EventKind: event.NutritionOrigin.EventKind, PlanRevision: event.NutritionOrigin.PlanRevision,
			RecipeID: event.NutritionOrigin.RecipeId, RecipeRevision: event.NutritionOrigin.RecipeRevision,
		}
	}
	return out
}

// optionalMinutes keeps an unset optional minute unset.
func optionalMinutes(minutes *int32) *int {
	if minutes == nil {
		return nil
	}
	return new(int(*minutes))
}
