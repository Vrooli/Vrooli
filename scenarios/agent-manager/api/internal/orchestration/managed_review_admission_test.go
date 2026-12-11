package orchestration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
)

func TestManagedReviewAdmissionRequiresPersistedExactActiveDispatch(t *testing.T) {
	for _, scenario := range []string{"exact", "fingerprint mismatch", "inactive", "missing dispatch", "ordinary run", "ambiguous"} {
		t.Run(scenario, func(t *testing.T) {
			repos, _, cleanup := testutil.SetupTestRepos(t)
			t.Cleanup(cleanup)
			ctx := context.Background()
			sessionID, threadID := "web-session", "codex-thread"
			profile := &domain.AgentProfile{ID: uuid.New(), Name: "research manager", RoleRef: "code.default",
				OwnerScenario: "research-desk", DeclaredScopes: []string{researchDispatchScope}}
			if err := repos.Profiles.Create(ctx, profile); err != nil {
				t.Fatal(err)
			}
			create := func(id, commission string) *domain.Run {
				run := managedResearchRun(uuid.New(), uuid.New(), sessionID, threadID, domain.RunStatusRunning)
				run.AgentProfileID = &profile.ID
				run.ResolvedConfig.RunnerType = domain.RunnerTypeCodex
				run.ResolvedConfig.NetworkAccess = domain.NetworkAccessNone
				run.ResolvedConfig.Admission.ManagedReviewCreateFingerprint = strings.Repeat("a", 64)
				expiresAt := time.Now().Add(time.Hour)
				run.OwnerExpiresAt = &expiresAt
				if id == "inactive" {
					run.Status = domain.RunStatusComplete
				}
				if id == "ordinary" {
					run.ResolvedConfig.Admission.CreateCaller.Kind = "generic"
				}
				if err := repos.Tasks.Create(ctx, &domain.Task{ID: run.TaskID, Title: "research", ScopePath: "."}); err != nil {
					t.Fatal(err)
				}
				if err := repos.Runs.Create(ctx, run); err != nil {
					t.Fatal(err)
				}
				if commission != "" {
					reserveManagedReviewAdmissionFixture(t, ctx, repos.Idempotency, commission, run.TaskID, profile.ID)
				}
				return run
			}
			commission := "commission"
			if scenario == "missing dispatch" {
				commission = ""
			}
			fixtureKind := scenario
			if scenario == "ordinary run" {
				fixtureKind = "ordinary"
			}
			run := create(fixtureKind, commission)
			if scenario == "ambiguous" {
				other := *run
				other.ID, other.TaskID = uuid.New(), uuid.New()
				if err := repos.Tasks.Create(ctx, &domain.Task{ID: other.TaskID, Title: "duplicate", ScopePath: "."}); err != nil {
					t.Fatal(err)
				}
				if err := repos.Runs.Create(ctx, &other); err != nil {
					t.Fatal(err)
				}
				reserveManagedReviewAdmissionFixture(t, ctx, repos.Idempotency, "second-commission", other.TaskID, profile.ID)
			}
			owner := &Orchestrator{runs: repos.Runs, profiles: repos.Profiles, idempotency: repos.Idempotency}
			wantErr := scenario != "exact"
			fingerprint := strings.Repeat("a", 64)
			if scenario == "fingerprint mismatch" {
				fingerprint = strings.Repeat("b", 64)
			}
			err := owner.AdmitManagedReviewCreate(ctx, sessionID, fingerprint, "", "")
			if (err != nil) != wantErr {
				t.Fatalf("admission error = %v, wantErr=%t", err, wantErr)
			}
			if scenario == "exact" {
				if err := owner.AdmitManagedReviewCreate(ctx, sessionID, fingerprint, "owner-generation", threadID); err == nil {
					t.Fatal("recovery admission was accepted without the fresh child identity handoff")
				}
			}
		})
	}
}

func TestPersistManagedReviewCreateFingerprintIsImmutable(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	profile := &domain.AgentProfile{ID: uuid.New(), Name: "research manager", RoleRef: "code.default",
		OwnerScenario: "research-desk", DeclaredScopes: []string{researchDispatchScope}}
	if err := repos.Profiles.Create(ctx, profile); err != nil {
		t.Fatal(err)
	}
	run := managedResearchRun(uuid.New(), uuid.New(), "web-session", "", domain.RunStatusRunning)
	run.AgentProfileID = &profile.ID
	run.ResolvedConfig.RunnerType = domain.RunnerTypeCodex
	run.ResolvedConfig.NetworkAccess = domain.NetworkAccessNone
	expiresAt := time.Now().Add(time.Hour)
	run.OwnerExpiresAt = &expiresAt
	if err := repos.Tasks.Create(ctx, &domain.Task{ID: run.TaskID, Title: "research", ScopePath: "."}); err != nil {
		t.Fatal(err)
	}
	if err := repos.Runs.Create(ctx, run); err != nil {
		t.Fatal(err)
	}
	reserveManagedReviewAdmissionFixture(t, ctx, repos.Idempotency, "commission", run.TaskID, profile.ID)
	owner := New(repos.Profiles, repos.Tasks, repos.Runs, WithIdempotency(repos.Idempotency))
	fingerprint := strings.Repeat("c", 64)
	if err := owner.PersistManagedReviewCreateFingerprint(ctx, run.ID, "web-session", fingerprint); err != nil {
		t.Fatal(err)
	}
	if err := owner.PersistManagedReviewCreateFingerprint(ctx, run.ID, "web-session", fingerprint); err != nil {
		t.Fatalf("exact idempotent retry failed: %v", err)
	}
	if err := owner.PersistManagedReviewCreateFingerprint(ctx, run.ID, "web-session", strings.Repeat("d", 64)); err == nil {
		t.Fatal("changed Create fingerprint was accepted")
	}
	stored, err := repos.Runs.Get(ctx, run.ID)
	if err != nil || stored.ResolvedConfig.Admission.ManagedReviewCreateFingerprint != fingerprint {
		t.Fatalf("durable fingerprint = %q, err=%v", stored.ResolvedConfig.Admission.ManagedReviewCreateFingerprint, err)
	}
}

func reserveManagedReviewAdmissionFixture(t *testing.T, ctx context.Context, store repository.IdempotencyRepository, commission string, taskID, profileID uuid.UUID) {
	t.Helper()
	reservation := store.(repository.ResearchDispatchReservationRepository)
	binding, err := json.Marshal(map[string]any{"commission_id": commission, "packet_revision": strings.Repeat("a", 64),
		"Source": "agent-provenance", "ActorKind": "agent", "ActorID": uuid.NewString(), "OwnerSubject": "research-owner",
		"GrantID": uuid.NewString(), "ProfileID": profileID, "InputDigest": strings.Repeat("b", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reservation.ReserveResearchDispatch(ctx, repository.ResearchDispatchReservationPrefix+commission, taskID, binding, time.Now()); err != nil {
		t.Fatal(err)
	}
}
