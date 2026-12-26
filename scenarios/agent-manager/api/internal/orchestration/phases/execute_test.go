// Tests for ExecuteWithModelFallback — immutable persisted-candidate execution
// and advancement on model-unavailable errors.

package phases

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/config"
	"agent-manager/internal/domain"
	"agent-manager/internal/eventlog"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliutil"
)

type sessionPersistenceRuns struct {
	repository.RunRepository
	attempts  int
	persisted string
	reject    bool
}

func (*sessionPersistenceRuns) Update(context.Context, *domain.Run) error { return nil }
func (r *sessionPersistenceRuns) UpdateRunnerStreamState(_ context.Context, run *domain.Run) (bool, error) {
	r.attempts++
	if r.reject {
		return false, nil
	}
	if r.attempts == 1 {
		return false, &domain.DatabaseError{IsTransient: true, Cause: errors.New("busy")}
	}
	r.persisted = run.SessionID
	return true, nil
}

func TestTranscriptSessionPersistenceRetriesAfterMemoryAlreadyChanged(t *testing.T) {
	runs := &sessionPersistenceRuns{}
	run := &domain.Run{ID: uuid.New(), ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeCodex}}
	stream, state, err := PrepareTranscriptConfig(t.Context(), PrepareTranscriptInput{Deps: Deps{Runs: runs}, Run: run, RunStateRoot: t.TempDir(), WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	if err = stream.OnSessionID("native-session"); err == nil {
		t.Fatal("first persistence error was hidden")
	}
	if err = stream.OnSessionID("native-session"); err != nil {
		t.Fatal(err)
	}
	if runs.attempts != 2 || runs.persisted != "native-session" {
		t.Fatalf("retry skipped durable session: %+v", runs)
	}
	if err = stream.OnSessionID("native-session"); err != nil || runs.attempts != 2 {
		t.Fatalf("committed session unnecessarily repeated: attempts%d err%v", runs.attempts, err)
	}
}

func TestTranscriptCallbacksRespectOwnerFenceBeforeFileCheckpoint(t *testing.T) {
	runs := &sessionPersistenceRuns{reject: true}
	run := &domain.Run{ID: uuid.New(), ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeCodex}}
	stream, state, err := PrepareTranscriptConfig(t.Context(), PrepareTranscriptInput{Deps: Deps{Runs: runs}, Run: run, RunStateRoot: t.TempDir(), WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	if err = stream.OnAdvance(123, 7); err == nil {
		t.Fatal("fenced cursor accepted")
	}
	if err = stream.OnSessionID("foreign"); err == nil {
		t.Fatal("fenced session accepted")
	}
	if err = stream.OnProcessStart(123, 123); err == nil {
		t.Fatal("fenced process accepted")
	}
	snap := state.Snapshot()
	if snap.Cursor.TranscriptCursor != 0 || snap.Meta.SessionID != "" || snap.Meta.RunnerPID != 0 {
		t.Fatalf("fenced owner changed durable file checkpoint: %+v", snap)
	}
}

func successResult() *runner.ExecuteResult {
	return &runner.ExecuteResult{
		Success:  true,
		ExitCode: 0,
		Summary: &domain.RunSummary{
			Description: "ok",
		},
	}
}

func modelUnavailableResult(runnerType domain.RunnerType) *runner.ExecuteResult {
	msg := "error: unknown model 'does-not-exist'"
	if runnerType == domain.RunnerTypeCodex {
		msg = "error: model 'gpt-X-codex' is deprecated"
	}
	return &runner.ExecuteResult{
		Success:      false,
		ExitCode:     1,
		ErrorMessage: msg,
	}
}

func TestToolRestrictionCandidateReasonRejectsUnsupportedEnforcedFallback(t *testing.T) {
	cfg := &domain.RunConfig{
		AllowedTools:          []string{"read"},
		ToolRestrictionPolicy: domain.ToolRestrictionPolicyEnforced,
	}
	unsupported := runner.NewMockRunner(domain.RunnerTypeCodex)
	if got := toolRestrictionCandidateReason(cfg, unsupported); !strings.Contains(got, "cannot enforce allowedTools") {
		t.Fatalf("unsupported enforced fallback reason = %q", got)
	}
	cfg.ToolRestrictionPolicy = domain.ToolRestrictionPolicyAdvisory
	if got := toolRestrictionCandidateReason(cfg, unsupported); got != "" {
		t.Fatalf("advisory fallback must proceed, got %q", got)
	}
	cfg.ToolRestrictionPolicy = domain.ToolRestrictionPolicyEnforced
	cfg.AllowedTools = nil
	cfg.DeniedTools = []string{"shell"}
	if got := toolRestrictionCandidateReason(cfg, unsupported); !strings.Contains(got, "cannot enforce deniedTools") {
		t.Fatalf("unsupported deny-only fallback reason = %q", got)
	}
}

func TestPolicySnapshotExclusionSkipsBeforeRunnerEffectAndUsesAllowedFallback(t *testing.T) {
	run := &domain.Run{ID: uuid.New(), Status: domain.RunStatusPending, ResolvedConfig: &domain.RunConfig{
		RunnerType: domain.RunnerTypeCodex, Model: "blocked-model",
		PolicySnapshot: &domain.ExecutionPolicySnapshot{CatalogDigest: "sha256:policy", Candidates: []domain.ExecutionCandidate{{
			RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeModel,
			Model: "blocked-model", Fallbacks: []string{"allowed-model"}, ExcludedModels: []string{"blocked-model"},
		}}, SelectedIndex: 0, SelectedCandidate: domain.ExecutionCandidate{RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeModel, Model: "blocked-model", ExcludedModels: []string{"blocked-model"}}},
	}}
	mock := runner.NewMockRunner(domain.RunnerTypeCodex)
	var attempts int
	mock.ExecuteFunc = func(_ context.Context, req runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		attempts++
		if req.ResolvedConfig.Model != "allowed-model" {
			t.Fatalf("runner received excluded model %q", req.ResolvedConfig.Model)
		}
		return successResult(), nil
	}
	registry := runner.NewRegistry()
	if err := registry.Register(mock); err != nil {
		t.Fatal(err)
	}
	out := ExecuteWithModelFallback(context.Background(), ExecuteWithModelFallbackInput{ExecuteAgentInput: ExecuteAgentInput{Deps: Deps{Levers: config.DefaultLevers()}, Run: run, Runner: mock, Runners: registry, RunStateRoot: t.TempDir()}})
	if out.ExecErr != nil || out.Result == nil || !out.Result.Success || attempts != 1 {
		t.Fatalf("exclusion fallback result=%+v err=%v attempts=%d", out.Result, out.ExecErr, attempts)
	}
}

func TestPolicySnapshotExclusionRejectsAllModelsBeforeRunnerEffect(t *testing.T) {
	run := &domain.Run{ID: uuid.New(), Status: domain.RunStatusPending, ResolvedConfig: &domain.RunConfig{
		RunnerType: domain.RunnerTypeCodex, Model: "blocked-model",
		PolicySnapshot: &domain.ExecutionPolicySnapshot{CatalogDigest: "sha256:policy", Candidates: []domain.ExecutionCandidate{{
			RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeModel,
			Model: "blocked-model", Fallbacks: []string{"blocked-fallback"}, ExcludedModels: []string{"blocked-model", "blocked-fallback"},
		}}, SelectedIndex: 0, SelectedCandidate: domain.ExecutionCandidate{RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeModel, Model: "blocked-model", ExcludedModels: []string{"blocked-model", "blocked-fallback"}}},
	}}
	mock := runner.NewMockRunner(domain.RunnerTypeCodex)
	attempts := 0
	mock.ExecuteFunc = func(context.Context, runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		attempts++
		return successResult(), nil
	}
	registry := runner.NewRegistry()
	if err := registry.Register(mock); err != nil {
		t.Fatal(err)
	}
	out := ExecuteWithModelFallback(context.Background(), ExecuteWithModelFallbackInput{ExecuteAgentInput: ExecuteAgentInput{Deps: Deps{Levers: config.DefaultLevers()}, Run: run, Runner: mock, Runners: registry, RunStateRoot: t.TempDir()}})
	if out.ExecErr == nil || !strings.Contains(out.ExecErr.Error(), "excluded") || attempts != 0 {
		t.Fatalf("all-excluded admission result=%+v err=%v attempts=%d", out.Result, out.ExecErr, attempts)
	}
}

func TestPolicySnapshotCurrentExclusionRejectsHistoricalFallbackBeforeRunnerEffect(t *testing.T) {
	run := &domain.Run{ID: uuid.New(), Status: domain.RunStatusPending, ResolvedConfig: &domain.RunConfig{
		RunnerType: domain.RunnerTypeCodex, Model: "blocked-model",
		PolicySnapshot: &domain.ExecutionPolicySnapshot{Candidates: []domain.ExecutionCandidate{{
			RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeModel,
			Model: "blocked-model", Fallbacks: []string{"blocked-fallback"},
		}}, SelectedIndex: 0, SelectedCandidate: domain.ExecutionCandidate{
			RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeModel, Model: "blocked-model",
		}},
	}}
	mock := runner.NewMockRunner(domain.RunnerTypeCodex)
	attempts := 0
	mock.ExecuteFunc = func(context.Context, runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		attempts++
		return successResult(), nil
	}
	registry := runner.NewRegistry()
	if err := registry.Register(mock); err != nil {
		t.Fatal(err)
	}
	out := ExecuteWithModelFallback(context.Background(), ExecuteWithModelFallbackInput{
		ExecuteAgentInput:      ExecuteAgentInput{Deps: Deps{Levers: config.DefaultLevers()}, Run: run, Runner: mock, Runners: registry, RunStateRoot: t.TempDir()},
		CurrentModelExclusions: map[domain.RunnerType][]string{domain.RunnerTypeCodex: {"blocked-model", "blocked-fallback"}},
	})
	if out.ExecErr == nil || !strings.Contains(out.ExecErr.Error(), "excluded") || attempts != 0 {
		t.Fatalf("current exclusion fallback result=%+v err=%v attempts=%d", out.Result, out.ExecErr, attempts)
	}
}

func TestPolicySnapshotRefreshesCurrentExclusionBeforeEachFallbackLaunch(t *testing.T) {
	run := &domain.Run{ID: uuid.New(), Status: domain.RunStatusPending, ResolvedConfig: &domain.RunConfig{
		RunnerType: domain.RunnerTypeCodex, Model: "primary",
		PolicySnapshot: &domain.ExecutionPolicySnapshot{Candidates: []domain.ExecutionCandidate{{
			RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeModel,
			Model: "primary", Fallbacks: []string{"fallback"},
		}}, SelectedIndex: 0},
	}}
	mock := runner.NewMockRunner(domain.RunnerTypeCodex)
	attempts := 0
	mock.ExecuteFunc = func(context.Context, runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		attempts++
		return successResult(), nil
	}
	registry := runner.NewRegistry()
	if err := registry.Register(mock); err != nil {
		t.Fatal(err)
	}
	reads := 0
	out := ExecuteWithModelFallback(context.Background(), ExecuteWithModelFallbackInput{
		ExecuteAgentInput: ExecuteAgentInput{Deps: Deps{Levers: config.DefaultLevers()}, Run: run, Runner: mock, Runners: registry, RunStateRoot: t.TempDir()},
		CurrentModelAdmission: func(context.Context, domain.ExecutionCandidate, string) (bool, error) {
			reads++
			return false, nil
		},
	})
	if out.ExecErr == nil || !strings.Contains(out.ExecErr.Error(), "exhausted") || reads != 2 || attempts != 0 {
		t.Fatalf("refresh admission result=%+v err=%v reads=%d attempts=%d", out.Result, out.ExecErr, reads, attempts)
	}
}

// [REQ:REQ-P1-004] Runtime fallback follows the immutable persisted sequence,
// including explicit runner-default and cross-runner candidates.
func TestPolicySnapshotFallbackUsesPersistedCandidatesAcrossRunners(t *testing.T) {
	run := &domain.Run{
		ID:      uuid.New(),
		Status:  domain.RunStatusPending,
		Phase:   domain.RunPhaseQueued,
		RunMode: domain.RunModeInPlace,
		ResolvedConfig: &domain.RunConfig{
			RunnerType: domain.RunnerTypeCodex,
			Model:      "stale-codex-model",
			PolicySnapshot: &domain.ExecutionPolicySnapshot{
				CatalogDigest: "sha256:persisted",
				RoleRef:       "code.smart",
				Candidates: []domain.ExecutionCandidate{
					{RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeModel, Model: "stale-codex-model"},
					{RunnerType: domain.RunnerTypeClaudeCode, SelectionType: domain.ModelSelectionTypeRunnerDefault},
				},
				SelectedIndex: 0,
				SelectedCandidate: domain.ExecutionCandidate{
					RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeModel, Model: "stale-codex-model",
				},
			},
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	registry := runner.NewRegistry()
	codex := runner.NewMockRunner(domain.RunnerTypeCodex)
	claude := runner.NewMockRunner(domain.RunnerTypeClaudeCode)
	var attempts []string
	codex.ExecuteFunc = func(_ context.Context, req runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		attempts = append(attempts, string(codex.Type())+"/"+req.ResolvedConfig.Model)
		return modelUnavailableResult(domain.RunnerTypeCodex), nil
	}
	claude.ExecuteFunc = func(_ context.Context, req runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		attempts = append(attempts, string(claude.Type())+"/"+req.ResolvedConfig.Model)
		return successResult(), nil
	}
	if err := registry.Register(codex); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(claude); err != nil {
		t.Fatal(err)
	}

	events := &filterableEventStore{}
	out := ExecuteWithModelFallback(context.Background(), ExecuteWithModelFallbackInput{
		ExecuteAgentInput: ExecuteAgentInput{
			Deps:         Deps{Events: events, Levers: config.DefaultLevers()},
			Run:          run,
			RunStateRoot: t.TempDir(),
			Runner:       codex,
			Runners:      registry,
		},
	})

	if out.Result == nil || !out.Result.Success {
		t.Fatalf("snapshot fallback result = %+v, err = %v", out.Result, out.ExecErr)
	}
	if got, want := strings.Join(attempts, ","), "codex/stale-codex-model,claude-code/"; got != want {
		t.Fatalf("attempts = %q, want %q", got, want)
	}
	if run.ResolvedConfig.RunnerType != domain.RunnerTypeClaudeCode || run.ResolvedConfig.Model != "" {
		t.Fatalf("resolved candidate = %s/%q", run.ResolvedConfig.RunnerType, run.ResolvedConfig.Model)
	}
	if run.ResolvedConfig.PolicySnapshot.CatalogDigest != "sha256:persisted" ||
		run.ResolvedConfig.PolicySnapshot.SelectedIndex != 0 {
		t.Fatalf("immutable snapshot was mutated: %+v", run.ResolvedConfig.PolicySnapshot)
	}
	policyEvents, err := events.Get(context.Background(), run.ID, event.GetOptions{EventTypes: []domain.RunEventType{domain.EventTypePolicyCandidateAttempt}})
	if err != nil {
		t.Fatal(err)
	}
	if len(policyEvents) != 4 {
		t.Fatalf("policy candidate event count = %d, want 4 (attempt/fail + attempt/select)", len(policyEvents))
	}
}

func TestPolicySnapshotFallbackWalksResourceOwnedModelsBeforeChangingRunners(t *testing.T) {
	run := &domain.Run{
		ID: uuid.New(),
		ResolvedConfig: &domain.RunConfig{
			RunnerType: domain.RunnerTypeOpenCode,
			Model:      "openrouter/primary",
			PolicySnapshot: &domain.ExecutionPolicySnapshot{
				CatalogDigest: "sha256:persisted",
				Candidates: []domain.ExecutionCandidate{
					{
						RunnerType:    domain.RunnerTypeOpenCode,
						SelectionType: domain.ModelSelectionTypeModel,
						Model:         "openrouter/primary",
						Fallbacks:     []string{"openrouter/secondary", "ollama/gemma4:12b"},
					},
					{RunnerType: domain.RunnerTypeClaudeCode, SelectionType: domain.ModelSelectionTypeRunnerDefault},
				},
				SelectedIndex: 0,
			},
		},
	}
	registry := runner.NewRegistry()
	opencode := runner.NewMockRunner(domain.RunnerTypeOpenCode)
	claude := runner.NewMockRunner(domain.RunnerTypeClaudeCode)
	var attempts []string
	opencode.ExecuteFunc = func(_ context.Context, req runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		attempts = append(attempts, req.ResolvedConfig.Model)
		if req.ResolvedConfig.Model != "ollama/gemma4:12b" {
			return modelUnavailableResult(domain.RunnerTypeOpenCode), nil
		}
		return successResult(), nil
	}
	claude.ExecuteFunc = func(_ context.Context, _ runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		t.Fatal("cross-runner fallback should not be reached after local model succeeds")
		return nil, nil
	}
	if err := registry.Register(opencode); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(claude); err != nil {
		t.Fatal(err)
	}

	out := ExecuteWithModelFallback(context.Background(), ExecuteWithModelFallbackInput{
		ExecuteAgentInput: ExecuteAgentInput{
			Deps:         Deps{Events: &filterableEventStore{}, Levers: config.DefaultLevers()},
			Run:          run,
			RunStateRoot: t.TempDir(),
			Runner:       opencode,
			Runners:      registry,
		},
	})
	if out.Result == nil || !out.Result.Success {
		t.Fatalf("local model fallback result = %+v, err = %v", out.Result, out.ExecErr)
	}
	if got, want := strings.Join(attempts, ","), "openrouter/primary,openrouter/secondary,ollama/gemma4:12b"; got != want {
		t.Fatalf("attempts = %q, want %q", got, want)
	}
	if run.ActualModel != "ollama/gemma4:12b" || run.ResolvedConfig.Model != "ollama/gemma4:12b" {
		t.Fatalf("successful local model was not recorded: actual=%q resolved=%q", run.ActualModel, run.ResolvedConfig.Model)
	}
}

func TestPolicySnapshotFallbackSkipsUnavailablePersistedCandidate(t *testing.T) {
	run := &domain.Run{
		ID:      uuid.New(),
		Status:  domain.RunStatusPending,
		Phase:   domain.RunPhaseQueued,
		RunMode: domain.RunModeInPlace,
		ResolvedConfig: &domain.RunConfig{
			RunnerType: domain.RunnerTypeCodex,
			PolicySnapshot: &domain.ExecutionPolicySnapshot{
				CatalogDigest: "sha256:persisted",
				Candidates: []domain.ExecutionCandidate{
					{RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeRunnerDefault},
					{RunnerType: domain.RunnerTypeClaudeCode, SelectionType: domain.ModelSelectionTypeModel, Model: "claude-current"},
				},
				SelectedIndex: 0,
			},
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	registry := runner.NewRegistry()
	codex := runner.NewMockRunner(domain.RunnerTypeCodex)
	codex.SetAvailable(false, "codex binary unavailable")
	claude := runner.NewMockRunner(domain.RunnerTypeClaudeCode)
	var attempts int
	claude.ExecuteFunc = func(_ context.Context, _ runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		attempts++
		return successResult(), nil
	}
	if err := registry.Register(codex); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(claude); err != nil {
		t.Fatal(err)
	}

	out := ExecuteWithModelFallback(context.Background(), ExecuteWithModelFallbackInput{
		ExecuteAgentInput: ExecuteAgentInput{
			Deps:         Deps{Events: &filterableEventStore{}, Levers: config.DefaultLevers()},
			Run:          run,
			RunStateRoot: t.TempDir(),
			Runner:       codex,
			Runners:      registry,
		},
	})
	if out.Result == nil || !out.Result.Success || attempts != 1 {
		t.Fatalf("result = %+v, err = %v, attempts = %d", out.Result, out.ExecErr, attempts)
	}
	if run.ActualModel != "claude-current" {
		t.Fatalf("actual model = %q", run.ActualModel)
	}
}

// [REQ:REQ-P1-004] Exhausting the immutable sequence is a typed terminal
// failure with an explicit digest/index-qualified exhaustion event.
func TestPolicySnapshotFallbackExhaustionIsTerminalAndObservable(t *testing.T) {
	run := &domain.Run{
		ID:      uuid.New(),
		Status:  domain.RunStatusPending,
		Phase:   domain.RunPhaseQueued,
		RunMode: domain.RunModeInPlace,
		ResolvedConfig: &domain.RunConfig{
			RunnerType: domain.RunnerTypeCodex,
			PolicySnapshot: &domain.ExecutionPolicySnapshot{
				CatalogDigest: "sha256:exhaustion",
				Candidates: []domain.ExecutionCandidate{
					{RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeRunnerDefault},
					{RunnerType: domain.RunnerTypeClaudeCode, SelectionType: domain.ModelSelectionTypeModel, Model: "retired-claude-model"},
				},
				SelectedIndex: 0,
			},
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	registry := runner.NewRegistry()
	codex := runner.NewMockRunner(domain.RunnerTypeCodex)
	codex.SetAvailable(false, "codex binary unavailable")
	claude := runner.NewMockRunner(domain.RunnerTypeClaudeCode)
	claude.ExecuteFunc = func(context.Context, runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		return modelUnavailableResult(domain.RunnerTypeClaudeCode), nil
	}
	if err := registry.Register(codex); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(claude); err != nil {
		t.Fatal(err)
	}

	events := &filterableEventStore{}
	out := ExecuteWithModelFallback(context.Background(), ExecuteWithModelFallbackInput{
		ExecuteAgentInput: ExecuteAgentInput{
			Deps:         Deps{Events: events, Levers: config.DefaultLevers()},
			Run:          run,
			RunStateRoot: t.TempDir(),
			Runner:       codex,
			Runners:      registry,
		},
	})

	var runnerErr *domain.RunnerError
	if !errors.As(out.ExecErr, &runnerErr) || runnerErr.Code() != domain.ErrCodeRunnerUnavailable {
		t.Fatalf("terminal error = %T %v, want RUNNER_UNAVAILABLE", out.ExecErr, out.ExecErr)
	}
	policyEvents, err := events.Get(context.Background(), run.ID, event.GetOptions{EventTypes: []domain.RunEventType{domain.EventTypePolicyCandidateAttempt}})
	if err != nil {
		t.Fatal(err)
	}
	if len(policyEvents) != 4 {
		t.Fatalf("policy candidate event count = %d, want skip + attempt/fail + exhaustion", len(policyEvents))
	}
	payload, ok := decodeTypedPayload(t, policyEvents[len(policyEvents)-1]).(*eventlog.PolicyCandidateAttemptPayload)
	if !ok {
		t.Fatalf("terminal payload = %T", decodeTypedPayload(t, policyEvents[len(policyEvents)-1]))
	}
	if payload.Outcome != eventlog.PolicyCandidateOutcomeExhausted ||
		payload.CatalogDigest != "sha256:exhaustion" || payload.SnapshotIndex != 1 ||
		payload.FailureClass != "snapshot_exhausted" {
		t.Fatalf("terminal exhaustion payload = %+v", payload)
	}
}

// [REQ:REQ-P1-004] Restart/resume retries the candidate persisted in the
// resolved config instead of replaying earlier snapshot entries.
func TestPolicySnapshotResumeStartsAtPersistedCandidate(t *testing.T) {
	first := domain.ExecutionCandidate{RunnerType: domain.RunnerTypeCodex, SelectionType: domain.ModelSelectionTypeModel, Model: "first-model"}
	resumed := domain.ExecutionCandidate{RunnerType: domain.RunnerTypeClaudeCode, SelectionType: domain.ModelSelectionTypeRunnerDefault}
	run := &domain.Run{
		ID:      uuid.New(),
		Status:  domain.RunStatusFailed,
		Phase:   domain.RunPhaseExecuting,
		RunMode: domain.RunModeInPlace,
		ResolvedConfig: &domain.RunConfig{
			RunnerType: domain.RunnerTypeClaudeCode,
			Model:      "",
			PolicySnapshot: &domain.ExecutionPolicySnapshot{
				CatalogDigest:     "sha256:before-restart",
				Candidates:        []domain.ExecutionCandidate{first, resumed},
				SelectedIndex:     0,
				SelectedCandidate: first,
			},
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	raw, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded domain.Run
	if err := json.Unmarshal(raw, &reloaded); err != nil {
		t.Fatal(err)
	}

	registry := runner.NewRegistry()
	codex := runner.NewMockRunner(domain.RunnerTypeCodex)
	codex.ExecuteFunc = func(context.Context, runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		t.Fatal("resume replayed a candidate that was already passed")
		return nil, nil
	}
	claude := runner.NewMockRunner(domain.RunnerTypeClaudeCode)
	var attempts int
	claude.ExecuteFunc = func(_ context.Context, req runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		attempts++
		if req.ResolvedConfig.Model != "" {
			t.Fatalf("runner_default resumed with model %q", req.ResolvedConfig.Model)
		}
		return successResult(), nil
	}
	if err := registry.Register(codex); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(claude); err != nil {
		t.Fatal(err)
	}

	out := ExecuteWithModelFallback(context.Background(), ExecuteWithModelFallbackInput{
		ExecuteAgentInput: ExecuteAgentInput{
			Deps:         Deps{Events: &filterableEventStore{}, Levers: config.DefaultLevers()},
			Run:          &reloaded,
			RunStateRoot: t.TempDir(),
			Runner:       codex,
			Runners:      registry,
		},
	})
	if out.Result == nil || !out.Result.Success || attempts != 1 {
		t.Fatalf("resume result = %+v, err = %v, attempts = %d", out.Result, out.ExecErr, attempts)
	}
	if reloaded.ResolvedConfig.PolicySnapshot.SelectedIndex != 0 {
		t.Fatalf("resume mutated immutable snapshot: %+v", reloaded.ResolvedConfig.PolicySnapshot)
	}
}

// Sanity: the classifier is the source of truth for model errors.
func TestModelFallback_UsesClassifier(t *testing.T) {
	mr := runner.NewMockRunner(domain.RunnerTypeCodex)
	got := mr.Classify("unknown model", 1)
	if got == nil || !got.IsModelUnavailable() {
		t.Fatalf("classifier drift: expected model-unavailable classification, got %+v", got)
	}
	var _ error = errors.New("classifier test placeholder")
}

// groundWorkingDir — strengthens cwd path grounding in the system prompt.

func TestGroundWorkingDir(t *testing.T) {
	const dir = "/tmp/work-abc"

	t.Run("empty dir leaves prompt untouched", func(t *testing.T) {
		if got := groundWorkingDir("sys", ""); got != "sys" {
			t.Fatalf("got %q, want unchanged %q", got, "sys")
		}
		if got := groundWorkingDir("sys", "   "); got != "sys" {
			t.Fatalf("whitespace dir should be treated as empty, got %q", got)
		}
	})

	t.Run("appends directive carrying the absolute dir", func(t *testing.T) {
		got := groundWorkingDir("existing system prompt", dir)
		if !strings.HasPrefix(got, "existing system prompt") {
			t.Fatalf("original system prompt must be preserved at the front: %q", got)
		}
		if !strings.Contains(got, dir) {
			t.Fatalf("directive must contain the absolute dir %q: %q", dir, got)
		}
		if !strings.Contains(got, "<working-directory>") || !strings.Contains(got, "</working-directory>") {
			t.Fatalf("directive must be wrapped in a working-directory block: %q", got)
		}
		if !strings.Contains(got, "Do not invent or target any other directory") {
			t.Fatalf("directive must instruct against other directories: %q", got)
		}
	})

	t.Run("empty system prompt yields just the directive", func(t *testing.T) {
		got := groundWorkingDir("", dir)
		if strings.HasPrefix(got, "\n") {
			t.Fatalf("must not lead with blank separator when system prompt empty: %q", got)
		}
		if !strings.Contains(got, dir) {
			t.Fatalf("directive must contain the dir: %q", got)
		}
	})
}

func TestOpenCodeExpiredKeyRespectsAdmittedProviders(t *testing.T) {
	for _, tc := range []struct {
		name      string
		tools     int
		fallbacks []string
		want      string
	}{
		{"alternate", 0, []string{"go/b", "router/a"}, "go/a,router/a,router/a"},
		{"subscription only", 0, nil, "go/a"},
		{"same provider", 0, []string{"go/b"}, "go/a"},
		{"already acted", 1, []string{"router/a"}, "go/a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := domain.ExecutionCandidate{RunnerType: domain.RunnerTypeOpenCode, SelectionType: domain.ModelSelectionTypeModel, Model: "go/a", Fallbacks: tc.fallbacks}
			run := &domain.Run{ID: uuid.New(), ResolvedConfig: &domain.RunConfig{RunnerType: c.RunnerType, Model: c.Model, PolicySnapshot: &domain.ExecutionPolicySnapshot{CatalogDigest: "fixture", Candidates: []domain.ExecutionCandidate{c}}}}
			mock := runner.NewMockRunner(c.RunnerType)
			var seen []string
			mock.ExecuteFunc = func(_ context.Context, r runner.ExecuteRequest) (*runner.ExecuteResult, error) {
				m := r.ResolvedConfig.Model
				seen = append(seen, m)
				if m == "router/a" {
					return successResult(), nil
				}
				result := &runner.ExecuteResult{ExitCode: 1, ErrorMessage: "AI.Error: This API key has expired. Create a new API key."}
				result.Metrics.ToolCallCount = tc.tools
				return result, nil
			}
			input := ExecuteWithModelFallbackInput{ExecuteAgentInput: ExecuteAgentInput{Deps: Deps{Events: &filterableEventStore{}, Levers: config.DefaultLevers()}, Run: run, RunStateRoot: t.TempDir(), Runner: mock}}
			out := ExecuteWithModelFallback(t.Context(), input)
			if out.Result != nil && out.Result.Success {
				ExecuteWithModelFallback(t.Context(), input)
			}
			if got := strings.Join(seen, ","); got != tc.want {
				t.Fatalf("attempts %s, want %s, error %v", got, tc.want, out.ExecErr)
			}
		})
	}
}

func TestOpenCodeContinuationProviderLimit(t *testing.T) {
	c := domain.ExecutionCandidate{RunnerType: domain.RunnerTypeOpenCode, SelectionType: domain.ModelSelectionTypeModel, Model: "go/a", Fallbacks: []string{"go/b", "router/a"}}
	run := &domain.Run{ID: uuid.New(), SessionID: "same", ResolvedConfig: &domain.RunConfig{RunnerType: c.RunnerType, Model: c.Model, PolicySnapshot: &domain.ExecutionPolicySnapshot{CatalogDigest: "fixture", Candidates: []domain.ExecutionCandidate{c}}}}
	mock := runner.NewMockRunner(c.RunnerType)
	var seen []string
	mock.ContinueFunc = func(_ context.Context, r runner.ContinueRequest) (*runner.ExecuteResult, error) {
		if r.SessionID != "same" {
			t.Fatal("changed session")
		}
		m := r.ResolvedConfig.Model
		seen = append(seen, m)
		if m == "router/a" {
			return successResult(), nil
		}
		return &runner.ExecuteResult{ExitCode: 1, CodingLimit: &cliutil.CodingLimit{Harness: "opencode", Kind: "provider_limit"}}, nil
	}
	input := ExecuteWithModelFallbackInput{ExecuteAgentInput: ExecuteAgentInput{Deps: Deps{Events: &filterableEventStore{}, Levers: config.DefaultLevers()}, Run: run, Runner: mock}}
	for i := 0; i < 2; i++ {
		result, err := ContinueWithModelFallback(t.Context(), input, runner.ContinueRequest{SessionID: run.SessionID, ResolvedConfig: run.ResolvedConfig})
		if err != nil || result == nil || !result.Success {
			t.Fatalf("result %+v error %v", result, err)
		}
	}
	if got := strings.Join(seen, ","); got != "go/a,router/a,router/a" {
		t.Fatal(got)
	}
}

func TestManagedMissingModelContinuesOnlyBeforeAction(t *testing.T) {
	for _, tools := range []int{0, 1} {
		c := domain.ExecutionCandidate{RunnerType: domain.RunnerTypeOpenCode, SelectionType: domain.ModelSelectionTypeModel, Model: "go/a", Fallbacks: []string{"go/b"}}
		cfg := &domain.RunConfig{RunnerType: c.RunnerType, Model: c.Model, Until: "verify the release",
			Admission:      &domain.RunAdmission{CreateCaller: &domain.CreateRunCaller{Kind: "research-desk-commission"}},
			PolicySnapshot: &domain.ExecutionPolicySnapshot{CatalogDigest: "fixture", Candidates: []domain.ExecutionCandidate{c}}}
		run := &domain.Run{ID: uuid.New(), SessionID: "original", ResolvedConfig: cfg}
		mock := runner.NewMockRunner(c.RunnerType)
		attempts := 0
		mock.ContinueFunc = func(_ context.Context, req runner.ContinueRequest) (*runner.ExecuteResult, error) {
			attempts++
			if req.SessionID != "original" {
				t.Fatal("lost receipt session")
			}
			if req.ResolvedConfig.Model == "go/b" {
				if tools != 0 {
					t.Fatal("replayed a turn that had acted")
				}
				return successResult(), nil
			}
			result := &runner.ExecuteResult{ExitCode: 1, ErrorMessage: "SessionRunnerModel.ModelUnavailableError: Model unavailable: go/a"}
			result.Metrics.ToolCallCount = tools
			return result, nil
		}
		input := ExecuteWithModelFallbackInput{ExecuteAgentInput: ExecuteAgentInput{Deps: Deps{Events: &filterableEventStore{}, Levers: config.DefaultLevers()}, Run: run, Runner: mock}}
		result, err := ContinueWithModelFallback(t.Context(), input, runner.ContinueRequest{SessionID: run.SessionID, ResolvedConfig: cfg})
		if attempts != 2-tools || result == nil || result.Success != (tools == 0) {
			t.Fatalf("tools=%d attempts=%d result=%+v err=%v", tools, attempts, result, err)
		}
	}
}
