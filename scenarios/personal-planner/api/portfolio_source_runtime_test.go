package main

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	inboxv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox"
	inboxconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox/inbox_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	"google.golang.org/protobuf/proto"
)

// Every item the owner sees names the calendar source row it wears, and that
// row exists: Portfolio is one listed app source across the Inbox, Work,
// Today and the calendar, and the owner's mute, kind and colour stick to it.
func TestCalendarSourceIDsNameListedSources(t *testing.T) {
	portfolio := &fakePortfolio{}
	server, _, owner := ownedRuntime(t, "source-ids-owner", portfolio, runtimeOptions{Placement: true, PlacementTick: 50 * time.Millisecond})
	now := time.Now().UTC()
	ctx := t.Context()
	inbox := inboxconnect.NewInboxServiceClient(server.Client(), server.URL)
	tasks := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	date := now.AddDate(0, 0, 1).Format(time.DateOnly)

	sources := func() map[string]*calv1.CalendarSource {
		t.Helper()
		listed, err := calendar.ListCalendarSources(ctx, workspaceRequest(&calv1.ListCalendarSourcesRequest{}, owner))
		require.NoError(t, err)
		out := map[string]*calv1.CalendarSource{}
		for _, source := range listed.Msg.GetSources() {
			out[source.GetId()] = source
		}
		return out
	}
	before := sources()["app:portfolio"]
	require.NotNil(t, before, "listed before Portfolio has published a schedule")
	require.Equal(t, "Portfolio", before.GetName())
	require.Equal(t, "portfolio", before.GetColorToken())

	captured, err := tasks.CaptureWork(ctx, workspaceRequest(&workv1.CaptureWorkRequest{Title: "Call the bank", RemainingMinutes: 20, IdempotencyKey: "ids-capture"}, owner))
	require.NoError(t, err)
	// The owner keeps their own work off the calendar for now.
	_, err = inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Action: inboxv1.TriageAction_TRIAGE_ACTION_SOMEDAY,
		Ref: &inboxv1.InboxItemRef{Kind: inboxv1.InboxItemKind_INBOX_ITEM_KIND_WORK, Id: captured.Msg.GetWorkItem().GetId()}, IdempotencyKey: "ids-someday"}, owner))
	require.NoError(t, err)
	action := operatorAction("ids-action", "Read the branding page", now.Add(24*time.Hour), "unspecified")
	action["portfolioRef"] = map[string]any{"line": "O15", "milestone": "M3"}
	portfolio.publish(t, server, owner, []map[string]any{action},
		deskWork{ID: "ids-desk", SemanticType: "review", CompletionMeaning: "The draft is reviewed", Revision: 1})

	// The placer files Content Desk's request and places Portfolio's action.
	var listed *connect.Response[inboxv1.ListInboxResponse]
	require.Eventually(t, func() bool {
		listed, err = inbox.ListInbox(ctx, workspaceRequest(&inboxv1.ListInboxRequest{}, owner))
		require.NoError(t, err)
		return len(listed.Msg.GetItems()) == 1
	}, 10*time.Second, 50*time.Millisecond)
	require.Equal(t, "app:content-desk", listed.Msg.GetItems()[0].GetCalendarSourceId())
	require.Equal(t, "Content Desk", listed.Msg.GetItems()[0].GetSourceLabel())
	listedSources := sources()
	for _, item := range listed.Msg.GetItems() {
		require.Contains(t, listedSources, item.GetCalendarSourceId(), "%s names a listed source", item.GetTitle())
	}
	someday, err := inbox.ListInbox(ctx, workspaceRequest(&inboxv1.ListInboxRequest{View: inboxv1.InboxView_INBOX_VIEW_SOMEDAY}, owner))
	require.NoError(t, err)
	require.Len(t, someday.Msg.GetItems(), 1)
	require.Equal(t, "planner.tasks", someday.Msg.GetItems()[0].GetCalendarSourceId())

	// Portfolio's action is work that stays Portfolio's in Work, Today's rows
	// and the calendar feed.
	active, err := tasks.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{}, owner))
	require.NoError(t, err)
	rows := map[string]string{}
	for _, item := range active.Msg.GetWorkItems() {
		rows[item.GetTitle()] = item.GetCalendarSourceId()
		require.Contains(t, listedSources, item.GetCalendarSourceId(), "%s names a listed source", item.GetTitle())
	}
	require.Equal(t, "app:portfolio", rows["Read the branding page"])
	feed, err := calendar.ListCalendarFeed(ctx, workspaceRequest(&calv1.ListCalendarFeedRequest{StartLocalDate: now.Format(time.DateOnly), EndLocalDate: date}, owner))
	require.NoError(t, err)
	var reserved *calv1.CalendarFeedItem
	for _, item := range feed.Msg.GetItems() {
		if item.GetTitle() == "Read the branding page" {
			reserved = item
		}
	}
	require.NotNil(t, reserved)
	require.Equal(t, "app:portfolio", reserved.GetSourceId())
	require.True(t, reserved.GetFlexible())

	// The owner's choices on the Portfolio row are kept.
	updated, err := calendar.UpdateCalendarSource(ctx, workspaceRequest(&calv1.UpdateCalendarSourceRequest{
		Id: "app:portfolio", ExpectedRevision: before.GetRevision(), ColorToken: proto.String("nooch"),
		Kind: calv1.CalendarSourceKind_CALENDAR_SOURCE_KIND_FYI.Enum(), Muted: proto.Bool(true),
	}, owner))
	require.NoError(t, err)
	require.Positive(t, updated.Msg.GetSource().GetRevision())
	after := sources()["app:portfolio"]
	require.Equal(t, "nooch", after.GetColorToken())
	require.Equal(t, calv1.CalendarSourceKind_CALENDAR_SOURCE_KIND_FYI, after.GetKind())
	require.True(t, after.GetMuted())
}
