// This file reserves and recovers approved Research Desk dispatches.
package orchestration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
)

// One retry stays bounded by the request deadline even when SQLite's busy
// timeout is already doing its own wait.
const researchDispatchReservationAttempts = 2

// ReserveResearchDispatch rechecks the Desk on every call, then persists the
// approved inputs and one task identity before any task or runner effects.
// Recovery returns a reservation, not proof that a task, run or goal exists.
func (o *Orchestrator) ReserveResearchDispatch(ctx context.Context, cfg ResearchDispatchConfig, request ResearchDispatchRequest, approver ResearchDispatchApprover) (ResearchDispatchPlan, error) {
	var empty ResearchDispatchPlan
	store, ok := o.idempotency.(repository.ResearchDispatchReservationRepository)
	if !ok || o.profiles == nil {
		return empty, errors.New("managed research dispatch reservation storage is unavailable")
	}
	plan, err := cfg.Prepare(ctx, request, approver, o.now)
	if err != nil {
		return empty, err
	}
	profile, err := o.profiles.GetByKey(ctx, cfg.ProfileKey)
	if err != nil {
		return empty, fmt.Errorf("resolve fixed research manager profile: %w", err)
	}
	if profile == nil || profile.ID == uuid.Nil || profile.OwnerScenario != "research-desk" ||
		!slices.Contains(profile.IdentityScopeCeiling(), researchDispatchScope) {
		return empty, errors.New("fixed research manager profile is unavailable")
	}
	plan.Run.AgentProfileID = &profile.ID
	binding, err := researchDispatchBinding(plan, profile)
	if err != nil {
		return empty, err
	}
	approval := plan.Approval
	checked := o.now()
	if checked.Sub(approval.CheckedAt) > researchApprovalMaxAge || !approval.ExpiresAt.After(checked) {
		return empty, errors.New("managed research dispatch approval expired before reservation")
	}
	taskID := uuid.New()
	var record *domain.IdempotencyRecord
	for attempt := range researchDispatchReservationAttempts {
		record, _, err = store.ReserveResearchDispatch(ctx,
			repository.ResearchDispatchReservationPrefix+request.CommissionID, taskID, binding, approval.CheckedAt)
		if err == nil || !isTransientReservationError(err) || attempt == researchDispatchReservationAttempts-1 {
			break
		}
		delay := 20 * time.Millisecond << attempt
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return empty, ctx.Err()
		case <-timer.C:
		}
	}
	if err != nil {
		return empty, err
	}
	if record == nil || record.EntityID == nil || *record.EntityID == uuid.Nil || record.CreatedAt.IsZero() {
		return empty, errors.New("managed research dispatch reservation has incomplete task identity or acceptance time")
	}
	plan.Task.ID = *record.EntityID
	plan.Run.TaskID = plan.Task.ID
	plan.AcceptedAt = record.CreatedAt
	if request.Runner == "opencode" {
		deadline := plan.AcceptedAt.Add(time.Duration(approval.AllowanceHours) * time.Hour)
		plan.Run.researchDeadline = &deadline
	}
	return plan, nil
}

func isTransientReservationError(err error) bool {
	var databaseErr *domain.DatabaseError
	return errors.As(err, &databaseErr) && databaseErr.IsTransient
}

// Bind both authority and effect inputs. Volatile recheck timestamps may change
// on retry. The packet, owner, launch inputs and reviewed profile may not.
func researchDispatchBinding(plan ResearchDispatchPlan, profile *domain.AgentProfile) ([]byte, error) {
	input, err := json.Marshal(struct {
		Task           domain.Task
		Run            CreateRunRequest
		Profile        *domain.AgentProfile
		AllowanceHours int `json:",omitempty"`
	}{plan.Task, plan.Run, profile, plan.Approval.AllowanceHours})
	if err != nil {
		return nil, fmt.Errorf("encode managed research dispatch inputs: %w", err)
	}
	approval := plan.Approval
	return json.Marshal(struct {
		ResearchDispatchRequest
		Source       identity.AuthSource
		ActorKind    identity.ActorKind
		ActorID      string
		OwnerSubject string
		GrantID      string
		ProfileID    uuid.UUID
		InputDigest  string
	}{approval.ResearchDispatchRequest, approval.Source, approval.ActorKind, approval.ActorID, approval.OwnerSubject,
		approval.GrantID, profile.ID, fmt.Sprintf("%x", sha256.Sum256(input))})
}
