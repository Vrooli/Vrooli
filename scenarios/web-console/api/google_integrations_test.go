package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
)

type proxyRoundTripper func(*http.Request) (*http.Response, error)

func (f proxyRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestGoogleIntegrationProxyForwardsVerifiedIdentityAndFixedOperations(t *testing.T) {
	type observation struct {
		uri, body string
		headers   http.Header
	}
	seen := make(chan observation, 6)
	client := &http.Client{Transport: proxyRoundTripper(func(r *http.Request) (*http.Response, error) {
		var data []byte
		if r.Body != nil {
			data, _ = io.ReadAll(r.Body)
		}
		seen <- observation{uri: r.URL.RequestURI(), body: string(data), headers: r.Header.Clone()}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Request: r}, nil
	})}
	server := &Server{integrationHubURL: "https://hub.test"}
	tests := []struct {
		name, method, target, body, wantPath string
	}{
		{"profile read", http.MethodGet, "/api/v1/integrations/google/client-profile?id=work", "", "/api/v1/integrations/google/client-profile?id=work"},
		{"profile write", http.MethodPut, "/api/v1/integrations/google/client-profile", `{"id":"work"}`, "/api/v1/integrations/google/client-profile"},
		{"start authorization", http.MethodPost, "/api/v1/integrations/google/oauth/start", `{"profile_id":"work"}`, "/api/v1/integrations/google/oauth/start"},
		{"candidate list", http.MethodGet, "/api/v1/integrations/google/oauth/candidates?limit=20&extra=ignored", "", "/api/v1/integrations/google/oauth/candidates?limit=20"},
		{"candidate read", http.MethodGet, "/api/v1/integrations/google/oauth/candidate?id=candidate-1", "", "/api/v1/integrations/google/oauth/candidate?id=candidate-1"},
		{"candidate select", http.MethodPost, "/api/v1/integrations/google/oauth/candidate", `{"candidate_id":"candidate-1"}`, "/api/v1/integrations/google/oauth/candidate"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
			req.RemoteAddr = "127.0.0.1:1234"
			req.Header.Set("Origin", "http://console.test")
			req.Header.Set("X-Forwarded-Host", "console.test")
			req.Header.Set("Cf-Access-Jwt-Assertion", "signed-assertion")
			req.Header.Set("Authorization", "Bearer signed-user")
			req.Header.Set("X-Vrooli-Identity", "untrusted-subject")
			rec := httptest.NewRecorder()
			switch tc.name {
			case "profile read", "profile write":
				server.googleIntegrationProxyWithClient(rec, req, client, googleProfilePath, http.MethodGet, http.MethodPut)
			case "start authorization":
				server.googleIntegrationProxyWithClient(rec, req, client, googleStartPath, http.MethodPost)
			case "candidate list":
				server.googleIntegrationProxyWithClient(rec, req, client, googleCandidatesPath, http.MethodGet)
			case "candidate read", "candidate select":
				server.googleIntegrationProxyWithClient(rec, req, client, googleCandidatePath, http.MethodGet, http.MethodPost)
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
			}
			got := <-seen
			if got.uri != tc.wantPath {
				t.Fatalf("upstream request URI=%q want=%q", got.uri, tc.wantPath)
			}
			if got.headers.Get("Cf-Access-Jwt-Assertion") != "signed-assertion" || got.headers.Get("Authorization") != "Bearer signed-user" {
				t.Fatalf("verified identity headers missing: %v", got.headers)
			}
			if got.headers.Get("X-Vrooli-Identity") != "" {
				t.Fatalf("untrusted identity header forwarded: %v", got.headers)
			}
			if got.body != tc.body {
				t.Fatalf("upstream body=%q want=%q", got.body, tc.body)
			}
		})
	}
}

func TestGoogleIntegrationProxyRejectsCrossOriginAndOversizeBody(t *testing.T) {
	called := false
	client := &http.Client{Transport: proxyRoundTripper(func(r *http.Request) (*http.Response, error) {
		called = true
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header), Request: r}, nil
	})}
	server := &Server{integrationHubURL: "https://hub.test"}

	request := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/google/oauth/start", strings.NewReader(`{}`))
	request.RemoteAddr = "127.0.0.1:1234"
	request.Header.Set("Origin", "https://attacker.test")
	request.Header.Set("X-Forwarded-Host", "console.test")
	response := httptest.NewRecorder()
	server.googleIntegrationProxyWithClient(response, request, client, googleStartPath, http.MethodPost)
	if response.Code != http.StatusForbidden || called {
		t.Fatalf("cross-origin proxy status=%d upstreamCalled=%t", response.Code, called)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/integrations/google/oauth/start", strings.NewReader(strings.Repeat("x", googleProxyBodyMax+1)))
	request.RemoteAddr = "127.0.0.1:1234"
	request.Header.Set("Origin", "http://console.test")
	request.Header.Set("X-Forwarded-Host", "console.test")
	response = httptest.NewRecorder()
	server.googleIntegrationProxyWithClient(response, request, client, googleStartPath, http.MethodPost)
	if response.Code != http.StatusRequestEntityTooLarge || called {
		t.Fatalf("oversize proxy status=%d upstreamCalled=%t", response.Code, called)
	}
}

func TestGoogleSecretProxyForwardsWriteOnlySecretRequest(t *testing.T) {
	type secretObservation struct {
		uri, body string
		headers   http.Header
	}
	seen := make(chan secretObservation, 1)
	client := &http.Client{Transport: proxyRoundTripper(func(r *http.Request) (*http.Response, error) {
		var data []byte
		if r.Body != nil {
			data, _ = io.ReadAll(r.Body)
		}
		seen <- secretObservation{uri: r.URL.RequestURI(), body: string(data), headers: r.Header.Clone()}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"default","secret_configured":true}`)), Request: r}, nil
	})}
	server := &Server{integrationHubURL: "https://hub.test"}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/google/client-secret", strings.NewReader(`{"id":"default","client_secret":"synthetic-secret"}`))
	request.RemoteAddr = "127.0.0.1:1234"
	request.Header.Set("Origin", "http://console.test")
	request.Header.Set("X-Forwarded-Host", "console.test")
	request.Header.Set("Cf-Access-Jwt-Assertion", "signed-assertion")
	response := httptest.NewRecorder()
	server.googleIntegrationProxyWithClient(response, request, client, googleSecretPath, http.MethodPost, http.MethodPut)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%q", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "synthetic-secret") {
		t.Fatal("response exposed secret")
	}
	got := <-seen
	if got.uri != googleSecretPath || got.body != `{"id":"default","client_secret":"synthetic-secret"}` || got.headers.Get("Cf-Access-Jwt-Assertion") != "signed-assertion" {
		t.Fatalf("upstream=%+v", got)
	}
}

func TestGoogleSecretProxyNeverReflectsUpstreamValues(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		reply  string
		want   int
	}{
		{"safe acknowledgement only", 200, `{"id":"default","secret_configured":true,"client_secret":"private-field"}`, 200},
		{"mismatched profile", 200, `{"id":"private-field","secret_configured":true}`, 502},
		{"not configured", 200, `{"id":"default","secret_configured":false}`, 502},
		{"invalid success", 200, "private-field", 502},
		{"rejected by provider", 422, `{"error":"private-field"}`, 422},
		{"owner required", 403, "private-field", 403},
		{"unavailable", 503, "private-field", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: proxyRoundTripper(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.reply)), Request: r}, nil
			})}
			req := httptest.NewRequest(http.MethodPost, googleSecretPath, strings.NewReader(`{"id":"default","client_secret":"private-field"}`))
			req.RemoteAddr = "127.0.0.1:1234"
			req.Header.Set("Origin", "http://console.test")
			req.Header.Set("X-Forwarded-Host", "console.test")
			req.Header.Set("Cf-Access-Jwt-Assertion", "signed-assertion")
			rec := httptest.NewRecorder()
			server := &Server{integrationHubURL: "https://hub.test"}
			server.googleIntegrationProxyWithClient(rec, req, client, googleSecretPath, http.MethodPost)
			if rec.Code != tc.want || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "private-field") {
				t.Fatalf("status=%d cache=%q private data reflected=%v", rec.Code, rec.Header().Get("Cache-Control"), strings.Contains(rec.Body.String(), "private-field"))
			}
			if rec.Code == http.StatusOK && strings.TrimSpace(rec.Body.String()) != `{"id":"default","secret_configured":true}` {
				t.Fatal("unexpected acknowledgement shape")
			}
		})
	}
}

func TestGoogleOAuthCallbackProxyRedirectsBackToConsole(t *testing.T) {
	type observation struct{ uri, header string }
	seen := make(chan observation, 4)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- observation{uri: r.URL.RequestURI(), header: r.Header.Get("Cf-Access-Jwt-Assertion")}
		if r.URL.Query().Get("code") == "offline" {
			http.Error(w, "private detail", http.StatusPreconditionRequired)
			return
		}
		if r.URL.Query().Get("error") != "" {
			http.Error(w, "Google authorization was canceled", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidate_id":"candidate-1","selection_required":true}`))
	}))
	defer hub.Close()
	server := &Server{integrationHubURL: hub.URL}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/integrations/google/oauth/callback?state=state-value&code=code-value", nil)
	request.Header.Set("Cf-Access-Jwt-Assertion", "signed-owner")
	response := httptest.NewRecorder()
	server.googleOAuthCallbackProxy(response, request)
	if response.Code != http.StatusSeeOther {
		t.Fatalf("status=%d body=%q", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Location"); got != "/?candidate_id=candidate-1&google_oauth=connected" {
		t.Fatalf("location=%q", got)
	}
	got := <-seen
	if got.header != "signed-owner" || !strings.Contains(got.uri, "state=state-value") || !strings.Contains(got.uri, "code=code-value") {
		t.Fatalf("upstream=%+v", got)
	}

	offline := httptest.NewRequest(http.MethodGet, googleCallbackPath+"?state=state-value&code=offline", nil)
	offline.Header.Set("Cf-Access-Jwt-Assertion", "signed-owner")
	retry := httptest.NewRecorder()
	server.googleOAuthCallbackProxy(retry, offline)
	if retry.Header().Get("Location") != "/?google_oauth=error&reason=reauthorization_required" || retry.Body.Len() != 0 {
		t.Fatalf("retry response %v", retry)
	}
	<-seen
	cancelRequest := httptest.NewRequest(http.MethodGet, "/api/v1/integrations/google/oauth/callback?state=state-value&error=access_denied", nil)
	cancelRequest.Header.Set("Cf-Access-Jwt-Assertion", "signed-owner")
	cancelResponse := httptest.NewRecorder()
	server.googleOAuthCallbackProxy(cancelResponse, cancelRequest)
	if cancelResponse.Code != http.StatusSeeOther || cancelResponse.Header().Get("Location") != "/?google_oauth=error&reason=cancelled" {
		t.Fatalf("cancel status=%d location=%q", cancelResponse.Code, cancelResponse.Header().Get("Location"))
	}
	<-seen

	missingIdentity := httptest.NewRequest(http.MethodGet, "/api/v1/integrations/google/oauth/callback?state=state-value&code=code-value", nil)
	missingResponse := httptest.NewRecorder()
	server.googleOAuthCallbackProxy(missingResponse, missingIdentity)
	if missingResponse.Code != http.StatusSeeOther || missingResponse.Header().Get("Location") != "/?google_oauth=error&reason=sign_in_required" {
		t.Fatalf("missing identity status=%d location=%q", missingResponse.Code, missingResponse.Header().Get("Location"))
	}
	select {
	case unexpected := <-seen:
		t.Fatalf("unauthenticated callback reached upstream: %+v", unexpected)
	default:
	}
}

type bindFixture struct {
	commonv1connect.UnimplementedConnectionServiceHandler
	request *commonv1.ConnectionMutationRequest
	header  http.Header
}

func (f *bindFixture) BindConnection(_ context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
	f.request = req.Msg
	f.header = req.Header().Clone()
	return connect.NewResponse(&commonv1.ConnectionMutationResponse{Connection: &commonv1.Connection{Id: req.Msg.ConnectionId}, RequestId: req.Msg.RequestId}), nil
}

func TestGoogleMailBindingBindsSelectedGmailForVrooliMail(t *testing.T) {
	fixture := &bindFixture{}
	hubPath, hubHandler := commonv1connect.NewConnectionServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(hubPath, hubHandler)
	hub := httptest.NewServer(mux)
	defer hub.Close()
	server := &Server{integrationHubURL: hub.URL}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/google/mail-binding", strings.NewReader(`{"connection_id":"gmail-candidate-1"}`))
	request.RemoteAddr = "127.0.0.1:1234"
	request.Header.Set("Origin", "http://console.test")
	request.Header.Set("X-Forwarded-Host", "console.test")
	request.Header.Set("Cf-Access-Jwt-Assertion", "signed-owner")
	response := httptest.NewRecorder()
	server.googleMailBindingHandler(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%q", response.Code, response.Body.String())
	}
	if fixture.request == nil || fixture.request.ConnectionId != "gmail-candidate-1" || fixture.request.ConnectorId != "gmail" ||
		fixture.request.BindingScenarioSlug != "vrooli-mail" || fixture.request.BindingContext != "mailbox" ||
		fixture.request.RequestId != "google-mail-binding-gmail-candidate-1" {
		t.Fatalf("request=%+v", fixture.request)
	}
	if fixture.header.Get("Cf-Access-Jwt-Assertion") != "signed-owner" || fixture.header.Get("X-Agent-Identity-Token") != "" {
		t.Fatalf("identity headers=%v", fixture.header)
	}

	invalid := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/google/mail-binding", strings.NewReader(`{"connection_id":"not-gmail"}`))
	invalid.RemoteAddr = "127.0.0.1:1234"
	invalid.Header.Set("Origin", "http://console.test")
	invalid.Header.Set("X-Forwarded-Host", "console.test")
	invalid.Header.Set("Cf-Access-Jwt-Assertion", "signed-owner")
	invalidResponse := httptest.NewRecorder()
	server.googleMailBindingHandler(invalidResponse, invalid)
	if invalidResponse.Code != http.StatusBadRequest {
		t.Fatalf("invalid status=%d body=%q", invalidResponse.Code, invalidResponse.Body.String())
	}
}
