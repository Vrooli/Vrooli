package surfaces

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestDesktopSetupOnlyAcceptsIndependentLocalStudio(t *testing.T) {
	const path = Path + "/desktop/setup"
	const body = `{"confirmed":true}`
	native := control.New(registry.New())
	t.Cleanup(func() { require.NoError(t, native.QuiesceObservers(t.Context())) })
	var calls []bool
	svc := &service{native: native, desktopSetup: func(ctx context.Context, confirmed bool) desktophelper.EnrollmentStatus {
		calls = append(calls, confirmed)
		if confirmed {
			return desktophelper.EnrollmentStatus{State: "unavailable", Reason: "declined"}
		}
		return desktophelper.EnrollmentStatus{State: "eligible", Desktop: "kde"}
	}}
	router := mux.NewRouter()
	svc.module().Mount(router)
	handler := operator.Open(router)
	invoke := func(method, body string, change func(*http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:10001"
		r.RemoteAddr = "127.0.0.1:11111"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Sec-Fetch-Dest", "empty")
		r.Header.Set("X-Surface-Client", "studio")
		r.Header.Set("X-Forwarded-Host", "localhost:22222")
		r.Header.Set("X-Forwarded-For", "::ffff:127.0.0.1")
		if method == http.MethodPost {
			r.Header.Set("Origin", "http://localhost:22222")
		}
		if change != nil {
			change(r)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	check := invoke(http.MethodGet, "", nil)
	require.Equal(t, 200, check.Code, check.Body.String())
	require.JSONEq(t, `{"state":"eligible","desktop":"kde"}`, check.Body.String())
	require.NotEmpty(t, check.Header().Get("X-Surface-Scope"))
	start := invoke(http.MethodPost, body, nil)
	require.Equal(t, 200, start.Code, start.Body.String())
	require.JSONEq(t, `{"state":"unavailable","reason":"declined"}`, start.Body.String())
	require.Equal(t, []bool{false, true}, calls)
	remote := invoke(http.MethodGet, "", func(r *http.Request) { r.Host = "devices.example.org"; r.Header.Del("X-Forwarded-Host") })
	require.Equal(t, 200, remote.Code)
	require.JSONEq(t, `{"state":"unavailable","reason":"local"}`, remote.Body.String())
	for _, payload := range []string{`{}`, `{"confirmed":false}`, `{"confirmed":true,"path":"/tmp"}`, `{"confirmed":true,"operator_subject":"any"}`, `{"confirmed":true,"display":1}`, `{"confirmed":true,"command":"arbitrary"}`, body + body} {
		w := invoke("POST", payload, nil)
		require.Equal(t, 400, w.Code, w.Body.String())
	}
	require.Equal(t, 400, invoke("GET", body, nil).Code)
	for name, edit := range map[string]func(*http.Request){
		"missing peer":     func(r *http.Request) { r.Header.Del("X-Forwarded-For") },
		"proxy chain":      func(r *http.Request) { r.Header.Set("X-Forwarded-For", "127.0.0.1, 127.0.0.1") },
		"tunnel forwarded": func(r *http.Request) { r.Header.Set("X-Forwarded-For", "unknown") },
		"same-origin tunnel": func(r *http.Request) {
			r.Header.Set("X-Forwarded-Host", "access.example.org")
			r.Header.Set("Origin", "https://access.example.org")
		},
		"agent": func(r *http.Request) {
			*r = *r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorAgent, Verified: true, Subject: "test"}))
		},
		"account": func(r *http.Request) {
			*r = *r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Source: identity.SourceScenarioAuthenticator, Subject: "account", Scopes: []string{"device-control:write"}}))
		},
		"cross-site":            func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"bad origin":            func(r *http.Request) { r.Header.Set("Origin", "https://unrelated.invalid") },
		"no origin":             func(r *http.Request) { r.Header.Del("Origin") },
		"remote peer":           func(r *http.Request) { r.RemoteAddr = "192.0.2.1:8080" },
		"ambiguous proxy":       func(r *http.Request) { r.Header.Add("X-Forwarded-Host", "remote.invalid") },
		"remote via proxy":      func(r *http.Request) { r.Header.Set("X-Forwarded-For", "192.0.2.1") },
		"tunnel":                func(r *http.Request) { r.Header.Set("Cf-Connecting-IP", "192.0.2.1") },
		"browserless":           func(r *http.Request) { r.Header.Del("Sec-Fetch-Dest") },
		"authorization":         func(r *http.Request) { r.Header.Set("Authorization", "Bearer fixture") },
		"claimed local session": func(r *http.Request) { r.Header.Set("X-Vrooli-Local-Session", "fixture") },
		"test route":            func(r *http.Request) { *r = *r.WithContext(coredb.WithTestMode(r.Context())) },
	} {
		t.Run(name, func(t *testing.T) { w := invoke("POST", body, edit); require.Equal(t, 403, w.Code, w.Body.String()) })
	}
	require.Equal(t, 400, invoke("POST", body, func(r *http.Request) { r.URL.RawQuery = "target=elsewhere" }).Code)
	require.Equal(t, []bool{false, true}, calls, "no rejected caller may inspect a login or prompt the user")
}
