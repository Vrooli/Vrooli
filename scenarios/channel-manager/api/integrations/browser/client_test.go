package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	apiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	basev1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	evidencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/evidence"
	executionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
)

type workflowsHandler struct {
	apiconnect.UnimplementedWorkflowsServiceHandler
	t *testing.T
}

type executionsHandler struct {
	apiconnect.UnimplementedExecutionsServiceHandler
}

func (executionsHandler) GetExecution(_ context.Context, request *connect.Request[apiv1.GetExecutionRequest]) (*connect.Response[apiv1.GetExecutionResponse], error) {
	if request.Msg.ExecutionId == "" && request.Header().Get("Idempotency-Key") == "channel-manager/action-1" {
		missing := connect.NewError(connect.CodeNotFound, fmt.Errorf("missing"))
		missing.Meta().Set(evidenceHeader, "unverified")
		return nil, missing
	}
	return connect.NewResponse(&apiv1.GetExecutionResponse{Execution: &executionv1.Execution{ExecutionId: request.Msg.GetExecutionId(), Status: basev1.ExecutionStatus_EXECUTION_STATUS_COMPLETED}}), nil
}

func (executionsHandler) GetExecutionReplayPackage(_ context.Context, _ *connect.Request[apiv1.GetExecutionArtifactsRequest]) (*connect.Response[evidencev1.ReplayPackage], error) {
	return connect.NewResponse(&evidencev1.ReplayPackage{}), nil
}

func (h workflowsHandler) ExecuteWorkflow(_ context.Context, request *connect.Request[apiv1.ExecuteWorkflowRequest]) (*connect.Response[apiv1.ExecuteWorkflowResponse], error) {
	require.Equal(h.t, "workflow-1", request.Msg.GetWorkflowId())
	require.Equal(h.t, int32(7), request.Msg.GetWorkflowVersion())
	require.Equal(h.t, "channel-manager/action-1", request.Header().Get("Idempotency-Key"))
	require.Equal(h.t, "profile-1", request.Msg.GetParameters().GetSessionProfileId())
	require.Nil(h.t, request.Msg.GetParameters().SaveSessionProfileId)
	require.Empty(h.t, request.Msg.GetParameters().GetVariables())
	require.Equal(h.t, "action-1", request.Msg.GetParameters().GetInitialParams()["ACTION_ID"].GetStringValue())
	res := connect.NewResponse(&apiv1.ExecuteWorkflowResponse{ExecutionId: "execution-1"})
	res.Header().Set(evidenceHeader, "unverified")
	return res, nil
}

func TestDispatchSendsOnlyActionAndProfileReferences(t *testing.T) {
	path, handler := apiconnect.NewWorkflowsServiceHandler(workflowsHandler{t: t})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	mux.Handle(apiconnect.NewExecutionsServiceHandler(executionsHandler{}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := newClient(server.Client(), server.URL)
	executionID, artifacts, err := client.Dispatch(context.Background(), "profile-1", "workflow-1@7", "action-1")
	require.NoError(t, err)
	require.Equal(t, "execution-1", executionID)
	require.Empty(t, artifacts)
}

func TestDispatchRejectsMissingReferences(t *testing.T) {
	client := &Client{}
	_, _, err := client.Dispatch(context.Background(), "", "workflow-1", "action-1")
	require.Error(t, err)
}

func TestInspectReturnsOnlyGenericExecutionProjection(t *testing.T) {
	path, handler := apiconnect.NewExecutionsServiceHandler(executionsHandler{})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := newClient(server.Client(), server.URL)
	review, err := client.Inspect(context.Background(), "execution-1")
	require.NoError(t, err)
	require.Equal(t, "execution-1", review.ExecutionID)
	require.Equal(t, "execution_status_completed", review.Status)
	require.Empty(t, review.ArtifactRefs)
}

func TestBrowserOwnerSocketDispatchUsesSelectedInstance(t *testing.T) {
	if !localhttp.Supported {
		t.Skip("private listener is unavailable on this platform")
	}
	variant := fmt.Sprintf("dispatch-%d-%d", os.Getpid(), time.Now().UnixNano())
	cliutil.SetInstanceOverride("device-control", variant)
	t.Cleanup(func() { cliutil.SetInstanceOverride("device-control", "") })
	listener, err := localhttp.Listen(cliutil.InstanceSlug("device-control", variant))
	require.NoError(t, err)
	path := listener.Addr().String()
	handler := http.NewServeMux()
	handler.Handle(apiconnect.NewWorkflowsServiceHandler(workflowsHandler{t: t}))
	handler.Handle(apiconnect.NewExecutionsServiceHandler(executionsHandler{}))
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localhttp.IsOwner(r.Context()) {
			t.Error("browser command missed owner ingress")
		}
		handler.ServeHTTP(w, r)
	})}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
		if err := <-done; err != http.ErrServerClosed {
			t.Error(err)
		}
		_ = os.Remove(path + ".lock")
	})
	id, _, err := NewClient().Dispatch(t.Context(), "profile-1", "workflow-1@7", "action-1")
	require.NoError(t, err)
	require.Equal(t, "execution-1", id)
}

type reviewFixture struct {
	executionsHandler
	executionID, packageID, manifestID string
}

func (h reviewFixture) GetExecution(context.Context, *connect.Request[apiv1.GetExecutionRequest]) (*connect.Response[apiv1.GetExecutionResponse], error) {
	return connect.NewResponse(&apiv1.GetExecutionResponse{Execution: &executionv1.Execution{ExecutionId: h.executionID, Status: basev1.ExecutionStatus_EXECUTION_STATUS_FAILED, Error: new("sensitive internal diagnostics")}}), nil
}

func (h reviewFixture) GetExecutionReplayPackage(context.Context, *connect.Request[apiv1.GetExecutionArtifactsRequest]) (*connect.Response[evidencev1.ReplayPackage], error) {
	return connect.NewResponse(&evidencev1.ReplayPackage{ExecutionId: h.packageID, Evidence: &evidencev1.EvidenceManifest{ExecutionId: h.manifestID, Artifacts: []*evidencev1.ArtifactManifest{{Id: "artifact-ok"}, {Id: "file:///private"}}}}), nil
}

func TestInspectRequiresMatchingRunAndRedactsOwnerDiagnostics(t *testing.T) {
	for _, fixture := range []reviewFixture{
		{executionID: "other", packageID: "run", manifestID: "run"},
		{executionID: "run", packageID: "other", manifestID: "run"},
		{executionID: "run", packageID: "run", manifestID: "other"},
		{executionID: "run", packageID: "run", manifestID: "run"},
	} {
		_, handler := apiconnect.NewExecutionsServiceHandler(fixture)
		server := httptest.NewServer(handler)
		review, err := newClient(server.Client(), server.URL).Inspect(t.Context(), "run")
		server.Close()
		if fixture.executionID != "run" || fixture.packageID != "run" || fixture.manifestID != "run" {
			require.Error(t, err)
			require.Empty(t, review.ArtifactRefs)
			continue
		}
		require.NoError(t, err)
		require.NotContains(t, review.Failure, "sensitive")
		require.Equal(t, []string{"artifact-ok"}, review.ArtifactRefs)
	}
}

func TestOlderOwnerReceivesNoExecution(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != apiconnect.ExecutionsServiceGetExecutionProcedure {
			t.Errorf("attempted unsafe request %s", r.URL.Path)
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	_, _, err := newClient(server.Client(), server.URL).Dispatch(t.Context(), "profile-1", "workflow-1@7", "action-1")
	require.Error(t, err)
}
