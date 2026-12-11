package orchestration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/testutil"

	"github.com/google/uuid"
)

func TestQueuedRecoveryDispatchesExactCheckpointAfterExclusion(t *testing.T) {
	ctx := t.Context()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	now := time.Now().UTC()
	task := &domain.Task{
		ID: uuid.New(), Title: "queued recovery", Description: "mutable task description",
		ProjectRoot: t.TempDir(), Status: domain.TaskStatusQueued, CreatedAt: now, UpdatedAt: now,
	}
	if err := repos.Tasks.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	run := &domain.Run{
		ID: uuid.New(), TaskID: task.ID, Status: domain.RunStatusPending, Phase: domain.RunPhaseQueued,
		RunMode: domain.RunModeInPlace, ApprovalState: domain.ApprovalStateNone,
		ResolvedConfig: &domain.RunConfig{
			RunnerType:       domain.RunnerTypeClaudeCode,
			WorkspaceBinding: &domain.RunWorkspaceBinding{ProjectRoot: task.ProjectRoot},
			QueuedLaunch:     &domain.QueuedRunLaunch{UserPrompt: "exact admitted message", SystemPrompt: "exact admitted instructions"},
		},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := repos.Runs.CreateTaskAttempt(ctx, task, task, run, nil); err != nil {
		t.Fatal(err)
	}
	calls := make(chan runner.ExecuteRequest, 2)
	mock := runner.NewMockRunner(domain.RunnerTypeClaudeCode)
	mock.ExecuteFunc = func(_ context.Context, req runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		calls <- req
		return &runner.ExecuteResult{Success: true, ExitCode: 0}, nil
	}
	registry := runner.NewRegistry()
	if err := registry.Register(mock); err != nil {
		t.Fatal(err)
	}
	service := New(repos.Profiles, repos.Tasks, repos.Runs,
		WithRunners(registry), WithEvents(events), WithCheckpoints(repos.Checkpoints),
		WithRunStateRoot(t.TempDir()), newCurrentModelPolicyFixtureOption(t))
	exclusionFailure := errors.New("executor ownership uncertain")
	if _, err := service.recoverQueuedRun(ctx, run.ID, func(context.Context, *domain.Run) error { return exclusionFailure }); !errors.Is(err, exclusionFailure) {
		t.Fatalf("unknown executor evidence was not propagated: %v", err)
	}
	if err := repos.Checkpoints.Save(ctx, domain.NewCheckpoint(run.ID, domain.RunPhaseExecuting)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.recoverQueuedRun(ctx, run.ID, func(context.Context, *domain.Run) error {
		t.Fatal("inconsistent phase evidence reached executor proof")
		return nil
	}); err == nil {
		t.Fatal("queued row was replayed despite a later phase checkpoint")
	}
	if err := repos.Checkpoints.Delete(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	check := func(_ context.Context, candidate *domain.Run) error {
		if candidate.ID != run.ID || candidate.Status != domain.RunStatusPending {
			t.Fatalf("probe received unexpected run: %+v", candidate)
		}
		return nil
	}
	if _, err := service.recoverQueuedRun(ctx, run.ID, check); err != nil {
		t.Fatal(err)
	}
	select {
	case req := <-calls:
		if req.RunID != run.ID || req.Prompt != "exact admitted message" || !strings.HasPrefix(req.SystemPrompt, "exact admitted instructions\n\n<working-directory>") {
			t.Fatalf("recovery changed admitted execution input: run=%s prompt=%q system=%q", req.RunID, req.Prompt, req.SystemPrompt)
		}
	case <-time.After(5 * time.Second):
		stored, _ := repos.Runs.Get(ctx, run.ID)
		t.Fatalf("admitted run did not dispatch: %+v", stored)
	}
	waitForRecoveryStatus(t, repos, run.ID, domain.RunStatusComplete)
	if _, err := service.recoverQueuedRun(ctx, run.ID, check); err == nil {
		t.Fatal("terminal run was eligible for automatic launch")
	}
	select {
	case <-calls:
		t.Fatal("run dispatched twice")
	default:
	}
}
