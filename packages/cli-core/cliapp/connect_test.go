package cliapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func TestNewConnectHTTPClientCallsConnectHandler(t *testing.T) {
	handler := connect.NewUnaryHandlerSimple(
		"/test.v1.Echo/Echo",
		func(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
			return wrapperspb.String(req.Value + "-response"), nil
		},
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Fatalf("Authorization = %q", got)
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()

	app := callTestApp(t, server)
	app.tokenSource = func() string { return "test-token" }
	httpClient, baseURL := NewConnectHTTPClient(app)
	client := connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](httpClient, baseURL+"/test.v1.Echo/Echo")

	resp, err := client.CallUnary(context.Background(), connect.NewRequest(wrapperspb.String("request")))
	if err != nil {
		t.Fatalf("CallUnary: %v", err)
	}
	if resp.Msg.Value != "request-response" {
		t.Fatalf("response = %q", resp.Msg.Value)
	}
}

func TestRelativeConnectDefersAPISelectionUntilRequest(t *testing.T) {
	service := connect.NewUnaryHandlerSimple("/prefix/test.v1.Echo/Echo",
		func(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
			return req, nil
		},
	)
	server := httptest.NewServer(service)
	defer server.Close()

	app := callTestApp(t, server)
	selections := 0
	app.baseOptions = func() cliutil.APIBaseOptions {
		selections++
		return cliutil.APIBaseOptions{Override: app.APIOverride}
	}
	client := connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](
		NewRelativeConnectHTTPClient(app), "/test.v1.Echo/Echo",
	)
	if selections != 0 {
		t.Fatalf("selected the API during registration %d times", selections)
	}
	app.APIOverride = server.URL + "/prefix"
	resp, err := client.CallUnary(context.Background(), connect.NewRequest(wrapperspb.String("request")))
	if err != nil {
		t.Fatalf("CallUnary: %v", err)
	}
	if selections != 1 || resp.Msg.Value != "request" {
		t.Fatalf("selections=%d response=%q", selections, resp.Msg.Value)
	}
}

// A credential the caller sets on one request wins over the configured
// default token, so a command that exchanged for a narrower session presents
// that session and not whatever token the environment holds.
func TestConnectRequestCredentialWinsOverConfiguredToken(t *testing.T) {
	handler := connect.NewUnaryHandlerSimple(
		"/test.v1.Echo/Echo",
		func(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
			return req, nil
		},
	)
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()

	app := callTestApp(t, server)
	app.tokenSource = func() string { return "configured-token" }
	httpClient, baseURL := NewConnectHTTPClient(app)
	client := connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](httpClient, baseURL+"/test.v1.Echo/Echo")

	owned := connect.NewRequest(wrapperspb.String("owned"))
	owned.Header().Set("Authorization", "Bearer per-request-session")
	if _, err := client.CallUnary(context.Background(), owned); err != nil {
		t.Fatalf("CallUnary: %v", err)
	}
	if _, err := client.CallUnary(context.Background(), connect.NewRequest(wrapperspb.String("default"))); err != nil {
		t.Fatalf("CallUnary: %v", err)
	}
	want := []string{"Bearer per-request-session", "Bearer configured-token"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("Authorization headers = %q, want %q", got, want)
	}
}

// ordinaryRunToken is structurally an Agent Manager run token. With no
// credential broker reachable (the package runs detached from any agent
// session), cli-core forwards only such a token.
func ordinaryRunToken() string {
	claims, _ := json.Marshal(map[string]any{
		"run_id": "a7b11e9a-3263-4c93-9e87-3d462d1963b3", "iat": time.Now().Unix(),
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	return base64.RawURLEncoding.EncodeToString(claims) + "." + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
}

func TestNewConnectHTTPClientForwardsAgentIdentity(t *testing.T) {
	runToken := ordinaryRunToken()
	t.Setenv(cliutil.EnvIdentityToken, runToken)
	handler := connect.NewUnaryHandlerSimple(
		"/test.v1.Echo/Echo",
		func(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
			return wrapperspb.String(req.Value), nil
		},
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get(cliutil.HeaderAgentIdentityToken); got != runToken {
			t.Fatalf("agent identity = %q", got)
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()

	app := callTestApp(t, server)
	app.tokenSource = func() string { return "" }
	httpClient, baseURL := NewConnectHTTPClient(app)
	client := connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](httpClient, baseURL+"/test.v1.Echo/Echo")
	if _, err := client.CallUnary(context.Background(), connect.NewRequest(wrapperspb.String("request"))); err != nil {
		t.Fatalf("CallUnary: %v", err)
	}
}

func TestNewConnectHTTPClientUsesRootBase(t *testing.T) {
	handler := connect.NewUnaryHandlerSimple(
		"/test.v1.Echo/Echo",
		func(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
			return wrapperspb.String(req.Value), nil
		},
	)
	server := httptest.NewServer(handler)
	defer server.Close()

	app := callTestApp(t, server)
	app.options.APIPrefix = "/api/v1"
	httpClient, baseURL := NewConnectHTTPClient(app)
	client := connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](httpClient, baseURL+"/test.v1.Echo/Echo")

	resp, err := client.CallUnary(context.Background(), connect.NewRequest(wrapperspb.String("request")))
	if err != nil {
		t.Fatalf("CallUnary: %v", err)
	}
	if resp.Msg.Value != "request" {
		t.Fatalf("response = %q", resp.Msg.Value)
	}
	if baseURL != server.URL {
		t.Fatalf("baseURL = %q, want %q", baseURL, server.URL)
	}
}

func TestConnectHTTPClientResolvesRelativeURLAtCallTime(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = io.WriteString(w, "{}")
	}))
	defer server.Close()

	app := &ScenarioApp{
		HTTPClient: cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}),
		options:    ScenarioOptions{APIPrefix: "/api/v1"},
	}
	app.baseOptions = func() cliutil.APIBaseOptions {
		return cliutil.APIBaseOptions{Override: server.URL}
	}
	app.tokenSource = func() string { return "" }

	client := &scenarioConnectHTTPClient{app: app, client: server.Client()}
	req, err := http.NewRequest(http.MethodPost, "/vrooli.plan_manager.v1.plans.PlansService/ReconcilePlans", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	_ = resp.Body.Close()

	if gotPath != "/vrooli.plan_manager.v1.plans.PlansService/ReconcilePlans" {
		t.Fatalf("path = %q, want Connect RPC path", gotPath)
	}
}

func TestConstructedConnectClientUsesInvocationAPIOverride(t *testing.T) {
	var staleCalls, selectedCalls int
	stale := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		staleCalls++
		http.Error(w, "wrong instance", http.StatusServiceUnavailable)
	}))
	defer stale.Close()
	handler := connect.NewUnaryHandlerSimple("/test.v1.Echo/Echo", func(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
		selectedCalls++
		return wrapperspb.String(req.Value + "-selected"), nil
	})
	selected := httptest.NewServer(handler)
	defer selected.Close()
	t.Setenv("CONNECT_INVOCATION_CONFIG", t.TempDir())
	app, err := NewScenarioApp(ScenarioOptions{Name: "connect-invocation", DefaultAPIBase: stale.URL, ConfigDirEnvVars: []string{"CONNECT_INVOCATION_CONFIG"}, AllowAnonymous: true})
	if err != nil {
		t.Fatalf("NewScenarioApp: %v", err)
	}
	httpClient, baseURL := NewConnectHTTPClient(app)
	client := connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](httpClient, baseURL+"/test.v1.Echo/Echo")
	app.SetCommands([]CommandGroup{{Title: "Test", Commands: []Command{{Name: "echo", Run: func([]string) error {
		resp, err := client.CallUnary(context.Background(), connect.NewRequest(wrapperspb.String("request")))
		if err == nil && resp.Msg.Value != "request-selected" {
			return fmt.Errorf("unexpected selected response %q", resp.Msg.Value)
		}
		return err
	}}}}})
	if err := app.CLI.Run([]string{"--api-base", selected.URL, "echo"}); err != nil {
		t.Fatalf("invocation-selected RPC: %v", err)
	}
	if staleCalls != 0 || selectedCalls != 1 {
		t.Fatalf("stale instance calls=%d, selected instance calls=%d", staleCalls, selectedCalls)
	}
}

func TestConnectWrapAPIError(t *testing.T) {
	err := connect.NewError(connect.CodeInvalidArgument, io.ErrUnexpectedEOF)
	wrapped := WrapAPIError("create note", err, nil)
	if !strings.Contains(wrapped.Error(), "create note: invalid_argument: unexpected EOF") {
		t.Fatalf("wrapped = %v", wrapped)
	}
}

func TestConnectInvocationSelectionPreservesPathQueryAndExplicitTarget(t *testing.T) {
	var selectedPath, selectedQuery string
	selected := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selectedPath, selectedQuery = r.URL.Path, r.URL.RawQuery
		_, _ = io.WriteString(w, "selected")
	}))
	defer selected.Close()
	explicit := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "explicit")
	}))
	defer explicit.Close()
	app := callTestApp(t, selected)
	app.baseOptions = func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{Override: "http://old.invalid/original"} }
	client, initial := NewConnectHTTPClient(app)
	app.baseOptions = func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{Override: selected.URL + "/chosen"} }
	req, err := http.NewRequest(http.MethodPost, initial+"/test.v1.Echo/Echo?cursor=a%2Fb", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if selectedPath != "/chosen/test.v1.Echo/Echo" || selectedQuery != "cursor=a%2Fb" {
		t.Fatalf("selected request path=%q query=%q", selectedPath, selectedQuery)
	}
	req, err = http.NewRequest(http.MethodGet, explicit.URL+"/explicit", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "explicit" {
		t.Fatalf("explicit target response=%q err=%v", body, err)
	}
}

func TestNewConnectHTTPClientRejectsInvalidConfiguration(t *testing.T) {
	httpClient, baseURL := NewConnectHTTPClient(nil)
	if baseURL != "" {
		t.Fatalf("baseURL = %q, want empty", baseURL)
	}
	req := httptest.NewRequest(http.MethodPost, "http://example.test/service/Method", nil)
	if _, err := httpClient.Do(req); err == nil {
		t.Fatal("expected nil app error")
	}

	app := callTestApp(t, httptest.NewServer(http.NotFoundHandler()))
	app.baseOptions = func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{} }
	client := &scenarioConnectHTTPClient{app: app}
	req = httptest.NewRequest(http.MethodPost, "/", nil)
	req.URL = &url.URL{Path: "/relative"}
	if _, err := client.Do(req); err == nil {
		t.Fatal("expected relative URL error")
	}
	if _, err := client.Do(nil); err == nil {
		t.Fatal("expected nil request error")
	}
}

func TestConnectStaysAtSelectedProcedure(t *testing.T) {
	t.Setenv(cliutil.EnvIdentityToken, ordinaryRunToken())
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("foreign endpoint received a redirected call with identity=%t, receipt=%t",
			r.Header.Get(cliutil.HeaderAgentIdentityToken) != "", r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(other.Close)
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/test.v1.Control/Act" {
			t.Errorf("another procedure received the request")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Header.Get(cliutil.HeaderAgentIdentityToken) == "" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") == "" {
			t.Error("selected procedure lost invocation headers")
		}
		http.Redirect(w, r, r.Header.Get("X-Test-Destination"), http.StatusTemporaryRedirect)
	}))
	t.Cleanup(owner.Close)
	client, base := NewConnectHTTPClient(callTestApp(t, owner))
	for _, destination := range []string{"/test.v1.Control/Other", other.URL} {
		req, err := http.NewRequest(http.MethodPost, base+"/test.v1.Control/Act", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Test-Destination", destination)
		req.Header.Set("X-Vrooli-Browser-Grant-Receipt", "fixture")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusTemporaryRedirect {
			t.Errorf("response status %d", res.StatusCode)
		}
	}
}
