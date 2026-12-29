package surfaces

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	wire "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces/surfacesv1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"portal/internal/module"
	"portal/internal/surfaces"
)

var ApplicationEndpoints = []module.EndpointDescriptor{
	{ID: "applications_list", Path: rpc.ApplicationCatalogServiceListApplicationsProcedure, Method: "POST", Summary: "List Vrooli applications", Description: "The computer's app library, or the control plane's inventory when the library does not answer.", Category: "surfaces"},
	{ID: "applications_resolve", Path: rpc.ApplicationCatalogServiceResolveApplicationProcedure, Method: "POST", Summary: "Resolve a running application", Description: "Resolve an existing application browser URL; application access remains with its owner.", Category: "surfaces"},
	{ID: "applications_plan", Path: rpc.ApplicationCatalogServicePlanApplicationProcedure, Method: "POST", Summary: "Find the page that gets an app", Description: "Asks the app library what getting an app would change and answers with the page where a person says yes. Changes nothing.", Category: "surfaces"},
	{ID: "applications_lifecycle", Path: rpc.ApplicationLifecycleServiceActProcedure, Method: "POST", Summary: "Run an operator-authorized application action", Description: "Wake, restart or stop an app. Waking goes through the app library and falls back to the control plane, and needs no more than showing Portal does.", Category: "surfaces"},
	{ID: "application_icon", Path: "/api/v1/applications/{scenario}/icon", Method: "GET", Summary: "Read applied application artwork", Description: "Read only the bounded applied public PNG for an existing scenario.", Category: "surfaces", RESTException: &module.RESTException{Reason: module.RESTReasonOpsProbe, Note: "Browser-native PNG artwork is consumed directly by image clients."}},
	{ID: "application_proxy_target", Path: "/api/v1/applications/{scenario}/proxy-target", Method: "GET", Summary: "Resolve an application gateway target", Description: "Discover numeric ports for a known running application; never starts it.", Category: "surfaces", RESTException: &module.RESTException{Reason: module.RESTReasonThirdPartyShape, Note: "The shared application gateway consumes this JSON target contract."}},
}

type applicationHandler struct{ catalog *surfaces.Applications }
type applicationLifecycleHandler struct {
	catalog  *surfaces.Applications
	verifier authn.TokenVerifier
}

func ApplicationsModule(catalog *surfaces.Applications) module.Module {
	path, handler := rpc.NewApplicationCatalogServiceHandler(&applicationHandler{catalog: catalog}, connect.WithReadMaxBytes(16<<10))
	lifecyclePath, lifecycle := rpc.NewApplicationLifecycleServiceHandler(&applicationLifecycleHandler{catalog: catalog, verifier: authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{Audience: strings.TrimSpace(os.Getenv("VROOLI_AUTH_SCENARIO_AUDIENCE"))})}, connect.WithReadMaxBytes(16<<10))
	auth, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		auth = authn.Config{}
	}
	return module.Module{Name: "applications", Endpoints: ApplicationEndpoints, Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: discovery.ExternalHostMiddleware(handler)})
		connectx.RegisterServices(r, connectx.ServiceMount{Path: lifecyclePath, Handler: platformAccess(auth, lifecycle)})
		r.HandleFunc("/api/v1/applications/{scenario}/proxy-target", func(w http.ResponseWriter, req *http.Request) {
			value, err := catalog.ProxyTarget(req.Context(), mux.Vars(req)["scenario"])
			if err != nil {
				http.Error(w, "Application gateway unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(value)
		}).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/applications/{scenario}/icon", func(w http.ResponseWriter, req *http.Request) {
			if catalog.Branding == nil {
				http.NotFound(w, req)
				return
			}
			data, digest, err := catalog.Branding.Icon(req.Context(), mux.Vars(req)["scenario"])
			if err != nil {
				http.NotFound(w, req)
				return
			}
			etag := `"` + digest + `"`
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "private, max-age=300")
			w.Header().Set("ETag", etag)
			if req.Header.Get("If-None-Match") == etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			_, _ = w.Write(data)
		}).Methods(http.MethodGet)
	}}
}

// platformAccess admits whoever the platform admits to Portal itself: a proven
// caller keeps its own identity, anyone else gets the shared UI availability
// fallback (source ui_fail_open). Outside access is the tunnel's to decide.
func platformAccess(auth authn.Config, next http.Handler) http.Handler {
	fallback := authn.UIAvailabilityFallback(next)
	return authn.Middleware(auth)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if principal, ok := identity.PrincipalFromContext(r.Context()); ok && principal.IsVerified() {
			next.ServeHTTP(w, r)
			return
		}
		fallback.ServeHTTP(w, r)
	}))
}

// verified admits only a signed-in person who may act on the named app. The
// fallback identity is never enough here.
func (h *applicationLifecycleHandler) verified(ctx context.Context, header http.Header, operation, resource string) (context.Context, error) {
	unauthenticated := connect.NewError(connect.CodeUnauthenticated, errors.New("operator authentication required"))
	values := header.Values("Authorization")
	if len(values) != 1 || !strings.HasPrefix(values[0], "Bearer ") || len(values[0]) > 16384 || h.verifier == nil {
		return ctx, unauthenticated
	}
	token := strings.TrimPrefix(values[0], "Bearer ")
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return ctx, unauthenticated
	}
	principal, err := h.verifier.Verify(ctx, token)
	if err != nil || !principal.IsHuman() || principal.ExpiresAt.IsZero() || !principal.ExpiresAt.After(time.Now()) {
		return ctx, unauthenticated
	}
	ctx = identity.WithPrincipal(ctx, principal)
	if _, err := authn.RequireOperation(ctx, "vrooli:write", operation, resource); err != nil {
		return ctx, connect.NewError(connect.CodePermissionDenied, errors.New("operator lacks lifecycle authority"))
	}
	return ctx, nil
}

func (h *applicationLifecycleHandler) Act(ctx context.Context, req *connect.Request[wire.ApplicationLifecycleRequest]) (*connect.Response[wire.ApplicationLifecycleResponse], error) {
	action, authorization := "", ""
	switch req.Msg.Action {
	case wire.ApplicationLifecycleAction_APPLICATION_LIFECYCLE_ACTION_START:
		action = "start"
	case wire.ApplicationLifecycleAction_APPLICATION_LIFECYCLE_ACTION_RESTART:
		action = "restart"
	case wire.ApplicationLifecycleAction_APPLICATION_LIFECYCLE_ACTION_STOP:
		action = "stop"
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid application action"))
	}
	if action == "start" {
		if principal, ok := identity.PrincipalFromContext(ctx); !ok || !principal.IsVerified() || !principal.IsHuman() {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("opening apps is for people"))
		}
		// The library judges the person's own sign-in; Portal adds nothing.
		authorization = req.Header().Get("Authorization")
	} else {
		var err error
		if ctx, err = h.verified(ctx, req.Header(), "scenario."+action, req.Msg.Scenario); err != nil {
			return nil, err
		}
	}
	if h.catalog == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("application lifecycle unavailable"))
	}
	app, err := h.catalog.Act(ctx, req.Msg.Scenario, action, authorization)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New(err.Error()))
	}
	verified := action == "stop" && !app.Running() || action != "stop" && app.Running()
	outcome := "unverified"
	if verified {
		outcome = "completed"
	}
	response := connect.NewResponse(&wire.ApplicationLifecycleResponse{Application: applicationProto(app), Outcome: outcome, ObservedAt: timestamppb.Now()})
	response.Header().Set("Cache-Control", "no-store")
	return response, nil
}

func applicationProto(app surfaces.Application) *wire.Application {
	runtime := "stopped"
	if app.Running() {
		runtime = "running"
	}
	return &wire.Application{Scenario: app.Scenario, Label: app.Label, Description: app.Description, State: app.State, Mode: app.Mode, Eligibility: app.Eligibility, NeedsYou: app.NeedsYou, MemoryBytes: app.MemoryBytes, FromSite: app.FromSite, RuntimeState: runtime, TvQualification: "unverified", IconPath: app.IconPath}
}

func (h *applicationHandler) ListApplications(ctx context.Context, _ *connect.Request[wire.ListApplicationsRequest]) (*connect.Response[wire.ListApplicationsResponse], error) {
	list, err := h.catalog.Snapshot(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	response := &wire.ListApplicationsResponse{ObservedAt: timestamppb.New(time.Now().UTC()), Revision: list.Revision, Site: list.Site, Total: int32(len(list.Applications)), Unreadable: list.Unreadable}
	for _, app := range list.Applications {
		response.Applications = append(response.Applications, applicationProto(app))
	}
	answer := connect.NewResponse(response)
	answer.Header().Set("Cache-Control", "no-store")
	return answer, nil
}

func (h *applicationHandler) PlanApplication(ctx context.Context, req *connect.Request[wire.PlanApplicationRequest]) (*connect.Response[wire.PlanApplicationResponse], error) {
	plan, err := h.catalog.PlanPage(ctx, req.Msg.Scenario)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	answer := connect.NewResponse(&wire.PlanApplicationResponse{Page: plan.Page, Blocker: plan.Blocker, Revision: plan.Revision, PlanDigest: plan.PlanDigest})
	answer.Header().Set("Cache-Control", "no-store")
	return answer, nil
}

func (h *applicationHandler) ResolveApplication(ctx context.Context, req *connect.Request[wire.ResolveApplicationRequest]) (*connect.Response[wire.ResolveApplicationResponse], error) {
	route, err := h.catalog.ResolveRoute(ctx, req.Msg.Scenario, discovery.ExternalHostFromContext(ctx), req.Msg.InstanceVariant, req.Msg.UseGateway)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&wire.ResolveApplicationResponse{Application: applicationProto(route.Application), Url: route.URL, InstanceVariant: route.Variant, ShadowAvailable: route.ShadowAvailable, ObservedAt: timestamppb.New(time.Now().UTC())}), nil
}
