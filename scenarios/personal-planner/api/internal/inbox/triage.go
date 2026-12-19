package inbox

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"personal-planner/internal/calendar"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/sourceintake"
	"personal-planner/internal/work"
)

const (
	// Portfolio rarely publishes effort; the design's default for a new task.
	defaultPortfolioEstimateMinutes = 30
	// Source requests are placed on the quarter hour, like the slot pickers.
	sourceSlotStepMinutes = 15
	maxKeyBytes           = 100

	decisionConverted = "converted"
	decisionDropped   = "dropped"
)

// record is one stored triage command: its receipt and its inverse.
type record struct {
	Token, Key, Digest   string
	Ref                  Ref
	Action               Action
	WorkItemID, WorkUndo string
	AllocationID         string
	AllocationRevision   int64
	DecisionSet          bool
	PreviousDecision     string
	DecisionAfter        string
	// Final marks a decision that cannot be undone here; it has no token.
	Final   bool
	Inverse inverse
	Result  TriageResult
}

// inverse is the rest of what undo needs, stored as JSON beside the record.
type inverse struct {
	// Basis is the item version the stored decision answers.
	Basis string `json:"basis,omitempty"`
	// SourceIntentID is the source request whose booking AllocationID is.
	SourceIntentID string           `json:"sourceIntentId,omitempty"`
	Rebook         *rebook          `json:"rebook,omitempty"`
	Estimate       *estimateRestore `json:"estimate,omitempty"`
	Baseline       *baselineRestore `json:"baseline,omitempty"`
	// Move is the applied calendar move proposal.
	Move string `json:"move,omitempty"`
}

func validate(in TriageInput) error {
	switch {
	case in.Ref.ID == "":
		return ErrInvalid{"ref.id", "required"}
	case !slices.Contains(AllKinds, in.Ref.Kind):
		return ErrInvalid{"ref.kind", "choose an Inbox item"}
	case !slices.Contains(AllActions, in.Action):
		return ErrInvalid{"action", "choose one of the item's allowed actions"}
	case in.IdempotencyKey == "" || len(in.IdempotencyKey) > maxKeyBytes || strings.TrimSpace(in.IdempotencyKey) != in.IdempotencyKey:
		return ErrInvalid{"idempotency_key", "use a key of at most 100 bytes without surrounding whitespace"}
	case in.Action == ActionSchedule && in.LocalDate == "":
		return ErrInvalid{"local_date", "choose a day to schedule"}
	case in.Action == ActionGoal && in.GoalID == "":
		return ErrInvalid{"goal_id", "choose a goal"}
	case in.Action == ActionEstimate && in.EstimateMinutes == nil:
		return ErrInvalid{"estimate_minutes", "say how long this takes"}
	case in.EstimateMinutes != nil && (*in.EstimateMinutes < 1 || *in.EstimateMinutes > 1440):
		return ErrInvalid{"estimate_minutes", "must be between 1 and 1440"}
	}
	if in.LocalDate != "" {
		if _, err := time.Parse(time.DateOnly, in.LocalDate); err != nil {
			return ErrInvalid{"local_date", "must be YYYY-MM-DD"}
		}
	}
	return nil
}

func digest(value any) string {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// derivedKey turns an owner key into a bounded identifier for the commands
// the Inbox issues on its behalf.
func derivedKey(prefix, key string) string { return prefix + ":" + digest(key)[:40] }

// Triage records one owner decision on an Inbox item and returns its undo
// token. ownerKey is the verified workspace key that source previews bind to.
func (s *Service) Triage(ctx context.Context, ownerKey string, in TriageInput) (TriageResult, error) {
	if err := validate(in); err != nil {
		return TriageResult{}, err
	}
	rec := record{Key: in.IdempotencyKey, Digest: digest(in), Ref: in.Ref, Action: in.Action}
	if replay, found, err := s.replay(ctx, rec); found || err != nil {
		return replay, err
	}
	now, err := s.work.LocalNow(ctx)
	if err != nil {
		return TriageResult{}, err
	}
	switch in.Ref.Kind {
	case KindWork:
		if !slices.Contains(PlaceActions, in.Action) {
			return TriageResult{}, ErrNotAllowed
		}
		err = s.work.InTx(ctx, func(tx *sql.Tx) error {
			if err := s.triageWork(ctx, tx, in, now, &rec); err != nil {
				return err
			}
			return s.save(ctx, tx, &rec)
		})
	case KindPortfolioAction:
		err = s.triagePortfolio(ctx, in, now, &rec)
	case KindSourceRequest:
		err = s.triageSource(ctx, ownerKey, in, now, &rec)
	case KindOwnerWork:
		err = s.triageOwnerWork(ctx, ownerKey, in, now, &rec)
	case KindReservationReview:
		err = s.triageReview(ctx, in, now, &rec)
	case KindPortfolioChange:
		err = s.triageChange(ctx, in, now, &rec)
	}
	return rec.Result, err
}

func (s *Service) replay(ctx context.Context, rec record) (TriageResult, bool, error) {
	var stored, response string
	err := s.db.QueryRowContext(ctx, `SELECT request_digest,response_json FROM inbox_triage_records WHERE idempotency_key=?`, rec.Key).Scan(&stored, &response)
	if errors.Is(err, sql.ErrNoRows) {
		return TriageResult{}, false, nil
	}
	if err != nil {
		return TriageResult{}, false, err
	}
	if stored != rec.Digest {
		return TriageResult{}, true, ErrKeyConflict
	}
	var out TriageResult
	return out, true, json.Unmarshal([]byte(response), &out)
}

func (s *Service) save(ctx context.Context, tx *sql.Tx, rec *record) error {
	rec.Token = s.newID()
	rec.Result.UndoToken = rec.Token
	undone := ""
	if rec.Final {
		// The receipt still answers retries; there is nothing to undo.
		rec.Result.UndoToken, undone = "", s.clock.Now().UTC().Format(time.RFC3339Nano)
	}
	rec.Result.WorkItemID = rec.WorkItemID
	response, err := json.Marshal(rec.Result)
	if err != nil {
		return err
	}
	inverse, err := json.Marshal(rec.Inverse)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO inbox_triage_records(token,idempotency_key,request_digest,item_kind,item_id,action,
		work_item_id,work_undo_token,allocation_id,allocation_revision,decision_set,previous_decision,decision_after,response_json,inverse_json,created_at,undone_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, rec.Token, rec.Key, rec.Digest, string(rec.Ref.Kind), rec.Ref.ID, string(rec.Action),
		rec.WorkItemID, rec.WorkUndo, rec.AllocationID, rec.AllocationRevision, rec.DecisionSet, rec.PreviousDecision, rec.DecisionAfter, string(response),
		string(inverse), s.clock.Now().UTC().Format(time.RFC3339Nano), undone)
	return err
}

// decide records the owner's decision on an item Planner does not own. Only
// an undecided or Someday item may be decided; the earlier decision is kept
// on the record so undo restores exactly it.
func (s *Service) decide(ctx context.Context, tx *sql.Tx, rec *record, decision, workID string) error {
	previous, err := currentDecision(ctx, tx, rec.Ref, rec.Inverse.Basis)
	if err != nil {
		return err
	}
	if previous != "" && previous != string(ActionSomeday) {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO inbox_decisions(item_kind,item_id,decision,work_item_id,decided_at,basis) VALUES(?,?,?,?,?,?)
		ON CONFLICT(item_kind,item_id) DO UPDATE SET decision=excluded.decision,work_item_id=excluded.work_item_id,decided_at=excluded.decided_at,basis=excluded.basis`,
		string(rec.Ref.Kind), rec.Ref.ID, decision, workID, s.clock.Now().UTC().Format(time.RFC3339Nano), rec.Inverse.Basis); err != nil {
		return err
	}
	rec.DecisionSet, rec.PreviousDecision, rec.DecisionAfter = true, previous, decision
	return nil
}

// currentDecision is the stored decision on ref for this basis. A decision
// on another version of the item no longer counts; deciding replaces it.
func currentDecision(ctx context.Context, tx *sql.Tx, ref Ref, basis string) (string, error) {
	var decision, stored string
	err := tx.QueryRowContext(ctx, `SELECT decision,basis FROM inbox_decisions WHERE item_kind=? AND item_id=?`, string(ref.Kind), ref.ID).Scan(&decision, &stored)
	if errors.Is(err, sql.ErrNoRows) || err == nil && stored != basis {
		return "", nil
	}
	return decision, err
}

type rowQueryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// decisionUnchanged refuses an undo once a later decision replaced this one.
func (s *Service) decisionUnchanged(ctx context.Context, db rowQueryer, rec record) error {
	if !rec.DecisionSet {
		return nil
	}
	var current, basis string
	err := db.QueryRowContext(ctx, `SELECT decision,basis FROM inbox_decisions WHERE item_kind=? AND item_id=?`, string(rec.Ref.Kind), rec.Ref.ID).Scan(&current, &basis)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if current != rec.DecisionAfter || basis != rec.Inverse.Basis {
		return ErrUndoUnavailable
	}
	return nil
}

// restoreDecision puts back the decision a command replaced.
func (s *Service) restoreDecision(ctx context.Context, tx *sql.Tx, rec record) error {
	if rec.PreviousDecision == "" {
		_, err := tx.ExecContext(ctx, `DELETE FROM inbox_decisions WHERE item_kind=? AND item_id=?`, string(rec.Ref.Kind), rec.Ref.ID)
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO inbox_decisions(item_kind,item_id,decision,decided_at,basis) VALUES(?,?,?,?,?)
		ON CONFLICT(item_kind,item_id) DO UPDATE SET decision=excluded.decision,work_item_id='',decided_at=excluded.decided_at,basis=excluded.basis`,
		string(rec.Ref.Kind), rec.Ref.ID, rec.PreviousDecision, s.clock.Now().UTC().Format(time.RFC3339Nano), rec.Inverse.Basis)
	return err
}

func (s *Service) triageWork(ctx context.Context, tx *sql.Tx, in TriageInput, now time.Time, rec *record) error {
	var result work.CommandResult
	var err error
	switch in.Action {
	case ActionToday:
		result, err = s.work.PlaceTx(ctx, tx, in.Ref.ID, 0, work.Placement{LocalDate: now.Format(time.DateOnly)})
	case ActionSchedule:
		result, err = s.work.PlaceTx(ctx, tx, in.Ref.ID, 0, work.Placement{LocalDate: in.LocalDate, StartMinutes: in.StartMinutes})
	case ActionGoal:
		result, err = s.work.FileUnderGoalTx(ctx, tx, in.Ref.ID, 0, in.GoalID)
	case ActionSomeday:
		result, err = s.work.SnoozeTx(ctx, tx, work.SnoozeInput{ID: in.Ref.ID, Someday: true})
	case ActionDrop:
		result, err = s.work.DropTx(ctx, tx, in.Ref.ID, 0)
	}
	if err != nil {
		return err
	}
	rec.WorkItemID, rec.WorkUndo = result.Item.ID, result.UndoToken
	if len(result.Reservations) > 0 {
		rec.Result.Reservation = &result.Reservations[0]
	}
	return nil
}

func (s *Service) triagePortfolio(ctx context.Context, in TriageInput, now time.Time, rec *record) error {
	if !slices.Contains(PlaceActions, in.Action) {
		return ErrNotAllowed
	}
	snap, err := s.read(ctx)
	if err != nil {
		return err
	}
	events := snap.portfolioActions()
	index := slices.IndexFunc(events, func(e portfolioread.ActionableEvent) bool { return e.ID == in.Ref.ID })
	if index < 0 {
		return ErrNotFound
	}
	event := events[index]
	return s.work.InTx(ctx, func(tx *sql.Tx) error {
		switch in.Action {
		case ActionSomeday:
			if err := s.decide(ctx, tx, rec, string(ActionSomeday), ""); err != nil {
				return err
			}
		case ActionDrop:
			if err := s.decide(ctx, tx, rec, decisionDropped, ""); err != nil {
				return err
			}
		default:
			capture := work.CaptureInput{
				Title: event.Title, Description: event.Action, RemainingMinutes: defaultPortfolioEstimateMinutes,
				IdempotencyKey: derivedKey("inbox", in.IdempotencyKey), SourceLabel: portfolioLabel(event),
				OriginRef: "portfolio:" + event.ID,
			}
			// Portfolio's published effort and the default are not owner
			// estimates; only an estimate the owner typed is padded.
			capture.EstimateFromSource = true
			switch {
			case in.EstimateMinutes != nil:
				capture.RemainingMinutes, capture.EstimateFromSource = *in.EstimateMinutes, false
			case event.EffortMinutes != nil:
				capture.RemainingMinutes = *event.EffortMinutes
			}
			switch in.Action {
			case ActionToday:
				capture.Placement = &work.Placement{LocalDate: now.Format(time.DateOnly)}
			case ActionSchedule:
				capture.Placement = &work.Placement{LocalDate: in.LocalDate, StartMinutes: in.StartMinutes}
			case ActionGoal:
				capture.GoalID, capture.FileUnderGoal = in.GoalID, true
			}
			result, err := s.work.CaptureTx(ctx, tx, capture)
			if err != nil {
				return err
			}
			rec.WorkItemID, rec.WorkUndo, rec.Result.Reservation = result.Item.ID, result.UndoToken, result.Reservation
			if err := s.decide(ctx, tx, rec, decisionConverted, result.Item.ID); err != nil {
				return err
			}
		}
		return s.save(ctx, tx, rec)
	})
}

func portfolioLabel(event portfolioread.ActionableEvent) string {
	if event.Line == "" {
		return "Portfolio"
	}
	return "Portfolio · " + event.Line
}

func (s *Service) triageSource(ctx context.Context, ownerKey string, in TriageInput, now time.Time, rec *record) error {
	entries, err := s.sources.ListAll(ctx)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(entries, func(e sourceintake.Entry) bool { return e.ID == in.Ref.ID })
	if index < 0 || !waiting(entries[index]) {
		return ErrNotFound
	}
	entry := entries[index]
	if !slices.Contains(sourceItem(entry, now.Format(time.DateOnly)).Allowed, in.Action) {
		return ErrNotAllowed
	}
	switch in.Action {
	case ActionSomeday, ActionDrop:
		return s.decideOnly(ctx, rec, in.Action)
	case ActionEstimate:
		updated, err := s.sources.SetPlannerEstimate(ctx, entry.ID, sourceintake.PlannerEstimate{
			Minutes: *in.EstimateMinutes, CommandKey: derivedKey("inbox", in.IdempotencyKey),
		})
		if err != nil {
			return err
		}
		rec.WorkItemID = updated.WorkItemID
		rec.Inverse.Estimate = &estimateRestore{IntentID: entry.ID, Previous: entry.Intent.PlannerEstimateMinutes}
		return s.work.InTx(ctx, func(tx *sql.Tx) error { return s.save(ctx, tx, rec) })
	}
	return s.reserveSource(ctx, ownerKey, entry.ID, in, now, rec)
}

// reserveSource holds time for a source request on today or the chosen day,
// at the chosen start or the day's first time the source and calendar accept.
func (s *Service) reserveSource(ctx context.Context, ownerKey, intentID string, in TriageInput, now time.Time, rec *record) error {
	date := now.Format(time.DateOnly)
	if in.Action == ActionSchedule {
		date = in.LocalDate
	}
	preview, err := s.firstFit(ctx, ownerKey, intentID, date, in.StartMinutes, now)
	if err != nil {
		return err
	}
	applied, err := s.sources.Apply(ctx, ownerKey, intentID, sourceintake.Apply{
		Placement: preview.Placement, CommandKey: derivedKey("inbox", in.IdempotencyKey), Digest: preview.Digest,
	})
	if err != nil {
		return err
	}
	start := applied.Reservation.Start
	rec.WorkItemID, rec.AllocationID, rec.AllocationRevision = applied.WorkItemID, applied.AllocationID, applied.AllocationRevision
	rec.Inverse.SourceIntentID = intentID
	rec.Result.Reservation = &work.Reservation{AllocationID: applied.AllocationID, LocalDate: applied.Reservation.Date,
		StartMinutes: &start, DurationMinutes: applied.Reservation.Duration}
	return s.work.InTx(ctx, func(tx *sql.Tx) error {
		// Scheduling from the Someday view ends that decision; undo restores it.
		previous, err := currentDecision(ctx, tx, rec.Ref, rec.Inverse.Basis)
		if err != nil {
			return err
		}
		if previous != "" {
			if _, err := tx.ExecContext(ctx, `DELETE FROM inbox_decisions WHERE item_kind=? AND item_id=?`, string(rec.Ref.Kind), rec.Ref.ID); err != nil {
				return err
			}
			rec.DecisionSet, rec.PreviousDecision = true, previous
		}
		return s.save(ctx, tx, rec)
	})
}

// firstFit previews the requested start, or the day's first quarter hour the
// source and the calendar both accept. Source work always needs a time.
func (s *Service) firstFit(ctx context.Context, ownerKey, id, date string, start *int, now time.Time) (sourceintake.Preview, error) {
	if start != nil {
		return s.sources.Preview(ctx, ownerKey, id, sourceintake.Placement{Date: date, Start: *start})
	}
	from := 0
	if date == now.Format(time.DateOnly) {
		elapsed := now.Hour()*60 + now.Minute() + 1
		from = (elapsed + sourceSlotStepMinutes - 1) / sourceSlotStepMinutes * sourceSlotStepMinutes
	}
	for minute := from; minute < 24*60; minute += sourceSlotStepMinutes {
		preview, err := s.sources.Preview(ctx, ownerKey, id, sourceintake.Placement{Date: date, Start: minute})
		var invalid sourceintake.Invalid
		switch {
		case err == nil:
			return preview, nil
		case errors.Is(err, sourceintake.ErrUnavailableSlot), errors.As(err, &invalid):
			continue
		default:
			return sourceintake.Preview{}, err
		}
	}
	return sourceintake.Preview{}, ErrNoFreeTime
}

// Undo reverses one triage decision and returns the item it put back.
// ownerKey is the verified workspace key that source previews bind to.
func (s *Service) Undo(ctx context.Context, ownerKey, token string) (Ref, error) {
	if token == "" {
		return Ref{}, ErrInvalid{"undo_token", "required"}
	}
	var rec record
	var kind, action, inverseJSON, undone string
	err := s.db.QueryRowContext(ctx, `SELECT item_kind,item_id,action,work_undo_token,allocation_id,allocation_revision,decision_set,previous_decision,decision_after,inverse_json,undone_at
		FROM inbox_triage_records WHERE token=?`, token).
		Scan(&kind, &rec.Ref.ID, &action, &rec.WorkUndo, &rec.AllocationID, &rec.AllocationRevision, &rec.DecisionSet, &rec.PreviousDecision, &rec.DecisionAfter, &inverseJSON, &undone)
	if errors.Is(err, sql.ErrNoRows) || undone != "" {
		return Ref{}, ErrUndoUnavailable
	}
	if err != nil {
		return Ref{}, err
	}
	rec.Ref.Kind, rec.Action = ItemKind(kind), Action(action)
	if inverseJSON != "" {
		if err := json.Unmarshal([]byte(inverseJSON), &rec.Inverse); err != nil {
			return Ref{}, fmt.Errorf("read undo record: %w", err)
		}
	}
	if err := s.decisionUnchanged(ctx, s.db, rec); err != nil {
		return Ref{}, err
	}
	// Outside writes first, each refused once something changed since; the
	// local decision and the receipt then change together.
	if rec.AllocationID != "" {
		intentID := rec.Inverse.SourceIntentID
		if intentID == "" {
			intentID = rec.Ref.ID
		}
		_, err := s.sources.Release(ctx, intentID, sourceintake.Release{
			CommandKey: derivedKey("inbox-undo", token), AllocationRevision: rec.AllocationRevision,
		})
		var changed calendar.ErrAllocationRevisionConflict
		if errors.As(err, &changed) || errors.Is(err, sourceintake.ErrNotFound) {
			return Ref{}, ErrUndoUnavailable
		}
		if err != nil {
			return Ref{}, err
		}
	}
	if held := rec.Inverse.Rebook; held != nil {
		if _, err := s.undoRebook(ctx, ownerKey, token, *held); err != nil {
			return Ref{}, err
		}
	}
	if restore := rec.Inverse.Estimate; restore != nil {
		_, err := s.sources.RestorePlannerEstimate(ctx, restore.IntentID, restore.Previous, derivedKey("inbox-undo-estimate", token))
		if errors.Is(err, sourceintake.ErrWithdrawn) || errors.Is(err, sourceintake.ErrAccepted) || errors.Is(err, sourceintake.ErrNotFound) {
			return Ref{}, ErrUndoUnavailable
		}
		if err != nil {
			return Ref{}, err
		}
	}
	if restore := rec.Inverse.Baseline; restore != nil {
		if err := s.undoBaseline(ctx, *restore); err != nil {
			return Ref{}, err
		}
	}
	if rec.Inverse.Move != "" {
		if err := s.undoMove(ctx, token, rec.Inverse.Move); err != nil {
			return Ref{}, err
		}
	}
	return rec.Ref, s.work.InTx(ctx, func(tx *sql.Tx) error {
		if rec.WorkUndo != "" {
			if _, err := s.work.UndoTx(ctx, tx, rec.WorkUndo); err != nil {
				return err
			}
		}
		if rec.DecisionSet {
			if err := s.decisionUnchanged(ctx, tx, rec); err != nil {
				return err
			}
			if err := s.restoreDecision(ctx, tx, rec); err != nil {
				return err
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE inbox_triage_records SET undone_at=? WHERE token=? AND undone_at=''`,
			s.clock.Now().UTC().Format(time.RFC3339Nano), token)
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil {
			return err
		} else if changed != 1 {
			return ErrUndoUnavailable
		}
		return nil
	})
}
