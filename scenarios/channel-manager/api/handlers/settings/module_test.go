package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	credential "github.com/vrooli/vrooli/packages/credentialclient-go"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	service "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

func TestHubScopesArePinnedAndRecipientRefusalsSurvive(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/notifications/preferences" || r.Header.Get("Authorization") != "Bearer owner" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected request headers or path")
		}
		if r.Method == "GET" {
			if r.URL.RawQuery != "source_scenario=channel-manager" {
				t.Errorf("unexpected query %s", r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"preferences":[{"source_scenario":"channel-manager","category":"review","enabled":false},{"source_scenario":"other","category":"review","enabled":true},{"source_scenario":"channel-manager","category":"review","scope_key":"private","enabled":true}]}`)
			return
		}
		var p preference
		if !read(r.Body, &p) || p.Source != source || p.Category != "review" {
			t.Errorf("bad input")
		}
		http.Error(w, "private upstream diagnostic", 403)
	}))
	defer upstream.Close()
	h := handler{client: upstream.Client(), resolve: func(_ context.Context, slug string) (string, error) {
		require.Equal(t, "notification-hub", slug)
		return upstream.URL, nil
	}}
	call := func(method, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(method, prefix+"alerts?source_scenario=other", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer owner")
		r.Header.Set("Cookie", "private")
		h.serve(rec, r)
		return rec
	}
	get := call("GET", "")
	require.Equal(t, 200, get.Code)
	require.Equal(t, "private, no-store", get.Header().Get("Cache-Control"))
	var list struct{ Preferences []preference }
	require.NoError(t, json.Unmarshal(get.Body.Bytes(), &list))
	require.Len(t, list.Preferences, 1)
	require.False(t, *list.Preferences[0].Enabled)
	for _, field := range []string{`"scope_key":"other"`, `"source_scenario":"other"`, `"category":"unlisted"`} {
		require.Equal(t, 400, call("PUT", `{"category":"review","enabled":true,"min_urgency":"normal",`+field+`}`).Code)
	}
	put := call("PUT", `{"category":"review","enabled":true,"min_urgency":"normal"}`)
	require.Equal(t, 403, put.Code)
	require.NotContains(t, put.Body.String(), "private upstream")
}

type catalog struct {
	service.UnimplementedPricingServiceHandler
}

func (catalog) GetPricing(context.Context, *connect.Request[lpbs.GetPricingRequest]) (*connect.Response[lpbs.GetPricingResponse], error) {
	return connect.NewResponse(&lpbs.GetPricingResponse{Pricing: &shared.PricingOverview{Bundle: &shared.Bundle{DisplayCreditsMultiplier: 0.001, DisplayCreditsLabel: "credits"}}}), nil
}
func TestBillingProjectsOnlySelectedAccountAndVerifiedReceipts(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(service.NewPricingServiceHandler(catalog{}))
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Error("missing session")
		}
		switch r.URL.Path {
		case "/api/v1/business-accounts":
			fmt.Fprint(w, `{"accounts":[{"id":"a","display_name":"Studio","role":"member","billing_email":"private"},{"id":"b","role":"owner"}]}`)
		case "/api/v1/usage/business-account-summary":
			fmt.Fprint(w, `{"business_account_id":"a","wallet":{"available":2500,"livemode":true},"secret":"private"}`)
		case "/api/v1/usage/business-accounts/hold-1/browser-receipt":
			fmt.Fprint(w, `{"business_account_id":"a","reservation_id":"hold-1","credits_charged":100,"secret":"private"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	upstream := httptest.NewServer(mux)
	defer upstream.Close()
	b := billing{session: &credential.ConsumerSessionResolver{LPBSBaseURL: upstream.URL, HTTPClient: upstream.Client()}}
	call := func(query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		b.summary(rec, httptest.NewRequest("GET", prefix+"billing?account="+query, nil), "token")
		require.NotContains(t, rec.Body.String(), "private")
		return rec
	}
	good := call("a")
	require.Equal(t, 200, good.Code)
	require.Contains(t, good.Body.String(), `"multiplier":0.001`)
	require.Contains(t, good.Body.String(), `"available":2500`)
	require.Equal(t, 403, call("unknown").Code)
	require.Equal(t, 503, call("b").Code)
	require.Equal(t, 404, call("b&receipt=hold-1").Code)
	require.Equal(t, 404, call("a&receipt=../").Code)
	require.Contains(t, call("a&receipt=hold-1").Body.String(), `"credits_charged":100`)
}

func TestSettingsRejectUnverifiedBillingAndCrossOriginBrowser(t *testing.T) {
	h := handler{}
	for _, path := range []string{"billing", "signin", "alerts", "integration"} {
		r := httptest.NewRequest("GET", prefix+path, nil)
		r.Header.Set("Origin", "https://outside.example")
		rec := httptest.NewRecorder()
		h.serve(rec, r)
		require.Equal(t, 403, rec.Code)
	}
	rec := httptest.NewRecorder()
	h.serve(rec, httptest.NewRequest("GET", prefix+"billing", nil))
	require.Equal(t, 403, rec.Code)
}

func TestIntegrationOnlyProbesKnownAppsAndNeverForwardsCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected health probe")
		}
		fmt.Fprint(w, `{"status":"healthy","readiness":true}`)
	}))
	defer server.Close()
	h := handler{client: server.Client(), resolve: func(_ context.Context, slug string) (string, error) {
		require.Equal(t, "prose-studio", slug)
		return server.URL, nil
	}, ownerURL: func(*http.Request) func(context.Context, string) (string, error) {
		return func(context.Context, string) (string, error) { return "https://studio.example", nil }
	}}
	call := func(name string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", prefix+"integration?name="+name, nil)
		r.Header.Set("Authorization", "Bearer private")
		rec := httptest.NewRecorder()
		h.serve(rec, r)
		return rec
	}
	require.Equal(t, 400, call("https://other.example").Code)
	require.JSONEq(t, `{"ready":true,"url":"https://studio.example"}`, call("Prose%20Studio").Body.String())
}

type fakeStore struct {
	credential.Client
	token string
}

func (s *fakeStore) Status(context.Context, string, string) (credential.CredentialStatus, error) {
	return credential.CredentialStatus{Configured: s.token != ""}, nil
}
func (s *fakeStore) Provision(_ context.Context, in credential.ProvisionRequest) (credential.ProvisionResponse, error) {
	s.token = in.Value
	return credential.ProvisionResponse{}, nil
}
func TestDeviceApprovalStaysBoundToOperatorAndNeverExposesTokens(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/device":
			fmt.Fprint(w, `{"device_code":"private","user_code":"PUBLIC","expires_in":300,"interval":0}`)
		case "/api/v1/auth/device/token":
			var body map[string]string
			if !read(r.Body, &body) || body["device_code"] != "private" {
				t.Error("incorrect device code")
			}
			fmt.Fprint(w, `{"refresh_token":"private-token"}`)
		default:
			t.Error("unexpected endpoint")
		}
	}))
	defer upstream.Close()
	store := &fakeStore{}
	b := billing{session: &credential.ConsumerSessionResolver{Credentials: store, HTTPClient: upstream.Client(), LPBSBaseURL: upstream.URL}}
	call := func(owner, action string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		b.signin(rec, httptest.NewRequest("POST", prefix+"signin", strings.NewReader(`{"action":"`+action+`","code":"PUBLIC"}`)), owner)
		require.NotContains(t, rec.Body.String(), "private")
		return rec
	}
	require.Contains(t, call("first", "begin").Body.String(), "PUBLIC")
	require.Equal(t, 409, call("second", "check").Code)
	require.Empty(t, store.token)
	require.Equal(t, 200, call("first", "check").Code)
	require.Equal(t, "private-token", store.token)
	require.Equal(t, 409, call("first", "check").Code)
	require.Equal(t, 409, call("first", "begin").Code)
}

func TestPreferencesKeepBrowserAndBusinessDataOutOfCampaigns(t *testing.T) {
	require.NoError(t, ValidatePreferences([]byte(`{"prefs":{"name":"Casey","zone":"UTC","theme":"Dark","apps":{"Asset Studio":true},"deliverAlerts":false}}`)))
	for _, field := range []string{`"apps":null`, `"name":null`, `"apps":{"Vrooli Mail":true}`, `"apps":{"Unknown":true}`, `"photo":"data:image/png"`, `"wallets":[]`, `"theme":"other"`, `"colour":8`} {
		require.Error(t, ValidatePreferences([]byte(`{"prefs":{`+field+`}}`)))
	}
}

func TestHubCredentialsStayOnDiscoveredLocalOrigin(t *testing.T) {
	for _, base := range []string{"http://127.0.0.1:9000", "https://[::1]:5555/", "http://localhost:8000"} {
		require.True(t, hubOrigin(base), base)
	}
	for _, base := range []string{"https://example.invalid:1234", "http://127.0.0.1:8000@elsewhere.invalid:9000", "http://user@127.0.0.1:1234", "ftp://localhost:8000", "http://localhost:8000/path", "http://localhost:8000?", "http://localhost:8000#", "http://localhost", "http://localhost:65536", "http://169.254.169.254:80"} {
		h := handler{resolve: func(context.Context, string) (string, error) { return base, nil }}
		require.Equal(t, 503, mountedCall(h, "GET", "alerts", nil).Code, base)
	}
}

func TestBillingPinsUsageAndReceiptDestinations(t *testing.T) {
	for _, base := range []string{"https://example.invalid/api", "https://example.invalid#", "https://example.invalid?next=/", "http://example.invalid", "https://a@b.invalid"} {
		t.Setenv("LPBS_URL", base)
		require.Nil(t, newBilling(nil), base)
	}
	const accountID = "//elsewhere.invalid/?extra=1&other=true#"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/usage/business-accounts/hold-2/browser-receipt" || len(r.URL.Query()) != 1 || r.URL.Query().Get("business_account_id") != accountID {
			t.Errorf("unexpected usage request %s", r.URL)
		}
		fmt.Fprint(w, "{}")
	}))
	defer upstream.Close()
	b := billing{session: &credential.ConsumerSessionResolver{LPBSBaseURL: upstream.URL, HTTPClient: upstream.Client()}}
	for _, reservation := range []string{"../hold", "hold?key=test", "hold#", "hold%2fnext", "//elsewhere.invalid"} {
		require.False(t, b.get(t.Context(), "token", accountID, reservation, &receipt{}))
	}
	require.True(t, b.get(t.Context(), "token", accountID, "hold-2", &receipt{}))
}
