package surfaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/contracts/applibrary"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	portalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
)

type fakeLibrary struct {
	libraryconnect.UnimplementedLibraryServiceHandler
	apps          []*libraryv1.App
	attention     []*libraryv1.Attention
	openError     error
	opened        []string
	signIns       []string
	page          string
	planned       []string
	blockers      []string
	wrong         string
	staleOverview bool
	missingTarget bool
	site          *libraryv1.SiteStatus
}

func (f *fakeLibrary) computer(method, requested string) *libraryv1.Computer {
	if method == f.wrong {
		if f.missingTarget {
			return nil
		}
		return &libraryv1.Computer{Target: "another"}
	}
	return &libraryv1.Computer{Target: requested}
}

func (f *fakeLibrary) ListApps(_ context.Context, r *connect.Request[libraryv1.ListAppsRequest]) (*connect.Response[libraryv1.ListAppsResponse], error) {
	start := 0
	_, _ = fmt.Sscan(r.Msg.PageToken, &start)
	end := min(start+int(r.Msg.PageSize), len(f.apps))
	answer := &libraryv1.ListAppsResponse{Computer: f.computer("list", r.Msg.Target), Revision: "r1", Site: f.site, Total: int32(len(f.apps)), Apps: f.apps[start:end]}
	if end < len(f.apps) {
		answer.NextPageToken = fmt.Sprint(end)
	}
	return connect.NewResponse(answer), nil
}

func (f *fakeLibrary) GetOverview(_ context.Context, r *connect.Request[libraryv1.GetOverviewRequest]) (*connect.Response[libraryv1.GetOverviewResponse], error) {
	revision := "r1"
	if f.staleOverview {
		revision = "old"
	}
	return connect.NewResponse(&libraryv1.GetOverviewResponse{Computer: f.computer("overview", r.Msg.Target), Revision: revision, Attention: f.attention}), nil
}

func (f *fakeLibrary) GetApp(_ context.Context, r *connect.Request[libraryv1.GetAppRequest]) (*connect.Response[libraryv1.GetAppResponse], error) {
	for _, app := range f.apps {
		if app.Id == r.Msg.AppId {
			return connect.NewResponse(&libraryv1.GetAppResponse{Computer: f.computer("detail", r.Msg.Target), Revision: "r1", Detail: &libraryv1.AppDetail{App: app}}), nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("unknown"))
}

func (f *fakeLibrary) OpenApp(_ context.Context, r *connect.Request[libraryv1.OpenAppRequest]) (*connect.Response[libraryv1.OpenAppResponse], error) {
	f.signIns = append(f.signIns, r.Header().Get("Authorization"))
	f.opened = append(f.opened, r.Msg.AppId)
	if f.openError != nil {
		return nil, f.openError
	}
	return connect.NewResponse(&libraryv1.OpenAppResponse{Computer: f.computer("open", r.Msg.Target), State: libraryv1.AppState_APP_STATE_ON}), nil
}

func serveLibrary(t *testing.T, library *fakeLibrary) LibraryConnect {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(libraryconnect.NewLibraryServiceHandler(library))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return func(context.Context) (libraryconnect.LibraryServiceClient, error) {
		return libraryconnect.NewLibraryServiceClient(server.Client(), server.URL), nil
	}
}

func libraryApp(id string, shelf libraryv1.Shelf, state libraryv1.AppState) *libraryv1.App {
	return &libraryv1.App{Id: id, Name: "Name of " + id, Line: "Line of " + id, Shelf: shelf, State: state}
}

func TestTheListIsTheLibrarysList(t *testing.T) {
	library := &fakeLibrary{apps: []*libraryv1.App{
		libraryApp("absent", libraryv1.Shelf_SHELF_AVAILABLE, libraryv1.AppState_APP_STATE_ASLEEP),
		libraryApp("awake", libraryv1.Shelf_SHELF_YOURS, libraryv1.AppState_APP_STATE_ON),
		libraryApp("sleeper", libraryv1.Shelf_SHELF_HELPER, libraryv1.AppState_APP_STATE_ASLEEP),
		libraryApp("shelved", libraryv1.Shelf_SHELF_PUT_AWAY, libraryv1.AppState_APP_STATE_ASLEEP),
		{Id: "broken", Name: "Broken", Shelf: libraryv1.Shelf_SHELF_CORE, State: libraryv1.AppState_APP_STATE_TROUBLE, Trouble: "Its check fails."},
	}, attention: []*libraryv1.Attention{{Title: "Sleeper needs a key", AppIds: []string{"sleeper"}}}}
	apps := &Applications{Library: serveLibrary(t, library), ListScenarios: func(context.Context) (*cliv1.ScenarioListResponse, error) {
		t.Fatal("the library answered; the inventory must not stand in")
		return nil, nil
	}}

	list, err := apps.List(context.Background())

	require.NoError(t, err)
	got := map[string]portalv1.ApplicationState{}
	for _, app := range list {
		got[app.Scenario] = app.State
	}
	require.Equal(t, map[string]portalv1.ApplicationState{
		"awake": portalv1.ApplicationState_APPLICATION_STATE_ON, "sleeper": portalv1.ApplicationState_APPLICATION_STATE_ASLEEP,
		"shelved": portalv1.ApplicationState_APPLICATION_STATE_PUT_AWAY, "broken": portalv1.ApplicationState_APPLICATION_STATE_TROUBLE,
		"absent": portalv1.ApplicationState_APPLICATION_STATE_NOT_HERE,
	}, got)
	require.ElementsMatch(t, []string{"shelved", "absent"}, []string{list[3].Scenario, list[4].Scenario}, "apps that are here come first")
	require.Equal(t, "Name of awake", list[0].Label)
	require.Equal(t, "Line of awake", list[0].Description)
	require.Equal(t, "Sleeper needs a key", list[1].NeedsYou)
	require.Equal(t, "Its check fails.", list[2].NeedsYou)
}

func TestTheListHoldsFiveHundredApps(t *testing.T) {
	library := &fakeLibrary{}
	for i := range 1100 {
		library.apps = append(library.apps, libraryApp(fmt.Sprintf("app-%04d", i), libraryv1.Shelf_SHELF_YOURS, libraryv1.AppState_APP_STATE_ASLEEP))
	}
	apps := &Applications{Library: serveLibrary(t, library)}
	list, err := apps.List(context.Background())
	require.NoError(t, err)
	require.Len(t, list, 1100, "every page is read")
}

func inventoryOf(status string, ran *[]string) *Applications {
	return &Applications{
		ListScenarios: scenarioListFixture(&cliv1.Scenario{Name: "notes", Status: status, Description: "Notes"}),
		RunLifecycle: func(_ context.Context, name, action string) error {
			*ran = append(*ran, name+":"+action)
			return nil
		},
	}
}

func TestWithoutTheLibraryTheInventoryStandsInAndStillStartsApps(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	for name, library := range map[string]LibraryConnect{
		"not found": func(context.Context) (libraryconnect.LibraryServiceClient, error) { return nil, errors.New("closed") },
		"no answer": func(context.Context) (libraryconnect.LibraryServiceClient, error) {
			return libraryconnect.NewLibraryServiceClient(server.Client(), server.URL), nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			apps := inventoryOf("available", &ran)
			apps.Library = library
			list, err := apps.List(context.Background())
			require.NoError(t, err)
			require.Equal(t, portalv1.ApplicationState_APPLICATION_STATE_ASLEEP, list[0].State)
			_, err = apps.Act(context.Background(), "notes", "start", "")
			require.NoError(t, err)
			require.Equal(t, []string{"notes:start"}, ran)
		})
	}
}

func TestOpeningASleepingAppWakesItThroughTheLibrary(t *testing.T) {
	library := &fakeLibrary{apps: []*libraryv1.App{libraryApp("notes", libraryv1.Shelf_SHELF_YOURS, libraryv1.AppState_APP_STATE_ASLEEP)}}
	var ran []string
	apps := inventoryOf("running", &ran)
	apps.Library = serveLibrary(t, library)

	app, err := apps.Act(context.Background(), "notes", "start", "Bearer person")

	require.NoError(t, err)
	require.Equal(t, "Name of notes", app.Label)
	require.True(t, app.Running())
	require.Equal(t, []string{"notes"}, library.opened)
	require.Equal(t, []string{"Bearer person"}, library.signIns, "the person's own sign-in is passed on")
	require.Empty(t, ran, "one door wakes an app")
}

func TestUnavailableOpenFallsBackButRefusedOpenNeverDoes(t *testing.T) {
	library := &fakeLibrary{openError: connect.NewError(connect.CodeUnimplemented, errors.New("not built yet")),
		apps: []*libraryv1.App{libraryApp("notes", libraryv1.Shelf_SHELF_YOURS, libraryv1.AppState_APP_STATE_ASLEEP)}}
	var ran []string
	apps := inventoryOf("running", &ran)
	apps.Library = serveLibrary(t, library)
	_, err := apps.Act(context.Background(), "notes", "start", "")
	require.NoError(t, err)
	require.Equal(t, []string{"notes:start"}, ran)

	library.openError = connect.NewError(connect.CodeFailedPrecondition, errors.New("it was turned off"))
	_, err = apps.Act(context.Background(), "notes", "start", "")
	require.ErrorContains(t, err, "turned off")
	require.Len(t, ran, 1, "a refusal is not worked around")
}

func TestAnAppThatIsAwayIsNeverStartedOrAddedByOpening(t *testing.T) {
	for _, shelf := range []libraryv1.Shelf{libraryv1.Shelf_SHELF_PUT_AWAY, libraryv1.Shelf_SHELF_AVAILABLE} {
		library := &fakeLibrary{apps: []*libraryv1.App{libraryApp("notes", shelf, libraryv1.AppState_APP_STATE_ASLEEP)}}
		var ran []string
		apps := inventoryOf("available", &ran)
		apps.Library = serveLibrary(t, library)
		_, err := apps.Act(context.Background(), "notes", "start", "")
		require.ErrorIs(t, err, ErrNeedsGet, shelf.String())
		require.Empty(t, ran)
		require.Empty(t, library.opened)
	}
}

func (f *fakeLibrary) PlanChange(_ context.Context, r *connect.Request[libraryv1.PlanChangeRequest]) (*connect.Response[libraryv1.PlanChangeResponse], error) {
	for _, wish := range r.Msg.Wishes {
		f.planned = append(f.planned, wish.GetAddApp().GetAppId())
	}
	return connect.NewResponse(&libraryv1.PlanChangeResponse{Computer: f.computer("plan", r.Msg.Target), Revision: "r1", PlanDigest: "d1", Page: f.page, Blockers: f.blockers}), nil
}

func reviewPage(name string) string {
	page, _ := applibrary.ReviewPage([]*libraryv1.Wish{{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: name}}}})
	return page
}

func TestPlanPageIsTheLibrarysAndPortalNeverApplies(t *testing.T) {
	library := &fakeLibrary{page: reviewPage("nutrition-planner")}
	catalog := &Applications{Library: serveLibrary(t, library)}
	page, err := catalog.PlanPage(context.Background(), "nutrition-planner")
	require.NoError(t, err)
	require.Equal(t, Plan{Page: reviewPage("nutrition-planner"), Revision: "r1", PlanDigest: "d1"}, page)
	// ApplyChange is unimplemented on the fake: a call to it would have failed.
	require.Equal(t, []string{"nutrition-planner"}, library.planned)
}

func TestPlanPageNeverLeadsElsewhere(t *testing.T) {
	for _, page := range []string{"", "/plan?wishes=abc", reviewPage("other-app"), reviewPage("nutrition-planner") + "&target=another", "/keys", "https://elsewhere.example/plan", "//elsewhere.example/plan", `/\elsewhere.example`} {
		catalog := &Applications{Library: serveLibrary(t, &fakeLibrary{page: page})}
		_, err := catalog.PlanPage(context.Background(), "nutrition-planner")
		require.ErrorIs(t, err, ErrNoPlan, page)
	}
	_, err := (&Applications{}).PlanPage(context.Background(), "nutrition-planner")
	require.ErrorIs(t, err, ErrNoPlan)
}

func TestPlanWithBlockersSaysTheFirstAndGivesNoPage(t *testing.T) {
	library := &fakeLibrary{page: reviewPage("nutrition-planner"), blockers: []string{"There is not enough room.", "Another thing."}}
	plan, err := (&Applications{Library: serveLibrary(t, library)}).PlanPage(context.Background(), "nutrition-planner")
	require.NoError(t, err)
	require.Equal(t, Plan{Blocker: "There is not enough room.", Revision: "r1", PlanDigest: "d1"}, plan)
}

func TestListCarriesMeasuredMemoryAndWhereAnAppComesFrom(t *testing.T) {
	measured := uint64(305 << 20)
	on := libraryApp("web-console", libraryv1.Shelf_SHELF_YOURS, libraryv1.AppState_APP_STATE_ON)
	on.MemoryBytes = &measured
	offered := libraryApp("image-tools", libraryv1.Shelf_SHELF_AVAILABLE, libraryv1.AppState_APP_STATE_UNSPECIFIED)
	offered.Origin = libraryv1.Origin_ORIGIN_SITE
	items, err := (&Applications{Library: serveLibrary(t, &fakeLibrary{apps: []*libraryv1.App{on, offered}})}).List(context.Background())
	require.NoError(t, err)
	require.Equal(t, &measured, items[0].MemoryBytes)
	require.False(t, items[0].FromSite)
	require.Nil(t, items[1].MemoryBytes)
	require.True(t, items[1].FromSite)
}

func TestListPutsWhatIsHereBeforeWhatHasToBeGot(t *testing.T) {
	// The library answers by name.
	apps := []*libraryv1.App{
		libraryApp("alpha", libraryv1.Shelf_SHELF_AVAILABLE, libraryv1.AppState_APP_STATE_UNSPECIFIED),
		libraryApp("bravo", libraryv1.Shelf_SHELF_PUT_AWAY, libraryv1.AppState_APP_STATE_STOPPED),
		libraryApp("charlie", libraryv1.Shelf_SHELF_YOURS, libraryv1.AppState_APP_STATE_ASLEEP),
		libraryApp("delta", libraryv1.Shelf_SHELF_YOURS, libraryv1.AppState_APP_STATE_ON),
	}
	items, err := (&Applications{Library: serveLibrary(t, &fakeLibrary{apps: apps})}).List(context.Background())
	require.NoError(t, err)
	var order []string
	for _, item := range items {
		order = append(order, item.Scenario)
	}
	require.Equal(t, []string{"charlie", "delta", "alpha", "bravo"}, order)
}

func TestNeverUseForeignOrUnattributedLibraryAnswers(t *testing.T) {
	for _, missing := range []bool{true, false} {
		for _, method := range []string{"list", "overview", "detail", "plan", "open"} {
			t.Run(fmt.Sprintf("%s-missing-%t", method, missing), func(t *testing.T) {
				library := &fakeLibrary{wrong: method, missingTarget: missing, page: reviewPage("notes"),
					apps:      []*libraryv1.App{libraryApp("notes", libraryv1.Shelf_SHELF_YOURS, libraryv1.AppState_APP_STATE_ASLEEP)},
					attention: []*libraryv1.Attention{{AppIds: []string{"notes"}, Title: "unrelated"}}}
				var ran []string
				apps := inventoryOf("running", &ran)
				apps.Library = serveLibrary(t, library)
				ctx := context.Background()
				switch method {
				case "list":
					_, err := apps.List(ctx)
					require.ErrorIs(t, err, applibrary.ErrComputer)
				case "overview":
					list, err := apps.List(ctx)
					require.NoError(t, err)
					require.Empty(t, list[0].NeedsYou)
				case "plan":
					_, err := apps.PlanPage(ctx, "notes")
					require.ErrorIs(t, err, ErrNoPlan)
				default:
					_, err := apps.Act(ctx, "notes", "start", "")
					require.ErrorIs(t, err, applibrary.ErrComputer)
				}
				require.Empty(t, ran)
				if method != "open" {
					require.Empty(t, library.opened)
				}
			})
		}
	}
}

func TestNoLifecycleFallbackAfterDeniedOrAmbiguousWake(t *testing.T) {
	for _, code := range []connect.Code{connect.CodePermissionDenied, connect.CodeUnauthenticated, connect.CodeInternal, connect.CodeUnavailable, connect.CodeDeadlineExceeded} {
		t.Run(code.String(), func(t *testing.T) {
			library := &fakeLibrary{openError: connect.NewError(code, errors.New("unknown outcome")), apps: []*libraryv1.App{libraryApp("notes", libraryv1.Shelf_SHELF_YOURS, libraryv1.AppState_APP_STATE_ASLEEP)}}
			var ran []string
			apps := inventoryOf("running", &ran)
			apps.Library = serveLibrary(t, library)
			_, err := apps.Act(context.Background(), "notes", "start", "")
			require.Equal(t, code, connect.CodeOf(err))
			require.Empty(t, ran)
			require.Equal(t, []string{"notes"}, library.opened)
		})
	}
}

func TestDesktopEligibilityAndCurrentRevisionSurvivePortal(t *testing.T) {
	app := libraryApp("notes", libraryv1.Shelf_SHELF_YOURS, libraryv1.AppState_APP_STATE_ASLEEP)
	app.Mode = libraryv1.Mode_MODE_WHEN_NEEDED
	app.Eligibility = &libraryv1.Eligibility{State: libraryv1.Availability_AVAILABILITY_UNVERIFIED, Reason: "A verified build is unavailable.", Included: true, RequiresDesktopWindow: true}
	site := &libraryv1.SiteStatus{Desktop: true, Included: true, ViewOnly: true, Sequence: 3}
	library := &fakeLibrary{apps: []*libraryv1.App{app}, staleOverview: true, site: site, attention: []*libraryv1.Attention{{AppIds: []string{"notes"}, Title: "stale"}}}
	var ran []string
	apps := inventoryOf("running", &ran)
	apps.Library = serveLibrary(t, library)
	ctx := context.Background()
	snapshot, err := apps.Snapshot(ctx)
	require.NoError(t, err)
	require.Equal(t, "r1", snapshot.Revision)
	require.Equal(t, uint64(3), snapshot.Site.Sequence)
	require.True(t, snapshot.Site.ViewOnly)
	require.Equal(t, app.Mode, snapshot.Applications[0].Mode)
	require.Equal(t, app.Eligibility.State, snapshot.Applications[0].Eligibility.State)
	require.Equal(t, app.Eligibility.Reason, snapshot.Applications[0].NeedsYou)
	_, err = apps.Act(ctx, "notes", "start", "")
	require.ErrorContains(t, err, app.Eligibility.Reason)
	_, _, err = apps.ResolveGateway(ctx, "notes")
	require.ErrorContains(t, err, app.Eligibility.Reason)
	app.Eligibility.State = libraryv1.Availability_AVAILABILITY_READY
	app.Eligibility.Reason = ""
	_, err = apps.Act(ctx, "notes", "start", "")
	require.ErrorIs(t, err, errDesktopWindow)
	require.Empty(t, ran)
	require.Empty(t, library.opened)
}
