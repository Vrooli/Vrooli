package orchestration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/runner/codecs"
	"agent-manager/internal/adapters/runner/core"
	"agent-manager/internal/adapters/webconsole"
	agentconfig "agent-manager/internal/config"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/rolepolicy"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
)

type researchDispatchApproverFunc func(context.Context, ResearchDispatchRequest) (ResearchDispatchApproval, error)

func (f researchDispatchApproverFunc) CheckResearchDispatch(ctx context.Context, request ResearchDispatchRequest) (ResearchDispatchApproval, error) {
	return f(ctx, request)
}

type researchNativeReceiver struct {
	*recordingSessions
	installed  atomic.Bool
	goalEffect func(string) error
}

func (s *researchNativeReceiver) ObserveNativeAgent(ctx context.Context, session, thread string) (webconsole.NativeAgentObservation, error) {
	observation, err := s.recordingSessions.ObserveNativeAgent(ctx, session, thread)
	observation.GoalAvailable, observation.HasGoal = s.installed.Load(), s.installed.Load()
	if observation.HasGoal {
		observation.GoalStatus = "active"
	}
	return observation, err
}

func (s *researchNativeReceiver) SetNativeGoalForSession(_ context.Context, _, thread, owner, objective, status string, origin webconsole.NativeGoalOrigin, _ *int64) (string, error) {
	if thread != s.nativeThread || owner != s.nativeOwner || origin != webconsole.NativeGoalUserDirected || status != "active" {
		return "", errors.New("unexpected native goal admission")
	}
	if err := s.goalEffect(objective); err != nil {
		return "", err
	}
	s.installed.Store(true)
	return status, nil
}

func (s *researchNativeReceiver) SendPromptForNativeOwner(ctx context.Context, session, thread, owner, prompt, source string) (webconsole.PromptSubmission, error) {
	if owner == "" || owner != s.nativeOwner {
		return webconsole.PromptSubmission{}, errors.New("wrong native owner")
	}
	return s.SendPromptForNativeSession(ctx, session, thread, prompt, source)
}

func (s *researchNativeReceiver) SendPromptForNativeSession(ctx context.Context, session, thread, prompt, source string) (webconsole.PromptSubmission, error) {
	if thread != s.nativeThread {
		return webconsole.PromptSubmission{}, errors.New("wrong native thread")
	}
	return s.SendPrompt(ctx, session, prompt, source)
}

func (s *researchNativeReceiver) SendCommandForNativeSession(context.Context, string, string, string, string) (webconsole.PromptSubmission, error) {
	return webconsole.PromptSubmission{}, errors.New("native research dispatch should not send slash commands")
}

func TestManagedResearchDispatchNativeEffectAndExactRecovery(t *testing.T) {
	for _, tc := range []struct {
		name    string
		network domain.NetworkAccess
		revoke  bool
	}{
		{name: "retry_recovers_one_native_goal", network: domain.NetworkAccessNone},
		{name: "revoked_before_queued_start", network: domain.NetworkAccessNone, revoke: true},
		{name: "localhost_without_enforcement_is_refused", network: domain.NetworkAccessLocalhost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			repos, events, cleanup := testutil.SetupTestRepos(t)
			t.Cleanup(cleanup)
			cfg, request, principal, stub, _ := researchDispatchFixture(t)
			principal.ExpiresAt = time.Now().Add(time.Hour)
			ctx = identity.WithPrincipal(ctx, principal)
			profile := &domain.AgentProfile{ID: uuid.New(), ProfileKey: cfg.ProfileKey, Name: "bounded research manager", RoleRef: "code.default",
				OwnerScenario: "research-desk", DeclaredScopes: []string{researchDispatchScope},
				NetworkAccess: tc.network,
				SandboxConfig: &domain.SandboxConfig{Mode: domain.SandboxModeOff}}
			if err := repos.Profiles.Create(ctx, profile); err != nil {
				t.Fatal(err)
			}
			charter := filepath.Join(cfg.ResearchHome, "cohorts", request.CommissionID, "README.md")
			if err := os.MkdirAll(filepath.Dir(charter), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(charter, []byte("Bounded research dispatch canary."), 0o600); err != nil {
				t.Fatal(err)
			}
			var checks atomic.Int32
			approve := researchDispatchApproverFunc(func(_ context.Context, asked ResearchDispatchRequest) (ResearchDispatchApproval, error) {
				call := checks.Add(1)
				if asked != request || (tc.revoke && call > 2) {
					return ResearchDispatchApproval{}, errors.New("current Desk consent revoked")
				}
				approval := stub.response
				approval.CheckedAt = time.Now().UTC()
				approval.ExpiresAt = approval.CheckedAt.Add(time.Minute)
				return approval, nil
			})
			root := t.TempDir()
			sessions := newRecordingSessions()
			sessions.nativeOwner, sessions.nativeThread = "exact-owner", "exact-codex-thread"
			runtime := &researchNativeReceiver{recordingSessions: sessions, goalEffect: func(objective string) error {
				run, err := repos.Runs.GetByIdempotencyKey(ctx, "research-desk/commission/"+request.CommissionID)
				if err != nil || run == nil {
					return errors.New("research run missing before goal install")
				}
				directory := filepath.Join(root, run.ID.String(), "codex", "sessions", "2026", "12", "07")
				if err := os.MkdirAll(directory, 0o700); err != nil {
					return err
				}
				f, err := os.Create(filepath.Join(directory, "rollout-managed-research.jsonl"))
				if err != nil {
					return err
				}
				defer f.Close()
				lines := []map[string]any{
					{"type": "session_meta", "payload": map[string]any{"id": sessions.nativeThread, "cwd": cfg.ProjectRoot}},
					{"type": "event_msg", "payload": map[string]any{"type": "thread_goal_updated",
						"goal": map[string]string{"threadId": sessions.nativeThread, "objective": objective, "status": "active"}}},
				}
				for _, line := range lines {
					if err := json.NewEncoder(f).Encode(line); err != nil {
						return err
					}
				}
				return nil
			}}
			registry := runner.NewRegistry()
			if err := registry.Register(core.NewRunner(codecs.NewCodexForTestWithBinary("/bin/true"), nil, nil)); err != nil {
				t.Fatal(err)
			}
			svc := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithRunners(registry),
				WithInteractiveSessions(runtime), WithRunStateRoot(root), WithIdempotency(repos.Idempotency),
				WithIdentitySecret([]byte("isolated-research-runtime-fixture")), newCurrentModelPolicyFixtureOption(t))
			t.Cleanup(func() {
				run, _ := repos.Runs.GetByIdempotencyKey(context.Background(), "research-desk/commission/"+request.CommissionID)
				if run != nil {
					svc.interactiveDrivers.cancelAndWait(run.ID)
				}
			})
			receipt, err := svc.DispatchResearchCommission(ctx, cfg, request, approve)
			if tc.network == domain.NetworkAccessLocalhost {
				if err == nil || slices.Contains(sessions.callLog(), "create") || runtime.installed.Load() {
					t.Fatalf("localhost dispatch reached native effects: receipt=%+v calls=%v err=%v", receipt, sessions.callLog(), err)
				}
				return
			}
			if tc.revoke {
				if err == nil || checks.Load() != 3 || slices.Contains(sessions.callLog(), "create") || runtime.installed.Load() {
					t.Fatalf("revoked dispatch reached native effects: receipt=%+v checks=%d calls=%v err=%v", receipt, checks.Load(), sessions.callLog(), err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if receipt.ThreadID != sessions.nativeThread || receipt.SessionID == "" || receipt.GoalVerifiedAt.Before(receipt.AcceptedAt) {
				t.Fatalf("wrong native proof: %+v", receipt)
			}
			retry, err := svc.DispatchResearchCommission(ctx, cfg, request, approve)
			if err != nil || retry != receipt || checks.Load() != 4 {
				t.Fatalf("recover: first=%+v retry=%+v checks=%d err=%v", receipt, retry, checks.Load(), err)
			}
			if got := callsNamed(sessions.callLog(), "create"); got != 1 {
				t.Fatalf("lost response duplicated native launch: %v", sessions.callLog())
			}
		})
	}
}

func callsNamed(calls []string, name string) int {
	count := 0
	for _, call := range calls {
		if call == name {
			count++
		}
	}
	return count
}

func TestManagedResearchDispatchOpenCodeSession(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	cfg, request, principal, stub, _ := researchDispatchFixture(t)
	cfg.Runner = "opencode"
	request.Runner = cfg.Runner
	stub.response.ResearchDispatchRequest = request
	stub.response.AllowanceHours = 12
	principal.ExpiresAt = time.Now().Add(time.Hour)
	ctx = identity.WithPrincipal(ctx, principal)
	policy, err := rolepolicy.NewState("../../../config/role-policy-catalog.json", rolepolicy.Requirement{Required: true})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../../../research-desk/.vrooli/agent-manager/commission-manager-opencode.json")
	if err != nil {
		t.Fatal(err)
	}
	var declared struct{ RoleRef, ProfileKey string }
	if err := json.Unmarshal(data, &declared); err != nil {
		t.Fatal(err)
	}
	cfg.ProfileKey += "-opencode"
	profile := &domain.AgentProfile{ID: uuid.New(), ProfileKey: declared.ProfileKey, Name: "engine manager", RoleRef: declared.RoleRef, OwnerScenario: "research-desk", DeclaredScopes: []string{researchDispatchScope}, NetworkAccess: domain.NetworkAccessNone, SandboxConfig: &domain.SandboxConfig{Mode: domain.SandboxModeOff}}
	if err := repos.Profiles.Create(ctx, profile); err != nil {
		t.Fatal(err)
	}
	charter := filepath.Join(cfg.ResearchHome, "cohorts", request.CommissionID, "README.md")
	if err := os.MkdirAll(filepath.Dir(charter), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(charter, []byte("test charter"), 0600); err != nil {
		t.Fatal(err)
	}
	approve := researchDispatchApproverFunc(func(_ context.Context, asked ResearchDispatchRequest) (ResearchDispatchApproval, error) {
		approval := stub.response
		approval.CheckedAt = time.Now().UTC()
		approval.ExpiresAt = approval.CheckedAt.Add(time.Minute)
		return approval, nil
	})
	store, err := agentconfig.NewOrchestrationSettingsStore(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	registry := runner.NewRegistry()
	mock := runner.NewMockRunner(domain.RunnerTypeOpenCode)
	mock.SetAvailable(true, "test")
	release := make(chan struct{})
	var calls atomic.Int32
	mock.ExecuteFunc = func(ctx context.Context, req runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		calls.Add(1)
		if !strings.Contains(req.Prompt, stub.response.Kernel) || req.Transcript == nil || req.Transcript.OnSessionID == nil {
			t.Error("missing engine goal or transcript")
			return nil, errors.New("missing goal")
		}
		if err := req.Transcript.OnSessionID("ses_engine"); err != nil {
			t.Error(err)
			return nil, err
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return &runner.ExecuteResult{Success: true, SessionID: "ses_engine"}, nil
	}
	if err := registry.Register(mock); err != nil {
		t.Fatal(err)
	}
	svc := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithRunners(registry), WithRunStateRoot(t.TempDir()), WithIdempotency(repos.Idempotency), WithCheckpoints(repos.Checkpoints), WithOrchestrationSettings(store), WithIdentitySecret([]byte("isolated-engine-fixture")), WithRolePolicyState(policy, currentModelPolicyFixtureResolver{}))
	defer func() {
		close(release)
		if run, _ := repos.Runs.GetByIdempotencyKey(ctx, "research-desk/commission/"+request.CommissionID); run != nil {
			_, _ = svc.WaitRun(ctx, run.ID, 3*time.Second)
		}
	}()
	if err := svc.ResearchDispatchEffectReady(ctx, cfg); err == nil {
		t.Fatal("disabled loop admitted")
	}
	settings := store.Get()
	settings.GoalLoop.Enabled = true
	settings.GoalLoop.MaxTurns = 1
	if err := store.Update(settings); err != nil {
		t.Fatal(err)
	}
	receipt, err := svc.DispatchResearchCommission(ctx, cfg, request, approve)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.GoalDelivery != "prompt_carried" || receipt.ThreadID != "" || receipt.SessionID != "ses_engine" || receipt.Runner != "opencode" {
		t.Fatalf("unexpected receipt %+v", receipt)
	}
	run, err := repos.Runs.GetByIdempotencyKey(ctx, "research-desk/commission/"+request.CommissionID)
	if err != nil || researchDeadline(run) == nil || !researchDeadline(run).Equal(receipt.AcceptedAt.Add(12*time.Hour)) {
		t.Fatalf("original allowance not persisted: %v %v", researchDeadline(run), err)
	}
	retry, err := svc.DispatchResearchCommission(ctx, cfg, request, approve)
	if err != nil || retry != receipt || calls.Load() != 1 {
		t.Fatalf("retry %+v initial %+v calls %d err %v", retry, receipt, calls.Load(), err)
	}
	stub.response.AllowanceHours++
	if _, err := svc.DispatchResearchCommission(ctx, cfg, request, approve); err == nil || calls.Load() != 1 {
		t.Fatal("retry changed the reserved allowance")
	}

}
