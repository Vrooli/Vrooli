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

	"personal-planner/internal/requests"
	"personal-planner/internal/work"
)

const maxKeyBytes = 100

// record is one stored triage command: its receipt and its inverse.
type record struct {
	Token, Key, Digest   string
	Ref                  Ref
	Action               Action
	WorkItemID, WorkUndo string
	// Final marks a decision that cannot be undone here; it has no token.
	Final   bool
	Inverse inverse
	Result  TriageResult
}

// inverse is the rest of what undo needs, stored as JSON beside the record.
type inverse struct {
	// Request is the time request whose answer undo takes back.
	Request  string           `json:"request,omitempty"`
	Baseline *baselineRestore `json:"baseline,omitempty"`
	// Move is the applied calendar move proposal.
	Move string `json:"move,omitempty"`
}

// derivedKey turns an owner key into a bounded identifier for the commands
// the Inbox issues on its behalf.
func derivedKey(prefix, key string) string { return prefix + ":" + digest(key)[:40] }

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

// Triage records one owner decision on an Inbox item and returns its undo
// token.
func (s *Service) Triage(ctx context.Context, in TriageInput) (TriageResult, error) {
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
		if !slices.Contains(PlaceActions, in.Action) && in.Action != ActionPlace {
			return TriageResult{}, ErrNotAllowed
		}
		err = s.work.InTx(ctx, func(tx *sql.Tx) error {
			if err := s.triageWork(ctx, tx, in, now, &rec); err != nil {
				return err
			}
			return s.save(ctx, tx, &rec)
		})
	case KindSourceRequest:
		err = s.triageRequest(ctx, in, &rec)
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
		work_item_id,work_undo_token,response_json,inverse_json,created_at,undone_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, rec.Token, rec.Key, rec.Digest, string(rec.Ref.Kind), rec.Ref.ID, string(rec.Action),
		rec.WorkItemID, rec.WorkUndo, string(response), string(inverse), s.clock.Now().UTC().Format(time.RFC3339Nano), undone)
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
	case ActionPlace:
		result, err = s.work.PlaceAutomaticallyTx(ctx, tx, in.Ref.ID, 0)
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

// triageRequest answers an app's request that asked first: place lets the
// planner place it, drop declines it. The app reads the answer from the
// request.
func (s *Service) triageRequest(ctx context.Context, in TriageInput, rec *record) error {
	if !slices.Contains(RequestActions, in.Action) {
		return ErrNotAllowed
	}
	view, err := s.requests.Decide(ctx, in.Ref.ID, in.Action == ActionPlace)
	switch {
	case errors.Is(err, requests.ErrNotFound), errors.Is(err, requests.ErrNotWaiting):
		return ErrNotFound
	case err != nil:
		return err
	}
	rec.WorkItemID, rec.Inverse.Request = view.WorkItemID, view.ID
	return s.work.InTx(ctx, func(tx *sql.Tx) error { return s.save(ctx, tx, rec) })
}

// Undo reverses one triage decision and returns the item it put back.
func (s *Service) Undo(ctx context.Context, token string) (Ref, error) {
	if token == "" {
		return Ref{}, ErrInvalid{"undo_token", "required"}
	}
	var rec record
	var kind, action, inverseJSON, undone string
	err := s.db.QueryRowContext(ctx, `SELECT item_kind,item_id,action,work_undo_token,inverse_json,undone_at
		FROM inbox_triage_records WHERE token=?`, token).
		Scan(&kind, &rec.Ref.ID, &action, &rec.WorkUndo, &inverseJSON, &undone)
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
	// Outside writes first, each refused once something changed since; the
	// receipt then changes with the local work undo.
	if id := rec.Inverse.Request; id != "" {
		_, err := s.requests.Reopen(ctx, id)
		if errors.Is(err, requests.ErrNotFound) || errors.Is(err, requests.ErrNotWaiting) {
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
