package wiring

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agent-manager/internal/adapters/database"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/orchestration/testutil"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	requestidentity "github.com/vrooli/api-core/identity"
)

// ownerRun persists a non-terminal run for owner carrying an accumulated cost
// estimate, so the usage reader can attribute committed spend to that owner.
func ownerRun(t *testing.T, repos *testRepos, taskID uuid.UUID, owner string, costUSD float64) uuid.UUID {
	t.Helper()
	run := &domain.Run{
		ID:           uuid.New(),
		TaskID:       taskID,
		Status:       domain.RunStatusPending,
		Phase:        domain.RunPhaseQueued,
		OwnerSubject: owner,
		Summary:      &domain.RunSummary{CostEstimate: costUSD},
	}
	if err := repos.Runs.Create(context.Background(), run); err != nil {
		t.Fatalf("create owner run: %v", err)
	}
	return run.ID
}

type testRepos = database.Repositories

// G1: the usage reader populates CommittedBudgetUSD from the owner's live runs,
// so authn.AuthorizeStandingGrant actually enforces MaxRunBudgetUSD. This proves
// the previously-unconditional budget admission (the removed TODO) is closed:
//   - an over-budget owner is refused with ErrStandingGrantLimit (NEGATIVE path);
//   - an in-budget owner is admitted (POSITIVE path);
//   - concurrency enforcement still works unchanged.
func TestStandingGrantUsageEnforcesBudgetFromLiveRunSpend(t *testing.T) {
	ctx := context.Background()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)

	o := orchestration.New(nil, repos.Tasks, repos.Runs, orchestration.WithEvents(events))
	reader := standingGrantUsageReader{orch: o}

	task := &domain.Task{ID: uuid.New(), Title: "budget-harness", ScopePath: ".", Status: domain.TaskStatusQueued}
	if err := repos.Tasks.Create(ctx, task); err != nil {
		t.Fatalf("create task: %v", err)
	}

	const owner = "operator-owner"
	// Two live runs for this owner: committed spend $30 + $15 = $45.
	ownerRunIDs := map[string]struct{}{
		ownerRun(t, repos, task.ID, owner, 30).String(): {},
		ownerRun(t, repos, task.ID, owner, 15).String(): {},
	}
	// A run for a DIFFERENT owner must not be attributed here.
	foreignRunID := ownerRun(t, repos, task.ID, "someone-else", 1000).String()

	usage, countedRuns, err := reader.StandingGrantUsageWithRuns(ctx, owner, 1)
	if err != nil {
		t.Fatalf("usage read: %v", err)
	}
	if usage.ConcurrentRuns != 2 {
		t.Fatalf("concurrency should count only this owner's runs: got %d want 2", usage.ConcurrentRuns)
	}
	if len(countedRuns) != 1 {
		t.Fatalf("diagnostic should cap counted run identities at one: %+v", countedRuns)
	}
	if _, ok := ownerRunIDs[countedRuns[0].ID.String()]; !ok || countedRuns[0].ID.String() == foreignRunID || countedRuns[0].Status != domain.RunStatusPending {
		t.Fatalf("diagnostic included a foreign run or lost its status: %+v", countedRuns[0])
	}
	if usage.CommittedBudgetUSD != 45 {
		t.Fatalf("committed budget should sum this owner's live-run spend: got %v want 45", usage.CommittedBudgetUSD)
	}

	now := time.Now()
	grant := &requestidentity.OperationGrant{
		ID: "g", Approver: owner, Policy: "run-creation",
		Operations: []string{"run.create"}, Targets: []string{"agent-manager:*"},
		ExpiresAt: now.Add(time.Hour),
	}

	// NEGATIVE: committed $45 is over a $40 budget → refuse with the standing-grant
	// limit error (never an approval; approving cannot fix an exhausted bound).
	if err := authn.AuthorizeStandingGrant(grant, authn.StandingGrantLimits{MaxRunBudgetUSD: 40}, usage, "run.create", "agent-manager:*", now); err != authn.ErrStandingGrantLimit {
		t.Fatalf("over-budget request not refused with ErrStandingGrantLimit: %v", err)
	}

	// POSITIVE: committed $45 is under a $100 budget → admit.
	if err := authn.AuthorizeStandingGrant(grant, authn.StandingGrantLimits{MaxRunBudgetUSD: 100}, usage, "run.create", "agent-manager:*", now); err != nil {
		t.Fatalf("in-budget request refused: %v", err)
	}

	// Concurrency still binds independently: 2 concurrent at a cap of 2 → refuse.
	if err := authn.AuthorizeStandingGrant(grant, authn.StandingGrantLimits{MaxConcurrentRuns: 2}, usage, "run.create", "agent-manager:*", now); err != authn.ErrStandingGrantLimit {
		t.Fatalf("concurrency over-limit not refused: %v", err)
	}
	// Concurrency under its cap admits.
	if err := authn.AuthorizeStandingGrant(grant, authn.StandingGrantLimits{MaxConcurrentRuns: 5}, usage, "run.create", "agent-manager:*", now); err != nil {
		t.Fatalf("within concurrency limit refused: %v", err)
	}
}

// TestStandingGrantUsageExcludesAttachedAndImported proves the standing grant
// counts only runs admitted under the owner's own execution path. Attached and
// imported runs may be visible and non-terminal, but they are not grant usage.
func TestStandingGrantUsageExcludesAttachedAndImported(t *testing.T) {
	ctx := context.Background()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)

	o := orchestration.New(nil, repos.Tasks, repos.Runs, orchestration.WithEvents(events))
	reader := standingGrantUsageReader{orch: o}
	task := &domain.Task{ID: uuid.New(), Title: "grant-mode-harness", ScopePath: ".", Status: domain.TaskStatusQueued}
	if err := repos.Tasks.Create(ctx, task); err != nil {
		t.Fatalf("create task: %v", err)
	}

	const owner = "operator-owner"
	createModeRun := func(mode domain.ExecutionMode, cost float64) uuid.UUID {
		t.Helper()
		run := &domain.Run{
			ID: uuid.New(), TaskID: task.ID, Status: domain.RunStatusRunning,
			Phase: domain.RunPhaseExecuting, OwnerSubject: owner,
			ExecutionMode: mode, Summary: &domain.RunSummary{CostEstimate: cost},
		}
		if err := repos.Runs.Create(ctx, run); err != nil {
			t.Fatalf("create %s run: %v", mode, err)
		}
		return run.ID
	}

	attachedID := createModeRun(domain.ExecutionModeAttached, 70)
	importedID := createModeRun(domain.ExecutionModeImported, 80)
	codecPipeID := createModeRun(domain.ExecutionModeCodecPipe, 3)

	usage, countedRuns, err := reader.StandingGrantUsageWithRuns(ctx, owner, 10)
	if err != nil {
		t.Fatalf("usage read: %v", err)
	}
	if usage.ConcurrentRuns != 1 {
		t.Fatalf("concurrency should count only the eligible codec-pipe run: got %d want 1", usage.ConcurrentRuns)
	}
	if usage.CommittedBudgetUSD != 3 {
		t.Fatalf("committed budget should exclude attached and imported runs: got %v want 3", usage.CommittedBudgetUSD)
	}
	if len(countedRuns) != 1 || countedRuns[0].ID != codecPipeID || countedRuns[0].Status != domain.RunStatusRunning {
		t.Fatalf("diagnostic should list only the eligible codec-pipe run: %+v", countedRuns)
	}
	if countedRuns[0].ID == attachedID || countedRuns[0].ID == importedID {
		t.Fatalf("diagnostic included excluded execution mode: %+v", countedRuns[0])
	}
}

type standingGrantConcurrencyFixture struct {
	TargetOwner string `json:"target_owner"`
	OpenRuns    []struct {
		Owner string  `json:"owner"`
		Mode  string  `json:"mode"`
		Cost  float64 `json:"cost_usd"`
	} `json:"open_runs"`
}

// TestStandingGrantUsageWith20UnrelatedOpenSessions exercises the real
// orchestrator-backed usage reader with a seeded population. Twenty unrelated
// open sessions must not consume this grant owner's concurrency; only the
// owner's admitted runs count, while attached/imported sessions remain excluded.
func TestStandingGrantUsageWith20UnrelatedOpenSessions(t *testing.T) {
	ctx := context.Background()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)

	fixturePath := filepath.Join("testdata", "standing-grant-concurrency-20.json")
	fixtureBytes, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read seeded fixture %s: %v", fixturePath, err)
	}
	var fixture standingGrantConcurrencyFixture
	if err := json.Unmarshal(fixtureBytes, &fixture); err != nil {
		t.Fatalf("decode seeded fixture: %v", err)
	}
	if fixture.TargetOwner == "" || len(fixture.OpenRuns) != 24 {
		t.Fatalf("fixture must contain one target owner and 24 seeded rows (2 admitted + 20 unrelated + 2 excluded): owner=%q rows=%d", fixture.TargetOwner, len(fixture.OpenRuns))
	}

	task := &domain.Task{ID: uuid.New(), Title: "grant-concurrency-20-harness", ScopePath: ".", Status: domain.TaskStatusQueued}
	if err := repos.Tasks.Create(ctx, task); err != nil {
		t.Fatalf("create task: %v", err)
	}

	o := orchestration.New(nil, repos.Tasks, repos.Runs, orchestration.WithEvents(events))
	reader := standingGrantUsageReader{orch: o}
	wantIDs := make(map[uuid.UUID]struct{})
	for i, seeded := range fixture.OpenRuns {
		mode := domain.ExecutionMode(seeded.Mode)
		id := uuid.New()
		run := &domain.Run{
			ID: id, TaskID: task.ID, Status: domain.RunStatusRunning,
			Phase: domain.RunPhaseExecuting, OwnerSubject: seeded.Owner,
			ExecutionMode: mode, Summary: &domain.RunSummary{CostEstimate: seeded.Cost},
		}
		if err := repos.Runs.Create(ctx, run); err != nil {
			t.Fatalf("seed open run %d (%s): %v", i, seeded.Owner, err)
		}
		if seeded.Owner == fixture.TargetOwner && mode != domain.ExecutionModeAttached && mode != domain.ExecutionModeImported {
			wantIDs[id] = struct{}{}
		}
	}
	if len(wantIDs) != 2 {
		t.Fatalf("fixture must have exactly two eligible runs owned by grant subject, got %d", len(wantIDs))
	}

	usage, countedRuns, err := reader.StandingGrantUsageWithRuns(ctx, fixture.TargetOwner, 10)
	if err != nil {
		t.Fatalf("usage read: %v", err)
	}
	if usage.ConcurrentRuns != 2 {
		t.Fatalf("unrelated open sessions inflated grant-owned concurrency: got %d want 2 with 20 unrelated sessions", usage.ConcurrentRuns)
	}
	if usage.CommittedBudgetUSD != 5 {
		t.Fatalf("usage should sum only grant-owned admitted spend (excluding attached/imported): got %v want 5", usage.CommittedBudgetUSD)
	}
	if len(countedRuns) != len(wantIDs) {
		t.Fatalf("diagnostic returned %d counted rows, want %d: %+v", len(countedRuns), len(wantIDs), countedRuns)
	}
	for _, run := range countedRuns {
		if _, ok := wantIDs[run.ID]; !ok {
			t.Errorf("diagnostic included unrelated or externally-owned run %s", run.ID)
		}
	}

	grant := &requestidentity.OperationGrant{
		ID: "synthetic-fixture-grant", Approver: fixture.TargetOwner, Policy: "run-creation",
		Operations: []string{"run.create"}, Targets: []string{"agent-manager:*"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	now := time.Now()
	if err := authn.AuthorizeStandingGrant(grant, authn.StandingGrantLimits{MaxConcurrentRuns: 3}, usage, "run.create", "agent-manager:*", now); err != nil {
		t.Fatalf("declared cap 3 should admit at two grant-owned open runs despite 20 unrelated sessions: %v", err)
	}
	if err := authn.AuthorizeStandingGrant(grant, authn.StandingGrantLimits{MaxConcurrentRuns: 2}, usage, "run.create", "agent-manager:*", now); err != authn.ErrStandingGrantLimit {
		t.Fatalf("declared cap 2 should refuse at two grant-owned open runs, got %v", err)
	}
}
