package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/gpu"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/health"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	resourceplan "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/resources"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/secrets"
)

// mockRuntime implements Runtime for testing.
type mockRuntime struct {
	statuses       map[string]health.Status
	ports          map[string]map[string]int
	telemetryPath  string
	uploadURL      string
	manifest       *manifest.Manifest
	appDataDir     string
	fs             infra.FileSystem
	secretStore    *secrets.Manager
	shutdownCalled atomic.Bool
	startCalled    bool
	telemetryLogs  []string
	telemetryData  []map[string]interface{}
	gpuStatus      gpu.Status
	runtimeInfo    RuntimeInfo
}

type managedResourceLogRuntime struct {
	*mockRuntime
	logPath string
}

func (m *managedResourceLogRuntime) ResourceLogPath(resource string) (string, bool) {
	if resource != "managed-db" {
		return "", false
	}
	return m.logPath, true
}

type providerObservationRuntime struct {
	*mockRuntime
	observations map[string]resourceplan.ProviderObservation
}

func (m *providerObservationRuntime) ProviderObservations() map[string]resourceplan.ProviderObservation {
	return m.observations
}

type authenticationModeRuntime struct {
	*mockRuntime
	selected string
}

type readinessEventRuntime struct {
	*mockRuntime
	changes  chan struct{}
	ready    atomic.Bool
	statuses map[string]health.Status
}

func (m *readinessEventRuntime) StatusChanges() <-chan struct{} { return m.changes }
func (m *readinessEventRuntime) ServiceStatuses() map[string]health.Status {
	if m.statuses != nil {
		return m.statuses
	}
	return map[string]health.Status{"api": {Ready: m.ready.Load()}}
}

func (m *authenticationModeRuntime) AuthenticationStatus() map[string]interface{} {
	return map[string]interface{}{"mode": m.selected, "state": "offline_ready"}
}

func (m *authenticationModeRuntime) AuthenticationModeOptions() []map[string]interface{} {
	return []map[string]interface{}{{"mode": "personal_local", "selected": m.selected == "personal_local"}}
}

func (m *authenticationModeRuntime) SelectAuthenticationMode(_ context.Context, mode string) (map[string]interface{}, error) {
	m.selected = mode
	return m.AuthenticationStatus(), nil
}

func (m *authenticationModeRuntime) RollbackAuthenticationMode(_ context.Context) (map[string]interface{}, error) {
	m.selected = "personal_local"
	return m.AuthenticationStatus(), nil
}

func (m *mockRuntime) Shutdown(ctx context.Context) error {
	m.shutdownCalled.Store(true)
	return nil
}

func (m *mockRuntime) ServiceStatuses() map[string]health.Status {
	return m.statuses
}

func (m *mockRuntime) PortMap() map[string]map[string]int {
	return m.ports
}

func (m *mockRuntime) TelemetryPath() string {
	return m.telemetryPath
}

func (m *mockRuntime) TelemetryUploadURL() string {
	return m.uploadURL
}

func (m *mockRuntime) Manifest() *manifest.Manifest {
	return m.manifest
}

func (m *mockRuntime) AppDataDir() string {
	return m.appDataDir
}

func (m *mockRuntime) FileSystem() infra.FileSystem {
	return m.fs
}

func (m *mockRuntime) SecretStore() SecretStore {
	return m.secretStore
}

func (m *mockRuntime) StartServicesIfReady() {
	m.startCalled = true
}

func (m *mockRuntime) RecordTelemetry(event string, details map[string]interface{}) error {
	m.telemetryLogs = append(m.telemetryLogs, event)
	copyDetails := make(map[string]interface{}, len(details))
	for key, value := range details {
		copyDetails[key] = value
	}
	m.telemetryData = append(m.telemetryData, copyDetails)
	return nil
}

func (m *mockRuntime) GPUStatus() gpu.Status {
	return m.gpuStatus
}

func (m *mockRuntime) ValidateBundle() *BundleValidationResult {
	return &BundleValidationResult{Valid: true}
}

func (m *mockRuntime) RuntimeInfo() RuntimeInfo {
	return m.runtimeInfo
}

// testRuntime creates a mock runtime configured for testing.
func testRuntime(t *testing.T, m *manifest.Manifest) *mockRuntime {
	t.Helper()

	if m == nil {
		m = &manifest.Manifest{
			SchemaVersion: "desktop.v0.1",
			Target:        "desktop",
			App:           manifest.App{Name: "test-app", Version: "1.0.0"},
			IPC:           manifest.IPC{Host: "127.0.0.1", Port: 47710, AuthTokenRel: "runtime/auth-token"},
			Telemetry:     manifest.Telemetry{File: "telemetry.jsonl"},
			Services: []manifest.Service{
				{
					ID:   "api",
					Type: "api",
					Binaries: map[string]manifest.Binary{
						"linux-x64": {Path: "bin/api"},
					},
					Health:    manifest.HealthCheck{Type: "http", Path: "/health", PortName: "http"},
					Readiness: manifest.ReadinessCheck{Type: "port_open", PortName: "http"},
					Ports: &manifest.ServicePorts{
						Requested: []manifest.PortRequest{{Name: "http", Range: manifest.PortRange{Min: 47000, Max: 48000}}},
					},
					LogDir: "logs/api.log",
				},
			},
		}
	}

	appData := t.TempDir()
	fs := infra.RealFileSystem{}

	return &mockRuntime{
		statuses:      map[string]health.Status{"api": {Ready: true, Message: "ready"}},
		ports:         map[string]map[string]int{"api": {"http": 47001}},
		telemetryPath: filepath.Join(appData, "telemetry.jsonl"),
		uploadURL:     "",
		manifest:      m,
		appDataDir:    appData,
		fs:            fs,
		secretStore:   secrets.NewManager(m),
		gpuStatus: gpu.Status{
			Available: true,
			Method:    "mock",
			Reason:    "test",
		},
		runtimeInfo: RuntimeInfo{
			InstanceID:   "test-instance",
			StartedAt:    time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC),
			AppDataDir:   appData,
			BundleRoot:   "/tmp/bundle",
			DryRun:       false,
			ManifestHash: "abc123",
		},
	}
}

func TestHandleHealth(t *testing.T) {
	rt := testRuntime(t, nil)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()

	mux := testMux(rt, "test-token")
	mux.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("handleHealth() status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if body["status"] != "ok" {
		t.Errorf("handleHealth() status = %v, want 'ok'", body["status"])
	}

	if body["services"].(float64) != 1 {
		t.Errorf("handleHealth() services = %v, want 1", body["services"])
	}
}

func TestHandleProviderObservations(t *testing.T) {
	base := testRuntime(t, nil)
	rt := &providerObservationRuntime{mockRuntime: base, observations: map[string]resourceplan.ProviderObservation{
		"vault": {DeploymentMode: "bundled", ProviderTier: "tier1-local-vrooli", Readiness: "ready", SafeRouteClass: "shared-resource"},
	}}
	mux := testMux(rt, "test-token")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/provider-observations", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("provider observations status = %d, want 200", w.Code)
	}
	var body struct {
		Observations map[string]resourceplan.ProviderObservation `json:"observations"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Observations["vault"].SafeRouteClass != "shared-resource" {
		t.Fatalf("provider observations = %#v", body.Observations)
	}
}

func TestHandleReady(t *testing.T) {
	t.Run("all services ready", func(t *testing.T) {
		rt := testRuntime(t, nil)

		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		w := httptest.NewRecorder()

		mux := testMux(rt, "test-token")
		mux.ServeHTTP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		var body map[string]interface{}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode response: %v", err)
		}

		if body["ready"] != true {
			t.Errorf("handleReady() ready = %v, want true", body["ready"])
		}

		gpuInfo, ok := body["gpu"].(map[string]interface{})
		if !ok {
			t.Fatalf("handleReady() gpu missing or wrong type")
		}
		if gpuInfo["available"] != true {
			t.Errorf("handleReady() gpu.available = %v, want true", gpuInfo["available"])
		}
		reqs, ok := gpuInfo["requirements"].(map[string]interface{})
		if !ok {
			t.Fatalf("handleReady() gpu.requirements missing or wrong type")
		}
		if reqs["api"] != nil {
			t.Errorf("handleReady() expected no gpu requirement for api, got %v", reqs["api"])
		}
	})

	t.Run("service not ready", func(t *testing.T) {
		rt := testRuntime(t, nil)
		rt.statuses["api"] = health.Status{Ready: false, Message: "starting"}

		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		w := httptest.NewRecorder()

		mux := testMux(rt, "test-token")
		mux.ServeHTTP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		var body map[string]interface{}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode response: %v", err)
		}

		if body["ready"] != false {
			t.Errorf("handleReady() ready = %v, want false", body["ready"])
		}
	})
}

func TestHandleReadyWaitReturnsOnStatusNotification(t *testing.T) {
	base := testRuntime(t, nil)
	rt := &readinessEventRuntime{mockRuntime: base, changes: make(chan struct{}, 1)}
	mux := testMux(rt, "test-token")
	req := httptest.NewRequest(http.MethodGet, "/readyz/wait?timeout_ms=1000", nil)
	w := httptest.NewRecorder()

	go func() {
		time.Sleep(20 * time.Millisecond)
		rt.ready.Store(true)
		rt.changes <- struct{}{}
	}()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var body map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode readiness response: %v", err)
	}
	if body["ready"] != true {
		t.Fatalf("ready = %v, want true", body["ready"])
	}
}

func TestHandleReadyWaitValidatesTimeout(t *testing.T) {
	base := testRuntime(t, nil)
	rt := &readinessEventRuntime{mockRuntime: base, changes: make(chan struct{}, 1)}
	mux := testMux(rt, "test-token")
	for _, raw := range []string{"0", "120001", "invalid"} {
		req := httptest.NewRequest(http.MethodGet, "/readyz/wait?timeout_ms="+raw, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("timeout_ms=%q status=%d, want 400", raw, w.Code)
		}
	}
}

func TestHandleReadyWaitCanReturnWhenCriticalServicesAreReady(t *testing.T) {
	critical := true
	noncritical := false
	base := testRuntime(t, &manifest.Manifest{
		SchemaVersion: "desktop.v0.1", Target: "desktop", App: manifest.App{Name: "test-app", Version: "1.0.0"},
		Services: []manifest.Service{{ID: "api", Critical: &critical}, {ID: "worker", Critical: &noncritical}},
	})
	rt := &readinessEventRuntime{mockRuntime: base, changes: make(chan struct{}, 1), statuses: map[string]health.Status{
		"api": {Ready: true}, "worker": {Ready: false, Message: "still starting"},
	}}
	mux := testMux(rt, "test-token")

	criticalReq := httptest.NewRequest(http.MethodGet, "/readyz/wait?timeout_ms=100&critical_only=true", nil)
	criticalResp := httptest.NewRecorder()
	mux.ServeHTTP(criticalResp, criticalReq)
	var criticalBody map[string]interface{}
	if err := json.Unmarshal(criticalResp.Body.Bytes(), &criticalBody); err != nil {
		t.Fatalf("decode critical readiness: %v", err)
	}
	if criticalBody["ready"] != true {
		t.Fatalf("critical ready = %v, want true", criticalBody["ready"])
	}

	snapshot := httptest.NewRecorder()
	mux.ServeHTTP(snapshot, httptest.NewRequest(http.MethodGet, "/readyz?critical_only=true", nil))
	if err := json.Unmarshal(snapshot.Body.Bytes(), &criticalBody); err != nil || criticalBody["ready"] != true {
		t.Fatalf("private readiness did not match the startup gate: %v", err)
	}
	fullReq := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	fullResp := httptest.NewRecorder()
	mux.ServeHTTP(fullResp, fullReq)
	var fullBody map[string]interface{}
	if err := json.Unmarshal(fullResp.Body.Bytes(), &fullBody); err != nil {
		t.Fatalf("decode full readiness: %v", err)
	}
	if fullBody["ready"] != false {
		t.Fatalf("all-services ready = %v, want false", fullBody["ready"])
	}
}

func TestHandleStatus(t *testing.T) {
	rt := testRuntime(t, &manifest.Manifest{
		SchemaVersion: "desktop.v0.1",
		Target:        "desktop",
		App:           manifest.App{Name: "test-app", Version: "1.0.0"},
		IPC:           manifest.IPC{Host: "127.0.0.1", Port: 47710, AuthTokenRel: "runtime/auth-token"},
		Authentication: &manifest.AuthenticationProfile{
			Version: 1, Mode: "personal_local", HumanSignIn: "disabled", Offline: true,
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/status", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()

	mux := testMux(rt, "test-token")
	mux.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("handleStatus() status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if body["instance_id"] != "test-instance" {
		t.Errorf("handleStatus() instance_id = %v, want test-instance", body["instance_id"])
	}
	if body["app_name"] != "test-app" {
		t.Errorf("handleStatus() app_name = %v, want test-app", body["app_name"])
	}
	if body["app_version"] != "1.0.0" {
		t.Errorf("handleStatus() app_version = %v, want 1.0.0", body["app_version"])
	}
	if body["manifest_hash"] != "abc123" {
		t.Errorf("handleStatus() manifest_hash = %v, want abc123", body["manifest_hash"])
	}
	authentication, ok := body["authentication"].(map[string]interface{})
	if !ok || authentication["mode"] != "personal_local" || authentication["offline"] != true {
		t.Errorf("handleStatus() authentication = %#v, want personal_local offline profile", body["authentication"])
	}
	authenticationStatus, ok := body["authentication_status"].(map[string]interface{})
	if !ok || authenticationStatus["state"] != "declared" {
		t.Errorf("handleStatus() authentication_status = %#v, want declared profile state", body["authentication_status"])
	}
}

func TestAuthenticationModeRoutesAreProtectedAndExplicit(t *testing.T) {
	base := testRuntime(t, nil)
	rt := &authenticationModeRuntime{mockRuntime: base, selected: "personal_local"}
	handler := testHandler(rt, "test-token")

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/authentication/modes", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized mode list status = %d, want %d", unauthorized.Code, http.StatusUnauthorized)
	}

	list := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/authentication/modes", nil)
	request.Header.Set("Authorization", "Bearer test-token")
	handler.ServeHTTP(list, request)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), "personal_local") {
		t.Fatalf("mode list status/body = %d/%s", list.Code, list.Body.String())
	}

	selectResponse := httptest.NewRecorder()
	selectRequest := httptest.NewRequest(http.MethodPost, "/authentication/mode", strings.NewReader(`{"mode":"local_multi_user"}`))
	selectRequest.Header.Set("Authorization", "Bearer test-token")
	handler.ServeHTTP(selectResponse, selectRequest)
	if selectResponse.Code != http.StatusOK || rt.selected != "local_multi_user" {
		t.Fatalf("mode select status/body = %d/%s, selected=%q", selectResponse.Code, selectResponse.Body.String(), rt.selected)
	}

	rollback := httptest.NewRecorder()
	rollbackRequest := httptest.NewRequest(http.MethodPost, "/authentication/rollback", nil)
	rollbackRequest.Header.Set("Authorization", "Bearer test-token")
	handler.ServeHTTP(rollback, rollbackRequest)
	if rollback.Code != http.StatusOK || rt.selected != "personal_local" {
		t.Fatalf("mode rollback status/body = %d/%s, selected=%q", rollback.Code, rollback.Body.String(), rt.selected)
	}
}

func TestHandlePorts(t *testing.T) {
	rt := testRuntime(t, nil)

	req := httptest.NewRequest(http.MethodGet, "/ports", nil)
	w := httptest.NewRecorder()

	mux := testMux(rt, "test-token")
	mux.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	services, ok := body["services"].(map[string]interface{})
	if !ok {
		t.Fatalf("handlePorts() services not a map")
	}

	apiPorts, ok := services["api"].(map[string]interface{})
	if !ok {
		t.Fatalf("handlePorts() api ports not a map")
	}

	if apiPorts["http"].(float64) != 47001 {
		t.Errorf("handlePorts() api.http = %v, want 47001", apiPorts["http"])
	}
}

func TestHandleLogs(t *testing.T) {
	t.Run("returns log content", func(t *testing.T) {
		rt := testRuntime(t, nil)

		logPath := filepath.Join(rt.appDataDir, "logs", "api.log")
		if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
			t.Fatal(err)
		}
		logContent := "line1\nline2\nline3\nline4\nline5"
		if err := os.WriteFile(logPath, []byte(logContent), 0o644); err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(http.MethodGet, "/logs/tail?serviceId=api&lines=3", nil)
		w := httptest.NewRecorder()

		mux := testMux(rt, "test-token")
		mux.ServeHTTP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("handleLogs() status = %d, body = %s", resp.StatusCode, string(body))
		}

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read log response: %v", err)
		}
		if got, want := string(body), "line3\nline4\nline5"; got != want {
			t.Errorf("handleLogs() tail = %q, want exactly %q", got, want)
		}
		if got := resp.Header.Get("Content-Type"); got != "text/plain" {
			t.Errorf("handleLogs() content type = %q, want text/plain", got)
		}
	})

	t.Run("tails managed resource log through the shared response path", func(t *testing.T) {
		base := testRuntime(t, nil)
		logPath := filepath.Join(base.appDataDir, "resources", "managed-db", "logs", "service.log")
		if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(logPath, []byte("first\nsecond\nthird"), 0o644); err != nil {
			t.Fatal(err)
		}
		rt := &managedResourceLogRuntime{mockRuntime: base, logPath: logPath}
		req := httptest.NewRequest(http.MethodGet, "/logs/tail?serviceId=resource%3Amanaged-db&lines=2", nil)
		w := httptest.NewRecorder()
		testMux(rt, "test-token").ServeHTTP(w, req)

		resp := w.Result()
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK || string(body) != "second\nthird" || resp.Header.Get("Content-Type") != "text/plain" {
			t.Fatalf("managed resource log response = %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), body)
		}
	})

	t.Run("rejects unknown managed resource", func(t *testing.T) {
		base := testRuntime(t, nil)
		rt := &managedResourceLogRuntime{mockRuntime: base, logPath: filepath.Join(base.appDataDir, "unused.log")}
		req := httptest.NewRequest(http.MethodGet, "/logs/tail?serviceId=resource%3Aunknown", nil)
		w := httptest.NewRecorder()
		testMux(rt, "test-token").ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "unknown managed resource") {
			t.Fatalf("unknown resource response = %d %q", w.Code, w.Body.String())
		}
	})

	t.Run("rejects unknown service", func(t *testing.T) {
		rt := testRuntime(t, nil)

		req := httptest.NewRequest(http.MethodGet, "/logs/tail?serviceId=unknown", nil)
		w := httptest.NewRecorder()

		mux := testMux(rt, "test-token")
		mux.ServeHTTP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("handleLogs() status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
		}
	})

	t.Run("rejects log dir that is a directory", func(t *testing.T) {
		rt := testRuntime(t, nil)

		logDir := filepath.Join(rt.appDataDir, "logs", "api.log")
		if err := os.MkdirAll(logDir, 0o755); err != nil {
			t.Fatalf("failed creating directory for log dir test: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "/logs/tail?serviceId=api&lines=5", nil)
		w := httptest.NewRecorder()

		mux := testMux(rt, "test-token")
		mux.ServeHTTP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("handleLogs() status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
		}

		body, _ := io.ReadAll(resp.Body)
		if !strings.Contains(string(body), "directory") {
			t.Fatalf("handleLogs() unexpected body: %q", string(body))
		}
	})

	t.Run("rejects service without log file configured", func(t *testing.T) {
		m := &manifest.Manifest{
			SchemaVersion: "desktop.v0.1",
			Target:        "desktop",
			App:           manifest.App{Name: "test-app", Version: "1.0.0"},
			IPC:           manifest.IPC{Host: "127.0.0.1", Port: 47710, AuthTokenRel: "runtime/auth-token"},
			Telemetry:     manifest.Telemetry{File: "telemetry.jsonl"},
			Services: []manifest.Service{
				{
					ID:        "api",
					Type:      "api",
					Binaries:  map[string]manifest.Binary{"linux-x64": {Path: "bin/api"}},
					Health:    manifest.HealthCheck{Type: "http", Path: "/health", PortName: "http"},
					Readiness: manifest.ReadinessCheck{Type: "port_open", PortName: "http"},
					LogDir:    "",
				},
			},
		}
		rt := testRuntime(t, m)
		logPath := filepath.Join(rt.appDataDir, "resources", "api", "logs", "service.log")
		if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(logPath, []byte("bundled api log"), 0o644); err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(http.MethodGet, "/logs/tail?serviceId=api", nil)
		w := httptest.NewRecorder()

		mux := testMux(rt, "test-token")
		mux.ServeHTTP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("handleLogs() status = %d, want %d", resp.StatusCode, http.StatusOK)
		}

		body, _ := io.ReadAll(resp.Body)
		if !strings.Contains(string(body), "bundled api log") {
			t.Fatalf("handleLogs() expected conventional service log, got %q", string(body))
		}
	})

	t.Run("rejects when log file missing", func(t *testing.T) {
		rt := testRuntime(t, nil)

		req := httptest.NewRequest(http.MethodGet, "/logs/tail?serviceId=api&lines=5", nil)
		w := httptest.NewRecorder()

		mux := testMux(rt, "test-token")
		mux.ServeHTTP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("handleLogs() status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
		}

		body, _ := io.ReadAll(resp.Body)
		if !strings.Contains(string(body), "log path unavailable") {
			t.Fatalf("handleLogs() expected log path unavailable error, got %q", string(body))
		}
	})

	t.Run("defaults to 200 lines when not provided", func(t *testing.T) {
		rt := testRuntime(t, nil)

		lines := make([]string, 0, 250)
		for i := 1; i <= 250; i++ {
			lines = append(lines, fmt.Sprintf("line%d", i))
		}
		logContent := strings.Join(lines, "\n")

		logPath := filepath.Join(rt.appDataDir, "logs", "api.log")
		if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(logPath, []byte(logContent), 0o644); err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(http.MethodGet, "/logs/tail?serviceId=api", nil)
		w := httptest.NewRecorder()

		mux := testMux(rt, "test-token")
		mux.ServeHTTP(w, req)

		resp := w.Result()
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("handleLogs() status = %d, body = %s", resp.StatusCode, string(body))
		}

		body, _ := io.ReadAll(resp.Body)
		bodyStr := string(body)
		if !strings.HasPrefix(bodyStr, "line51\n") {
			t.Fatalf("handleLogs() should start from line51 when defaulting to 200 lines, got prefix %q", bodyStr[:12])
		}
		if !strings.Contains(bodyStr, "line250") {
			t.Fatalf("handleLogs() missing last line, got %q", bodyStr)
		}
	})
}

func TestCredentialRoutesRequireAuthAndNeverReturnValues(t *testing.T) {
	required := true
	manifestWithCredential := &manifest.Manifest{
		SchemaVersion: "desktop.v0.1",
		Target:        "desktop",
		App:           manifest.App{Name: "credential-test", Version: "1.0.0"},
		IPC:           manifest.IPC{Host: "127.0.0.1", Port: 47710, AuthTokenRel: "runtime/auth-token"},
		Secrets: []manifest.Secret{{
			ID:        "openrouter-api-key",
			LogicalID: "provider/openrouter",
			Field:     "api-key",
			Required:  &required,
		}},
	}
	rt := testRuntime(t, manifestWithCredential)
	secretValue := "value-must-not-cross-the-control-api"
	rt.secretStore.Set(map[string]string{"openrouter-api-key": secretValue})
	server := NewServer(rt, "test-token")

	call := func(method, path, body, token string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		mux := http.NewServeMux()
		server.RegisterHandlers(mux)
		server.AuthMiddleware(mux).ServeHTTP(w, req)
		return w
	}

	for _, path := range []string{
		"/credentials/list",
		"/credentials/doctor",
		"/credentials/status?identity=provider%2Fopenrouter&field=api-key",
		"/credentials/resolve?identity=provider%2Fopenrouter&field=api-key",
		"/credentials/provision",
		"/credentials/delete",
		"/credentials/recovery/export",
		"/credentials/recovery/restore",
	} {
		w := call(http.MethodGet, path, `{"identity":"provider/openrouter","field":"api-key","value":"`+secretValue+`"}`, "")
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s without auth status = %d, want %d", path, w.Code, http.StatusUnauthorized)
		}
		if strings.Contains(w.Body.String(), secretValue) {
			t.Errorf("%s without auth echoed the credential value", path)
		}
	}

	list := call(http.MethodGet, "/credentials/list", "", "test-token")
	if list.Code != http.StatusOK || strings.Contains(list.Body.String(), secretValue) {
		t.Fatalf("credential list status/body unsafe: status=%d body=%s", list.Code, list.Body.String())
	}

	provision := call(http.MethodPost, "/credentials/provision", `{"identity":"provider/openrouter","field":"api-key","value":"new-secret"}`, "test-token")
	if provision.Code != http.StatusCreated || strings.Contains(provision.Body.String(), "new-secret") {
		t.Fatalf("credential provision status/body unsafe: status=%d body=%s", provision.Code, provision.Body.String())
	}

	status := call(http.MethodGet, "/credentials/status?identity=provider%2Fopenrouter&field=api-key", "", "test-token")
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"configured":true`) || strings.Contains(status.Body.String(), "new-secret") {
		t.Fatalf("credential status unexpected or leaked value: status=%d body=%s", status.Code, status.Body.String())
	}

	resolved := call(http.MethodGet, "/credentials/resolve?identity=provider%2Fopenrouter&field=api-key", "", "test-token")
	if resolved.Code != http.StatusOK || !strings.Contains(resolved.Body.String(), `"value":"new-secret"`) {
		t.Fatalf("credential resolve status/body unexpected: status=%d body=%s", resolved.Code, resolved.Body.String())
	}

	deleted := call(http.MethodPost, "/credentials/delete", `{"identity":"provider/openrouter","field":"api-key"}`, "test-token")
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("credential delete status = %d, body=%s", deleted.Code, deleted.Body.String())
	}
	missing := call(http.MethodGet, "/credentials/resolve?identity=provider%2Fopenrouter&field=api-key", "", "test-token")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("resolved deleted credential status = %d, want %d", missing.Code, http.StatusNotFound)
	}

	doctor := call(http.MethodGet, "/credentials/doctor", "", "test-token")
	if doctor.Code != http.StatusOK || strings.Contains(doctor.Body.String(), secretValue) || strings.Contains(doctor.Body.String(), "new-secret") {
		t.Fatalf("credential doctor status/body unsafe: status=%d body=%s", doctor.Code, doctor.Body.String())
	}

	telemetry, err := json.Marshal(rt.telemetryData)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(telemetry), secretValue) || strings.Contains(string(telemetry), "provider/openrouter") {
		t.Fatalf("credential telemetry leaked value or identity-to-value context: %s", telemetry)
	}

	undeclared := call(http.MethodPost, "/credentials/provision", `{"identity":"provider/unknown","field":"api-key","value":"new-secret"}`, "test-token")
	if undeclared.Code != http.StatusForbidden || strings.Contains(undeclared.Body.String(), "new-secret") {
		t.Fatalf("undeclared credential status/body unsafe: status=%d body=%s", undeclared.Code, undeclared.Body.String())
	}
}

// A live control listener does not imply that a service which has already
// exited can become ready. Return its bounded failure code immediately.
func TestHandleReadyWaitReturnsTerminalFailure(t *testing.T) {
	rt := &readinessEventRuntime{mockRuntime: testRuntime(t, nil), changes: make(chan struct{}), statuses: map[string]health.Status{
		"pending": {Message: "starting"},
		"api":     {StartupFailure: 85},
	}}
	mux := testMux(rt, "test-token")
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/readyz/wait?timeout_ms=30000", nil).WithContext(ctx)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, req)
	var value struct {
		Ready   bool
		Failure int `json:"startup_failure"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil || value.Ready || value.Failure != 85 {
		t.Fatalf("terminal response %q, decode %v", response.Body.String(), err)
	}
}
