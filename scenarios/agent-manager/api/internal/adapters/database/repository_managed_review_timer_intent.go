package database

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
)

const managedReviewTimerIntentEntity = "ManagedReviewTimerIntent"

var _ repository.ManagedReviewTimerIntentRepository = (*idempotencyRepository)(nil)

type managedReviewTimerIntentBinding struct {
	State               string                                `json:"state"`
	RunID               uuid.UUID                             `json:"run_id"`
	TaskID              uuid.UUID                             `json:"task_id"`
	CommissionID        string                                `json:"commission_id"`
	ReservationKey      string                                `json:"reservation_key"`
	WebConsoleSessionID string                                `json:"web_console_session_id"`
	OwnerGeneration     string                                `json:"owner_generation"`
	ThreadID            string                                `json:"thread_id"`
	TurnID              string                                `json:"turn_id"`
	CallID              string                                `json:"call_id"`
	ActiveGoalObjective string                                `json:"active_goal_objective,omitempty"`
	Settlement          *domain.ManagedReviewTurnSettlement   `json:"settlement,omitempty"`
	Schedule            *domain.ManagedReviewSchedule         `json:"schedule,omitempty"`
	TimerState          string                                `json:"timer_state,omitempty"`
	TimerReason         string                                `json:"timer_reason,omitempty"`
	TimerSubjects       []string                              `json:"timer_subjects,omitempty"`
	ParkKey             string                                `json:"park_key,omitempty"`
	ParkDeadline        *time.Time                            `json:"park_deadline,omitempty"`
	ParkReceipt         *domain.ManagedReviewTimerParkReceipt `json:"park_receipt,omitempty"`
}

func (r *idempotencyRepository) RegisterManagedReviewTimerIntent(ctx context.Context, intent *domain.ManagedReviewTimerIntent) (*domain.ManagedReviewTimerIntent, bool, error) {
	binding, err := managedReviewTimerIntentBindingFor(intent)
	if err != nil {
		return nil, false, err
	}
	body, err := json.Marshal(binding)
	if err != nil {
		return nil, false, fmt.Errorf("encode managed review timer intent: %w", err)
	}
	key := managedReviewTimerIntentKey(binding)
	now := SQLiteTime(time.Now().UTC())
	query := `INSERT INTO idempotency_records (key, status, entity_id, entity_type, created_at, expires_at, response)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(key) DO NOTHING`
	result, err := r.db.ExecContext(ctx, query, key, string(domain.IdempotencyStatusPending), binding.RunID, managedReviewTimerIntentEntity, now, now, body)
	if err != nil {
		return nil, false, wrapDBError("register_managed_review_timer_intent", "IdempotencyRecord", key, err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return nil, false, fmt.Errorf("inspect managed review timer intent registration: %w", err)
	}
	var row idempotencyRow
	query = fmt.Sprintf("SELECT %s FROM idempotency_records WHERE key = ?", idempotencyColumns)
	if err := r.db.GetContext(ctx, &row, query, key); err != nil {
		return nil, false, wrapDBError("read_managed_review_timer_intent", "IdempotencyRecord", key, err)
	}
	registered, err := managedReviewTimerIntentFromRecord(&row)
	if err != nil {
		return nil, false, err
	}
	if !managedReviewTimerSameCoordinates(registered, intent) {
		return nil, false, fmt.Errorf("managed review timer intent %q is already bound to different callback coordinates", key)
	}
	return registered, inserted == 1, nil
}

func managedReviewTimerSameCoordinates(a, b *domain.ManagedReviewTimerIntent) bool {
	return a != nil && b != nil && a.RunID == b.RunID && a.TaskID == b.TaskID && a.CommissionID == b.CommissionID &&
		a.ReservationKey == b.ReservationKey && a.WebConsoleSessionID == b.WebConsoleSessionID &&
		a.OwnerGeneration == b.OwnerGeneration && a.ThreadID == b.ThreadID && a.TurnID == b.TurnID && a.CallID == b.CallID
}

// AuthorizeManagedReviewTimerAction durably binds the exact active native call
// and objective before schedule lookup or ParkRun can have an effect.
func (r *idempotencyRepository) AuthorizeManagedReviewTimerAction(ctx context.Context, key, goalObjective string) (*domain.ManagedReviewTimerIntent, bool, error) {
	goalObjective = strings.TrimSpace(goalObjective)
	if goalObjective == "" || len(goalObjective) > 4096 {
		return nil, false, fmt.Errorf("active managed review call requires its exact native objective")
	}
	return r.updatePendingManagedReviewTimerIntent(ctx, key, func(binding *managedReviewTimerIntentBinding) error {
		if binding.State == domain.ManagedReviewTimerIntentActiveCall {
			if binding.ActiveGoalObjective != goalObjective {
				return fmt.Errorf("managed review call is bound to a different native objective")
			}
			return nil
		}
		if binding.State != domain.ManagedReviewTimerIntentAwaitingSettlement {
			return fmt.Errorf("managed review timer intent is not awaiting an active call")
		}
		binding.State = domain.ManagedReviewTimerIntentActiveCall
		binding.ActiveGoalObjective = goalObjective
		return nil
	})
}

func (r *idempotencyRepository) ListPendingManagedReviewTimerIntents(ctx context.Context, limit int) ([]*domain.ManagedReviewTimerIntent, error) {
	if limit < 1 || limit > 500 {
		return nil, fmt.Errorf("managed review timer intent limit must be between 1 and 500")
	}
	query := fmt.Sprintf("SELECT %s FROM idempotency_records WHERE entity_type = ? AND status = ? AND substr(key, 1, ?) = ? ORDER BY created_at ASC, key ASC LIMIT ?", idempotencyColumns)
	var rows []idempotencyRow
	if err := r.db.SelectContext(ctx, &rows, query, managedReviewTimerIntentEntity, string(domain.IdempotencyStatusPending), len(repository.ManagedReviewTimerIntentPrefix), repository.ManagedReviewTimerIntentPrefix, limit); err != nil {
		return nil, wrapDBError("list_pending_managed_review_timer_intents", "IdempotencyRecord", "", err)
	}
	intents := make([]*domain.ManagedReviewTimerIntent, 0, len(rows))
	for i := range rows {
		intent, err := managedReviewTimerIntentFromRecord(&rows[i])
		if err != nil {
			return nil, err
		}
		intents = append(intents, intent)
	}
	return intents, nil
}

// ListRecoverableManagedReviewTimerIntents returns settled intents whose exact
// Research Desk projection or park-owner confirmation still needs to be
// applied. It is a bounded startup/retry read, not a timer loop.
func (r *idempotencyRepository) ListRecoverableManagedReviewTimerIntents(ctx context.Context, limit int) ([]*domain.ManagedReviewTimerIntent, error) {
	intents, _, err := r.ListRecoverableManagedReviewTimerIntentPage(ctx, nil, limit)
	return intents, err
}

// ListRecoverableManagedReviewTimerIntentPage returns one stable keyset page.
// A cursor lets recovery move past an unchanged failing record without
// repeatedly selecting it at the head of the outbox.
func (r *idempotencyRepository) ListRecoverableManagedReviewTimerIntentPage(ctx context.Context, after *repository.ManagedReviewTimerIntentCursor, limit int) ([]*domain.ManagedReviewTimerIntent, *repository.ManagedReviewTimerIntentCursor, error) {
	if limit < 1 || limit > 500 {
		return nil, nil, fmt.Errorf("managed review timer recovery limit must be between 1 and 500")
	}
	query := fmt.Sprintf("SELECT %s FROM idempotency_records WHERE entity_type = ? AND status = ? AND substr(key, 1, ?) = ? AND json_extract(response, '$.state') IN (?, ?, ?) AND (json_extract(response, '$.state') IN (?, ?) OR json_extract(response, '$.timer_state') IN (?, ?))", idempotencyColumns)
	args := []any{managedReviewTimerIntentEntity, string(domain.IdempotencyStatusComplete), len(repository.ManagedReviewTimerIntentPrefix), repository.ManagedReviewTimerIntentPrefix,
		domain.ManagedReviewTimerIntentSettled, domain.ManagedReviewTimerIntentScheduleRetained, domain.ManagedReviewTimerIntentActiveCall,
		domain.ManagedReviewTimerIntentSettled, domain.ManagedReviewTimerIntentActiveCall, "ready", "unknown"}
	if after != nil {
		if after.CreatedAt.IsZero() || after.Key == "" {
			return nil, nil, fmt.Errorf("managed review timer recovery cursor is incomplete")
		}
		query += " AND (created_at > ? OR (created_at = ? AND key > ?))"
		cursorTime := SQLiteTime(after.CreatedAt.UTC())
		args = append(args, cursorTime, cursorTime, after.Key)
	}
	query += " ORDER BY created_at ASC, key ASC LIMIT ?"
	args = append(args, limit)
	var rows []idempotencyRow
	if err := r.db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, nil, wrapDBError("list_recoverable_managed_review_timer_intents", "IdempotencyRecord", "", err)
	}
	intents := make([]*domain.ManagedReviewTimerIntent, 0, len(rows))
	for i := range rows {
		intent, err := managedReviewTimerIntentFromRecord(&rows[i])
		if err != nil {
			return nil, nil, err
		}
		if intent.State == domain.ManagedReviewTimerIntentSettled || intent.State == domain.ManagedReviewTimerIntentActiveCall || intent.State == domain.ManagedReviewTimerIntentScheduleRetained && (intent.TimerState == "ready" || intent.TimerState == "unknown") {
			intents = append(intents, intent)
		}
	}
	var next *repository.ManagedReviewTimerIntentCursor
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		next = &repository.ManagedReviewTimerIntentCursor{CreatedAt: last.CreatedAt.Time(), Key: last.Key}
	}
	return intents, next, nil
}

// RetainManagedReviewTimerSchedule commits the exact source schedule and the
// immutable park arguments before ParkRun is called. Replays must match the
// first retained projection exactly.
func (r *idempotencyRepository) RetainManagedReviewTimerSchedule(ctx context.Context, key string, schedule domain.ManagedReviewSchedule, state, reason string, subjects []string, parkKey string, parkDeadline *time.Time) (*domain.ManagedReviewTimerIntent, bool, error) {
	if strings.TrimSpace(schedule.CommissionID) == "" || (state == "ready" && (!schedule.Known || schedule.Deadline.IsZero() || len(subjects) == 0 || parkKey != schedule.Deadline.UTC().Format(time.RFC3339Nano) || parkDeadline == nil || !parkDeadline.After(schedule.Deadline))) || (state != "ready" && (state == "" || parkKey != "" || parkDeadline != nil)) {
		return nil, false, fmt.Errorf("invalid managed review timer plan")
	}
	return r.updateManagedReviewTimerIntent(ctx, key, func(binding *managedReviewTimerIntentBinding) error {
		if binding.State == domain.ManagedReviewTimerIntentScheduleRetained && binding.TimerState == "unknown" {
			if state == "ready" || state == "unknown" || state == "no_pending_review" {
				copySchedule := schedule
				copySchedule.Subjects = append([]string(nil), schedule.Subjects...)
				binding.Schedule = &copySchedule
				binding.TimerState, binding.TimerReason = state, reason
				binding.TimerSubjects = append([]string(nil), subjects...)
				binding.ParkKey = parkKey
				binding.ParkDeadline = nil
				if parkDeadline != nil {
					v := parkDeadline.UTC()
					binding.ParkDeadline = &v
				}
				return nil
			}
		}
		if binding.State == domain.ManagedReviewTimerIntentScheduleRetained || binding.State == domain.ManagedReviewTimerIntentParkConfirmed {
			if !managedReviewScheduleEqual(binding.Schedule, &schedule) || binding.TimerState != state || binding.TimerReason != reason || !equalStrings(binding.TimerSubjects, subjects) || binding.ParkKey != parkKey || !equalOptionalTime(binding.ParkDeadline, parkDeadline) {
				return fmt.Errorf("managed review timer intent already retains a different exact schedule")
			}
			return nil
		}
		if binding.State != domain.ManagedReviewTimerIntentSettled && binding.State != domain.ManagedReviewTimerIntentActiveCall {
			return fmt.Errorf("managed review timer intent is not ready to retain a schedule")
		}
		binding.State = domain.ManagedReviewTimerIntentScheduleRetained
		copySchedule := schedule
		copySchedule.Subjects = append([]string(nil), schedule.Subjects...)
		binding.Schedule = &copySchedule
		binding.TimerState, binding.TimerReason = state, reason
		binding.TimerSubjects = append([]string(nil), subjects...)
		binding.ParkKey = parkKey
		if parkDeadline != nil {
			v := parkDeadline.UTC()
			binding.ParkDeadline = &v
		}
		return nil
	})
}

func (r *idempotencyRepository) updatePendingManagedReviewTimerIntent(ctx context.Context, key string, mutate func(*managedReviewTimerIntentBinding) error) (*domain.ManagedReviewTimerIntent, bool, error) {
	if !strings.HasPrefix(key, repository.ManagedReviewTimerIntentPrefix) || len(key) != len(repository.ManagedReviewTimerIntentPrefix)+64 {
		return nil, false, fmt.Errorf("invalid managed review timer intent key")
	}
	var row idempotencyRow
	query := fmt.Sprintf("SELECT %s FROM idempotency_records WHERE key = ?", idempotencyColumns)
	if err := r.db.GetContext(ctx, &row, query, key); err != nil {
		return nil, false, wrapDBError("read_managed_review_timer_intent_for_action", "IdempotencyRecord", key, err)
	}
	if row.Status != string(domain.IdempotencyStatusPending) {
		return nil, false, fmt.Errorf("managed review timer intent is not pending")
	}
	intent, err := managedReviewTimerIntentFromRecord(&row)
	if err != nil {
		return nil, false, err
	}
	var binding managedReviewTimerIntentBinding
	decoder := json.NewDecoder(bytes.NewReader(row.Response))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&binding); err != nil {
		return nil, false, err
	}
	if err := mutate(&binding); err != nil {
		return nil, false, err
	}
	body, err := json.Marshal(binding)
	if err != nil {
		return nil, false, err
	}
	if bytes.Equal(row.Response, body) {
		return intent, false, nil
	}
	result, err := r.db.ExecContext(ctx, `UPDATE idempotency_records SET status = ?, response = ? WHERE key = ? AND entity_type = ? AND status = ? AND response = ?`, string(domain.IdempotencyStatusComplete), body, key, managedReviewTimerIntentEntity, string(domain.IdempotencyStatusPending), row.Response)
	if err != nil {
		return nil, false, wrapDBError("authorize_managed_review_timer_action", "IdempotencyRecord", key, err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return nil, false, err
	}
	if updated != 1 {
		return r.AuthorizeManagedReviewTimerAction(ctx, key, binding.ActiveGoalObjective)
	}
	row.Status = string(domain.IdempotencyStatusComplete)
	row.Response = body
	updatedIntent, err := managedReviewTimerIntentFromRecord(&row)
	return updatedIntent, true, err
}

// ConfirmManagedReviewTimerPark records only an exact park-owner read-back.
func (r *idempotencyRepository) ConfirmManagedReviewTimerPark(ctx context.Context, key string, receipt domain.ManagedReviewTimerParkReceipt) (*domain.ManagedReviewTimerIntent, bool, error) {
	if receipt.Producer != "review-timer" || receipt.Key == "" || receipt.Deadline.IsZero() || receipt.RegisteredAt.IsZero() {
		return nil, false, fmt.Errorf("invalid managed review timer park receipt")
	}
	return r.updateManagedReviewTimerIntent(ctx, key, func(binding *managedReviewTimerIntentBinding) error {
		if binding.State == domain.ManagedReviewTimerIntentParkConfirmed {
			if binding.ParkReceipt == nil || *binding.ParkReceipt != receipt {
				return fmt.Errorf("managed review timer park receipt conflicts with retained confirmation")
			}
			return nil
		}
		if binding.State != domain.ManagedReviewTimerIntentScheduleRetained || binding.TimerState != "ready" || binding.ParkKey != receipt.Key || binding.ParkDeadline == nil || !binding.ParkDeadline.Equal(receipt.Deadline) {
			return fmt.Errorf("park owner receipt does not match retained managed review schedule")
		}
		binding.State = domain.ManagedReviewTimerIntentParkConfirmed
		binding.ParkReceipt = &receipt
		return nil
	})
}

func (r *idempotencyRepository) updateManagedReviewTimerIntent(ctx context.Context, key string, mutate func(*managedReviewTimerIntentBinding) error) (*domain.ManagedReviewTimerIntent, bool, error) {
	if !strings.HasPrefix(key, repository.ManagedReviewTimerIntentPrefix) || len(key) != len(repository.ManagedReviewTimerIntentPrefix)+64 {
		return nil, false, fmt.Errorf("invalid managed review timer intent key")
	}
	var row idempotencyRow
	query := fmt.Sprintf("SELECT %s FROM idempotency_records WHERE key = ?", idempotencyColumns)
	if err := r.db.GetContext(ctx, &row, query, key); err != nil {
		return nil, false, wrapDBError("read_managed_review_timer_intent_for_update", "IdempotencyRecord", key, err)
	}
	if row.Status != string(domain.IdempotencyStatusComplete) {
		return nil, false, fmt.Errorf("managed review timer intent is not settled")
	}
	intent, err := managedReviewTimerIntentFromRecord(&row)
	if err != nil {
		return nil, false, err
	}
	var binding managedReviewTimerIntentBinding
	decoder := json.NewDecoder(bytes.NewReader(row.Response))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&binding); err != nil {
		return nil, false, err
	}
	if err := mutate(&binding); err != nil {
		return nil, false, err
	}
	body, err := json.Marshal(binding)
	if err != nil {
		return nil, false, err
	}
	if bytes.Equal(body, row.Response) {
		return intent, false, nil
	}
	result, err := r.db.ExecContext(ctx, `UPDATE idempotency_records SET response = ? WHERE key = ? AND entity_type = ? AND status = ? AND response = ?`, body, key, managedReviewTimerIntentEntity, string(domain.IdempotencyStatusComplete), row.Response)
	if err != nil {
		return nil, false, wrapDBError("update_managed_review_timer_intent", "IdempotencyRecord", key, err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return nil, false, err
	}
	if updated == 0 {
		// The mutation closure verifies equality against the winner's immutable
		// descriptor, so replaying it is safe and makes concurrent callback races
		// converge without replacing the first schedule.
		return r.updateManagedReviewTimerIntent(ctx, key, mutate)
	}
	row.Response = body
	updatedIntent, err := managedReviewTimerIntentFromRecord(&row)
	return updatedIntent, true, err
}

func managedReviewScheduleEqual(a, b *domain.ManagedReviewSchedule) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.CommissionID == b.CommissionID && a.Known == b.Known && a.Deadline.Equal(b.Deadline) && equalStrings(a.Subjects, b.Subjects) && a.Reason == b.Reason
}
func equalOptionalTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ConsumeManagedReviewTimerIntent atomically records an exact native settled
// turn and removes the intent from the pending queue. Replays with the same
// proof return the retained receipt; altered proofs and premature consumes
// fail closed.
func (r *idempotencyRepository) ConsumeManagedReviewTimerIntent(ctx context.Context, key string, settlement domain.ManagedReviewTurnSettlement) (*domain.ManagedReviewTimerIntent, bool, error) {
	if !strings.HasPrefix(key, repository.ManagedReviewTimerIntentPrefix) || len(key) != len(repository.ManagedReviewTimerIntentPrefix)+64 {
		return nil, false, fmt.Errorf("invalid managed review timer intent key")
	}
	if err := validateManagedReviewTurnSettlement(settlement); err != nil {
		return nil, false, err
	}
	var row idempotencyRow
	query := fmt.Sprintf("SELECT %s FROM idempotency_records WHERE key = ?", idempotencyColumns)
	if err := r.db.GetContext(ctx, &row, query, key); err != nil {
		return nil, false, wrapDBError("read_managed_review_timer_intent_for_settlement", "IdempotencyRecord", key, err)
	}
	intent, err := managedReviewTimerIntentFromRecord(&row)
	if err != nil {
		return nil, false, err
	}
	if settlement.OwnerGeneration != intent.OwnerGeneration || settlement.ThreadID != intent.ThreadID || settlement.TurnID != intent.TurnID {
		return nil, false, fmt.Errorf("native settlement does not match the exact managed review intent")
	}
	if !settlement.ObservedAt.After(intent.RegisteredAt) {
		return nil, false, fmt.Errorf("native settlement predates the managed review intent")
	}
	if intent.State == domain.ManagedReviewTimerIntentSettled || intent.State == domain.ManagedReviewTimerIntentScheduleRetained || intent.State == domain.ManagedReviewTimerIntentParkConfirmed {
		if intent.Settlement == nil || *intent.Settlement != settlement {
			if intent.Settlement == nil {
				return nil, false, fmt.Errorf("active-call intent cannot be consumed as a post-turn settlement")
			}
			return nil, false, fmt.Errorf("managed review timer intent already has a different settlement receipt")
		}
		return intent, false, nil
	}
	if intent.State != domain.ManagedReviewTimerIntentAwaitingSettlement {
		return nil, false, fmt.Errorf("managed review timer intent is not awaiting settlement")
	}
	binding, err := managedReviewTimerIntentBindingFor(intent)
	if err != nil {
		return nil, false, err
	}
	binding.State = domain.ManagedReviewTimerIntentSettled
	binding.Settlement = &settlement
	body, err := json.Marshal(binding)
	if err != nil {
		return nil, false, fmt.Errorf("encode managed review timer settlement: %w", err)
	}
	result, err := r.db.ExecContext(ctx, `UPDATE idempotency_records SET status = ?, response = ? WHERE key = ? AND entity_type = ? AND status = ? AND response = ?`,
		string(domain.IdempotencyStatusComplete), body, key, managedReviewTimerIntentEntity, string(domain.IdempotencyStatusPending), row.Response)
	if err != nil {
		return nil, false, wrapDBError("consume_managed_review_timer_intent", "IdempotencyRecord", key, err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return nil, false, fmt.Errorf("inspect managed review timer settlement update: %w", err)
	}
	if updated == 0 {
		// Another consumer may have committed first. Accept only that same exact
		// proof; a competing settlement is an immutable conflict.
		return r.ConsumeManagedReviewTimerIntent(ctx, key, settlement)
	}
	if updated != 1 {
		return nil, false, fmt.Errorf("managed review timer intent changed during settlement")
	}
	row.Status = string(domain.IdempotencyStatusComplete)
	row.Response = body
	consumed, err := managedReviewTimerIntentFromRecord(&row)
	if err != nil {
		return nil, false, err
	}
	return consumed, true, nil
}

func managedReviewTimerIntentBindingFor(intent *domain.ManagedReviewTimerIntent) (managedReviewTimerIntentBinding, error) {
	if intent == nil || intent.RunID == uuid.Nil || intent.TaskID == uuid.Nil ||
		intent.State != domain.ManagedReviewTimerIntentAwaitingSettlement ||
		intent.CommissionID == "" || strings.TrimSpace(intent.CommissionID) != intent.CommissionID || strings.Contains(intent.CommissionID, "/") ||
		intent.ReservationKey != repository.ResearchDispatchReservationPrefix+intent.CommissionID ||
		!managedReviewTimerCoordinate(intent.WebConsoleSessionID) || !managedReviewTimerCoordinate(intent.OwnerGeneration) || !managedReviewTimerCoordinate(intent.ThreadID) ||
		!managedReviewTimerCoordinate(intent.TurnID) || !managedReviewTimerCoordinate(intent.CallID) {
		return managedReviewTimerIntentBinding{}, fmt.Errorf("invalid managed review timer intent")
	}
	return managedReviewTimerIntentBinding{State: intent.State, RunID: intent.RunID, TaskID: intent.TaskID,
		CommissionID: intent.CommissionID, ReservationKey: intent.ReservationKey,
		WebConsoleSessionID: intent.WebConsoleSessionID, OwnerGeneration: intent.OwnerGeneration,
		ThreadID: intent.ThreadID, TurnID: intent.TurnID, CallID: intent.CallID}, nil
}

func managedReviewTimerCoordinate(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && len(value) <= 256
}

func managedReviewTimerIntentKey(binding managedReviewTimerIntentBinding) string {
	body, _ := json.Marshal(struct {
		RunID               uuid.UUID `json:"run_id"`
		WebConsoleSessionID string    `json:"web_console_session_id"`
		OwnerGeneration     string    `json:"owner_generation"`
		ThreadID            string    `json:"thread_id"`
		TurnID              string    `json:"turn_id"`
		CallID              string    `json:"call_id"`
	}{binding.RunID, binding.WebConsoleSessionID, binding.OwnerGeneration, binding.ThreadID, binding.TurnID, binding.CallID})
	digest := sha256.Sum256(body)
	return repository.ManagedReviewTimerIntentPrefix + hex.EncodeToString(digest[:])
}

func managedReviewTimerIntentFromRecord(row *idempotencyRow) (*domain.ManagedReviewTimerIntent, error) {
	if row == nil {
		return nil, fmt.Errorf("managed review timer intent row is missing")
	}
	record := row.toDomain()
	if (record.Status != domain.IdempotencyStatusPending && record.Status != domain.IdempotencyStatusComplete) || record.EntityType != managedReviewTimerIntentEntity ||
		record.EntityID == nil || *record.EntityID == uuid.Nil || record.CreatedAt.IsZero() ||
		!record.ExpiresAt.Equal(record.CreatedAt) || !strings.HasPrefix(record.Key, repository.ManagedReviewTimerIntentPrefix) {
		return nil, fmt.Errorf("managed review timer intent %q has inconsistent owner fields", record.Key)
	}
	decoder := json.NewDecoder(bytes.NewReader(record.Response))
	decoder.DisallowUnknownFields()
	var binding managedReviewTimerIntentBinding
	if err := decoder.Decode(&binding); err != nil {
		return nil, fmt.Errorf("decode managed review timer intent %q: %w", record.Key, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("managed review timer intent %q contains trailing JSON", record.Key)
	}
	if binding.RunID != *record.EntityID || managedReviewTimerIntentKey(binding) != record.Key {
		return nil, fmt.Errorf("managed review timer intent %q has mismatched key or run identity", record.Key)
	}
	intent := &domain.ManagedReviewTimerIntent{Key: record.Key, State: binding.State, RunID: binding.RunID, TaskID: binding.TaskID,
		CommissionID: binding.CommissionID, ReservationKey: binding.ReservationKey,
		WebConsoleSessionID: binding.WebConsoleSessionID, OwnerGeneration: binding.OwnerGeneration,
		ThreadID: binding.ThreadID, TurnID: binding.TurnID, CallID: binding.CallID,
		ActiveGoalObjective: binding.ActiveGoalObjective,
		RegisteredAt:        record.CreatedAt, Settlement: binding.Settlement, Schedule: binding.Schedule,
		TimerState: binding.TimerState, TimerReason: binding.TimerReason, TimerSubjects: binding.TimerSubjects,
		ParkKey: binding.ParkKey, ParkDeadline: binding.ParkDeadline, ParkReceipt: binding.ParkReceipt}
	if intent.State == domain.ManagedReviewTimerIntentAwaitingSettlement && (record.Status != domain.IdempotencyStatusPending || binding.Settlement != nil || binding.ActiveGoalObjective != "") {
		return nil, fmt.Errorf("managed review timer intent %q has inconsistent pending state", record.Key)
	}
	if intent.State == domain.ManagedReviewTimerIntentActiveCall && (record.Status != domain.IdempotencyStatusComplete || binding.Settlement != nil || strings.TrimSpace(binding.ActiveGoalObjective) == "") {
		return nil, fmt.Errorf("managed review timer intent %q has inconsistent active call state", record.Key)
	}
	if intent.State == domain.ManagedReviewTimerIntentSettled || intent.State == domain.ManagedReviewTimerIntentScheduleRetained || intent.State == domain.ManagedReviewTimerIntentParkConfirmed {
		validSettlement := binding.Settlement != nil && validateManagedReviewTurnSettlement(*binding.Settlement) == nil &&
			binding.Settlement.OwnerGeneration == intent.OwnerGeneration && binding.Settlement.ThreadID == intent.ThreadID && binding.Settlement.TurnID == intent.TurnID
		validActiveCall := strings.TrimSpace(binding.ActiveGoalObjective) != ""
		if record.Status != domain.IdempotencyStatusComplete || validSettlement == validActiveCall || intent.State == domain.ManagedReviewTimerIntentSettled && !validSettlement ||
			intent.State != domain.ManagedReviewTimerIntentSettled && !validSettlement && !validActiveCall {
			return nil, fmt.Errorf("managed review timer intent %q has inconsistent settlement state", record.Key)
		}
		if intent.State == domain.ManagedReviewTimerIntentSettled && (binding.Schedule != nil || binding.TimerState != "" || binding.ParkReceipt != nil) {
			return nil, fmt.Errorf("managed review timer intent %q has premature schedule fields", record.Key)
		}
		if intent.State != domain.ManagedReviewTimerIntentSettled {
			if binding.Schedule == nil || binding.Schedule.CommissionID != intent.CommissionID || binding.TimerState == "" {
				return nil, fmt.Errorf("managed review timer intent %q has inconsistent retained schedule", record.Key)
			}
			if binding.TimerState == "ready" {
				parsed, parseErr := time.Parse(time.RFC3339Nano, binding.ParkKey)
				if !binding.Schedule.Known || binding.Schedule.Deadline.IsZero() || len(binding.TimerSubjects) == 0 || parseErr != nil || !parsed.UTC().Equal(binding.Schedule.Deadline.UTC()) || binding.ParkKey == "" || binding.ParkDeadline == nil || !binding.ParkDeadline.After(binding.Schedule.Deadline) || binding.ParkReceipt != nil && intent.State != domain.ManagedReviewTimerIntentParkConfirmed {
					return nil, fmt.Errorf("managed review timer intent %q has incomplete exact park plan", record.Key)
				}
			} else if binding.ParkKey != "" || binding.ParkDeadline != nil {
				return nil, fmt.Errorf("managed review timer intent %q has park plan for a non-actionable schedule", record.Key)
			}
		}
		if intent.State == domain.ManagedReviewTimerIntentParkConfirmed {
			if binding.TimerState != "ready" || binding.ParkReceipt == nil || binding.ParkReceipt.Producer != "review-timer" || binding.ParkReceipt.Key != binding.ParkKey || binding.ParkDeadline == nil || !binding.ParkReceipt.Deadline.Equal(*binding.ParkDeadline) {
				return nil, fmt.Errorf("managed review timer intent %q has inconsistent park confirmation", record.Key)
			}
		} else if binding.ParkReceipt != nil {
			return nil, fmt.Errorf("managed review timer intent %q has premature park confirmation", record.Key)
		}
	} else if intent.State != domain.ManagedReviewTimerIntentAwaitingSettlement && intent.State != domain.ManagedReviewTimerIntentActiveCall {
		return nil, fmt.Errorf("managed review timer intent %q has an unknown state", record.Key)
	}
	if intent.State == domain.ManagedReviewTimerIntentAwaitingSettlement {
		if _, err := managedReviewTimerIntentBindingFor(intent); err != nil {
			return nil, fmt.Errorf("managed review timer intent %q has invalid coordinates: %w", record.Key, err)
		}
	} else if _, err := managedReviewTimerIntentBindingFor(&domain.ManagedReviewTimerIntent{
		State: domain.ManagedReviewTimerIntentAwaitingSettlement, RunID: intent.RunID, TaskID: intent.TaskID,
		CommissionID: intent.CommissionID, ReservationKey: intent.ReservationKey,
		WebConsoleSessionID: intent.WebConsoleSessionID, OwnerGeneration: intent.OwnerGeneration,
		ThreadID: intent.ThreadID, TurnID: intent.TurnID, CallID: intent.CallID,
	}); err != nil {
		return nil, fmt.Errorf("managed review timer intent %q has invalid coordinates: %w", record.Key, err)
	}
	return intent, nil
}

func validateManagedReviewTurnSettlement(settlement domain.ManagedReviewTurnSettlement) error {
	if !managedReviewTimerCoordinate(settlement.OwnerGeneration) || !managedReviewTimerCoordinate(settlement.ThreadID) || !managedReviewTimerCoordinate(settlement.TurnID) ||
		settlement.TurnStatus != "completed" || settlement.ThreadStatus != "idle" || strings.TrimSpace(settlement.GoalObjective) == "" ||
		settlement.GoalStatus != "paused" || settlement.ObservedAt.IsZero() || settlement.ObservedAt.After(time.Now().Add(time.Minute)) {
		return fmt.Errorf("native managed review settlement receipt is incomplete or invalid")
	}
	return nil
}
