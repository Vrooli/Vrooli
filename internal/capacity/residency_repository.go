package capacity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

var (
	ErrResidencyTransitionConflict     = errors.New("residency transition revision conflict")
	ErrResidencyTransitionOpen         = errors.New("claim already has an open residency transition")
	ErrResidencyResourceTransitionOpen = errors.New("resource/model has an unresolved residency transition")
	ErrResidencyModelMismatch          = errors.New("residency model identity does not match the transition")
	ErrResidencyActiveWork             = errors.New("residency transition is blocked while owner work is active or protected")
	ErrResidencyReleaseUnverified      = errors.New("residency release lacks verified unload evidence")
)

// ResidencyTransitionRecord is the durable replay view. Revision is an
// optimistic-concurrency token; claim identity is pinned to one captured
// capacity-claim generation for the full transition lifetime.
type ResidencyTransitionRecord struct {
	ClaimID         string              `json:"claim_id"`
	ClaimGeneration int64               `json:"claim_generation"`
	Revision        int64               `json:"revision"`
	Transition      ResidencyTransition `json:"transition"`
}

// ResidencyRepository persists owner transition reports separately from
// request demand. Implementations must preserve incomplete and unknown facts.
type ResidencyTransitionEvent struct {
	EventID    int64                     `json:"event_id"`
	EventKind  string                    `json:"event_kind"`
	RecordedAt time.Time                 `json:"recorded_at"`
	Record     ResidencyTransitionRecord `json:"record"`
}

type ResidencyRepository interface {
	BeginResidencyTransition(ctx context.Context, claimID string, claimGeneration int64, transition ResidencyTransition) (ResidencyTransitionRecord, error)
	CompleteResidencyTransition(ctx context.Context, claimID string, claimGeneration, expectedRevision int64, transition ResidencyTransition) (ResidencyTransitionRecord, error)
	ReconcileResidencyTransition(ctx context.Context, claimID string, claimGeneration, expectedRevision int64, transition ResidencyTransition) (ResidencyTransitionRecord, error)
	RecoverResidencyTransition(ctx context.Context, ownerID, claimID string, claimGeneration, currentClaimGeneration, expectedRevision int64, transition ResidencyTransition) (ResidencyTransitionRecord, error)
	ListResidencyTransitionEvents(ctx context.Context, transitionID string) ([]ResidencyTransitionEvent, error)
	GetResidencyTransition(ctx context.Context, transitionID string) (ResidencyTransitionRecord, error)
	GetLatestResidencyTransitionForClaim(ctx context.Context, claimID string) (ResidencyTransitionRecord, error)
	GetUnresolvedResidencyTransitionForOwner(ctx context.Context, ownerID string) (ResidencyTransitionRecord, error)
	ReleaseClaimAfterResidency(ctx context.Context, ownerID, claimID string, claimGeneration int64, transitionID string, expectedRevision int64, model ModelIdentity) (CapacityClaim, error)
}

// BeginResidencyTransition starts a durable transition under the exact claim
// generation that requested it. Open transitions are unique per claim, and a
// stale/restarted owner cannot begin work against a replaced claim generation.
func (s *SQLiteStore) BeginResidencyTransition(ctx context.Context, claimID string, claimGeneration int64, transition ResidencyTransition) (ResidencyTransitionRecord, error) {
	claimID = strings.TrimSpace(claimID)
	if claimID == "" || claimGeneration <= 0 {
		return ResidencyTransitionRecord{}, fmt.Errorf("%w: claim identity and positive generation are required", ErrInvalidClaim)
	}
	if err := validateResidencyStart(transition); err != nil {
		return ResidencyTransitionRecord{}, err
	}
	record := ResidencyTransitionRecord{ClaimID: claimID, ClaimGeneration: claimGeneration, Revision: 1, Transition: transition}
	payload, err := json.Marshal(record)
	if err != nil {
		return ResidencyTransitionRecord{}, fmt.Errorf("encode residency transition: %w", err)
	}
	err = s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE capacity_claims SET claim_id=claim_id WHERE claim_id=?`, claimID); err != nil {
			return fmt.Errorf("acquire residency claim write authority: %w", err)
		}
		claim, err := getClaimTx(ctx, tx, claimID)
		if err != nil {
			return err
		}
		if claim.Generation != claimGeneration || !IsActiveClaimStatus(claim.Status) {
			return ErrStaleGeneration
		}
		if err := validateClaimResidencyModel(claim, transition.Model); err != nil {
			return err
		}
		if claim.ActivityState == ActivityActive || claim.Protected {
			return ErrResidencyActiveWork
		}
		if err := rejectUnresolvedResourceTransition(ctx, tx, claim, transition, s.now()); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO capacity_residency_transitions
(transition_id, claim_id, claim_generation, revision, state, transition_json, started_at, completed_at)
VALUES (?, ?, ?, 1, 'started', ?, ?, NULL)`, transition.ID, claimID, claimGeneration, string(payload), formatTime(transition.StartedAt))
		if err != nil {
			if isResidencyOpenUniqueConflict(err) {
				return ErrResidencyTransitionOpen
			}
			return fmt.Errorf("persist residency transition start: %w", err)
		}
		return appendResidencyEvent(ctx, tx, "started", record, s.now())
	})
	if err != nil {
		return ResidencyTransitionRecord{}, err
	}
	return record, nil
}

// ReconcileResidencyTransition refreshes only the observed result for a
// completed transition whose release sample aged out. Immutable request/model
// facts remain identical; a new verified sample is required before release.
func (s *SQLiteStore) ReconcileResidencyTransition(ctx context.Context, claimID string, claimGeneration, expectedRevision int64, transition ResidencyTransition) (ResidencyTransitionRecord, error) {
	claimID = strings.TrimSpace(claimID)
	if claimID == "" || claimGeneration <= 0 || expectedRevision <= 0 {
		return ResidencyTransitionRecord{}, fmt.Errorf("claim identity, generation, and positive expected revision are required")
	}
	if transition.CompletedAt == nil || !transition.CompletedAt.After(transition.StartedAt) {
		return ResidencyTransitionRecord{}, fmt.Errorf("residency reconciliation requires a fresh completion time")
	}
	if err := validateResidencyCompletion(transition); err != nil {
		return ResidencyTransitionRecord{}, err
	}
	var record ResidencyTransitionRecord
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var oldPayload, state, startedAt string
		var completedAt sql.NullString
		var revision int64
		if err := tx.QueryRowContext(ctx, `SELECT transition_json, revision, state, started_at, completed_at FROM capacity_residency_transitions WHERE transition_id=? AND claim_id=? AND claim_generation=?`, transition.ID, claimID, claimGeneration).Scan(&oldPayload, &revision, &state, &startedAt, &completedAt); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("read residency transition before reconciliation: %w", err)
		}
		if revision != expectedRevision || state != "completed" {
			return ErrResidencyTransitionConflict
		}
		var old ResidencyTransitionRecord
		if err := json.Unmarshal([]byte(oldPayload), &old); err != nil {
			return fmt.Errorf("decode persisted residency transition: %w", err)
		}
		if old.ClaimID != claimID || old.ClaimGeneration != claimGeneration || old.Revision != revision || old.Transition.ID != transition.ID {
			return fmt.Errorf("persisted residency transition row and payload identity disagree")
		}
		if err := validateResidencyRowTimes(old.Transition, state, startedAt, completedAt); err != nil {
			return err
		}
		if !sameResidencyStart(old.Transition, transition) || (old.Transition.CompletedAt != nil && old.Transition.CompletedAt.After(*transition.CompletedAt)) {
			return fmt.Errorf("residency reconciliation changed immutable transition start facts or moved completion backward")
		}
		claim, err := getClaimTx(ctx, tx, claimID)
		if err != nil {
			return err
		}
		if err := validateClaimResidencyModel(claim, transition.Model); err != nil {
			return err
		}
		if claim.Generation != claimGeneration || !IsActiveClaimStatus(claim.Status) {
			return ErrStaleGeneration
		}
		record = ResidencyTransitionRecord{ClaimID: claimID, ClaimGeneration: claimGeneration, Revision: revision + 1, Transition: transition}
		payload, err := json.Marshal(record)
		if err != nil {
			return fmt.Errorf("encode reconciled residency transition: %w", err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE capacity_residency_transitions SET revision=?, transition_json=?, completed_at=? WHERE transition_id=? AND claim_id=? AND claim_generation=? AND revision=? AND state='completed'`, record.Revision, string(payload), formatTime(*transition.CompletedAt), transition.ID, claimID, claimGeneration, expectedRevision)
		if err != nil {
			return fmt.Errorf("persist reconciled residency transition: %w", err)
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 1 {
			return ErrResidencyTransitionConflict
		}
		return appendResidencyEvent(ctx, tx, "reconciled", record, s.now())
	})
	if err != nil {
		return ResidencyTransitionRecord{}, err
	}
	return record, nil
}

func rejectUnresolvedResourceTransition(ctx context.Context, tx *sql.Tx, claim CapacityClaim, candidate ResidencyTransition, now time.Time) error {
	rows, err := tx.QueryContext(ctx, `SELECT t.transition_id, t.claim_id, t.claim_generation, t.revision, t.state, t.transition_json, t.started_at, t.completed_at, c.status FROM capacity_residency_transitions t JOIN capacity_claims c ON c.claim_id=t.claim_id WHERE c.owner_kind=? AND c.owner_id=? AND c.claim_id<>?`, claim.OwnerKind, claim.OwnerID, claim.ClaimID)
	if err != nil {
		return fmt.Errorf("read resource residency transition history: %w", err)
	}
	defer rows.Close()
	var latest *ResidencyTransitionRecord
	var latestState, latestClaimStatus string
	var ambiguous bool
	for rows.Next() {
		var transitionID, claimID, state, payload, startedAt, claimStatus string
		var claimGeneration, revision int64
		var completedAt sql.NullString
		if err := rows.Scan(&transitionID, &claimID, &claimGeneration, &revision, &state, &payload, &startedAt, &completedAt, &claimStatus); err != nil {
			return err
		}
		var current ResidencyTransitionRecord
		if err := json.Unmarshal([]byte(payload), &current); err != nil {
			return fmt.Errorf("decode resource residency transition history: %w", err)
		}
		if current.Transition.ID != transitionID || current.ClaimID != claimID || current.ClaimGeneration != claimGeneration || current.Revision != revision {
			return fmt.Errorf("persisted resource residency transition row and payload identity disagree")
		}
		if err := validateResidencyRowTimes(current.Transition, state, startedAt, completedAt); err != nil {
			return err
		}
		if latest == nil || current.Transition.StartedAt.After(latest.Transition.StartedAt) {
			copy := current
			latest = &copy
			latestState = state
			latestClaimStatus = claimStatus
			ambiguous = false
		} else if current.Transition.StartedAt.Equal(latest.Transition.StartedAt) && current.Transition.ID != latest.Transition.ID {
			ambiguous = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if latest == nil {
		return nil
	}
	if ambiguous {
		return fmt.Errorf("%w: resource %q has multiple transitions at %s", ErrResidencyResourceTransitionOpen, claim.OwnerID, latest.Transition.StartedAt.UTC().Format(time.RFC3339Nano))
	}
	if latestState == "started" {
		return fmt.Errorf("%w: transition %q for resource %q is still started on claim %q", ErrResidencyResourceTransitionOpen, latest.Transition.ID, claim.OwnerID, latest.ClaimID)
	}
	if !IsActiveClaimStatus(latestClaimStatus) {
		// The old exact claim is terminal. Its completion receipt may be too old
		// to prove today's placement, but a newly admitted claim supplies a fresh
		// measured pre-transition baseline. That new owner sample is the recovery
		// boundary; stale history must not permanently lock this resource.
		if latestState != "completed" || latest.Transition.CompletedAt == nil {
			return fmt.Errorf("%w: terminal claim %q has transition %q in state %q without a completion receipt", ErrResidencyResourceTransitionOpen, latest.ClaimID, latest.Transition.ID, latestState)
		}
		if !freshResidencyBaseline(candidate, *latest.Transition.CompletedAt, now) {
			return fmt.Errorf("%w: terminal claim %q transition %q completed at %s but new claim %q lacks a measured post-completion pre-transition baseline (source=%q verified=%t observed_at=%s started_at=%s now=%s)", ErrResidencyResourceTransitionOpen, latest.ClaimID, latest.Transition.ID, latest.Transition.CompletedAt.UTC().Format(time.RFC3339Nano), claim.ClaimID, candidate.PreFootprint.Source, candidate.PreFootprint.Verified, candidate.PreFootprint.ObservedAt.UTC().Format(time.RFC3339Nano), candidate.StartedAt.UTC().Format(time.RFC3339Nano), now.UTC().Format(time.RFC3339Nano))
		}
		return nil
	}
	if !latest.Transition.hasFreshVerifiedObservation(now) {
		return fmt.Errorf("%w: active claim %q transition %q lacks a fresh verified observation", ErrResidencyResourceTransitionOpen, latest.ClaimID, latest.Transition.ID)
	}
	if latest.Transition.Desired.Backend == ResidencyBackendUnloaded && latest.Transition.Observed.Known && latest.Transition.Observed.Backend == ResidencyBackendUnloaded {
		if IsActiveClaimStatus(latestClaimStatus) || !latest.Transition.verifiedUnloadAt(now) {
			return fmt.Errorf("%w: transition %q reports unloaded while claim %q remains %q or release evidence is stale", ErrResidencyResourceTransitionOpen, latest.Transition.ID, latest.ClaimID, latestClaimStatus)
		}
	} else if !latest.Transition.Observed.Known {
		return fmt.Errorf("%w: transition %q for active claim %q has unknown observed placement", ErrResidencyResourceTransitionOpen, latest.Transition.ID, latest.ClaimID)
	}
	return nil
}

func freshResidencyBaseline(transition ResidencyTransition, previousCompletedAt, now time.Time) bool {
	footprint := transition.PreFootprint
	if !footprint.Verified || footprint.Source != FootprintSourceMeasured || footprint.Bytes < 0 || footprint.ObservedAt.IsZero() {
		return false
	}
	if !footprint.ObservedAt.After(previousCompletedAt) || footprint.ObservedAt.After(transition.StartedAt) || footprint.ObservedAt.After(now) {
		return false
	}
	return transition.StartedAt.Sub(footprint.ObservedAt) <= maxResidencyFootprintAge && now.Sub(footprint.ObservedAt) <= maxResidencyFootprintAge
}

// CompleteResidencyTransition records the owner's result with a revision CAS.
// Identity, desired placement, reason and pre-transition evidence are immutable
// across the start/completion boundary; the observation can remain unknown.
func (s *SQLiteStore) CompleteResidencyTransition(ctx context.Context, claimID string, claimGeneration, expectedRevision int64, transition ResidencyTransition) (ResidencyTransitionRecord, error) {
	claimID = strings.TrimSpace(claimID)
	if claimID == "" || claimGeneration <= 0 || expectedRevision <= 0 {
		return ResidencyTransitionRecord{}, fmt.Errorf("claim identity, generation, and positive expected revision are required")
	}
	if transition.ID == "" || transition.CompletedAt == nil || !transition.CompletedAt.After(transition.StartedAt) {
		return ResidencyTransitionRecord{}, fmt.Errorf("residency completion requires an ID and completion time after start")
	}
	var record ResidencyTransitionRecord
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var oldPayload, startedAt string
		var completedAt sql.NullString
		var revision int64
		var state string
		err := tx.QueryRowContext(ctx, `SELECT transition_json, revision, state, started_at, completed_at FROM capacity_residency_transitions WHERE transition_id=? AND claim_id=? AND claim_generation=?`, transition.ID, claimID, claimGeneration).Scan(&oldPayload, &revision, &state, &startedAt, &completedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read residency transition before completion: %w", err)
		}
		if revision != expectedRevision || state != "started" {
			return ErrResidencyTransitionConflict
		}
		var old ResidencyTransitionRecord
		if err := json.Unmarshal([]byte(oldPayload), &old); err != nil {
			return fmt.Errorf("decode persisted residency transition: %w", err)
		}
		if old.ClaimID != claimID || old.ClaimGeneration != claimGeneration || old.Revision != revision || old.Transition.ID != transition.ID {
			return fmt.Errorf("persisted residency transition row and payload identity disagree")
		}
		if err := validateResidencyRowTimes(old.Transition, state, startedAt, completedAt); err != nil {
			return err
		}
		if !sameResidencyStart(old.Transition, transition) {
			return fmt.Errorf("residency completion changed immutable transition start facts")
		}
		if err := validateResidencyCompletion(transition); err != nil {
			return err
		}
		claim, err := getClaimTx(ctx, tx, claimID)
		if err != nil {
			return err
		}
		if err := validateClaimResidencyModel(claim, transition.Model); err != nil {
			return err
		}
		if claim.Generation != claimGeneration || !IsActiveClaimStatus(claim.Status) {
			return ErrStaleGeneration
		}
		record = ResidencyTransitionRecord{ClaimID: claimID, ClaimGeneration: claimGeneration, Revision: revision + 1, Transition: transition}
		payload, err := json.Marshal(record)
		if err != nil {
			return fmt.Errorf("encode completed residency transition: %w", err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE capacity_residency_transitions
SET revision=?, state='completed', transition_json=?, completed_at=?
WHERE transition_id=? AND claim_id=? AND claim_generation=? AND revision=? AND state='started'`,
			record.Revision, string(payload), formatTime(*transition.CompletedAt), transition.ID, claimID, claimGeneration, expectedRevision)
		if err != nil {
			return fmt.Errorf("persist residency transition completion: %w", err)
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 1 {
			return ErrResidencyTransitionConflict
		}
		return appendResidencyEvent(ctx, tx, "completed", record, s.now())
	})
	if err != nil {
		return ResidencyTransitionRecord{}, err
	}
	return record, nil
}

func validateResidencyStart(transition ResidencyTransition) error {
	if transition.ID == "" || !transition.Model.Complete() || transition.Reason == "" || transition.StartedAt.IsZero() {
		return fmt.Errorf("residency transition requires ID, complete model identity, reason, and start time")
	}
	if transition.CompletedAt != nil {
		return fmt.Errorf("new residency transition cannot already be completed")
	}
	if !transition.Desired.Known || !validResidencyBackend(transition.Desired.Backend) {
		return fmt.Errorf("residency transition requires a known, supported desired backend")
	}
	if transition.PreFootprint.Bytes < 0 || transition.Footprint.Bytes < 0 {
		return fmt.Errorf("residency footprint bytes cannot be negative")
	}
	return nil
}

func validateClaimResidencyModel(claim CapacityClaim, model ModelIdentity) error {
	if !model.Complete() || claim.DegradeProfile == nil || !claim.DegradeProfile.Model.Complete() || claim.DegradeProfile.Model != model {
		return fmt.Errorf("%w: transition model must match the complete model identity bound to the resource claim", ErrResidencyModelMismatch)
	}
	return nil
}

func validateResidencyCompletion(transition ResidencyTransition) error {
	if transition.CompletedAt == nil || !transition.CompletedAt.After(transition.StartedAt) {
		return fmt.Errorf("residency completion time must follow start time")
	}
	if transition.Observed.Known && !validResidencyBackend(transition.Observed.Backend) {
		return fmt.Errorf("residency observation has an unsupported known backend")
	}
	if transition.Footprint.Bytes < 0 {
		return fmt.Errorf("residency footprint bytes cannot be negative")
	}
	return nil
}

func sameResidencyStart(a, b ResidencyTransition) bool {
	a.CompletedAt, b.CompletedAt = nil, nil
	a.Observed, b.Observed = ResidencyPlacement{}, ResidencyPlacement{}
	a.Footprint, b.Footprint = ResidencyFootprint{}, ResidencyFootprint{}
	a.EffectsVerified, b.EffectsVerified = false, false
	return reflect.DeepEqual(a, b)
}

func isResidencyOpenUniqueConflict(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "idx_capacity_residency_one_open_per_claim") || strings.Contains(message, "unique constraint failed: capacity_residency_transitions.claim_id")
}

var _ ResidencyRepository = (*SQLiteStore)(nil)
