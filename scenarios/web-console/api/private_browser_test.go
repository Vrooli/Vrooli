package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"
)

const fixtureNativeToken = "private-native-browser-fixture"
const fixtureNativeOrigin = "http://localhost:36233"

func privateBrowserRouter(launches *privateBrowserLaunches, config authn.Config) http.Handler {
	router := mux.NewRouter()
	launches.mount(router)
	return authn.Middleware(config)(webConsoleUIAvailabilityFallback(router))
}

func privateBrowserRequest(path, token, origin, fetchSite string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, nil)
	r.RemoteAddr = "127.0.0.1:12345"
	r.Host = "127.0.0.1:5000"
	r.Header.Set("X-Forwarded-Host", "localhost:36233")
	r.Header.Set("Sec-Fetch-Site", fetchSite)
	r.Header.Set("Origin", origin)
	if token != "" {
		r.Header.Set("X-Vrooli-Local-Session", token)
	}
	return r
}

func TestPrivateBrowserLaunchRequiresVerifiedDesktopOrigin(t *testing.T) {
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("UI_PORT", "36233")
	manager := &privateBrowserLaunches{quiesced: true}
	path := "/api/v1/private-browser/source-ledger"
	provider := authn.NewPersonalLocalProviderWithSessionToken(fixtureNativeToken)
	handler := privateBrowserRouter(manager, authn.Config{Providers: []authn.Provider{provider}})
	for _, tc := range []struct {
		name, token, origin, site, remote, forwarded string
		want                                         int
	}{
		{name: "native authenticated", token: fixtureNativeToken, origin: fixtureNativeOrigin, site: "same-origin", want: http.StatusServiceUnavailable},
		{name: "fallback shared browser", origin: fixtureNativeOrigin, site: "same-origin", want: http.StatusForbidden},
		{name: "wrong native credential", token: "stale", origin: fixtureNativeOrigin, site: "same-origin", want: http.StatusForbidden},
		{name: "missing origin", token: fixtureNativeToken, site: "same-origin", want: http.StatusForbidden},
		{name: "cross-site", token: fixtureNativeToken, origin: fixtureNativeOrigin, site: "same-site", want: http.StatusForbidden},
		{name: "different loopback origin", token: fixtureNativeToken, origin: "http://localhost:43210", site: "same-origin", want: http.StatusForbidden},
		{name: "external forwarding authority", token: fixtureNativeToken, origin: "https://console.example", site: "same-origin", forwarded: "console.example", want: http.StatusForbidden},
		{name: "nonloopback bearer", token: fixtureNativeToken, origin: fixtureNativeOrigin, site: "same-origin", remote: "192.0.2.2:82", want: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := privateBrowserRequest(path, tc.token, tc.origin, tc.site)
			if tc.remote != "" {
				r.RemoteAddr = tc.remote
			}
			if tc.forwarded != "" {
				r.Header.Set("X-Forwarded-Host", tc.forwarded)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, r)
			if response.Code != tc.want || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("response = %d: %s", response.Code, response.Body)
			}
		})
	}
	for header, value := range map[string]string{
		"Origin":            fixtureNativeOrigin,
		"Sec-Fetch-Site":    "same-origin",
		"X-Forwarded-Host":  "localhost:36233",
		"X-Forwarded-Proto": "https",
		"X-Forwarded-For":   "192.0.2.64",
	} {
		t.Run("reject unexpected "+header, func(t *testing.T) {
			req := privateBrowserRequest(path, fixtureNativeToken, fixtureNativeOrigin, "same-origin")
			req.Header.Add(header, value)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, req)
			if recorder.Code != http.StatusForbidden {
				t.Fatalf("unexpected forwarding or origin accepted: %d", recorder.Code)
			}
		})
	}
	router := mux.NewRouter()
	manager.mount(router)
	verifiedRemote := identity.Principal{Kind: identity.ActorHuman, Subject: "remote", Source: identity.SourceScenarioAuthenticator, Verified: true}
	r := privateBrowserRequest(path, fixtureNativeToken, fixtureNativeOrigin, "same-origin")
	response := httptest.NewRecorder()
	webConsoleUIAvailabilityFallback(router).ServeHTTP(response, r.WithContext(identity.WithPrincipal(r.Context(), verifiedRemote)))
	if response.Code != http.StatusForbidden {
		t.Fatalf("verified remote principal gained native launch authority: %d", response.Code)
	}
	r = privateBrowserRequest(path, fixtureNativeToken, fixtureNativeOrigin, "same-origin")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, r.WithContext(database.WithTestMode(r.Context())))
	if response.Code != http.StatusForbidden {
		t.Fatalf("test routing gained native launch authority: %d", response.Code)
	}
	t.Setenv("VROOLI_DESKTOP_MODE", "false")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, privateBrowserRequest(path, fixtureNativeToken, fixtureNativeOrigin, "same-origin"))
	if response.Code != http.StatusForbidden {
		t.Fatalf("web mode gained native launch authority: %d", response.Code)
	}
}

func TestPrivateBrowserLaunchUsesRealBridgeAndRevokesOnLifecycleFence(t *testing.T) {
	if !localhttp.Supported {
		t.Skip("host lacks a private socket adapter")
	}
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("UI_PORT", "36233")
	t.Setenv("VROOLI_VARIANT", "native-browser-fixture-"+strings.ToLower(rand.Text()))
	t.Setenv("VROOLI_VARIANT_DEPENDENCIES", "source-ledger,vrooli-memory,device-control")
	ui := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-Vrooli-Local-Session") != "" {
			t.Error("browser credentials reached scenario UI server")
		}
		_, _ = io.WriteString(w, "fixture UI")
	}))
	t.Cleanup(ui.Close)
	_, uiPort, err := net.SplitHostPort(ui.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	privateBrowserDesktopFixture(t, uiPort)
	for _, scenario := range []string{"source-ledger", "vrooli-memory", "device-control"} {
		listener, err := localhttp.Listen(localhttp.ScenarioNamespace(scenario))
		if err != nil {
			t.Fatal(err)
		}
		api := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !localhttp.IsPersonalBrowser(r.Context()) || localhttp.IsOwner(r.Context()) || r.Header.Get("Cookie") != "" || r.Header.Get("X-Vrooli-Local-Session") != "" {
				t.Error("browser lease upgraded API authority or forwarded cookie")
			}
			_, _ = io.WriteString(w, scenario+" fixture personal read")
		})}
		done := make(chan error, 1)
		go func() { done <- localhttp.Serve(api, listener) }()
		t.Cleanup(func() {
			_ = api.Close()
			_ = listener.Close()
			if err := <-done; err != http.ErrServerClosed {
				t.Error(err)
			}
			_ = os.Remove(listener.Addr().String() + ".lock")
		})
	}
	manager := &privateBrowserLaunches{}
	t.Cleanup(func() { manager.setQuiesced(true) })
	handler := privateBrowserRouter(manager, *pointerToManagedAuthentication(authn.Config{}))
	launch := func(scenario string) *url.URL {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, privateBrowserRequest("/api/v1/private-browser/"+scenario, fixtureNativeToken, fixtureNativeOrigin, "same-origin"))
		var body struct{ URL string }
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &body) != nil {
			t.Fatalf("launch result = %d: %s", response.Code, response.Body)
		}
		link, err := url.Parse(body.URL)
		if err != nil || link.Fragment == "" || !strings.HasSuffix(link.Hostname(), ".localhost") {
			t.Fatal("expected a local one-time bootstrap link")
		}
		return link
	}
	link := launch("source-ledger")
	transport := &http.Transport{DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", port))
	}}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	post := func(link *url.URL, path, body string, cookie *http.Cookie) *http.Response {
		t.Helper()
		origin := link.Scheme + "://" + link.Host
		request, err := http.NewRequest(http.MethodPost, origin+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", origin)
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		if cookie != nil {
			request.AddCookie(cookie)
			request.Header.Set("X-Vrooli-Local-Session", fixtureNativeToken)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = response.Body.Close() })
		return response
	}
	bootstrapped := post(link, link.Path, link.Fragment, nil)
	if bootstrapped.StatusCode != http.StatusNoContent || len(bootstrapped.Cookies()) != 1 {
		t.Fatalf("bootstrap = %d", bootstrapped.StatusCode)
	}
	if replay := post(link, link.Path, link.Fragment, nil); replay.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bootstrap replay = %d", replay.StatusCode)
	}
	uiRequest, err := http.NewRequest(http.MethodGet, link.Scheme+"://"+link.Host+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	uiRequest.AddCookie(bootstrapped.Cookies()[0])
	uiRequest.Header.Set("X-Vrooli-Local-Session", fixtureNativeToken)
	uiResponse, err := client.Do(uiRequest)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(uiResponse.Body)
	_ = uiResponse.Body.Close()
	if uiResponse.StatusCode != http.StatusOK || err != nil || string(body) != "fixture UI" {
		t.Fatalf("private UI relay = %d %q %v", uiResponse.StatusCode, body, err)
	}
	read := post(link, "/vrooli.source_ledger.v1.journal.JournalService/ListEntries", "{}", bootstrapped.Cookies()[0])
	if body, err := io.ReadAll(read.Body); read.StatusCode != http.StatusOK || err != nil || string(body) != "source-ledger fixture personal read" {
		t.Fatalf("browser-scoped API result = %d %q %v", read.StatusCode, body, err)
	}
	deviceLink := launch("device-control")
	deviceBootstrap := post(deviceLink, deviceLink.Path, deviceLink.Fragment, nil)
	if deviceBootstrap.StatusCode != http.StatusNoContent || len(deviceBootstrap.Cookies()) != 1 {
		t.Fatalf("Device Control bootstrap = %d", deviceBootstrap.StatusCode)
	}
	if replay := post(deviceLink, deviceLink.Path, deviceLink.Fragment, nil); replay.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Device Control replay = %d", replay.StatusCode)
	}
	for _, path := range []string{
		"/vrooli.device_control.v1.desktop.DesktopSessionService/GetReadiness",
		"/browser_automation_studio.v1.WorkflowsService/ListWorkflows",
	} {
		res := post(deviceLink, path, "{}", deviceBootstrap.Cookies()[0])
		if body, err := io.ReadAll(res.Body); res.StatusCode != http.StatusOK || err != nil || string(body) != "device-control fixture personal read" {
			t.Fatalf("private Device Control call %s = %d %q %v", path, res.StatusCode, body, err)
		}
	}
	memoryLink := launch("vrooli-memory")
	memoryBootstrap := post(memoryLink, memoryLink.Path, memoryLink.Fragment, nil)
	if memoryBootstrap.StatusCode != http.StatusNoContent || len(memoryBootstrap.Cookies()) != 1 {
		t.Fatalf("Memory bootstrap = %d", memoryBootstrap.StatusCode)
	}
	assertRevoked := func(link *url.URL) {
		t.Helper()
		response, err := client.Get(link.Scheme + "://" + link.Host + "/")
		if err == nil {
			_ = response.Body.Close()
			t.Fatal("retired private browser lease still accepts connections")
		}
	}
	newLink := launch("source-ledger")
	assertRevoked(link)
	memoryRead := post(memoryLink, "/vrooli.vrooli_memory.v1.recall.RecallService/Recall", "{}", memoryBootstrap.Cookies()[0])
	if body, err := io.ReadAll(memoryRead.Body); memoryRead.StatusCode != http.StatusOK || err != nil || string(body) != "vrooli-memory fixture personal read" {
		t.Fatalf("Memory browser result = %d %q %v", memoryRead.StatusCode, body, err)
	}
	manager.setQuiesced(true)
	assertRevoked(newLink)
	assertRevoked(memoryLink)
	assertRevoked(deviceLink)
}

func privateBrowserDesktopFixture(t *testing.T, uiPort string) {
	t.Helper()
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := r.URL.Query().Get("scenario")
		if r.URL.Path != "/scenario-port" || (target != "source-ledger" && target != "vrooli-memory" && target != "device-control") ||
			r.URL.Query().Get("port_name") != "UI_PORT" || r.Header.Get("Authorization") != "Bearer "+fixtureNativeToken {
			t.Error("desktop owner discovery request was not scoped to the selected UI")
			http.Error(w, "unexpected desktop lookup", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"port":`+uiPort+`}`)
	}))
	t.Cleanup(registry.Close)
	_, port, err := net.SplitHostPort(registry.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	t.Setenv("APP_DATA_DIR", base)
	t.Setenv("BUNDLE_ROOT", base)
	if err := os.Mkdir(filepath.Join(base, "runtime"), 0700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		"bundle.json": `{"authentication":{"mode":"personal_local"}}`, "runtime/ipc_port": port,
		"runtime/auth-token": fixtureNativeToken,
	} {
		if err := os.WriteFile(filepath.Join(base, filepath.FromSlash(path)), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
