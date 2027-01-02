//go:build integration

package orchestration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/runner/codecs"
	runnercore "agent-manager/internal/adapters/runner/core"
	agentconfig "agent-manager/internal/config"
	"agent-manager/internal/domain"
	"agent-manager/internal/eventlog"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/rolepolicy"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
)

type localGoalCodec struct {
	*codecs.OpenCode
	config string
}

func (c localGoalCodec) BuildEnv(tag string, extras map[string]string) []string {
	return append(c.OpenCode.BuildEnv(tag, extras), "OPENCODE_CONFIG="+c.config, "OPENCODE_DISABLE_MODELS_FETCH=true")
}

type localGoalResolver struct{ primary string }

func (l localGoalResolver) Resolve(_ context.Context, r domain.RunnerType, role string) (rolepolicy.ResolvedRole, error) {
	if r == domain.RunnerTypeOpenCode && role != "code.research" {
		return rolepolicy.ResolvedRole{}, fmt.Errorf("unexpected research route %s", role)
	}
	if l.primary != "" && r == domain.RunnerTypeOpenCode {
		return rolepolicy.ResolvedRole{Runner: r, Role: role, Model: l.primary, Fallbacks: []string{"fixture/loop"}}, nil
	}
	return rolepolicy.ResolvedRole{Runner: r, Role: role, Model: "fixture/loop"}, nil
}

// Exercise the installed CLI, session storage, codec, engine and event store.
// Dispatch authorization and model responses are local fixtures. No cloud account or active commission is used.
func TestOpenCodeGoalLocalProvider(t *testing.T) {
	for _, scenario := range []string{"expired provider", "unavailable model", "bounded continuation", "unchanged read", "long continuation", "unsupported claim", "disable during invocation", "placeholder blocker", "compact completed", "compact failed", "single turn", "review timer", "review timer pressure"} {
		t.Run(scenario, func(t *testing.T) { runLocalGoalProbe(t, scenario) })
	}
}

func runLocalGoalProbe(t *testing.T, scenario string) {
	timer := strings.HasPrefix(scenario, "review timer")
	pressureWake := scenario == "review timer pressure"
	primaryModel := ""
	switch scenario {
	case "expired provider":
		primaryModel = "expired/primary"
	case "unavailable model":
		primaryModel = "fixture/missing"
	}
	single := scenario == "single turn"
	t.Setenv(managedOpenCodeGoalLoopRequiredEnv, "")
	claim, disable, blocker := scenario == "unsupported claim", scenario == "disable during invocation", scenario == "placeholder blocker"
	compact := strings.HasPrefix(scenario, "compact ")
	claim = claim || compact
	stop, turns := "budget", 3
	if claim {
		stop, turns = "pending_verification", 1
	}
	if scenario == "unchanged read" {
		stop, turns = "no_progress", 2
	}
	if scenario == "long continuation" {
		turns = 10
	}
	if scenario == "compact failed" {
		stop = "compaction_failed"
	}
	if blocker {
		stop, turns = "goal_blocked", 1
	}
	if disable {
		stop, turns = "goal_loop_disabled", 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	dispatch, request, principal, stub, _ := researchDispatchFixture(t)
	dispatch.Runner = "opencode"
	dispatch.ProfileKey += "-opencode"
	request.Runner = dispatch.Runner
	request.HandoffContract = handoffContractID
	stub.response.ResearchDispatchRequest = request
	stub.response.AllowanceHours = 12
	stub.response.AdmissionContracts = researchHandoffFixture(request.CommissionID)
	principal.ExpiresAt = time.Now().Add(time.Hour)
	ctx = identity.WithPrincipal(ctx, principal)
	home := dispatch.ProjectRoot
	charter := filepath.Join(dispatch.ResearchHome, "cohorts", request.CommissionID, "README.md")
	if err := os.MkdirAll(filepath.Dir(charter), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(charter, []byte("local session probe"), 0600); err != nil {
		t.Fatal(err)
	}
	approve := researchDispatchApproverFunc(func(_ context.Context, asked ResearchDispatchRequest) (ResearchDispatchApproval, error) {
		if asked != request {
			return ResearchDispatchApproval{}, fmt.Errorf("unexpected dispatch")
		}
		approval := stub.response
		approval.CheckedAt = time.Now().UTC()
		approval.ExpiresAt = approval.CheckedAt.Add(time.Minute)
		return approval, nil
	})
	t.Setenv("HOME", home)
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	if err := os.Mkdir(filepath.Join(cache, "opencode"), 0700); err != nil {
		t.Fatal(err)
	}
	window := 16000
	if timer {
		// Leave room for the Desk tool receipt and the full review wake prompt.
		window = 128000
	}
	modelCatalog := fmt.Sprintf(`{"fixture":{"models":{"loop":{"limit":{"context":%d,"output":1024}}}}}`, window)
	if err := os.WriteFile(filepath.Join(cache, "opencode", "models.json"), []byte(modelCatalog), 0600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "XAI_API_KEY"} {
		t.Setenv(key, "")
	}
	repos, eventStore, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	settingsPath := filepath.Join(t.TempDir(), "orchestration-settings.json")
	settingsStore, err := agentconfig.NewOrchestrationSettingsStore(settingsPath)
	if err != nil {
		t.Fatalf("settings store: %v", err)
	}
	settings := settingsStore.Get()
	settings.GoalLoop.Enabled = !single
	settings.GoalLoop.MaxTurns = max(3, turns)
	wantCompactPercent := 35
	if compact {
		settings.GoalLoop.CompactPercent = 30
		wantCompactPercent = 30
	}
	settings.GoalLoop.ModelWindows = map[string]int64{"fixture/loop": int64(window)}
	settings.GoalLoop.MaxConsecutiveUnknown = 2
	if err := settingsStore.Update(settings); err != nil {
		t.Fatalf("enable goal loop: %v", err)
	}
	if settingsStore.Get().GoalLoop.Enabled != !single {
		t.Fatalf("settings store did not retain goalLoop.enabled")
	}

	ready := make(chan struct{})
	var svc *Orchestrator
	var review *localReviewProbe
	var qualification sync.Once
	var mu sync.Mutex
	var requests []string
	var reads int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		if strings.Contains(string(body), "verify the release.") {
			mu.Lock()
			requests = append(requests, string(body))
			// Check delegation while the actual runner is live. A terminal
			// receipt would exercise a different admission path.
			qualification.Do(func() {
				if disable {
					current := settingsStore.Get()
					current.GoalLoop.Enabled = false
					if err := settingsStore.Update(current); err != nil {
						t.Error(err)
					}
				}
				parent, err := repos.Runs.GetByIdempotencyKey(ctx, "research-desk/commission/"+request.CommissionID)
				if err != nil || parent == nil || parent.Status != domain.RunStatusRunning || researchDeadline(parent) == nil {
					t.Errorf("missing live research manager: %v", err)
					return
				}
				role := "code.research"
				<-ready
				if review != nil {
					review.runID = parent.ID
				}
				flow := createRunFlow{o: svc, parent: parent, task: &domain.Task{ID: uuid.New()}, req: CreateRunRequest{ParentRunID: &parent.ID, RoleRef: &role}}
				flow.contractBinding = &domain.AdmissionContractBinding{ContractID: "research:topic:AU2"}
				if len(parent.AdmissionContracts) != 11 || flow.admitResearchHandoff(ctx) == nil {
					t.Error("live manager lost handoff enforcement")
				}
				flow.contractBinding.ContractID = "research:topic:AU1"
				if err := flow.admitResearchHandoff(ctx); err != nil {
					t.Errorf("producer held: %v", err)
				}
				if err := flow.resolveConfiguration(ctx); err != nil {
					t.Errorf("cannot resolve child role: %v", err)
					return
				}
				if err := flow.freezeRunContract(ctx); err != nil {
					t.Errorf("cannot freeze child role: %v", err)
					return
				}
				if err := dependentDelegationAdmissionError(parent, flow.resolvedConfig); err != nil {
					t.Errorf("live OpenCode manager cannot delegate its own model: %v", err)
				}
			})
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "text/event-stream")
		// The first read publishes the runner's session before Desk can
		// retain its launch. Only then may the manager request a review.
		summaryRequest := strings.LastIndex(string(body), "## Objective") > strings.LastIndex(string(body), `"role":"user"`)
		wake := strings.Contains(string(body), "does not establish worker health or completion")
		read := strings.Contains(string(body), "verify the release.") && strings.Contains(string(body), `"tools":`) && strings.Contains(string(body), `"role":"tool"`)
		if timer && !summaryRequest && (wake || read) {
			review.respond(t, r.Context(), w, string(body), pressureWake)
			return
		}
		if !claim && !blocker && !summaryRequest && strings.Contains(string(body), "verify the release.") && strings.LastIndex(string(body), `"role":"user"`) > strings.LastIndex(string(body), `"role":"tool"`) {
			// A park terminates the command before that tool step's usage is
			// committed. Exercise the last fully observed parent request.
			mu.Lock()
			reads++
			path := filepath.Join(home, "role.json")
			if scenario != "unchanged read" && !timer {
				path = filepath.Join(home, fmt.Sprintf("read-%d.json", reads))
				if err := os.WriteFile(path, []byte(fmt.Sprintf(`{"proof":%d}`, reads)), 0600); err != nil {
					t.Error(err)
				}
			}
			mu.Unlock()
			input := 0
			if timer {
				input = 5000
			}
			if pressureWake {
				input = 50000
			}
			fmt.Fprintf(w, `data: {"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_probe","type":"function","function":{"name":"read","arguments":"{\"path\":\"`+filepath.ToSlash(path)+`\"}"}}]},"finish_reason":null}]}

data: {"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":%d,"completion_tokens":0,"total_tokens":%d}}

data: [DONE]

`, input, input)
			return
		}
		// A bare marker forces the next invocation to recover the actual
		// previous report from the event store to recognize repetition.
		reply := `outstanding probe\nGOAL-STATUS: continue`
		if claim || (pressureWake && summaryRequest) {
			reply = "GOAL-STATUS: achieved"
			if (scenario == "compact completed" || pressureWake) && summaryRequest {
				reply = `## Objective\n- test\n## Requirements\n- test\n## Decisions\n- test\n## Work State\n### Completed\n- test\n### Active\n- test\n### Blocked\n- test\n## Next Move\n- test\n## Relevant Files\n- test\n## Important Context\n- test`
			}
		} else if blocker {
			reply = "GOAL-STATUS: blocked - " + blockerPlaceholder
			if strings.Contains(string(body), "A turn with no status line") {
				reply = "GOAL-STATUS: blocked - operator must approve publication"
			}
		}
		fmt.Fprint(w, `data: {"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{"role":"assistant","content":"`+reply+`"},"finish_reason":null}]}

data: {"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5000,"completion_tokens":9,"total_tokens":5009}}

data: [DONE]

`)
	}))
	defer server.Close()
	dir := home
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`{"enabled_providers":["fixture"],"model":"fixture/loop","small_model":"fixture/loop","provider":{"fixture":{"npm":"@ai-sdk/openai-compatible","name":"fixture","options":{"baseURL":"%s/v1","apiKey":"fixture"},"models":{"loop":{"name":"loop","limit":{"context":%d,"output":1024}}}}}}`, server.URL, window)
	if scenario == "expired provider" {
		primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"This API key has expired. Create a new API key in OpenCode Console.","type":"authentication_error"}}`)
		}))
		defer primary.Close()
		var conf map[string]any
		if err := json.Unmarshal([]byte(cfg), &conf); err != nil {
			t.Fatal(err)
		}
		conf["enabled_providers"] = []string{"expired", "fixture"}
		conf["provider"].(map[string]any)["expired"] = map[string]any{"npm": "@ai-sdk/openai-compatible", "name": "expired", "options": map[string]string{"baseURL": primary.URL + "/v1", "apiKey": "fixture"}, "models": map[string]any{"primary": map[string]any{"name": "primary", "limit": map[string]int{"context": 16000, "output": 1024}}}}
		data, err := json.Marshal(conf)
		if err != nil {
			t.Fatal(err)
		}
		cfg = string(data)
	}
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "role.json")
	catalog := `{"fixture":"read this harmless local file"}`
	if err := os.WriteFile(path, []byte(catalog), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := rolepolicy.NewState("../../../config/role-policy-catalog.json", rolepolicy.Requirement{Required: true})
	if err != nil {
		t.Fatal(err)
	}
	registry := runner.NewRegistry()

	codec, err := codecs.NewOpenCode()
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(runnercore.NewRunner(localGoalCodec{codec, filepath.Join(home, "opencode.json")}, runner.NewHostLauncher(), nil)); err != nil {
		t.Fatal(err)
	}
	svc = New(
		repos.Profiles,
		repos.Tasks,
		repos.Runs,
		WithEvents(eventStore),
		WithRunners(registry),
		WithCheckpoints(repos.Checkpoints),
		WithIdempotency(repos.Idempotency),
		WithOrchestrationSettings(settingsStore),
		WithRolePolicyState(state, localGoalResolver{primary: primaryModel}),
		WithRunStateRoot(filepath.Join(home, "state")),
		WithIdentitySecret([]byte("isolated-local-provider-fixture")),
	)

	if timer {
		review = newLocalReviewProbe(t, svc, filepath.Dir(charter))
		stop = "goal_blocked"
	}
	close(ready)
	data, err := os.ReadFile("../../../../research-desk/.vrooli/agent-manager/commission-manager-opencode.json")
	if err != nil {
		t.Fatal(err)
	}
	var declared struct{ RoleRef, ProfileKey string }
	if err := json.Unmarshal(data, &declared); err != nil {
		t.Fatal(err)
	}
	profile := &domain.AgentProfile{ID: uuid.New(), ProfileKey: declared.ProfileKey, Name: "fixture", RoleRef: declared.RoleRef, OwnerScenario: "research-desk", DeclaredScopes: []string{researchDispatchScope}, NetworkAccess: domain.NetworkAccessNone, SandboxConfig: &domain.SandboxConfig{Mode: domain.SandboxModeOff}}
	if err := repos.Profiles.Create(ctx, profile); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DispatchResearchCommission(ctx, dispatch, request, approve); err == nil || !strings.Contains(err.Error(), "handoff verifier") {
		t.Fatalf("dispatch without verifier: %v", err)
	}
	svc.SetResearchHandoffVerifier(func(context.Context, string, string, string) error {
		return fmt.Errorf("fixture consumers remain held")
	})
	receipt, err := svc.DispatchResearchCommission(ctx, dispatch, request, approve)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.GoalDelivery != "prompt_carried" || receipt.Runner != "opencode" || receipt.ThreadID != "" || receipt.SessionID == "" {
		t.Fatalf("invalid managed receipt %+v", receipt)
	}
	if review != nil {
		review.session <- receipt.SessionID
	}
	retry, err := svc.DispatchResearchCommission(ctx, dispatch, request, approve)
	if err != nil || retry != receipt {
		t.Fatalf("lost exact receipt on retry: %v", err)
	}
	if single {
		settled, err := svc.WaitRun(ctx, receipt.RunID, 15*time.Second)
		if err != nil || settled == nil || settled.Run == nil || settled.Run.Status != domain.RunStatusComplete || settled.Run.EngineGoalLifecycle != nil {
			t.Fatalf("single-turn process did not settle independently: %v %+v", err, settled)
		}
		deadline := time.Now().Add(3 * time.Second)
		for {
			changes, err := svc.GetRunEvents(ctx, receipt.RunID, event.GetOptions{EventTypes: []domain.RunEventType{domain.EventTypeGoalStatusChanged}, Limit: 100})
			if err != nil {
				t.Fatal(err)
			}
			if len(changes) == 2 {
				final, ok := changes[1].Data.(*domain.GoalStatusChangedEventData)
				if !ok || final.Status != "stopped" || final.LastReason != "goal_loop_disabled" || final.Objective != stub.response.Kernel || final.Iteration != 0 {
					t.Fatalf("unexpected single-turn stop: %+v", final)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("single-turn settlement left %d goal events, expected activation and stop", len(changes))
			}
			time.Sleep(25 * time.Millisecond)
		}
		replayed, err := svc.DispatchResearchCommission(ctx, dispatch, request, approve)
		if err != nil || replayed != receipt {
			t.Fatalf("single-turn activation replay: %v", err)
		}
		return
	}
	t.Logf("verified managed dispatch run=%s session=%s", receipt.RunID, receipt.SessionID)
	for {
		events, err := svc.GetRunEvents(ctx, receipt.RunID, event.GetOptions{EventTypes: []domain.RunEventType{domain.EventTypeGoalLoopVerdict}, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			p, ok := e.Data.(*domain.TypedEventData)
			if !ok || !strings.Contains(string(p.Body), `"terminal":true`) {
				continue
			}
			statusEvents, err := svc.GetRunEvents(ctx, receipt.RunID, event.GetOptions{EventTypes: []domain.RunEventType{domain.EventTypeGoalStatusChanged}, Limit: 100})
			if err != nil {
				t.Fatal(err)
			}
			if len(statusEvents) < 2 {
				continue
			}
			latest, ok := statusEvents[len(statusEvents)-1].Data.(*domain.GoalStatusChangedEventData)
			if !ok || latest.Status != "stopped" || latest.LastReason != stop || latest.Objective != stub.response.Kernel {
				t.Fatalf("missing managed stop: %+v", latest)
			}
			if scenario == "compact failed" {
				mu.Lock()
				defer mu.Unlock()
				current, err := svc.GetRun(ctx, receipt.RunID)
				if err != nil || current.Status != domain.RunStatusFailed || !strings.Contains(current.ErrorMsg, "compaction: failed") || len(events) != 2 {
					t.Fatalf("failed compaction not held: %v %+v", err, current)
				}
				for _, body := range requests {
					if strings.Contains(body, "Treat the assistant handoff as unverified") {
						t.Fatal("sent followup despite failed compaction")
					}
				}
				t.Log("failure receipt blocked the follow-up")
				return
			}
			if review != nil {
				current, err := svc.GetRun(ctx, receipt.RunID)
				if err != nil || !review.woke.Load() || current.SessionID != receipt.SessionID || current.AwaitHandle != nil || len(events) != 1 {
					t.Fatalf("review did not resume the original session exactly once: %v", err)
				}
				rows, err := svc.GetRunEvents(ctx, receipt.RunID, event.GetOptions{EventTypes: []domain.RunEventType{domain.EventTypeToolResult}, Limit: 100})
				if err != nil {
					t.Fatal(err)
				}
				confirmations := 0
				for _, row := range rows {
					if result, ok := row.Data.(*domain.ToolResultEventData); ok && result.Success &&
						strings.Contains(result.Output, "park_confirmed") && strings.Contains(result.Output, review.key) {
						confirmations++
					}
				}
				if confirmations != 1 {
					t.Fatalf("found %d exact park receipts in %d tool results", confirmations, len(rows))
				}
				history, err := svc.GetRunEvents(ctx, receipt.RunID, event.GetOptions{AfterSequence: -1})
				if err != nil {
					t.Fatal(err)
				}
				var states []string
				wakes := 0
				for _, entry := range history {
					if domain.MessageSource(entry) == domain.MessageSourceWake {
						wakes++
					}
					if l, ok := entry.Data.(*domain.LogEventData); ok && strings.HasPrefix(l.Message, "goal-loop compact=") {
						states = append(states, strings.TrimPrefix(l.Message, "goal-loop compact="))
					}
				}
				want := ""
				if pressureWake {
					want = "queued completed"
				}
				if wakes != 1 {
					t.Fatalf("recorded %d automatic wakes", wakes)
				}
				if strings.Join(states, " ") != want {
					t.Fatalf("review wake compaction %v, expected %q", states, want)
				}
				t.Log("review timer resumed the original session and reached a verified stop")
				return
			}
			// The provider emits one read per working invocation, reusing the
			// same ID on resume. Each read must retain one call and one result.
			tools, err := svc.GetRunEvents(ctx, receipt.RunID, event.GetOptions{EventTypes: []domain.RunEventType{domain.EventTypeToolCall, domain.EventTypeToolResult}, Limit: 1000})
			if err != nil {
				t.Fatal(err)
			}
			wantCalls := turns + 1
			if claim || blocker {
				wantCalls = 0
			}
			if len(tools) != 2*wantCalls {
				t.Fatalf("got %d tool events for %d scripted reads", len(tools), wantCalls)
			}
			for i := 0; i < len(tools); i += 2 {
				call, okCall := tools[i].Data.(*domain.ToolCallEventData)
				result, okResult := tools[i+1].Data.(*domain.ToolResultEventData)
				if !okCall || !okResult || call.ToolCallID == "" || call.ToolCallID != result.ToolCallID || !result.Success {
					t.Fatalf("unpaired or unsuccessful read %d", i/2)
				}
			}
			metrics, err := svc.GetRunEvents(ctx, receipt.RunID, event.GetOptions{EventTypes: []domain.RunEventType{domain.EventTypeMetric}, Limit: 1000})
			if err != nil {
				t.Fatal(err)
			}
			finished, readErr := repos.Runs.Get(ctx, receipt.RunID)
			if readErr != nil || finished == nil || finished.EngineGoalLifecycle == nil ||
				*finished.EngineGoalLifecycle+1 != finished.LifecycleVersion {
				t.Fatalf("last engine invocation lacks generation evidence: %v", readErr)
			}
			var signals []float64
			for _, m := range metrics {
				if d, ok := m.Data.(*domain.MetricEventData); ok && d.Name == "goal.loop.repeated_step" {
					signals = append(signals, d.Value)
				}
			}
			if len(signals) != turns+1 || signals[0] != 0 || signals[turns] != 0 || (!claim && !blocker && turns > 0 && signals[1] != 1) {
				t.Fatalf("public repetition signals %v", signals)
			}
			if disable {
				if err := settingsStore.Update(settings); err != nil {
					t.Fatal(err)
				}
			}
			replayed, err := svc.DispatchResearchCommission(ctx, dispatch, request, approve)
			if err != nil || replayed != receipt {
				t.Fatalf("lost original activation after engine stop: %+v %v", replayed, err)
			}
			mu.Lock()
			defer mu.Unlock()
			t.Logf("verdicts=%d terminal=%s provider requests=%d", len(events), p.Body, len(requests))
			var decision eventlog.GoalLoopVerdictPayload
			if err := json.Unmarshal(p.Body, &decision); err != nil {
				t.Fatal(err)
			}
			if decision.StopReason != stop || decision.Turn != turns || decision.WindowTokens != 16000 || decision.OutputLimitTokens != 1024 || decision.Tokens == 0 || len(events) != turns+1 || len(requests) < turns+1 {
				t.Fatalf("unexpected decision %+v", decision)
			}
			if g := decision.Guidance; g == nil || g.LowUsagePercent != 20 || g.CompactPercent != wantCompactPercent || !g.LowUsage || g.ContextPressure != compact {
				t.Fatalf("unexpected stored thresholds or guidance %+v", g)
			}
			messages, err := svc.GetRunEvents(ctx, receipt.RunID, event.GetOptions{EventTypes: []domain.RunEventType{domain.EventTypeMessage}, Limit: 1000})
			automatic := 0
			for _, row := range messages {
				if domain.MessageSource(row) == domain.MessageSourceGoalContinuation {
					automatic++
				}
			}
			if err != nil || automatic != turns {
				t.Fatalf("recorded %d goal continuations for %d turns: %v", automatic, turns, err)
			}
			last := requests[len(requests)-1]
			if compact {
				logs, err := svc.GetRunEvents(ctx, receipt.RunID, event.GetOptions{EventTypes: []domain.RunEventType{domain.EventTypeLog}, Limit: 1000})
				var states []string
				for _, e := range logs {
					if l, ok := e.Data.(*domain.LogEventData); ok && strings.HasPrefix(l.Message, "goal-loop compact=") {
						states = append(states, strings.TrimPrefix(l.Message, "goal-loop compact="))
					}
				}
				if err != nil || strings.Join(states, " ") != "queued "+strings.TrimPrefix(scenario, "compact ") || !strings.Contains(last, "Treat the assistant handoff as unverified") || !strings.Contains(last, "GOAL-STATUS: achieved") {
					t.Fatalf("compaction states %v, err %v, requests %d, anchor %t", states, err, len(requests), strings.Contains(last, "Treat the assistant handoff as unverified"))
				}
			}
			if disable {
				if decision.Verdict != "continue" || strings.Contains(last, "largest real piece") {
					t.Fatal("expected only the initial invocation")
				}
			} else if blocker {
				if decision.Verdict != "blocked" || decision.Reason != "operator must approve publication" || !strings.Contains(last, "independent work") {
					t.Fatal("placeholder stopped the engine or the real decision was lost")
				}
			} else if claim {
				if decision.OutputTokens != 9 || decision.Tokens != 5009 || decision.ContextTokens != 5009 || decision.ToolSuccess || decision.Verdict != "pending_verification" || !strings.Contains(last, "Provide reproducible evidence") || strings.Contains(last, "make a real, verified change") {
					t.Fatal("unsupported claim needs verification without a conflicting directive to make changes")
				}
			} else if scenario == "unchanged read" {
				if !decision.ToolSuccess || !decision.RepeatedStep || !strings.Contains(last, "Compare the last two attempts") {
					t.Fatal("missing successful retry or change-of-approach instruction")
				}
			} else if !decision.ToolSuccess || decision.Verdict != "continue" || strings.Count(last, "outstanding probe") < 3 ||
				!strings.Contains(last, "Compare the last two attempts") || !strings.Contains(last, "largest real piece") {
				t.Fatal("lost prior turns, successful tool evidence or escalation")
			}
			return
		}
		current, err := svc.GetRun(ctx, receipt.RunID)
		if err != nil {
			t.Fatal(err)
		}
		if current.ErrorMsg != "" && scenario != "compact failed" || ctx.Err() != nil {
			t.Fatalf("status=%s error=%q verdicts=%d", current.Status, current.ErrorMsg, len(events))
		}
		time.Sleep(200 * time.Millisecond)
	}
}
