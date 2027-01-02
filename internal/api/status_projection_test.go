package api

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"
	scenarioapp "github.com/vrooli/vrooli/internal/app/scenario"
	"github.com/vrooli/vrooli/internal/hostsession"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	cliv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1/cliv1connect"
)

func TestNativeStatusRouteAdaptsCanonicalProjection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port

	root, home := t.TempDir(), t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest(
		"alpha", testscenario.WithDisplayName("Alpha"),
		testscenario.WithPorts(map[string]scenario.Port{"api": {EnvVar: "API_PORT"}}),
	))
	writeAPITestRegistryRuntime(t, home, "alpha", "api", "API_PORT", port)
	app := New(root, home)

	projection, err := (scenarioapp.Service{Scenarios: app.Scenarios}).Status(scenarioapp.StatusRequest{Name: "alpha"})
	if err != nil {
		t.Fatalf("canonical status: %v", err)
	}
	rec := httptest.NewRecorder()
	app.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/scenarios/alpha/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("route status = %d, body = %s", rec.Code, rec.Body.String())
	}
	data := decodeJSONMap(t, rec)["data"].(map[string]any)
	item := projection.Single.Scenario
	if data["name"] != item.Name || data["status"] != item.Status || data["runtime"] != item.Runtime {
		t.Fatalf("native facts = %#v, canonical status = %#v", data, item)
	}
	if int(data["process_count"].(float64)) != item.Processes {
		t.Fatalf("native process_count = %v, canonical processes = %d", data["process_count"], item.Processes)
	}
	nativeNextAction := data["next_action"].(map[string]any)
	if nativeNextAction["kind"] != string(item.NextAction.Kind) || nativeNextAction["reason_code"] != string(item.NextAction.ReasonCode) ||
		(item.NextAction.OperationID != "" && nativeNextAction["operation_id"] != item.NextAction.OperationID) {
		t.Fatalf("native next_action = %#v, canonical next action = %+v", nativeNextAction, item.NextAction)
	}
	if int(data["allocated_ports"].(map[string]any)["API_PORT"].(float64)) != port {
		t.Fatalf("native allocated_ports = %#v, canonical ports = %#v", data["allocated_ports"], projection.Single.Runtime.Ports)
	}
	processes := data["processes"].([]any)
	if len(processes) != len(projection.Single.Runtime.ProcessInfo) || len(processes) != 1 {
		t.Fatalf("native processes = %#v, canonical process records = %#v", processes, projection.Single.Runtime.ProcessInfo)
	}
	record := processes[0].(map[string]any)
	if int(record["pid"].(float64)) != os.Getpid() || record["step_name"] != projection.Single.Runtime.ProcessInfo[0].Step {
		t.Fatalf("native process record = %#v, canonical = %#v", record, projection.Single.Runtime.ProcessInfo[0])
	}

	control := getStatusThroughControlPlane(t, app)
	controlItem := control.GetScenario()
	if controlItem.GetName() != item.Name || controlItem.GetStatus() != item.Status || controlItem.GetRuntime() != item.Runtime || int(controlItem.GetProcesses()) != item.Processes {
		t.Fatalf("control-plane facts = %+v, canonical status = %#v", controlItem, item)
	}
	if int(controlItem.GetPorts()["API_PORT"]) != port {
		t.Fatalf("control-plane ports = %#v, canonical ports = %#v", controlItem.GetPorts(), projection.Single.Runtime.Ports)
	}
	controlNextAction := controlItem.GetNextAction()
	wantNextKind := cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_UNSPECIFIED
	switch item.NextAction.Kind {
	case scenarioapp.NextActionObserve:
		wantNextKind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_OBSERVE
	case scenarioapp.NextActionWait:
		wantNextKind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_WAIT
	case scenarioapp.NextActionStart:
		wantNextKind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_START
	case scenarioapp.NextActionRetry:
		wantNextKind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_RETRY
	case scenarioapp.NextActionRetryStop:
		wantNextKind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_RETRY_STOP
	case scenarioapp.NextActionUnknown:
		wantNextKind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_UNKNOWN
	}
	if controlNextAction == nil || controlNextAction.GetKind() != wantNextKind ||
		controlNextAction.GetReasonCode() != string(item.NextAction.ReasonCode) || controlNextAction.GetOperationId() != item.NextAction.OperationID {
		t.Fatalf("control-plane next_action = %+v, canonical next action = %+v", controlNextAction, item.NextAction)
	}
}

func TestScenarioNextActionMessagePreservesRetryStop(t *testing.T) {
	action := scenarioapp.NextAction{Kind: scenarioapp.NextActionRetryStop, ReasonCode: scenarioapp.NextActionReasonStopFailed, OperationID: "stop-operation"}
	message := scenarioNextActionMessage(action)
	if message.GetKind() != cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_RETRY_STOP || message.GetReasonCode() != string(action.ReasonCode) || message.GetOperationId() != action.OperationID {
		t.Fatalf("API retry-stop action = %+v, want %+v", message, action)
	}
}

func TestNativeStatusRoutePreservesFailedOperationProjection(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest("alpha"))
	app := New(root, home)
	ctx := context.Background()
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	host, err := hostsession.DefaultProvider{}.Current(ctx, home)
	if err != nil {
		store.Close()
		t.Fatalf("host session: %v", err)
	}
	const operationID = "startop-alpha"
	_, err = store.CreateLease(ctx, scenarioruntime.Instance{
		InstanceID: "inst-alpha", Scenario: "alpha", StartOperationID: operationID,
		RuntimeReleaseID: "release-alpha", RuntimeReleaseOperationID: "selection-alpha",
		Variant: "live", Status: scenarioruntime.StatusFailed, Phase: "develop",
		OwnerKind: scenarioruntime.OwnerKindLifecycle, HostBootID: host.BootID, StartedAt: time.Now().UTC(),
	}, scenarioruntime.DefaultHeartbeatTTL)
	if err != nil {
		store.Close()
		t.Fatalf("CreateLease: %v", err)
	}
	op, err := store.BeginStartOperation(ctx, scenarioruntime.StartOperation{OperationID: operationID, Scenario: "alpha", Variant: "live", Operation: "start"})
	if err != nil {
		store.Close()
		t.Fatalf("BeginStartOperation: %v", err)
	}
	finished := time.Now().UTC()
	op.Status = scenarioruntime.StartOperationStatusFailed
	op.Error = "dependency failed"
	op.FinishedAt = &finished
	op.WithSteps([]scenarioruntime.StartOperationStep{{
		Name: "develop", Status: scenarioruntime.StartStepFailed,
		StartedAt: finished.Add(-time.Second), EndedAt: &finished,
		Evidence: map[string]string{"stage": "develop", "category": "execution_failed", "component": "start-api"},
	}})
	if _, err := store.UpdateStartOperation(ctx, op); err != nil {
		store.Close()
		t.Fatalf("UpdateStartOperation: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close store: %v", err)
	}

	projection, err := (scenarioapp.Service{Scenarios: app.Scenarios}).Status(scenarioapp.StatusRequest{Name: "alpha"})
	if err != nil {
		t.Fatalf("canonical status: %v", err)
	}
	rec := httptest.NewRecorder()
	app.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/scenarios/alpha/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("route status = %d, body = %s", rec.Code, rec.Body.String())
	}
	data := decodeJSONMap(t, rec)["data"].(map[string]any)
	item := projection.Single.Scenario
	if item.Status != "start-failed" || item.StartFailureReason != "dependency failed" {
		t.Fatalf("canonical failed projection = %#v", item)
	}
	if data["status"] != item.Status || data["start_failure_reason"] != item.StartFailureReason {
		t.Fatalf("native failed facts = %#v, canonical status = %#v", data, item)
	}
	operation := data["start_operation"].(map[string]any)
	if operation["status"] != string(scenarioruntime.StartOperationStatusFailed) || operation["error"] != "dependency failed" {
		t.Fatalf("native operation = %#v, canonical operation = %#v", operation, item.StartOperation)
	}
	nativeSteps := operation["steps"].([]any)
	if len(nativeSteps) != 1 {
		t.Fatalf("native failure steps = %#v, want one typed failure step", nativeSteps)
	}
	nativeEvidence := nativeSteps[0].(map[string]any)["evidence"].(map[string]any)
	if nativeEvidence["stage"] != "develop" || nativeEvidence["category"] != "execution_failed" || nativeEvidence["component"] != "start-api" {
		t.Fatalf("native failure evidence = %#v", nativeEvidence)
	}
	if data["start_operation_id"] != item.StartOperationID || data["start_failure_reason"] != item.StartFailureReason {
		t.Fatalf("native failure recovery fields = %#v, canonical item = %#v", data, item)
	}

	control := getStatusThroughControlPlane(t, app)
	controlItem, controlOperation := control.GetScenario(), control.GetScenario().GetStartOperation()
	if controlItem.GetStatus() != item.Status || controlItem.GetStartOperationId() != item.StartOperationID {
		t.Fatalf("control-plane failure identity = %+v, canonical item = %#v", controlItem, item)
	}
	if controlItem.GetHealthError() != item.HealthError || controlItem.GetRuntimeReleaseId() != item.RuntimeReleaseID ||
		controlItem.GetRuntimeReleaseOperationId() != item.RuntimeReleaseOperationID {
		t.Fatalf("control-plane failure context = %+v, canonical item = %#v", controlItem, item)
	}
	if controlOperation == nil || controlOperation.GetStatus() != string(item.StartOperation.Status) || controlOperation.GetError() != item.StartOperation.Error ||
		controlOperation.GetVerdict() != item.StartOperation.Verdict || int(controlOperation.GetRecommendedNextCheckSeconds()) != item.StartOperation.RecommendedNextCheckSeconds {
		t.Fatalf("control-plane operation/recovery = %+v, canonical operation = %#v", controlOperation, item.StartOperation)
	}
	if controlOperation.GetOperationId() != item.StartOperation.OperationID || controlOperation.GetFinishedAt() != item.StartOperation.FinishedAt.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("control-plane operation identity/time = %+v, canonical operation = %#v", controlOperation, item.StartOperation)
	}
	controlSteps := controlOperation.GetSteps()
	if len(controlSteps) != len(item.StartOperation.Steps) || len(controlSteps) != 1 {
		t.Fatalf("control-plane failure steps = %+v, canonical steps = %+v", controlSteps, item.StartOperation.Steps)
	}
	controlEvidence := controlSteps[0].GetEvidence()
	for key, want := range item.StartOperation.Steps[0].Evidence {
		if controlEvidence[key] != want {
			t.Errorf("control-plane failure evidence[%q] = %q, want %q", key, controlEvidence[key], want)
		}
	}
}

func getStatusThroughControlPlane(t *testing.T, app *App) *cliv1.ScenarioStatusSingle {
	t.Helper()
	server := httptest.NewServer(app.Router())
	defer server.Close()
	client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
	response, err := client.GetScenarioStatus(context.Background(), connect.NewRequest(&cliv1.GetScenarioStatusRequest{Name: "alpha"}))
	if err != nil {
		t.Fatalf("control-plane GetScenarioStatus: %v", err)
	}
	return response.Msg
}
