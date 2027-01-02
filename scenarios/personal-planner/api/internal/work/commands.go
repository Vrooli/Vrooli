package work

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"personal-planner/internal/calendar"
	"personal-planner/internal/goals"
)

// Event kinds recorded in work_item_events. Estimate changes, dated snoozes
// and reschedules keep their dedicated tables.
const (
	eventCompleted   = "completed"
	eventReopened    = "reopened"
	eventDropped     = "dropped"
	eventRestored    = "restored"
	eventSomeday     = "someday"
	eventGoalChanged = "goal_changed"
	eventEdited      = "edited"
)

type goalChange struct {
	GoalID string `json:"goalId"`
}

type UpdateInput struct {
	ID               string
	ExpectedRevision int64
	// Nil fields are unchanged. An empty DueDate or GoalID clears it.
	Title, Description, DueDate, GoalID *string
	Kind                                *Kind
}

// Update edits owner-managed fields. The revision is required because the
// edit is made against a value the owner saw.
func (s *Store) Update(ctx context.Context, in UpdateInput) (WorkItem, error) {
	if in.ExpectedRevision < 1 {
		return WorkItem{}, ErrInvalidWorkItem{"expected_revision", "required"}
	}
	var out WorkItem
	err := s.write(ctx, func(tx *sql.Tx) error {
		item, err := commandTarget(ctx, tx, in.ID, in.ExpectedRevision)
		if err != nil {
			return err
		}
		type change struct {
			column string
			value  any
		}
		var changes []change
		if in.Title != nil {
			title, err := normalizeTitle(*in.Title)
			if err != nil {
				return err
			}
			if title != item.Title {
				changes = append(changes, change{"title", title})
			}
		}
		if in.Description != nil && *in.Description != item.Description {
			if err := validateDescription(*in.Description); err != nil {
				return err
			}
			changes = append(changes, change{"description", *in.Description})
		}
		if in.Kind != nil && *in.Kind != item.Kind {
			if err := validateKind(*in.Kind); err != nil {
				return err
			}
			changes = append(changes, change{"kind", string(*in.Kind)})
		}
		if in.DueDate != nil && *in.DueDate != item.DueDate {
			if err := validateOptionalDate("due_date", *in.DueDate); err != nil {
				return err
			}
			changes = append(changes, change{"due_date", *in.DueDate})
		}
		edited := make([]string, 0, len(changes))
		for _, c := range changes {
			// Column names come from the fixed list above, never from input.
			if _, err := tx.ExecContext(ctx, `UPDATE work_items SET `+c.column+`=? WHERE id=?`, c.value, item.ID); err != nil {
				return err
			}
			edited = append(edited, c.column)
		}
		goalChanged := in.GoalID != nil && *in.GoalID != item.GoalID
		if goalChanged {
			if *in.GoalID != "" {
				if err := goalExists(ctx, tx, *in.GoalID); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `UPDATE work_items SET goal_id=?,
				triage_decision=CASE WHEN ?='' AND triage_decision='goal' THEN '' ELSE triage_decision END WHERE id=?`,
				*in.GoalID, *in.GoalID, item.ID); err != nil {
				return err
			}
			if err := s.recordEvent(ctx, tx, item.ID, eventGoalChanged, goalChange{GoalID: *in.GoalID}); err != nil {
				return err
			}
		}
		if len(edited) > 0 {
			if err := s.recordEvent(ctx, tx, item.ID, eventEdited, map[string][]string{"fields": edited}); err != nil {
				return err
			}
		}
		if len(edited) == 0 && !goalChanged {
			out = item
			return nil
		}
		if err := s.touch(ctx, tx, item.ID); err != nil {
			return err
		}
		out, err = loadItem(ctx, tx, item.ID)
		return err
	})
	return out, err
}

// SetEstimate replaces remaining effort and records why. The original
// estimate never changes.
func (s *Store) SetEstimate(ctx context.Context, id string, minutes int, reason string, expected int64) (WorkItem, error) {
	if err := validateEffortMinutes(minutes); err != nil {
		return WorkItem{}, err
	}
	reason, err := normalizeReason(reason)
	if err != nil {
		return WorkItem{}, err
	}
	var out WorkItem
	err = s.write(ctx, func(tx *sql.Tx) error {
		item, err := commandTarget(ctx, tx, id, expected)
		if err != nil {
			return err
		}
		if !item.active() {
			return ErrInvalidWorkItem{"id", "completed, dropped or archived work items cannot be re-estimated"}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE work_items SET remaining_minutes=? WHERE id=?`, minutes, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_estimation_changes(id,work_item_id,previous_minutes,new_minutes,reason_code,changed_at) VALUES (?,?,?,?,?,?)`,
			s.newID(), id, item.RemainingMinutes, minutes, reason, s.stamp()); err != nil {
			return err
		}
		if err := s.touch(ctx, tx, id); err != nil {
			return err
		}
		out, err = loadItem(ctx, tx, id)
		return err
	})
	return out, err
}

type completion struct {
	PreviousStatus    WorkItemStatus   `json:"previousStatus"`
	PreviousRemaining int              `json:"previousRemaining"`
	Milestones        map[string]int64 `json:"milestones,omitempty"`
}

// Complete finishes work and advances linked milestones. It records what it
// changed so Reopen can reverse exactly that. Completing finished work is a
// no-op without an undo token. Completion never manufactures an actual.
func (s *Store) Complete(ctx context.Context, id string, expected int64) (WorkItem, string, error) {
	var out WorkItem
	var token string
	err := s.write(ctx, func(tx *sql.Tx) error {
		item, err := commandTarget(ctx, tx, id, expected)
		if err != nil {
			return err
		}
		if item.Status == StatusComplete {
			out = item
			return nil
		}
		if !item.active() {
			return ErrNotApplicable
		}
		open, err := goals.LinkedOpenMilestones(ctx, tx, id)
		if err != nil {
			return err
		}
		now := s.clock.Now().UTC()
		if _, err := tx.ExecContext(ctx, `UPDATE work_items SET status='complete',remaining_minutes=0,completed_at=? WHERE id=?`,
			now.Format(time.RFC3339Nano), id); err != nil {
			return err
		}
		if err := goals.CompleteWorkMilestones(ctx, tx, id, now); err != nil {
			return err
		}
		record := completion{PreviousStatus: item.Status, PreviousRemaining: item.RemainingMinutes}
		if record.Milestones, err = goals.MilestoneRevisions(ctx, tx, open); err != nil {
			return err
		}
		if err := s.recordEvent(ctx, tx, id, eventCompleted, record); err != nil {
			return err
		}
		if err := s.touch(ctx, tx, id); err != nil {
			return err
		}
		if token, err = s.saveUndo(ctx, tx, id, commandComplete, record); err != nil {
			return err
		}
		out, err = loadItem(ctx, tx, id)
		return err
	})
	return out, token, err
}

// Reopen reverses the latest completion. Reopening open work is a no-op.
func (s *Store) Reopen(ctx context.Context, id string, expected int64) (WorkItem, error) {
	var out WorkItem
	err := s.write(ctx, func(tx *sql.Tx) error {
		item, err := commandTarget(ctx, tx, id, expected)
		if err != nil {
			return err
		}
		if item.active() {
			out = item
			return nil
		}
		if item.Status != StatusComplete {
			return ErrNotApplicable
		}
		record, err := latestCompletion(ctx, tx, item)
		if err != nil {
			return err
		}
		if err := s.reopenTx(ctx, tx, id, record); err != nil {
			return err
		}
		out, err = loadItem(ctx, tx, id)
		return err
	})
	return out, err
}

func latestCompletion(ctx context.Context, tx *sql.Tx, item WorkItem) (completion, error) {
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT detail_json FROM work_item_events WHERE work_item_id=? AND kind=?
		ORDER BY occurred_at DESC,rowid DESC LIMIT 1`, item.ID, eventCompleted).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		// Completed before completions were recorded: reopen with the
		// original estimate and leave milestones as they are.
		return completion{PreviousStatus: StatusOpen, PreviousRemaining: item.OriginalEstimateMinutes}, nil
	}
	if err != nil {
		return completion{}, err
	}
	var record completion
	return record, json.Unmarshal([]byte(raw), &record)
}

func (s *Store) reopenTx(ctx context.Context, tx *sql.Tx, id string, record completion) error {
	if record.PreviousStatus == "" {
		record.PreviousStatus = StatusOpen
	}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET status=?,remaining_minutes=?,completed_at='' WHERE id=?`,
		string(record.PreviousStatus), record.PreviousRemaining, id); err != nil {
		return err
	}
	if err := goals.ReopenWorkMilestones(ctx, tx, record.Milestones, s.clock.Now().UTC()); err != nil {
		return err
	}
	if err := s.recordEvent(ctx, tx, id, eventReopened, struct{}{}); err != nil {
		return err
	}
	return s.touch(ctx, tx, id)
}

type SnoozeInput struct {
	ID               string
	ExpectedRevision int64
	// Exactly one of Until (a later YYYY-MM-DD) or Someday.
	Until   string
	Someday bool
	Reason  string
}

// reschedule is the undo record of every command that releases or creates
// reservations or changes the triage decision.
type reschedule struct {
	Released         []string `json:"released,omitempty"`
	Created          []string `json:"created,omitempty"`
	PreviousSnoozed  string   `json:"previousSnoozed"`
	PreviousDecision Decision `json:"previousDecision"`
	PreviousGoal     string   `json:"previousGoal"`
	PreviousStatus   string   `json:"previousStatus,omitempty"`
	SnoozeRecord     string   `json:"snoozeRecord,omitempty"`
}

type CommandResult struct {
	Item         WorkItem
	UndoToken    string
	Reservations []Reservation
}

func (s *Store) Snooze(ctx context.Context, in SnoozeInput) (CommandResult, error) {
	return s.run(ctx, func(tx *sql.Tx) (CommandResult, error) { return s.SnoozeTx(ctx, tx, in) })
}

// SnoozeTx puts work off. Until releases its unstarted reservations and holds
// it date-only on that day; if that day has no room the work stays hidden
// until then and returns to the Inbox. Someday releases its reservations and
// keeps it out of Today and the Inbox.
func (s *Store) SnoozeTx(ctx context.Context, tx *sql.Tx, in SnoozeInput) (CommandResult, error) {
	if (in.Until == "") == !in.Someday {
		return CommandResult{}, ErrInvalidWorkItem{"target", "choose a later day or someday"}
	}
	reason, err := normalizeReason(in.Reason)
	if err != nil {
		return CommandResult{}, err
	}
	item, err := commandTarget(ctx, tx, in.ID, in.ExpectedRevision)
	if err != nil {
		return CommandResult{}, err
	}
	if !item.active() {
		return CommandResult{}, ErrNotApplicable
	}
	now, err := s.localNowOn(ctx, tx)
	if err != nil {
		return CommandResult{}, err
	}
	if in.Until != "" {
		if err := validateOptionalDate("until_date", in.Until); err != nil {
			return CommandResult{}, err
		}
		if in.Until <= now.Format(time.DateOnly) {
			return CommandResult{}, ErrInvalidWorkItem{"until_date", "choose a day after today"}
		}
	}
	undo := reschedule{PreviousSnoozed: item.SnoozedUntil, PreviousDecision: item.Decision, PreviousGoal: item.GoalID}
	if undo.Released, err = calendar.ReleaseWorkSlots(ctx, tx, item.ID, now); err != nil {
		return CommandResult{}, err
	}
	result := CommandResult{}
	if in.Someday {
		if _, err := tx.ExecContext(ctx, `UPDATE work_items SET triage_decision='someday',snoozed_until='' WHERE id=?`, item.ID); err != nil {
			return CommandResult{}, err
		}
		if err := s.recordEvent(ctx, tx, item.ID, eventSomeday, map[string]string{"reason": reason}); err != nil {
			return CommandResult{}, err
		}
	} else {
		decision := item.Decision
		if decision == DecisionSomeday {
			decision = DecisionNone
		}
		if _, err := tx.ExecContext(ctx, `UPDATE work_items SET snoozed_until=?,triage_decision=? WHERE id=?`, in.Until, string(decision), item.ID); err != nil {
			return CommandResult{}, err
		}
		undo.SnoozeRecord = s.newID()
		if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_snoozes(id,work_item_id,until_date,reason,created_at) VALUES (?,?,?,?,?)`,
			undo.SnoozeRecord, item.ID, in.Until, reason, s.stamp()); err != nil {
			return CommandResult{}, err
		}
		if item.RemainingMinutes > 0 {
			// The hold is best effort: a day Calendar cannot fit leaves the
			// work snoozed, and it returns to the Inbox on that day.
			reservation, err := s.reserve(ctx, tx, item.ID, Placement{LocalDate: in.Until}, item.RemainingMinutes)
			var refused ErrPlacement
			switch {
			case errors.As(err, &refused) && refused.Refused():
			case err != nil:
				return CommandResult{}, err
			default:
				result.Reservations = []Reservation{reservation}
				undo.Created = []string{reservation.AllocationID}
			}
		}
	}
	return s.finish(ctx, tx, item.ID, commandReschedule, undo, result)
}

func (s *Store) Drop(ctx context.Context, id string, expected int64) (CommandResult, error) {
	return s.run(ctx, func(tx *sql.Tx) (CommandResult, error) { return s.DropTx(ctx, tx, id, expected) })
}

// DropTx lets work go: cancelled, not done, kept in history, with its
// unstarted reservations released.
func (s *Store) DropTx(ctx context.Context, tx *sql.Tx, id string, expected int64) (CommandResult, error) {
	item, err := commandTarget(ctx, tx, id, expected)
	if err != nil {
		return CommandResult{}, err
	}
	if !item.active() {
		return CommandResult{}, ErrNotApplicable
	}
	if err := noCurrentFocus(ctx, tx, id); err != nil {
		return CommandResult{}, err
	}
	now, err := s.localNowOn(ctx, tx)
	if err != nil {
		return CommandResult{}, err
	}
	undo := reschedule{PreviousSnoozed: item.SnoozedUntil, PreviousDecision: item.Decision, PreviousGoal: item.GoalID, PreviousStatus: string(item.Status)}
	if undo.Released, err = calendar.ReleaseWorkSlots(ctx, tx, id, now); err != nil {
		return CommandResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET status='cancelled' WHERE id=?`, id); err != nil {
		return CommandResult{}, err
	}
	if err := s.recordEvent(ctx, tx, id, eventDropped, map[string]string{"previousStatus": string(item.Status)}); err != nil {
		return CommandResult{}, err
	}
	return s.finish(ctx, tx, id, commandReschedule, undo, CommandResult{})
}

// PlaceTx reserves work on a day (timed or date-only) from the Inbox.
func (s *Store) PlaceTx(ctx context.Context, tx *sql.Tx, id string, expected int64, at Placement) (CommandResult, error) {
	item, err := commandTarget(ctx, tx, id, expected)
	if err != nil {
		return CommandResult{}, err
	}
	if !item.active() {
		return CommandResult{}, ErrNotApplicable
	}
	if err := validatePlacement(&at, item.RemainingMinutes); err != nil {
		return CommandResult{}, err
	}
	undo := reschedule{PreviousSnoozed: item.SnoozedUntil, PreviousDecision: item.Decision, PreviousGoal: item.GoalID}
	reservation, err := s.reserve(ctx, tx, id, at, item.RemainingMinutes)
	if err != nil {
		return CommandResult{}, err
	}
	undo.Created = []string{reservation.AllocationID}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET snoozed_until='',
		triage_decision=CASE WHEN triage_decision='someday' THEN '' ELSE triage_decision END WHERE id=?`, id); err != nil {
		return CommandResult{}, err
	}
	return s.finish(ctx, tx, id, commandReschedule, undo, CommandResult{Reservations: []Reservation{reservation}})
}

// PlaceAutomaticallyTx hands Someday or snoozed work back to the planner,
// which places it in free time on its next pass.
func (s *Store) PlaceAutomaticallyTx(ctx context.Context, tx *sql.Tx, id string, expected int64) (CommandResult, error) {
	item, err := commandTarget(ctx, tx, id, expected)
	if err != nil {
		return CommandResult{}, err
	}
	if !item.active() {
		return CommandResult{}, ErrNotApplicable
	}
	undo := reschedule{PreviousSnoozed: item.SnoozedUntil, PreviousDecision: item.Decision, PreviousGoal: item.GoalID}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET snoozed_until='',
		triage_decision=CASE WHEN triage_decision='someday' THEN '' ELSE triage_decision END WHERE id=?`, id); err != nil {
		return CommandResult{}, err
	}
	return s.finish(ctx, tx, id, commandReschedule, undo, CommandResult{})
}

// FileUnderGoalTx takes work out of the Inbox into a goal's backlog.
func (s *Store) FileUnderGoalTx(ctx context.Context, tx *sql.Tx, id string, expected int64, goalID string) (CommandResult, error) {
	if goalID == "" {
		return CommandResult{}, ErrInvalidWorkItem{"goal_id", "required"}
	}
	item, err := commandTarget(ctx, tx, id, expected)
	if err != nil {
		return CommandResult{}, err
	}
	if !item.active() {
		return CommandResult{}, ErrNotApplicable
	}
	if err := goalExists(ctx, tx, goalID); err != nil {
		return CommandResult{}, err
	}
	undo := reschedule{PreviousSnoozed: item.SnoozedUntil, PreviousDecision: item.Decision, PreviousGoal: item.GoalID}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET goal_id=?,triage_decision='goal' WHERE id=?`, goalID, id); err != nil {
		return CommandResult{}, err
	}
	if goalID != item.GoalID {
		if err := s.recordEvent(ctx, tx, id, eventGoalChanged, goalChange{GoalID: goalID}); err != nil {
			return CommandResult{}, err
		}
	}
	return s.finish(ctx, tx, id, commandReschedule, undo, CommandResult{})
}

func (s *Store) run(ctx context.Context, fn func(*sql.Tx) (CommandResult, error)) (CommandResult, error) {
	var out CommandResult
	err := s.write(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = fn(tx)
		return err
	})
	return out, err
}

// finish advances the revision, records the undo and returns the new state.
func (s *Store) finish(ctx context.Context, tx *sql.Tx, id, command string, undo any, result CommandResult) (CommandResult, error) {
	if err := s.touch(ctx, tx, id); err != nil {
		return CommandResult{}, err
	}
	token, err := s.saveUndo(ctx, tx, id, command, undo)
	if err != nil {
		return CommandResult{}, err
	}
	result.UndoToken = token
	result.Item, err = loadItem(ctx, tx, id)
	return result, err
}
