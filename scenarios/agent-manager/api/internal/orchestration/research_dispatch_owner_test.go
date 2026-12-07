package orchestration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/adapters/database"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
)

func TestResearchReviewProfileRequiresExactPersistedDispatch(t *testing.T) {
	for _, scenario := range []string{"exact", "wrong profile", "wrong role", "wrong scope", "expired", "missing reservation", "open network"} {
		t.Run(scenario, func(t *testing.T) {
			repos, _, cleanup := testutil.SetupTestRepos(t)
			t.Cleanup(cleanup)
			ctx := t.Context()
			profile := &domain.AgentProfile{ID: uuid.New(), Name: "research manager", RoleRef: "code.default",
				OwnerScenario: "research-desk", DeclaredScopes: []string{researchDispatchScope}}
			if err := repos.Profiles.Create(ctx, profile); err != nil {
				t.Fatal(err)
			}
			run := managedResearchRun(uuid.New(), uuid.New(), "", "", domain.RunStatusRunning)
			run.AgentProfileID = &profile.ID
			run.ResolvedConfig.RunnerType = domain.RunnerTypeCodex
			run.ResolvedConfig.NetworkAccess = domain.NetworkAccessNone
			expiresAt := time.Now().Add(time.Hour)
			run.OwnerExpiresAt = &expiresAt
			reservedProfile := profile.ID
			switch scenario {
			case "wrong profile":
				reservedProfile = uuid.New()
			case "wrong role":
				run.ResolvedConfig.Admission.CreateCaller.Kind = "generic"
			case "wrong scope":
				run.OwnerScopes = []string{"agent-manager:write"}
			case "expired":
				expiresAt = time.Now().Add(-time.Hour)
			case "open network":
				run.ResolvedConfig.NetworkAccess = domain.NetworkAccessFull
			}
			if err := repos.Tasks.Create(ctx, &domain.Task{ID: run.TaskID, Title: "research", ScopePath: "."}); err != nil {
				t.Fatal(err)
			}
			if err := repos.Runs.Create(ctx, run); err != nil {
				t.Fatal(err)
			}
			if scenario != "missing reservation" {
				binding, err := json.Marshal(map[string]any{"commission_id": "commission", "packet_revision": strings.Repeat("a", 64),
					"Source": "agent-provenance", "ActorKind": "agent", "ActorID": uuid.NewString(), "OwnerSubject": run.OwnerSubject,
					"GrantID": uuid.NewString(), "ProfileID": reservedProfile, "InputDigest": strings.Repeat("b", 64)})
				if err != nil {
					t.Fatal(err)
				}
				reservations := repos.Idempotency.(repository.ResearchDispatchReservationRepository)
				if _, _, err := reservations.ReserveResearchDispatch(ctx, repository.ResearchDispatchReservationPrefix+"commission", run.TaskID, binding, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			owner := &Orchestrator{runs: repos.Runs, profiles: repos.Profiles, idempotency: repos.Idempotency}
			if got := owner.hasReservedResearchReviewProfile(ctx, run.ID); got != (scenario == "exact") {
				t.Fatalf("selected review tool profile = %t", got)
			}
		})
	}
}

func TestResolveManagedResearchRunByWebConsoleThreadExactOwner(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	owner := &Orchestrator{runs: repos.Runs, idempotency: repos.Idempotency}
	ctx := context.Background()
	managed := createManagedResearchOwnerFixture(t, ctx, repos, "desk-owned", "web-session-a", "thread-a", domain.RunStatusParked)
	live := createManagedResearchOwnerFixture(t, ctx, repos, "desk-live", "web-session-live", "thread-live", domain.RunStatusRunning)
	createManagedResearchOwnerFixture(t, ctx, repos, "wrong-thread", "web-session-a", "thread-b", domain.RunStatusRunning)
	createManagedResearchOwnerFixture(t, ctx, repos, "wrong-session", "web-session-b", "thread-a", domain.RunStatusRunning)

	got, err := owner.ResolveManagedResearchRunByWebConsoleThread(ctx, " web-session-a ", " thread-a ")
	if err != nil || got == nil || got.ID != managed.ID || got.TaskID != managed.TaskID {
		t.Fatalf("exact managed owner lookup = %#v, %v", got, err)
	}
	got, err = owner.ResolveManagedResearchRunByWebConsoleThread(ctx, "web-session-live", "thread-live")
	if err != nil || got == nil || got.ID != live.ID {
		t.Fatalf("exact live managed owner lookup = %#v, %v", got, err)
	}
}

func TestResolveManagedResearchRunRejectsNonManagedCandidates(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*domain.Run)
	}{
		{name: "missing dispatch reservation", mutate: func(*domain.Run) {}},
		{name: "wrong caller marker", mutate: func(run *domain.Run) { run.ResolvedConfig.Admission.CreateCaller.Kind = "human" }},
		{name: "missing dispatch scope", mutate: func(run *domain.Run) { run.OwnerScopes = []string{"agent-manager:write"} }},
		{name: "terminal run", mutate: func(run *domain.Run) { run.Status = domain.RunStatusComplete }},
		{name: "non Codex run", mutate: func(run *domain.Run) { run.HarnessKind = string(domain.RunnerTypeClaudeCode) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repos, _, cleanup := testutil.SetupTestRepos(t)
			t.Cleanup(cleanup)
			ctx := context.Background()
			run := managedResearchRun(uuid.New(), uuid.New(), "web-session", "thread", domain.RunStatusRunning)
			tc.mutate(run)
			if err := repos.Tasks.Create(ctx, &domain.Task{ID: run.TaskID, Title: "research", ScopePath: "."}); err != nil {
				t.Fatal(err)
			}
			if err := repos.Runs.Create(ctx, run); err != nil {
				t.Fatal(err)
			}
			if tc.name != "missing dispatch reservation" {
				reserveManagedResearchOwnerFixture(t, ctx, repos.Idempotency, "commission", run.TaskID)
			}
			owner := &Orchestrator{runs: repos.Runs, idempotency: repos.Idempotency}
			if got, err := owner.ResolveManagedResearchRunByWebConsoleThread(ctx, "web-session", "thread"); err == nil || got != nil {
				t.Fatalf("non-managed run was accepted: run=%#v err=%v", got, err)
			}
		})
	}
}

func TestResolveManagedResearchRunRejectsDuplicateReservationsAndRunCandidates(t *testing.T) {
	t.Run("duplicate task reservations", func(t *testing.T) {
		repos, _, cleanup := testutil.SetupTestRepos(t)
		t.Cleanup(cleanup)
		ctx := context.Background()
		run := createManagedResearchRun(t, ctx, repos, "web-session", "thread", domain.RunStatusRunning)
		reserveManagedResearchOwnerFixture(t, ctx, repos.Idempotency, "commission-one", run.TaskID)
		reserveManagedResearchOwnerFixture(t, ctx, repos.Idempotency, "commission-two", run.TaskID)
		owner := &Orchestrator{runs: repos.Runs, idempotency: repos.Idempotency}
		if got, err := owner.ResolveManagedResearchRunByWebConsoleThread(ctx, "web-session", "thread"); err == nil || got != nil {
			t.Fatalf("ambiguous reservation was accepted: run=%#v err=%v", got, err)
		}
	})

	t.Run("duplicate exact session and thread candidates", func(t *testing.T) {
		repos, _, cleanup := testutil.SetupTestRepos(t)
		t.Cleanup(cleanup)
		ctx := context.Background()
		first := createManagedResearchOwnerFixture(t, ctx, repos, "commission-one", "web-session", "thread", domain.RunStatusRunning)
		second := createManagedResearchOwnerFixture(t, ctx, repos, "commission-two", "web-session", "thread", domain.RunStatusParked)
		if first.ID == second.ID {
			t.Fatal("fixtures unexpectedly share run ID")
		}
		owner := &Orchestrator{runs: repos.Runs, idempotency: repos.Idempotency}
		if got, err := owner.ResolveManagedResearchRunByWebConsoleThread(ctx, "web-session", "thread"); err == nil || got != nil {
			t.Fatalf("ambiguous run selector was accepted: run=%#v err=%v", got, err)
		}
	})
}

func TestResolveManagedResearchRunRequiresExactSelector(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	owner := &Orchestrator{runs: repos.Runs, idempotency: repos.Idempotency}
	for _, selector := range [][2]string{{"", "thread"}, {"session", ""}, {" ", "thread"}} {
		if got, err := owner.ResolveManagedResearchRunByWebConsoleThread(context.Background(), selector[0], selector[1]); err == nil || got != nil {
			t.Fatalf("empty selector %#v accepted: run=%#v err=%v", selector, got, err)
		}
	}
}

func TestRegisterManagedReviewTimerIntentStagesOnlyProvenance(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	run := createManagedResearchOwnerFixture(t, ctx, repos, "commission-intent", "web-session", "thread", domain.RunStatusParked)
	owner := &Orchestrator{runs: repos.Runs, idempotency: repos.Idempotency}
	intent, created, err := owner.RegisterManagedReviewTimerIntent(ctx, "web-session", "owner-generation-1", "thread", "turn-current", "call-1")
	if err != nil || !created || intent == nil || intent.RunID != run.ID || intent.TaskID != run.TaskID ||
		intent.CommissionID != "commission-intent" || intent.ThreadID != "thread" || intent.State != domain.ManagedReviewTimerIntentAwaitingSettlement {
		t.Fatalf("intent registration = %#v created=%v err=%v", intent, created, err)
	}
	duplicate, created, err := owner.RegisterManagedReviewTimerIntent(ctx, "web-session", "owner-generation-1", "thread", "turn-current", "call-1")
	if err != nil || created || duplicate == nil || duplicate.Key != intent.Key {
		t.Fatalf("exact callback retry = %#v created=%v err=%v", duplicate, created, err)
	}
	if _, _, err := owner.RegisterManagedReviewTimerIntent(ctx, "web-session", "owner-generation-1", "thread", " ", "call-2"); err == nil {
		t.Fatal("missing turn coordinate was accepted")
	}
	newGeneration, created, err := owner.RegisterManagedReviewTimerIntent(ctx, "web-session", "owner-generation-2", "thread", "turn-current", "call-1")
	if err != nil || !created || newGeneration == nil || newGeneration.Key == intent.Key {
		t.Fatalf("generation replacement did not get a distinct pending fence: intent=%#v created=%v err=%v", newGeneration, created, err)
	}
	storedRun, err := repos.Runs.Get(ctx, run.ID)
	if err != nil || storedRun == nil || storedRun.Status != domain.RunStatusParked {
		t.Fatalf("callback intent changed run lifecycle: run=%#v err=%v", storedRun, err)
	}
	pending, err := repos.Idempotency.(repository.ManagedReviewTimerIntentRepository).ListPendingManagedReviewTimerIntents(ctx, 10)
	if err != nil || len(pending) != 2 || !containsManagedReviewIntent(pending, intent.Key) || !containsManagedReviewIntent(pending, newGeneration.Key) {
		t.Fatalf("pending callback recovery read = %#v, %v", pending, err)
	}
}

func containsManagedReviewIntent(intents []*domain.ManagedReviewTimerIntent, key string) bool {
	for _, intent := range intents {
		if intent != nil && intent.Key == key {
			return true
		}
	}
	return false
}

func createManagedResearchOwnerFixture(t *testing.T, ctx context.Context, repos *database.Repositories, commission, webSession, thread string, status domain.RunStatus) *domain.Run {
	t.Helper()
	run := createManagedResearchRun(t, ctx, repos, webSession, thread, status)
	reserveManagedResearchOwnerFixture(t, ctx, repos.Idempotency, commission, run.TaskID)
	return run
}

func createManagedResearchRun(t *testing.T, ctx context.Context, repos *database.Repositories, webSession, thread string, status domain.RunStatus) *domain.Run {
	t.Helper()
	run := managedResearchRun(uuid.New(), uuid.New(), webSession, thread, status)
	if err := repos.Tasks.Create(ctx, &domain.Task{ID: run.TaskID, Title: "research", ScopePath: "."}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Runs.Create(ctx, run); err != nil {
		t.Fatal(err)
	}
	return run
}

func managedResearchRun(id, taskID uuid.UUID, webSession, thread string, status domain.RunStatus) *domain.Run {
	return &domain.Run{
		ID: id, TaskID: taskID, Status: status, Phase: domain.RunPhaseExecuting,
		RunMode: domain.RunModeInPlace, ExecutionMode: domain.ExecutionModeInteractive,
		HarnessKind: string(domain.RunnerTypeCodex), WebConsoleSessionID: webSession, SessionID: thread,
		OwnerSubject: "research-owner", OwnerScopes: []string{researchDispatchScope},
		ResolvedConfig: &domain.RunConfig{Admission: &domain.RunAdmission{CreateCaller: &domain.CreateRunCaller{Kind: researchDispatchCallerKind, Subject: "research-owner"}}},
	}
}

func reserveManagedResearchOwnerFixture(t *testing.T, ctx context.Context, store repository.IdempotencyRepository, commission string, taskID uuid.UUID) {
	t.Helper()
	reservations, ok := store.(repository.ResearchDispatchReservationRepository)
	if !ok {
		t.Fatal("test idempotency repository does not support Research dispatch reservations")
	}
	binding, err := json.Marshal(struct {
		CommissionID string `json:"commission_id"`
		Revision     string `json:"packet_revision"`
		Source       string
		ActorKind    string
		ActorID      string
		OwnerSubject string
		GrantID      string
		ProfileID    uuid.UUID
		InputDigest  string
	}{commission, strings.Repeat("a", 64), "agent-provenance", "agent", uuid.NewString(), "research-owner", uuid.NewString(), uuid.New(), strings.Repeat("b", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reservations.ReserveResearchDispatch(ctx, repository.ResearchDispatchReservationPrefix+commission, taskID, binding, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
}
