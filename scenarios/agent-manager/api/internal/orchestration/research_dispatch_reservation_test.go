package orchestration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
)

type transientResearchReservationStore struct {
	repository.IdempotencyRepository
	delegate repository.ResearchDispatchReservationRepository
	failures int
	calls    int
	keys     []string
	taskIDs  []uuid.UUID
}

func (s *transientResearchReservationStore) ReserveResearchDispatch(ctx context.Context, key string, taskID uuid.UUID, binding []byte, acceptedAt time.Time) (*domain.IdempotencyRecord, bool, error) {
	s.calls++
	s.keys = append(s.keys, key)
	s.taskIDs = append(s.taskIDs, taskID)
	if s.calls <= s.failures {
		return nil, false, &domain.DatabaseError{Operation: "reserve_research_dispatch", IsTransient: true, Cause: errors.New("database is locked (5) (SQLITE_BUSY)")}
	}
	return s.delegate.ReserveResearchDispatch(ctx, key, taskID, binding, acceptedAt)
}

func (s *transientResearchReservationStore) GetResearchDispatchByCommission(ctx context.Context, commissionID string) (*domain.IdempotencyRecord, error) {
	return s.delegate.GetResearchDispatchByCommission(ctx, commissionID)
}

func (s *transientResearchReservationStore) GetResearchDispatchByTaskID(ctx context.Context, taskID uuid.UUID) (*domain.IdempotencyRecord, error) {
	return s.delegate.GetResearchDispatchByTaskID(ctx, taskID)
}

func TestResearchDispatchReservationSurvivesLostResponseAndExpiry(t *testing.T) {
	db, repos, _ := testutil.SetupTestDBWithRepos(t)
	cfg, request, principal, approver, now := researchDispatchFixture(t)
	approver.response.CheckedAt = approver.response.CheckedAt.Add(123456789 * time.Nanosecond)
	originalApproval := approver.response
	ctx := identity.WithPrincipal(t.Context(), principal)
	profile := &domain.AgentProfile{ID: uuid.New(), ProfileKey: cfg.ProfileKey, OwnerScenario: "research-desk", DeclaredScopes: []string{researchDispatchScope}, Name: "bounded research manager"}
	if err := repos.Profiles.Create(ctx, profile); err != nil {
		t.Fatal(err)
	}
	key := repository.ResearchDispatchReservationPrefix + request.CommissionID
	if _, err := repos.Idempotency.Reserve(ctx, key, time.Minute); err == nil {
		t.Fatal("ordinary caller preempted the commission reservation")
	}
	continuations := repos.Idempotency.(repository.ContinuationIdempotencyRepository)
	if _, _, err := continuations.ReserveContinuation(ctx, key, uuid.New(), []byte("foreign"), time.Minute); err == nil {
		t.Fatal("continuation caller preempted the commission reservation")
	}
	first := New(repos.Profiles, repos.Tasks, repos.Runs, WithIdempotency(repos.Idempotency), WithClock(now))
	admitted, err := first.ReserveResearchDispatch(ctx, cfg, request, approver)
	if err != nil || admitted.Task.ID == uuid.Nil || admitted.Run.TaskID != admitted.Task.ID {
		t.Fatalf("reserve: task=%s run task=%s err=%v", admitted.Task.ID, admitted.Run.TaskID, err)
	}

	if _, err := db.ExecContext(ctx, `UPDATE idempotency_records SET expires_at = '2000-01-01 00:00:00' WHERE key = ?`, key); err != nil {
		t.Fatal(err)
	}
	if _, err := repos.Idempotency.Check(ctx, key); err == nil {
		t.Fatal("ordinary lookup accessed the reserved commission namespace")
	}
	if _, err := repos.Idempotency.Reserve(ctx, key, time.Minute); err == nil {
		t.Fatal("ordinary reservation reclaimed the commission key")
	}
	if err := repos.Idempotency.Complete(ctx, key, uuid.New(), "Run", nil); err == nil {
		t.Fatal("ordinary completion overwrote the commission binding")
	}
	if err := repos.Idempotency.Fail(ctx, key); err != nil {
		t.Fatal(err)
	}
	if removed, err := repos.Idempotency.CleanupExpired(ctx); err != nil || removed != 0 {
		t.Fatalf("clean up: removed=%d err=%v", removed, err)
	}

	// Reconstruct the orchestration owner and recheck the now-renewed approval.
	// The abandoned caller's response is not needed to recover the task ID.
	clock := func() time.Time { return now().Add(time.Minute) }
	restarted := New(repos.Profiles, repos.Tasks, repos.Runs, WithIdempotency(repos.Idempotency), WithClock(clock))
	approver.response.CheckedAt = clock()
	approver.response.ExpiresAt = clock().Add(time.Minute)
	recovered, err := restarted.ReserveResearchDispatch(ctx, cfg, request, approver)
	if err != nil || recovered.Task.ID != admitted.Task.ID || recovered.Run.TaskID != admitted.Task.ID || approver.calls != 2 {
		t.Fatalf("recover: task=%s run task=%s callbacks=%d err=%v", recovered.Task.ID, recovered.Run.TaskID, approver.calls, err)
	}
	if !recovered.AcceptedAt.Equal(originalApproval.CheckedAt) || !recovered.Approval.CheckedAt.Equal(clock()) ||
		recovered.Approval.ActorID != originalApproval.ActorID {
		t.Fatalf("recovery conflated original admission with current check: accepted=%v current=%+v", recovered.AcceptedAt, recovered.Approval)
	}
	if tasks, err := repos.Tasks.List(ctx, repository.ListFilter{}); err != nil || len(tasks) != 0 {
		t.Fatalf("reservation unexpectedly created a task: %v %v", tasks, err)
	}
	if runs, err := repos.Runs.ListByTask(ctx, admitted.Task.ID, repository.ListFilter{}); err != nil || len(runs) != 0 {
		t.Fatalf("reservation unexpectedly created a run: %v %v", runs, err)
	}
}

func TestResearchDispatchReservationRefusesChangedConsentOrInputs(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	cfg, request, principal, approver, now := researchDispatchFixture(t)
	ctx := identity.WithPrincipal(t.Context(), principal)
	profile := &domain.AgentProfile{ID: uuid.New(), ProfileKey: cfg.ProfileKey, OwnerScenario: "research-desk", DeclaredScopes: []string{researchDispatchScope}, Name: "bounded research manager"}
	if err := repos.Profiles.Create(ctx, profile); err != nil {
		t.Fatal(err)
	}
	svc := New(repos.Profiles, repos.Tasks, repos.Runs, WithIdempotency(repos.Idempotency), WithClock(now))
	if _, err := svc.ReserveResearchDispatch(ctx, cfg, request, approver); err != nil {
		t.Fatal(err)
	}
	initial := approver.response
	for _, change := range []string{"revoked", "revision", "owner", "grant", "stance", "profile"} {
		t.Run(change, func(t *testing.T) {
			offered := request
			stub := &researchApproverStub{response: initial}
			switch change {
			case "revoked":
				stub.err = errors.New("research launch grant revoked")
			case "revision":
				offered.Revision = strings.Repeat("cd", 32)
				stub.response.Revision = offered.Revision
			case "owner":
				stub.response.OwnerSubject = "another-owner"
			case "grant":
				stub.response.GrantID = uuid.NewString()
			case "stance":
				stub.response.Stance += " Changed review inputs."
			case "profile":
				profile.Name = "different profile version"
				if err := repos.Profiles.Update(ctx, profile); err != nil {
					t.Fatal(err)
				}
			}
			plan, err := svc.ReserveResearchDispatch(ctx, cfg, offered, stub)
			if err == nil || plan.Task.ID != uuid.Nil || stub.calls != 1 {
				t.Fatalf("conflicting dispatch recovered or created an identity: task=%s callbacks=%d err=%v", plan.Task.ID, stub.calls, err)
			}
		})
	}
}

func TestConcurrentResearchDispatchReservationsShareOneIdentity(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	cfg, request, principal, approver, now := researchDispatchFixture(t)
	ctx := identity.WithPrincipal(t.Context(), principal)
	if err := repos.Profiles.Create(ctx, &domain.AgentProfile{ID: uuid.New(), ProfileKey: cfg.ProfileKey, OwnerScenario: "research-desk", DeclaredScopes: []string{researchDispatchScope}, Name: "bounded research manager"}); err != nil {
		t.Fatal(err)
	}
	svc := New(repos.Profiles, repos.Tasks, repos.Runs, WithIdempotency(repos.Idempotency), WithClock(now))
	type result struct {
		id  uuid.UUID
		err error
	}
	start := make(chan struct{})
	done := make(chan result, 2)
	for range 2 {
		approval := &researchApproverStub{response: approver.response}
		go func() {
			<-start
			plan, err := svc.ReserveResearchDispatch(ctx, cfg, request, approval)
			done <- result{id: plan.Task.ID, err: err}
		}()
	}
	close(start)
	left, right := <-done, <-done
	if left.err != nil || right.err != nil || left.id == uuid.Nil || left.id != right.id {
		t.Fatalf("concurrent reservations returned different task identities: left=%+v right=%+v", left, right)
	}
}

func TestResearchDispatchReservationRetriesTransientContention(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	cfg, request, principal, approver, now := researchDispatchFixture(t)
	ctx := identity.WithPrincipal(t.Context(), principal)
	if err := repos.Profiles.Create(ctx, &domain.AgentProfile{ID: uuid.New(), ProfileKey: cfg.ProfileKey, OwnerScenario: "research-desk", DeclaredScopes: []string{researchDispatchScope}, Name: "bounded research manager"}); err != nil {
		t.Fatal(err)
	}
	store := &transientResearchReservationStore{
		IdempotencyRepository: repos.Idempotency,
		delegate:              repos.Idempotency.(repository.ResearchDispatchReservationRepository),
		failures:              1,
	}
	svc := New(repos.Profiles, repos.Tasks, repos.Runs, WithIdempotency(store), WithClock(now))
	plan, err := svc.ReserveResearchDispatch(ctx, cfg, request, approver)
	if err != nil || plan.Task.ID == uuid.Nil || store.calls != researchDispatchReservationAttempts {
		t.Fatalf("reservation recovery: task=%s calls=%d err=%v", plan.Task.ID, store.calls, err)
	}
	for i := 1; i < store.calls; i++ {
		if store.keys[i] != store.keys[0] || store.taskIDs[i] != store.taskIDs[0] {
			t.Fatalf("retry changed reservation identity: first=%q/%s retry=%q/%s", store.keys[0], store.taskIDs[0], store.keys[i], store.taskIDs[i])
		}
	}
	if tasks, err := repos.Tasks.List(ctx, repository.ListFilter{}); err != nil || len(tasks) != 0 {
		t.Fatalf("reservation recovery created a task before dispatch: tasks=%d err=%v", len(tasks), err)
	}
	if runs, err := repos.Runs.ListByTask(ctx, plan.Task.ID, repository.ListFilter{}); err != nil || len(runs) != 0 {
		t.Fatalf("reservation recovery created a run before dispatch: runs=%d err=%v", len(runs), err)
	}
}

func TestResearchDispatchReservationBoundsPersistentContention(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	cfg, request, principal, approver, now := researchDispatchFixture(t)
	ctx := identity.WithPrincipal(t.Context(), principal)
	if err := repos.Profiles.Create(ctx, &domain.AgentProfile{ID: uuid.New(), ProfileKey: cfg.ProfileKey, OwnerScenario: "research-desk", DeclaredScopes: []string{researchDispatchScope}, Name: "bounded research manager"}); err != nil {
		t.Fatal(err)
	}
	store := &transientResearchReservationStore{IdempotencyRepository: repos.Idempotency, delegate: repos.Idempotency.(repository.ResearchDispatchReservationRepository), failures: researchDispatchReservationAttempts}
	svc := New(repos.Profiles, repos.Tasks, repos.Runs, WithIdempotency(store), WithClock(now))
	plan, err := svc.ReserveResearchDispatch(ctx, cfg, request, approver)
	var databaseErr *domain.DatabaseError
	if plan.Task.ID != uuid.Nil || store.calls != researchDispatchReservationAttempts || !errors.As(err, &databaseErr) || !databaseErr.IsTransient {
		t.Fatalf("persistent contention was not bounded and preserved: task=%s calls=%d err=%v", plan.Task.ID, store.calls, err)
	}
	if tasks, err := repos.Tasks.List(ctx, repository.ListFilter{}); err != nil || len(tasks) != 0 {
		t.Fatalf("persistent contention created a task: tasks=%d err=%v", len(tasks), err)
	}
	if runs, err := repos.Runs.ListByTask(ctx, uuid.New(), repository.ListFilter{}); err != nil || len(runs) != 0 {
		t.Fatalf("persistent contention created a run: runs=%d err=%v", len(runs), err)
	}
}
