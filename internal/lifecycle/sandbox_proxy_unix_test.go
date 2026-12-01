package lifecycle

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestDisposableIntentUsesFixedPrivateSocketAndOnlyScenario(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "life-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "control.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	got := make(chan map[string]any, 1)
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/disposable-scenario-intents" {
			t.Errorf("request=%s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		got <- body
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"sandbox-contained scenario launch is unavailable; intent was recorded but no host process was started"}`))
	})}
	done := make(chan struct{})
	go func() { defer close(done); _ = server.Serve(listener) }()
	defer func() { _ = server.Close(); <-done }()
	t.Setenv(HostLifecycleSocketEnv, path)
	if err := RunDisposableScenarioIntent(context.Background(), "alpha"); err == nil {
		t.Fatal("client accepted caller-controlled host socket path")
	}
	if err := runDisposableScenarioIntentAt(context.Background(), "alpha", path); err != nil {
		t.Fatal(err)
	}
	if body := <-got; len(body) != 1 || body["scenario"] != "alpha" {
		t.Fatalf("intent body=%#v", body)
	}
}

func TestSandboxScenarioProxyDoesNotFallBackToTcpForPrivateIntent(t *testing.T) {
	t.Setenv(HostLifecycleSocketEnv, "/tmp/not-the-fixed-socket")
	t.Setenv(HostLifecycleBaseEnv, "")
	if _, err := RunScenario(context.Background(), ScenarioRequest{Action: "start", Name: "alpha"}); err == nil || err.Error() == "sandbox host lifecycle transport is unavailable: VROOLI_HOST_LIFECYCLE_BASE is not set" {
		t.Fatalf("sandbox start did not fail through the private transport: %v", err)
	}
	if _, err := RunScenario(context.Background(), ScenarioRequest{Action: "stop", Name: "alpha"}); err == nil || err.Error() != "private sandbox lifecycle control accepts only a scenario start intent" {
		t.Fatalf("unsupported private action result=%v", err)
	}
}
