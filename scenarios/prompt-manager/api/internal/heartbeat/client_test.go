package heartbeat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	commonpb "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/durationpb"
)

// newTestClient creates an AgentManagerClient pointed at the given test server.
// It bypasses service discovery by using a custom resolveBaseURL.
func newTestClient(t *testing.T, server *httptest.Server) *AgentManagerClient {
	t.Helper()
	c := &AgentManagerClient{
		httpClient: server.Client(),
		sleep:      func(context.Context, time.Duration) error { return nil },
	}
	// Override resolveBaseURL to return the test server URL.
	c.testBaseURL = server.URL
	return c
}

// --- Health ---

func TestHealth_ReturnsTrue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"HEALTH_STATUS_HEALTHY"}`))
	}))
	defer srv.Close()

	client := newTestClient(t, srv)
	ok, err := client.Health(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Fatal("expected healthy")
	}
}

func TestHealth_ReturnsFalseFor503(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	client := newTestClient(t, srv)
	// 503 is retryable, so Health will exhaust retries and return an error.
	_, err := client.Health(context.Background())
	if err == nil {
		t.Fatal("expected error after retries exhausted for 503")
	}
}

func TestHealth_ReturnsFalseFor403(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"permission_denied","message":"denied"}`))
	}))
	defer srv.Close()

	client := newTestClient(t, srv)
	// 403 is not retryable and not 200, so Health returns false without error.
	ok, err := client.Health(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok {
		t.Fatal("expected unhealthy for 403")
	}
}

func TestGetEffortEnrollmentUsesExactCurrentOwnerBoardRow(t *testing.T) {
	want := &domainpb.EffortEnrollment{EffortRef: "effort:delivery", TargetRevision: "target-9"}
	body, err := protojson.Marshal(&domainpb.EffortBoard{Rows: []*domainpb.EffortBoardRow{{Enrollment: want}}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != apiconnect.AgentManagerServiceGetEffortBoardProcedure {
			t.Errorf("unexpected owner request: %s %s", r.Method, r.URL.Path)
		}
		var request domainpb.GetEffortBoardRequest
		requestBody, readErr := io.ReadAll(r.Body)
		if readErr != nil {
			t.Errorf("read request: %v", readErr)
		}
		if err := protojson.Unmarshal(requestBody, &request); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if request.GetEffortRef() != "effort:delivery" {
			t.Errorf("requested effort = %q", request.GetEffortRef())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	enrollment, err := newTestClient(t, srv).GetEffortEnrollment(context.Background(), "effort:delivery")
	if err != nil || enrollment.GetTargetRevision() != "target-9" {
		t.Fatalf("enrollment=%+v err=%v", enrollment, err)
	}
}

func TestGetEffortEnrollmentRejectsMissingExactRow(t *testing.T) {
	body, err := protojson.Marshal(&domainpb.EffortBoard{Rows: []*domainpb.EffortBoardRow{{Enrollment: &domainpb.EffortEnrollment{EffortRef: "effort:other", TargetRevision: "target-1"}}}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	if _, err := newTestClient(t, srv).GetEffortEnrollment(context.Background(), "effort:delivery"); err == nil {
		t.Fatal("expected absence of exact requested enrollment to remain unknown")
	}
}

// --- CreateTask ---

func TestConversationGetTaskDistinguishesMissingFromOutage(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusNotFound, http.StatusBadGateway} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/tasks/conversation-task" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"task":{"id":"conversation-task","title":"Conversation","description":"Context and message","scope_path":"/workspace"}}`))
			}))
			defer server.Close()
			client := NewAgentManagerClient(time.Second)
			client.testBaseURL = server.URL
			client.sleep = func(context.Context, time.Duration) error { return nil }
			task, err := client.GetTask(context.Background(), "conversation-task")
			if status == http.StatusOK && (err != nil || task == nil || task.ID != "conversation-task") {
				t.Fatalf("task read: %+v %v", task, err)
			}
			if status == http.StatusNotFound && (err != nil || task != nil) {
				t.Fatalf("missing task: %+v %v", task, err)
			}
			if status == http.StatusBadGateway && err == nil {
				t.Fatal("outage must not permit creating a new task")
			}
		})
	}
}

func TestGetTaskRejectsMalformedSuccessfulResponse(t *testing.T) {
	for _, body := range []string{`{}`, `{"task":null}`} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/tasks/task-id" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()

			client := newTestClient(t, server)
			task, err := client.GetTask(context.Background(), "task-id")
			if err == nil || task != nil {
				t.Fatalf("malformed success returned task=%+v err=%v; expected an error and no absence result", task, err)
			}
		})
	}
}

func TestGetTaskRetainsPhasePromptIDs(t *testing.T) {
	phaseID := "c2149690-93a4-4cf0-83d2-f21446ec3e58"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/tasks/task-id" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"task": map[string]any{
			"id": "task-id", "title": "task", "description": "request",
			"scope_path": "/workspace", "status": "queued", "phase_prompt_ids": []string{phaseID}, "current_run_id": "owner-run",
		}})
	}))
	defer server.Close()

	task, err := newTestClient(t, server).GetTask(context.Background(), "task-id")
	if err != nil {
		t.Fatal(err)
	}
	if task == nil || len(task.PhasePromptIDs) != 1 || task.PhasePromptIDs[0] != phaseID {
		t.Fatalf("phase prompt IDs were not retained: %+v", task)
	}
	if task.CurrentRunID != "owner-run" {
		t.Fatal("task owner attempt identity was discarded")
	}
}

func TestCreateTask_Success(t *testing.T) {
	client := newConnectTestClient(t, agentManagerConnectFixture{
		createTask: func(_ context.Context, req *connect.Request[apipb.CreateTaskRequest]) (*connect.Response[apipb.CreateTaskResponse], error) {
			got := req.Msg.GetTask()
			if got.GetTitle() != "test-title" || got.GetDescription() != "test-desc" || got.GetScopePath() != "/tmp" {
				t.Errorf("task request = %+v", got)
			}
			return connect.NewResponse(&apipb.CreateTaskResponse{Task: taskProto("6a89415d-9f95-4ee0-a534-00619ce6fd5a", got.GetTitle(), got.GetDescription(), got.GetScopePath())}), nil
		},
	})
	task, err := client.CreateTask(context.Background(), &Task{
		Title:       "test-title",
		Description: "test-desc",
		ScopePath:   "/tmp",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if task.ID != "6a89415d-9f95-4ee0-a534-00619ce6fd5a" {
		t.Errorf("expected task ID 6a89415d-9f95-4ee0-a534-00619ce6fd5a, got %s", task.ID)
	}
}

func TestCreateTask_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid request body"})
	}))
	defer srv.Close()

	client := newTestClient(t, srv)
	_, err := client.CreateTask(context.Background(), &Task{Title: "x"})
	if err == nil {
		t.Fatal("expected error")
	}
	if got := err.Error(); got == "" {
		t.Fatal("expected non-empty error message")
	}
}

func TestCreateTaskApprovalPendingIsTypedAndDefinitive(t *testing.T) {
	client := newConnectTestClient(t, agentManagerConnectFixture{
		createTask: func(context.Context, *connect.Request[apipb.CreateTaskRequest]) (*connect.Response[apipb.CreateTaskResponse], error) {
			return nil, approvalPendingConnectError(t, "prompt-manager", "operator approval requested")
		},
	})
	_, err := client.CreateTask(context.Background(), &Task{Title: "scheduled"})
	var pending *ApprovalPendingError
	if !errors.As(err, &pending) || pending.Stage != "creating_task" {
		t.Fatalf("error=%v; want typed task-stage approval pending", err)
	}
	if IsDispatchUncertain(err) {
		t.Fatalf("typed approval pending was classified as uncertain: %v", err)
	}
}

func TestCreateRunApprovalPendingIsTypedAndDefinitive(t *testing.T) {
	client := newConnectTestClient(t, agentManagerConnectFixture{
		createRun: func(context.Context, *connect.Request[apipb.CreateRunRequest]) (*connect.Response[apipb.CreateRunResponse], error) {
			return nil, approvalPendingConnectError(t, "prompt-manager", "operator approval requested")
		},
	})
	_, err := client.CreateRun(withCreateRunCaller(context.Background(), "Bearer fixture-owner", ""), &CreateRunRequest{TaskID: "task-1", IdempotencyKey: "run-key"})
	var pending *ApprovalPendingError
	if !errors.As(err, &pending) || pending.Stage != "creating_run" {
		t.Fatalf("error=%v; want typed run-stage approval pending", err)
	}
	if IsDispatchUncertain(err) {
		t.Fatalf("typed approval pending was classified as uncertain: %v", err)
	}
}

func TestCreateRunReplayConflictIsUncertainButOrdinaryBadRequestIsRejected(t *testing.T) {
	for _, tc := range []struct {
		name          string
		code          connect.Code
		wantUncertain bool
	}{
		{name: "accepted-key request conflict", code: connect.CodeAlreadyExists, wantUncertain: true},
		{name: "ordinary validation refusal", code: connect.CodeInvalidArgument, wantUncertain: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newConnectTestClient(t, agentManagerConnectFixture{
				createRun: func(context.Context, *connect.Request[apipb.CreateRunRequest]) (*connect.Response[apipb.CreateRunResponse], error) {
					return nil, connect.NewError(tc.code, errors.New("request refused"))
				},
			})
			_, err := client.CreateRun(
				withCreateRunCaller(context.Background(), "Bearer fixture-owner", ""),
				&CreateRunRequest{TaskID: "task-1", IdempotencyKey: "run-key"},
			)
			if IsDispatchUncertain(err) != tc.wantUncertain {
				t.Fatalf("uncertain=%v err=%v; want %v", IsDispatchUncertain(err), err, tc.wantUncertain)
			}
			if IsDispatchRejected(err) == tc.wantUncertain {
				t.Fatalf("rejected=%v err=%v; want rejected=%v", IsDispatchRejected(err), err, !tc.wantUncertain)
			}
		})
	}
}

func TestUnrecognizedTask202RemainsUncertain(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"accepted"}`))
	}))
	defer server.Close()

	_, err := newTestClient(t, server).CreateTask(context.Background(), &Task{Title: "scheduled"})
	if !IsDispatchUncertain(err) || IsApprovalPending(err) {
		t.Fatalf("unrecognized 202 outcome must remain uncertain, got %v", err)
	}
}

func TestApprovalPendingCauseCannotPromoteTypedOutcomeToUncertain(t *testing.T) {
	err := NewApprovalPendingError("creating_task", errors.New("approval timed out awaiting operator"))
	if IsDispatchUncertain(err) {
		t.Fatalf("typed approval pending cause text changed dispatch classification: %v", err)
	}
}

func TestCancelTask_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/tasks/6a89415d-9f95-4ee0-a534-00619ce6fd5a/cancel" {
			t.Fatalf("unexpected cancel request: %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := newTestClient(t, srv).CancelTask(context.Background(), "6a89415d-9f95-4ee0-a534-00619ce6fd5a"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// --- CreateRun ---

func TestCreateRun_Success(t *testing.T) {
	client := newConnectTestClient(t, agentManagerConnectFixture{
		createRun: func(_ context.Context, req *connect.Request[apipb.CreateRunRequest]) (*connect.Response[apipb.CreateRunResponse], error) {
			if req.Msg.GetTaskId() != "task-1" || req.Msg.GetProfileRef().GetProfileKey() != "my-profile" || req.Msg.GetExpectedProfileRevision() != "rev-1" {
				t.Errorf("run request = %+v", req.Msg)
			}
			return connect.NewResponse(&apipb.CreateRunResponse{Run: &domainpb.Run{Id: "run-xyz", TaskId: req.Msg.GetTaskId(), Status: domainpb.RunStatus_RUN_STATUS_RUNNING}}), nil
		},
	})
	run, err := client.CreateRun(withCreateRunCaller(context.Background(), "Bearer fixture-owner", ""), &CreateRunRequest{
		TaskID:                  "task-1",
		ProfileRef:              &ProfileRef{ProfileKey: "my-profile"},
		ExpectedProfileRevision: "rev-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if run.ID != "run-xyz" {
		t.Errorf("expected run ID run-xyz, got %s", run.ID)
	}
}

func TestCreateRunDelegatedKeepsAuthorityRequestLocal(t *testing.T) {
	enforceAuth01(t)
	const secret = "private-owner-bearer"
	var auths []string
	c := newConnectTestClient(t, agentManagerConnectFixture{
		createRun: func(_ context.Context, req *connect.Request[apipb.CreateRunRequest]) (*connect.Response[apipb.CreateRunResponse], error) {
			auths = append(auths, req.Header().Get("Authorization"))
			if req.Msg.GetTaskId() == "delegated" && (req.Msg.GetRequestedScopes().GetExpectedOwnerSubject() != "owner-a" || len(req.Msg.GetRequestedScopes().GetScopes()) != 1) {
				t.Fatal("delegated authority constraints lost")
			}
			body, _ := json.Marshal(req.Msg)
			if strings.Contains(string(body), secret) {
				t.Fatal("credential leaked into request body")
			}
			return connect.NewResponse(&apipb.CreateRunResponse{Run: &domainpb.Run{Id: "run-1"}}), nil
		},
	})
	request := &CreateRunRequest{TaskID: "delegated", IdempotencyKey: "wake-1", RequestedScopes: &RunIdentityScopeRequest{Scopes: []string{"agent-manager:supervise"}, ExpectedOwnerSubject: "owner-a"}}
	if _, err := c.CreateRunDelegated(context.Background(), request, secret); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateRun(context.Background(), &CreateRunRequest{TaskID: "ordinary"}); err == nil {
		t.Fatal("default caller inherited delegated authority")
	}
	if len(auths) != 1 || auths[0] != "Bearer "+secret {
		t.Fatal("delegation changed default caller authority")
	}
}

func TestCreateRunDelegatedRefusalDoesNotLeakOrRedirect(t *testing.T) {
	const secret = "private-owner-bearer"
	for _, status := range []int{http.StatusForbidden, http.StatusInternalServerError, http.StatusTemporaryRedirect} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Location", "/other-operation")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(secret))
			}))
			defer srv.Close()
			c := newTestClient(t, srv)
			req := &CreateRunRequest{TaskID: "task", IdempotencyKey: "wake", RequestedScopes: &RunIdentityScopeRequest{Scopes: []string{}, ExpectedOwnerSubject: "owner-a"}}
			if run, err := c.CreateRunDelegated(context.Background(), req, secret); run != nil || err == nil || strings.Contains(err.Error(), secret) {
				t.Fatal("refusal leaked credential or accepted run")
			}
			if calls != 1 {
				t.Fatal("delegated request was retried or redirected")
			}
		})
	}
}

// --- CreateRun request field validation ---

func TestCreateRunRequest_JSONFieldNames(t *testing.T) {
	tag := "heartbeat-team-1-agent-1-2025-01-01"
	req := CreateRunRequest{
		TaskID: "task-1",
		ProfileRef: &ProfileRef{
			ProfileKey: "my-profile",
		},
		Tag: &tag,
	}

	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	// Verify snake_case field names match agent-manager proto schema
	expected := map[string]bool{
		"task_id":     true,
		"profile_ref": true,
		"tag":         true,
	}
	for key := range fields {
		if !expected[key] {
			t.Errorf("unexpected field %q in CreateRunRequest JSON — agent-manager proto may reject this", key)
		}
	}
	for key := range expected {
		if _, ok := fields[key]; !ok {
			t.Errorf("expected field %q missing from CreateRunRequest JSON", key)
		}
	}
}

// --- GetRun ---

func TestGetRun_Success(t *testing.T) {
	client := newConnectTestClient(t, agentManagerConnectFixture{
		getRun: func(_ context.Context, req *connect.Request[apipb.GetRunRequest]) (*connect.Response[apipb.GetRunResponse], error) {
			if req.Msg.GetRunId() != "run-1" {
				t.Errorf("run id = %q", req.Msg.GetRunId())
			}
			return connect.NewResponse(&apipb.GetRunResponse{Run: &domainpb.Run{Id: "run-1", Status: domainpb.RunStatus_RUN_STATUS_COMPLETE,
				Result: &domainpb.RunResult{FinalOutput: "owner output", Selection: &domainpb.FinalOutputSelection{
					Status: domainpb.FinalOutputSelectionStatus_FINAL_OUTPUT_SELECTION_STATUS_SELECTED,
				}},
			}}), nil
		},
	})
	run, err := client.GetRun(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if run.Result == nil || run.Result.Selection.Status != "selected" || run.Result.FinalOutput != "owner output" {
		t.Fatalf("lost selected owner output: %+v", run.Result)
	}
	if run.Status != "RUN_STATUS_COMPLETE" {
		t.Errorf("expected status RUN_STATUS_COMPLETE, got %s", run.Status)
	}
}

func TestGetRun_NotFound(t *testing.T) {
	client := newConnectTestClient(t, agentManagerConnectFixture{
		getRun: func(context.Context, *connect.Request[apipb.GetRunRequest]) (*connect.Response[apipb.GetRunResponse], error) {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("run not found"))
		},
	})
	run, err := client.GetRun(context.Background(), "missing")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if run != nil {
		t.Fatalf("expected nil run for 404, got %+v", run)
	}
}

// --- WaitForRun ---

func TestWaitForRun_ReturnsOnTerminal(t *testing.T) {
	var callCount int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := atomic.AddInt32(&callCount, 1)
		status := "RUN_STATUS_RUNNING"
		if n >= 3 {
			status = "RUN_STATUS_COMPLETE"
		}
		resp := GetRunResponse{
			Run: &Run{ID: "run-1", Status: status},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := newTestClient(t, srv)
	run, err := client.WaitForRun(context.Background(), "run-1", 10*time.Millisecond)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if run.Status != "RUN_STATUS_COMPLETE" {
		t.Errorf("expected terminal status, got %s", run.Status)
	}
	if n := atomic.LoadInt32(&callCount); n < 3 {
		t.Errorf("expected at least 3 polls, got %d", n)
	}
}

func TestWaitForRun_ContextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		resp := GetRunResponse{
			Run: &Run{ID: "run-1", Status: "RUN_STATUS_RUNNING"},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := newTestClient(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := client.WaitForRun(ctx, "run-1", 10*time.Millisecond)
	if err == nil {
		t.Fatal("expected context error")
	}
}

// --- StopRun ---

func TestStopRun_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if r.URL.Path != "/api/v1/runs/run-1/stop" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := newTestClient(t, srv)
	if err := client.StopRun(context.Background(), "run-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// --- Retry Logic ---

func TestHealth_RetriesConnectUnavailable(t *testing.T) {
	var callCount int32
	client := newConnectTestClient(t, agentManagerConnectFixture{
		health: func(context.Context, *connect.Request[apipb.HealthRequest]) (*connect.Response[apipb.HealthResponse], error) {
			if atomic.AddInt32(&callCount, 1) < 3 {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("temporarily unavailable"))
			}
			return connect.NewResponse(&apipb.HealthResponse{Status: commonpb.HealthStatus_HEALTH_STATUS_HEALTHY}), nil
		},
	})
	ok, err := client.Health(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Fatal("expected healthy after retries")
	}
	if n := atomic.LoadInt32(&callCount); n != 3 {
		t.Errorf("expected 3 attempts, got %d", n)
	}
}

func TestHealth_ExhaustsConnectRetries(t *testing.T) {
	var callCount int32
	client := newConnectTestClient(t, agentManagerConnectFixture{
		health: func(context.Context, *connect.Request[apipb.HealthRequest]) (*connect.Response[apipb.HealthResponse], error) {
			atomic.AddInt32(&callCount, 1)
			return nil, connect.NewError(connect.CodeInternal, errors.New("owner failure"))
		},
	})
	_, err := client.Health(context.Background())
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	// Should attempt 4 times (initial + 3 retries)
	if n := atomic.LoadInt32(&callCount); n != 4 {
		t.Errorf("expected 4 attempts, got %d", n)
	}
}

func TestDoRequestWithRetry_NoRetryOn4xx(t *testing.T) {
	var callCount int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&callCount, 1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bad request"}`))
	}))
	defer srv.Close()

	client := newTestClient(t, srv)
	_, err := client.CreateTask(context.Background(), &Task{Title: "x", Description: "y", ScopePath: "/tmp"})
	if err == nil {
		t.Fatal("expected error for 400")
	}
	if n := atomic.LoadInt32(&callCount); n != 1 {
		t.Errorf("expected exactly 1 attempt (no retry on 4xx), got %d", n)
	}
}

// Error envelope parsing is a pure mapping claim; transport refusal typing is
// protected separately by the task dispatch tests.
func TestParseErrorOwnerEnvelopes(t *testing.T) {
	cases := []struct{ body, want string }{
		{`{"error":"validation failed: title required"}`, "agent-manager error: status 400: validation failed: title required"},
		{`{"message":"invalid JSON request body"}`, "agent-manager error: status 400: invalid JSON request body"},
		{`{"code":"VALIDATION","message":"field 'timeout' has invalid Duration format","details":{}}`, "agent-manager error: status 400: field 'timeout' has invalid Duration format"},
		{`{"status":"INTERNAL","detail":"something broke"}`, `agent-manager error: status 400: body: {"status":"INTERNAL","detail":"something broke"}`},
	}
	for _, tc := range cases {
		t.Run(tc.body, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			recorder.WriteHeader(http.StatusBadRequest)
			recorder.WriteString(tc.body)
			response := recorder.Result()
			defer response.Body.Close()
			if err := (&AgentManagerClient{}).parseError(response); err == nil || err.Error() != tc.want {
				t.Fatalf("err=%v want=%s", err, tc.want)
			}
		})
	}
}

func TestParseErrorPreservesAuthorizationStatus(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			recorder := httptest.NewRecorder()
			recorder.WriteHeader(status)
			recorder.WriteString(`{"error":"authorization refused"}`)
			response := recorder.Result()
			defer response.Body.Close()
			err := (&AgentManagerClient{}).parseError(response)
			got, ok := AgentManagerAuthorizationStatus(err)
			if !ok || got != status {
				t.Fatalf("authorization status = %d, %v; want %d", got, ok, status)
			}
			if err.Error() != "agent-manager error: status "+fmt.Sprint(status)+": authorization refused" {
				t.Fatalf("user-facing error = %q", err)
			}
		})
	}
}

func TestParseErrorPreservesOnlyAllowlistedAdmissionReason(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		reason     string
		wantReason string
		wantError  string
	}{
		{name: "known reason", status: http.StatusForbidden, reason: "grant_limit_reached", wantReason: "grant_limit_reached", wantError: "agent-manager error: status 403: service authority does not include this operation"},
		{name: "rate-limited reason", status: http.StatusTooManyRequests, reason: "approval_raise_limited", wantReason: "approval_raise_limited", wantError: "agent-manager error: status 429: service authority does not include this operation"},
		{name: "unknown reason is dropped", status: http.StatusForbidden, reason: "internal-secret-detail", wantReason: "", wantError: "agent-manager error: status 403: service authority does not include this operation"},
		{name: "reason on unrelated status is dropped", status: http.StatusBadRequest, reason: "grant_limit_reached", wantReason: "", wantError: "agent-manager error: status 400: service authority does not include this operation"},
		{name: "legacy response has no reason", status: http.StatusForbidden, wantReason: "", wantError: "agent-manager error: status 403: service authority does not include this operation"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"error":"service authority does not include this operation"}`
			if tc.reason != "" {
				body = `{"error":"service authority does not include this operation","admission_reason":"` + tc.reason + `"}`
			}
			recorder := httptest.NewRecorder()
			recorder.WriteHeader(tc.status)
			recorder.WriteString(body)
			response := recorder.Result()
			defer response.Body.Close()

			err := (&AgentManagerClient{}).parseError(response)
			var ownerErr *AgentManagerHTTPError
			if !errors.As(err, &ownerErr) {
				t.Fatalf("error type = %T; want *AgentManagerHTTPError", err)
			}
			if ownerErr.AdmissionReason != tc.wantReason {
				t.Fatalf("AdmissionReason=%q, want %q", ownerErr.AdmissionReason, tc.wantReason)
			}
			if err.Error() != tc.wantError {
				t.Fatalf("error prose changed: %q, want %q", err, tc.wantError)
			}
			if strings.Contains(err.Error(), "internal-secret-detail") {
				t.Fatal("unrecognized admission metadata leaked into error prose")
			}
		})
	}
}

func TestCreateTaskSingleAttemptPreservesUncertainOutcome(t *testing.T) {
	cases := []struct {
		name    string
		task    *domainpb.Task
		code    connect.Code
		failure bool
	}{
		{name: "accepted response lost", task: taskProto("6a89415d-9f95-4ee0-a534-00619ce6fd5a", "original task", "", ""), code: connect.CodeUnavailable, failure: true},
		{name: "accepted but server error", task: taskProto("6a89415d-9f95-4ee0-a534-00619ce6fd5a", "original task", "", ""), code: connect.CodeInternal, failure: true},
		{name: "missing task"},
		{name: "empty identity", task: taskProto("", "original task", "", "")},
		{name: "blank identity", task: taskProto("  ", "original task", "", "")},
		{name: "malformed identity", task: taskProto("not-uuid", "original task", "", "")},
		{name: "nil UUID", task: taskProto("00000000-0000-0000-0000-000000000000", "original task", "", "")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var accepted, calls int32
			client := newConnectTestClient(t, agentManagerConnectFixture{
				createTask: func(_ context.Context, req *connect.Request[apipb.CreateTaskRequest]) (*connect.Response[apipb.CreateTaskResponse], error) {
					atomic.AddInt32(&calls, 1)
					if req.Msg.GetTask().GetTitle() != "original task" {
						t.Errorf("task request = %+v", req.Msg.GetTask())
					}
					// The owner may have accepted the write before returning an error.
					atomic.AddInt32(&accepted, 1)
					if tc.failure {
						return nil, connect.NewError(tc.code, errors.New("owner response unavailable"))
					}
					return connect.NewResponse(&apipb.CreateTaskResponse{Task: tc.task}), nil
				},
			})
			task, err := client.CreateTask(context.Background(), &Task{Title: "original task"})
			var uncertain *DispatchUncertainError
			if task != nil || !errors.As(err, &uncertain) || uncertain.Cause == nil {
				t.Fatalf("task=%+v err=%v, want typed uncertainty with original cause", task, err)
			}
			if n := atomic.LoadInt32(&calls); n != 1 {
				t.Fatalf("task POSTs=%d, want one", n)
			}
			if n := atomic.LoadInt32(&accepted); n != 1 {
				t.Fatalf("accepted tasks=%d, want one", n)
			}
		})
	}
}

func TestCreateTaskRefusesBodyResendingRedirectWithoutChangingOtherCalls(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var original, redirected, health int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case apiconnect.AgentManagerServiceCreateTaskProcedure:
					atomic.AddInt32(&original, 1)
					w.Header().Set("Location", "/redirected-task")
					w.WriteHeader(status)
				case "/redirected-task":
					atomic.AddInt32(&redirected, 1)
					_, _ = w.Write([]byte(`{"task":{"id":"second-task"}}`))
				case apiconnect.AgentManagerServiceHealthProcedure:
					http.Redirect(w, r, "/health-target", http.StatusFound)
				case "/health-target":
					atomic.AddInt32(&health, 1)
					w.Header().Set("Content-Type", "application/json")
					body, _ := protojson.Marshal(&commonpb.HealthResponse{Status: commonpb.HealthStatus_HEALTH_STATUS_HEALTHY})
					_, _ = w.Write(body)
				default:
					t.Errorf("unexpected request=%s %s", r.Method, r.URL.Path)
				}
			}))
			defer server.Close()
			client := newTestClient(t, server)
			task, err := client.CreateTask(context.Background(), &Task{Title: "original task"})
			if task != nil || !IsDispatchUncertain(err) {
				t.Fatalf("redirect task=%+v err=%v, want uncertainty without replay", task, err)
			}
			if atomic.LoadInt32(&original) != 1 || atomic.LoadInt32(&redirected) != 0 {
				t.Fatalf("original=%d redirected=%d", original, redirected)
			}
			ok, err := client.Health(context.Background())
			if err != nil || !ok || atomic.LoadInt32(&health) != 1 || client.httpClient.CheckRedirect != nil {
				t.Fatalf("unrelated client redirect changed: healthy=%v err=%v calls=%d", ok, err, health)
			}
		})
	}
}

func TestCreateTaskKeepsCanceledContextAndDoesNotSend(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&calls, 1) }))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := newTestClient(t, server).CreateTask(ctx, &Task{Title: "original task"})
	if !IsDispatchRejected(err) || IsDispatchUncertain(err) || !errors.Is(err, context.Canceled) || atomic.LoadInt32(&calls) != 0 {
		t.Fatalf("err=%v calls=%d, want preserved cancellation before sending", err, calls)
	}
}

func TestCreateRunCanceledContextIsRejectedBeforeSend(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&calls, 1) }))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := newTestClient(t, server).CreateRun(ctx, &CreateRunRequest{TaskID: "task-1", IdempotencyKey: "run-key"})
	if !IsDispatchRejected(err) || IsDispatchUncertain(err) || !errors.Is(err, context.Canceled) || atomic.LoadInt32(&calls) != 0 {
		t.Fatalf("err=%v calls=%d, want proven pre-send cancellation", err, calls)
	}
}

func TestCreateRunCancellationAfterRequestBeginsRemainsUncertain(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	}))
	defer server.Close()
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := newTestClient(t, server)
	result := make(chan error, 1)
	go func() {
		_, err := client.CreateRun(ctx, &CreateRunRequest{TaskID: "task-1", IdempotencyKey: "run-key"})
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("CreateRun never reached the owner fixture")
	}
	cancel()
	select {
	case err := <-result:
		if !IsDispatchUncertain(err) || IsDispatchRejected(err) || !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v; after request reached owner, cancellation must remain uncertain", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("CreateRun did not return after cancellation")
	}
}

func TestCreateTaskDefinitiveConnectRefusalsNeverBecomeTransportUncertainty(t *testing.T) {
	for _, code := range []connect.Code{
		connect.CodeInvalidArgument,
		connect.CodeUnauthenticated,
		connect.CodePermissionDenied,
		connect.CodeNotFound,
		connect.CodeResourceExhausted,
		connect.CodeFailedPrecondition,
	} {
		t.Run(code.String(), func(t *testing.T) {
			var calls int
			client := newConnectTestClient(t, agentManagerConnectFixture{
				createTask: func(context.Context, *connect.Request[apipb.CreateTaskRequest]) (*connect.Response[apipb.CreateTaskResponse], error) {
					calls++
					return nil, connect.NewError(code, errors.New("owner refused request"))
				},
			})
			_, err := client.CreateTask(context.Background(), &Task{Title: "original task"})
			if !IsDispatchRejected(err) || IsDispatchUncertain(err) || calls != 1 {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
		})
	}
}

func TestCreateTaskUnsentFailuresAreRejected(t *testing.T) {
	client := NewAgentManagerClient(time.Second)
	client.testBaseURL = "://bad"
	for _, task := range []*Task{{Title: "original"}, {ContextAttachments: json.RawMessage(`{`)}} {
		_, err := client.CreateTask(context.Background(), task)
		if !IsDispatchRejected(err) || IsDispatchUncertain(err) {
			t.Fatalf("err=%v", err)
		}
	}
}

func TestResolveProfileExactReadContract(t *testing.T) {
	key := "prompt-manager/heartbeat-judgment"
	const identity = "6a89415d-9f95-4ee0-a534-00619ce6fd5a"
	cases := []struct {
		name     string
		profiles []*domainpb.AgentProfile
		wantErr  bool
	}{
		{name: "owner profile preserves budget and controls", profiles: []*domainpb.AgentProfile{{
			Id: identity, ProfileKey: key, MaxWeightedTokens: 10000, Timeout: durationpb.New(600 * time.Second),
			MaxTurns: 50, OwnerScenario: "prompt-manager", SourceHash: "original",
			SandboxConfig: &domainpb.SandboxConfig{Mode: domainpb.SandboxMode_SANDBOX_MODE_PROTECTED},
		}}},
		{name: "positive partial catalog", profiles: []*domainpb.AgentProfile{{Id: identity, ProfileKey: key}}},
		{name: "missing exact namespace", profiles: []*domainpb.AgentProfile{{Id: identity, ProfileKey: "other/heartbeat-judgment"}}, wantErr: true},
		{name: "missing", profiles: []*domainpb.AgentProfile{}, wantErr: true},
		{name: "duplicates", profiles: []*domainpb.AgentProfile{{Id: identity, ProfileKey: key}, {Id: identity, ProfileKey: key}}, wantErr: true},
		{name: "invalid identity", profiles: []*domainpb.AgentProfile{{Id: "not-uuid", ProfileKey: key}}, wantErr: true},
		{name: "missing identity", profiles: []*domainpb.AgentProfile{{ProfileKey: key}}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			client := newConnectTestClient(t, agentManagerConnectFixture{
				listProfiles: func(_ context.Context, req *connect.Request[apipb.ListProfilesRequest]) (*connect.Response[apipb.ListProfilesResponse], error) {
					calls++
					if req.Msg == nil {
						t.Fatal("missing ListProfiles request")
					}
					return connect.NewResponse(&apipb.ListProfilesResponse{Profiles: tc.profiles}), nil
				},
			})
			profile, err := client.ResolveProfile(context.Background(), key)
			if (err != nil) != tc.wantErr || calls != 1 {
				t.Fatalf("profile=%v err=%v calls=%d", profile, err, calls)
			}
			if !tc.wantErr && (profile.Id != identity || profile.ProfileKey != key) {
				t.Fatalf("identity lost: %v", profile)
			}
			if tc.name == "owner profile preserves budget and controls" && (profile.MaxWeightedTokens != 10000 || profile.MaxTurns != 50 || profile.Timeout.AsDuration() != 600*time.Second || profile.OwnerScenario != "prompt-manager" || profile.SourceHash != "original" || profile.SandboxConfig == nil || profile.SandboxConfig.Mode != domainpb.SandboxMode_SANDBOX_MODE_PROTECTED) {
				t.Fatalf("owner controls lost: %v", profile)
			}
		})
	}
}

func TestContinueRunOwnerConfirmation(t *testing.T) {
	const id = "0f8fad5b-d9cb-469f-a165-70867728950e"
	for _, tc := range []struct {
		name       string
		success    bool
		returnedID string
		accepted   bool
	}{
		{"same run", true, id, true}, {"different run", true, "different", false}, {"missing run", true, "", false}, {"refused", false, id, false}, {"lost response", false, "offline", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := newConnectTestClient(t, agentManagerConnectFixture{continueRun: func(_ context.Context, r *connect.Request[domainpb.ContinueRunRequest]) (*connect.Response[domainpb.ContinueRunResponse], error) {
				calls++
				if r.Msg.RunId != id || r.Msg.Message != "second" || r.Msg.IdempotencyKey != "turn-key" || r.Header().Get("Authorization") != "Bearer fixture" {
					t.Error("lost continuation identity, message or caller")
				}
				if tc.returnedID == "offline" {
					return nil, connect.NewError(connect.CodeUnavailable, errors.New("offline"))
				}
				response := &domainpb.ContinueRunResponse{Success: tc.success}
				if tc.returnedID != "" {
					response.Run = &domainpb.Run{Id: tc.returnedID}
				}
				return connect.NewResponse(response), nil
			}})
			run, err := c.ContinueRun(withCreateRunCaller(context.Background(), "Bearer fixture", ""), id, "second", "turn-key")
			if calls != 1 || (err == nil) != tc.accepted || (run != nil) != tc.accepted || (run != nil && run.ID != id) {
				t.Fatalf("calls=%d run=%v err=%v", calls, run, err)
			}
		})
	}
}

func TestContinueRunForwardsOnlyOfferedProof(t *testing.T) {
	const id = "0f8fad5b-d9cb-469f-a165-70867728950e"
	for _, channel := range []string{"Authorization", "X-Agent-Identity-Token"} {
		t.Run(channel, func(t *testing.T) {
			calls := 0
			c := newConnectTestClient(t, agentManagerConnectFixture{continueRun: func(_ context.Context, r *connect.Request[domainpb.ContinueRunRequest]) (*connect.Response[domainpb.ContinueRunResponse], error) {
				calls++
				if r.Header().Get(channel) != "Bearer fixture" || len(r.Header().Values("Authorization"))+len(r.Header().Values("X-Agent-Identity-Token")) != 1 {
					t.Error("caller proof changed channels")
				}
				return connect.NewResponse(&domainpb.ContinueRunResponse{Success: true, Run: &domainpb.Run{Id: id}}), nil
			}})
			h := &Handlers{agentClient: c}
			for count, want := range []int{http.StatusOK, http.StatusUnauthorized} {
				req := httptest.NewRequest(http.MethodPost, "/runs/"+id+"/continue", strings.NewReader(`{"message":"second","request_id":"7acf8d90-023b-4b1f-b39d-4c4b27756b7d"}`))
				for i := 0; i <= count; i++ {
					req.Header.Add(channel, "Bearer fixture")
				}
				w := httptest.NewRecorder()
				h.ContinueRun(w, mux.SetURLVars(req, map[string]string{"runId": id}))
				if w.Code != want {
					t.Fatalf("expected %d, got %d", want, w.Code)
				}
			}
			if calls != 1 {
				t.Fatalf("expected one continuation, got %d", calls)
			}
		})
	}
}
