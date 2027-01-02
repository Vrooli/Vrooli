package settings

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers/computers_v1connect"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
)

type relayFixtureProvider struct{ source identity.AuthSource }

func (p relayFixtureProvider) Source() identity.AuthSource { return p.source }

func (p relayFixtureProvider) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	expires := time.Now().Add(time.Hour)
	if p.source == identity.SourceScenarioAuthenticator {
		switch strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") {
		case "owner":
			return identity.Principal{
				Kind: identity.ActorHuman, Verified: true, Subject: "owner", Source: p.source,
				Roles: []string{"owner"}, AuthenticationMethods: []string{"pwd"}, ExpiresAt: expires,
			}, nil
		case "reader":
			return identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "reader", Source: p.source, ExpiresAt: expires}, nil
		}
	}
	if p.source == identity.SourceCloudflareAccess {
		var scopes []string
		switch r.Header.Get("Cf-Access-Jwt-Assertion") {
		case "cf-prose":
			scopes = []string{"prose-studio:read"}
		case "cf-compute":
			scopes = []string{"prose-studio:read", "compute-manager:read"}
		}
		if len(scopes) > 0 {
			return identity.Principal{
				Kind: identity.ActorHuman, Verified: true, Subject: "bound", CanonicalSubject: "bound",
				Source: p.source, Scopes: scopes, ExpiresAt: expires,
			}, nil
		}
	}
	return identity.Principal{}, identity.NewFailure(identity.FailureMissing, p.source)
}

// The same-origin relay forwards only the owner's own proof for the listed
// read and pairing procedures, enforces the target capability, and leaves
// paid applies, task planning and uploads unreachable even for the owner.
func TestCommerceRelayScopesAndPaidPathsDisabled(t *testing.T) {
	s := setup(t)
	s.auth = authn.Config{Providers: []authn.Provider{
		relayFixtureProvider{identity.SourceScenarioAuthenticator},
		relayFixtureProvider{identity.SourceCloudflareAccess},
	}}
	var got struct {
		path, auth, cf, local, body string
	}
	calls := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		got = struct{ path, auth, cf, local, body string }{r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Cf-Access-Jwt-Assertion"), r.Header.Get("X-Vrooli-Local-Session"), string(body)}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer target.Close()
	relay := s.relay(func(context.Context, string) (string, error) { return target.URL, nil })
	for _, route := range relay.Routes {
		if route.Free {
			t.Fatalf("cost-bearing route is free to change: %+v", route)
		}
		if route.Look && route.Capability != route.Target+":read" {
			t.Fatalf("look route has wrong capability: %+v", route)
		}
		if !route.Look && (route.Capability != "vrooli-bridge:write" || route.Target != "vrooli-bridge") {
			t.Fatalf("write route has wrong capability: %+v", route)
		}
	}

	listComputers := computersconnect.ComputersServiceListComputersProcedure
	listOffers := rentalconnect.RentalServiceListOffersProcedure
	issuePairing := pairingconnect.PairingServiceIssuePairingCodeProcedure
	applyChange := rentalconnect.RentalServiceApplyChangeProcedure
	planTask := "/vrooli.system_monitor.v1.tasks.TaskService/PlanTask"
	for _, tc := range []struct {
		name, method, path string
		header             map[string]string
		wantStatus         int
		wantReach          bool
		wantAuth, wantCF   string
	}{
		{"local look", "POST", listComputers, nil, 200, true, "", ""},
		{"local offer review", "POST", listOffers, nil, 200, true, "", ""},
		{"cross-site look", "POST", listComputers, map[string]string{"Sec-Fetch-Site": "cross-site"}, 401, false, "", ""},
		{"forwarded look", "POST", listComputers, map[string]string{"X-Forwarded-For": "203.0.113.9"}, 401, false, "", ""},
		{"agent look", "POST", listComputers, map[string]string{"X-Agent-Identity-Token": "agent"}, 401, false, "", ""},
		{"signed-in non-owner look", "POST", listComputers, map[string]string{"Authorization": "Bearer reader"}, 401, false, "", ""},
		{"owner look forwards bearer", "POST", listComputers, map[string]string{"Authorization": "Bearer owner"}, 200, true, "Bearer owner", ""},
		{"app scope sends no target proof", "POST", listComputers, map[string]string{"Cf-Access-Jwt-Assertion": "cf-prose"}, 200, true, "", ""},
		{"bound account with compute read", "POST", listComputers, map[string]string{"Cf-Access-Jwt-Assertion": "cf-compute"}, 200, true, "", "cf-compute"},
		{"pairing needs proof", "POST", issuePairing, nil, 401, false, "", ""},
		{"signed-in non-owner cannot pair", "POST", issuePairing, map[string]string{"Authorization": "Bearer reader"}, 403, false, "", ""},
		{"agent cannot pair", "POST", issuePairing, map[string]string{"Authorization": "Bearer owner", "X-Agent-Identity-Token": "agent"}, 401, false, "", ""},
		{"owner pairs", "POST", issuePairing, map[string]string{"Authorization": "Bearer owner"}, 200, true, "Bearer owner", ""},
		{"paid apply unlisted", "POST", applyChange, map[string]string{"Authorization": "Bearer owner"}, 404, false, "", ""},
		{"task planning unlisted", "POST", planTask, map[string]string{"Authorization": "Bearer owner"}, 404, false, "", ""},
		{"blob upload unlisted", "POST", "/v1/blobs/example", map[string]string{"Authorization": "Bearer owner"}, 404, false, "", ""},
		{"query cannot select target", "POST", listComputers + "?target=evil", map[string]string{"Authorization": "Bearer owner"}, 404, false, "", ""},
		{"get cannot relay", "GET", listComputers, map[string]string{"Authorization": "Bearer owner"}, 404, false, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := calls
			got = struct{ path, auth, cf, local, body string }{}
			req := httptest.NewRequest(tc.method, "http://localhost"+tc.path, strings.NewReader(`{"id":"one"}`))
			req.RemoteAddr = "127.0.0.1:5555"
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			for key, value := range tc.header {
				if key == "Sec-Fetch-Site" {
					req.Header.Set(key, value)
				} else {
					req.Header.Set(key, value)
				}
			}
			res := httptest.NewRecorder()
			relay.ServeHTTP(res, req)
			if res.Code != tc.wantStatus || (calls > before) != tc.wantReach {
				t.Fatalf("status=%d reached=%v body=%s", res.Code, calls > before, res.Body)
			}
			if !tc.wantReach {
				return
			}
			if got.path != tc.path || got.body != `{"id":"one"}` || got.auth != tc.wantAuth || got.cf != tc.wantCF || got.local != "" {
				t.Fatalf("forwarded path=%q auth=%q cf=%q local=%q body=%q", got.path, got.auth, got.cf, got.local, got.body)
			}
		})
	}
}
