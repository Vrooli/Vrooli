package calendar

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	vc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

type handlers struct {
	client      vc.CalendarServiceClient
	eventClient calendarEventRPC
}

func newHandlers(c *cliapp.ScenarioApp) *handlers {
	client := vc.NewCalendarServiceClient(cliapp.NewRelativeConnectHTTPClient(c), "")
	return &handlers{client: client, eventClient: client}
}

type calendarEventRPC interface {
	ListEvents(context.Context, *connect.Request[v.ListEventsRequest]) (*connect.Response[v.ListEventsResponse], error)
	GetEventCommandStatus(context.Context, *connect.Request[v.GetEventCommandStatusRequest]) (*connect.Response[v.GetEventCommandStatusResponse], error)
	GetEvent(context.Context, *connect.Request[v.GetEventRequest]) (*connect.Response[v.GetEventResponse], error)
	CreateEvent(context.Context, *connect.Request[v.CreateEventRequest]) (*connect.Response[v.CreateEventResponse], error)
	UpdateEvent(context.Context, *connect.Request[v.UpdateEventRequest]) (*connect.Response[v.UpdateEventResponse], error)
}

func (h *handlers) listRoutinesCall(_ cliapp.OperationContext) (*v.ListRoutinesResponse, error) {
	response, err := h.client.ListRoutines(context.Background(), connect.NewRequest(&v.ListRoutinesRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list routines", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) listRoutinesReport(_ cliapp.OperationContext, response *v.ListRoutinesResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Active routines: %d", len(response.Routines))}, ResultsHeading: "Routines", Results: routineLines(response.Routines)}
}

func (h *handlers) createRoutineCall(c cliapp.OperationContext) (*v.CreateRoutineResponse, error) {
	weekdays, err := parseJSONInts(c.Flag("weekdays-json"))
	if err != nil {
		return nil, fmt.Errorf("weekdays-json must be a JSON array: %w", err)
	}
	start, err := parseInt32Flag(c, "start-minute")
	if err != nil {
		return nil, err
	}
	duration, err := parseInt32Flag(c, "duration-minutes")
	if err != nil {
		return nil, err
	}
	var frequency int32 = 1
	if strings.TrimSpace(c.Flag("frequency-per-week")) != "" {
		frequency, err = parseInt32Flag(c, "frequency-per-week")
		if err != nil {
			return nil, err
		}
	}
	response, err := h.client.CreateRoutine(context.Background(), connect.NewRequest(&v.CreateRoutineRequest{Title: c.Flag("title"), Kind: c.Flag("kind"), Timezone: c.Flag("timezone"), StartDate: c.Flag("start-date"), EndDate: c.Flag("end-date"), Weekdays: weekdays, StartMinute: start, DurationMinutes: duration, FrequencyPerWeek: frequency}))
	if err != nil {
		return nil, cliapp.WrapAPIError("create routine", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) createRoutineReport(_ cliapp.OperationContext, response *v.CreateRoutineResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Created %s routine %q.", response.Routine.Kind, response.Routine.Title)}, NextCommand: []string{"`calendar routines` — inspect active routine definitions"}}
}

func (h *handlers) carryForwardCall(c cliapp.OperationContext) (*v.CarryForwardAllocationResponse, error) {
	request := &v.CarryForwardAllocationRequest{AllocationId: c.Flag("allocation-id"), TargetLocalDate: c.Flag("target-date")}
	if strings.TrimSpace(c.Flag("start-minute")) != "" {
		start, err := parseInt32Flag(c, "start-minute")
		if err != nil {
			return nil, err
		}
		request.StartMinutes = &start
	}
	response, err := h.client.CarryForwardAllocation(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("carry forward allocation", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) carryForwardReport(_ cliapp.OperationContext, response *v.CarryForwardAllocationResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Carried unfinished work to %s at %02d:%02d.", response.Allocation.LocalDate, response.Allocation.StartMinutes/60, response.Allocation.StartMinutes%60)}, NextCommand: []string{"`calendar routines` — inspect related planning state"}}
}

func (h *handlers) previewPlacementCall(c cliapp.OperationContext) (*v.PreviewAllocationResponse, error) {
	start, err := parseInt32Flag(c, "start-minute")
	if err != nil {
		return nil, err
	}
	duration, err := parseInt32Flag(c, "duration-minutes")
	if err != nil {
		return nil, err
	}
	response, err := h.client.PreviewAllocation(context.Background(), connect.NewRequest(&v.PreviewAllocationRequest{WorkItemId: c.Flag("work-item-id"), LocalDate: c.Flag("date"), StartMinutes: start, DurationMinutes: duration}))
	if err != nil {
		return nil, cliapp.WrapAPIError("preview placement", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) previewPlacementReport(_ cliapp.OperationContext, response *v.PreviewAllocationResponse) cliapp.ListReport {
	proposal := response.Proposal
	if proposal == nil {
		return cliapp.ListReport{Summary: []string{"No placement proposal returned."}}
	}
	placement := fmt.Sprintf("%s %02d:%02d for %dm", proposal.LocalDate, proposal.StartMinutes/60, proposal.StartMinutes%60, proposal.DurationMinutes)
	if proposal.SetupMinutes > 0 {
		placement += fmt.Sprintf(" + %dm setup", proposal.SetupMinutes)
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Placement %s: %s", proposal.State, proposal.Reason)}, ResultsHeading: "Proposed placement", Results: []string{placement}}
}

func (h *handlers) applyPlacementCall(c cliapp.OperationContext) (*v.ApplyAllocationProposalResponse, error) {
	revision, err := parseInt64Flag(c, "revision")
	if err != nil {
		return nil, err
	}
	response, err := h.client.ApplyAllocationProposal(context.Background(), connect.NewRequest(&v.ApplyAllocationProposalRequest{ProposalId: c.Flag("proposal-id"), ExpectedRevision: revision, IdempotencyKey: c.Flag("idempotency-key")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("apply placement proposal", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) applyPlacementReport(_ cliapp.OperationContext, response *v.ApplyAllocationProposalResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Applied placement %q at %s %02d:%02d for %dm.", response.Allocation.Title, response.Allocation.LocalDate, response.Allocation.StartMinutes/60, response.Allocation.StartMinutes%60, response.Allocation.DurationMinutes)}, NextCommand: []string{"`calendar routines` — inspect related planning state"}}
}

func schedulePreviewFlags(c cliapp.OperationContext, maxDays int32) (*v.PreviewScheduleRequest, error) {
	start, err := parseInt32Flag(c, "start-minute")
	if err != nil {
		return nil, err
	}
	if start < 0 || start >= 1440 {
		return nil, fmt.Errorf("start-minute must be within the day")
	}
	var ids []string
	if err := json.Unmarshal([]byte(c.Flag("work-items-json")), &ids); err != nil {
		return nil, fmt.Errorf("work-items-json must be a JSON array: %w", err)
	}
	var horizon int32
	if c.Flag("horizon-days") != "" {
		horizon, err = parseInt32Flag(c, "horizon-days")
		if err != nil {
			return nil, err
		}
		if horizon < 1 || horizon > maxDays {
			return nil, fmt.Errorf("horizon-days must be between 1 and %d", maxDays)
		}
	}
	request := &v.PreviewScheduleRequest{LocalDate: c.Flag("date"), StartMinutes: start, WorkItemIds: ids, HorizonDays: horizon}
	if raw := c.Flag("work-policies-json"); raw != "" {
		var policies v.PreviewScheduleRequest
		if err := protojson.Unmarshal([]byte(`{"workPolicies":`+raw+`}`), &policies); err != nil {
			return nil, fmt.Errorf("work-policies-json must be a JSON array of work policies: %w", err)
		}
		request.WorkPolicies = policies.WorkPolicies
	}
	return request, nil
}

func (h *handlers) previewScheduleCall(c cliapp.OperationContext) (*v.PreviewScheduleResponse, error) {
	request, err := schedulePreviewFlags(c, 28)
	if err != nil {
		return nil, err
	}
	response, err := h.client.PreviewSchedule(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("preview schedule", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) previewScheduleReport(_ cliapp.OperationContext, response *v.PreviewScheduleResponse) cliapp.ListReport {
	proposal := response.Proposal
	if proposal == nil {
		return cliapp.ListReport{Summary: []string{"No schedule proposal returned."}}
	}
	results := make([]string, len(proposal.Placements))
	multiDay := proposal.HorizonEnd != "" && proposal.HorizonEnd != proposal.LocalDate
	for i, placement := range proposal.Placements {
		if placement.State != "feasible" {
			results[i] = fmt.Sprintf("%s (%s): %s", placement.Title, placement.State, placement.Reason)
		} else {
			results[i] = fmt.Sprintf("%s %02d:%02d %dm %s (%s)", placement.LocalDate, placement.StartMinutes/60, placement.StartMinutes%60, placement.DurationMinutes, placement.Title, placement.State)
			if placement.SetupMinutes > 0 {
				results[i] += fmt.Sprintf(" + %dm setup", placement.SetupMinutes)
			}
		}
	}
	summary := []string{fmt.Sprintf("Schedule %s: %s", proposal.State, proposal.Reason)}
	if multiDay {
		summary = append(summary, fmt.Sprintf("Range: %s through %s.", proposal.LocalDate, proposal.HorizonEnd))
	}
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Proposed sessions", Results: results}
}

func (h *handlers) applyScheduleCall(c cliapp.OperationContext) (*v.ApplyScheduleProposalResponse, error) {
	revision, err := parseInt64Flag(c, "revision")
	if err != nil {
		return nil, err
	}
	var selected []string
	if raw := c.Flag("selected-work-items-json"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &selected); err != nil || len(selected) == 0 {
			return nil, fmt.Errorf("selected-work-items-json must be a nonempty JSON array of work item ids")
		}
	}
	response, err := h.client.ApplyScheduleProposal(context.Background(), connect.NewRequest(&v.ApplyScheduleProposalRequest{ProposalId: c.Flag("proposal-id"), ExpectedRevision: revision, IdempotencyKey: c.Flag("idempotency-key"), SelectedWorkItemIds: selected}))
	if err != nil {
		return nil, cliapp.WrapAPIError("apply schedule proposal", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) applyScheduleReport(_ cliapp.OperationContext, response *v.ApplyScheduleProposalResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Applied %d accepted sessions.", len(response.Allocations))}, NextCommand: []string{"`calendar preview-schedule --date <date> --start-minute <minute> --work-items-json <json>` — review the next proposal"}}
}

func (h *handlers) occurrencesCall(c cliapp.OperationContext) (*v.ListRoutineOccurrencesResponse, error) {
	response, err := h.client.ListRoutineOccurrences(context.Background(), connect.NewRequest(&v.ListRoutineOccurrencesRequest{StartLocalDate: c.Flag("start-date"), EndLocalDate: c.Flag("end-date")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list routine occurrences", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) occurrencesReport(_ cliapp.OperationContext, response *v.ListRoutineOccurrencesResponse) cliapp.ListReport {
	results := make([]string, len(response.Occurrences))
	for i, occurrence := range response.Occurrences {
		results[i] = fmt.Sprintf("%s %02d:%02d %dm %s (%s)", occurrence.LocalDate, occurrence.StartMinute/60, occurrence.StartMinute%60, occurrence.DurationMinutes, occurrence.Title, occurrence.Kind)
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Generated occurrences: %d", len(results))}, ResultsHeading: "Routine occurrences", Results: results}
}

func (h *handlers) skipOccurrenceCall(c cliapp.OperationContext) (*v.SkipRoutineOccurrenceResponse, error) {
	revision, err := parseInt64Flag(c, "revision")
	if err != nil {
		return nil, err
	}
	response, err := h.client.SkipRoutineOccurrence(context.Background(), connect.NewRequest(&v.SkipRoutineOccurrenceRequest{RoutineId: c.Flag("routine-id"), LocalDate: c.Flag("date"), ExpectedRevision: revision}))
	if err != nil {
		return nil, cliapp.WrapAPIError("skip routine occurrence", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) skipOccurrenceReport(_ cliapp.OperationContext, _ *v.SkipRoutineOccurrenceResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Skipped routine occurrence."}, NextCommand: []string{"`calendar routine-occurrences --start-date <date> --end-date <date>` — verify the projection"}}
}

func (h *handlers) rescheduleOccurrenceCall(c cliapp.OperationContext) (*v.RescheduleRoutineOccurrenceResponse, error) {
	startMinute, err := parseInt32Flag(c, "start-minute")
	if err != nil {
		return nil, err
	}
	revision, err := parseInt64Flag(c, "revision")
	if err != nil {
		return nil, err
	}
	response, err := h.client.RescheduleRoutineOccurrence(context.Background(), connect.NewRequest(&v.RescheduleRoutineOccurrenceRequest{RoutineId: c.Flag("routine-id"), LocalDate: c.Flag("date"), StartMinute: startMinute, ExpectedRevision: revision}))
	if err != nil {
		return nil, cliapp.WrapAPIError("reschedule routine occurrence", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) rescheduleOccurrenceReport(_ cliapp.OperationContext, _ *v.RescheduleRoutineOccurrenceResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Rescheduled routine occurrence."}, NextCommand: []string{"`calendar routine-occurrences --start-date <date> --end-date <date>` — verify the projection"}}
}

func routineLines(items []*v.Routine) []string {
	results := make([]string, len(items))
	for i, item := range items {
		results[i] = fmt.Sprintf("%s [%s] %s %dm id=%s revision=%d", item.Title, item.Kind, item.Timezone, item.DurationMinutes, item.Id, item.Revision)
	}
	return results
}

func parseJSONInts(value string) ([]int32, error) {
	var values []int32
	if err := json.Unmarshal([]byte(value), &values); err != nil {
		return nil, err
	}
	return values, nil
}

func parseInt32Flag(c cliapp.OperationContext, name string) (int32, error) {
	value, err := strconv.ParseInt(c.Flag(name), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", name, err)
	}
	return int32(value), nil
}

func parseInt64Flag(c cliapp.OperationContext, name string) (int64, error) {
	value, err := strconv.ParseInt(c.Flag(name), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", name, err)
	}
	return value, nil
}
