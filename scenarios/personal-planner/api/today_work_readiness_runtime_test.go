package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	calendarv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calendarconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
)

func TestTodayWorkReadinessPreservesAcceptedTimeAndCoversWorkOutsideBacklog(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "synthetic-readiness-owner", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	ctx := t.Context()
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	calendar := calendarconnect.NewCalendarServiceClient(server.Client(), server.URL)
	create := func(title string, minutes int32) string {
		t.Helper()
		result, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: title, RemainingMinutes: minutes}, owner))
		require.NoError(t, err)
		return result.Msg.GetWorkItem().GetId()
	}
	set := func(item string, revision int64, key string, prerequisite *workv1.WorkPrerequisite) {
		t.Helper()
		_, err := work.SetWorkPrerequisites(ctx, workspaceRequest(&workv1.SetWorkPrerequisitesRequest{
			WorkItemId: item, ExpectedRevision: revision, IdempotencyKey: key, Prerequisites: []*workv1.WorkPrerequisite{prerequisite},
		}, owner))
		require.NoError(t, err)
	}
	acceptedID := create("Previously accepted", 40)
	predecessorID := create("Prepare documents", 25)
	passiveID := create("Pending response", 30)
	manualID := create("Name-only task", 0)
	const date = "2031-03-12"
	accepted, err := calendar.CreateAllocation(ctx, workspaceRequest(&calendarv1.CreateAllocationRequest{
		WorkItemId: acceptedID, LocalDate: date, StartMinutes: 540, DurationMinutes: 25,
	}, owner))
	require.NoError(t, err)

	set(acceptedID, 1, "pending-predecessor", &workv1.WorkPrerequisite{Prerequisite: &workv1.WorkPrerequisite_WorkItemId{WorkItemId: predecessorID}})
	set(passiveID, 1, "unresolved-passive", &workv1.WorkPrerequisite{Prerequisite: &workv1.WorkPrerequisite_PassiveWait{
		PassiveWait: &workv1.PassivePrerequisite{Label: "Supplier reply"},
	}})
	limited, err := work.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{
		Scope: workv1.WorkItemListScope_WORK_ITEM_LIST_SCOPE_ACTIVE, Limit: 1,
	}, owner))
	require.NoError(t, err)
	require.Len(t, limited.Msg.WorkItems, 1)
	require.Equal(t, manualID, limited.Msg.WorkItems[0].Id)
	require.Nil(t, limited.Msg.WorkItems[0].Readiness)
	require.Zero(t, limited.Msg.WorkItems[0].RemainingMinutes)

	readToday := func() *calendarv1.ListTodayAllocationsResponse {
		t.Helper()
		result, err := calendar.ListTodayAllocations(ctx, workspaceRequest(&calendarv1.ListTodayAllocationsRequest{LocalDate: date}, owner))
		require.NoError(t, err)
		require.Len(t, result.Msg.Allocations, 1)
		require.Equal(t, accepted.Msg.Allocation.Id, result.Msg.Allocations[0].Id)
		require.EqualValues(t, 25, result.Msg.TimedOccupancyMinutes)
		return result.Msg
	}
	require.True(t, readToday().WorkReadiness[acceptedID].GetBlocked())
	set(acceptedID, 2, "dated-passive", &workv1.WorkPrerequisite{
		LagMinutes: 42,
		Prerequisite: &workv1.WorkPrerequisite_PassiveWait{PassiveWait: &workv1.PassivePrerequisite{
			Label: "Supplier reply", ReleaseEarliest: "2031-03-12T09:00:00-07:00", ReleaseLatest: "2031-03-12T10:00:00-07:00",
		}},
	})
	after := readToday().WorkReadiness[acceptedID]
	require.NotNil(t, after)
	require.False(t, after.Blocked)
	require.Equal(t, "2031-03-12T17:42:00Z", after.ReadyAfter)

	listed, err := work.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{
		Scope: workv1.WorkItemListScope_WORK_ITEM_LIST_SCOPE_ACTIVE,
	}, owner))
	require.NoError(t, err)
	require.Len(t, listed.Msg.WorkItems, 4)
	items := make(map[string]*workv1.WorkItem, len(listed.Msg.WorkItems))
	for _, item := range listed.Msg.WorkItems {
		items[item.Id] = item
	}
	require.Equal(t, after.ReadyAfter, items[acceptedID].Readiness.GetReadyAfter())
	require.True(t, items[passiveID].Readiness.GetBlocked())
	require.Nil(t, items[predecessorID].Readiness)
}
