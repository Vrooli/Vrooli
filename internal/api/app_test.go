//nolint:goconst // test data deliberately reuses stable API fixture values.
package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/control"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/maintenance"
	"github.com/vrooli/vrooli/internal/process"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/shell/shelltest"
)

// AI_CHECK: GO_MIGRATION_TEST_QUALITY=4 | LAST: 2026-04-13

func TestProjectAPIWriteTimeoutExceedsProgramRuntimeBridgeTimeout(t *testing.T) {
	if ProjectAPIWriteTimeout <= 90*time.Second {
		t.Fatalf("ProjectAPIWriteTimeout = %s, want greater than the 90s Program Runtime bridge timeout", ProjectAPIWriteTimeout)
	}
}

func TestStartAllScenariosEndpointReturnsTypedReport(t *testing.T) {
	app := New(t.TempDir(), t.TempDir())
	app.StartAllScenariosFn = func() (control.StartReport, error) {
		return control.StartReport{
			Started: []control.ResultItem{{Name: "alpha", Message: "Started successfully"}},
			Failed:  []control.ResultItem{{Name: "beta", Error: "boom"}},
			Message: "Started 1 scenarios, 1 failed",
		}, nil
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/scenarios/start-all", nil)
	app.StartAllScenariosEndpoint(rec, req)

	payload := decodeJSONMap(t, rec)
	if payload["success"] != true {
		t.Fatalf("success = %v", payload["success"])
	}
	data, ok := payload["data"].(map[string]any)
	if !ok {
		t.Fatalf("data = %#v", payload["data"])
	}
	if data["message"] != "Started 1 scenarios, 1 failed" {
		t.Fatalf("data.message = %v", data["message"])
	}
	started, ok := data["started"].([]any)
	if !ok || len(started) != 1 {
		t.Fatalf("data.started = %#v", data["started"])
	}
}

func TestStopAllScenariosEndpointReturnsTypedReport(t *testing.T) {
	app := New(t.TempDir(), t.TempDir())
	app.StopAllScenariosFn = func() (control.StopReport, error) {
		return control.StopReport{
			Stopped: []control.ResultItem{{Name: "alpha", Message: "Stopped successfully"}},
			Failed:  []control.ResultItem{},
			Message: "Stopped 1 scenarios, 0 failed",
		}, nil
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/scenarios/stop-all", nil)
	app.StopAllScenariosEndpoint(rec, req)

	payload := decodeJSONMap(t, rec)
	if payload["success"] != true {
		t.Fatalf("success = %v", payload["success"])
	}
	data := payload["data"].(map[string]any)
	if data["message"] != "Stopped 1 scenarios, 0 failed" {
		t.Fatalf("data.message = %v", data["message"])
	}
}

func TestStopScenarioEndpointReturnsTypedMessage(t *testing.T) {
	root := t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDisplayName("alpha"),
		testscenario.WithPorts(map[string]scenario.Port{"api": {EnvVar: "API_PORT"}}),
	))
	app := New(root, t.TempDir())
	app.StopScenarioFn = func(name string) error { return nil }

	rec := httptest.NewRecorder()
	req := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/scenarios/alpha/stop", nil), map[string]string{"name": "alpha"})
	app.StopScenarioEndpoint(rec, req)

	payload := decodeJSONMap(t, rec)
	data := payload["data"].(map[string]any)
	if data["message"] != "Scenario alpha stopped successfully" {
		t.Fatalf("data.message = %v", data["message"])
	}
}

func TestStartAppLogsFailures(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	var logs bytes.Buffer
	logger, _ := logx.New(logx.Options{Component: "vrooli-api", Writer: &logs, Format: logx.FormatJSON})
	originalDefault := slog.Default()
	slog.SetDefault(logger)
	t.Cleanup(func() { slog.SetDefault(originalDefault) })

	app := New(root, home, logger)
	rec := httptest.NewRecorder()
	req := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/apps/missing/start", nil), map[string]string{"name": "missing"})
	app.StartApp(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(logs.String(), `"msg":"Scenario start requested for missing scenario"`) {
		t.Fatalf("expected missing-scenario log, got %q", logs.String())
	}
	if !strings.Contains(logs.String(), `"scenario":"missing"`) {
		t.Fatalf("expected structured scenario field, got %q", logs.String())
	}
}

func TestStartAllScenariosEndpointLogsFailures(t *testing.T) {
	var logs bytes.Buffer
	logger, _ := logx.New(logx.Options{Component: "vrooli-api", Writer: &logs, Format: logx.FormatJSON})
	app := New(t.TempDir(), t.TempDir(), logger)
	app.StartAllScenariosFn = func() (control.StartReport, error) {
		return control.StartReport{}, errors.New("boom")
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/scenarios/start-all", nil)
	app.StartAllScenariosEndpoint(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(logs.String(), `"msg":"Scenario start-all request failed"`) {
		t.Fatalf("expected start-all failure log, got %q", logs.String())
	}
	if !strings.Contains(logs.String(), `"operation":"start_all_scenarios"`) {
		t.Fatalf("expected structured operation field, got %q", logs.String())
	}
}

func TestGetDetailedAppStatusReturnsStoppedPayloadWhenScenarioMissing(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	app := New(root, home)

	rec := httptest.NewRecorder()
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/apps/missing/status", nil), map[string]string{"name": "missing"})
	app.GetDetailedAppStatus(rec, req)

	payload := decodeJSONMap(t, rec)
	data := payload["data"].(map[string]any)
	if data["status"] != "stopped" {
		t.Fatalf("status = %v", data["status"])
	}
	if data["runtime"] != "N/A" {
		t.Fatalf("runtime = %v", data["runtime"])
	}
}

func TestGetAppLogsReturnsTypedPayload(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDisplayName("alpha"),
		testscenario.WithPorts(map[string]scenario.Port{"api": {EnvVar: "API_PORT"}}),
	))
	logPath := filepath.Join(home, ".vrooli", "logs", "alpha.log")
	testkitgo.WriteFile(t, logPath, "first\nsecond\n")

	app := New(root, home)
	rec := httptest.NewRecorder()
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/apps/alpha/logs?lines=1", nil), map[string]string{"name": "alpha"})
	app.GetAppLogs(rec, req)

	payload := decodeJSONMap(t, rec)
	data := payload["data"].(map[string]any)
	if data["scenario"] != "alpha" {
		t.Fatalf("scenario = %v", data["scenario"])
	}
	if !strings.Contains(data["logs"].(string), "second") {
		t.Fatalf("logs = %q", data["logs"])
	}
}

func TestGetAppLogsFallsBackToRetainedRunAndReturnsNotFoundWhenAbsent(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest("alpha"))
	dir, err := process.LifecycleRunLogsDir(home, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"20260101-010000.000000001-111.start.setup.log":     "older run\n",
		"20260102-010000.000000001-111.restart.setup.log":   "latest setup\n",
		"20260102-010000.000000001-111.restart.develop.log": "latest develop\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := New(root, home)
	request := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/apps/alpha/logs?lines=10", nil), map[string]string{"name": "alpha"})
		app.GetAppLogs(rec, req)
		return rec
	}
	rec := request()
	if rec.Code != http.StatusOK {
		t.Fatalf("retained logs status = %d, body = %s", rec.Code, rec.Body.String())
	}
	data := decodeJSONMap(t, rec)["data"].(map[string]any)
	logs := data["logs"].(string)
	for _, want := range []string{"latest setup", "latest develop"} {
		if !strings.Contains(logs, want) {
			t.Errorf("retained logs %q missing %q", logs, want)
		}
	}
	if strings.Contains(logs, "older run") {
		t.Fatalf("retained logs included an older run: %q", logs)
	}
	for _, entry := range []string{"20260101-010000.000000001-111.start.setup.log", "20260102-010000.000000001-111.restart.setup.log", "20260102-010000.000000001-111.restart.develop.log"} {
		if err := os.Remove(filepath.Join(dir, entry)); err != nil {
			t.Fatal(err)
		}
	}
	rec = request()
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing logs status = %d, want 404; body = %s", rec.Code, rec.Body.String())
	}
	if got := decodeJSONMap(t, rec)["error_code"]; got != "scenario_logs_unavailable" {
		t.Fatalf("missing logs error_code = %v", got)
	}
}

func TestListScenariosNativeReturnsScenarioData(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDisplayName("alpha"),
		testscenario.WithPorts(map[string]scenario.Port{"api": {EnvVar: "API_PORT"}}),
	))
	writeAPITestRegistryRuntime(t, home, "alpha", "api", "API_PORT", 18080)

	app := New(root, home)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/scenarios", nil)
	app.Router().ServeHTTP(rec, req)

	payload := decodeJSONMap(t, rec)
	if payload["success"] != true {
		t.Fatalf("success = %v", payload["success"])
	}
	observedAt, ok := payload["observed_at"].(string)
	if !ok {
		t.Fatalf("observed_at = %v, want producer timestamp", payload["observed_at"])
	}
	parsedObservedAt, err := time.Parse(time.RFC3339Nano, observedAt)
	if err != nil || time.Since(parsedObservedAt) > time.Minute || parsedObservedAt.After(time.Now().Add(time.Second)) {
		t.Fatalf("observed_at = %q, want a current RFC3339Nano producer timestamp (parse err: %v)", observedAt, err)
	}
	data := payload["data"].([]any)
	if len(data) != 1 {
		t.Fatalf("len(data) = %d, want 1", len(data))
	}
	if payload["total_scenarios"] != float64(1) {
		t.Fatalf("total_scenarios = %v, want complete producer count 1", payload["total_scenarios"])
	}
	scenario := data[0].(map[string]any)
	if scenario["name"] != "alpha" || scenario["status"] != "running" {
		t.Fatalf("scenario = %#v", scenario)
	}
}

func TestListScenariosNativeIgnoresHiddenScratchWorktrees(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest("alpha"))
	testscenario.WriteScenarioService(t, root, ".alpha-book-facts.abc123", testscenario.ScenarioServiceManifest("alpha"))

	app := New(root, home)
	rec := httptest.NewRecorder()
	app.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/scenarios", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	data := decodeJSONMap(t, rec)["data"].([]any)
	if len(data) != 1 || data[0].(map[string]any)["name"] != "alpha" {
		t.Fatalf("scenario rows = %#v, want only canonical alpha", data)
	}
}

func TestListScenariosNativeOmitsAggregateForPartialDiscovery(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest("alpha"))
	testkitgo.WriteFile(t, filepath.Join(root, "scenarios", "broken", ".vrooli", "service.json"), `{"service":{"name":"broken"},"cli":{"enabled":true,"adapter":{"kind":"unknown"}}}`)

	app := New(root, home)
	rec := httptest.NewRecorder()
	app.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/scenarios", nil))
	payload := decodeJSONMap(t, rec)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := payload["total_scenarios"]; ok {
		t.Fatalf("partial inventory published total_scenarios=%v", payload["total_scenarios"])
	}
	if failures, ok := payload["discovery_failures"].([]any); !ok || len(failures) != 1 {
		t.Fatalf("discovery_failures=%#v, want one surfaced failure", payload["discovery_failures"])
	}
	if data, ok := payload["data"].([]any); !ok || len(data) != 1 {
		t.Fatalf("data=%#v, want the valid partial row retained for inventory consumers", payload["data"])
	}
}

func TestGetScenarioStatusNativeReturnsDetailedScenarioData(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest(
		"alpha",
		testscenario.WithDisplayName("alpha"),
		testscenario.WithPorts(map[string]scenario.Port{"api": {EnvVar: "API_PORT"}}),
	))
	writeAPITestRegistryRuntime(t, home, "alpha", "api", "API_PORT", 18080)

	app := New(root, home)
	rec := httptest.NewRecorder()
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/scenarios/alpha/status", nil), map[string]string{"name": "alpha"})
	app.GetScenarioStatusNative(rec, req)

	payload := decodeJSONMap(t, rec)
	if payload["success"] != true {
		t.Fatalf("success = %v", payload["success"])
	}
	data := payload["data"].(map[string]any)
	if data["name"] != "alpha" || data["status"] != "running" {
		t.Fatalf("data = %#v", data)
	}
}

func TestListResourcesReturnsTypedStatusPayload(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("PATH", "/usr/bin:/bin")
	testscenario.WriteProjectResourceConfig(t, root, "redis", true)
	testresource.WriteExternalCLIResourceFixture(t, root, "redis", shelltest.BashShebang()+"exit 0\n")

	store, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.RecordEngineState(t.Context(), scenarioruntime.EngineState{Engine: "redis", Installed: true, Running: true, Health: "healthy", StatusCode: "ok", Message: "available"}); err != nil {
		t.Fatal(err)
	}

	app := New(root, home)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/resources", nil)
	app.ListResources(rec, req)

	payload := decodeJSONMap(t, rec)
	if payload["success"] != true {
		t.Fatalf("success = %v", payload["success"])
	}
	data := payload["data"].(map[string]any)
	items := data["resources"].([]any)
	if len(items) != 1 {
		t.Fatalf("len(items) = %d, want 1", len(items))
	}
	resource := items[0].(map[string]any)
	if resource["health"] != "healthy" || resource["status_code"] != "ok" || resource["message"] != "available" {
		t.Fatalf("resource = %#v", resource)
	}
}

func TestHandleLifecycleReturnsProjectError(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	testscenario.WriteProjectService(t, root, testscenario.ProjectServiceManifest())

	app := New(root, home)
	rec := httptest.NewRecorder()
	req := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/lifecycle/build", nil), map[string]string{"action": "build"})
	app.HandleLifecycle(rec, req)

	payload := decodeJSONMap(t, rec)
	if payload["success"] != false {
		t.Fatalf("success = %v", payload["success"])
	}
	if !strings.Contains(payload["error"].(string), "native-only") {
		t.Fatalf("error = %v", payload["error"])
	}
}

func TestCollectProcessHealthSnapshotUsesMaintenanceSnapshot(t *testing.T) {
	app := New(t.TempDir(), t.TempDir())
	app.ProcessSnapshotFn = func() (maintenance.ProcessSnapshot, error) {
		return maintenance.ProcessSnapshot{
			ZombieProcesses: 7,
			OrphanProcesses: 4,
		}, nil
	}

	health := app.collectProcessHealthSnapshot()
	if health.ZombieCount != 7 || health.OrphanCount != 4 {
		t.Fatalf("health = %#v", health)
	}
	if health.ZombieStatus != "warning" || health.OrphanStatus != "normal" || health.OverallStatus != "warning" {
		t.Fatalf("health status = %#v", health)
	}
}

func TestGetEnhancedProcessMetricsUsesMaintenanceSnapshot(t *testing.T) {
	app := New(t.TempDir(), t.TempDir())
	app.ProcessSnapshotFn = func() (maintenance.ProcessSnapshot, error) {
		return maintenance.ProcessSnapshot{
			TrackedProcesses: 3,
			RunningTracked:   2,
			ChildProcesses:   5,
			TotalProcesses:   9,
			ZombieProcesses:  1,
			OrphanProcesses:  2,
		}, nil
	}

	metrics := app.getEnhancedProcessMetrics()
	if metrics["tracked_processes"] != 3 || metrics["running_tracked"] != 2 {
		t.Fatalf("metrics = %#v", metrics)
	}
	if metrics["child_processes"] != 5 || metrics["total_processes"] != 9 {
		t.Fatalf("metrics = %#v", metrics)
	}
	if metrics["zombie_processes"] != 1 || metrics["orphan_processes"] != 2 {
		t.Fatalf("metrics = %#v", metrics)
	}
}

// What other programs leave behind is never a reason to call the API gone.
func TestHealthCheckAnswersWhateverElseRunsBadly(t *testing.T) {
	cases := []struct {
		name        string
		snapshot    maintenance.ProcessSnapshot
		wantHTTP    int
		wantStatus  string
		wantZombies int
	}{
		{
			name:        "warning zombies return 200 degraded",
			snapshot:    maintenance.ProcessSnapshot{ZombieProcesses: 18},
			wantHTTP:    http.StatusOK,
			wantStatus:  "degraded",
			wantZombies: 18,
		},
		{
			name:        "a few zombies are ordinary",
			snapshot:    maintenance.ProcessSnapshot{ZombieProcesses: 2},
			wantHTTP:    http.StatusOK,
			wantStatus:  "healthy",
			wantZombies: 2,
		},
		{
			name:        "healthy returns 200 healthy",
			snapshot:    maintenance.ProcessSnapshot{},
			wantHTTP:    http.StatusOK,
			wantStatus:  "healthy",
			wantZombies: 0,
		},
		{
			name:        "many zombies return 200 degraded",
			snapshot:    maintenance.ProcessSnapshot{ZombieProcesses: 50},
			wantHTTP:    http.StatusOK,
			wantStatus:  "degraded",
			wantZombies: 50,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := New(t.TempDir(), t.TempDir())
			snap := tc.snapshot
			app.ProcessSnapshotFn = func() (maintenance.ProcessSnapshot, error) {
				return snap, nil
			}
			rec := httptest.NewRecorder()
			app.HealthCheck(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

			if rec.Code != tc.wantHTTP {
				t.Fatalf("HTTP status = %d, want %d (body=%s)", rec.Code, tc.wantHTTP, rec.Body.String())
			}
			payload := decodeJSONMap(t, rec)
			if payload["status"] != tc.wantStatus {
				t.Fatalf("status = %v, want %q", payload["status"], tc.wantStatus)
			}
			system, ok := payload["system"].(map[string]any)
			if !ok {
				t.Fatalf("system block missing or wrong shape: %v", payload["system"])
			}
			if got := int(system["zombie_processes"].(float64)); got != tc.wantZombies {
				t.Fatalf("zombie_processes = %d, want %d", got, tc.wantZombies)
			}
		})
	}
}

func TestHealthCheckSaysWhenTheAPICannotServe(t *testing.T) {
	root := filepath.Join(t.TempDir(), "gone")
	app := New(root, t.TempDir())
	app.ProcessSnapshotFn = func() (maintenance.ProcessSnapshot, error) { return maintenance.ProcessSnapshot{}, nil }
	rec := httptest.NewRecorder()
	app.HealthCheck(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if payload := decodeJSONMap(t, rec); rec.Code != http.StatusServiceUnavailable || payload["status"] != "unhealthy" {
		t.Fatalf("its folder is gone, and it says %d %v", rec.Code, payload["status"])
	}
}

// An API from before an install can't read the newer record, and every list it
// gives is a failure. "Healthy" would hide that.
func TestHealthCheckSaysWhenTheRecordsCannotBeRead(t *testing.T) {
	home := t.TempDir()
	store, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	gone, leave := context.WithCancel(t.Context())
	leave() // who asks may hang up; that says nothing about the records
	ask := func() (int, map[string]any) {
		app := New(t.TempDir(), home)
		app.ProcessSnapshotFn = func() (maintenance.ProcessSnapshot, error) { return maintenance.ProcessSnapshot{}, nil }
		rec := httptest.NewRecorder()
		app.HealthCheck(rec, httptest.NewRequest(http.MethodGet, "/health", nil).WithContext(gone))
		return rec.Code, decodeJSONMap(t, rec)
	}
	if code, said := ask(); code != http.StatusOK || said["status"] != "healthy" || said["records"] != "ok" {
		t.Fatalf("a readable record: %d %v", code, said)
	}
	path, err := scenarioruntime.DefaultDBPath(home)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", scenarioruntime.SchemaVersion+1)); err != nil {
		t.Fatal(err)
	}
	if code, said := ask(); code != http.StatusOK || said["status"] != "degraded" || said["records"] == "ok" {
		t.Fatalf("a newer record: %d %v", code, said)
	}
}

func decodeJSONMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal response: %v\nbody=%s", err, rec.Body.String())
	}
	return payload
}
