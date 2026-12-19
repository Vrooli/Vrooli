package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	inboxv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox"
	inboxconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/inbox/inbox_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	"google.golang.org/protobuf/proto"

	"personal-planner/internal/portfolioread"
	"personal-planner/internal/sourceintake"
)

// Every item the owner sees names the calendar source row it wears, and that
// row exists: Portfolio is one listed app source across the Inbox, Work,
// Today and the calendar, and the owner's mute, kind and colour stick to it.
func TestCalendarSourceIDsNameListedSources(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	now := time.Now().UTC()
	owner := workspaceJWT(t, key, "source-ids-owner", testAudience, now.Add(time.Hour))
	portfolio := &contentDeskPortfolio{}
	server, stop := openWorkspaceRuntimeWithPortfolio(t, t.TempDir(), config, ownedPortfolio(portfolio, "source-ids-owner"))
	t.Cleanup(stop)
	ctx := t.Context()
	inbox := inboxconnect.NewInboxServiceClient(server.Client(), server.URL)
	tasks := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	workEveryDay(t, server, owner)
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

	_, err := tasks.CaptureWork(ctx, workspaceRequest(&workv1.CaptureWorkRequest{Title: "Call the bank", RemainingMinutes: 20, IdempotencyKey: "ids-capture"}, owner))
	require.NoError(t, err)
	portfolio.mu.Lock()
	portfolio.events = []map[string]any{{
		"id": "ids-action", "title": "Read the branding page", "status": "planned", "at": now.Add(24 * time.Hour),
		"operator_action": "Open the admin page and read the base URL.", "timeMeaning": "unspecified",
		"source": map[string]any{"id": portfolioread.OperatorScheduleSource}, "portfolioRef": map[string]any{"line": "O15", "milestone": "M3"},
	}}
	portfolio.mu.Unlock()
	portfolio.publish(t, server, owner, sourceintake.ContentDeskWorkIntent{
		ID: "ids-desk", Revision: 1, SourceRevisionID: "srv-1", SemanticType: "review", Status: "open", TimeZone: "UTC", ObservedAt: now,
		OwnerRoute: "/content?workIntentId=ids-desk", CompletionMeaning: "The draft is reviewed",
	})

	listed, err := inbox.ListInbox(ctx, workspaceRequest(&inboxv1.ListInboxRequest{}, owner))
	require.NoError(t, err)
	listedSources := sources()
	byKind := map[inboxv1.InboxItemKind]*inboxv1.InboxItem{}
	for _, item := range listed.Msg.GetItems() {
		byKind[item.GetRef().GetKind()] = item
		require.Contains(t, listedSources, item.GetCalendarSourceId(), "%s names a listed source", item.GetTitle())
	}
	require.Equal(t, "planner.tasks", byKind[inboxv1.InboxItemKind_INBOX_ITEM_KIND_WORK].GetCalendarSourceId())
	require.Equal(t, "app:content-desk", byKind[inboxv1.InboxItemKind_INBOX_ITEM_KIND_OWNER_WORK].GetCalendarSourceId())
	require.Equal(t, "Content Desk", byKind[inboxv1.InboxItemKind_INBOX_ITEM_KIND_OWNER_WORK].GetSourceLabel())
	action := byKind[inboxv1.InboxItemKind_INBOX_ITEM_KIND_PORTFOLIO_ACTION]
	require.NotNil(t, action)
	require.Equal(t, "app:portfolio", action.GetCalendarSourceId())

	// Scheduled, the Portfolio action is work that stays Portfolio's in Work,
	// Today's rows and the calendar feed.
	placed, err := inbox.TriageInboxItem(ctx, workspaceRequest(&inboxv1.TriageInboxItemRequest{Ref: action.GetRef(), Action: inboxv1.TriageAction_TRIAGE_ACTION_SCHEDULE,
		LocalDate: date, StartMinutes: proto.Int32(10 * 60), IdempotencyKey: "ids-schedule"}, owner))
	require.NoError(t, err)
	got, err := tasks.GetWorkItem(ctx, workspaceRequest(&workv1.GetWorkItemRequest{Id: placed.Msg.GetWorkItemId()}, owner))
	require.NoError(t, err)
	require.Equal(t, "app:portfolio", got.Msg.GetWorkItem().GetCalendarSourceId())
	active, err := tasks.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{}, owner))
	require.NoError(t, err)
	rows := map[string]string{}
	for _, item := range active.Msg.GetWorkItems() {
		rows[item.GetTitle()] = item.GetCalendarSourceId()
		require.Contains(t, listedSources, item.GetCalendarSourceId(), "%s names a listed source", item.GetTitle())
	}
	require.Equal(t, map[string]string{"Call the bank": "planner.tasks", "Read the branding page": "app:portfolio"}, rows)
	feed, err := calendar.ListCalendarFeed(ctx, workspaceRequest(&calv1.ListCalendarFeedRequest{StartLocalDate: date, EndLocalDate: date}, owner))
	require.NoError(t, err)
	var reserved *calv1.CalendarFeedItem
	for _, item := range feed.Msg.GetItems() {
		if item.GetKind() == calv1.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_ALLOCATION {
			reserved = item
		}
	}
	require.NotNil(t, reserved)
	require.Equal(t, "app:portfolio", reserved.GetSourceId())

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
