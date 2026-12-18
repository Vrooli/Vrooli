package validation

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	scenariovalidationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	workflowrun "workflow-health/internal/validationrun"
)

func TestDurableRunSurvivesConfiguredBASLossAndRetriesSameWorkflowOnRecoveredEndpoint(t *testing.T) {
	ctx := context.Background()
	var failedEndpointCalls atomic.Int32
	failureEndpoint := newBASProviderFixture(t, func(context.Context, *connect.Request[basexecution.ExecuteAdhocRequest]) (*connect.Response[basexecution.ExecuteAdhocResponse], error) {
		failedEndpointCalls.Add(1)
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("configured BAS endpoint unavailable"))
	}, nil)
	var recoveredValidations atomic.Int32
	recoveryEndpoint := newBASProviderFixture(t, func(context.Context, *connect.Request[basexecution.ExecuteAdhocRequest]) (*connect.Response[basexecution.ExecuteAdhocResponse], error) {
		return connect.NewResponse(&basexecution.ExecuteAdhocResponse{ExecutionId: "recovered-execution", Status: basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING}), nil
	}, func(context.Context, *connect.Request[basapi.ValidateWorkflowRequest]) (*connect.Response[basapi.ValidateWorkflowResponse], error) {
		recoveredValidations.Add(1)
		return connect.NewResponse(&basapi.ValidateWorkflowResponse{}), nil
	})

	target := filepath.Join(t.TempDir(), "sample")
	writeWorkflowJSON(t, filepath.Join(target, "bas", "cases", "saved-workflow.json"), `{"metadata":{"name":"Saved workflow","execution_mode":"observer","labels":{"reset":"none"}},"nodes":[]}`)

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

	original, existed := os.LookupEnv("BROWSER_AUTOMATION_STUDIO_API_BASE")
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv("BROWSER_AUTOMATION_STUDIO_API_BASE", original)
		} else {
			_ = os.Unsetenv("BROWSER_AUTOMATION_STUDIO_API_BASE")
		}
	})
	require.NoError(t, os.Setenv("BROWSER_AUTOMATION_STUDIO_API_BASE", failureEndpoint.URL))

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

	require.NoError(t, os.Setenv("BROWSER_AUTOMATION_STUDIO_API_BASE", recoveryEndpoint.URL))
	second, err := client.StartValidationRun(ctx, connect.NewRequest(&scenariovalidationv1.StartValidationRunRequest{Scenario: "sample", Path: target, IdempotencyKey: "provider-recovered"}))
	require.NoError(t, err)
	recovered, err := client.WaitValidationRun(ctx, connect.NewRequest(&scenariovalidationv1.WaitValidationRunRequest{RunId: second.Msg.GetRun().GetRunId(), Timeout: durationpb.New(5 * time.Second)}))
	require.NoError(t, err)
	// The BAS execution must recover, but maturity is a separate assessment of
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

func TestConfiguredBASRejectsUnsupportedEndpointBeforeDispatch(t *testing.T) {
	t.Setenv("BROWSER_AUTOMATION_STUDIO_API_BASE", "ftp://bas.example/api/v1")
	handler := testHandler(t)
	_, err := handler.basClient(context.Background(), "")
	require.Error(t, err)
	require.Contains(t, err.Error(), "absolute HTTP(S) URL")
}

func newBASProviderFixture(t *testing.T, execute func(context.Context, *connect.Request[basexecution.ExecuteAdhocRequest]) (*connect.Response[basexecution.ExecuteAdhocResponse], error), validate func(context.Context, *connect.Request[basapi.ValidateWorkflowRequest]) (*connect.Response[basapi.ValidateWorkflowResponse], error)) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	validateHandler := validate
	if validateHandler == nil {
		validateHandler = func(context.Context, *connect.Request[basapi.ValidateWorkflowRequest]) (*connect.Response[basapi.ValidateWorkflowResponse], error) {
			return connect.NewResponse(&basapi.ValidateWorkflowResponse{}), nil
		}
	}
	mux.Handle(apiconnect.WorkflowsServiceValidateResolvedWorkflowProcedure, connect.NewUnaryHandler(apiconnect.WorkflowsServiceValidateResolvedWorkflowProcedure, validateHandler))
	mux.Handle(apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, connect.NewUnaryHandler(apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, execute))
	mux.Handle(apiconnect.ExecutionsServiceGetExecutionProcedure, connect.NewUnaryHandler(apiconnect.ExecutionsServiceGetExecutionProcedure, func(context.Context, *connect.Request[basapi.GetExecutionRequest]) (*connect.Response[basapi.GetExecutionResponse], error) {
		return connect.NewResponse(&basapi.GetExecutionResponse{Execution: &basexecution.Execution{ExecutionId: "recovered-execution", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, CompletedAt: timestamppb.Now()}}), nil
	}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}
