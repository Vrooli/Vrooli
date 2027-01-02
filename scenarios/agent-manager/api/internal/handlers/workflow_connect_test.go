package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"connectrpc.com/connect"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

type workflowConnectStub struct {
	orchestration.WorkflowService
	execution     *domain.WorkflowExecution
	listedRequest orchestration.ListWorkflowExecutionsRequest
	start         orchestration.StartWorkflowExecutionRequest
	waits         int
	cancels       []orchestration.WorkflowExecutionOperationRequest
	cancelByKey   []orchestration.WorkflowExecutionCancelByKeyRequest
}

func (s *workflowConnectStub) StartWorkflowExecution(_ context.Context, r orchestration.StartWorkflowExecutionRequest) (*domain.WorkflowExecution, error) {
	s.start = r
	return s.execution, nil
}

func (s *workflowConnectStub) GetWorkflowExecution(context.Context, uuid.UUID) (*domain.WorkflowExecution, error) {
	return s.execution, nil
}

func (s *workflowConnectStub) WaitWorkflowExecution(context.Context, uuid.UUID, time.Duration) (*orchestration.WaitWorkflowExecutionResult, error) {
	s.waits++
	return &orchestration.WaitWorkflowExecutionResult{Execution: s.execution, TimedOut: true}, nil
}

func (s *workflowConnectStub) ListWorkflowExecutionRuns(context.Context, uuid.UUID) ([]*domain.WorkflowNodeAttempt, error) {
	return nil, nil
}

func (s *workflowConnectStub) ListWorkflowExecutions(_ context.Context, r orchestration.ListWorkflowExecutionsRequest) ([]*domain.WorkflowExecution, error) {
	s.listedRequest = r
	if s.execution == nil {
		return nil, nil
	}
	return []*domain.WorkflowExecution{s.execution}, nil
}

func TestWorkflowConnectListByIdempotencyKeyForwardsExactFilterBeforePagination(t *testing.T) {
	id := uuid.New()
	stub := &workflowConnectStub{execution: &domain.WorkflowExecution{ID: id, Owner: "swarm-manager", WorkflowKey: "swarm-manager/phased-plan-drain", IdempotencyKey: "accepted-start"}}
	h := NewAgentManagerConnectHandler(&Handler{svc: orchestration.HandlerServices{WorkflowService: stub}})
	_, handler := apiconnect.NewAgentManagerServiceHandler(h)
	server := httptest.NewServer(handler)
	defer server.Close()
	client := apiconnect.NewAgentManagerServiceClient(server.Client(), server.URL)
	response, err := client.ListWorkflowExecutions(context.Background(), connect.NewRequest(&apipb.ListWorkflowExecutionsRequest{
		Owner: "swarm-manager", WorkflowKey: "swarm-manager/phased-plan-drain", IdempotencyKey: "accepted-start", Limit: 1, Offset: 900,
	}))
	require.NoError(t, err)
	require.Len(t, response.Msg.Executions, 1)
	require.Equal(t, id.String(), response.Msg.Executions[0].Id)
	require.Equal(t, "accepted-start", stub.listedRequest.IdempotencyKey)
	require.Equal(t, 900, stub.listedRequest.Offset)
}

func (s *workflowConnectStub) CancelWorkflowExecution(_ context.Context, r orchestration.WorkflowExecutionOperationRequest) (*orchestration.WorkflowExecutionOperationResult, error) {
	s.cancels = append(s.cancels, r)
	return &orchestration.WorkflowExecutionOperationResult{Execution: s.execution, Idempotent: true}, nil
}

func (s *workflowConnectStub) CancelWorkflowExecutionByIdempotencyKey(_ context.Context, r orchestration.WorkflowExecutionCancelByKeyRequest) (*orchestration.WorkflowExecutionCancelByKeyResult, error) {
	s.cancelByKey = append(s.cancelByKey, r)
	return &orchestration.WorkflowExecutionCancelByKeyResult{Fenced: true}, nil
}

func TestWorkflowCancellationFenceHandlerRestrictsGCTAndReturnsFenceReceipt(t *testing.T) {
	stub := &workflowConnectStub{}
	h := New(orchestration.HandlerServices{WorkflowService: stub})
	router := mux.NewRouter()
	h.RegisterRoutes(router)

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/workflow-executions/cancel-by-idempotency-key", strings.NewReader(`{"owner":"git-control-tower","workflowKey":"git-control-tower/staged-message","idempotencyKey":"key-1","operationKey":"cancel/key-1","reason":"operator cancelled"}`))
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || len(stub.cancelByKey) != 1 {
		t.Fatalf("fence handler status=%d calls=%d body=%s", response.Code, len(stub.cancelByKey), response.Body.String())
	}
	if got := stub.cancelByKey[0]; got.Owner != "git-control-tower" || got.WorkflowKey != "git-control-tower/staged-message" || got.IdempotencyKey != "key-1" || got.OperationKey != "cancel/key-1" || got.Reason != "operator cancelled" {
		t.Fatalf("fence request=%+v", got)
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result["fenced"] != true {
		t.Fatalf("fence response=%v err=%v", result, err)
	}

	response = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/api/v1/workflow-executions/cancel-by-idempotency-key", strings.NewReader(`{"owner":"other","workflowKey":"other/workflow","idempotencyKey":"key-2","operationKey":"cancel/key-2"}`))
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || len(stub.cancelByKey) != 1 {
		t.Fatalf("unowned workflow reached fence service: status=%d calls=%d body=%s", response.Code, len(stub.cancelByKey), response.Body.String())
	}
}

type delayedWorkflowWaitStub struct {
	workflowConnectStub
	delay time.Duration
}

func (s *delayedWorkflowWaitStub) WaitWorkflowExecution(ctx context.Context, _ uuid.UUID, _ time.Duration) (*orchestration.WaitWorkflowExecutionResult, error) {
	select {
	case <-time.After(s.delay):
		return &orchestration.WaitWorkflowExecutionResult{Execution: s.execution}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestWorkflowWaitSurvivesServerWriteTimeout(t *testing.T) {
	for _, protocol := range []string{"REST", "Connect"} {
		t.Run(protocol, func(t *testing.T) {
			id := uuid.New()
			stub := &delayedWorkflowWaitStub{
				workflowConnectStub: workflowConnectStub{execution: &domain.WorkflowExecution{ID: id, Status: domain.WorkflowExecutionSucceeded}},
				delay:               150 * time.Millisecond,
			}
			h := New(orchestration.HandlerServices{WorkflowService: stub})
			router := mux.NewRouter()
			h.RegisterRoutes(router)
			path, connectHandler := apiconnect.NewAgentManagerServiceHandler(NewAgentManagerConnectHandler(h))
			router.Handle(apiconnect.AgentManagerServiceWaitWorkflowExecutionProcedure, LongWaitResponse(connectHandler)).Methods(http.MethodPost)
			router.PathPrefix(path).Handler(connectHandler)
			router.HandleFunc("/ordinary", func(w http.ResponseWriter, _ *http.Request) {
				time.Sleep(stub.delay)
				_, _ = w.Write([]byte("ordinary response"))
			})
			server := httptest.NewUnstartedServer(router)
			server.Config.WriteTimeout = 25 * time.Millisecond
			server.Start()
			defer server.Close()
			client := server.Client()
			client.Timeout = 2 * time.Second
			if protocol == "REST" {
				response, err := client.Post(server.URL+"/api/v1/workflow-executions/"+id.String()+"/wait", "application/json", strings.NewReader(`{"executionId":"`+id.String()+`","timeoutSeconds":1}`))
				require.NoError(t, err)
				defer response.Body.Close()
				body, err := io.ReadAll(response.Body)
				require.NoError(t, err)
				require.Equal(t, http.StatusOK, response.StatusCode)
				var result apipb.WaitWorkflowExecutionResponse
				require.NoError(t, protojson.Unmarshal(body, &result))
				require.Equal(t, id.String(), result.Execution.Id)
				require.False(t, result.TimedOut)
			} else {
				c := apiconnect.NewAgentManagerServiceClient(client, server.URL)
				result, err := c.WaitWorkflowExecution(context.Background(), connect.NewRequest(&apipb.WaitWorkflowExecutionRequest{ExecutionId: id.String(), TimeoutSeconds: 1}))
				require.NoError(t, err)
				require.Equal(t, id.String(), result.Msg.Execution.Id)
				require.False(t, result.Msg.TimedOut)
			}
			require.Empty(t, stub.cancels, "waiting must not cancel the server-owned workflow")
			response, err := client.Post(server.URL+"/ordinary", "text/plain", nil)
			if response != nil {
				response.Body.Close()
			}
			require.Error(t, err, "ordinary responses must retain the server write deadline")
		})
	}
}

func TestWorkflowConnectPreservesPreferencesAndExplicitZeroRetries(t *testing.T) {
	for _, test := range []struct {
		name    string
		retries *int32
	}{
		{"inherit", nil},
		{"no retries", proto.Int32(0)},
	} {
		t.Run(test.name, func(t *testing.T) {
			execution := &domain.WorkflowExecution{ID: uuid.New(), Owner: "example", WorkflowKey: "example/check", Status: domain.WorkflowExecutionRunning}
			stub := &workflowConnectStub{execution: execution}
			h := NewAgentManagerConnectHandler(&Handler{svc: orchestration.HandlerServices{WorkflowService: stub}})
			_, handler := apiconnect.NewAgentManagerServiceHandler(h)
			server := httptest.NewServer(handler)
			defer server.Close()
			client := apiconnect.NewAgentManagerServiceClient(server.Client(), server.URL)
			grant := &domainpb.WorkflowEngagementGrant{MaxTokens: 500, MaxWallTimeSeconds: 90, MaxRetries: test.retries, AllowedEffects: []string{"read"}}
			prefs := &domainpb.ExecutionPreferences{PreferredRunner: "test-runner", Model: "test-model", Effort: "low"}
			_, err := client.StartWorkflowExecution(t.Context(), connect.NewRequest(&apipb.StartWorkflowExecutionRequest{
				Owner: execution.Owner, WorkflowKey: execution.WorkflowKey, Input: structpb.NewStringValue("test"),
				IdempotencyKey: "check", EngagementGrant: grant, ExecutionPreferences: prefs,
			}))
			require.NoError(t, err)
			require.NotNil(t, stub.start.EngagementGrant)
			require.Equal(t, test.retries != nil, stub.start.EngagementGrant.RetryLimitSet)
			execution.EngagementGrant = stub.start.EngagementGrant
			execution.ExecutionPreferences = stub.start.ExecutionPreferences
			got, err := client.GetWorkflowExecution(t.Context(), connect.NewRequest(&apipb.GetWorkflowExecutionRequest{ExecutionId: execution.ID.String()}))
			require.NoError(t, err)
			require.True(t, proto.Equal(grant, got.Msg.Execution.EngagementGrant))
			require.True(t, proto.Equal(prefs, got.Msg.Execution.ExecutionPreferences))
		})
	}
}

func TestWorkflowConnectStartReadResultAndWait(t *testing.T) {
	id := uuid.New()
	s := &workflowConnectStub{execution: &domain.WorkflowExecution{ID: id, Owner: "web-search", WorkflowKey: "web-search/research", Status: domain.WorkflowExecutionRunning, Input: json.RawMessage(`{"query":"q"}`), Output: json.RawMessage(`{"result":{"summary":"evidence"}}`)}}
	h := NewAgentManagerConnectHandler(&Handler{svc: orchestration.HandlerServices{WorkflowService: s}})
	_, handler := apiconnect.NewAgentManagerServiceHandler(h)
	server := httptest.NewServer(handler)
	defer server.Close()
	c := apiconnect.NewAgentManagerServiceClient(server.Client(), server.URL)
	input, _ := structpb.NewValue(map[string]any{"query": "q"})
	req := connect.NewRequest(&apipb.StartWorkflowExecutionRequest{Owner: "web-search", WorkflowKey: "web-search/research", Input: input, IdempotencyKey: "stable"})
	req.Header().Set(cliutil.HeaderAgentIdentityToken, "forwarded-token")
	started, err := c.StartWorkflowExecution(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, id.String(), started.Msg.Execution.Id)
	require.Nil(t, started.Msg.Execution.Input)
	require.Equal(t, "stable", s.start.IdempotencyKey)
	require.Equal(t, domain.WorkflowInitiatorAgent, s.start.Initiator)
	require.Equal(t, "forwarded-token", s.start.IdentityToken)
	got, err := c.GetWorkflowExecution(context.Background(), connect.NewRequest(&apipb.GetWorkflowExecutionRequest{ExecutionId: id.String()}))
	require.NoError(t, err)
	require.Nil(t, got.Msg.Execution.Output)
	_, err = c.GetWorkflowExecutionResult(context.Background(), connect.NewRequest(&apipb.GetWorkflowExecutionResultRequest{ExecutionId: id.String()}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	result, err := c.GetWorkflowExecutionResult(context.Background(), connect.NewRequest(&apipb.GetWorkflowExecutionResultRequest{ExecutionId: id.String(), ExplicitlyAuthorized: true}))
	require.NoError(t, err)
	require.NotNil(t, result.Msg.Execution.Output)
	waited, err := c.WaitWorkflowExecution(context.Background(), connect.NewRequest(&apipb.WaitWorkflowExecutionRequest{ExecutionId: id.String(), TimeoutSeconds: 30}))
	require.NoError(t, err)
	require.True(t, waited.Msg.TimedOut)
	require.Equal(t, 1, s.waits)
	require.Nil(t, waited.Msg.Execution.Output)
	_, err = c.WaitWorkflowExecution(context.Background(), connect.NewRequest(&apipb.WaitWorkflowExecutionRequest{ExecutionId: "bad", TimeoutSeconds: 30}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Equal(t, 1, s.waits)
}

func TestWorkflowConnectCancelDelegatesOperation(t *testing.T) {
	id := uuid.New()
	s := &workflowConnectStub{execution: &domain.WorkflowExecution{ID: id, Owner: "web-search", Status: domain.WorkflowExecutionRunning}}
	h := NewAgentManagerConnectHandler(&Handler{svc: orchestration.HandlerServices{WorkflowService: s}})
	_, handler := apiconnect.NewAgentManagerServiceHandler(h)
	server := httptest.NewServer(handler)
	defer server.Close()
	c := apiconnect.NewAgentManagerServiceClient(server.Client(), server.URL)

	response, err := c.CancelWorkflowExecution(context.Background(), connect.NewRequest(&apipb.WorkflowExecutionOperationRequest{
		ExecutionId: id.String(), IdempotencyKey: "cancel-key", ExpectedVersion: 7, Reason: "operator stopped it",
	}))
	require.NoError(t, err)
	require.True(t, response.Msg.Idempotent)
	require.Len(t, s.cancels, 1)
	require.Equal(t, id, s.cancels[0].ExecutionID)
	require.Equal(t, "cancel-key", s.cancels[0].IdempotencyKey)
	require.Equal(t, int64(7), s.cancels[0].ExpectedVersion)
	require.Equal(t, "operator stopped it", s.cancels[0].Reason)
}
