package review

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"personal-planner/internal/workspace"
)

func (s Learning) beginWrite(ctx context.Context) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	// A curation edit or settings acceptance must reread its evidence
	// against the same workspace snapshot that it changes.
	if _, err := tx.ExecContext(ctx, `UPDATE review_learning_evidence SET revision=revision WHERE 0`); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (s Learning) RecordEvidence(ctx context.Context, in LearningEvidenceInput) (LearningEvidence, error) {
	in.WorkItemID, in.ActualID, in.Cohort = strings.TrimSpace(in.WorkItemID), strings.TrimSpace(in.ActualID), strings.TrimSpace(in.Cohort)
	if in.WorkItemID == "" || len([]rune(in.Cohort)) > 80 || in.ExpectedEvidenceRevision < 0 {
		return LearningEvidence{}, ErrLearningInput{"provide a work item, a valid curation revision, and a group no longer than 80 characters"}
	}
	if !in.ChangedScope && (in.Cohort == "" || in.ActualID == "" || in.ExpectedActualRevision < 1) {
		return LearningEvidence{}, ErrLearningInput{"comparable evidence requires a group and the reviewed actual revision"}
	}
	if in.ChangedScope {
		in.ActualID, in.ExpectedActualRevision = "", 0
	}
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return LearningEvidence{}, err
	}
	defer tx.Rollback()
	if _, err := workspace.InspectPlanningProfile(ctx, tx); err != nil {
		return LearningEvidence{}, err
	}
	e := LearningEvidence{WorkItemID: in.WorkItemID, ActualID: in.ActualID, Cohort: in.Cohort, ChangedScope: in.ChangedScope, ActualRevision: in.ExpectedActualRevision}
	var status string
	err = tx.QueryRowContext(ctx, `SELECT title,original_estimate_minutes,status FROM work_items WHERE id=?`, e.WorkItemID).Scan(&e.Title, &e.OriginalMinutes, &status)
	if errors.Is(err, sql.ErrNoRows) || err == nil && status != "complete" {
		return LearningEvidence{}, ErrLearningInput{"learning evidence requires completed work in this workspace"}
	}
	if err != nil {
		return LearningEvidence{}, err
	}
	if !e.ChangedScope {
		var actualRevision int64
		err = tx.QueryRowContext(ctx, `SELECT local_date,reported_minutes,revision FROM focus_effective_manual_actuals WHERE id=? AND work_item_id=?`,
			e.ActualID, e.WorkItemID).Scan(&e.LocalDate, &e.ActualMinutes, &actualRevision)
		if errors.Is(err, sql.ErrNoRows) || err == nil && e.ActualMinutes <= 0 {
			return LearningEvidence{}, ErrLearningInput{"the selected positive actual is unavailable at that revision for this work item"}
		}
		if err != nil {
			return LearningEvidence{}, err
		}
		if actualRevision != in.ExpectedActualRevision {
			return LearningEvidence{}, ErrLearningConflict{"the selected actual changed; review its current version"}
		}
	}
	var prior LearningEvidence
	err = tx.QueryRowContext(ctx, `SELECT actual_id,actual_revision,cohort,changed_scope,revision FROM review_learning_evidence WHERE work_item_id=?`, e.WorkItemID).
		Scan(&prior.ActualID, &prior.ActualRevision, &prior.Cohort, &prior.ChangedScope, &prior.Revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return LearningEvidence{}, err
	}
	if err == nil && prior.ActualID == e.ActualID && prior.ActualRevision == e.ActualRevision && prior.Cohort == e.Cohort && prior.ChangedScope == e.ChangedScope {
		e.Revision = prior.Revision
		return e, nil
	}
	if prior.Revision != in.ExpectedEvidenceRevision {
		return LearningEvidence{}, ErrLearningConflict{"the evidence changed; review the current confirmation before editing"}
	}
	e.Revision = prior.Revision + 1
	if _, err := tx.ExecContext(ctx, `INSERT INTO review_learning_evidence(work_item_id,actual_id,actual_revision,cohort,changed_scope,revision)
		VALUES(?,?,?,?,?,?) ON CONFLICT(work_item_id) DO UPDATE SET actual_id=excluded.actual_id,actual_revision=excluded.actual_revision,
		cohort=excluded.cohort,changed_scope=excluded.changed_scope,revision=excluded.revision`,
		e.WorkItemID, e.ActualID, e.ActualRevision, e.Cohort, e.ChangedScope, e.Revision); err != nil {
		return LearningEvidence{}, err
	}
	return e, tx.Commit()
}

func (s Learning) Decide(ctx context.Context, in LearningDecisionInput) (LearningDecision, error) {
	days, err := windowDays(in.WindowDays)
	if err != nil {
		return LearningDecision{}, err
	}
	in.WindowDays = days
	in.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
	if in.OfferID == "" || in.IdempotencyKey == "" || in.ExpectedProfileRevision < 1 || (in.Choice != "accept" && in.Choice != "dismiss") {
		return LearningDecision{}, ErrLearningInput{"provide an offer, profile revision, accept or dismiss, and a retry key"}
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return LearningDecision{}, err
	}
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return LearningDecision{}, err
	}
	defer tx.Rollback()
	var previous, response string
	err = tx.QueryRowContext(ctx, `SELECT request_json,response_json FROM review_learning_decision_receipts WHERE idempotency_key=?`, in.IdempotencyKey).Scan(&previous, &response)
	if err == nil {
		if previous != string(payload) {
			return LearningDecision{}, ErrLearningConflict{"the decision key already has a different request"}
		}
		var receipt LearningDecision
		if err := json.Unmarshal([]byte(response), &receipt); err != nil {
			return LearningDecision{}, err
		}
		if !ValidLearnedReserveIncrease(int64(receipt.PreviousReserve), int64(receipt.OfferedReserve)) {
			return LearningDecision{}, errors.New("stored learning decision has invalid reserve minutes")
		}
		return receipt, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return LearningDecision{}, err
	}
	report, err := s.report(ctx, tx, days)
	if err != nil {
		return LearningDecision{}, err
	}
	offer := report.Offer
	if offer == nil || offer.ID != in.OfferID || offer.ProfileRevision != in.ExpectedProfileRevision {
		return LearningDecision{}, ErrLearningConflict{"the evidence or planning settings changed; reload the current review"}
	}
	result := LearningDecision{OfferID: offer.ID, Choice: in.Choice, Cohort: offer.Cohort, PreviousReserve: offer.PreviousReserve,
		OfferedReserve: offer.OfferedReserve, ProfileRevision: offer.ProfileRevision, DecidedAt: s.clock.Now().Unix()}
	if in.Choice == "accept" {
		updated, err := workspace.ApplyLearnedReserve(ctx, tx, s.clock, offer.ProfileRevision, int(offer.OfferedReserve))
		if err != nil {
			return LearningDecision{}, err
		}
		result.ProfileRevision = updated.Revision
		if _, err := tx.ExecContext(ctx, `UPDATE calendar_schedule_state SET revision=revision+1 WHERE id='default'`); err != nil {
			return LearningDecision{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO review_learning_decisions(offer_id,evidence_key,cohort,choice,previous_reserve,offered_reserve,profile_revision,sample_count,covered_days,decided_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, result.OfferID, offer.EvidenceKey, result.Cohort, result.Choice, result.PreviousReserve, result.OfferedReserve,
		result.ProfileRevision, offer.SampleCount, len(offer.CoveredDates), result.DecidedAt); err != nil {
		return LearningDecision{}, err
	}
	data, err := json.Marshal(result)
	if err != nil {
		return LearningDecision{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO review_learning_decision_receipts(idempotency_key,request_json,response_json) VALUES(?,?,?)`,
		in.IdempotencyKey, string(payload), string(data)); err != nil {
		return LearningDecision{}, err
	}
	return result, tx.Commit()
}
