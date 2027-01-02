package surfaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/packages/proto/contracts/applibrary"
	portalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	"google.golang.org/protobuf/proto"
)

// This file reads the computer's app library, the same list Vrooli Onboarding
// shows. Portal decides nothing about an app; it asks and repeats.

// LibraryConnect finds the library on this computer.
type LibraryConnect func(context.Context) (libraryconnect.LibraryServiceClient, error)

const (
	// libraryWait bounds every question, so that a library that hangs never
	// keeps Portal from listing and opening apps.
	libraryWait = 3 * time.Second
	// Planning reads what is installed and what the site offers.
	planWait = 20 * time.Second
)

// ErrNeedsGet is returned for an app that is put away or not on this computer.
// Portal never adds one; a person does that on its page in Vrooli Onboarding.
var ErrNeedsGet = errors.New("get this app before opening it")

var errNoLibrary = errors.New("the app library is not set up")

func discoverLibrary(ctx context.Context) (libraryconnect.LibraryServiceClient, error) {
	base, err := discovery.ResolveScenarioURLDefault(ctx, "vrooli-onboarding")
	if err != nil {
		return nil, err
	}
	return libraryconnect.NewLibraryServiceClient(&http.Client{}, base, connect.WithReadMaxBytes(16<<20)), nil
}

// asPerson passes on the sign-in the person sent. Portal adds nothing of its own.
func asPerson[T any](message *T, authorization string) *connect.Request[T] {
	request := connect.NewRequest(message)
	if authorization != "" {
		request.Header().Set("Authorization", authorization)
	}
	return request
}

func (a *Applications) library(ctx context.Context) (libraryconnect.LibraryServiceClient, error) {
	if a.Library == nil {
		return nil, errNoLibrary
	}
	return a.Library(ctx)
}

// ApplicationList keeps the source revision beside the rows from that revision.
// An inventory fallback has no revision or site status.
type ApplicationList struct {
	Applications []Application
	Revision     string
	Site         *libraryv1.SiteStatus
	Unreadable   int32
}

// No answer at discovery or at the read can be served from local inventory.
// A refusal, a foreign response and a mixed revision are never "offline".
func absent(err error) bool {
	switch connect.CodeOf(err) {
	case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeUnimplemented, connect.CodeNotFound:
		return true
	}
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errNoLibrary)
}

func (a *Applications) libraryList(ctx context.Context) (ApplicationList, error) {
	ctx, cancel := context.WithTimeout(ctx, libraryWait)
	defer cancel()
	client, err := a.library(ctx)
	if err != nil {
		return ApplicationList{}, errNoLibrary
	}
	list, err := applibrary.Collect(&libraryv1.ListAppsRequest{Target: applibrary.Local}, func(request *libraryv1.ListAppsRequest) (*libraryv1.ListAppsResponse, error) {
		response, err := client.ListApps(ctx, connect.NewRequest(request))
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	})
	if err != nil {
		return ApplicationList{}, err
	}
	apps := list.Apps
	needs := map[string]string{}
	overview, err := client.GetOverview(ctx, connect.NewRequest(&libraryv1.GetOverviewRequest{Target: applibrary.Local}))
	if err == nil && proto.Equal(overview.Msg.Computer, list.Computer) && overview.Msg.Revision == list.Revision {
		for _, attention := range overview.Msg.GetAttention() {
			for _, id := range attention.GetAppIds() {
				if needs[id] == "" {
					needs[id] = attention.GetTitle()
				}
			}
		}
	}
	// Apps that are here come first, then those to get. The library's order, by
	// name, holds within each.
	here := make([]Application, 0, len(apps))
	var away []Application
	for _, app := range apps {
		if !scenarioName.MatchString(app.GetId()) {
			return ApplicationList{}, applibrary.ErrList
		}
		item := a.fromLibrary(app)
		if item.NeedsYou == "" && needs[app.GetId()] != "" {
			item.NeedsYou = needs[app.GetId()]
		}
		if item.needsGet() {
			away = append(away, item)
		} else {
			here = append(here, item)
		}
	}
	return ApplicationList{Applications: append(here, away...), Revision: list.Revision, Site: list.Site, Unreadable: int32(len(list.Unreadable))}, nil
}

// ErrNoPlan is returned when the library cannot say what getting an app means.
var ErrNoPlan = errors.New("the app library does not answer")

// Plan is what a person can do about getting an app: go to the page, or read
// what stands in the way.
type Plan struct {
	Page       string
	Blocker    string
	Revision   string
	PlanDigest string
}

// PlanPage asks the library what getting an app would change. Planning changes
// nothing; Portal never applies a plan.
func (a *Applications) PlanPage(ctx context.Context, name string) (Plan, error) {
	if !scenarioName.MatchString(name) || name == "portal" {
		return Plan{}, fmt.Errorf("invalid application")
	}
	ctx, cancel := context.WithTimeout(ctx, planWait)
	defer cancel()
	client, err := a.library(ctx)
	if err != nil {
		return Plan{}, ErrNoPlan
	}
	wish := &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: name}}}
	wishes := []*libraryv1.Wish{wish}
	response, err := client.PlanChange(ctx, connect.NewRequest(&libraryv1.PlanChangeRequest{Target: applibrary.Local, Wishes: wishes}))
	if err != nil || applibrary.CheckComputer(applibrary.Local, response.Msg.GetComputer()) != nil || response.Msg.GetRevision() == "" {
		return Plan{}, ErrNoPlan
	}
	plan := Plan{Revision: response.Msg.Revision, PlanDigest: response.Msg.PlanDigest}
	if blockers := response.Msg.GetBlockers(); len(blockers) > 0 {
		plan.Blocker = blockers[0]
		return plan, nil
	}
	// A path on the same origin could still request a different change.
	// A valid handoff is the exact local review for this one app.
	page, valid := applibrary.ReviewPage(wishes)
	if !valid || page != response.Msg.GetPage() || plan.PlanDigest == "" {
		return Plan{}, ErrNoPlan
	}
	plan.Page = page
	return plan, nil
}

func (a *Applications) libraryApp(ctx context.Context, name string) (Application, libraryconnect.LibraryServiceClient, error) {
	ctx, cancel := context.WithTimeout(ctx, libraryWait)
	defer cancel()
	client, err := a.library(ctx)
	if err != nil {
		return Application{}, nil, errNoLibrary
	}
	response, err := client.GetApp(ctx, connect.NewRequest(&libraryv1.GetAppRequest{Target: applibrary.Local, AppId: name}))
	if err != nil {
		return Application{}, client, err
	}
	if err := applibrary.CheckComputer(applibrary.Local, response.Msg.GetComputer()); err != nil {
		return Application{}, client, err
	}
	if response.Msg.GetDetail().GetApp().GetId() != name || response.Msg.Revision == "" {
		return Application{}, client, applibrary.ErrList
	}
	return a.fromLibrary(response.Msg.GetDetail().GetApp()), client, nil
}

func (a *Applications) fromLibrary(app *libraryv1.App) Application {
	item := Application{Scenario: app.GetId(), Label: app.GetName(), Description: app.GetLine(), State: libraryState(app), Eligibility: app.Eligibility, Mode: app.Mode, NeedsYou: app.GetTrouble(), MemoryBytes: app.MemoryBytes, FromSite: app.GetOrigin() == libraryv1.Origin_ORIGIN_SITE}
	if reason := app.GetEligibility().GetReason(); reason != "" {
		item.NeedsYou = reason
	}
	if a.Branding != nil {
		item.IconPath = a.Branding.IconPath(item.Scenario)
	}
	return item
}

func libraryState(app *libraryv1.App) portalv1.ApplicationState {
	switch {
	case app.GetShelf() == libraryv1.Shelf_SHELF_PUT_AWAY || app.GetMode() == libraryv1.Mode_MODE_PUT_AWAY:
		return portalv1.ApplicationState_APPLICATION_STATE_PUT_AWAY
	case app.GetState() == libraryv1.AppState_APP_STATE_ON:
		return portalv1.ApplicationState_APPLICATION_STATE_ON
	case app.GetShelf() == libraryv1.Shelf_SHELF_AVAILABLE || app.GetShelf() == libraryv1.Shelf_SHELF_UNFINISHED:
		return portalv1.ApplicationState_APPLICATION_STATE_NOT_HERE
	}
	switch app.GetState() {
	case libraryv1.AppState_APP_STATE_STARTING:
		return portalv1.ApplicationState_APPLICATION_STATE_STARTING
	case libraryv1.AppState_APP_STATE_ASLEEP:
		return portalv1.ApplicationState_APPLICATION_STATE_ASLEEP
	case libraryv1.AppState_APP_STATE_STOPPED:
		return portalv1.ApplicationState_APPLICATION_STATE_STOPPED
	case libraryv1.AppState_APP_STATE_TROUBLE:
		return portalv1.ApplicationState_APPLICATION_STATE_TROUBLE
	}
	return portalv1.ApplicationState_APPLICATION_STATE_UNSPECIFIED
}
