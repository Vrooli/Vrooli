package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"device-control/cli/browser/internal/appctx"
	"device-control/cli/browser/internal/testutil"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

func TestDo_SetsClientSourceHeader(t *testing.T) {
	// Create a test server that captures headers
	var receivedHeaders http.Header
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"ok": true}`)
	}))
	defer ts.Close()

	// Create a minimal context with the test server URL
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name:           "test-app",
		Version:        "1.0.0",
		AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("Failed to create scenario app: %v", err)
	}

	// Override the API base to point to our test server
	core.APIOverride = ts.URL

	ctx := &appctx.Context{
		Name: "test-app",
		Core: core,
	}

	// Make a request
	statusCode, _, err := Do(ctx, "GET", "/test", nil, nil, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if statusCode != http.StatusOK {
		t.Errorf("Do() status = %d, want %d", statusCode, http.StatusOK)
	}

	// Verify X-Client-Source header was set
	clientSource := receivedHeaders.Get("X-Client-Source")
	if clientSource != "cli" {
		t.Errorf("X-Client-Source header = %q, want %q", clientSource, "cli")
	}
}

func TestDoConfinesNativeCredentialToSelectedLocalTargetRoute(t *testing.T) {
	const token = "aquila-native-target:v1:synthetic"
	const path = "/browser/workspace-targets/f01edd85-3699-4f54-aa17-f927cbc3a8f6/attach"
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/api/v1"+path || r.Header.Get(cliutil.HeaderWorkspaceTargetCredential) != token {
			t.Errorf("unexpected native browser request %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Agent-Identity-Token") != "" {
			t.Error("unrelated caller credentials were sent with the native credential")
		}
		http.Redirect(w, r, "/api/v1/browser/private", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(server.Close)
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name: "bas-browser-native-request-test", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &appctx.Context{Core: core}
	headers := map[string]string{cliutil.HeaderWorkspaceTargetCredential: token,
		"Authorization": "Bearer unrelated", "Cookie": "unused=1", "X-Agent-Identity-Token": "unrelated"}
	status, _, err := Do(ctx, http.MethodPost, path, nil, []byte(`{}`), headers)
	if err != nil || status != http.StatusTemporaryRedirect || requests.Load() != 1 {
		t.Fatalf("native redirect escaped the provider route: HTTP %d, requests %d, error %v", status, requests.Load(), err)
	}
	if _, _, err := Do(ctx, http.MethodPost, "/browser/sessions", nil, []byte(`{}`), headers); err == nil || requests.Load() != 1 {
		t.Fatal("ordinary session route accepted a native credential")
	}
	core.APIOverride = "https://browser-provider.invalid"
	if _, _, err := Do(ctx, http.MethodPost, path, nil, []byte(`{}`), headers); err == nil || requests.Load() != 1 {
		t.Fatal("nonlocal provider URL accepted a native credential")
	}
}

func TestDo_SetsAuthorizationHeader(t *testing.T) {
	var receivedHeaders http.Header
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	// Supply an isolated environment through the same seam production uses.
	const testTokenEnv = "TEST_APP_API_TOKEN"

	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name:              "test-app",
		Version:           "1.0.0",
		AllowAnonymous:    true,
		ExtraTokenEnvVars: []string{testTokenEnv},
	})
	if err != nil {
		t.Fatalf("Failed to create scenario app: %v", err)
	}
	core.APIOverride = ts.URL

	ctx := &appctx.Context{
		Name:         "test-app",
		Core:         core,
		TokenEnvVars: []string{testTokenEnv},
		Environment:  testutil.MapEnv{testTokenEnv: "test-token-123"},
	}

	_, _, err = Do(ctx, "GET", "/test", nil, nil, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}

	auth := receivedHeaders.Get("Authorization")
	if auth != "Bearer test-token-123" {
		t.Errorf("Authorization header = %q, want %q", auth, "Bearer test-token-123")
	}
}

func TestDo_SetsContentTypeForBody(t *testing.T) {
	var receivedHeaders http.Header
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name:           "test-app",
		Version:        "1.0.0",
		AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("Failed to create scenario app: %v", err)
	}
	core.APIOverride = ts.URL

	ctx := &appctx.Context{
		Name: "test-app",
		Core: core,
	}

	// Request with body
	body := []byte(`{"key": "value"}`)
	_, _, err = Do(ctx, "POST", "/test", nil, body, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}

	contentType := receivedHeaders.Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("Content-Type header = %q, want %q", contentType, "application/json")
	}
}

func TestDo_CustomHeaders(t *testing.T) {
	var receivedHeaders http.Header
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name:           "test-app",
		Version:        "1.0.0",
		AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("Failed to create scenario app: %v", err)
	}
	core.APIOverride = ts.URL

	ctx := &appctx.Context{
		Name: "test-app",
		Core: core,
	}

	customHeaders := map[string]string{
		"X-Custom-Header": "custom-value",
	}
	_, _, err = Do(ctx, "GET", "/test", nil, nil, customHeaders)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}

	customHeader := receivedHeaders.Get("X-Custom-Header")
	if customHeader != "custom-value" {
		t.Errorf("X-Custom-Header = %q, want %q", customHeader, "custom-value")
	}

	// X-Client-Source should still be set
	clientSource := receivedHeaders.Get("X-Client-Source")
	if clientSource != "cli" {
		t.Errorf("X-Client-Source header = %q, want %q", clientSource, "cli")
	}
}

func TestDo_NilContext(t *testing.T) {
	_, _, err := Do(nil, "GET", "/test", nil, nil, nil)
	if err == nil {
		t.Error("Do(nil context) should return error")
	}
}

func TestDo_EmptyAPIBase(t *testing.T) {
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name:           "test-app",
		Version:        "1.0.0",
		AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("Failed to create scenario app: %v", err)
	}
	// Don't set API base - leave it empty

	ctx := &appctx.Context{
		Name: "test-app",
		Core: core,
	}

	_, _, err = Do(ctx, "GET", "/test", nil, nil, nil)
	if err == nil {
		t.Error("Do() with empty API base should return error")
	}
}
