package work

import (
	"errors"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/shared"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	"google.golang.org/protobuf/types/known/timestamppb"

	"personal-planner/internal/httpx"
	"personal-planner/internal/work"
)

func domainToProto(item work.WorkItem) (*workv1.WorkItem, error) {
	minutes, minutesErr := httpx.Int32(item.RemainingMinutes, "remaining effort")
	original, originalErr := httpx.Int32(item.OriginalEstimateMinutes, "original estimate")
	total, totalErr := httpx.Int32(item.StepsTotal, "step count")
	done, doneErr := httpx.Int32(item.StepsDone, "done step count")
	if err := errors.Join(minutesErr, originalErr, totalErr, doneErr); err != nil {
		return nil, err
	}
	out := &workv1.WorkItem{
		Id: item.ID, Title: item.Title, Description: item.Description, RemainingMinutes: minutes, SourceLabel: item.SourceLabel,
		Status: workStatus(item.Status), CreatedAt: timestamppb.New(item.CreatedAt.UTC()), UpdatedAt: timestamppb.New(item.UpdatedAt.UTC()),
		Kind: KindToProto(item.Kind), DueDate: item.DueDate, GoalId: item.GoalID, OriginalEstimateMinutes: original,
		SnoozedUntil: item.SnoozedUntil, TriageState: triageState(item.Triage), Revision: item.Revision, ReadOnly: item.ReadOnly(),
		OriginRef: item.OriginRef, StepsTotal: total, StepsDone: done, LatestReservedDate: item.LatestReservedDate,
		CalendarSourceId: item.CalendarSourceID,
	}
	if !item.CompletedAt.IsZero() {
		out.CompletedAt = timestamppb.New(item.CompletedAt.UTC())
	}
	return out, nil
}

var statuses = map[work.WorkItemStatus]workv1.WorkItemStatus{
	work.StatusOpen:           workv1.WorkItemStatus_WORK_ITEM_STATUS_OPEN,
	work.StatusInProgress:     workv1.WorkItemStatus_WORK_ITEM_STATUS_IN_PROGRESS,
	work.StatusBlocked:        workv1.WorkItemStatus_WORK_ITEM_STATUS_BLOCKED,
	work.StatusComplete:       workv1.WorkItemStatus_WORK_ITEM_STATUS_COMPLETE,
	work.StatusCancelled:      workv1.WorkItemStatus_WORK_ITEM_STATUS_CANCELLED,
	work.StatusArchived:       workv1.WorkItemStatus_WORK_ITEM_STATUS_ARCHIVED,
	work.StatusSourceManaged:  workv1.WorkItemStatus_WORK_ITEM_STATUS_SOURCE_MANAGED,
	work.StatusSourceReleased: workv1.WorkItemStatus_WORK_ITEM_STATUS_SOURCE_RELEASED,
}

func workStatus(status work.WorkItemStatus) workv1.WorkItemStatus { return statuses[status] }

var kinds = map[work.Kind]workv1.WorkKind{
	work.KindUnset:  workv1.WorkKind_WORK_KIND_UNSPECIFIED,
	work.KindDeep:   workv1.WorkKind_WORK_KIND_DEEP,
	work.KindAdmin:  workv1.WorkKind_WORK_KIND_ADMIN,
	work.KindErrand: workv1.WorkKind_WORK_KIND_ERRAND,
	work.KindOther:  workv1.WorkKind_WORK_KIND_OTHER,
}

// KindToProto and KindFromProto are shared with the Inbox handler.
func KindToProto(kind work.Kind) workv1.WorkKind { return kinds[kind] }

func KindFromProto(kind workv1.WorkKind) work.Kind {
	for domain, wire := range kinds {
		if wire == kind {
			return domain
		}
	}
	// An unknown future enum value is rejected by domain validation.
	return work.Kind(kind.String())
}

var triageStates = map[work.TriageState]workv1.WorkTriageState{
	work.TriageInbox:   workv1.WorkTriageState_WORK_TRIAGE_STATE_INBOX,
	work.TriagePlanned: workv1.WorkTriageState_WORK_TRIAGE_STATE_PLANNED,
	work.TriageSomeday: workv1.WorkTriageState_WORK_TRIAGE_STATE_SOMEDAY,
	work.TriageDropped: workv1.WorkTriageState_WORK_TRIAGE_STATE_DROPPED,
}

func triageState(state work.TriageState) workv1.WorkTriageState { return triageStates[state] }

var historyKinds = map[work.HistoryKind]workv1.WorkHistoryKind{
	work.HistoryCreated:         workv1.WorkHistoryKind_WORK_HISTORY_KIND_CREATED,
	work.HistoryEstimateChanged: workv1.WorkHistoryKind_WORK_HISTORY_KIND_ESTIMATE_CHANGED,
	work.HistorySnoozed:         workv1.WorkHistoryKind_WORK_HISTORY_KIND_SNOOZED,
	work.HistoryRescheduled:     workv1.WorkHistoryKind_WORK_HISTORY_KIND_RESCHEDULED,
	work.HistoryActualRecorded:  workv1.WorkHistoryKind_WORK_HISTORY_KIND_ACTUAL_RECORDED,
	work.HistoryCompleted:       workv1.WorkHistoryKind_WORK_HISTORY_KIND_COMPLETED,
	work.HistoryReopened:        workv1.WorkHistoryKind_WORK_HISTORY_KIND_REOPENED,
	work.HistoryDropped:         workv1.WorkHistoryKind_WORK_HISTORY_KIND_DROPPED,
	work.HistoryRestored:        workv1.WorkHistoryKind_WORK_HISTORY_KIND_RESTORED,
	work.HistorySomeday:         workv1.WorkHistoryKind_WORK_HISTORY_KIND_PUT_OFF_SOMEDAY,
	work.HistoryGoalChanged:     workv1.WorkHistoryKind_WORK_HISTORY_KIND_GOAL_CHANGED,
	work.HistoryEdited:          workv1.WorkHistoryKind_WORK_HISTORY_KIND_EDITED,
}

func historyToProto(entries []work.HistoryEntry) (*workv1.ListWorkHistoryResponse, error) {
	out := &workv1.ListWorkHistoryResponse{Entries: make([]*workv1.WorkHistoryEntry, 0, len(entries))}
	for _, entry := range entries {
		previous, previousErr := httpx.Int32(entry.PreviousMinutes, "previous minutes")
		next, nextErr := httpx.Int32(entry.NewMinutes, "new minutes")
		if err := errors.Join(previousErr, nextErr); err != nil {
			return nil, err
		}
		out.Entries = append(out.Entries, &workv1.WorkHistoryEntry{
			Kind: historyKinds[entry.Kind], At: timestamppb.New(entry.At), Reason: entry.Reason,
			PreviousMinutes: previous, NewMinutes: next, FromDate: entry.FromDate, ToDate: entry.ToDate, GoalId: entry.GoalID,
		})
	}
	return out, nil
}

// ReservationToProto is shared with the Inbox handler.
func ReservationToProto(r work.Reservation) (*sharedv1.WorkReservation, error) {
	duration, err := httpx.Int32(r.DurationMinutes, "reservation minutes")
	if err != nil {
		return nil, err
	}
	out := &sharedv1.WorkReservation{AllocationId: r.AllocationID, LocalDate: r.LocalDate, DurationMinutes: duration}
	if r.StartMinutes != nil {
		start, err := httpx.Int32(*r.StartMinutes, "reservation start")
		if err != nil {
			return nil, err
		}
		out.StartMinutes = &start
	}
	return out, nil
}

func stepsToProto(steps []work.Step) []*workv1.WorkStep {
	out := make([]*workv1.WorkStep, 0, len(steps))
	for _, step := range steps {
		out = append(out, &workv1.WorkStep{Id: step.ID, Title: step.Title, Done: step.Done})
	}
	return out
}

func commandResponse(result work.CommandResult) (*workv1.WorkCommandResponse, error) {
	item, err := domainToProto(result.Item)
	if err != nil {
		return nil, err
	}
	out := &workv1.WorkCommandResponse{WorkItem: item, UndoToken: result.UndoToken}
	for _, reservation := range result.Reservations {
		r, err := ReservationToProto(reservation)
		if err != nil {
			return nil, err
		}
		out.Reservations = append(out.Reservations, r)
	}
	return out, nil
}
