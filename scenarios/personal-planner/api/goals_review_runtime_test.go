package main

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	commitmentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments"
	commitmentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments/commitments_v1connect"
	focusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus"
	focusconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus/focus_v1connect"
	goalsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals"
	goalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals/goals_v1connect"
	reviewv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"
	reviewconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review/review_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
)

// Goals, promises and review figures come from server engines over Connect
// in a production workspace; each new RPC is exercised end to end.
func TestGoalOutlookPromisesAndReviewOnProductionWorkspace(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "synthetic-goals-owner", testAudience, time.Now().Add(time.Hour))
	other := workspaceJWT(t, key, "synthetic-goals-other", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	ctx := t.Context()
	today := time.Now().UTC().Format(time.DateOnly)
	goals := goalsconnect.NewGoalsServiceClient(server.Client(), server.URL)
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	focus := focusconnect.NewFocusServiceClient(server.Client(), server.URL)
	promises := commitmentsconnect.NewCommitmentsServiceClient(server.Client(), server.URL)
	review := reviewconnect.NewReviewServiceClient(server.Client(), server.URL)

	// Goals: an hours goal counts effective time on its linked work.
	created, err := goals.CreateGoal(ctx, workspaceRequest(&goalsv1.CreateGoalRequest{Title: "Write the guide", ProgressMethod: "hours", TargetBasisPoints: 10000,
		TargetDate: time.Now().UTC().AddDate(0, 3, 0).Format(time.DateOnly), PaceMinutesPerWeek: 240, ColorToken: "--goal-teal"}, owner))
	require.NoError(t, err)
	goal := created.Msg.Goal
	require.Equal(t, "goal-teal", goal.ColorToken)
	require.EqualValues(t, 240, goal.PaceMinutesPerWeek)
	captured, err := work.CaptureWork(ctx, workspaceRequest(&workv1.CaptureWorkRequest{Title: "Draft chapter one", RemainingMinutes: 600,
		Kind: workv1.WorkKind_WORK_KIND_DEEP, GoalId: goal.Id, IdempotencyKey: "capture-draft"}, owner))
	require.NoError(t, err)
	workID := captured.Msg.WorkItem.Id
	_, err = focus.RecordManualActual(ctx, workspaceRequest(&focusv1.RecordManualActualRequest{Title: "Drafting", WorkItemId: workID, LocalDate: today, ReportedMinutes: 120}, owner))
	require.NoError(t, err)

	listed, err := goals.ListGoals(ctx, workspaceRequest(&goalsv1.ListGoalsRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, listed.Msg.Goals, 1)
	require.EqualValues(t, 120, listed.Msg.Goals[0].DoneMinutes)
	require.EqualValues(t, 600, listed.Msg.Goals[0].TotalMinutes)
	require.EqualValues(t, 2000, listed.Msg.Goals[0].GetProgressBasisPoints())

	outlook, err := goals.GetGoalOutlook(ctx, workspaceRequest(&goalsv1.GetGoalOutlookRequest{GoalId: goal.Id}, owner))
	require.NoError(t, err)
	require.Equal(t, "hours", outlook.Msg.Outlook.Basis)
	require.EqualValues(t, 480, outlook.Msg.Outlook.RemainingMinutes)
	require.EqualValues(t, 2, outlook.Msg.Outlook.WeeksRemaining)
	require.Equal(t, "on_track", outlook.Msg.Outlook.State)
	require.NotEmpty(t, outlook.Msg.Outlook.Moves)
	faster := int64(480)
	preview, err := goals.GetGoalOutlook(ctx, workspaceRequest(&goalsv1.GetGoalOutlookRequest{GoalId: goal.Id, PaceMinutesPerWeek: &faster}, owner))
	require.NoError(t, err)
	require.EqualValues(t, 1, preview.Msg.Outlook.WeeksRemaining)
	all, err := goals.ListGoalOutlooks(ctx, workspaceRequest(&goalsv1.ListGoalOutlooksRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, all.Msg.Outlooks, 1)
	require.EqualValues(t, 240, all.Msg.Outlooks[0].PaceMinutesPerWeek, "a preview never saves the pace")

	updated, err := goals.UpdateGoal(ctx, workspaceRequest(&goalsv1.UpdateGoalRequest{Id: goal.Id, ExpectedRevision: goal.Revision, PaceMinutesPerWeek: &faster}, owner))
	require.NoError(t, err)
	require.EqualValues(t, 480, updated.Msg.Goal.PaceMinutesPerWeek)
	_, err = goals.UpdateGoal(ctx, workspaceRequest(&goalsv1.UpdateGoalRequest{Id: goal.Id, ExpectedRevision: goal.Revision, PaceMinutesPerWeek: &faster}, owner))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	target := time.Now().UTC().AddDate(0, 4, 0).Format(time.DateOnly)
	moved, err := goals.SetGoalTargetDate(ctx, workspaceRequest(&goalsv1.SetGoalTargetDateRequest{Id: goal.Id, TargetDate: target, Reason: "Scope grew", ExpectedRevision: updated.Msg.Goal.Revision}, owner))
	require.NoError(t, err)
	require.Equal(t, target, moved.Msg.Goal.TargetDate)
	history, err := goals.ListGoalTargetDateHistory(ctx, workspaceRequest(&goalsv1.ListGoalTargetDateHistoryRequest{GoalId: goal.Id}, owner))
	require.NoError(t, err)
	require.Len(t, history.Msg.Changes, 1)
	_, err = goals.GetGoalOutlook(ctx, workspaceRequest(&goalsv1.GetGoalOutlookRequest{GoalId: goal.Id}, other))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "another owner cannot read the outlook")

	// Promises: linked to the goal, found from their work, no upstream change.
	promise, err := promises.CreateCommitment(ctx, workspaceRequest(&commitmentsv1.CreateCommitmentRequest{Result: "Guide draft to editor",
		PromisedBoundary: target, GoalId: goal.Id, PortfolioRef: "step:O10:M3"}, owner))
	require.NoError(t, err)
	require.Equal(t, goal.Id, promise.Msg.Commitment.GoalId)
	require.Nil(t, promise.Msg.Commitment.Upstream)
	_, err = promises.ReplaceCommitmentWorkLinks(ctx, workspaceRequest(&commitmentsv1.ReplaceCommitmentWorkLinksRequest{CommitmentId: promise.Msg.Commitment.Id, WorkItemIds: []string{workID}}, owner))
	require.NoError(t, err)
	forWork, err := promises.ListCommitmentsForWork(ctx, workspaceRequest(&commitmentsv1.ListCommitmentsForWorkRequest{WorkItemId: workID}, owner))
	require.NoError(t, err)
	require.Len(t, forWork.Msg.Commitments, 1)
	relinked, err := promises.LinkCommitment(ctx, workspaceRequest(&commitmentsv1.LinkCommitmentRequest{Id: promise.Msg.Commitment.Id, ExpectedRevision: promise.Msg.Commitment.Revision}, owner))
	require.NoError(t, err)
	require.Empty(t, relinked.Msg.Commitment.PortfolioRef)
	_, err = promises.ResolveUpstreamChange(ctx, workspaceRequest(&commitmentsv1.ResolveUpstreamChangeRequest{Id: promise.Msg.Commitment.Id, Choice: "accept", ExpectedRevision: relinked.Msg.Commitment.Revision}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "nothing upstream to accept")

	// Review: the day splits logged from focus time and the week attributes it to the goal.
	closed, err := review.CloseDay(ctx, workspaceRequest(&reviewv1.CloseDayRequest{LocalDate: today, ReflectionText: "Good drafting day."}, owner))
	require.NoError(t, err)
	require.EqualValues(t, 120, closed.Msg.Summary.LoggedMinutes)
	require.EqualValues(t, 0, closed.Msg.Summary.FocusMinutes)
	require.NotEmpty(t, closed.Msg.Summary.ClosedAt)
	require.Equal(t, "Good drafting day.", closed.Msg.Reflection.Text)
	week, err := review.GetWeeklySummary(ctx, workspaceRequest(&reviewv1.GetWeeklySummaryRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, week.Msg.Summary.GoalTime, 1)
	require.Equal(t, goal.Id, week.Msg.Summary.GoalTime[0].GoalId)
	require.EqualValues(t, 120, week.Msg.Summary.GoalTime[0].Minutes)
	require.EqualValues(t, 480, week.Msg.Summary.GoalTime[0].PaceMinutesPerWeek)

	ratios, err := review.ListEstimateRatios(ctx, workspaceRequest(&reviewv1.ListEstimateRatiosRequest{Weeks: 4}, owner))
	require.NoError(t, err)
	require.Len(t, ratios.Msg.Weeks, 4)
	require.EqualValues(t, 2000, ratios.Msg.ToleranceBasisPoints)
	_, err = review.ListEstimateRatios(ctx, workspaceRequest(&reviewv1.ListEstimateRatiosRequest{Weeks: 99}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	padding, err := review.GetEstimatePadding(ctx, workspaceRequest(&reviewv1.GetEstimatePaddingRequest{}, owner))
	require.NoError(t, err)
	require.EqualValues(t, 0, padding.Msg.Padding.Revision)
	chosen, err := review.SetEstimatePadding(ctx, workspaceRequest(&reviewv1.SetEstimatePaddingRequest{
		Choices: []*reviewv1.EstimatePaddingChoice{{Kind: "deep", Enabled: true}}}, owner))
	require.NoError(t, err)
	require.EqualValues(t, 1, chosen.Msg.Padding.Revision)
	_, err = review.SetEstimatePadding(ctx, workspaceRequest(&reviewv1.SetEstimatePaddingRequest{
		Choices: []*reviewv1.EstimatePaddingChoice{{Kind: "deep"}}}, owner))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	dismissed, err := review.SetEstimatePadding(ctx, workspaceRequest(&reviewv1.SetEstimatePaddingRequest{
		Choices: []*reviewv1.EstimatePaddingChoice{{Kind: "errand", DismissOffer: true}}, ExpectedRevision: 1}, owner))
	require.NoError(t, err, "Not now is saved")
	require.EqualValues(t, 2, dismissed.Msg.Padding.Revision)
	_, err = review.SetEstimatePadding(ctx, workspaceRequest(&reviewv1.SetEstimatePaddingRequest{
		Choices: []*reviewv1.EstimatePaddingChoice{{Kind: "errand", Enabled: true, DismissOffer: true}}, ExpectedRevision: 2}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	set, err := review.SetWeeklyPriorities(ctx, workspaceRequest(&reviewv1.SetWeeklyPrioritiesRequest{LocalDate: today,
		Items: []*reviewv1.WeeklyPriority{{Kind: "goal", Id: goal.Id}, {Kind: "work", Id: workID}}}, owner))
	require.NoError(t, err)
	require.EqualValues(t, 1, set.Msg.Priorities.Revision)
	got, err := review.GetWeeklyPriorities(ctx, workspaceRequest(&reviewv1.GetWeeklyPrioritiesRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, got.Msg.Priorities.Items, 2)
	require.Equal(t, "Write the guide", got.Msg.Priorities.Items[0].Title)
	_, err = review.SetWeeklyPriorities(ctx, workspaceRequest(&reviewv1.SetWeeklyPrioritiesRequest{LocalDate: today,
		Items: []*reviewv1.WeeklyPriority{{Kind: "work", Id: "missing"}}, ExpectedRevision: 1}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// Reminders: the weekly review defaults to Monday 09:00, in the app only.
	reminders, err := review.GetReminderSettings(ctx, workspaceRequest(&reviewv1.GetReminderSettingsRequest{}, owner))
	require.NoError(t, err)
	view := reminders.Msg.View
	require.EqualValues(t, 1, view.Revision, "revisions start at 1")
	require.Len(t, view.Categories, len(view.Settings.Choices), "every category has a choice")
	var weekly *reviewv1.ReminderChoice
	for _, choice := range view.Settings.Choices {
		if choice.Category == "weekly-review" {
			weekly = choice
		}
	}
	require.NotNil(t, weekly)
	require.EqualValues(t, 1, weekly.Weekday)
	require.EqualValues(t, 540, weekly.Minute)
	require.False(t, weekly.Phone)
	require.Equal(t, reviewv1.ReminderDeliveryState_REMINDER_DELIVERY_STATE_NOT_LINKED, view.Delivery.State, "an unbound test workspace has no recipient")
	require.False(t, view.Delivery.PhoneAllowed)
	weekly.Phone = true
	_, err = review.SetReminderSettings(ctx, workspaceRequest(&reviewv1.SetReminderSettingsRequest{Settings: view.Settings}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "phone delivery needs a linked owner")
	weekly.Phone, weekly.Minute = false, 600
	save := &reviewv1.SetReminderSettingsRequest{Settings: view.Settings, ExpectedRevision: view.Revision}
	saved, err := review.SetReminderSettings(ctx, workspaceRequest(save, owner))
	require.NoError(t, err)
	require.EqualValues(t, 2, saved.Msg.View.Revision)
	_, err = review.SetReminderSettings(ctx, workspaceRequest(save, owner))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "a stale revision is refused")

	finished, err := goals.CompleteGoal(ctx, workspaceRequest(&goalsv1.CompleteGoalRequest{Id: goal.Id, ExpectedRevision: moved.Msg.Goal.Revision, Lesson: "Short daily sessions worked."}, owner))
	require.NoError(t, err)
	require.Equal(t, "complete", finished.Msg.Goal.Status)
	workspaceToday, err := review.GetDailySummary(ctx, workspaceRequest(&reviewv1.GetDailySummaryRequest{}, owner))
	require.NoError(t, err)
	require.Equal(t, workspaceToday.Msg.Summary.LocalDate, finished.Msg.Goal.CompletedDate, "completion is dated in the workspace's own day")
	require.Equal(t, "Short daily sessions worked.", finished.Msg.Goal.Lesson)
}
