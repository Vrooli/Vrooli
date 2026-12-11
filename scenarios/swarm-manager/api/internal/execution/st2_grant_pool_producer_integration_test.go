package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/owneridentity"
	"swarm-manager/internal/agentmanager"
)

// TestST2SharedGrantPoolProducer is invoked in a subprocess by the Agent
// Manager shared-pool parent test. It routes the real Swarm HTTP Create/Start
// handlers through Service into the same disposable AM reader/guard used by PM.
func TestST2SharedGrantPoolProducer(t *testing.T) {
	baseURL := strings.TrimSpace(os.Getenv("ST2_GRANT_POOL_URL"))
	if baseURL == "" {
		t.Skip("owned by Agent Manager's shared grant-pool parent test")
	}
	mode := strings.TrimSpace(os.Getenv("ST2_GRANT_POOL_MODE"))
	if mode != "admit" && mode != "cap" && mode != "fault" && mode != "fault-local" {
		t.Fatalf("unsupported mode %q", mode)
	}
	subject := strings.TrimSpace(os.Getenv("ST2_GRANT_POOL_SUBJECT"))
	if subject == "" {
		t.Fatal("synthetic fixture subject missing")
	}
	root := t.TempDir()
	name := "st2-swarm-" + mode
	mustWriteBacklogItem(t, root, "execute", name, map[string]any{
		"name": name, "title": "Synthetic accepted Swarm goal", "description": "shared grant-pool integration fixture",
		"status": "ready", "priority": 2, "tags": []string{}, "acceptance_allow": []string{"scenarios/swarm-manager/**"},
		"execution_mode": "goal", "execution_limits": map[string]any{"max_slices": 2, "max_tokens": 1000, "max_wall_seconds": 60, "max_turns": 5, "max_charge_micro_usd": 1000000, "max_children": 1, "max_node_attempts": 2, "max_retries": 1},
	})
	creator := &st2GrantPoolGoalCreator{baseURL: baseURL, token: os.Getenv("ST2_GRANT_POOL_TOKEN"), subject: subject, client: &http.Client{Timeout: 5 * time.Second}, failBeforeAdmission: mode == "fault-local"}
	service := NewService(ServiceConfig{DataRoot: root, StorePath: filepath.Join(root, "executions.json"), RepoRoot: root, PlanRenderer: testPlanRenderer(), TransitionRegistry: testTransitionRegistry(t), GoalRunCreator: creator})
	handler := NewHandlerFromService(service)
	router := mux.NewRouter()
	handler.RegisterRoutes(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := server.Client()

	createBody, _ := json.Marshal(map[string]any{"backlog_kind": "execute", "backlog_name": name, "mode": "manual", "execution_mode": "goal", "max_slices": 2})
	createReq, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/execution", bytes.NewReader(createBody))
	if err != nil {
		t.Fatal(err)
	}
	createReq.Header.Set("Content-Type", "application/json")
	createReq.Header.Set("Authorization", "Bearer st2-synthetic-human")
	created, err := client.Do(createReq)
	if err != nil {
		t.Fatal(err)
	}
	var createResponse struct {
		Execution struct {
			ExecutionID string `json:"execution_id"`
		} `json:"execution"`
	}
	if err := json.NewDecoder(created.Body).Decode(&createResponse); err != nil {
		created.Body.Close()
		t.Fatalf("decode Create response (status %d): %v", created.StatusCode, err)
	}
	created.Body.Close()
	if created.StatusCode != http.StatusAccepted || createResponse.Execution.ExecutionID == "" {
		t.Fatalf("accepted-goal Create handler returned status %d execution=%+v", created.StatusCode, createResponse.Execution)
	}
	startReq, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/execution/"+createResponse.Execution.ExecutionID+"/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	started, err := client.Do(startReq)
	if err != nil {
		t.Fatal(err)
	}
	defer started.Body.Close()
	if mode == "cap" || mode == "fault" || mode == "fault-local" {
		if started.StatusCode >= 200 && started.StatusCode < 300 {
			t.Fatal("Swarm reported successful start after shared Agent Manager dependency failure")
		}
		stored, err := service.Get(context.Background(), createResponse.Execution.ExecutionID)
		if err != nil {
			t.Fatalf("load refused accepted goal from Swarm's durable queue: %v", err)
		}
		if stored.Status != StatusPending || stored.RunID != "" {
			t.Fatalf("shared grant refusal must retain an unstarted durable goal without a false run ID: %+v", stored)
		}
		if mode == "fault" {
			if started.StatusCode != http.StatusInternalServerError {
				t.Fatalf("seeded generic GoalRunCreator dependency error should surface as internal error, got %d", started.StatusCode)
			}
			fmt.Printf("ST2_SWARM_FAULT_RED=hop=Agent Manager standing-grant admission; status=%d; run_id=none\n", started.StatusCode)
		} else if mode == "fault-local" {
			fmt.Printf("ST2_SWARM_LOCAL_FAULT_RED=hop=Swarm Manager goal-run dispatch; run_id=none\n")
		} else {
			fmt.Printf("ST2_SWARM_CAP_REFUSED=%d\n", started.StatusCode)
			fmt.Printf("ST2_SWARM_REFUSED_GOAL_PENDING=%s\n", stored.ExecutionID)
		}
		return
	}
	if started.StatusCode < 200 || started.StatusCode >= 300 {
		body := new(bytes.Buffer)
		_, _ = body.ReadFrom(started.Body)
		t.Fatalf("accepted goal Start returned %d: %s", started.StatusCode, body.String())
	}
	var startResponse struct {
		Execution struct {
			RunID string `json:"run_id"`
		} `json:"execution"`
	}
	if err := json.NewDecoder(started.Body).Decode(&startResponse); err != nil {
		t.Fatal(err)
	}
	if startResponse.Execution.RunID == "" {
		t.Fatalf("successful Swarm Start did not retain Agent Manager run ID: %+v", startResponse)
	}
	fmt.Printf("ST2_SWARM_RUN_ID=%s\n", startResponse.Execution.RunID)
}

type st2GrantPoolGoalCreator struct {
	baseURL, token, subject string
	client                  *http.Client
	failBeforeAdmission     bool
}

func (c *st2GrantPoolGoalCreator) PrepareCreateRunCaller(ctx context.Context) (context.Context, error) {
	return owneridentity.AuthorizeBoundCreateRunCaller(ctx, auth01GoalVerifier{time.Now().Add(time.Hour)}, time.Now())
}
func (c *st2GrantPoolGoalCreator) CreateGoalRun(ctx context.Context, req agentmanager.GoalRunRequest) (agentmanager.GoalRunResult, error) {
	if c.failBeforeAdmission {
		return agentmanager.GoalRunResult{}, errors.New("seeded Swarm Manager goal-run dispatch fault")
	}
	if _, err := owneridentity.CreateRunAuthorization(ctx, time.Now()); err != nil {
		return agentmanager.GoalRunResult{}, err
	}
	payload, err := json.Marshal(map[string]string{"producer": "swarm-manager", "task_id": req.IdempotencyKey, "run_idempotency_key": req.IdempotencyKey})
	if err != nil {
		return agentmanager.GoalRunResult{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/fixture/admit", bytes.NewReader(payload))
	if err != nil {
		return agentmanager.GoalRunResult{}, err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("X-ST2-Subject", c.subject)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		return agentmanager.GoalRunResult{}, err
	}
	defer response.Body.Close()
	var result struct {
		RunID  string `json:"run_id"`
		TaskID string `json:"task_id"`
	}
	_ = json.NewDecoder(response.Body).Decode(&result)
	if response.StatusCode == http.StatusTooManyRequests {
		return agentmanager.GoalRunResult{}, errors.New("synthetic Agent Manager refusal: grant_limit_reached")
	}
	if response.StatusCode != http.StatusAccepted || result.RunID == "" {
		return agentmanager.GoalRunResult{}, fmt.Errorf("fixture Agent Manager response status=%d run=%q", response.StatusCode, result.RunID)
	}
	return agentmanager.GoalRunResult{RunID: result.RunID, TaskID: result.TaskID}, nil
}
