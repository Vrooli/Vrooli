package validation

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"workflow-health/internal/execution"
	workflowrun "workflow-health/internal/validationrun"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	scenariovalidationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestDurableRunSurvivesConfiguredBrowserLossAndRetriesSameWorkflowOnRecoveredEndpoint(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	ctx := context.Background()
	var failedEndpointCalls atomic.Int32
	failureEndpoint := newBrowserProviderFixture(t, func(context.Context, *connect.Request[basexecution.ExecuteAdhocRequest]) (*connect.Response[basexecution.ExecuteAdhocResponse], error) {
		failedEndpointCalls.Add(1)
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("configured Device Control endpoint unavailable"))
	}, nil)
	var recoveredValidations atomic.Int32
	recoveryEndpoint := newBrowserProviderFixture(t, func(context.Context, *connect.Request[basexecution.ExecuteAdhocRequest]) (*connect.Response[basexecution.ExecuteAdhocResponse], error) {
		return connect.NewResponse(&basexecution.ExecuteAdhocResponse{ExecutionId: "recovered-execution", Status: basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING}), nil
	}, func(context.Context, *connect.Request[basapi.ValidateWorkflowRequest]) (*connect.Response[basapi.ValidateWorkflowResponse], error) {
		recoveredValidations.Add(1)
		return connect.NewResponse(&basapi.ValidateWorkflowResponse{Result: &basapi.WorkflowValidationResult{Valid: true}}), nil
	})

	target := filepath.Join(t.TempDir(), "sample")
	writeWorkflowJSON(t, filepath.Join(target, "bas", "cases", "saved-workflow.json"), `{"metadata":{"name":"Saved workflow","execution_mode":"observer","labels":{"reset":"none"}},"nodes":[{"id":"read","action":{"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":50}}}]}`)

	dbHandle := db.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, dbHandle, database.SchemaProviderFunc(workflowrun.Schema)))
	ledger := workflowrun.Repository{DB: dbHandle}
	handler := testHandler(t)
	handler.deps.Ledger = ledger

	path, durableHandler := scenariovalidationconnect.NewDurableValidationRunServiceHandler(handler)
	router := http.NewServeMux()
	router.Handle(path, durableHandler)
	workflowHealthServer := httptest.NewServer(router)
	t.Cleanup(workflowHealthServer.Close)
	client := scenariovalidationconnect.NewDurableValidationRunServiceClient(workflowHealthServer.Client(), workflowHealthServer.URL)

	resolver := &recordingBrowserURLResolver{base: failureEndpoint.URL}
	handler.deps.BrowserURLResolver = resolver

	first, err := client.StartValidationRun(ctx, connect.NewRequest(&scenariovalidationv1.StartValidationRunRequest{Scenario: "sample", Path: target, IdempotencyKey: "provider-loss"}))
	require.NoError(t, err)
	failed, err := client.WaitValidationRun(ctx, connect.NewRequest(&scenariovalidationv1.WaitValidationRunRequest{RunId: first.Msg.GetRun().GetRunId(), Timeout: durationpb.New(5 * time.Second)}))
	require.NoError(t, err)
	require.Equal(t, scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_NOT_EVALUATED, failed.Msg.GetRun().GetTerminalResult().GetStatus())
	require.EqualValues(t, 1, failedEndpointCalls.Load(), "one selected workflow reaches the configured failed endpoint")
	storedFailure, err := ledger.Get(ctx, first.Msg.GetRun().GetRunId())
	require.NoError(t, err)
	require.Equal(t, target, storedFailure.Run.Target.Path)
	require.Equal(t, "provider-loss", storedFailure.Run.IdempotencyKey)

	resolver.base = recoveryEndpoint.URL
	second, err := client.StartValidationRun(ctx, connect.NewRequest(&scenariovalidationv1.StartValidationRunRequest{Scenario: "sample", Path: target, IdempotencyKey: "provider-recovered"}))
	require.NoError(t, err)
	recovered, err := client.WaitValidationRun(ctx, connect.NewRequest(&scenariovalidationv1.WaitValidationRunRequest{RunId: second.Msg.GetRun().GetRunId(), Timeout: durationpb.New(5 * time.Second)}))
	require.NoError(t, err)
	// The browser execution must recover, but maturity is a separate assessment of
	// this deliberately minimal fixture and correctly remains FAILED. Do not
	// turn provider execution success into a false maturity pass.
	require.Equalf(t, scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_FAILED, recovered.Msg.GetRun().GetTerminalResult().GetStatus(), "recovered terminal result = %+v; provider validations=%d", recovered.Msg.GetRun().GetTerminalResult(), recoveredValidations.Load())
	require.Equal(t, "maturity_contract", recovered.Msg.GetRun().GetTerminalResult().GetFailureClassification())
	require.EqualValues(t, 1, recoveredValidations.Load())
	require.Equal(t, target, recovered.Msg.GetRun().GetPath(), "retry retains the exact saved workflow root")
	require.NotEmpty(t, recovered.Msg.GetRun().GetTerminalResult().GetNativeDetail())
	native := &structpb.Struct{}
	require.NoError(t, recovered.Msg.GetRun().GetTerminalResult().GetNativeDetail().UnmarshalTo(native))
	require.Equal(t, float64(1), native.GetFields()["execution"].GetStructValue().GetFields()["passed"].GetNumberValue())

	retainedFailure, err := ledger.Get(ctx, first.Msg.GetRun().GetRunId())
	require.NoError(t, err)
	require.Equal(t, first.Msg.GetRun().GetRunId(), retainedFailure.Run.ID)
	require.Equal(t, target, retainedFailure.Run.Target.Path)
	retainedRecovery, err := ledger.Get(ctx, second.Msg.GetRun().GetRunId())
	require.NoError(t, err)
	require.Equal(t, target, retainedRecovery.Run.Target.Path)
	require.NotEqual(t, retainedFailure.Run.ID, retainedRecovery.Run.ID)
}

func TestConfiguredBrowserRejectsUnsupportedEndpointBeforeDispatch(t *testing.T) {
	handler := testHandler(t)
	handler.deps.BrowserURLResolver = &recordingBrowserURLResolver{base: "ftp://device.example/api/v1"}
	_, err := handler.browserClient(context.Background(), "")
	require.Error(t, err)
	require.Contains(t, err.Error(), "HTTP(S) origin")
}

func newBrowserProviderFixture(t *testing.T, execute func(context.Context, *connect.Request[basexecution.ExecuteAdhocRequest]) (*connect.Response[basexecution.ExecuteAdhocResponse], error), validate func(context.Context, *connect.Request[basapi.ValidateWorkflowRequest]) (*connect.Response[basapi.ValidateWorkflowResponse], error)) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	validateHandler := validate
	if validateHandler == nil {
		validateHandler = func(context.Context, *connect.Request[basapi.ValidateWorkflowRequest]) (*connect.Response[basapi.ValidateWorkflowResponse], error) {
			return connect.NewResponse(&basapi.ValidateWorkflowResponse{Result: &basapi.WorkflowValidationResult{Valid: true}}), nil
		}
	}
	mux.Handle(apiconnect.WorkflowsServiceValidateResolvedWorkflowProcedure, connect.NewUnaryHandler(apiconnect.WorkflowsServiceValidateResolvedWorkflowProcedure, validateHandler))
	mux.Handle(apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, connect.NewUnaryHandler(apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, execute))
	mux.Handle(apiconnect.ExecutionsServiceWaitForExecutionProcedure, connect.NewUnaryHandler(apiconnect.ExecutionsServiceWaitForExecutionProcedure, func(context.Context, *connect.Request[basapi.WaitForExecutionRequest]) (*connect.Response[basapi.GetExecutionResponse], error) {
		return connect.NewResponse(&basapi.GetExecutionResponse{Execution: &basexecution.Execution{ExecutionId: "recovered-execution", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, CompletedAt: timestamppb.Now()}}), nil
	}))
	mux.Handle(apiconnect.ExecutionsServiceGetExecutionTimelineProcedure, connect.NewUnaryHandler(apiconnect.ExecutionsServiceGetExecutionTimelineProcedure, func(context.Context, *connect.Request[basapi.GetExecutionTimelineRequest]) (*connect.Response[bastimeline.ExecutionTimeline], error) {
		return connect.NewResponse(completedReadTimeline("recovered-execution")), nil
	}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func TestMissingValidationVerdictNeverExecutes(t *testing.T) {
	var invocations atomic.Int32
	server := newBrowserProviderFixture(t, func(context.Context, *connect.Request[basexecution.ExecuteAdhocRequest]) (*connect.Response[basexecution.ExecuteAdhocResponse], error) {
		invocations.Add(1)
		return nil, connect.NewError(connect.CodeInternal, errors.New("unexpected execution"))
	}, func(context.Context, *connect.Request[basapi.ValidateWorkflowRequest]) (*connect.Response[basapi.ValidateWorkflowResponse], error) {
		return connect.NewResponse(&basapi.ValidateWorkflowResponse{}), nil
	})
	handler := testHandler(t)
	handler.deps.BrowserURLResolver = &recordingBrowserURLResolver{base: server.URL}
	client, err := handler.browserClient(t.Context(), "")
	require.NoError(t, err)
	target := filepath.Join(t.TempDir(), "sample")
	writeWorkflowJSON(t, filepath.Join(target, "bas", "cases", "observer.json"), `{"metadata":{"name":"Observer","execution_mode":"observer"},"nodes":[{"id":"read","action":{"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":50}}}]}`)
	report, err := execution.NewService(client).RunScenario(t.Context(), "sample", target, execution.Options{IncludeExecution: true})
	require.NoError(t, err)
	require.Zero(t, invocations.Load())
	require.Equal(t, 1, report.Summary.Failed)
	require.Contains(t, report.Runs[0].Error, "no validation verdict")
}
