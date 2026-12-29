package main

import (
	"connectrpc.com/connect"
	"context"
	"encoding/json"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access/access_v1connect"
	configv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config"
	configconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
	exposurev1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
	routesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes"
	routesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes/routes_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
)

func TestPhoneAccessRequiresVerifiedLocalHumanBeforeEnable(t *testing.T) {
	request := httptest.NewRequest("POST", "/api/v1/phone-access", nil)
	request.RemoteAddr = "127.0.0.1:1234"
	if _, ok := localOperator(request); ok {
		t.Fatal("unauthenticated local request accepted")
	}
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{Kind: identity.ActorService, Subject: "svc", Verified: true}))
	if _, ok := localOperator(request); ok {
		t.Fatal("verified service principal accepted")
	}
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true}))
	subject, ok := localOperator(request)
	if !ok || subject != "operator" {
		t.Fatalf("verified local human rejected: subject=%q ok=%t", subject, ok)
	}
	for _, header := range []string{"Forwarded", "X-Forwarded-For", "CF-Connecting-IP", "Origin"} {
		request.Header.Set(header, "https://remote.example")
		if _, ok := localOperator(request); ok {
			t.Fatalf("accepted remote %s", header)
		}
		request.Header.Del(header)
	}
	request.RemoteAddr = "192.0.2.8:1234"
	if _, ok := localOperator(request); ok {
		t.Fatal("non-local request accepted")
	}
}

type phoneBroker struct {
	routesconnect.RoutesServiceClient
	saved *routesv1.Route
	exposureconnect.ExposureServiceClient
	configconnect.ConfigServiceClient
	accessconnect.AccessServiceClient
	failedRevoke bool
	unsafe       bool
	protected    bool
	lease        *exposurev1.Lease
}

func (b *phoneBroker) GetAuthenticationBinding(_ context.Context, r *connect.Request[configv1.GetAuthenticationBindingRequest]) (*connect.Response[configv1.GetAuthenticationBindingResponse], error) {
	res := &configv1.GetAuthenticationBindingResponse{}
	if b.protected && r.Msg.Scenario == "web-console" {
		res.Binding = &configv1.AuthenticationBinding{TeamDomain: "https://team.example", Audience: "console"}
	}
	return connect.NewResponse(res), nil
}
func (b *phoneBroker) IsExposed(_ context.Context, _ *connect.Request[exposurev1.IsExposedRequest]) (*connect.Response[exposurev1.IsExposedResponse], error) {
	return connect.NewResponse(&exposurev1.IsExposedResponse{Exposed: b.lease != nil, PublicUrl: b.saved.GetPublicUrl()}), nil
}
func (b *phoneBroker) Expose(_ context.Context, r *connect.Request[exposurev1.ExposeRequest]) (*connect.Response[exposurev1.ExposeResponse], error) {
	if r.Msg.TtlSeconds != 3600 || r.Msg.Scenario != "web-console" {
		panic("unexpected grant")
	}
	b.saved.Enabled = true
	b.saved.LeaseId = "own"
	b.lease = &exposurev1.Lease{Status: exposurev1.LeaseStatus_LEASE_STATUS_ACTIVE, ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)), Id: "own", Scenario: r.Msg.Scenario, RequestedBy: r.Msg.RequestedBy}
	return connect.NewResponse(&exposurev1.ExposeResponse{Lease: b.lease, PublicUrl: b.saved.GetPublicUrl()}), nil
}
func (b *phoneBroker) ListLeases(_ context.Context, r *connect.Request[exposurev1.ListLeasesRequest]) (*connect.Response[exposurev1.ListLeasesResponse], error) {
	if r.Msg.Status != exposurev1.LeaseStatus_LEASE_STATUS_UNSPECIFIED {
		panic("need both active and closing leases")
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
	if b.failedRevoke {
		return connect.NewResponse(&exposurev1.RevokeLeaseResponse{}), nil
	}
	b.saved.Enabled = false
	b.lease = nil
	return connect.NewResponse(&exposurev1.RevokeLeaseResponse{Retracted: true}), nil
}

func (b *phoneBroker) ExtendLease(_ context.Context, r *connect.Request[exposurev1.ExtendLeaseRequest]) (*connect.Response[exposurev1.ExtendLeaseResponse], error) {
	if b.lease == nil || r.Msg.LeaseId != b.lease.Id || !r.Msg.UntilStopped || r.Msg.TtlSeconds != 0 || r.Msg.ExpiresAt != nil {
		panic("invalid edit")
	}
	b.lease.UntilStopped = true
	b.lease.ExpiresAt = nil
	return connect.NewResponse(&exposurev1.ExtendLeaseResponse{Lease: b.lease}), nil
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
		(&Server{}).servePhoneAccess(w, httptest.NewRequest(method, "/api/v1/phone-access", strings.NewReader(body)), subject, "http://localhost:1234", b, b, b, b, func(context.Context) (int, error) { return 21233, nil })
		if w.Code != want {
			t.Fatalf("got %d %s, want %d", w.Code, w.Body.String(), want)
		}
		return w.Body.String()
	}
	enable := `{"action":"enable"}`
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
	b.unsafe = true
	call("owner", enable, 412)
	b.unsafe = false
	var state phoneAccessResponse
	if err := json.Unmarshal([]byte(call("owner", "", 200)), &state); err != nil || state.Review == "" {
		t.Fatal("missing review")
	}
	enable = `{"action":"enable","hours":1,"review":"` + state.Review + `"}`
	call("owner", strings.Replace(enable, `"hours":1`, `"hours":8,"untilStopped":true`, 1), 400)
	b.saved.LocalPort++
	call("owner", enable, 412)
	b.saved.LocalPort--

	call("owner", enable, 204)
	call("owner", enable, 409)
	if !strings.Contains(call("owner", "", 200), `"leaseId":"own"`) {
		t.Fatal("owner lost lease")
	}
	if strings.Contains(call("other", "", 200), "leaseId") {
		t.Fatal("other saw lease")
	}
	call("other", disable, 404)
	edit := `{"action":"edit","leaseId":"own","untilStopped":true,"review":"` + state.Review + `"}`
	call("other", edit, 404)
	call("owner", edit, 204)
	if !strings.Contains(call("owner", "", 200), `"untilStopped":true`) {
		t.Fatal("missing open-ended duration")
	}

	if !strings.Contains(call("owner", "", 200), `"publicUrl":"https://web-console.example.com"`) {
		t.Fatal("verified address withheld")
	}
	b.unsafe = true
	if strings.Contains(call("owner", "", 200), `"publicUrl":"https`) {
		t.Fatal("unsafe address shared")
	}
	b.lease.Status = exposurev1.LeaseStatus_LEASE_STATUS_CLOSING
	if !strings.Contains(call("owner", "", 200), `"cleanupPending":true`) {
		t.Fatal("pending cleanup hidden")
	}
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
	b.saved = &routesv1.Route{Source: r.Source, Subdomain: r.Subdomain, Tier: r.Tier, Scenario: r.Scenario, Domain: r.Domain, LocalPort: r.LocalPort, Enabled: *r.Enabled, PublicUrl: "https://web-console." + r.Domain}
	return connect.NewResponse(&routesv1.CreateRouteResponse{Route: b.saved}), nil
}

func (b *phoneBroker) AuditAccess(context.Context, *connect.Request[accessv1.AuditAccessRequest]) (*connect.Response[accessv1.AuditAccessResponse], error) {
	const asks = accessv1.SignInState_SIGN_IN_STATE_ASKS
	f := &accessv1.AddressFinding{Scenario: "web-console", Hostname: "web-console.example.com", InManifest: true, Published: b.saved.Enabled, State: asks, Setup: &accessv1.SetupSignal{State: asks, Application: &accessv1.AccessApplication{Policies: []string{"Allow owner@example.com"}}}, Outside: &accessv1.OutsideSignal{State: asks}}
	if b.unsafe {
		f.State = accessv1.SignInState_SIGN_IN_STATE_OPEN
	}
	return connect.NewResponse(&accessv1.AuditAccessResponse{Findings: []*accessv1.AddressFinding{f}}), nil
}

func (b *phoneBroker) UpdateRoute(_ context.Context, req *connect.Request[routesv1.UpdateRouteRequest]) (*connect.Response[routesv1.UpdateRouteResponse], error) {
	r := req.Msg
	if r.Id != b.saved.Id || r.ExpectedUpdatedAt == nil || !r.ExpectedUpdatedAt.AsTime().Equal(b.saved.UpdatedAt.AsTime()) || r.Enabled != nil || r.Domain != "" || r.LocalPort != 21233 {
		panic("unsafe route repair")
	}
	b.saved.LocalPort = r.LocalPort
	return connect.NewResponse(&routesv1.UpdateRouteResponse{Route: b.saved}), nil
}

func TestPhoneDesktopPortReview(t *testing.T) {
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	b := &phoneBroker{saved: &routesv1.Route{Id: "phone", UpdatedAt: timestamppb.Now(), Scenario: "web-console", Subdomain: "web-console", Domain: "example.com", PublicUrl: "https://web-console.example.com", LocalPort: 21232, Tier: routesv1.Tier_TIER_LEASED, Source: routesv1.RouteSource_ROUTE_SOURCE_SCENARIO}}
	port := 21233
	call := func(owner, review string, want int) phoneAccessResponse {
		t.Helper()
		method, body := "GET", ""
		if review != "" {
			method = "POST"
			body = `{"action":"repair","review":"` + review + `"}`
		}
		w := httptest.NewRecorder()
		(&Server{}).servePhoneAccess(w, httptest.NewRequest(method, "/api/v1/phone-access", strings.NewReader(body)), owner, "", b, b, b, b, func(context.Context) (int, error) { return port, nil })
		if w.Code != want {
			t.Fatalf("got %d want %d: %s", w.Code, want, w.Body.String())
		}
		var result phoneAccessResponse
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	state := call("owner", "", 200)
	if state.PortChange == nil || state.PortChange.Saved != 21232 || state.PortChange.Current != 21233 || state.Protected || state.PublicURL != "" {
		t.Fatal("expected inactive port review")
	}
	proof := state.PortChange.Review
	call("other", proof, 409)
	port++
	call("owner", proof, 409)
	port--
	b.saved.LeaseId = "other"
	call("owner", proof, 409)
	b.saved.LeaseId = ""
	b.saved.UpdatedAt = timestamppb.New(b.saved.UpdatedAt.AsTime().Add(time.Nanosecond))
	call("owner", proof, 409)
	call("owner", call("owner", "", 200).PortChange.Review, 204)
	if b.saved.LocalPort != 21233 || b.saved.Enabled || b.lease != nil || call("owner", "", 200).PortChange != nil {
		t.Fatal("repair must only update the disabled address")
	}
	call("owner", proof, 409)
}
