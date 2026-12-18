package heartbeat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	heartbeatv1 "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/heartbeat"
	teamsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/teams"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"prompt-manager/internal/paths"
	"prompt-manager/internal/store"
)

// TestST2SharedGrantPoolProducer is invoked by Agent Manager's parent test in
// a subprocess. The actual TriggerTeam handler and durable PM queue/executor
// drive a synthetic AgentClient over loopback to the same disposable AM
// reader/guard server used by the Swarm producer test.
func TestST2SharedGrantPoolProducer(t *testing.T) {
	baseURL := strings.TrimSpace(os.Getenv("ST2_GRANT_POOL_URL"))
	if baseURL == "" {
		t.Skip("owned by Agent Manager's shared grant-pool parent test")
	}
	mode := strings.TrimSpace(os.Getenv("ST2_GRANT_POOL_MODE"))
	if mode != "admit" && mode != "cap" && mode != "wake" && mode != "wake-admit" && mode != "fault" && mode != "fault-task" {
		t.Fatalf("unsupported mode %q", mode)
	}
	subject := strings.TrimSpace(os.Getenv("ST2_GRANT_POOL_SUBJECT"))
	if subject == "" {
		t.Fatal("synthetic fixture subject missing")
	}
	teamID := "st2-prompt-" + mode + "-" + fmt.Sprint(time.Now().UnixNano())
	// The independent team fixture's canonical synthetic roster includes agent-1.
	memberID := "agent-1"

	roots := paths.RootsForTest(t)
	fileStore := newFileStore(t, roots)
	teamStore := fileStore.Teams().(*store.FileTeamStore)
	agentStore := fileStore.Agents().(*store.FileAgentStore)
	relationStore := fileStore.Relations()
	team := newIndependentTestTeam(teamID, "ST2 synthetic grant-pool fixture")
	if mode == "wake" || mode == "wake-admit" || mode == "fault" || mode == "fault-task" {
		team = newLeaderLedSingleProcessTestTeam(teamID, "ST2 finite scheduled canary", memberID)
		team.Purpose, team.PurposeSet = "delivery", true
		team.Lifetime, team.LifetimeSet = "finite", true
		team.Mission = "Investigate seeded finding ST2-CANARY-SEED-20261202"
		team.EffortRefs = []string{"effort:delivery"}
		team.HomePath = ".vrooli/work/delivery/st2-canary"
		team.Runtime.Mode = "single-process"
		team.Coordination.Pattern = "leader-led"
		team.Coordination.LeadAgentID = memberID
		team.Coordination.ReportingMode = "leader"
		team.Coordination.MessagingMode = "in-session"
		team.Execution.QueuePolicy = "serialized"
		team.Execution.MaxConcurrentRuns = 1
	}
	team.Enabled = true
	if mode != "wake" && mode != "wake-admit" && mode != "fault" && mode != "fault-task" {
		team.Execution.MaxConcurrentRuns = 8
	}
	if err := teamStore.Create(context.Background(), team); err != nil {
		t.Fatal(err)
	}
	if err := agentStore.Create(context.Background(), &store.Agent{ID: memberID, DisplayName: memberID}); err != nil {
		t.Fatal(err)
	}
	if err := relationStore.SetTeamMember(context.Background(), &store.TeamMemberRelation{TeamID: teamID, AgentID: memberID, Status: store.MemberStatusActive}); err != nil {
		t.Fatal(err)
	}
	profile := ""
	if mode == "wake" || mode == "wake-admit" || mode == "fault" || mode == "fault-task" {
		var err error
		profile, err = DefaultProfileKeyForRuntimeMode(team.Runtime.Mode)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := teamStore.SetHeartbeatConfig(context.Background(), teamID, memberID, &store.HeartbeatConfig{TeamID: teamID, AgentID: memberID, Schedule: "0 * * * *", Enabled: true, ProfileKey: profile}); err != nil {
		t.Fatal(err)
	}
	client := &st2GrantPoolAgentClient{baseURL: baseURL, token: os.Getenv("ST2_GRANT_POOL_TOKEN"), subject: subject, httpClient: &http.Client{Timeout: 5 * time.Second}, failCreateTask: mode == "fault-task"}
	executor := NewExecutor(teamStore, agentStore, client, roots.Config, nil, nil)
	queueDir := t.TempDir()
	queue := NewTeamExecutionStore(teamStore, executor, queueDir, client)
	executor.SetTeamExecStore(queue)
	t.Cleanup(func() { queue.Shutdown(); executor.Shutdown() })
	handlers := NewHandlers(HandlersDeps{RunCallerValidator: auth01ConversationVerifier{}, TeamStore: teamStore, AgentStore: agentStore, RelationStore: relationStore, Executor: executor, AgentClient: client, TeamExecStore: queue})
	router := mux.NewRouter()
	router.HandleFunc("/teams/{id}/trigger", handlers.TriggerTeam).Methods(http.MethodPost)
	server := httptest.NewServer(router)
	defer server.Close()
	var scheduled *Scheduler
	if mode == "wake" || mode == "wake-admit" || mode == "fault" || mode == "fault-task" {
		scheduled = NewScheduler(executor, client, teamStore, queue)
		scheduled.executeHeartbeat(context.Background(), teamID, memberID)
	} else {
		request, err := http.NewRequest(http.MethodPost, server.URL+"/teams/"+teamID+"/trigger", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer st2-synthetic-human")
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusAccepted {
			t.Fatalf("actual TriggerTeam returned %d: %s", response.StatusCode, body)
		}
	}

	deadline := time.Now().Add(8 * time.Second)
	var status TeamExecutionStatus
	for time.Now().Before(deadline) {
		status = queue.Status(teamID)
		if mode == "admit" && hasOwnerRunID(status, memberID) {
			break
		}
		if mode == "wake-admit" && hasOwnerRunID(status, memberID) {
			break
		}
		if (mode == "cap" || mode == "wake") && st2Contains(status.AdmissionDeferredAgentIDs, memberID) {
			break
		}
		if mode == "fault" {
			_, calls, _, httpStatus := client.canarySnapshot()
			if calls == 1 && httpStatus == http.StatusServiceUnavailable {
				break
			}
		}
		if mode == "fault-task" && client.taskCreateSnapshot() == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if mode == "wake-admit" {
		owner := ownerFor(status, memberID)
		if owner.RunID == "" || st2Contains(status.AdmissionDeferredAgentIDs, memberID) {
			t.Fatalf("scheduled wake was refused below the shared grant cap: %+v", status)
		}
		fmt.Printf("ST2_PROMPT_WAKE_ADMITTED=%s\n", owner.RunID)
	} else if mode == "admit" {
		owner := ownerFor(status, memberID)
		if owner.RunID == "" {
			t.Fatalf("PM queue failed to retain returned Agent Manager run ID: %+v", status)
		}
		fmt.Printf("ST2_PROMPT_RUN_ID=%s\n", owner.RunID)
		// Reopen the durable queue once, as Prompt Manager does on restart, and
		// verify reconciliation keeps this same owner run ID without duplication.
		queue.Shutdown()
		recovered := NewTeamExecutionStore(teamStore, executor, queueDir, client)
		executor.SetTeamExecStore(recovered)
		defer recovered.Shutdown()
		recovered.Recover(context.Background())
		reconciled := recovered.Status(teamID)
		if ownerFor(reconciled, memberID).RunID != owner.RunID {
			t.Fatalf("restart reconciliation changed/lost run ID: before=%+v after=%+v", owner, reconciled)
		}
		fmt.Printf("ST2_PROMPT_RECONCILED_RUN_ID=%s\n", ownerFor(reconciled, memberID).RunID)
		spendOutput := runST2SpendCommand(t, teamID, teamStore, client)
		fmt.Printf("ST2_SPEND_RUN_ID=%s\n", ownerFor(reconciled, memberID).RunID)
		fmt.Printf("ST2_SPEND_REPORT=%s\n", spendOutput)
	} else if mode == "cap" {
		if !st2Contains(status.AdmissionDeferredAgentIDs, memberID) {
			t.Fatalf("PM did not retain shared grant-cap refusal as durable deferred work: %+v", status)
		}
		persisted, err := os.ReadFile(queue.GetOrCreate(teamID).queueFilePath())
		if err != nil {
			t.Fatal(err)
		}
		var queueState persistedTeamQueue
		if err := json.Unmarshal(persisted, &queueState); err != nil {
			t.Fatal(err)
		}
		if len(queueState.Running) == 0 {
			t.Fatalf("deferred dispatch missing durable owner entry: %+v", queueState)
		}
		fmt.Printf("ST2_PROMPT_CAP_DEFERRED=%s\n", memberID)
	} else if mode == "fault" {
		prompt, calls, rejected, httpStatus := client.canarySnapshot()
		if len(prompt) == 0 || len(prompt) > 8192 || !strings.Contains(prompt, "ST2-CANARY-SEED-20261202") || calls != 1 || rejected || httpStatus != http.StatusServiceUnavailable {
			t.Fatalf("PM seeded dependency fault did not reach actual scheduled CreateRun path: prompt_bytes=%d calls=%d rejected=%t status=%d", len(prompt), calls, rejected, httpStatus)
		}
		verifySharedPoolRedCanary(t, client)
		fmt.Printf("ST2_FAULT_RED=hop=Agent Manager standing-grant admission; reason=seeded_service_unavailable; status=%d; prompt_bytes=%d; run_id=none\n", httpStatus, len(prompt))
	} else if mode == "fault-task" {
		prompt, taskCalls := client.taskSnapshot()
		_, runCalls, _, _ := client.canarySnapshot()
		if len(prompt) == 0 || len(prompt) > 8192 || !strings.Contains(prompt, "ST2-CANARY-SEED-20261202") || taskCalls != 1 || runCalls != 0 {
			t.Fatalf("PM task-create fault did not stop before run admission: prompt_bytes=%d task_calls=%d run_calls=%d", len(prompt), taskCalls, runCalls)
		}
		verifySharedPoolRedCanary(t, client)
		fmt.Printf("ST2_PM_FAULT_RED=hop=Prompt Manager task dispatch; reason=seeded_task_create_failure; prompt_bytes=%d; run_id=none\n", len(prompt))
	} else {
		if !st2Contains(status.AdmissionDeferredAgentIDs, memberID) {
			t.Fatalf("scheduled PM wake did not retain shared-cap deferred intent: %+v", status)
		}
		before := persistedOwner(t, queue, teamID, memberID)
		prompt, createCalls, rejected, _ := client.canarySnapshot()
		if len(prompt) == 0 || len(prompt) > 8192 || !strings.Contains(prompt, "ST2-CANARY-SEED-20261202") {
			t.Fatalf("scheduled finite prompt was absent, over 8 KiB, or missing its seeded marker: bytes=%d calls=%d", len(prompt), createCalls)
		}
		if createCalls != 1 || !rejected {
			t.Fatalf("red canary did not observe the actual Agent Manager grant-cap rejection: calls=%d rejected=%t", createCalls, rejected)
		}
		verifySharedPoolRedCanary(t, client)
		if before.AdmissionOrigin != AdmissionOriginScheduled || before.RunID != "" || before.TaskID == "" || before.IdempotencyKey == "" {
			t.Fatalf("scheduled cap intent lacked its stable retry identity: %+v", before)
		}
		fmt.Printf("ST2_PROMPT_CAP_DEFERRED=%s\n", memberID)
		fmt.Printf("ST2_GUARDS_RED=hop=Agent Manager standing-grant admission; reason=grant_limit_reached; prompt_bytes=%d; run_id=none\n", len(prompt))
		freedID := freeSharedSyntheticSlot(t, client)
		scheduled.executeHeartbeat(context.Background(), teamID, memberID)
		deadline = time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			status = queue.Status(teamID)
			if ownerFor(status, memberID).RunID != "" {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		after := persistedOwner(t, queue, teamID, memberID)
		owner := ownerFor(status, memberID)
		if owner.RunID == "" || after.TaskID != before.TaskID || after.IdempotencyKey != before.IdempotencyKey || after.AdmissionOrigin != AdmissionOriginScheduled {
			t.Fatalf("later eligible scheduled callback did not resolve the exact retained intent: before=%+v after=%+v owner=%+v freed=%s", before, after, owner, freedID)
		}
		fmt.Printf("ST2_PROMPT_WAKE_RUN_ID=%s\n", owner.RunID)
		fmt.Printf("ST2_PROMPT_WAKE_KEY=%s\n", after.IdempotencyKey)
		fmt.Printf("ST2_PROMPT_WAKE_FREED_ID=%s\n", freedID)
		fmt.Println("ST2_PROMPT_WAKE_IDEMPOTENT=true")
		fmt.Printf("ST2_GUARDS_GREEN=hop=Prompt Manager scheduled wake; prompt_bytes=%d; run_id=%s; marker=ST2-CANARY-SEED-20261202\n", len(prompt), owner.RunID)
	}
}

func verifySharedPoolRedCanary(t *testing.T, client *st2GrantPoolAgentClient) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, client.baseURL+"/fixture/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.httpClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var snapshot struct {
		Usage struct {
			ConcurrentRuns int `json:"ConcurrentRuns"`
		} `json:"usage"`
		Traces []struct {
			Producer string `json:"producer"`
		} `json:"traces"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(response.Body).Decode(&snapshot) != nil {
		t.Fatalf("read shared grant pool after red canary: status=%d", response.StatusCode)
	}
	if snapshot.Usage.ConcurrentRuns != 5 || len(snapshot.Traces) != 3 {
		t.Fatalf("red canary created or falsely admitted a run before recovery: usage=%d traces=%+v", snapshot.Usage.ConcurrentRuns, snapshot.Traces)
	}
}

func persistedOwner(t *testing.T, queue *TeamExecutionStore, teamID, memberID string) runningEntry {
	t.Helper()
	context := queue.GetOrCreate(teamID)
	context.mu.Lock()
	defer context.mu.Unlock()
	entry, ok := context.running[memberID]
	if !ok {
		t.Fatalf("no retained PM owner entry for %s/%s", teamID, memberID)
	}
	return entry
}

func freeSharedSyntheticSlot(t *testing.T, client *st2GrantPoolAgentClient) string {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, client.baseURL+"/fixture/free-slot", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+client.token)
	request.Header.Set("X-ST2-Subject", client.subject)
	response, err := client.httpClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("release synthetic eligible slot: status=%d body=%s", response.StatusCode, body)
	}
	var result struct {
		RunID string `json:"run_id"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil || result.RunID == "" {
		t.Fatalf("decode released shared-pool run ID: result=%+v err=%v", result, err)
	}
	return result.RunID
}

func hasOwnerRunID(status TeamExecutionStatus, agentID string) bool {
	return ownerFor(status, agentID).RunID != ""
}
func ownerFor(status TeamExecutionStatus, agentID string) TeamExecutionOwner {
	for _, owner := range status.Owners {
		if owner.AgentID == agentID {
			return owner
		}
	}
	return TeamExecutionOwner{}
}
func st2Contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// runST2SpendCommand joins the real PM attempt store and accounting handler to
// the shared AM fixture, then invokes the actual prompt-manager CLI once.
func runST2SpendCommand(t *testing.T, teamID string, teamStore *store.FileTeamStore, client *st2GrantPoolAgentClient) string {
	t.Helper()
	ctx := context.Background()
	missingRunID := "st2-unavailable-owner-read"
	if err := teamStore.AppendHeartbeatAttempt(ctx, teamID, &store.HeartbeatAttempt{
		ID: "st2-unavailable-declaration", TeamID: teamID, AgentID: "agent-1", RunID: missingRunID,
		Status: "running", Phase: "run_created", StartedAt: time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("record synthetic unavailable run declaration: %v", err)
	}
	accountingClient := &st2GrantPoolAccountingClient{AgentClient: client, shared: client}
	reporter := NewHandlers(HandlersDeps{TeamStore: teamStore, AgentClient: accountingClient, RunRegistry: NewRunRegistry(t.TempDir())})
	var accountingFailure string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/health"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "TeamsService/ListTeams"):
			wire, err := proto.Marshal(&teamsv1.ListTeamsResponse{Teams: []*teamsv1.Team{{Id: teamID, DisplayName: "Synthetic ST2 team"}}})
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/proto")
			w.Header().Set("Connect-Protocol-Version", "1")
			_, _ = w.Write(wire)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "HeartbeatService/ListRuns"):
			var request heartbeatv1.QueryRequest
			wire, err := io.ReadAll(r.Body)
			if err != nil || proto.Unmarshal(wire, &request) != nil {
				http.Error(w, "invalid synthetic accounting request", http.StatusBadRequest)
				return
			}
			query := url.Values{}
			for key, value := range request.GetQuery() {
				query.Set(key, value)
			}
			apiRequest := httptest.NewRequest(http.MethodGet, "/runs?"+query.Encode(), nil)
			apiResponse := httptest.NewRecorder()
			reporter.ListRuns(apiResponse, apiRequest)
			if apiResponse.Code != http.StatusOK {
				accountingFailure = fmt.Sprintf("status=%d query=%v body=%s", apiResponse.Code, request.Query, apiResponse.Body.String())
				http.Error(w, apiResponse.Body.String(), apiResponse.Code)
				return
			}
			var accounting any
			if err := json.Unmarshal(apiResponse.Body.Bytes(), &accounting); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			value, err := structpb.NewValue(accounting)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			wire, err = proto.Marshal(&heartbeatv1.JsonResponse{Data: value})
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/proto")
			w.Header().Set("Connect-Protocol-Version", "1")
			_, _ = w.Write(wire)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve synthetic test source path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), "../../../../.."))
	cliDir := filepath.Join(repoRoot, "scenarios", "prompt-manager", "cli")
	now := time.Now().UTC()
	start := now.Add(-time.Hour).Format(time.RFC3339)
	end := now.Add(time.Hour).Format(time.RFC3339)
	commandCtx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	cmd := exec.CommandContext(commandCtx, "go", "run", ".", "--api-base", server.URL, "team", "spend", "--start", start, "--end", end, "--json")
	cmd.Dir = cliDir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("actual team spend CLI failed: %v; accounting=%s\n%s", err, accountingFailure, output)
	}
	var report struct {
		Teams []struct {
			TeamID           string   `json:"teamId"`
			EstimatedCostUSD *float64 `json:"estimatedCostUSD"`
			KnownRuns        int      `json:"knownRuns"`
			ObservedRuns     int      `json:"observedRuns"`
			UnavailableRuns  int      `json:"unavailableRuns"`
			UnqueriedRuns    int      `json:"unqueriedRuns"`
			Partial          bool     `json:"partial"`
		} `json:"teams"`
	}
	if err := json.Unmarshal(output, &report); err != nil {
		t.Fatalf("decode actual team spend CLI JSON: %v\n%s", err, output)
	}
	if len(report.Teams) != 1 || report.Teams[0].TeamID != teamID || report.Teams[0].EstimatedCostUSD == nil || *report.Teams[0].EstimatedCostUSD != 0.625 || report.Teams[0].KnownRuns != 2 || report.Teams[0].ObservedRuns != 1 || report.Teams[0].UnavailableRuns != 1 || report.Teams[0].UnqueriedRuns != 0 || !report.Teams[0].Partial {
		t.Fatalf("actual team spend CLI hid an unknown/unavailable owner run or misreported the known UUID: %+v\n%s", report, output)
	}
	return fmt.Sprintf("team=%s estimate_usd=0.625 known=2 observed=1 unavailable=1 unqueried=0 partial=true", teamID)
}

type st2GrantPoolAgentClient struct {
	AgentClient
	baseURL               string
	token                 string
	subject               string
	httpClient            *http.Client
	canaryMu              sync.Mutex
	lastPrompt            string
	createRunCalls        int
	lastCreateRunRejected bool
	lastCreateRunStatus   int
	failCreateTask        bool
	createTaskCalls       int
}

func (c *st2GrantPoolAgentClient) GetTask(context.Context, string) (*Task, error) { return nil, nil }
func (c *st2GrantPoolAgentClient) CreateTask(_ context.Context, task *Task) (*Task, error) {
	c.canaryMu.Lock()
	c.createTaskCalls++
	c.lastPrompt = task.Description
	fail := c.failCreateTask
	c.canaryMu.Unlock()
	if fail {
		return nil, fmt.Errorf("seeded Prompt Manager task dispatch fault")
	}
	copy := *task
	copy.Status = "queued"
	return &copy, nil
}
func (c *st2GrantPoolAgentClient) taskCreateSnapshot() int {
	c.canaryMu.Lock()
	defer c.canaryMu.Unlock()
	return c.createTaskCalls
}
func (c *st2GrantPoolAgentClient) taskSnapshot() (string, int) {
	c.canaryMu.Lock()
	defer c.canaryMu.Unlock()
	return c.lastPrompt, c.createTaskCalls
}
func (c *st2GrantPoolAgentClient) CreateRun(ctx context.Context, req *CreateRunRequest) (*Run, error) {
	c.canaryMu.Lock()
	c.createRunCalls++
	c.canaryMu.Unlock()
	payload, err := json.Marshal(map[string]string{"producer": "prompt-manager", "task_id": req.TaskID, "run_idempotency_key": req.IdempotencyKey})
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/fixture/admit", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("X-ST2-Subject", c.subject)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, NewDispatchUncertainError(err)
	}
	defer response.Body.Close()
	c.canaryMu.Lock()
	c.lastCreateRunStatus = response.StatusCode
	c.canaryMu.Unlock()
	var result struct {
		RunID string `json:"run_id"`
	}
	_ = json.NewDecoder(response.Body).Decode(&result)
	if response.StatusCode == http.StatusTooManyRequests {
		c.canaryMu.Lock()
		c.lastCreateRunRejected = true
		c.canaryMu.Unlock()
		return nil, NewDispatchRejectedError(&AgentManagerHTTPError{StatusCode: response.StatusCode, Message: "synthetic standing grant cap", AdmissionReason: "grant_limit_reached"})
	}
	if response.StatusCode != http.StatusAccepted || result.RunID == "" {
		return nil, NewDispatchRejectedError(fmt.Errorf("fixture Agent Manager response status=%d run_id=%q", response.StatusCode, result.RunID))
	}
	return &Run{ID: result.RunID, TaskID: req.TaskID, Status: "RUN_STATUS_RUNNING", StartedAt: time.Now().UTC().Format(time.RFC3339)}, nil
}
func (c *st2GrantPoolAgentClient) canarySnapshot() (string, int, bool, int) {
	c.canaryMu.Lock()
	defer c.canaryMu.Unlock()
	return c.lastPrompt, c.createRunCalls, c.lastCreateRunRejected, c.lastCreateRunStatus
}
func (c *st2GrantPoolAgentClient) WaitForRun(ctx context.Context, _ string, _ time.Duration) (*Run, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (c *st2GrantPoolAgentClient) getRunWithPurpose(ctx context.Context, runID, purpose string) (*Run, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/fixture/getrun?run_id="+url.QueryEscape(runID), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("X-ST2-Subject", c.subject)
	request.Header.Set("X-ST2-Purpose", purpose)
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("shared fixture run lookup returned %d", response.StatusCode)
	}
	var run Run
	if err := json.NewDecoder(response.Body).Decode(&run); err != nil {
		return nil, err
	}
	return &run, nil
}
func (c *st2GrantPoolAgentClient) GetRun(ctx context.Context, runID string) (*Run, error) {
	return c.getRunWithPurpose(ctx, runID, "producer-reconcile")
}

type st2GrantPoolAccountingClient struct {
	AgentClient
	shared *st2GrantPoolAgentClient
}

func (c *st2GrantPoolAccountingClient) GetRun(ctx context.Context, runID string) (*Run, error) {
	return c.shared.getRunWithPurpose(ctx, runID, "team-spend-accounting")
}
func (c *st2GrantPoolAgentClient) GetRunEvents(context.Context, string, int64, int) ([]byte, error) {
	return []byte(`{"events":[]}`), nil
}
func (c *st2GrantPoolAgentClient) CancelTask(context.Context, string) error { return nil }
func (c *st2GrantPoolAgentClient) DeleteTask(context.Context, string) error { return nil }
func (c *st2GrantPoolAgentClient) ResolveProfile(context.Context, string) (*AgentProfile, error) {
	return &AgentProfile{}, nil
}
func (c *st2GrantPoolAgentClient) GetEffortEnrollment(context.Context, string) (*domainpb.EffortEnrollment, error) {
	return &domainpb.EffortEnrollment{EffortRef: "effort:delivery", TargetRevision: "st2-seeded-canary", Delivery: &domainpb.EffortDelivery{CommissionId: "st2-seeded-canary", State: "running", BudgetSeconds: 86400, MaxWorkers: 1, StartedAt: timestamppb.Now()}}, nil
}
