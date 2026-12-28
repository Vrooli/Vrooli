package channel

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vrooli-bridge/agent/internal/config"

	"connectrpc.com/connect"
	"github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
)

type scenarioResponseCollector struct {
	response chan *sharedv1.ScenarioResponse
}

func (c scenarioResponseCollector) ReportScenarioResponse(_ context.Context, request *connect.Request[presencev1.ReportScenarioResponseRequest]) (*connect.Response[presencev1.ReportScenarioResponseResponse], error) {
	c.response <- request.Msg.GetResponse()
	return connect.NewResponse(&presencev1.ReportScenarioResponseResponse{Accepted: true}), nil
}

// A controller on Desktop Link owns one connection. Any request made
// through its client would go back to the controller, even for 127.0.0.1.
type controllerOnly struct{}

func (controllerOnly) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("local read leaked onto the control channel")
}

func TestRunScenarioRequestUsesBoundedNodeLocalHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/demo.Service/Get" || r.Header.Get("Content-Type") != "application/proto" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		// The app can tell this call from one that a person here makes.
		if r.Header.Get(nodestate.CarriedHeader) == "" || r.Header.Get(nodestate.CallerHeader) == "" {
			t.Errorf("the app is not told where the call comes from: %v", r.Header)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != "request" {
			t.Fatalf("request body = %q", body)
		}
		_, _ = w.Write([]byte("response"))
	}))
	defer server.Close()

	port := 0
	_, _ = fmt.Sscanf(server.URL, "http://127.0.0.1:%d", &port)
	collector := scenarioResponseCollector{response: make(chan *sharedv1.ScenarioResponse, 1)}
	client := NewClient(config.Config{NodeID: "node-1"}, WithControlHTTPClient(&http.Client{Transport: controllerOnly{}}), WithScenarioPortResolver(func(context.Context, string) (int, error) { return port, nil }), WithScenarioResponseReporter(collector))
	client.baseCtx = context.Background()
	client.runScenarioRequest(&channelv1.ScenarioRequest{CorrelationId: "corr-1", Scenario: "demo", Service: "demo.Service", Method: "Get", Request: []byte("request"), MaxResponseBytes: 32, Caller: &channelv1.SignedCaller{Caller: []byte("who"), Signature: []byte("proof")}})

	select {
	case response := <-collector.response:
		if string(response.GetResponse()) != "response" || response.GetError() != "" || response.GetCorrelationId() != "corr-1" {
			t.Fatalf("response = %#v", response)
		}
	case <-time.After(time.Second):
		t.Fatal("scenario response was not reported")
	}
}

func TestRunScenarioRequestUsesDeclaredHTTPMethod(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %q, want GET", r.Method)
		}
		_, _ = w.Write([]byte("response"))
	}))
	defer server.Close()
	port := 0
	_, _ = fmt.Sscanf(server.URL, "http://127.0.0.1:%d", &port)
	collector := scenarioResponseCollector{response: make(chan *sharedv1.ScenarioResponse, 1)}
	client := NewClient(config.Config{NodeID: "node-1"}, WithScenarioPortResolver(func(context.Context, string) (int, error) { return port, nil }), WithScenarioResponseReporter(collector))
	client.baseCtx = context.Background()
	client.runScenarioRequest(&channelv1.ScenarioRequest{CorrelationId: "corr-get", Scenario: "demo", Service: "api", Method: "v2/readiness", HttpMethod: http.MethodGet, MaxResponseBytes: 32})
	select {
	case response := <-collector.response:
		if response.GetError() != "" || string(response.GetResponse()) != "response" {
			t.Fatalf("response = %#v", response)
		}
	case <-time.After(time.Second):
		t.Fatal("scenario response was not reported")
	}
}

func TestRunScenarioRequestRoutesDesktopServiceToManagedCompanion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/vrooli.device_control.v1.desktop.DesktopSessionService/GetReadiness" {
			t.Fatalf("request path = %q", r.URL.Path)
		}
		if r.Header.Get("Content-Type") != desktopJSONContentType || r.Header.Get("Accept") != desktopJSONContentType {
			t.Fatalf("headers content-type=%q accept=%q", r.Header.Get("Content-Type"), r.Header.Get("Accept"))
		}
		_, _ = w.Write([]byte("companion-response"))
	}))
	defer server.Close()
	ordinaryResolverCalls := 0
	collector := scenarioResponseCollector{response: make(chan *sharedv1.ScenarioResponse, 1)}
	client := NewClient(config.Config{NodeID: "node-1"},
		WithScenarioPortResolver(func(context.Context, string) (int, error) {
			ordinaryResolverCalls++
			return 1, fmt.Errorf("ordinary scenario resolver must not handle desktop companion")
		}),
		WithScenarioResponseReporter(collector),
	)
	client.baseCtx = context.Background()
	client.desktopEndpoint = func(context.Context) (string, *http.Client, error) { return server.URL, server.Client(), nil }
	client.runScenarioRequest(&channelv1.ScenarioRequest{
		CorrelationId:    "desktop-companion",
		Scenario:         deviceControlScenario,
		Service:          desktopSessionService,
		Method:           "GetReadiness",
		HttpPath:         desktopSessionService + "/GetReadiness",
		Request:          []byte("request"),
		MaxResponseBytes: 64,
	})
	select {
	case response := <-collector.response:
		if response.GetError() != "" || string(response.GetResponse()) != "companion-response" {
			t.Fatalf("response = %#v", response)
		}
	case <-time.After(time.Second):
		t.Fatal("scenario response was not reported")
	}
	if ordinaryResolverCalls != 0 {
		t.Fatalf("ordinary scenario resolver calls = %d, want 0", ordinaryResolverCalls)
	}
}

func TestDesktopScenarioRequestCannotSubstituteAnOwnerProcedure(t *testing.T) {
	collector := scenarioResponseCollector{response: make(chan *sharedv1.ScenarioResponse, 1)}
	client := NewClient(config.Config{NodeID: "node-1"}, WithScenarioResponseReporter(collector))
	client.desktopEndpoint = func(context.Context) (string, *http.Client, error) {
		t.Fatal("unauthorized route reached companion")
		return "", nil, nil
	}
	for _, path := range []string{"", desktopSessionService + "/Signal", desktopSessionService + "/RevokeSession", desktopSessionService + "/Input", "other/GetReadiness"} {
		client.runScenarioRequest(&channelv1.ScenarioRequest{CorrelationId: "denied", Scenario: deviceControlScenario, Service: desktopSessionService, Method: "GetReadiness", HttpPath: path})
		if response := <-collector.response; response.GetError() == "" {
			t.Fatalf("path %q admitted", path)
		}
	}
}

func TestRunScenarioRequestDoesNotFollowRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/demo.Service/Get" {
			t.Error("followed a redirect from a node-local API")
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	port := server.Listener.Addr().(*net.TCPAddr).Port
	collector := scenarioResponseCollector{response: make(chan *sharedv1.ScenarioResponse, 1)}
	client := NewClient(config.Config{NodeID: "node-1"},
		WithScenarioPortResolver(func(context.Context, string) (int, error) { return port, nil }),
		WithScenarioResponseReporter(collector))
	client.runScenarioRequest(&channelv1.ScenarioRequest{CorrelationId: "bound", Scenario: "demo", Service: "demo.Service", Method: "Get"})
	if response := <-collector.response; response.GetError() != "scenario API returned HTTP 307" {
		t.Fatalf("response = %#v", response)
	}
}

func TestArtifactDownloadStaysOffControlChannel(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/transfer/items/fixture/content" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte("fixture bytes"))
	}))
	defer hub.Close()
	client := NewClient(config.Config{DeviceSyncURL: hub.URL, DeviceSyncToken: "fixture"},
		WithControlHTTPClient(&http.Client{Transport: controllerOnly{}}))
	client.rpc = nil // no receipt destination in this transfer fixture
	path := filepath.Join(t.TempDir(), "item")
	client.runArtifactDelivery(&channelv1.ArtifactDelivery{ItemId: "fixture", DestinationPath: path})
	if got, err := os.ReadFile(path); err != nil || string(got) != "fixture bytes" {
		t.Fatalf("direct download = %q, %v", got, err)
	}
}
