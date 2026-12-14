package main

import (
	"connectrpc.com/connect"
	"context"
	configv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config"
	configconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
	exposurev1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
	routesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes"
	routesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes/routes_v1connect"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vrooli/api-core/identity"
)

func TestPhoneAccessRequiresVerifiedLocalHumanBeforeEnable(t *testing.T) {
	request := httptest.NewRequest("POST", "/api/v1/phone-access", nil)
	request.RemoteAddr = "127.0.0.1:1234"
	if _, ok := phoneAccessAuthorization(request); ok {
		t.Fatal("unauthenticated local request accepted")
	}
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{Kind: identity.ActorService, Subject: "svc", Verified: true}))
	if _, ok := phoneAccessAuthorization(request); ok {
		t.Fatal("verified service principal accepted")
	}
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true}))
	subject, ok := phoneAccessAuthorization(request)
	if !ok || subject != "operator" {
		t.Fatalf("verified local human rejected: subject=%q ok=%t", subject, ok)
	}
	for _, header := range []string{"Forwarded", "X-Forwarded-For", "CF-Connecting-IP", "Origin"} {
		request.Header.Set(header, "https://remote.example")
		if _, ok := phoneAccessAuthorization(request); ok {
			t.Fatalf("accepted remote %s", header)
		}
		request.Header.Del(header)
	}
	request.RemoteAddr = "192.0.2.8:1234"
	if _, ok := phoneAccessAuthorization(request); ok {
		t.Fatal("non-local request accepted")
	}
}

type phoneBroker struct {
	routesconnect.RoutesServiceClient
	saved *routesv1.Route
	exposureconnect.ExposureServiceClient
	configconnect.ConfigServiceClient
	protected bool
	lease     *exposurev1.Lease
}

func (b *phoneBroker) GetAuthenticationBinding(_ context.Context, r *connect.Request[configv1.GetAuthenticationBindingRequest]) (*connect.Response[configv1.GetAuthenticationBindingResponse], error) {
	res := &configv1.GetAuthenticationBindingResponse{}
	if b.protected && r.Msg.Scenario == "web-console" {
		res.Binding = &configv1.AuthenticationBinding{TeamDomain: "https://team.example", Audience: "console"}
	}
	return connect.NewResponse(res), nil
}
func (b *phoneBroker) IsExposed(_ context.Context, _ *connect.Request[exposurev1.IsExposedRequest]) (*connect.Response[exposurev1.IsExposedResponse], error) {
	return connect.NewResponse(&exposurev1.IsExposedResponse{Exposed: b.lease != nil, PublicUrl: "https://console.example"}), nil
}
func (b *phoneBroker) Expose(_ context.Context, r *connect.Request[exposurev1.ExposeRequest]) (*connect.Response[exposurev1.ExposeResponse], error) {
	if r.Msg.TtlSeconds != 3600 || r.Msg.Scenario != "web-console" {
		panic("unexpected grant")
	}
	b.lease = &exposurev1.Lease{Id: "own", Scenario: r.Msg.Scenario, RequestedBy: r.Msg.RequestedBy}
	return connect.NewResponse(&exposurev1.ExposeResponse{Lease: b.lease, PublicUrl: "https://console.example"}), nil
}
func (b *phoneBroker) ListLeases(_ context.Context, r *connect.Request[exposurev1.ListLeasesRequest]) (*connect.Response[exposurev1.ListLeasesResponse], error) {
	if r.Msg.Status != exposurev1.LeaseStatus_LEASE_STATUS_ACTIVE {
		panic("expected active lease filter")
	}
	res := &exposurev1.ListLeasesResponse{}
	if b.lease != nil {
		res.Leases = []*exposurev1.Lease{b.lease}
	}
	return connect.NewResponse(res), nil
}
func (b *phoneBroker) RevokeLease(_ context.Context, r *connect.Request[exposurev1.RevokeLeaseRequest]) (*connect.Response[exposurev1.RevokeLeaseResponse], error) {
	if b.lease == nil || b.lease.Id != r.Msg.LeaseId {
		panic("invalid revoke")
	}
	b.lease = nil
	return connect.NewResponse(&exposurev1.RevokeLeaseResponse{}), nil
}

func TestPhoneAccessJourney(t *testing.T) {
	b := &phoneBroker{}
	call := func(subject, body string, want int) string {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		w := httptest.NewRecorder()
		servePhoneAccess(w, httptest.NewRequest(method, "/api/v1/phone-access", strings.NewReader(body)), subject, "http://localhost:1234", b, b, b, func(context.Context) (int, error) { return 21233, nil })
		if w.Code != want {
			t.Fatalf("got %d %s, want %d", w.Code, w.Body.String(), want)
		}
		return w.Body.String()
	}
	const enable = `{"action":"enable"}`
	const disable = `{"action":"disable","leaseId":"own"}`
	call("owner", `{"action":"register","domain":"https://example.com/admin"}`, 400)
	call("owner", `{"action":"register","domain":"Example.com"}`, 200)
	if b.saved == nil || b.saved.Enabled || b.saved.LocalPort != 21233 || b.saved.Domain != "example.com" || b.lease != nil {
		t.Fatal("address must be saved inactive on the discovered UI port")
	}
	call("owner", `{"action":"register","domain":"other.example"}`, 409)
	call("owner", enable, 412)
	if b.lease != nil {
		t.Fatal("unprotected exposure")
	}
	b.protected = true
	call("owner", enable, 200)
	call("owner", enable, 409)
	if !strings.Contains(call("owner", "", 200), `"leaseId":"own"`) {
		t.Fatal("owner lost lease")
	}
	if strings.Contains(call("other", "", 200), "leaseId") {
		t.Fatal("other saw lease")
	}
	call("other", disable, 404)
	b.protected = false
	call("owner", disable, 200)
	if b.lease != nil {
		t.Fatal("access still active")
	}
}
func (b *phoneBroker) ListRoutes(context.Context, *connect.Request[routesv1.ListRoutesRequest]) (*connect.Response[routesv1.ListRoutesResponse], error) {
	res := &routesv1.ListRoutesResponse{}
	if b.saved != nil {
		res.Routes = []*routesv1.Route{b.saved}
	}
	return connect.NewResponse(res), nil
}
func (b *phoneBroker) CreateRoute(_ context.Context, req *connect.Request[routesv1.CreateRouteRequest]) (*connect.Response[routesv1.CreateRouteResponse], error) {
	r := req.Msg
	if r.Enabled == nil || *r.Enabled || r.Tier != routesv1.Tier_TIER_LEASED || r.Scenario != "web-console" {
		panic("unsafe phone route")
	}
	b.saved = &routesv1.Route{Scenario: r.Scenario, Domain: r.Domain, LocalPort: r.LocalPort, Enabled: *r.Enabled, PublicUrl: "https://web-console." + r.Domain}
	return connect.NewResponse(&routesv1.CreateRouteResponse{Route: b.saved}), nil
}
