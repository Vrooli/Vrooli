package smoketest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	cliv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1/cliv1connect"
)

func TestMonetizationProbeUsesJourneyTargetInsteadOfEnvironmentFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/internal/monetization/journey" || r.URL.Query().Get("operation") != "signin_shared_session" {
			t.Fatalf("unexpected probe request: %s", r.URL.String())
		}
		_, _ = w.Write([]byte(`{"observed":"session=shared","route":"private","app_key":"web-console"}`))
	}))
	defer server.Close()
	t.Setenv("VROOLI_VALIDATION_RENDERER_URL", "http://127.0.0.1:1")
	probe := monetizationJourneyAPI{target: JourneyTarget{APIURL: server.URL}}
	got, err := probe.Probe(context.Background(), "signin_shared_session")
	if err != nil || got.Observed != "session=shared" {
		t.Fatalf("probe = %#v, err=%v", got, err)
	}
}

func TestMonetizationProbeRefusesMissingJourneyTarget(t *testing.T) {
	t.Setenv("S2D_MONETIZATION_JOURNEY_URL", "http://127.0.0.1:1")
	_, err := (monetizationJourneyAPI{}).Probe(context.Background(), "signin_shared_session")
	if err == nil || !strings.Contains(err.Error(), "renderer URL is unavailable") {
		t.Fatalf("error = %v, want missing target error", err)
	}
	if _, ok := os.LookupEnv("S2D_MONETIZATION_JOURNEY_URL"); !ok {
		t.Fatal("test setup did not set environment fallback")
	}
}

func TestJourneyTargetRecordsIsolatedInstanceSource(t *testing.T) {
	target := JourneyTarget{RendererURL: "http://127.0.0.1:24100", APIURL: "http://127.0.0.1:19100", Instance: "web-console@desktop-smoke", Source: "isolated_instance"}
	if target.Source != "isolated_instance" || target.Instance == "" {
		t.Fatalf("target = %#v", target)
	}
}

func TestLoopbackJourneyAPIRetriesGreetingUntilFixturePublishesResult(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/test/last-greeting" || r.URL.Query().Get("name") != "Ada" {
			t.Fatalf("unexpected greeting request: %s", r.URL.String())
		}
		requests++
		if requests == 1 {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"name":"Ada","message":"Hello, Ada!"}`))
	}))
	defer server.Close()

	message, err := (loopbackJourneyAPI{target: JourneyTarget{APIURL: server.URL}}).Greet(context.Background(), "Ada")
	if err != nil || message != "Hello, Ada!" || requests != 2 {
		t.Fatalf("Greet = %q, err=%v, requests=%d; want greeting after one transient 404", message, err, requests)
	}
}

func TestStartIsolatedSmokeInstanceUsesRequestContextForTimeout(t *testing.T) {
	client := newControlPlaneHTTPClient()
	if client.Timeout != isolatedSmokeStartOperationTimeout() || client.Timeout <= 0 {
		t.Fatalf("control-plane client timeout = %s, want bounded operation budget %s", client.Timeout, isolatedSmokeStartOperationTimeout())
	}
	if client.Timeout > 10*time.Minute {
		t.Fatalf("control-plane client timeout = %s, want finite bounded budget", client.Timeout)
	}
	if isolatedSmokeStartTimeoutSeconds != 300 {
		t.Fatalf("isolated start timeout = %d seconds, want bounded five-minute setup budget", isolatedSmokeStartTimeoutSeconds)
	}
	if got := isolatedSmokeStartOperationTimeout(); got != 6*time.Minute {
		t.Fatalf("isolated start operation timeout = %s, want 300s lifecycle budget plus 1m response grace", got)
	}
	if got := (loopbackJourneyAPI{}).effectiveRequestTimeout(); got != controlPlanePromptTimeout || got <= 0 {
		t.Fatalf("probe operation timeout = %s, want positive bounded prompt budget", got)
	}
}

type recordingControlPlane struct {
	cliv1connect.ScenarioControlPlaneServiceHandler
	delay          time.Duration
	timeoutSeconds int32
}

func (p *recordingControlPlane) StartScenario(ctx context.Context, request *connect.Request[cliv1.StartScenarioRequest]) (*connect.Response[cliv1.ScenarioLifecycleResponse], error) {
	p.timeoutSeconds = request.Msg.GetTimeoutSeconds()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(p.delay):
	}
	return connect.NewResponse(&cliv1.ScenarioLifecycleResponse{}), nil
}

func controlPlaneTestServer(t *testing.T, provider *recordingControlPlane) *httptest.Server {
	t.Helper()
	path, handler := cliv1connect.NewScenarioControlPlaneServiceHandler(provider)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func TestStartIsolatedSmokeInstanceBoundsStalledLifecycleUnderBackground(t *testing.T) {
	provider := &recordingControlPlane{delay: 500 * time.Millisecond}
	server := controlPlaneTestServer(t, provider)
	started := time.Now()
	err := startIsolatedSmokeInstanceWithTimeout(context.Background(), server.Client(), server.URL, "demo@desktop-smoke", 30*time.Millisecond)
	if err == nil {
		t.Fatal("expected stalled lifecycle start to fail")
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("stalled lifecycle start blocked for %s, want bounded operation timeout", elapsed)
	}
	if provider.timeoutSeconds != 300 {
		t.Fatalf("lifecycle request timeout = %d, want 300", provider.timeoutSeconds)
	}
}

func TestStartIsolatedSmokeInstanceHonorsCallerCancellation(t *testing.T) {
	provider := &recordingControlPlane{delay: 500 * time.Millisecond}
	server := controlPlaneTestServer(t, provider)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	started := time.Now()
	err := startIsolatedSmokeInstanceWithTimeout(ctx, server.Client(), server.URL, "demo@desktop-smoke", 5*time.Second)
	if err == nil {
		t.Fatal("expected cancelled lifecycle start to fail")
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("caller cancellation took %s, want prompt return", elapsed)
	}
}

func TestStartIsolatedSmokeInstanceAcceptsSlowLegitimateLifecycle(t *testing.T) {
	provider := &recordingControlPlane{delay: 60 * time.Millisecond}
	server := controlPlaneTestServer(t, provider)
	err := startIsolatedSmokeInstanceWithTimeout(context.Background(), server.Client(), server.URL, "demo@desktop-smoke", time.Second)
	if err != nil {
		t.Fatalf("slow legitimate lifecycle start failed: %v", err)
	}
	if provider.timeoutSeconds != 300 {
		t.Fatalf("lifecycle request timeout = %d, want 300", provider.timeoutSeconds)
	}
}

func stalledHealthServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(500 * time.Millisecond):
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestControlPlaneHealthBoundsStalledHandlerUnderBackground(t *testing.T) {
	server := stalledHealthServer(t)
	started := time.Now()
	if controlPlaneHealth(context.Background(), server.URL, 30*time.Millisecond) {
		t.Fatal("stalled health handler reported healthy")
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("stalled health probe blocked for %s, want bounded operation timeout", elapsed)
	}
}

func TestControlPlaneHealthHonorsCallerCancellation(t *testing.T) {
	server := stalledHealthServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	started := time.Now()
	if controlPlaneHealth(ctx, server.URL, 5*time.Second) {
		t.Fatal("cancelled health probe reported healthy")
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("health caller cancellation took %s, want prompt return", elapsed)
	}
}

func TestControlPlaneHealthAcceptsSlowLegitimateResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(60 * time.Millisecond):
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	if !controlPlaneHealth(context.Background(), server.URL, time.Second) {
		t.Fatal("slow legitimate health response was rejected")
	}
}

func TestLoopbackJourneyProbeBoundsStalledHandlerUnderBackground(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"observed":"ok","app_key":"web-console"}`))
	}))
	defer server.Close()
	api := loopbackJourneyAPI{target: JourneyTarget{APIURL: server.URL}, expectedAppKey: "web-console", requestTimeout: 30 * time.Millisecond}
	started := time.Now()
	if _, err := api.Probe(context.Background(), "provider_observation"); err == nil {
		t.Fatal("expected stalled probe to fail")
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("stalled probe blocked for %s, want bounded operation timeout", elapsed)
	}
}

func TestLoopbackJourneyProbeHonorsCallerCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"observed":"ok","app_key":"web-console"}`))
	}))
	defer server.Close()
	api := loopbackJourneyAPI{target: JourneyTarget{APIURL: server.URL}, expectedAppKey: "web-console"}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	started := time.Now()
	if _, err := api.Probe(ctx, "provider_observation"); err == nil {
		t.Fatal("expected cancelled probe to fail")
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("probe caller cancellation took %s, want prompt return", elapsed)
	}
}

func TestLoopbackJourneyProbeAcceptsSlowLegitimateResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(60 * time.Millisecond):
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"observed":"ok","app_key":"web-console"}`))
	}))
	defer server.Close()
	api := loopbackJourneyAPI{target: JourneyTarget{APIURL: server.URL}, expectedAppKey: "web-console", requestTimeout: time.Second}
	result, err := api.Probe(context.Background(), "provider_observation")
	if err != nil {
		t.Fatalf("slow legitimate probe failed: %v", err)
	}
	if result.AppKey != "web-console" {
		t.Fatalf("probe app key = %q, want web-console", result.AppKey)
	}
}

func TestLoopbackJourneyAPIProbesCommunicationRouteAndChecksIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/internal/monetization/journey" || r.URL.Query().Get("operation") != "provider_observation" {
			t.Fatalf("unexpected probe request: %s", r.URL.String())
		}
		_, _ = w.Write([]byte(`{"observed":"provider=tier1-local-vrooli;route=scenario-api-proxy","route":"/api/v1/internal/monetization/journey","app_key":"web-console"}`))
	}))
	defer server.Close()

	api := loopbackJourneyAPI{target: JourneyTarget{APIURL: server.URL}, expectedAppKey: "web-console"}
	result, err := api.Probe(context.Background(), "provider_observation")
	if err != nil {
		t.Fatalf("probe error = %v", err)
	}
	if result.AppKey != "web-console" || result.Observed == "" {
		t.Fatalf("probe result = %+v", result)
	}
}

func TestLoopbackJourneyAPIRejectsCommunicationIdentityMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"observed":"ok","app_key":"other-app"}`))
	}))
	defer server.Close()

	api := loopbackJourneyAPI{target: JourneyTarget{APIURL: server.URL}, expectedAppKey: "web-console"}
	if _, err := api.Probe(context.Background(), "communication_operation"); err == nil || !strings.Contains(err.Error(), "probe_app_mismatch") {
		t.Fatalf("error = %v, want probe_app_mismatch", err)
	}
}

func TestLoopbackJourneyAPITerminalFixtureChecksIdentity(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{name: "unidentified", body: `{"observed":"terminal_output=desktop-terminal-fixture"}`, want: "probe_app_unidentified"},
		{name: "mismatch", body: `{"observed":"terminal_output=desktop-terminal-fixture","app_key":"other-app"}`, want: "probe_app_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(tc.body)) }))
			defer server.Close()
			api := loopbackJourneyAPI{target: JourneyTarget{APIURL: server.URL}, expectedAppKey: "web-console"}
			if _, err := api.Probe(context.Background(), "terminal_fixture"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %s", err, tc.want)
			}
		})
	}
}

func TestResolveBundledTargetReadsPrivateRuntimeEndpoints(t *testing.T) {
	id := "bundled-target-test"
	path := bundledTargetPath(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	if err := os.WriteFile(path, []byte(`{"renderer_url":"http://127.0.0.1:24001/","api_url":"http://127.0.0.1:24002"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	target, err := resolveBundledTarget(context.Background(), id)
	if err != nil {
		t.Fatalf("resolve bundled target: %v", err)
	}
	if target.Source != "bundled_private" || target.APIURL != "http://127.0.0.1:24002" {
		t.Fatalf("target = %#v", target)
	}
}
