package main

import (
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	inboxv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox"
	inboxconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox/inbox_v1connect"
	reqv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests"
	reqconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests/requests_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	"google.golang.org/protobuf/proto"
)

// The Inbox end to end: the owner's unplaced work and the app requests that
// ask first, the badge count, answers and undo.
func TestPrivateWorkspaceInboxTriage(t *testing.T) {
	server, key, owner := ownedRuntime(t, "inbox-owner", nil, runtimeOptions{})
	other := workspaceJWT(t, key, "inbox-other", testAudience, time.Now().Add(time.Hour))
	ctx := t.Context()
	inbox := inboxconnect.NewInboxServiceClient(server.Client(), server.URL)
	tasks := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	agents := reqconnect.NewTimeRequestServiceClient(server.Client(), server.URL)
	date := time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)

	// Planner work waits until the planner places it; the owner can place it
	// by hand first.
	captured, err := tasks.CaptureWork(ctx, workspaceRequest(&workv1.CaptureWorkRequest{Title: "Call the bank", RemainingMinutes: 20, IdempotencyKey: "inbox-capture"}, owner))
	require.NoError(t, err)
	workRef := &inboxv1.InboxItemRef{Kind: inboxv1.InboxItemKind_INBOX_ITEM_KIND_WORK, Id: captured.Msg.GetWorkItem().GetId()}
	placed, err := inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: workRef, Action: inboxv1.TriageAction_TRIAGE_ACTION_SCHEDULE,
		LocalDate: date, StartMinutes: proto.Int32(14 * 60), IdempotencyKey: "triage-work"}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(14*60), placed.Msg.GetReservation().GetStartMinutes())
	_, err = inbox.UndoTriage(ctx, workspaceRequest(&inboxv1.UndoTriageRequest{UndoToken: placed.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)

	// Agent Manager asks first by default, so its request waits here.
	asked, err := agents.UpsertTimeRequest(ctx, workspaceRequest(&reqv1.UpsertTimeRequestRequest{ExternalId: "run-7", SourceRevision: "r1",
		Title: "Review the synthetic run", Kind: "run_review", Minutes: 25, DueLocalDate: date, OpenUrl: "/runs/run-7"}, appToken(t, key, "agent-manager")))
	require.NoError(t, err)
	require.Equal(t, reqv1.TimeRequestState_TIME_REQUEST_STATE_WAITING_FOR_OWNER, asked.Msg.GetRequest().GetState())
	listed, err := inbox.ListInbox(ctx, workspaceRequest(&inboxv1.ListInboxRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetItems(), 1, "the request's placement pass placed the owner's own work: %v", listed.Msg.GetItems())
	waiting := listed.Msg.GetItems()[0]
	require.Equal(t, inboxv1.InboxItemKind_INBOX_ITEM_KIND_SOURCE_REQUEST, waiting.GetRef().GetKind())
	require.Equal(t, asked.Msg.GetRequest().GetId(), waiting.GetRef().GetId())
	require.Equal(t, "agent-manager", waiting.GetSourceId())
	require.Equal(t, "Run review", waiting.GetLine())
	require.Equal(t, int32(25), waiting.GetEstimateMinutes())
	require.Equal(t, []inboxv1.TriageAction{inboxv1.TriageAction_TRIAGE_ACTION_PLACE, inboxv1.TriageAction_TRIAGE_ACTION_DROP}, waiting.GetAllowedActions())
	count, err := inbox.CountInbox(ctx, workspaceRequest(&inboxv1.CountInboxRequest{}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(1), count.Msg.GetCount())
	empty, err := inbox.CountInbox(ctx, workspaceRequest(&inboxv1.CountInboxRequest{}, other))
	require.NoError(t, err)
	require.Zero(t, empty.Msg.GetCount(), "the Inbox is private to its workspace")

	// Yes: the planner places it; replaying the key replays the answer.
	ref := waiting.GetRef()
	_, err = inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: ref, Action: inboxv1.TriageAction_TRIAGE_ACTION_GOAL, GoalId: "g", IdempotencyKey: "triage-goal"}, owner))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	yes, err := inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: ref, Action: inboxv1.TriageAction_TRIAGE_ACTION_PLACE, IdempotencyKey: "triage-place"}, owner))
	require.NoError(t, err)
	replayed, err := inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: ref, Action: inboxv1.TriageAction_TRIAGE_ACTION_PLACE, IdempotencyKey: "triage-place"}, owner))
	require.NoError(t, err)
	require.Equal(t, yes.Msg.GetUndoToken(), replayed.Msg.GetUndoToken())
	blocks := func() []*calv1.Allocation {
		t.Helper()
		listed, err := calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{
			StartLocalDate: time.Now().UTC().Format(time.DateOnly), EndLocalDate: date}, owner))
		require.NoError(t, err)
		return slices.DeleteFunc(listed.Msg.GetAllocations(), func(a *calv1.Allocation) bool { return a.GetWorkItemId() != yes.Msg.GetWorkItemId() })
	}
	require.Len(t, blocks(), 1)
	require.True(t, blocks()[0].GetFlexible())
	require.EqualValues(t, 25, blocks()[0].GetDurationMinutes())

	// Undo asks again and frees the time.
	back, err := inbox.UndoTriage(ctx, workspaceRequest(&inboxv1.UndoTriageRequest{UndoToken: yes.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)
	require.Equal(t, ref.GetId(), back.Msg.GetRef().GetId())
	require.Empty(t, blocks())
	_, err = inbox.UndoTriage(ctx, workspaceRequest(&inboxv1.UndoTriageRequest{UndoToken: yes.Msg.GetUndoToken()}, owner))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// No is durable and undoable too.
	dropped, err := inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: ref, Action: inboxv1.TriageAction_TRIAGE_ACTION_DROP, IdempotencyKey: "triage-drop"}, owner))
	require.NoError(t, err)
	count, err = inbox.CountInbox(ctx, workspaceRequest(&inboxv1.CountInboxRequest{}, owner))
	require.NoError(t, err)
	require.Zero(t, count.Msg.GetCount())
	_, err = inbox.UndoTriage(ctx, workspaceRequest(&inboxv1.UndoTriageRequest{UndoToken: dropped.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)
	count, err = inbox.CountInbox(ctx, workspaceRequest(&inboxv1.CountInboxRequest{}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(1), count.Msg.GetCount())
}

// Portfolio's owner actions are placed without an Inbox step; Content Desk
// work Portfolio relays asks first. Portfolio changes still preview here.
func TestPortfolioWorkReachesTheCalendarAndTheInbox(t *testing.T) {
	portfolio := &fakePortfolio{}
	server, _, owner := ownedRuntime(t, "inbox-portfolio-owner", portfolio, runtimeOptions{Placement: true, PlacementTick: 50 * time.Millisecond})
	ctx := t.Context()
	inbox := inboxconnect.NewInboxServiceClient(server.Client(), server.URL)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	now := time.Now().UTC()
	due := now.AddDate(0, 0, 3)
	portfolio.publish(t, server, owner, []map[string]any{
		operatorAction("approve-copy", "Approve copy", due, "due-by-day"),
		{"id": "agent-slot", "title": "Agent batch", "status": "planned", "at": due, "operator_action": "No operator action for this slot",
			"source": map[string]any{"id": "portfolio.operator-schedule"}},
	}, deskWork{ID: "desk-1", SemanticType: "review", WantedBy: due.Format(time.DateOnly), CompletionMeaning: "The draft is reviewed", Revision: 1})

	feed := func() []*calv1.CalendarFeedItem {
		t.Helper()
		listed, err := calendar.ListCalendarFeed(ctx, workspaceRequest(&calv1.ListCalendarFeedRequest{
			StartLocalDate: now.Format(time.DateOnly), EndLocalDate: due.Format(time.DateOnly)}, owner))
		require.NoError(t, err)
		return listed.Msg.GetItems()
	}
	var action *calv1.CalendarFeedItem
	require.Eventually(t, func() bool {
		items := feed()
		i := slices.IndexFunc(items, func(item *calv1.CalendarFeedItem) bool { return item.GetTitle() == "Approve copy" })
		if i < 0 {
			return false
		}
		action = items[i]
		return true
	}, 10*time.Second, 50*time.Millisecond, "the background placer places Portfolio's action")
	require.Equal(t, calv1.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_ALLOCATION, action.GetKind(), "a timed block, not a date tag")
	require.True(t, action.GetFlexible())
	require.True(t, action.GetCounts())
	require.Equal(t, due.Format(time.DateOnly), action.GetDueLocalDate())
	require.EqualValues(t, 30, action.GetEndMinute()-action.GetStartMinute(), "Portfolio published no effort")
	for _, item := range feed() {
		require.NotEqual(t, "Agent batch", item.GetTitle(), "slots with no owner action are not on the owner's calendar")
	}

	listed, err := inbox.ListInbox(ctx, workspaceRequest(&inboxv1.ListInboxRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetItems(), 1, "%v", listed.Msg.GetItems())
	desk := listed.Msg.GetItems()[0]
	require.Equal(t, inboxv1.InboxItemKind_INBOX_ITEM_KIND_SOURCE_REQUEST, desk.GetRef().GetKind())
	require.Equal(t, "content-desk", desk.GetSourceId())
	require.Equal(t, "Review Content Desk work", desk.GetTitle())
	require.Equal(t, "The draft is reviewed", desk.GetNote())
	require.Equal(t, int32(60), desk.GetEstimateMinutes(), "Content Desk's registered length")
	_, err = inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: desk.GetRef(), Action: inboxv1.TriageAction_TRIAGE_ACTION_PLACE,
		IdempotencyKey: "desk-place"}, owner))
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(feed(), func(item *calv1.CalendarFeedItem) bool {
		return item.GetTitle() == "Review Content Desk work" && item.GetFlexible()
	}))

	_, err = inbox.PreviewInboxMove(ctx, workspaceRequest(&inboxv1.PreviewInboxMoveRequest{
		Ref:          &inboxv1.InboxItemRef{Kind: inboxv1.InboxItemKind_INBOX_ITEM_KIND_PORTFOLIO_CHANGE, Id: "step:O10:M2"},
		AllocationId: "none", LocalDate: due.Format(time.DateOnly), StartMinutes: 600,
	}, owner))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "only a current Portfolio change's blocks move here")
}
