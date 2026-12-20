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

type localGoalResolver struct{}

func (localGoalResolver) Resolve(_ context.Context, r domain.RunnerType, role string) (rolepolicy.ResolvedRole, error) {
	if r == domain.RunnerTypeOpenCode && role != "code.flatrate" {
		return rolepolicy.ResolvedRole{}, fmt.Errorf("unexpected metered route %s", role)
	}
	return rolepolicy.ResolvedRole{Runner: r, Role: role, Model: "fixture/loop"}, nil
}

// Exercise the installed CLI, session storage, codec, engine and event store.
// Dispatch authorization and model responses are local fixtures. No cloud account or active commission is used.
func TestOpenCodeGoalLocalProvider(t *testing.T) {
	t.Run("bounded continuation", func(t *testing.T) { runLocalGoalProbe(t, false) })
	t.Run("unsupported claim", func(t *testing.T) { runLocalGoalProbe(t, true) })
}

func runLocalGoalProbe(t *testing.T, claim bool) {
	stop, turns := "budget", 3
	if claim {
		stop, turns = "pending_verification", 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	dispatch, request, principal, stub, _ := researchDispatchFixture(t)
	dispatch.Runner = "opencode"
	dispatch.ProfileKey += "-opencode"
	request.Runner = dispatch.Runner
	stub.response.ResearchDispatchRequest = request
	stub.response.AllowanceHours = 12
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
	for _, key := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "XAI_API_KEY"} {
		t.Setenv(key, "")
	}
	repos, eventStore, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	ready := make(chan struct{})
	var svc *Orchestrator
	var qualification sync.Once
	var mu sync.Mutex
	var requests []string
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
				parent, err := repos.Runs.GetByIdempotencyKey(ctx, "research-desk/commission/"+request.CommissionID)
				if err != nil || parent == nil || parent.Status != domain.RunStatusRunning || researchDeadline(parent) == nil {
					t.Errorf("missing live research manager: %v", err)
					return
				}
				role := "code.research"
				<-ready
				flow := createRunFlow{o: svc, parent: parent, task: &domain.Task{ID: uuid.New()}, req: CreateRunRequest{ParentRunID: &parent.ID, RoleRef: &role}}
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
		if !claim && strings.Contains(string(body), "verify the release.") && strings.LastIndex(string(body), `"role":"user"`) > strings.LastIndex(string(body), `"role":"tool"`) {
			fmt.Fprint(w, `data: {"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_probe","type":"function","function":{"name":"read","arguments":"{\"path\":\"`+filepath.ToSlash(filepath.Join(home, "role.json"))+`\"}"}}]},"finish_reason":null}]}

data: {"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: [DONE]

`)
			return
		}
		reply := "GOAL-STATUS: continue - outstanding probe"
		if claim {
			reply = "GOAL-STATUS: achieved"
		}
		fmt.Fprint(w, `data: {"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{"role":"assistant","content":"`+reply+`"},"finish_reason":null}]}

data: {"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":9,"total_tokens":109}}

data: [DONE]

`)
	}))
	defer server.Close()
	dir := home
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`{"enabled_providers":["fixture"],"model":"fixture/loop","small_model":"fixture/loop","provider":{"fixture":{"npm":"@ai-sdk/openai-compatible","name":"fixture","options":{"baseURL":"%s/v1","apiKey":"fixture"},"models":{"loop":{"name":"loop","limit":{"context":16000,"output":1024}}}}}}`, server.URL)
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
	settingsPath := filepath.Join(t.TempDir(), "orchestration-settings.json")
	settingsStore, err := agentconfig.NewOrchestrationSettingsStore(settingsPath)
	if err != nil {
		t.Fatalf("settings store: %v", err)
	}
	settings := settingsStore.Get()
	settings.GoalLoop.Enabled = true
	settings.GoalLoop.MaxTurns = 3
	settings.GoalLoop.ModelWindows = map[string]int64{"fixture/loop": 16000}
	settings.GoalLoop.MaxConsecutiveUnknown = 2
	if err := settingsStore.Update(settings); err != nil {
		t.Fatalf("enable goal loop: %v", err)
	}
	if !settingsStore.Get().GoalLoop.Enabled {
		t.Fatalf("settings store did not retain goalLoop.enabled")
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
		WithRolePolicyState(state, localGoalResolver{}),
		WithRunStateRoot(filepath.Join(home, "state")),
		WithIdentitySecret([]byte("isolated-local-provider-fixture")),
	)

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
	receipt, err := svc.DispatchResearchCommission(ctx, dispatch, request, approve)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.GoalDelivery != "prompt_carried" || receipt.Runner != "opencode" || receipt.ThreadID != "" || receipt.SessionID == "" {
		t.Fatalf("invalid managed receipt %+v", receipt)
	}
	retry, err := svc.DispatchResearchCommission(ctx, dispatch, request, approve)
	if err != nil || retry != receipt {
		t.Fatalf("lost exact receipt on retry: %v", err)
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
			if decision.StopReason != stop || decision.Turn != turns || decision.WindowTokens != 16000 || decision.Tokens == 0 || len(events) != turns+1 || len(requests) < turns+1 {
				t.Fatalf("unexpected decision %+v", decision)
			}
			last := requests[len(requests)-1]
			if claim {
				if decision.ToolSuccess || decision.Verdict != "pending_verification" || !strings.Contains(last, "Provide reproducible evidence") || !strings.Contains(last, "largest real piece") {
					t.Fatal("unsubstantiated short claim did not trigger verification and escalation")
				}
			} else if !decision.ToolSuccess || decision.Verdict != "continue" || strings.Count(last, "outstanding probe") < 3 || !strings.Contains(last, "largest real piece") {
				t.Fatal("lost prior turns, successful tool evidence or escalation")
			}
			return
		}
		current, err := svc.GetRun(ctx, receipt.RunID)
		if err != nil {
			t.Fatal(err)
		}
		if current.ErrorMsg != "" || ctx.Err() != nil {
			t.Fatalf("status=%s error=%q verdicts=%d", current.Status, current.ErrorMsg, len(events))
		}
		time.Sleep(200 * time.Millisecond)
	}
}
