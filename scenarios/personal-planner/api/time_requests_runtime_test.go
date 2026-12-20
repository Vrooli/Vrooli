package main

import (
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	reqv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests"
	reqconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests/requests_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	wsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	wsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"
	"google.golang.org/protobuf/proto"
)

// An app asks for the owner's time with its own service token, on the
// production runtime: the request lands in the installation owner's
// workspace, is placed, and the app reads the answer back.
func TestAppTimeRequestsOnProductionRuntime(t *testing.T) {
	server, key, owner := ownedRuntime(t, "time-requests-owner", nil, runtimeOptions{})
	ctx := t.Context()
	planner := reqconnect.NewTimeRequestServiceClient(server.Client(), server.URL)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	nooch := appToken(t, key, "nutrition-planner")
	tomorrow := time.Now().UTC().AddDate(0, 0, 1)
	due := tomorrow.Format(time.DateOnly)
	prep := &reqv1.UpsertTimeRequestRequest{ExternalId: "prep-week-52", SourceRevision: "plan-r1", Title: "Meal prep for the week",
		Kind: "meal_prep", DueLocalDate: due, EarliestLocalDate: due, OpenUrl: "/plan",
		Preferred: []*reqv1.PreferredWindow{{StartMinute: 17 * 60, EndMinute: 18 * 60, Strength: 0.8}}}

	filed, err := planner.UpsertTimeRequest(ctx, workspaceRequest(prep, nooch))
	require.NoError(t, err)
	view := filed.Msg.GetRequest()
	require.Equal(t, "nutrition-planner", view.GetAppId(), "the app is the token's, never the body's")
	require.Equal(t, reqv1.TimeRequestState_TIME_REQUEST_STATE_PLACED, view.GetState())
	require.False(t, view.GetPlannerReminds(), "no Notification Hub sender here: Planner cannot reach the phone, so the app keeps its own reminder")
	require.EqualValues(t, 45, view.GetMinutes(), "the kind's registered length")
	require.Len(t, view.GetPlacements(), 1)
	block := view.GetPlacements()[0]
	require.Equal(t, due, block.GetLocalDate())
	require.EqualValues(t, 17*60, block.GetStartMinute(), "inside the preferred evening")
	require.False(t, block.GetPinned())

	// The same revision again changes nothing; reads agree.
	replayed, err := planner.UpsertTimeRequest(ctx, workspaceRequest(prep, nooch))
	require.NoError(t, err)
	require.Equal(t, view.GetRevision(), replayed.Msg.GetRequest().GetRevision())
	got, err := planner.GetTimeRequest(ctx, workspaceRequest(&reqv1.GetTimeRequestRequest{ExternalId: "prep-week-52"}, nooch))
	require.NoError(t, err)
	require.True(t, proto.Equal(view, got.Msg.GetRequest()))
	pulled, err := planner.ListTimeRequests(ctx, workspaceRequest(&reqv1.ListTimeRequestsRequest{}, nooch))
	require.NoError(t, err)
	require.Len(t, pulled.Msg.GetRequests(), 1)
	nothing, err := planner.ListTimeRequests(ctx, workspaceRequest(&reqv1.ListTimeRequestsRequest{SinceRevision: pulled.Msg.GetRevision()}, nooch))
	require.NoError(t, err)
	require.Empty(t, nothing.Msg.GetRequests())
	_, err = planner.GetTimeRequest(ctx, workspaceRequest(&reqv1.GetTimeRequestRequest{ExternalId: "prep-week-52", AppId: "content-desk"}, nooch))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "an app reads only its own requests")

	// The calendar shows it as a timed, flexible block of the owner's.
	feed := func() []*calv1.CalendarFeedItem {
		t.Helper()
		listed, err := calendar.ListCalendarFeed(ctx, workspaceRequest(&calv1.ListCalendarFeedRequest{StartLocalDate: due, EndLocalDate: due}, owner))
		require.NoError(t, err)
		return listed.Msg.GetItems()
	}
	find := func(title string) *calv1.CalendarFeedItem {
		t.Helper()
		items := feed()
		i := slices.IndexFunc(items, func(item *calv1.CalendarFeedItem) bool { return item.GetTitle() == title })
		require.GreaterOrEqual(t, i, 0, "%q is on the calendar: %v", title, items)
		return items[i]
	}
	shown := find("Meal prep for the week")
	require.Equal(t, calv1.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_ALLOCATION, shown.GetKind())
	require.True(t, shown.GetFlexible())
	require.True(t, shown.GetCounts())
	require.Equal(t, "app:nutrition-planner", shown.GetSourceId())
	require.Equal(t, due, shown.GetDueLocalDate())

	// The owner moves it by hand: it is pinned there, and the app sees so.
	moved, err := calendar.ChangeAllocation(ctx, workspaceRequest(&calv1.ChangeAllocationRequest{AllocationId: shown.GetRefId(),
		ExpectedRevision: shown.GetRevision(), IdempotencyKey: "move-prep",
		Change: &calv1.ChangeAllocationRequest_Move{Move: &calv1.MoveAllocation{LocalDate: due, StartMinutes: 10 * 60}}}, owner))
	require.NoError(t, err)
	require.False(t, moved.Msg.GetAllocations()[0].GetFlexible())
	// Another request's placement pass leaves the pinned block where it is.
	_, err = planner.UpsertTimeRequest(ctx, workspaceRequest(&reqv1.UpsertTimeRequestRequest{ExternalId: "shop", SourceRevision: "r1",
		Title: "Shopping", Kind: "shopping", DueLocalDate: due}, nooch))
	require.NoError(t, err)
	got, err = planner.GetTimeRequest(ctx, workspaceRequest(&reqv1.GetTimeRequestRequest{ExternalId: "prep-week-52"}, nooch))
	require.NoError(t, err)
	require.Equal(t, []*reqv1.TimeRequestPlacement{{LocalDate: due, StartMinute: 10 * 60, Minutes: 45, Pinned: true}}, protoBlocks(got.Msg.GetRequest()))
	require.False(t, find("Meal prep for the week").GetFlexible())
	// Unpinned, it is the planner's again.
	pinned := moved.Msg.GetAllocations()[0]
	unpinned, err := calendar.ChangeAllocation(ctx, workspaceRequest(&calv1.ChangeAllocationRequest{AllocationId: pinned.GetId(),
		ExpectedRevision: pinned.GetRevision(), IdempotencyKey: "unpin-prep",
		Change: &calv1.ChangeAllocationRequest_Unpin{Unpin: &calv1.UnpinAllocation{}}}, owner))
	require.NoError(t, err)
	require.True(t, unpinned.Msg.GetAllocations()[0].GetFlexible())

	// A request that does not need the owner sits beside their time.
	fyi, err := planner.UpsertTimeRequest(ctx, workspaceRequest(&reqv1.UpsertTimeRequestRequest{ExternalId: "thaw", SourceRevision: "r1",
		Title: "Thaw the stock", Kind: "cooking", Minutes: 60, DueLocalDate: due, EarliestLocalDate: due, NeedsMe: proto.Bool(false)}, nooch))
	require.NoError(t, err)
	require.Equal(t, reqv1.TimeRequestState_TIME_REQUEST_STATE_PLACED, fyi.Msg.GetRequest().GetState())
	require.False(t, fyi.Msg.GetRequest().GetPlannerReminds(), "the app reminds the owner itself")
	beside := find("Thaw the stock")
	require.Equal(t, calv1.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_TIME_REQUEST, beside.GetKind())
	require.False(t, beside.GetCounts())
	require.True(t, beside.GetReadOnly())

	// Withdrawn, the time is free again.
	withdrawn, err := planner.WithdrawTimeRequest(ctx, workspaceRequest(&reqv1.WithdrawTimeRequestRequest{ExternalId: "prep-week-52"}, nooch))
	require.NoError(t, err)
	require.Equal(t, reqv1.TimeRequestState_TIME_REQUEST_STATE_WITHDRAWN, withdrawn.Msg.GetRequest().GetState())
	require.False(t, slices.ContainsFunc(feed(), func(item *calv1.CalendarFeedItem) bool { return item.GetTitle() == "Meal prep for the week" }))
}

func protoBlocks(view *reqv1.TimeRequestView) []*reqv1.TimeRequestPlacement {
	out := make([]*reqv1.TimeRequestPlacement, 0, len(view.GetPlacements()))
	for _, block := range view.GetPlacements() {
		out = append(out, &reqv1.TimeRequestPlacement{LocalDate: block.GetLocalDate(), StartMinute: block.GetStartMinute(),
			Minutes: block.GetMinutes(), Pinned: block.GetPinned()})
	}
	return out
}

// Who may do what: apps file and read their own requests; only the owner
// chooses how each app is placed.
func TestTimeRequestCallersAndOwnerPolicies(t *testing.T) {
	server, key, owner := ownedRuntime(t, "time-policy-owner", nil, runtimeOptions{})
	ctx := t.Context()
	planner := reqconnect.NewTimeRequestServiceClient(server.Client(), server.URL)
	nooch := appToken(t, key, "nutrition-planner")
	request := &reqv1.UpsertTimeRequestRequest{ExternalId: "cook-1", SourceRevision: "r1", Title: "Cook dinner", Kind: "cooking"}

	_, err := planner.UpsertTimeRequest(ctx, workspaceRequest(request, owner))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "the owner answers in the Inbox; apps file requests")
	_, err = planner.UpsertTimeRequest(ctx, workspaceRequest(request, appToken(t, key, "cadence")))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "an app missing from the registry")
	unscoped := workspaceSignedClaims(t, key, map[string]any{"sub": "nutrition-planner-time-requests", "iss": "scenario-authenticator",
		"aud": testAudience, "actor_kind": "service", "exp": time.Now().Add(time.Hour).Unix()})
	_, err = planner.UpsertTimeRequest(ctx, workspaceRequest(request, unscoped))
	require.Error(t, err, "a token without the time-request audience and scope is not an app call")
	_, err = planner.ListRequestApps(ctx, workspaceRequest(&reqv1.ListRequestAppsRequest{}, nooch))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = planner.SetRequestAppPolicy(ctx, workspaceRequest(&reqv1.SetRequestAppPolicyRequest{AppId: "nutrition-planner", Policy: reqv1.AppPolicy_APP_POLICY_AUTO}, nooch))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// Settings > Apps: the registry with the owner's choices.
	listed, err := planner.ListRequestApps(ctx, workspaceRequest(&reqv1.ListRequestAppsRequest{}, owner))
	require.NoError(t, err)
	byID := map[string]*reqv1.RequestApp{}
	for _, app := range listed.Msg.GetApps() {
		byID[app.GetId()] = app
	}
	require.Equal(t, "Nooch", byID["nutrition-planner"].GetDisplayName())
	require.True(t, byID["nutrition-planner"].GetRequestsTime())
	require.False(t, byID["storage-manager"].GetRequestsTime(), "activity-only apps are listed but request no time")

	// Ask me first: the next request waits for the owner.
	asked, err := planner.SetRequestAppPolicy(ctx, workspaceRequest(&reqv1.SetRequestAppPolicyRequest{AppId: "nutrition-planner", Policy: reqv1.AppPolicy_APP_POLICY_ASK}, owner))
	require.NoError(t, err)
	require.Equal(t, reqv1.AppPolicy_APP_POLICY_ASK, asked.Msg.GetApp().GetPolicy())
	filed, err := planner.UpsertTimeRequest(ctx, workspaceRequest(request, nooch))
	require.NoError(t, err)
	require.Equal(t, reqv1.TimeRequestState_TIME_REQUEST_STATE_WAITING_FOR_OWNER, filed.Msg.GetRequest().GetState())
	require.False(t, filed.Msg.GetRequest().GetPlannerReminds())
	// Off: declined, and the app knows to stop asking.
	_, err = planner.SetRequestAppPolicy(ctx, workspaceRequest(&reqv1.SetRequestAppPolicyRequest{AppId: "nutrition-planner", Policy: reqv1.AppPolicy_APP_POLICY_OFF}, owner))
	require.NoError(t, err)
	got, err := planner.GetTimeRequest(ctx, workspaceRequest(&reqv1.GetTimeRequestRequest{ExternalId: "cook-1"}, nooch))
	require.NoError(t, err)
	require.Equal(t, reqv1.TimeRequestState_TIME_REQUEST_STATE_DECLINED, got.Msg.GetRequest().GetState())
	// Back to the app's default: placed.
	_, err = planner.SetRequestAppPolicy(ctx, workspaceRequest(&reqv1.SetRequestAppPolicyRequest{AppId: "nutrition-planner"}, owner))
	require.NoError(t, err)
	got, err = planner.GetTimeRequest(ctx, workspaceRequest(&reqv1.GetTimeRequestRequest{ExternalId: "cook-1"}, nooch))
	require.NoError(t, err)
	require.Equal(t, reqv1.TimeRequestState_TIME_REQUEST_STATE_PLACED, got.Msg.GetRequest().GetState())
	// The owner reads any app's requests.
	ownerView, err := planner.GetTimeRequest(ctx, workspaceRequest(&reqv1.GetTimeRequestRequest{ExternalId: "cook-1", AppId: "nutrition-planner"}, owner))
	require.NoError(t, err)
	require.Equal(t, got.Msg.GetRequest().GetId(), ownerView.Msg.GetRequest().GetId())
}

// Before the owner has opened Planner there is no workspace to file into.
func TestTimeRequestsWaitForTheOwnersWorkspace(t *testing.T) {
	key, keysURL := workspaceSigningFixture(t)
	t.Setenv("VROOLI_AUTH_SCENARIO_JWKS_URL", keysURL)
	config, err := plannerAuthentication(func(k string) string {
		if k == "VROOLI_AUTH_SCENARIO_JWKS_URL" {
			return keysURL
		}
		return ""
	})
	require.NoError(t, err)
	server, stop := openWorkspaceRuntimeWithOptions(t, t.TempDir(), config, runtimeOptions{Portfolio: ownedPortfolio(nil, "absent-owner")})
	t.Cleanup(stop)
	planner := reqconnect.NewTimeRequestServiceClient(server.Client(), server.URL)
	_, err = planner.UpsertTimeRequest(t.Context(), workspaceRequest(&reqv1.UpsertTimeRequestRequest{ExternalId: "x", SourceRevision: "r1",
		Title: "Cook", Kind: "cooking"}, appToken(t, key, "nutrition-planner")))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err), "the app falls back to its own reminders")
}

// Work with no estimate takes the owner's default length (Settings >
// Planning), and the background placer places it without being asked.
func TestOwnersDefaultLengthPlacesUnestimatedWork(t *testing.T) {
	server, _, owner := ownedRuntime(t, "default-length-owner", nil, runtimeOptions{Placement: true, PlacementTick: 50 * time.Millisecond})
	ctx := t.Context()
	workspace := wsconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	tasks := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	profile, err := workspace.GetProfile(ctx, workspaceRequest(&wsv1.GetProfileRequest{}, owner))
	require.NoError(t, err)
	require.EqualValues(t, 30, profile.Msg.GetProfile().GetDefaultFlexibleMinutes())
	_, err = workspace.UpdateProfile(ctx, workspaceRequest(&wsv1.UpdateProfileRequest{ExpectedRevision: profile.Msg.GetProfile().GetRevision(),
		Timezone: profile.Msg.GetProfile().GetTimezone(), WeekStart: profile.Msg.GetProfile().GetWeekStart(),
		ReserveMinutes: profile.Msg.GetProfile().GetReserveMinutes(), FocusSessionMinutes: profile.Msg.GetProfile().GetFocusSessionMinutes(),
		DefaultFlexibleMinutes: 50}, owner))
	require.NoError(t, err)

	captured, err := tasks.CaptureWork(ctx, workspaceRequest(&workv1.CaptureWorkRequest{Title: "Renew the passport", IdempotencyKey: "passport"}, owner))
	require.NoError(t, err)
	today := time.Now().UTC()
	var placed []*calv1.Allocation
	require.Eventually(t, func() bool {
		listed, err := calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{
			StartLocalDate: today.Format(time.DateOnly), EndLocalDate: today.AddDate(0, 0, 14).Format(time.DateOnly)}, owner))
		require.NoError(t, err)
		placed = slices.DeleteFunc(listed.Msg.GetAllocations(), func(a *calv1.Allocation) bool { return a.GetWorkItemId() != captured.Msg.GetWorkItem().GetId() })
		return len(placed) > 0
	}, 10*time.Second, 50*time.Millisecond)
	require.Len(t, placed, 1)
	require.EqualValues(t, 50, placed[0].GetDurationMinutes())
	require.True(t, placed[0].GetFlexible())
}
