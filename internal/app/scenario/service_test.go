package scenarioapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/control"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/orchestrator"
	"github.com/vrooli/vrooli/internal/process"
	scenariomodel "github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

type fakeScenarioOps struct {
	started      []string
	detail       orchestrator.Detail
	detailAtPath string
}

func (f *fakeScenarioOps) StartDetailed(name string, opts lifecycle.StartOptions) (orchestrator.StartResult, error) {
	f.started = append(f.started, name)
	return orchestrator.StartResult{
		Scenario: scenariomodel.Scenario{Slug: name, Manifest: scenariomodel.ServiceManifest{
			Ports: map[string]scenariomodel.Port{
				"api": {EnvVar: "API_PORT", Description: "Backend"},
			},
		}},
		AllocatedPorts:     map[string]int{"api": 8080},
		Details:            scenariomodel.RuntimeDetails{Ports: map[string]int{"API_PORT": 8080}},
		FailedDependencies: nil,
		FailedResources:    []string{"qdrant"},
	}, nil
}

func (f *fakeScenarioOps) RestartDetailed(name string, opts lifecycle.StartOptions) (orchestrator.StartResult, error) {
	return f.StartDetailed(name, opts)
}
func (f *fakeScenarioOps) Inventory() ([]orchestrator.Detail, error) { return nil, nil }
func (f *fakeScenarioOps) InventoryReport() (orchestrator.InventoryReport, error) {
	return orchestrator.InventoryReport{}, nil
}

func (f *fakeScenarioOps) Detail(name string) (orchestrator.Detail, error) {
	if f.detail.Scenario.Slug != "" || f.detail.Details.Status != "" {
		return f.detail, nil
	}
	return orchestrator.Detail{Runtime: process.ScenarioRuntime{}}, nil
}

func (f *fakeScenarioOps) DetailAtPath(_ string, path string) (orchestrator.Detail, error) {
	f.detailAtPath = path
	return f.Detail("")
}

func (f *fakeScenarioOps) StartAll() (control.StartReport, error) {
	return control.StartReport{}, nil
}

func (f *fakeScenarioOps) StopAll() (control.StopReport, error) {
	return control.StopReport{}, nil
}

func (f *fakeScenarioOps) ResolvePort(name, portName string) (orchestrator.ResolvedPort, error) {
	return orchestrator.ResolvedPort{Name: portName, Port: 8080, URL: "http://localhost:8080"}, nil
}

type fakeRunner struct{}

func (fakeRunner) Stop(name string, opts lifecycle.StopOptions) error { return nil }
func (fakeRunner) RunPhaseDetailed(name, phase string, opts lifecycle.PhaseOptions) (lifecycle.PhaseResult, error) {
	return lifecycle.PhaseResult{}, nil
}
func (fakeRunner) RunPhase(name, phase string, opts lifecycle.PhaseOptions) error { return nil }
func (fakeRunner) FreshnessReportByName(name, customPath string) (lifecycle.FreshnessReport, error) {
	return lifecycle.FreshnessReport{}, nil
}

func (fakeRunner) FreshnessInputsByName(name, customPath string) (lifecycle.FreshnessReport, error) {
	return lifecycle.FreshnessReport{Scenario: name, Inputs: &lifecycle.FreshnessInputs{Paths: []string{"packages/shared"}}}, nil
}

func TestFreshnessInputsUsesOwnerResolutionWithoutArtifactVerdict(t *testing.T) {
	got, err := (Service{Runner: fakeRunner{}}).Freshness(FreshnessRequest{Name: "demo", Inputs: true})
	if err != nil || got.Inputs == nil || got.Inputs.Paths[0] != "packages/shared" {
		t.Fatalf("inputs: %+v %v", got, err)
	}
}

func TestSandboxStopForwardsCustomSourceToLifecycleProxy(t *testing.T) {
	var got lifecycle.ScenarioRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode proxy request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"success":true,"action":"stop","name":"alpha"}`))
	}))
	defer server.Close()
	t.Setenv("VROOLI_SANDBOX_MERGED", "/tmp/sandbox/merged")
	t.Setenv(lifecycle.HostLifecycleBaseEnv, server.URL)

	_, err := (Service{}).Stop(StopRequest{Name: "alpha", CustomPath: "/tmp/sandbox/merged/alpha"})
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	want := lifecycle.ScenarioRequest{Action: "stop", Name: "alpha", CustomPath: "/tmp/sandbox/merged/alpha"}
	if got != want {
		t.Fatalf("proxy request = %+v, want %+v", got, want)
	}
}

func (fakeRunner) WaitScenarioContext(_ context.Context, name string, opts lifecycle.WaitOptions) (lifecycle.WaitOutcome, error) {
	return lifecycle.WaitOutcome{Scenario: name, Verdict: lifecycle.WaitVerdictHealthy}, nil
}

func TestStartUsesScenarioOperationsInterface(t *testing.T) {
	ops := &fakeScenarioOps{}
	svc := Service{Scenarios: ops, Runner: fakeRunner{}}

	items, err := svc.Start(StartRequest{Names: []string{"demo"}})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(items) != 1 || items[0].Name != "demo" {
		t.Fatalf("items = %#v", items)
	}
	if len(items[0].Endpoints) != 1 || items[0].Endpoints[0].URL != "http://localhost:8080" {
		t.Fatalf("items[0].Endpoints = %#v", items[0].Endpoints)
	}
	if len(items[0].FailedResources) != 1 || items[0].FailedResources[0] != "qdrant" {
		t.Fatalf("items[0].FailedResources = %#v", items[0].FailedResources)
	}
	if len(ops.started) != 1 || ops.started[0] != "demo" {
		t.Fatalf("started = %#v", ops.started)
	}
}

func TestRestartPreservesLifecycleItemProjection(t *testing.T) {
	items, err := (Service{Scenarios: &fakeScenarioOps{}, Runner: fakeRunner{}}).Restart(RestartRequest{Name: "demo"})
	if err != nil {
		t.Fatalf("Restart: %v", err)
	}
	if len(items) != 1 || items[0].Name != "demo" || items[0].Status != "restarted" {
		t.Fatalf("items = %#v", items)
	}
	if len(items[0].Endpoints) != 1 || items[0].Endpoints[0].URL != "http://localhost:8080" {
		t.Fatalf("items[0].Endpoints = %#v", items[0].Endpoints)
	}
	if len(items[0].FailedResources) != 1 || items[0].FailedResources[0] != "qdrant" {
		t.Fatalf("items[0].FailedResources = %#v", items[0].FailedResources)
	}
}

func TestStatusBuildersPreserveHealthError(t *testing.T) {
	detail := orchestrator.Detail{
		Scenario: scenariomodel.Scenario{Slug: "demo"},
		Details: scenariomodel.RuntimeDetails{
			Status:      "running",
			HealthError: "api_endpoint: invalid health response schema",
		},
	}
	status := BuildStatusDetail(detail)
	if status.HealthError != detail.Details.HealthError {
		t.Fatalf("status HealthError = %q", status.HealthError)
	}
	runtime := BuildRuntimeDataFromDetail(detail)
	if runtime.HealthError != detail.Details.HealthError {
		t.Fatalf("runtime HealthError = %q", runtime.HealthError)
	}
}

func TestBuildStatusDetailDistinguishesFailedStartFromStopped(t *testing.T) {
	detail := orchestrator.Detail{
		Scenario: scenariomodel.Scenario{Slug: "demo"},
		Details:  scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusFailed},
		StartOperation: &lifecycle.StartOperationView{
			Status: scenarioruntime.StartOperationStatusFailed,
			Error:  "ui build failed: lockfile is stale",
		},
	}
	status := BuildStatusDetail(detail)
	if status.Status != "start-failed" {
		t.Fatalf("status = %q, want start-failed", status.Status)
	}
	if status.HealthError != detail.StartOperation.Error {
		t.Fatalf("health error = %q, want %q", status.HealthError, detail.StartOperation.Error)
	}
}

func TestBuildStatusDetailDistinguishesFailedStopFromFailedStart(t *testing.T) {
	detail := orchestrator.Detail{
		Scenario: scenariomodel.Scenario{Slug: "demo"},
		Details:  scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusRunning},
		StartOperation: &lifecycle.StartOperationView{
			Operation: "stop",
			Status:    scenarioruntime.StartOperationStatusFailed,
			Error:     "process termination timed out",
		},
	}
	status := BuildStatusDetail(detail)
	if status.Status != "stop-failed" {
		t.Fatalf("status = %q, want stop-failed", status.Status)
	}
	if status.StartFailureReason != "" || status.StartFailedAt != nil {
		t.Fatalf("stop failure populated start-specific fields: %+v", status)
	}
	if status.StartOperation == nil || status.StartOperation.Operation != "stop" || status.StartOperation.Error != "process termination timed out" {
		t.Fatalf("stop operation evidence was lost: %+v", status.StartOperation)
	}
}

func TestProjectNextActionUsesDurableOperationAndObservedState(t *testing.T) {
	tests := []struct {
		name   string
		detail orchestrator.Detail
		kind   NextActionKind
		reason NextActionReason
		opID   string
	}{
		{name: "healthy running observes", detail: orchestrator.Detail{Details: scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusRunning, Health: scenarioruntime.HealthStatusHealthy}}, kind: NextActionObserve, reason: NextActionReasonHealthyRunning},
		{name: "running without health check observes", detail: orchestrator.Detail{Details: scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusRunning, Health: scenarioruntime.HealthStatusNotConfigured}}, kind: NextActionObserve, reason: NextActionReasonRunningNoHealth},
		{name: "running operation waits", detail: orchestrator.Detail{Details: scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusStarting}, StartOperation: &lifecycle.StartOperationView{OperationID: "op-running", Operation: "start", Status: scenarioruntime.StartOperationStatusRunning}}, kind: NextActionWait, reason: NextActionReasonOperationInProgress, opID: "op-running"},
		{name: "failed start offers retry", detail: orchestrator.Detail{Details: scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusFailed}, StartOperation: &lifecycle.StartOperationView{OperationID: "op-failed", Operation: "start", Status: scenarioruntime.StartOperationStatusFailed}}, kind: NextActionRetry, reason: NextActionReasonStartFailed, opID: "op-failed"},
		{name: "abandoned restart offers retry", detail: orchestrator.Detail{Details: scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusFailed}, StartOperation: &lifecycle.StartOperationView{OperationID: "op-abandoned", Operation: "restart", Status: scenarioruntime.StartOperationStatusAbandoned}}, kind: NextActionRetry, reason: NextActionReasonStartAbandoned, opID: "op-abandoned"},
		{name: "failed stop offers explicit retry", detail: orchestrator.Detail{Details: scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusRunning}, StartOperation: &lifecycle.StartOperationView{OperationID: "op-stop", Operation: "stop", Status: scenarioruntime.StartOperationStatusFailed}}, kind: NextActionRetryStop, reason: NextActionReasonStopFailed, opID: "op-stop"},
		{name: "abandoned stop offers explicit retry", detail: orchestrator.Detail{Details: scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusRunning}, StartOperation: &lifecycle.StartOperationView{OperationID: "op-stop-abandoned", Operation: "stop", Status: scenarioruntime.StartOperationStatusAbandoned}}, kind: NextActionRetryStop, reason: NextActionReasonStopAbandoned, opID: "op-stop-abandoned"},
		{name: "stopped starts", detail: orchestrator.Detail{Details: scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusStopped}}, kind: NextActionStart, reason: NextActionReasonScenarioStopped},
		{name: "unhealthy runtime stays unknown", detail: orchestrator.Detail{Details: scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusRunning, Health: scenarioruntime.HealthStatusUnhealthy}}, kind: NextActionUnknown, reason: NextActionReasonRuntimeUnhealthy},
		{name: "uncertain health stays unknown", detail: orchestrator.Detail{Details: scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusRunning, Health: scenarioruntime.HealthStatusUnknown}}, kind: NextActionUnknown, reason: NextActionReasonHealthUncertain},
		{name: "uncertain runtime stays unknown", detail: orchestrator.Detail{Details: scenariomodel.RuntimeDetails{Status: scenarioruntime.StatusStarting}}, kind: NextActionUnknown, reason: NextActionReasonRuntimeUncertain},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := projectNextAction(tt.detail)
			if got.Kind != tt.kind || got.ReasonCode != tt.reason || got.OperationID != tt.opID {
				t.Fatalf("next action = %+v, want kind=%q reason=%q operation_id=%q", got, tt.kind, tt.reason, tt.opID)
			}
		})
	}
}

func TestPortRejectsSpecificPortWhenRuntimeIsNotRunning(t *testing.T) {
	ops := &fakeScenarioOps{detail: portDetail("starting", 18080)}
	svc := Service{Scenarios: ops, Runner: fakeRunner{}}

	_, err := svc.Port(PortRequest{ScenarioName: "demo", PortName: "API_PORT"})
	if err == nil {
		t.Fatal("Port(API_PORT) error = nil, want non-running runtime error")
	}
	if !strings.Contains(err.Error(), "registry") || !strings.Contains(err.Error(), "starting") {
		t.Fatalf("Port(API_PORT) error = %v, want stale registry context", err)
	}

	resp, err := svc.Port(PortRequest{ScenarioName: "demo", PortName: "API_PORT", JSON: true})
	if err != nil {
		t.Fatalf("Port(API_PORT,json) error = %v", err)
	}
	if resp.Single == nil || resp.Single.Success {
		t.Fatalf("response = %#v, want unsuccessful single-port response", resp)
	}
	if !strings.Contains(resp.Single.Error, "registry") || !strings.Contains(resp.Single.Error, "starting") {
		t.Fatalf("response error = %q, want stale registry context", resp.Single.Error)
	}
	if resp.Single.ErrorCode != "scenario_not_running" {
		t.Fatalf("response error_code = %q, want scenario_not_running", resp.Single.ErrorCode)
	}
}

func TestPortResolvesSpecificPortFromRuntimeDetails(t *testing.T) {
	ops := &fakeScenarioOps{detail: portDetail("running", 18080)}
	svc := Service{Scenarios: ops, Runner: fakeRunner{}}

	resp, err := svc.Port(PortRequest{ScenarioName: "demo", PortName: "api"})
	if err != nil {
		t.Fatalf("Port(api) error = %v", err)
	}
	if resp.Single == nil || !resp.Single.Success {
		t.Fatalf("response = %#v, want successful single-port response", resp)
	}
	if resp.Single.PortName != "API_PORT" || resp.Single.Step != "api" || resp.Single.Port != 18080 {
		t.Fatalf("single = %#v, want API_PORT/api/18080", resp.Single)
	}
}

func TestPortUsesExplicitScenarioPath(t *testing.T) {
	ops := &fakeScenarioOps{detail: portDetail("running", 18080)}
	svc := Service{Scenarios: ops, Runner: fakeRunner{}}

	resp, err := svc.Port(PortRequest{ScenarioName: "demo", PortName: "api", Path: "/tmp/generated/scenarios/demo"})
	if err != nil {
		t.Fatalf("Port(api,path) error = %v", err)
	}
	if resp.Single == nil || !resp.Single.Success {
		t.Fatalf("response = %#v, want successful single-port response", resp)
	}
	if got, want := ops.detailAtPath, "/tmp/generated/scenarios/demo"; got != want {
		t.Fatalf("DetailAtPath path = %q, want %q", got, want)
	}
}

func TestParsePort(t *testing.T) {
	port, err := parsePort("API_PORT=18060\n")
	if err != nil {
		t.Fatalf("parsePort: %v", err)
	}
	if port != 18060 {
		t.Fatalf("port = %d, want 18060", port)
	}
	if _, err := parsePort("not running"); err == nil {
		t.Fatal("expected parse error")
	}
}

func portDetail(status string, port int) orchestrator.Detail {
	manifest := scenariomodel.ServiceManifest{
		Ports: map[string]scenariomodel.Port{
			"api": {EnvVar: "API_PORT", Description: "Backend"},
		},
	}
	return orchestrator.Detail{
		Scenario: scenariomodel.Scenario{Slug: "demo", Manifest: manifest},
		Details: scenariomodel.RuntimeDetails{
			Status: status,
			Ports:  map[string]int{"API_PORT": port},
			PortBindings: []scenariomodel.RuntimePortBinding{
				{Key: "API_PORT", Step: "api", Port: port},
			},
		},
	}
}

func TestStartCeilingPreservesOwner(t *testing.T) {
	parent, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	opts, release, err := startOptionsWithCeiling(lifecycle.StartOptions{Context: parent}, 30)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	want, _ := parent.Deadline()
	got, _ := opts.Context.Deadline()
	if !got.Equal(want) {
		t.Fatalf("deadline = %v, want %v", got, want)
	}
	cancel()
	if opts.Context.Err() != context.Canceled {
		t.Fatal("owner cancellation was lost")
	}
}
