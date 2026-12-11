package work

import (
	"errors"

	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	"google.golang.org/protobuf/types/known/timestamppb"

	"personal-planner/internal/httpx"
	"personal-planner/internal/work"
)

func domainToProto(item work.WorkItem) (*workv1.WorkItem, error) {
	minutes, err := httpx.Int32(item.RemainingMinutes, "remaining effort")
	if err != nil {
		return nil, err
	}
	return &workv1.WorkItem{Id: item.ID, Title: item.Title, Description: item.Description, RemainingMinutes: minutes, SourceLabel: item.SourceLabel, Status: workStatus(item.Status), CreatedAt: timestamppb.New(item.CreatedAt.UTC()), UpdatedAt: timestamppb.New(item.UpdatedAt.UTC())}, nil
}

func todayPlanToProto(plan work.TodayPlan) (*workv1.GetTodayPlanResponse, error) {
	planned, plannedErr := httpx.Int32(plan.PlannedMinutes, "planned minutes")
	available, availableErr := httpx.Int32(plan.AvailableMinutes, "available minutes")
	breathingRoom, breathingErr := httpx.Int32(plan.BreathingRoom, "breathing room")
	if err := errors.Join(plannedErr, availableErr, breathingErr); err != nil {
		return nil, err
	}
	out := &workv1.GetTodayPlanResponse{PlannedMinutes: planned, AvailableMinutes: available, BreathingRoomMinutes: breathingRoom, Entries: make([]*workv1.TodayPlanEntry, 0, len(plan.Entries))}
	for _, entry := range plan.Entries {
		start, startErr := httpx.Int32(entry.StartMinutes, "planned work start")
		duration, durationErr := httpx.Int32(entry.DurationMinutes, "planned work duration")
		if err := errors.Join(startErr, durationErr); err != nil {
			return nil, err
		}
		out.Entries = append(out.Entries, &workv1.TodayPlanEntry{WorkItemId: entry.WorkItemID, Title: entry.Title, SourceLabel: entry.SourceLabel, StartMinutes: start, DurationMinutes: duration})
	}
	return out, nil
}

func workStatus(status work.WorkItemStatus) workv1.WorkItemStatus {
	switch status {
	case work.StatusOpen:
		return workv1.WorkItemStatus_WORK_ITEM_STATUS_OPEN
	case work.StatusInProgress:
		return workv1.WorkItemStatus_WORK_ITEM_STATUS_IN_PROGRESS
	case work.StatusBlocked:
		return workv1.WorkItemStatus_WORK_ITEM_STATUS_BLOCKED
	case work.StatusComplete:
		return workv1.WorkItemStatus_WORK_ITEM_STATUS_COMPLETE
	case work.StatusCancelled:
		return workv1.WorkItemStatus_WORK_ITEM_STATUS_CANCELLED
	case work.StatusArchived:
		return workv1.WorkItemStatus_WORK_ITEM_STATUS_ARCHIVED
	case work.StatusSourceManaged:
		return workv1.WorkItemStatus_WORK_ITEM_STATUS_SOURCE_MANAGED
	case work.StatusSourceReleased:
		return workv1.WorkItemStatus_WORK_ITEM_STATUS_SOURCE_RELEASED
	default:
		return workv1.WorkItemStatus_WORK_ITEM_STATUS_UNSPECIFIED
	}
}
