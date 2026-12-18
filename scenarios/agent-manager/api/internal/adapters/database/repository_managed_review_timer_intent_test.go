package database

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	_ "modernc.org/sqlite"
)

func TestManagedReviewTimerIntentRegistrationIsDurablePendingAndIdempotent(t *testing.T) {
	db := setupTestDB(t)
	repos := NewRepositories(db, logrus.New())
	ctx := context.Background()
	intent := managedReviewIntentFixture()
	first, created, err := repos.Idempotency.(repository.ManagedReviewTimerIntentRepository).RegisterManagedReviewTimerIntent(ctx, intent)
	if err != nil || !created || first == nil || first.State != domain.ManagedReviewTimerIntentAwaitingSettlement || first.Key == "" || first.RegisteredAt.IsZero() {
		t.Fatalf("first registration = %#v created=%v err=%v", first, created, err)
	}
	second, created, err := repos.Idempotency.(repository.ManagedReviewTimerIntentRepository).RegisterManagedReviewTimerIntent(ctx, intent)
	if err != nil || created || second == nil || second.Key != first.Key || !second.RegisteredAt.Equal(first.RegisteredAt) {
		t.Fatalf("duplicate registration = %#v created=%v err=%v", second, created, err)
	}

	// A fresh repository instance represents recovery after an owner restart.
	recovered, err := (&idempotencyRepository{db: db}).ListPendingManagedReviewTimerIntents(ctx, 10)
	if err != nil || len(recovered) != 1 || recovered[0].Key != first.Key || recovered[0].State != domain.ManagedReviewTimerIntentAwaitingSettlement {
		t.Fatalf("recovered pending intent = %#v, %v", recovered, err)
	}
	if _, err := repos.Idempotency.Check(ctx, first.Key); err == nil {
		t.Fatal("managed review namespace leaked through generic idempotency Check")
	}
	if _, err := repos.Idempotency.Reserve(ctx, first.Key, 0); err == nil {
		t.Fatal("managed review namespace was accepted by generic Reserve")
	}
	if err := repos.Idempotency.Complete(ctx, first.Key, first.RunID, "Run", nil); err == nil {
		t.Fatal("generic Complete advanced the pending intent")
	}
	_ = repos.Idempotency.Fail(ctx, first.Key)
	if _, err := repos.Idempotency.CleanupExpired(ctx); err != nil {
		t.Fatal(err)
	}
	afterGenericOperations, err := (&idempotencyRepository{db: db}).ListPendingManagedReviewTimerIntents(ctx, 10)
	if err != nil || len(afterGenericOperations) != 1 || afterGenericOperations[0].Key != first.Key {
		t.Fatalf("pending state changed without settlement proof: %#v, %v", afterGenericOperations, err)
	}
}

func TestManagedReviewTimerOutboxRetainsImmutableScheduleAndParkConfirmation(t *testing.T) {
	db := setupTestDB(t)
	repo := NewRepositories(db, logrus.New()).Idempotency.(repository.ManagedReviewTimerIntentRepository)
	ctx := context.Background()
	registered, _, err := repo.RegisterManagedReviewTimerIntent(ctx, managedReviewIntentFixture())
	if err != nil {
		t.Fatal(err)
	}
	settled, _, err := repo.ConsumeManagedReviewTimerIntent(ctx, registered.Key, managedReviewSettlementFixture())
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	schedule := domain.ManagedReviewSchedule{CommissionID: settled.CommissionID, Known: true, Deadline: deadline, Subjects: []string{"owner-a"}}
	parkDeadline := deadline.Add(30 * time.Minute)
	retained, changed, err := repo.RetainManagedReviewTimerSchedule(ctx, settled.Key, schedule, "ready", "", []string{"owner-a"}, deadline.Format(time.RFC3339Nano), &parkDeadline)
	if err != nil || !changed || retained.State != domain.ManagedReviewTimerIntentScheduleRetained {
		t.Fatalf("retain exact schedule = %#v changed=%v err=%v", retained, changed, err)
	}
	// This is the schedule-retained / ParkRun-not-yet-called crash boundary.
	restarted := NewRepositories(db, logrus.New()).Idempotency.(repository.ManagedReviewTimerIntentRepository)
	recoverable, err := restarted.ListRecoverableManagedReviewTimerIntents(ctx, 10)
	if err != nil || len(recoverable) != 1 || recoverable[0].ParkKey != deadline.Format(time.RFC3339Nano) || recoverable[0].ParkDeadline == nil || !recoverable[0].ParkDeadline.Equal(parkDeadline) {
		t.Fatalf("restart did not retain exact schedule descriptor: %#v err=%v", recoverable, err)
	}
	changedSchedule := schedule
	changedSchedule.Deadline = deadline.Add(time.Minute)
	if got, _, err := restarted.RetainManagedReviewTimerSchedule(ctx, settled.Key, changedSchedule, "ready", "", []string{"owner-a"}, changedSchedule.Deadline.Format(time.RFC3339Nano), &parkDeadline); err == nil || got != nil {
		t.Fatalf("changed source schedule replaced retained descriptor: %#v err=%v", got, err)
	}
	receipt := domain.ManagedReviewTimerParkReceipt{Producer: "review-timer", Key: retained.ParkKey, Deadline: parkDeadline, RegisteredAt: deadline.Add(-time.Second)}
	confirmed, changed, err := restarted.ConfirmManagedReviewTimerPark(ctx, settled.Key, receipt)
	if err != nil || !changed || confirmed.State != domain.ManagedReviewTimerIntentParkConfirmed || confirmed.ParkReceipt == nil || *confirmed.ParkReceipt != receipt {
		t.Fatalf("park confirmation = %#v changed=%v err=%v", confirmed, changed, err)
	}
	confirmed, changed, err = restarted.ConfirmManagedReviewTimerPark(ctx, settled.Key, receipt)
	if err != nil || changed || confirmed.State != domain.ManagedReviewTimerIntentParkConfirmed {
		t.Fatalf("exact confirmation replay = %#v changed=%v err=%v", confirmed, changed, err)
	}
	if pending, err := restarted.ListRecoverableManagedReviewTimerIntents(ctx, 10); err != nil || len(pending) != 0 {
		t.Fatalf("confirmed intent remained in outbox: %#v err=%v", pending, err)
	}
}

func TestManagedReviewTimerScheduleRetentionRaceConvergesOnOneDescriptor(t *testing.T) {
	db := setupTestDB(t)
	repo := NewRepositories(db, logrus.New()).Idempotency.(repository.ManagedReviewTimerIntentRepository)
	ctx := context.Background()
	registered, _, err := repo.RegisterManagedReviewTimerIntent(ctx, managedReviewIntentFixture())
	if err != nil {
		t.Fatal(err)
	}
	settled, _, err := repo.ConsumeManagedReviewTimerIntent(ctx, registered.Key, managedReviewSettlementFixture())
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	schedule := domain.ManagedReviewSchedule{CommissionID: settled.CommissionID, Known: true, Deadline: deadline, Subjects: []string{"owner-a"}}
	parkDeadline := deadline.Add(30 * time.Minute)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := repo.RetainManagedReviewTimerSchedule(ctx, settled.Key, schedule, "ready", "", []string{"owner-a"}, deadline.Format(time.RFC3339Nano), &parkDeadline)
			if err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("same-descriptor race failed: %v", err)
	}
	items, err := repo.ListRecoverableManagedReviewTimerIntents(ctx, 10)
	if err != nil || len(items) != 1 || items[0].State != domain.ManagedReviewTimerIntentScheduleRetained || items[0].ParkKey != deadline.Format(time.RFC3339Nano) {
		t.Fatalf("racing exact schedules did not converge: %#v err=%v (%s)", items, err, fmt.Sprint(errs))
	}
}

func TestManagedReviewTimerOutboxPreservesUnknownAndKnownEmptySchedule(t *testing.T) {
	for _, tc := range []struct {
		name     string
		schedule domain.ManagedReviewSchedule
		state    string
	}{
		{name: "unknown", schedule: domain.ManagedReviewSchedule{Known: false, Reason: "ledger unavailable"}, state: "unknown"},
		{name: "known empty", schedule: domain.ManagedReviewSchedule{Known: true}, state: "no_pending_review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupTestDB(t)
			repo := NewRepositories(db, logrus.New()).Idempotency.(repository.ManagedReviewTimerIntentRepository)
			ctx := context.Background()
			registered, _, err := repo.RegisterManagedReviewTimerIntent(ctx, managedReviewIntentFixture())
			if err != nil {
				t.Fatal(err)
			}
			settled, _, err := repo.ConsumeManagedReviewTimerIntent(ctx, registered.Key, managedReviewSettlementFixture())
			if err != nil {
				t.Fatal(err)
			}
			tc.schedule.CommissionID = settled.CommissionID
			stored, _, err := repo.RetainManagedReviewTimerSchedule(ctx, settled.Key, tc.schedule, tc.state, tc.schedule.Reason, nil, "", nil)
			if err != nil || stored.Schedule == nil || stored.Schedule.Known != tc.schedule.Known || stored.TimerState != tc.state || stored.ParkKey != "" {
				t.Fatalf("non-actionable schedule lost: %#v err=%v", stored, err)
			}
			recoverable, err := repo.ListRecoverableManagedReviewTimerIntents(ctx, 10)
			if tc.state == "unknown" {
				if err != nil || len(recoverable) != 1 || recoverable[0].TimerState != "unknown" {
					t.Fatalf("unknown schedule was not retained for source recheck: %#v err=%v", recoverable, err)
				}
				knownEmpty := domain.ManagedReviewSchedule{CommissionID: settled.CommissionID, Known: true}
				updated, changed, err := repo.RetainManagedReviewTimerSchedule(ctx, settled.Key, knownEmpty, "no_pending_review", "", nil, "", nil)
				if err != nil || !changed || updated.TimerState != "no_pending_review" || updated.Schedule == nil || !updated.Schedule.Known {
					t.Fatalf("source recovery did not replace unknown with exact known-empty read: %#v changed=%v err=%v", updated, changed, err)
				}
				recoverable, err = repo.ListRecoverableManagedReviewTimerIntents(ctx, 10)
			}
			if err != nil || len(recoverable) != 0 {
				t.Fatalf("terminal non-actionable schedule was retried: %#v err=%v", recoverable, err)
			}
		})
	}
}

func TestManagedReviewTimerRecoveryPagesVisitRecordsBeyondFirstBatch(t *testing.T) {
	db := setupTestDB(t)
	repo := NewRepositories(db, logrus.New()).Idempotency.(repository.ManagedReviewTimerIntentRepository)
	ctx := context.Background()
	const want = 105
	for i := 0; i < want; i++ {
		intent := managedReviewIntentFixture()
		intent.CallID = fmt.Sprintf("provider-call-%03d", i)
		registered, _, err := repo.RegisterManagedReviewTimerIntent(ctx, intent)
		if err != nil {
			t.Fatalf("register intent %d: %v", i, err)
		}
		if _, _, err := repo.ConsumeManagedReviewTimerIntent(ctx, registered.Key, managedReviewSettlementFixture()); err != nil {
			t.Fatalf("settle intent %d: %v", i, err)
		}
	}

	var cursor *repository.ManagedReviewTimerIntentCursor
	seen := make(map[string]struct{}, want)
	for {
		page, next, err := repo.ListRecoverableManagedReviewTimerIntentPage(ctx, cursor, 25)
		if err != nil {
			t.Fatal(err)
		}
		for _, intent := range page {
			if _, duplicate := seen[intent.Key]; duplicate {
				t.Fatalf("cursor returned duplicate intent %q", intent.Key)
			}
			seen[intent.Key] = struct{}{}
		}
		if len(page) == 0 {
			break
		}
		if next == nil {
			t.Fatal("non-empty recovery page did not return a continuation cursor")
		}
		cursor = next
	}
	if len(seen) != want {
		t.Fatalf("recovery cursor visited %d of %d intents", len(seen), want)
	}
}

func TestManagedReviewTimerIntentRejectsChangedIdentityAndMalformedCoordinates(t *testing.T) {
	db := setupTestDB(t)
	repo := NewRepositories(db, logrus.New()).Idempotency.(repository.ManagedReviewTimerIntentRepository)
	ctx := context.Background()
	intent := managedReviewIntentFixture()
	if _, _, err := repo.RegisterManagedReviewTimerIntent(ctx, intent); err != nil {
		t.Fatal(err)
	}
	changed := *intent
	changed.CommissionID = "different-commission"
	changed.ReservationKey = repository.ResearchDispatchReservationPrefix + changed.CommissionID
	if got, _, err := repo.RegisterManagedReviewTimerIntent(ctx, &changed); err == nil || got != nil {
		t.Fatalf("same callback coordinates with changed commission were trusted: %#v, %v", got, err)
	}
	bad := *intent
	bad.TurnID = " "
	if got, _, err := repo.RegisterManagedReviewTimerIntent(ctx, &bad); err == nil || got != nil {
		t.Fatalf("blank turn coordinate was trusted: %#v, %v", got, err)
	}
	if got, err := repo.ListPendingManagedReviewTimerIntents(ctx, 501); err == nil || got != nil {
		t.Fatalf("unbounded recovery page was accepted: %#v, %v", got, err)
	}
}

func TestManagedReviewTimerIntentIsConsumedOnlyByExactNativeSettlement(t *testing.T) {
	db := setupTestDB(t)
	repo := NewRepositories(db, logrus.New()).Idempotency.(repository.ManagedReviewTimerIntentRepository)
	ctx := context.Background()
	intent := managedReviewIntentFixture()
	registered, _, err := repo.RegisterManagedReviewTimerIntent(ctx, intent)
	if err != nil {
		t.Fatal(err)
	}
	settlement := managedReviewSettlementFixture()
	wrong := settlement
	wrong.TurnID = "other-turn"
	if consumed, changed, err := repo.ConsumeManagedReviewTimerIntent(ctx, registered.Key, wrong); err == nil || changed || consumed != nil {
		t.Fatalf("foreign turn consumed intent: intent=%#v changed=%v err=%v", consumed, changed, err)
	}
	incomplete := settlement
	incomplete.ThreadStatus = "running"
	if consumed, changed, err := repo.ConsumeManagedReviewTimerIntent(ctx, registered.Key, incomplete); err == nil || changed || consumed != nil {
		t.Fatalf("unsettled provider state consumed intent: intent=%#v changed=%v err=%v", consumed, changed, err)
	}
	pending, err := repo.ListPendingManagedReviewTimerIntents(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].Key != registered.Key {
		t.Fatalf("failed consumes changed pending intent: %#v err=%v", pending, err)
	}
	settled, changed, err := repo.ConsumeManagedReviewTimerIntent(ctx, registered.Key, settlement)
	if err != nil || !changed || settled == nil || settled.State != domain.ManagedReviewTimerIntentSettled || settled.Settlement == nil || *settled.Settlement != settlement {
		t.Fatalf("exact settlement consume = %#v changed=%v err=%v", settled, changed, err)
	}
	pending, err = (&idempotencyRepository{db: db}).ListPendingManagedReviewTimerIntents(ctx, 10)
	if err != nil || len(pending) != 0 {
		t.Fatalf("settled intent remained pending after recovery: %#v err=%v", pending, err)
	}
	replayed, changed, err := repo.ConsumeManagedReviewTimerIntent(ctx, registered.Key, settlement)
	if err != nil || changed || replayed == nil || replayed.State != domain.ManagedReviewTimerIntentSettled || replayed.Settlement == nil || *replayed.Settlement != settlement {
		t.Fatalf("exact settlement replay = %#v changed=%v err=%v", replayed, changed, err)
	}
	altered := settlement
	altered.GoalObjective = "different objective"
	if replayed, changed, err := repo.ConsumeManagedReviewTimerIntent(ctx, registered.Key, altered); err == nil || changed || replayed != nil {
		t.Fatalf("altered settlement replay was accepted: %#v changed=%v err=%v", replayed, changed, err)
	}
}

func managedReviewSettlementFixture() domain.ManagedReviewTurnSettlement {
	return domain.ManagedReviewTurnSettlement{
		OwnerGeneration: "owner-generation-1", ThreadID: "thread", TurnID: "turn-current",
		TurnStatus: "completed", ThreadStatus: "idle", GoalObjective: "review the commission",
		GoalStatus: "paused", ObservedAt: time.Now().UTC().Add(time.Second),
	}
}

func managedReviewIntentFixture() *domain.ManagedReviewTimerIntent {
	commission := "commission-callback"
	return &domain.ManagedReviewTimerIntent{
		State: domain.ManagedReviewTimerIntentAwaitingSettlement,
		RunID: uuid.New(), TaskID: uuid.New(), CommissionID: commission,
		ReservationKey:      repository.ResearchDispatchReservationPrefix + commission,
		WebConsoleSessionID: "web-session", OwnerGeneration: "owner-generation-1",
		ThreadID: "thread", TurnID: "turn-current", CallID: "provider-call-17",
	}
}
