// This file checks persisted Research Desk dispatch ownership at launch boundaries.
package orchestration

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"agent-manager/internal/domain"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/scopecatalog"
)

// hasReservedResearchReviewProfile selects the fixed Web Console tool profile
// only from the persisted private dispatch lineage immediately before launch.
func (o *Orchestrator) hasReservedResearchReviewProfile(ctx context.Context, runID uuid.UUID) bool {
	if o == nil || o.runs == nil || o.profiles == nil || runID == uuid.Nil {
		return false
	}
	reservations, ok := o.idempotency.(repository.ResearchDispatchReservationRepository)
	if !ok {
		return false
	}
	run, err := o.runs.Get(ctx, runID)
	if err != nil || run == nil || run.ID != runID || !run.IsStoppable() || run.TaskID == uuid.Nil || run.AgentProfileID == nil ||
		run.ResolvedConfig == nil || run.ResolvedConfig.RunnerType != domain.RunnerTypeCodex ||
		run.ResolvedConfig.NetworkAccess.Effective() != domain.NetworkAccessNone ||
		run.ExecutionMode.Normalized() != domain.ExecutionModeInteractive || run.OwnerExpiresAt == nil ||
		!run.OwnerExpiresAt.After(o.now()) || !slices.Contains(run.OwnerScopes, researchDispatchScope) ||
		run.ResolvedConfig.Admission == nil || run.ResolvedConfig.Admission.CreateCaller == nil {
		return false
	}
	caller := run.ResolvedConfig.Admission.CreateCaller
	if caller.Kind != researchDispatchCallerKind || caller.Subject == "" || caller.Subject != run.OwnerSubject {
		return false
	}
	record, err := reservations.GetResearchDispatchByTaskID(ctx, run.TaskID)
	if err != nil || record == nil || record.EntityID == nil || *record.EntityID != run.TaskID {
		return false
	}
	var binding struct {
		ResearchDispatchRequest
		OwnerSubject string
		ProfileID    uuid.UUID
	}
	if json.Unmarshal(record.Response, &binding) != nil || binding.CommissionID == "" ||
		record.Key != repository.ResearchDispatchReservationPrefix+binding.CommissionID ||
		binding.OwnerSubject != caller.Subject || binding.ProfileID == uuid.Nil || binding.ProfileID != *run.AgentProfileID {
		return false
	}
	profile, err := o.profiles.Get(ctx, binding.ProfileID)
	return err == nil && profile != nil && profile.ID == binding.ProfileID && profile.OwnerScenario == "research-desk" &&
		slices.Contains(profile.IdentityScopeCeiling(), researchDispatchScope)
}

// PersistManagedReviewCreateFingerprint binds the exact deterministic Web
// Console Create request to the already-reserved active managed run. It is
// called before Web Console receives the Create request, so its admission read
// can compare against durable owner state.
func (o *Orchestrator) PersistManagedReviewCreateFingerprint(ctx context.Context, runID uuid.UUID, webConsoleSessionID, fingerprint string) error {
	if o == nil || o.runs == nil || runID == uuid.Nil || strings.TrimSpace(webConsoleSessionID) == "" ||
		len(fingerprint) != 64 || strings.ToLower(fingerprint) != fingerprint {
		return errors.New("managed review Create fingerprint binding is invalid")
	}
	if _, err := hex.DecodeString(fingerprint); err != nil {
		return errors.New("managed review Create fingerprint is invalid")
	}
	run, err := o.runs.Get(ctx, runID)
	if err != nil || run == nil || run.ID != runID || run.WebConsoleSessionID != webConsoleSessionID ||
		!managedReviewRunActive(run) || run.ResolvedConfig == nil || run.ResolvedConfig.Admission == nil ||
		run.ResolvedConfig.Admission.CreateCaller == nil || run.ResolvedConfig.Admission.CreateCaller.Kind != researchDispatchCallerKind ||
		!o.hasReservedResearchReviewProfile(ctx, runID) {
		return errors.New("managed review run is no longer admitted")
	}
	admission := run.ResolvedConfig.Admission
	if admission.ManagedReviewCreateFingerprint != "" {
		if admission.ManagedReviewCreateFingerprint != fingerprint {
			return errors.New("managed review Create fingerprint is immutable")
		}
		return nil
	}
	admission.ManagedReviewCreateFingerprint = fingerprint
	run.UpdatedAt = o.now().UTC()
	if err := o.runs.Update(ctx, run); err != nil {
		return fmt.Errorf("persist managed review Create fingerprint: %w", err)
	}
	return nil
}

// AdmitManagedReviewCreate is a read-only exact lookup used by Web Console
// before it exposes the fixed registration tool. Both the private Research
// Desk dispatch lineage and the immutable request digest must match one active
// run bound to the supplied Web Console session.
func (o *Orchestrator) AdmitManagedReviewCreate(ctx context.Context, webConsoleSessionID, fingerprint, priorOwner, threadID string) error {
	webConsoleSessionID = strings.TrimSpace(webConsoleSessionID)
	if o == nil || o.runs == nil || webConsoleSessionID == "" || fingerprint == "" ||
		(strings.TrimSpace(priorOwner) == "") != (strings.TrimSpace(threadID) == "") {
		return errors.New("managed review admission requires exact session, fingerprint and paired recovery coordinates")
	}
	if priorOwner != "" || threadID != "" {
		return errors.New("managed review recovery admission requires the unimplemented fresh child identity handoff")
	}
	runs, err := o.runs.ListByWebConsoleSessionIDs(ctx, []string{webConsoleSessionID})
	if err != nil {
		return fmt.Errorf("read managed review session owner: %w", err)
	}
	if len(runs) != 1 || runs[0] == nil {
		return fmt.Errorf("managed review session resolved %d run candidates", len(runs))
	}
	run, err := o.runs.Get(ctx, runs[0].ID)
	if err != nil || run == nil || run.ID != runs[0].ID || run.WebConsoleSessionID != webConsoleSessionID ||
		!managedReviewRunActive(run) || run.ResolvedConfig == nil || run.ResolvedConfig.Admission == nil ||
		run.ResolvedConfig.Admission.ManagedReviewCreateFingerprint != fingerprint ||
		!o.hasReservedResearchReviewProfile(ctx, run.ID) {
		return errors.New("managed review admission did not match an active reserved Research Desk run")
	}
	return nil
}

func managedReviewRunActive(run *domain.Run) bool {
	return run != nil && (run.Status == domain.RunStatusStarting || run.Status == domain.RunStatusRunning || run.Status == domain.RunStatusParked)
}

// ResolveManagedResearchRunByWebConsoleThread resolves the unique durable
// managed Research run for a Web Console session and Codex thread. The selector
// intentionally has no run ID: session ownership, thread ownership, persisted
// caller/scope provenance, and the retained reservation jointly identify it.
func (o *Orchestrator) ResolveManagedResearchRunByWebConsoleThread(ctx context.Context, webConsoleSessionID, threadID string) (*domain.Run, error) {
	run, _, err := o.resolveManagedResearchRunAndReservation(ctx, webConsoleSessionID, threadID)
	return run, err
}

func (o *Orchestrator) resolveManagedResearchRunAndReservation(ctx context.Context, webConsoleSessionID, threadID string) (*domain.Run, *domain.IdempotencyRecord, error) {
	webConsoleSessionID = strings.TrimSpace(webConsoleSessionID)
	threadID = strings.TrimSpace(threadID)
	if webConsoleSessionID == "" || threadID == "" {
		return nil, nil, errors.New("managed research run lookup requires the exact Web Console session and thread")
	}
	if o == nil || o.runs == nil || o.idempotency == nil {
		return nil, nil, errors.New("managed research run owner storage is unavailable")
	}
	runs, err := o.ListRunsByWebConsoleThread(ctx, webConsoleSessionID, threadID)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve managed research run session binding: %w", err)
	}
	if len(runs) != 1 {
		return nil, nil, fmt.Errorf("managed research run selector resolved %d candidates", len(runs))
	}
	run, err := o.runs.Get(ctx, runs[0].ID)
	if err != nil {
		return nil, nil, fmt.Errorf("reread managed research run owner: %w", err)
	}
	if run == nil {
		return nil, nil, errors.New("managed research run owner disappeared during lookup")
	}
	if !managedResearchRunCandidate(run, webConsoleSessionID, threadID) {
		return nil, nil, errors.New("Web Console session/thread is not owned by a live managed Research Codex run")
	}
	reservations, ok := o.idempotency.(repository.ResearchDispatchReservationRepository)
	if !ok {
		return nil, nil, errors.New("managed research dispatch reservation storage is unavailable")
	}
	record, err := reservations.GetResearchDispatchByTaskID(ctx, run.TaskID)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve managed research reservation: %w", err)
	}
	if record == nil || record.EntityID == nil || *record.EntityID != run.TaskID {
		return nil, nil, errors.New("managed Research run has no matching retained dispatch reservation")
	}
	return run, record, nil
}

// RegisterManagedReviewTimerIntent durably stages Web Console callback
// coordinates. It records no timer result, settlement evidence, park request,
// or executor effect; an owner must later prove settlement before acting.
func (o *Orchestrator) RegisterManagedReviewTimerIntent(ctx context.Context, webConsoleSessionID, ownerGeneration, threadID, turnID, callID string) (*domain.ManagedReviewTimerIntent, bool, error) {
	var empty *domain.ManagedReviewTimerIntent
	ownerGeneration = strings.TrimSpace(ownerGeneration)
	turnID = strings.TrimSpace(turnID)
	callID = strings.TrimSpace(callID)
	if ownerGeneration == "" || len(ownerGeneration) > 256 || turnID == "" || callID == "" || len(turnID) > 256 || len(callID) > 256 {
		return empty, false, errors.New("managed review timer callback requires exact owner generation, turn and call coordinates")
	}
	run, reservation, err := o.resolveManagedResearchRunAndReservation(ctx, webConsoleSessionID, threadID)
	if err != nil {
		return empty, false, err
	}
	reservations, ok := o.idempotency.(repository.ManagedReviewTimerIntentRepository)
	if !ok {
		return empty, false, errors.New("managed review timer intent storage is unavailable")
	}
	commissionID := strings.TrimPrefix(reservation.Key, repository.ResearchDispatchReservationPrefix)
	intent := &domain.ManagedReviewTimerIntent{
		State: domain.ManagedReviewTimerIntentAwaitingSettlement, RunID: run.ID, TaskID: run.TaskID,
		CommissionID: commissionID, ReservationKey: reservation.Key,
		WebConsoleSessionID: run.WebConsoleSessionID, OwnerGeneration: ownerGeneration,
		ThreadID: run.SessionID, TurnID: turnID, CallID: callID,
	}
	return reservations.RegisterManagedReviewTimerIntent(ctx, intent)
}

func managedResearchRunCandidate(run *domain.Run, webConsoleSessionID, threadID string) bool {
	if run == nil || run.ID == uuid.Nil || run.TaskID == uuid.Nil ||
		run.WebConsoleSessionID != webConsoleSessionID || run.SessionID != threadID ||
		run.HarnessKind != string(domain.RunnerTypeCodex) || run.ExecutionMode.Normalized() != domain.ExecutionModeInteractive ||
		(run.Status != domain.RunStatusRunning && run.Status != domain.RunStatusParked) ||
		!scopecatalog.MatchCapability(run.OwnerScopes, researchDispatchScope) ||
		run.ResolvedConfig == nil || run.ResolvedConfig.Admission == nil || run.ResolvedConfig.Admission.CreateCaller == nil {
		return false
	}
	caller := run.ResolvedConfig.Admission.CreateCaller
	return caller.Kind == researchDispatchCallerKind && caller.Subject != "" && caller.Subject == run.OwnerSubject
}
