// This file owns managed review timer intent consumption, arming, and advancement.
package orchestration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/repository"
)

// ConsumeManagedReviewTimerIntent retains exact native settlement first, then
// advances the durable schedule outbox through the existing ParkRun owner.
// The settled record remains recoverable if a source read or park reply fails.
func (o *Orchestrator) ConsumeManagedReviewTimerIntent(ctx context.Context, key string, settlement domain.ManagedReviewTurnSettlement) (*domain.ManagedReviewTimerIntent, bool, error) {
	reservations, ok := o.idempotency.(repository.ManagedReviewTimerIntentRepository)
	if !ok {
		return nil, false, errors.New("managed review timer intent storage is unavailable")
	}
	intent, changed, err := reservations.ConsumeManagedReviewTimerIntent(ctx, key, settlement)
	if err != nil {
		return nil, false, err
	}
	intent, _, err = o.advanceManagedReviewTimerIntent(ctx, reservations, intent)
	return intent, changed, err
}

// ArmManagedReviewTimerCall binds an exact active provider call, then uses the
// retained Research Desk schedule and existing ParkRun owner before the
// Web Console tool callback returns.
func (o *Orchestrator) ArmManagedReviewTimerCall(ctx context.Context, webConsoleSessionID, ownerGeneration, threadID, turnID, callID, goalObjective string) (*domain.ManagedReviewTimerActionOutcome, error) {
	intent, _, err := o.RegisterManagedReviewTimerIntent(ctx, webConsoleSessionID, ownerGeneration, threadID, turnID, callID)
	if err != nil {
		return nil, err
	}
	reservations, ok := o.idempotency.(repository.ManagedReviewTimerIntentRepository)
	if !ok {
		return nil, errors.New("managed review timer intent storage is unavailable")
	}
	if intent.State == domain.ManagedReviewTimerIntentAwaitingSettlement {
		run, runErr := o.GetRun(ctx, intent.RunID)
		if runErr != nil {
			return &domain.ManagedReviewTimerActionOutcome{State: "unknown", IntentKey: intent.Key, Reason: "managed run state could not be confirmed"}, nil
		}
		if run == nil || run.Status != domain.RunStatusRunning || run.SessionID != threadID || run.WebConsoleSessionID != webConsoleSessionID {
			return nil, errors.New("managed review tool call no longer belongs to the exact active managed run")
		}
		intent, _, err = reservations.AuthorizeManagedReviewTimerAction(ctx, intent.Key, goalObjective)
		if err != nil {
			return nil, err
		}
	}
	if intent.ActiveGoalObjective != "" && intent.ActiveGoalObjective != strings.TrimSpace(goalObjective) {
		return nil, errors.New("managed review call replay changed its exact native objective")
	}
	if intent.State == domain.ManagedReviewTimerIntentParkConfirmed && intent.ParkReceipt != nil {
		return managedReviewTimerActionOutcome(intent), nil
	}
	if intent.State == domain.ManagedReviewTimerIntentActiveCall {
		run, runErr := o.GetRun(ctx, intent.RunID)
		if runErr != nil || run == nil || run.Status != domain.RunStatusRunning || run.SessionID != intent.ThreadID || run.WebConsoleSessionID != intent.WebConsoleSessionID {
			return nil, errors.New("managed review timer action requires the exact still-running managed run")
		}
	}
	intent, _, err = o.advanceManagedReviewTimerIntent(ctx, reservations, intent)
	if err != nil {
		key := ""
		if intent != nil {
			key = intent.Key
		}
		return &domain.ManagedReviewTimerActionOutcome{State: "unknown", IntentKey: key, Reason: "Research Desk schedule or park owner could not be confirmed"}, nil
	}
	return managedReviewTimerActionOutcome(intent), nil
}

func managedReviewTimerActionOutcome(intent *domain.ManagedReviewTimerIntent) *domain.ManagedReviewTimerActionOutcome {
	if intent == nil {
		return &domain.ManagedReviewTimerActionOutcome{State: "failure", Reason: "managed review timer owner returned no intent"}
	}
	out := &domain.ManagedReviewTimerActionOutcome{IntentKey: intent.Key, Reason: intent.TimerReason}
	switch {
	case intent.State == domain.ManagedReviewTimerIntentParkConfirmed && intent.ParkReceipt != nil:
		out.State, out.ParkReceipt = "park_confirmed", intent.ParkReceipt
	case intent.TimerState == ManagedReviewTimerNoPending:
		out.State = "no_pending"
	case intent.TimerState == ManagedReviewTimerUnknown || intent.State == domain.ManagedReviewTimerIntentActiveCall:
		out.State = "unknown"
	default:
		out.State = "failure"
	}
	return out
}

// RecoverManagedReviewTimerIntents replays only durable active-call or settled
// schedule intents. Parked runs and their actual waiter remain owned by AwaitRegistry.
func (o *Orchestrator) RecoverManagedReviewTimerIntents(ctx context.Context) error {
	reservations, ok := o.idempotency.(repository.ManagedReviewTimerIntentRepository)
	if !ok {
		return errors.New("managed review timer intent storage is unavailable")
	}
	var failures []error
	var cursor *repository.ManagedReviewTimerIntentCursor
	for {
		intents, next, err := reservations.ListRecoverableManagedReviewTimerIntentPage(ctx, cursor, 100)
		if err != nil {
			return errors.Join(append(failures, err)...)
		}
		if len(intents) == 0 {
			return errors.Join(failures...)
		}
		for _, intent := range intents {
			if _, _, err := o.advanceManagedReviewTimerIntent(ctx, reservations, intent); err != nil {
				failures = append(failures, fmt.Errorf("managed review timer %s: %w", intent.Key, err))
			}
		}
		if next == nil {
			return errors.Join(failures...)
		}
		cursor = next
	}
}

func (o *Orchestrator) advanceManagedReviewTimerIntent(ctx context.Context, store repository.ManagedReviewTimerIntentRepository, intent *domain.ManagedReviewTimerIntent) (*domain.ManagedReviewTimerIntent, bool, error) {
	if intent == nil {
		return nil, false, errors.New("managed review timer intent is missing")
	}
	if intent.State == domain.ManagedReviewTimerIntentParkConfirmed || intent.State != domain.ManagedReviewTimerIntentSettled && intent.State != domain.ManagedReviewTimerIntentActiveCall && intent.State != domain.ManagedReviewTimerIntentScheduleRetained {
		return intent, false, nil
	}
	changed := false
	if intent.State == domain.ManagedReviewTimerIntentSettled || intent.State == domain.ManagedReviewTimerIntentActiveCall || intent.State == domain.ManagedReviewTimerIntentScheduleRetained && intent.TimerState == ManagedReviewTimerUnknown {
		if intent.State == domain.ManagedReviewTimerIntentActiveCall || intent.State == domain.ManagedReviewTimerIntentScheduleRetained && intent.TimerState == ManagedReviewTimerUnknown {
			run, runErr := o.GetRun(ctx, intent.RunID)
			if runErr != nil || run == nil || run.Status != domain.RunStatusRunning || run.SessionID != intent.ThreadID || run.WebConsoleSessionID != intent.WebConsoleSessionID {
				return intent, false, errors.New("managed review timer outbox refuses a call whose exact run is no longer active")
			}
		}
		if o.managedReviewScheduleReader == nil {
			return intent, false, errors.New("Research Desk review reader is unavailable")
		}
		schedule, err := o.managedReviewScheduleReader.GetRetainedReview(ctx, intent.CommissionID)
		if err != nil {
			return intent, false, fmt.Errorf("read exact retained Research Desk schedule: %w", err)
		}
		projection := ProjectManagedReviewTimer(intent, schedule, o.now())
		parkKey := ""
		var parkDeadline *time.Time
		if projection.Park != nil {
			parkKey = projection.Park.Key
			if projection.Park.Deadline == nil {
				return intent, false, errors.New("ready managed review projection has no park deadline")
			}
			deadline := projection.Park.Deadline.UTC()
			parkDeadline = &deadline
		}
		intent, changed, err = store.RetainManagedReviewTimerSchedule(ctx, intent.Key, schedule, projection.State, projection.Reason, projection.Subjects, parkKey, parkDeadline)
		if err != nil {
			return nil, false, err
		}
	}
	if intent.State != domain.ManagedReviewTimerIntentScheduleRetained || intent.TimerState != ManagedReviewTimerReady {
		return intent, changed, nil
	}
	// First reconcile a lost ParkRun reply from the durable run owner. This is
	// also the restart path when Agent Manager died after the park commit.
	run, err := o.GetRun(ctx, intent.RunID)
	if err != nil {
		return intent, changed, fmt.Errorf("read managed run before timer park: %w", err)
	}
	if receipt, ok := managedReviewTimerParkReceipt(run, intent); ok {
		confirmed, wrote, err := store.ConfirmManagedReviewTimerPark(ctx, intent.Key, receipt)
		if confirmed == nil {
			confirmed = intent
		}
		return confirmed, changed || wrote, err
	}
	if run != nil && run.Status == domain.RunStatusParked {
		return intent, changed, fmt.Errorf("managed run is parked on a different await handle")
	}
	if run == nil || run.Status != domain.RunStatusRunning {
		status := "missing"
		if run != nil {
			status = string(run.Status)
		}
		return intent, changed, fmt.Errorf("managed run status %q is not eligible for ParkRun; the existing park owner requires a live running run", status)
	}
	if intent.ParkDeadline == nil {
		return intent, changed, errors.New("retained timer plan lost its exact park deadline")
	}
	goalObjective := intent.ActiveGoalObjective
	if intent.Settlement != nil {
		goalObjective = intent.Settlement.GoalObjective
	}
	parked, parkErr := o.ParkRun(ctx, ParkRunInput{RunID: intent.RunID, Producer: ProducerReviewTimer, Key: intent.ParkKey, Deadline: intent.ParkDeadline,
		ExpectedNativeOwnerGeneration: intent.OwnerGeneration, ExpectedNativeGoalObjective: goalObjective})
	if parkErr != nil {
		// ParkRun may return a post-commit error. Only its persisted exact handle
		// can convert that ambiguous reply into confirmation.
		current, readErr := o.GetRun(ctx, intent.RunID)
		if readErr != nil {
			return intent, changed, errors.Join(parkErr, fmt.Errorf("read park owner after ambiguous reply: %w", readErr))
		}
		if receipt, ok := managedReviewTimerParkReceipt(current, intent); ok {
			confirmed, wrote, confirmErr := store.ConfirmManagedReviewTimerPark(ctx, intent.Key, receipt)
			if confirmed == nil {
				confirmed = intent
			}
			return confirmed, changed || wrote, confirmErr
		}
		return intent, changed, parkErr
	}
	if parked == nil {
		return intent, changed, errors.New("ParkRun returned no run confirmation")
	}
	current, err := o.GetRun(ctx, intent.RunID)
	if err != nil {
		return intent, changed, fmt.Errorf("read park owner confirmation: %w", err)
	}
	receipt, ok := managedReviewTimerParkReceipt(current, intent)
	if !ok {
		return intent, changed, errors.New("ParkRun reply was not confirmed by the exact durable await handle")
	}
	confirmed, wrote, err := store.ConfirmManagedReviewTimerPark(ctx, intent.Key, receipt)
	if confirmed == nil {
		confirmed = intent
	}
	return confirmed, changed || wrote, err
}

func managedReviewTimerParkReceipt(run *domain.Run, intent *domain.ManagedReviewTimerIntent) (domain.ManagedReviewTimerParkReceipt, bool) {
	if run == nil || intent == nil || run.ID != intent.RunID || run.Status != domain.RunStatusParked || run.AwaitHandle == nil || intent.ParkDeadline == nil {
		return domain.ManagedReviewTimerParkReceipt{}, false
	}
	handle := run.AwaitHandle
	if handle.Producer != ProducerReviewTimer || handle.Key != intent.ParkKey || handle.Deadline == nil || !handle.Deadline.Equal(*intent.ParkDeadline) || handle.RegisteredAt.IsZero() {
		return domain.ManagedReviewTimerParkReceipt{}, false
	}
	return domain.ManagedReviewTimerParkReceipt{Producer: handle.Producer, Key: handle.Key, Deadline: handle.Deadline.UTC(), RegisteredAt: handle.RegisteredAt.UTC()}, true
}
