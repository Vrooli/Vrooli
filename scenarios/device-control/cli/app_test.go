package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/cli-core/cliutil"
)

func TestActuateUsesOneAuthorizedRequestWhenAlreadyRunning(t *testing.T) {
	requests := make(chan string, 8)
	requestPaths := func() []string {
		paths := make([]string, len(requests))
		for index := range paths {
			paths[index] = <-requests
		}
		return paths
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/health" {
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
			return
		}
		if r.Header.Get(cliutil.HeaderInvocationCommand) != "device actuate" || r.Header.Get(cliutil.HeaderInvocationID) == "" {
			t.Error("missing actuation invocation metadata")
		}
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("missing configured authorization")
		}
		var body struct {
			Key       string `json:"key"`
			Lease     string `json:"lease_token"`
			Transport string `json:"transport"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Key != "DPAD_CENTER" || body.Lease != "held-lease" || body.Transport != "wireless" {
			t.Errorf("actuation payload = %+v", body)
		}
		_, _ = w.Write([]byte(`{"audit":{"id":"fixture-actuation","outcome":"success"}}`))
	}))
	defer server.Close()
	t.Setenv("VROOLI_CLI_CONFIG_DIR", t.TempDir())
	t.Setenv("DEVICE_CONTROL_API_TOKEN", "fixture-token")

	args := []string{"--api-base", server.URL, "device", "actuate", "fixture-tv", "--key", "DPAD_CENTER", "--lease", "held-lease", "--transport", "wireless", "--json"}
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Run(args); err != nil {
		t.Fatal(err)
	}
	if got, want := requestPaths(), []string{"POST /api/v1/devices/fixture-tv/actuate"}; !slices.Equal(got, want) {
		t.Fatalf("normal actuation requests = %v, want %v", got, want)
	}

	if err := app.Run(append([]string{"--auto-start"}, args...)); err != nil {
		t.Fatal(err)
	}
	if got, want := requestPaths(), []string{"GET /health", "POST /api/v1/devices/fixture-tv/actuate"}; !slices.Equal(got, want) {
		t.Fatalf("auto-start actuation requests = %v, want %v", got, want)
	}
}

func TestActuateValueJSONPreservesTypedValue(t *testing.T) {
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/devices/fixture-tv/actuate" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, body)
		_, _ = w.Write([]byte(`{"audit":{"id":"fixture-actuation","outcome":"success"}}`))
	}))
	defer server.Close()
	t.Setenv("VROOLI_CLI_CONFIG_DIR", t.TempDir())
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"--api-base", server.URL, "device", "actuate", "fixture-tv", "--property", "volume", "--value-json", "0.25", "--lease", "held-lease", "--json"}); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 1 || bodies[0]["value"] != 0.25 || bodies[0]["property"] != "volume" {
		t.Fatalf("typed actuation body = %#v", bodies)
	}
	for _, args := range [][]string{
		{"--api-base", server.URL, "device", "actuate", "fixture-tv", "--property", "volume", "--value", "1", "--value-json", "1", "--lease", "held-lease", "--json"},
		{"--api-base", server.URL, "device", "actuate", "fixture-tv", "--property", "volume", "--value-json", "{bad", "--lease", "held-lease", "--json"},
	} {
		if err := app.Run(args); err == nil {
			t.Fatalf("args %v should have been rejected", args)
		}
	}
	if len(bodies) != 1 {
		t.Fatalf("rejected actuation requests reached the API: %#v", bodies)
	}
}

func TestDesktopCommandsParseWithoutAPIOrUndeclaredFlags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.json")
	if err := os.WriteFile(path, []byte(`{"unknown_field":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"open", "act", "stop", "capture-activation", "read-activation"} {
		app, err := NewApp()
		if err != nil {
			t.Fatal(err)
		}
		err = app.Run([]string{"desktop", op, "--socket", "/nonexistent-owner.sock", "--request", path, "--json"})
		if err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Fatalf("%s: expected typed JSON rejection, got %v", op, err)
		}
	}
}

// TestNewAppConstructs is the smoke gate: NewApp() must succeed against
// the cli-core wiring declared in app.go. This catches the most common
// regression class — a misconfigured StandardScenarioOptions or a missing
// dependency from cli-core — before any tests touch real commands.
func TestNewAppConstructs(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp() error: %v", err)
	}
	if app == nil || app.core == nil || app.core.CLI == nil {
		t.Fatal("NewApp() returned an incomplete app")
	}
}

// TestRunVersion exercises a non-API command path through cli-core.
// --version must succeed and must NOT trigger the NeedsAPI preflight
// (which would try to reach the configured API base and fail in CI).
func TestRunVersion(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp() error: %v", err)
	}
	if err := app.Run([]string{"--version"}); err != nil {
		t.Fatalf("app.Run(--version) error: %v", err)
	}
}

// TestRunHelp exercises cli-core's help renderer through the scenario
// app's wiring. Help is rendered to stdout by cli-core; we only verify
// Run returns without error. The presence of each registered command in
// the actual help surface is covered by cli-core's own tests.
func TestRunHelp(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp() error: %v", err)
	}
	if err := app.Run([]string{"--help"}); err != nil {
		t.Fatalf("app.Run(--help) error: %v", err)
	}
}

// TestMetadata pins the values app.go declares — appName must match the
// scenario id (post-substitution), appVersion must be non-empty.
// Catches accidental edits that decouple the binary identity from the
// scenario it belongs to.
func TestMetadata(t *testing.T) {
	if strings.TrimSpace(appName) == "" {
		t.Fatal("appName must not be empty")
	}
	if strings.TrimSpace(appVersion) == "" {
		t.Fatal("appVersion must not be empty")
	}
}

func TestLocalDeviceCommandsUseInstanceOwnerSocket(t *testing.T) {
	if !localhttp.Supported {
		t.Skip("requires owner sockets")
	}
	cliapptest.IsolateAgentEnvironment(t)
	t.Setenv("VROOLI_CLI_CONFIG_DIR", t.TempDir())
	for _, key := range []string{"DEVICE_CONTROL_API_BASE_URL", "API_BASE_URL", "VITE_API_BASE_URL", "DEVICE_CONTROL_API_URL", "VROOLI_API_BASE_URL", "DEVICE_CONTROL_API_PORT"} {
		t.Setenv(key, "")
	}
	t.Setenv("DEVICE_CONTROL_API_TOKEN", "fixture")
	variant := fmt.Sprintf("fixture%d", time.Now().UnixNano())
	listener, err := localhttp.Listen(cliutil.InstanceSlug(appName, variant))
	if err != nil {
		t.Fatal(err)
	}
	defer cliutil.SetInstanceOverride(appName, "")
	seen := make(chan string, 10)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localhttp.IsOwner(r.Context()) || r.Header.Get("Authorization") != "" {
			t.Error("expected owner-only request without credentials")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/health" {
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
			return
		}
		seen <- r.Method + " " + r.URL.Path
		_, _ = w.Write([]byte(`{"devices":[]}`))
	})}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
		if err := <-done; err != http.ErrServerClosed {
			t.Error(err)
		}
		_ = os.Remove(listener.Addr().String() + ".lock")
	})
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"--instance", variant, "device", "list", "--json"}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 {
		t.Fatalf("expected exactly one inventory request, got %d", len(seen))
	}
	if got := <-seen; got != "GET /api/v1/devices" {
		t.Fatalf("unexpected request %q", got)
	}
}
