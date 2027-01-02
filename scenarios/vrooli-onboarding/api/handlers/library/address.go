package library

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/nodereach"
	exposure "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
	"google.golang.org/protobuf/proto"
)

// Addresses knows where a person can open an app. It is the resolver that every
// app shares, so an app has one address wherever its link stands.
type Addresses interface {
	// OwnerUIResolver answers for the device a request came from: an address of
	// this computer for somebody at it or on its own network, and for everybody
	// else only an address that was published.
	OwnerUIResolver(*http.Request) func(ctx context.Context, app string) (string, error)
	// ResolveExternalURLForNotice answers for a person who may be anywhere.
	ResolveExternalURLForNotice(ctx context.Context, app string) (string, error)
}

const (
	thisApp = "vrooli-onboarding"
	// publisher is the app in which a person opens other apps to their devices.
	publisher = "tunnel-manager"
	// WayHeader carries the address where a person can do what was refused.
	WayHeader = "Vrooli-Way-Url"
)

type deviceKey struct{}

// rememberDevice keeps how the device that asks can reach an app. A program on
// this computer brings no browser along, and gets the app's own address.
func rememberDevice(addresses Addresses, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		browser := r.Header.Get("Origin") != "" || r.Referer() != ""
		if addresses != nil && (browser || !authn.FromThisComputer(r)) {
			r = r.WithContext(context.WithValue(r.Context(), deviceKey{}, addresses.OwnerUIResolver(r)))
		}
		next.ServeHTTP(w, r)
	})
}

// addressFor turns an app's own address into one that works on the device that
// asks. Without one it says so: an address that opens nothing is worse.
func addressFor(ctx context.Context, app, own string) (string, error) {
	reach, asked := ctx.Value(deviceKey{}).(func(context.Context, string) (string, error))
	if own == "" || !asked {
		return own, nil
	}
	if address, err := reach(ctx, app); err == nil {
		return address, nil
	}
	way, err := reach(ctx, publisher)
	if err != nil {
		way = ""
	}
	return "", notOpen(way)
}

func notOpen(way string) error {
	why := errors.New("this app is not open to other devices yet. You can allow it at the computer itself")
	if way != "" {
		why = errors.New("this app is not open to other devices yet. You can allow it here")
	}
	return refuse(connect.CodeFailedPrecondition, why, way)
}

// refuse says no, and where a person can go on.
func refuse(code connect.Code, why error, way string) error {
	if way == "" {
		return connect.NewError(code, why)
	}
	refused := connect.NewError(code, fmt.Errorf("%w: %s", why, way))
	refused.Meta().Set(WayHeader, way)
	return refused
}

// wayToYes says with every plan on which page a person reads it and says yes, and
// repeats it, with the whole address, to an agent that tries to say yes itself. The
// person may be anywhere, so the address is the published one when there is one.
func wayToYes(addresses Addresses, changes Changes) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			if asked, plans := request.Any().(*libraryv1.PlanChangeRequest); plans && authz.IsAgent(ctx) {
				// Here, before the plan goes to another computer: what a person allows
				// is never already in the page that an agent hands over.
				asked.Wishes = library.WithoutLifts(asked.GetWishes())
			}
			response, err := next(ctx, request)
			switch asked := request.Any().(type) {
			case *libraryv1.PlanChangeRequest:
				if err != nil {
					return response, err
				}
				plan := &libraryv1.PlanChangeResponse{}
				if err := readAs(response.Any(), plan); err != nil {
					return nil, connect.NewError(connect.CodeInternal, err)
				}
				if isHere(asked.GetTarget()) {
					plan.Page = pageOf(changes, plan.GetPlanId(), asked.GetTarget())
				} else if plan.GetPage() != "" {
					plan.Page = withTarget(plan.GetPage(), asked.GetTarget())
				} else {
					plan.Page = pageOf(changes, plan.GetPlanId(), asked.GetTarget())
				}
				return connect.NewResponse(plan), nil
			case *libraryv1.ApplyChangeRequest:
				page := pageOf(changes, asked.GetPlanId(), asked.GetTarget())
				if !errors.Is(err, authz.ErrNeedsPerson) || addresses == nil || page == "" {
					return response, err
				}
				home, homeErr := addresses.ResolveExternalURLForNotice(ctx, thisApp)
				if homeErr != nil {
					return nil, err
				}
				return nil, refuse(connect.CodePermissionDenied, authz.ErrNeedsPerson, home+page)
			}
			return response, err
		}
	})
}

// pageOf is the page for one plan. The page asks the computer that the plan is
// about, so another computer is named in it.
func pageOf(changes Changes, plan, target string) string {
	if changes == nil {
		return ""
	}
	page, known := changes.PageOf(plan)
	if !known {
		return ""
	}
	return withTarget(page, target)
}

func withTarget(page, target string) string {
	if !isHere(target) && page != "" {
		page += "&target=" + url.QueryEscape(target)
	}
	return page
}

// openElsewhere gives the published address of an app on another computer. That
// computer answers with its own address, which opens nothing here.
func openElsewhere(reach targetproxy.Reacher, authority *targetproxy.Authority) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			var shared *sharedRoute
			if asked, ok := request.Any().(*libraryv1.OpenAppRequest); ok && asked.GetSharedDataset() {
				var err error
				shared, err = routeSharedOpen(ctx, authority, reach, asked, request.Header().Get("Authorization"))
				if err != nil {
					return nil, err
				}
			}
			response, err := next(ctx, request)
			if about, ok := request.Any().(*libraryv1.GetAppRequest); ok && err == nil {
				return forThisCaller(ctx, response, about, authority, reach, request.Header().Get("Authorization"))
			}
			if about, ok := request.Any().(*libraryv1.GetOverviewRequest); ok && err == nil && (!isHere(about.GetTarget()) || authz.RequireSomebody(ctx) != nil) {
				return onlyItsOwn(response)
			}
			asked, ok := request.Any().(*libraryv1.OpenAppRequest)
			if !ok || err != nil || isHere(asked.GetTarget()) {
				return response, err
			}
			opened := &libraryv1.OpenAppResponse{}
			if err := readAs(response.Any(), opened); err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
			if shared != nil {
				return shared.answer(ctx, authority, reach, opened, request.Header().Get("Authorization"))
			}
			if opened.GetUrl() == "" || !onlyThere(opened.GetUrl()) {
				return response, nil
			}
			if opened.Url = publishedThere(ctx, reach, asked.GetTarget(), asked.GetAppId(), request.Header().Get("Authorization")); opened.Url == "" {
				return nil, notOpen("")
			}
			return connect.NewResponse(opened), nil
		}
	})
}

// onlyItsOwn leaves out what a computer knows of further ones. Their pages cannot be
// opened from another computer, and are nothing for somebody whom nobody knows.
func onlyItsOwn(response connect.AnyResponse) (connect.AnyResponse, error) {
	overview := &libraryv1.GetOverviewResponse{}
	if err := readAs(response.Any(), overview); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	overview.Attention = slices.DeleteFunc(overview.Attention, func(item *libraryv1.Attention) bool {
		return strings.HasPrefix(item.GetId(), library.QuestionsID+":")
	})
	return connect.NewResponse(overview), nil
}

// forThisCaller leaves out of an app what the caller cannot use or may not know: a
// log page that opens only at the other computer, and where kept copies lie, which
// is for a person who may change that computer.
func forThisCaller(ctx context.Context, response connect.AnyResponse, asked *libraryv1.GetAppRequest, authority *targetproxy.Authority, reach targetproxy.Reacher, authorization string) (connect.AnyResponse, error) {
	found := &libraryv1.GetAppResponse{}
	if err := readAs(response.Any(), found); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	detail := found.GetDetail()
	if detail == nil {
		return response, nil
	}
	if !isHere(asked.GetTarget()) && onlyThere(detail.GetLogsUrl()) {
		detail.LogsUrl = ""
	}
	if authz.RequireMutation(ctx) != nil {
		for _, kept := range detail.GetKeptData() {
			kept.Folder = ""
		}
	}
	// The remote cannot grant itself a shared-workspace action. Check the
	// chosen host here and again on open. A missing or late answer leaves
	// ordinary app details available without advertising the extra action.
	detail.CanOpenSharedDataset = false
	app := detail.GetApp()
	host := asked.GetTarget()
	if !isHere(host) && found.GetComputer().GetId() == host && found.GetComputer().GetTarget() == host &&
		app.GetId() != "" && app.GetId() == asked.GetAppId() && app.GetState() == libraryv1.AppState_APP_STATE_ON &&
		!app.GetEligibility().GetRequiresDesktopWindow() {
		probe, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_, _, err := sharedPreflight(probe, authority, reach, app.GetId(), host, authorization)
		detail.CanOpenSharedDataset = err == nil && probe.Err() == nil
	}
	return connect.NewResponse(found), nil
}

// publishedThere asks another computer for the published address of its app.
func publishedThere(ctx context.Context, reach targetproxy.Reacher, target, app, authorization string) string {
	if reach == nil {
		return ""
	}
	body, err := proto.Marshal(&exposure.IsExposedRequest{Scenario: app})
	if err != nil {
		return ""
	}
	said, err := reach.CallScenario(ctx, nodereach.ScenarioRequest{
		NodeID: target, Scenario: publisher, Procedure: exposureconnect.ExposureServiceIsExposedProcedure,
		Authorization: strings.TrimSpace(authorization), Body: body, Timeout: 5 * time.Second, MaxResponse: 64 << 10,
	})
	answer := &exposure.IsExposedResponse{}
	if err != nil || proto.Unmarshal(said, answer) != nil {
		slog.Warn("a computer does not say whether an app is published", "computer", target, "app", app, "error", err)
		return ""
	}
	if !answer.GetExposed() || !canonicalPublishedURL(answer.GetPublicUrl()) {
		return ""
	}
	return strings.TrimSpace(answer.GetPublicUrl())
}

// onlyThere reports an address that works on one computer only.
func onlyThere(address string) bool {
	place, err := url.Parse(address)
	if err != nil {
		return true
	}
	ip := net.ParseIP(place.Hostname())
	return strings.EqualFold(place.Hostname(), "localhost") || (ip != nil && (ip.IsLoopback() || ip.IsUnspecified()))
}
