package wiring

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/orchestration/testutil"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	requestidentity "github.com/vrooli/api-core/identity"
)

// TestSharedGrantPoolAcrossProductionProducers is the disposable multi-process
// contract composition for the two existing Keep-alive routes. Both producer
// modules run their real entry handlers in separate go test processes and send
// their final create-run request to this one loopback AM reader/guard/repo.
func TestSharedGrantPoolAcrossProductionProducers(t *testing.T) {
	ctx := context.Background()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	fixtureBytes, err := os.ReadFile(filepath.Join("testdata", "standing-grant-concurrency-20.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture standingGrantConcurrencyFixture
	if err := json.Unmarshal(fixtureBytes, &fixture); err != nil {
		t.Fatal(err)
	}
	task := &domain.Task{ID: uuid.New(), Title: "ST2 shared grant pool", ScopePath: ".", Status: domain.TaskStatusQueued}
	if err := repos.Tasks.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	for i, seeded := range fixture.OpenRuns {
		run := &domain.Run{ID: uuid.New(), TaskID: task.ID, Status: domain.RunStatusRunning, Phase: domain.RunPhaseExecuting, OwnerSubject: seeded.Owner, ExecutionMode: domain.ExecutionMode(seeded.Mode), Summary: &domain.RunSummary{CostEstimate: seeded.Cost}}
		if err := repos.Runs.Create(ctx, run); err != nil {
			t.Fatalf("seed fixture row %d: %v", i, err)
		}
	}
	reader := standingGrantUsageReader{orch: orchestration.New(nil, repos.Tasks, repos.Runs, orchestration.WithEvents(events))}
	grant := &requestidentity.OperationGrant{ID: "st2-synthetic-shared-pool", Approver: fixture.TargetOwner, Policy: "run-creation", Operations: []string{"run.create"}, Targets: []string{"agent-manager:*"}, ExpiresAt: time.Now().Add(time.Hour)}
	const cap = 5
	token := uuid.NewString()
	type admissionTrace struct {
		Producer string `json:"producer"`
		RunID    string `json:"run_id"`
		TaskID   string `json:"task_id"`
		Key      string `json:"run_idempotency_key"`
	}
	var traceMu sync.Mutex
	var traces []admissionTrace
	var ownerReads []string
	var admissionMu sync.Mutex
	idempotentRuns := map[string]string{}
	faultNextProducer := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/fixture/seed-fault":
			if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("X-ST2-Subject") != fixture.TargetOwner {
				http.Error(w, "synthetic fixture identity required", http.StatusUnauthorized)
				return
			}
			var in struct {
				Producer string `json:"producer"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || (in.Producer != "prompt-manager" && in.Producer != "swarm-manager") {
				http.Error(w, "invalid synthetic fault target", http.StatusBadRequest)
				return
			}
			admissionMu.Lock()
			faultNextProducer[in.Producer] = true
			admissionMu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/fixture/admit":
			if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("X-ST2-Subject") != fixture.TargetOwner {
				http.Error(w, "synthetic fixture identity required", http.StatusUnauthorized)
				return
			}
			var in struct {
				Producer string `json:"producer"`
				TaskID   string `json:"task_id"`
				Key      string `json:"run_idempotency_key"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || (in.Producer != "prompt-manager" && in.Producer != "swarm-manager") || in.TaskID == "" || in.Key == "" {
				http.Error(w, "invalid fixture request", http.StatusBadRequest)
				return
			}
			admissionMu.Lock()
			defer admissionMu.Unlock()
			if faultNextProducer[in.Producer] {
				delete(faultNextProducer, in.Producer)
				http.Error(w, "seeded Agent Manager admission dependency fault", http.StatusServiceUnavailable)
				return
			}
			traceMu.Lock()
			if existingRunID := idempotentRuns[in.Key]; existingRunID != "" {
				traceMu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(map[string]string{"run_id": existingRunID, "task_id": in.TaskID})
				return
			}
			traceMu.Unlock()
			usage, _, readErr := reader.StandingGrantUsageWithRuns(r.Context(), fixture.TargetOwner, 100)
			if readErr != nil {
				http.Error(w, "grant usage unavailable", http.StatusInternalServerError)
				return
			}
			if authErr := authn.AuthorizeStandingGrant(grant, authn.StandingGrantLimits{MaxConcurrentRuns: cap}, usage, "run.create", "agent-manager:*", time.Now()); authErr != nil {
				http.Error(w, "grant_limit_reached", http.StatusTooManyRequests)
				return
			}
			run := &domain.Run{ID: uuid.New(), TaskID: task.ID, Status: domain.RunStatusRunning, Phase: domain.RunPhaseExecuting, OwnerSubject: fixture.TargetOwner, ExecutionMode: domain.ExecutionModeCodecPipe, Summary: &domain.RunSummary{CostEstimate: 0.625}}
			if createErr := repos.Runs.Create(r.Context(), run); createErr != nil {
				http.Error(w, "run persistence failed", http.StatusInternalServerError)
				return
			}
			traceMu.Lock()
			traces = append(traces, admissionTrace{Producer: in.Producer, RunID: run.ID.String(), TaskID: in.TaskID, Key: in.Key})
			idempotentRuns[in.Key] = run.ID.String()
			traceMu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]string{"run_id": run.ID.String(), "task_id": task.ID.String()})
		case r.Method == http.MethodGet && r.URL.Path == "/fixture/getrun":
			if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("X-ST2-Subject") != fixture.TargetOwner {
				http.Error(w, "synthetic fixture identity required", http.StatusUnauthorized)
				return
			}
			runID, parseErr := uuid.Parse(r.URL.Query().Get("run_id"))
			if parseErr != nil {
				http.NotFound(w, r)
				return
			}
			run, getErr := repos.Runs.Get(r.Context(), runID)
			if getErr != nil || run == nil || run.OwnerSubject != fixture.TargetOwner || run.ExecutionMode != domain.ExecutionModeCodecPipe {
				http.NotFound(w, r)
				return
			}
			if r.Header.Get("X-ST2-Purpose") == "team-spend-accounting" {
				traceMu.Lock()
				ownerReads = append(ownerReads, runID.String())
				traceMu.Unlock()
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": run.ID.String(), "task_id": run.TaskID.String(), "status": "RUN_STATUS_RUNNING", "summary": map[string]any{"cost_estimate": run.Summary.CostEstimate}})
		case r.Method == http.MethodPost && r.URL.Path == "/fixture/free-slot":
			if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("X-ST2-Subject") != fixture.TargetOwner {
				http.Error(w, "synthetic fixture identity required", http.StatusUnauthorized)
				return
			}
			traceMu.Lock()
			freeID := ""
			for _, trace := range traces {
				if trace.Producer == "prompt-manager" {
					freeID = trace.RunID
					break
				}
			}
			traceMu.Unlock()
			parsedID, parseErr := uuid.Parse(freeID)
			if parseErr != nil {
				http.Error(w, "no PM run available to terminalize", http.StatusConflict)
				return
			}
			run, getErr := repos.Runs.Get(r.Context(), parsedID)
			if getErr != nil || run == nil || run.OwnerSubject != fixture.TargetOwner || run.ExecutionMode != domain.ExecutionModeCodecPipe {
				http.Error(w, "PM synthetic run not found", http.StatusNotFound)
				return
			}
			run.Status = domain.RunStatusComplete
			run.Phase = domain.RunPhaseCompleted
			endedAt := time.Now().UTC()
			run.EndedAt = &endedAt
			if updateErr := repos.Runs.Update(r.Context(), run); updateErr != nil {
				http.Error(w, "PM synthetic run terminalization failed", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"run_id": freeID})
		case r.Method == http.MethodGet && r.URL.Path == "/fixture/snapshot":
			usage, runs, readErr := reader.StandingGrantUsageWithRuns(r.Context(), fixture.TargetOwner, 100)
			if readErr != nil {
				http.Error(w, "grant usage unavailable", http.StatusInternalServerError)
				return
			}
			ids := make([]string, 0, len(runs))
			for _, run := range runs {
				ids = append(ids, run.ID.String())
			}
			traceMu.Lock()
			copyTraces := append([]admissionTrace(nil), traces...)
			traceMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"usage": usage, "run_ids": ids, "traces": copyTraces, "seed_rows": len(fixture.OpenRuns)})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	setChildren := func(mode string) []string {
		return []string{"ST2_GRANT_POOL_URL=" + server.URL, "ST2_GRANT_POOL_TOKEN=" + token, "ST2_GRANT_POOL_SUBJECT=" + fixture.TargetOwner, "ST2_GRANT_POOL_MODE=" + mode}
	}
	repoRoot := repositoryRoot(t)
	call := func(scenario, mode string) string {
		t.Helper()
		moduleDir := filepath.Join(repoRoot, "scenarios", scenario, "api")
		pkg := "./internal/execution"
		if scenario == "prompt-manager" {
			pkg = "./internal/heartbeat"
		}
		childCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		cmd := exec.CommandContext(childCtx, "go", "test", "-run", "^TestST2SharedGrantPoolProducer$", "-count=1", "-v", pkg)
		cmd.Dir = moduleDir
		cmd.Env = append(os.Environ(), setChildren(mode)...)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s producer %s failed: %v\n%s", scenario, mode, err, output)
		}
		t.Logf("%s producer %s subprocess:\n%s", scenario, mode, output)
		return string(output)
	}
	snapshot := func() struct {
		Usage    authn.StandingGrantUsage `json:"usage"`
		RunIDs   []string                 `json:"run_ids"`
		Traces   []admissionTrace         `json:"traces"`
		SeedRows int                      `json:"seed_rows"`
	} {
		t.Helper()
		response, err := server.Client().Get(server.URL + "/fixture/snapshot")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var out struct {
			Usage    authn.StandingGrantUsage `json:"usage"`
			RunIDs   []string                 `json:"run_ids"`
			Traces   []admissionTrace         `json:"traces"`
			SeedRows int                      `json:"seed_rows"`
		}
		if response.StatusCode != http.StatusOK || json.NewDecoder(response.Body).Decode(&out) != nil {
			t.Fatalf("bad AM snapshot status=%d", response.StatusCode)
		}
		return out
	}
	seedAdmissionFault := func(producer string) {
		t.Helper()
		payload, _ := json.Marshal(map[string]string{"producer": producer})
		request, err := http.NewRequest(http.MethodPost, server.URL+"/fixture/seed-fault", strings.NewReader(string(payload)))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("X-ST2-Subject", fixture.TargetOwner)
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNoContent {
			t.Fatalf("seed one-shot %s admission fault: status=%d", producer, response.StatusCode)
		}
	}
	idFromOutput := func(output, marker string) string {
		t.Helper()
		for _, line := range strings.Split(output, "\n") {
			if strings.HasPrefix(line, marker) {
				return strings.TrimSpace(strings.TrimPrefix(line, marker))
			}
		}
		t.Fatalf("producer output omitted %s: %s", marker, output)
		return ""
	}
	initial := snapshot()
	t.Logf("shared pool initial snapshot: %+v", initial)
	if initial.Usage.ConcurrentRuns != 2 || initial.Usage.CommittedBudgetUSD != 5 || initial.SeedRows != 24 || len(initial.RunIDs) != 2 {
		t.Fatalf("bad seeded baseline: %+v", initial)
	}
	badIdentity, err := server.Client().Post(server.URL+"/fixture/admit", "application/json", strings.NewReader(`{"producer":"swarm-manager","task_id":"bad","run_idempotency_key":"bad"}`))
	if err != nil {
		t.Fatal(err)
	}
	badIdentity.Body.Close()
	if badIdentity.StatusCode != http.StatusUnauthorized || snapshot().Usage.ConcurrentRuns != 2 {
		t.Fatalf("fixture failed open for untrusted caller: status=%d", badIdentity.StatusCode)
	}
	pmFirst := call("prompt-manager", "admit")
	if !strings.Contains(pmFirst, "ST2_PROMPT_RUN_ID=") || !strings.Contains(pmFirst, "ST2_PROMPT_RECONCILED_RUN_ID=") || !strings.Contains(pmFirst, "ST2_SPEND_RUN_ID=") || !strings.Contains(pmFirst, "ST2_SPEND_REPORT=") {
		t.Fatalf("PM successful route/reconciliation missing evidence:\n%s", pmFirst)
	}
	afterPM := snapshot()
	t.Logf("shared pool after Prompt Manager admission: %+v", afterPM)
	if afterPM.Usage.ConcurrentRuns != 3 || len(afterPM.Traces) != 1 || afterPM.Traces[0].Producer != "prompt-manager" || idFromOutput(pmFirst, "ST2_PROMPT_RUN_ID=") != afterPM.Traces[0].RunID {
		t.Fatalf("PM route did not contribute exactly one shared eligible run: %+v", afterPM)
	}
	if idFromOutput(pmFirst, "ST2_SPEND_RUN_ID=") != afterPM.Traces[0].RunID {
		t.Fatalf("PM spend did not use its actual shared-pool UUID: %s", pmFirst)
	}
	traceMu.Lock()
	readCount := 0
	for _, id := range ownerReads {
		if id == afterPM.Traces[0].RunID {
			readCount++
		}
	}
	traceMu.Unlock()
	if readCount != 1 {
		t.Fatalf("PM accounting must read the exact producer UUID once from the shared AM repository; id=%s reads=%d", afterPM.Traces[0].RunID, readCount)
	}
	swarmFirst := call("swarm-manager", "admit")
	if !strings.Contains(swarmFirst, "ST2_SWARM_RUN_ID=") {
		t.Fatalf("Swarm accepted goal did not return run ID:\n%s", swarmFirst)
	}
	afterSwarm := snapshot()
	t.Logf("shared pool after Swarm admission: %+v", afterSwarm)
	if afterSwarm.Usage.ConcurrentRuns != 4 || len(afterSwarm.Traces) != 2 || afterSwarm.Traces[1].Producer != "swarm-manager" || idFromOutput(swarmFirst, "ST2_SWARM_RUN_ID=") != afterSwarm.Traces[1].RunID {
		t.Fatalf("Swarm route did not use the shared pool: %+v", afterSwarm)
	}
	pmSecond := call("prompt-manager", "admit")
	if !strings.Contains(pmSecond, "ST2_PROMPT_RUN_ID=") {
		t.Fatalf("second PM route did not reach the cap:\n%s", pmSecond)
	}
	atCap := snapshot()
	t.Logf("shared pool at declared cap: %+v", atCap)
	if atCap.Usage.ConcurrentRuns != cap || len(atCap.Traces) != 3 || idFromOutput(pmSecond, "ST2_PROMPT_RUN_ID=") != atCap.Traces[2].RunID {
		t.Fatalf("shared cap was not reached from both producers: %+v", atCap)
	}
	pmLocalFault := call("prompt-manager", "fault-task")
	if !strings.Contains(pmLocalFault, "ST2_PM_FAULT_RED=hop=Prompt Manager task dispatch") {
		t.Fatalf("Prompt Manager task dispatch fault did not turn its scheduled canary red:\n%s", pmLocalFault)
	}
	if faultSnapshot := snapshot(); faultSnapshot.Usage.ConcurrentRuns != cap || len(faultSnapshot.Traces) != 3 {
		t.Fatalf("Prompt Manager task dispatch fault admitted a false run: %+v", faultSnapshot)
	}
	seedAdmissionFault("prompt-manager")
	pmFault := call("prompt-manager", "fault")
	if !strings.Contains(pmFault, "ST2_FAULT_RED=hop=Agent Manager standing-grant admission") {
		t.Fatalf("PM did not expose the seeded shared-dependency fault as red:\n%s", pmFault)
	}
	if faultSnapshot := snapshot(); faultSnapshot.Usage.ConcurrentRuns != cap || len(faultSnapshot.Traces) != 3 {
		t.Fatalf("PM dependency fault admitted a false run: %+v", faultSnapshot)
	}
	seedAdmissionFault("swarm-manager")
	swarmFault := call("swarm-manager", "fault")
	if !strings.Contains(swarmFault, "ST2_SWARM_FAULT_RED=hop=Agent Manager standing-grant admission") {
		t.Fatalf("Swarm did not expose the seeded shared-dependency fault as red:\n%s", swarmFault)
	}
	if faultSnapshot := snapshot(); faultSnapshot.Usage.ConcurrentRuns != cap || len(faultSnapshot.Traces) != 3 {
		t.Fatalf("Swarm dependency fault admitted a false run: %+v", faultSnapshot)
	}
	swarmLocalFault := call("swarm-manager", "fault-local")
	if !strings.Contains(swarmLocalFault, "ST2_SWARM_LOCAL_FAULT_RED=hop=Swarm Manager goal-run dispatch") {
		t.Fatalf("Swarm local goal-run fault did not turn the accepted route red:\n%s", swarmLocalFault)
	}
	if faultSnapshot := snapshot(); faultSnapshot.Usage.ConcurrentRuns != cap || len(faultSnapshot.Traces) != 3 {
		t.Fatalf("Swarm local fault admitted a false run: %+v", faultSnapshot)
	}
	pmWakeOutput := call("prompt-manager", "wake")
	if !strings.Contains(pmWakeOutput, "ST2_PROMPT_CAP_DEFERRED=") || !strings.Contains(pmWakeOutput, "ST2_PROMPT_WAKE_RUN_ID=") || !strings.Contains(pmWakeOutput, "ST2_PROMPT_WAKE_IDEMPOTENT=true") || !strings.Contains(pmWakeOutput, "ST2_GUARDS_RED=hop=Agent Manager standing-grant admission") || !strings.Contains(pmWakeOutput, "ST2_GUARDS_GREEN=hop=Prompt Manager scheduled wake") {
		t.Fatalf("PM did not defer at cap and retry the same intent once on its next scheduled callback:\n%s", pmWakeOutput)
	}
	afterPMCap := snapshot()
	t.Logf("shared pool after Prompt Manager deferred intent's later callback: %+v", afterPMCap)
	if afterPMCap.Usage.ConcurrentRuns != cap || len(afterPMCap.Traces) != 4 {
		t.Fatalf("PM scheduled retry did not consume exactly one slot in the shared pool: %+v", afterPMCap)
	}
	if afterPMCap.Traces[3].Producer != "prompt-manager" || afterPMCap.Traces[3].RunID != idFromOutput(pmWakeOutput, "ST2_PROMPT_WAKE_RUN_ID=") || afterPMCap.Traces[3].Key != idFromOutput(pmWakeOutput, "ST2_PROMPT_WAKE_KEY=") || afterPMCap.Traces[3].TaskID == "" {
		t.Fatalf("later PM wake did not retain the exact run ID and idempotency key in shared-pool trace: output=%s trace=%+v", pmWakeOutput, afterPMCap.Traces[3])
	}
	if out := call("swarm-manager", "cap"); !strings.Contains(out, "ST2_SWARM_CAP_REFUSED=") || !strings.Contains(out, "ST2_SWARM_REFUSED_GOAL_PENDING=") {
		t.Fatalf("Swarm did not fail closed at shared cap:\n%s", out)
	}
	final := snapshot()
	t.Logf("shared pool after Swarm cap refusal: %+v", final)
	if final.Usage.ConcurrentRuns != cap || len(final.Traces) != 4 || len(final.RunIDs) != cap {
		t.Fatalf("cap refusal created a false run: %+v", final)
	}
	t.Logf("shared pool proved: baseline=%d, PM and Swarm admitted under cap=%d, PM and Swarm cap outcomes retained, final IDs=%v traces=%+v", initial.Usage.ConcurrentRuns, cap, final.RunIDs, final.Traces)
}

// TestSharedGrantPoolAllowsPromptManagerScheduledWakeBelowCapWith20Unrelated
// proves the real scheduled Prompt Manager wake reaches Agent Manager admission
// while 20 unrelated sessions are open and the grant owner's two runs remain
// below the declared cap of three.
func TestSharedGrantPoolAllowsPromptManagerScheduledWakeBelowCapWith20Unrelated(t *testing.T) {
	ctx := context.Background()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	fixtureBytes, err := os.ReadFile(filepath.Join("testdata", "standing-grant-concurrency-20.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture standingGrantConcurrencyFixture
	if err := json.Unmarshal(fixtureBytes, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.OpenRuns) != 24 {
		t.Fatalf("expected 24 rows (2 owner, 20 unrelated, 2 excluded), got %d", len(fixture.OpenRuns))
	}
	task := &domain.Task{ID: uuid.New(), Title: "ST2 Prompt Manager scheduled wake", ScopePath: ".", Status: domain.TaskStatusQueued}
	if err := repos.Tasks.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	for i, seeded := range fixture.OpenRuns {
		run := &domain.Run{ID: uuid.New(), TaskID: task.ID, Status: domain.RunStatusRunning, Phase: domain.RunPhaseExecuting, OwnerSubject: seeded.Owner, ExecutionMode: domain.ExecutionMode(seeded.Mode), Summary: &domain.RunSummary{CostEstimate: seeded.Cost}}
		if err := repos.Runs.Create(ctx, run); err != nil {
			t.Fatalf("seed fixture row %d: %v", i, err)
		}
	}
	reader := standingGrantUsageReader{orch: orchestration.New(nil, repos.Tasks, repos.Runs, orchestration.WithEvents(events))}
	grant := &requestidentity.OperationGrant{ID: "st2-synthetic-prompt-wake", Approver: fixture.TargetOwner, Policy: "run-creation", Operations: []string{"run.create"}, Targets: []string{"agent-manager:*"}, ExpiresAt: time.Now().Add(time.Hour)}
	token := uuid.NewString()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/fixture/admit" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("X-ST2-Subject") != fixture.TargetOwner {
			http.Error(w, "synthetic fixture identity required", http.StatusUnauthorized)
			return
		}
		var in struct {
			Producer string `json:"producer"`
			TaskID   string `json:"task_id"`
			Key      string `json:"run_idempotency_key"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Producer != "prompt-manager" || in.TaskID == "" || in.Key == "" {
			http.Error(w, "invalid Prompt Manager fixture request", http.StatusBadRequest)
			return
		}
		usage, _, readErr := reader.StandingGrantUsageWithRuns(r.Context(), fixture.TargetOwner, 100)
		if readErr != nil {
			http.Error(w, "grant usage unavailable", http.StatusInternalServerError)
			return
		}
		if authErr := authn.AuthorizeStandingGrant(grant, authn.StandingGrantLimits{MaxConcurrentRuns: 3}, usage, "run.create", "agent-manager:*", time.Now()); authErr != nil {
			http.Error(w, "grant_limit_reached", http.StatusTooManyRequests)
			return
		}
		run := &domain.Run{ID: uuid.New(), TaskID: task.ID, Status: domain.RunStatusRunning, Phase: domain.RunPhaseExecuting, OwnerSubject: fixture.TargetOwner, ExecutionMode: domain.ExecutionModeCodecPipe, Summary: &domain.RunSummary{CostEstimate: 0.625}}
		if err := repos.Runs.Create(r.Context(), run); err != nil {
			http.Error(w, "run persistence failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{"run_id": run.ID.String(), "task_id": task.ID.String()})
	}))
	defer server.Close()
	childCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(childCtx, "go", "test", "-run", "^TestST2SharedGrantPoolProducer$", "-count=1", "-v", "./internal/heartbeat")
	cmd.Dir = filepath.Join(repositoryRoot(t), "scenarios", "prompt-manager", "api")
	cmd.Env = append(os.Environ(), "ST2_GRANT_POOL_URL="+server.URL, "ST2_GRANT_POOL_TOKEN="+token, "ST2_GRANT_POOL_SUBJECT="+fixture.TargetOwner, "ST2_GRANT_POOL_MODE=wake-admit")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Prompt Manager scheduled wake failed: %v\n%s", err, output)
	}
	var runID string
	for _, line := range strings.Split(string(output), "\n") {
		if strings.HasPrefix(line, "ST2_PROMPT_WAKE_ADMITTED=") {
			runID = strings.TrimPrefix(line, "ST2_PROMPT_WAKE_ADMITTED=")
		}
	}
	if runID == "" {
		t.Fatalf("Prompt Manager scheduled wake omitted admission marker:\n%s", output)
	}
	usage, counted, err := reader.StandingGrantUsageWithRuns(ctx, fixture.TargetOwner, 100)
	if err != nil {
		t.Fatal(err)
	}
	if usage.ConcurrentRuns != 3 || usage.CommittedBudgetUSD != 5.625 || len(counted) != 3 {
		t.Fatalf("shared usage after scheduled wake = %+v, rows=%d; want three owner runs and $5.625", usage, len(counted))
	}
	parsedRunID, err := uuid.Parse(runID)
	if err != nil {
		t.Fatalf("invalid scheduled wake run ID %q: %v", runID, err)
	}
	found := false
	for _, run := range counted {
		if run.ID == parsedRunID {
			found = true
		}
	}
	if !found {
		t.Fatalf("scheduled wake run %s was not counted in the shared grant pool", runID)
	}
	t.Logf("Prompt Manager scheduled wake admitted run %s with 20 unrelated sessions and 2 of 3 grant slots previously in use", runID)
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "../../../../.."))
}
