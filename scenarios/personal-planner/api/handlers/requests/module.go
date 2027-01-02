// Package requests serves the Time Requests contract over Connect
// (docs/operations/TIME-REQUESTS.md). Apps call it with their own service
// token at the root, outside the private workspace router, and their
// requests land in the installation owner's workspace; the owner calls it
// through their workspace to read every app's requests and set each app's
// policy.
package requests

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/timerequests"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests"
	"github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests/requests_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"personal-planner/internal/apps"
	"personal-planner/internal/module"
	"personal-planner/internal/placement/autoplace"
	d "personal-planner/internal/requests"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "time_requests_upsert", Path: requests_v1connect.TimeRequestServiceUpsertTimeRequestProcedure, Method: "POST", Summary: "Ask for the owner's time", Description: "An app files or updates a request for some of the owner's time; Planner places it and answers where it went. Apps only, under their own time-request token.", Category: "time-requests"},
	{ID: "time_requests_withdraw", Path: requests_v1connect.TimeRequestServiceWithdrawTimeRequestProcedure, Method: "POST", Summary: "Withdraw a time request", Description: "The app no longer needs the time; any placed block is freed. Apps only.", Category: "time-requests"},
	{ID: "time_requests_get", Path: requests_v1connect.TimeRequestServiceGetTimeRequestProcedure, Method: "POST", Summary: "Read one time request", Description: "Where one request stands. An app reads its own; the owner names the app.", Category: "time-requests"},
	{ID: "time_requests_list", Path: requests_v1connect.TimeRequestServiceListTimeRequestsProcedure, Method: "POST", Summary: "Pull time request changes", Description: "Requests whose state changed after a revision: an app's sync pull, or every app's for the owner.", Category: "time-requests"},
	{ID: "time_requests_apps", Path: requests_v1connect.TimeRequestServiceListRequestAppsProcedure, Method: "POST", Summary: "List apps that request time", Description: "Every registered app with its kinds and the owner's placement policy.", Category: "time-requests"},
	{ID: "time_requests_set_policy", Path: requests_v1connect.TimeRequestServiceSetRequestAppPolicyProcedure, Method: "POST", Summary: "Choose how an app's requests are placed", Description: "Place automatically, ask first, or off; unspecified returns to the app's default.", Category: "time-requests"},
}

// Path is the service's path prefix.
var Path, _ = requests_v1connect.NewTimeRequestServiceHandler(requests_v1connect.UnimplementedTimeRequestServiceHandler{})

// Module mounts the owner's side in a workspace.
func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger, reminds d.Reminds) module.Module {
	store := d.NewStore(db, clock, reminds)
	h := &handler{logger: logger, resolve: discovery.ResolveExternalURL,
		open: func(_ context.Context, use func(*d.Store) error) error { return use(store) }}
	path, service := requests_v1connect.NewTimeRequestServiceHandler(h)
	return module.Module{Name: "time-requests", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: service})
	}}
}

// Workspaces lends the owner's workspace to an app's call.
type Workspaces interface {
	WithBackgroundWorkspace(context.Context, string, func(*database.RoutedDB) error) error
}

// Apps serves calls from apps: the bearer token names the app, and the
// request is the owner's (OwnerKey) workspace.
type Apps struct {
	Verifier   authn.TokenVerifier
	Workspaces Workspaces
	OwnerKey   string
	Clock      schedule.Clock
	Reminds    d.Reminds
	Logger     *log.Logger
	// Missing is the error Workspaces returns before the owner opened Planner.
	Missing error
}

// VerifiedApp is the app behind r when r calls the service with a valid
// time-request token, and false for every other request (the owner's calls
// go through the workspace router).
func VerifiedApp(r *http.Request, verifier authn.TokenVerifier) (string, bool) {
	if !strings.HasPrefix(r.URL.Path, Path) || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return "", false
	}
	app, err := timerequests.VerifiedApp(r.Context(), verifier, r.Header)
	return app, err == nil
}

// Route serves apps' calls and hands every other request to next.
func (a *Apps) Route(next http.Handler) http.Handler {
	h := &handler{logger: a.Logger, open: func(ctx context.Context, use func(*d.Store) error) error {
		err := a.Workspaces.WithBackgroundWorkspace(ctx, a.OwnerKey, func(db *database.RoutedDB) error {
			// An app's call has no owner identity; it works in the owner's workspace.
			return use(d.NewStore(db, a.Clock, a.Reminds))
		})
		if a.Missing != nil && errors.Is(err, a.Missing) {
			return connect.NewError(connect.CodeUnavailable, errors.New("the owner has not opened Personal Planner yet"))
		}
		return err
	}}
	_, service := requests_v1connect.NewTimeRequestServiceHandler(h)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		app, ok := VerifiedApp(r, a.Verifier)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		ctx := autoplace.WithWorkspaceKey(context.WithValue(r.Context(), appKey{}, app), a.OwnerKey)
		service.ServeHTTP(w, r.WithContext(ctx))
	})
}

type appKey struct{}

// callingApp is the verified app behind a call, or "" for the owner.
func callingApp(ctx context.Context) string {
	app, _ := ctx.Value(appKey{}).(string)
	return app
}

type handler struct {
	logger  *log.Logger
	resolve apps.URLResolver
	open    func(context.Context, func(*d.Store) error) error
}

var errOwnerCannotRequest = connect.NewError(connect.CodePermissionDenied, errors.New("apps file and withdraw requests with their own time-request token; the owner decides in the Inbox"))
var errAppsCannotDecide = connect.NewError(connect.CodePermissionDenied, errors.New("only the owner chooses how apps are placed"))

func (h *handler) UpsertTimeRequest(ctx context.Context, req *connect.Request[v.UpsertTimeRequestRequest]) (*connect.Response[v.UpsertTimeRequestResponse], error) {
	app := callingApp(ctx)
	if app == "" {
		return nil, errOwnerCannotRequest
	}
	var view d.View
	err := h.open(ctx, func(store *d.Store) (err error) {
		view, err = store.Upsert(ctx, app, inputFromProto(req.Msg))
		return err
	})
	if err != nil {
		return nil, h.fail("UpsertTimeRequest", err)
	}
	return connect.NewResponse(&v.UpsertTimeRequestResponse{Request: h.viewToProto(ctx, view)}), nil
}

func (h *handler) WithdrawTimeRequest(ctx context.Context, req *connect.Request[v.WithdrawTimeRequestRequest]) (*connect.Response[v.WithdrawTimeRequestResponse], error) {
	app := callingApp(ctx)
	if app == "" {
		return nil, errOwnerCannotRequest
	}
	var view d.View
	err := h.open(ctx, func(store *d.Store) (err error) {
		view, err = store.Withdraw(ctx, app, req.Msg.GetExternalId())
		return err
	})
	if err != nil {
		return nil, h.fail("WithdrawTimeRequest", err)
	}
	return connect.NewResponse(&v.WithdrawTimeRequestResponse{Request: h.viewToProto(ctx, view)}), nil
}

// appFor is the app a read is about: the caller's own, or the one the owner
// names.
func appFor(ctx context.Context, named string) (string, error) {
	if app := callingApp(ctx); app != "" {
		if named != "" && named != app {
			return "", connect.NewError(connect.CodePermissionDenied, errors.New("an app reads only its own requests"))
		}
		return app, nil
	}
	return named, nil
}

func (h *handler) GetTimeRequest(ctx context.Context, req *connect.Request[v.GetTimeRequestRequest]) (*connect.Response[v.GetTimeRequestResponse], error) {
	app, err := appFor(ctx, req.Msg.GetAppId())
	if err != nil {
		return nil, err
	}
	if app == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("app_id: name the app"))
	}
	var view d.View
	err = h.open(ctx, func(store *d.Store) (err error) {
		view, err = store.Get(ctx, app, req.Msg.GetExternalId())
		return err
	})
	if err != nil {
		return nil, h.fail("GetTimeRequest", err)
	}
	return connect.NewResponse(&v.GetTimeRequestResponse{Request: h.viewToProto(ctx, view)}), nil
}

func (h *handler) ListTimeRequests(ctx context.Context, req *connect.Request[v.ListTimeRequestsRequest]) (*connect.Response[v.ListTimeRequestsResponse], error) {
	app, err := appFor(ctx, req.Msg.GetAppId())
	if err != nil {
		return nil, err
	}
	var views []d.View
	var revision int64
	err = h.open(ctx, func(store *d.Store) (err error) {
		views, revision, err = store.List(ctx, app, req.Msg.GetSinceRevision())
		return err
	})
	if err != nil {
		return nil, h.fail("ListTimeRequests", err)
	}
	out := &v.ListTimeRequestsResponse{Revision: revision, Requests: make([]*v.TimeRequestView, 0, len(views))}
	for _, view := range views {
		out.Requests = append(out.Requests, h.viewToProto(ctx, view))
	}
	return connect.NewResponse(out), nil
}

func (h *handler) ListRequestApps(ctx context.Context, _ *connect.Request[v.ListRequestAppsRequest]) (*connect.Response[v.ListRequestAppsResponse], error) {
	if callingApp(ctx) != "" {
		return nil, errAppsCannotDecide
	}
	var list []d.AppView
	err := h.open(ctx, func(store *d.Store) (err error) {
		list, err = store.Apps(ctx)
		return err
	})
	if err != nil {
		return nil, h.fail("ListRequestApps", err)
	}
	out := &v.ListRequestAppsResponse{Apps: make([]*v.RequestApp, 0, len(list))}
	for _, app := range list {
		out.Apps = append(out.Apps, appToProto(app))
	}
	return connect.NewResponse(out), nil
}

func (h *handler) SetRequestAppPolicy(ctx context.Context, req *connect.Request[v.SetRequestAppPolicyRequest]) (*connect.Response[v.SetRequestAppPolicyResponse], error) {
	if callingApp(ctx) != "" {
		return nil, errAppsCannotDecide
	}
	var app d.AppView
	err := h.open(ctx, func(store *d.Store) (err error) {
		app, err = store.SetPolicy(ctx, req.Msg.GetAppId(), policyNames[req.Msg.GetPolicy()])
		return err
	})
	if err != nil {
		return nil, h.fail("SetRequestAppPolicy", err)
	}
	return connect.NewResponse(&v.SetRequestAppPolicyResponse{App: appToProto(app)}), nil
}

func (h *handler) fail(method string, err error) error {
	var invalid d.ErrInvalid
	var already *connect.Error
	switch {
	case errors.As(err, &already):
		return already
	case errors.As(err, &invalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, d.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, d.ErrUnknownApp):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, d.ErrNotWaiting):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if h.logger != nil {
		h.logger.Printf("time-requests.%s: %v", method, err)
	}
	return connect.NewError(connect.CodeInternal, errors.New("Planner could not complete the time request"))
}

func inputFromProto(m *v.UpsertTimeRequestRequest) d.Input {
	in := d.Input{ExternalID: m.GetExternalId(), SourceRevision: m.GetSourceRevision(), Title: m.GetTitle(), Note: m.GetNote(),
		OpenRoute: m.GetOpenUrl(), Kind: m.GetKind(), Minutes: int(m.GetMinutes()), EarliestDate: m.GetEarliestLocalDate(),
		DueDate: m.GetDueLocalDate(), NeedsMe: m.NeedsMe, NotBefore: int(m.GetNotBeforeMinute()), NotAfter: int(m.GetNotAfterMinute())}
	switch m.GetPlacementHint() {
	case v.PlacementHint_PLACEMENT_HINT_AUTO:
		in.Hint = d.PolicyAuto
	case v.PlacementHint_PLACEMENT_HINT_ASK:
		in.Hint = d.PolicyAsk
	}
	for _, w := range m.GetPreferred() {
		days := make([]int, len(w.GetWeekdays()))
		for i, day := range w.GetWeekdays() {
			days[i] = int(day)
		}
		in.Preferred = append(in.Preferred, d.Window{Weekdays: days, StartMinute: int(w.GetStartMinute()), EndMinute: int(w.GetEndMinute()), Strength: w.GetStrength()})
	}
	return in
}

func (h *handler) viewToProto(ctx context.Context, view d.View) *v.TimeRequestView {
	out := &v.TimeRequestView{Id: view.ID, AppId: view.AppID, ExternalId: view.ExternalID, SourceRevision: view.SourceRevision, Title: view.Title,
		Note: view.Note, Kind: view.Kind, Minutes: int32(view.Minutes), State: timerequests.StateToProto(view.State),
		PlannerReminds: view.PlannerReminds, Revision: view.Revision, DueLocalDate: view.DueDate, UnfitReason: view.UnfitReason,
		NeedsMe: view.NeedsMe, WorkItemId: view.WorkItemID, OpenUrl: apps.NewLinks(ctx, h.resolve).OpenURL(view.AppID, view.OpenRoute)}
	if !view.UpdatedAt.IsZero() {
		out.UpdatedAt = timestamppb.New(view.UpdatedAt)
	}
	for _, b := range view.Blocks {
		out.Placements = append(out.Placements, &v.TimeRequestPlacement{LocalDate: b.LocalDate, StartMinute: int32(b.StartMinute), Minutes: int32(b.Minutes), Pinned: b.Pinned})
	}
	return out
}

var policyNames = map[v.AppPolicy]string{v.AppPolicy_APP_POLICY_AUTO: d.PolicyAuto, v.AppPolicy_APP_POLICY_ASK: d.PolicyAsk, v.AppPolicy_APP_POLICY_OFF: d.PolicyOff}

func policyToProto(policy string) v.AppPolicy {
	for wire, name := range policyNames {
		if name == policy {
			return wire
		}
	}
	return v.AppPolicy_APP_POLICY_UNSPECIFIED
}

func appToProto(app d.AppView) *v.RequestApp {
	out := &v.RequestApp{Id: app.ID, DisplayName: app.DisplayName, ColorToken: app.ColorToken, DefaultPolicy: policyToProto(app.Placement),
		Policy: policyToProto(app.Policy), EffectivePolicy: policyToProto(app.Effective), NeedsMeDefault: app.NeedsMe,
		RequestsTime: app.AcceptsRequests(), OpenRequests: int32(app.OpenRequests)}
	for _, kind := range app.Kinds {
		out.Kinds = append(out.Kinds, &v.RequestKind{Id: kind.ID, Label: kind.Label, DefaultMinutes: int32(kind.DefaultMinutes)})
	}
	return out
}

// Schema is the time request tables.
func Schema() string { return d.Schema() }
