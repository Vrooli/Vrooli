package focus

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
)

const actualSelect = `SELECT m.id,m.work_item_id,m.title,m.local_date,m.reported_minutes,m.certainty,m.note,m.allocation_id,m.created_at,m.revision,
	COALESCE(e.session_id,''),COALESCE(e.attribution,'exclusive'),e.interval_start,e.interval_end
	FROM manual_actuals m LEFT JOIN focus_actual_evidence e ON e.actual_id=m.id`

func scanActual(row interface{ Scan(...any) error }) (Actual, error) {
	var a Actual
	var created int64
	var started, ended sql.NullInt64
	if err := row.Scan(&a.ID, &a.WorkItemID, &a.Title, &a.LocalDate, &a.ReportedMinutes, &a.Certainty, &a.Note, &a.AllocationID,
		&created, &a.Revision, &a.SessionID, &a.Attribution, &started, &ended); err != nil {
		return Actual{}, err
	}
	a.CreatedAt = time.Unix(created, 0).UTC()
	if started.Valid {
		at := time.Unix(started.Int64, 0).UTC()
		a.IntervalStart = &at
	}
	if ended.Valid {
		at := time.Unix(ended.Int64, 0).UTC()
		a.IntervalEnd = &at
	}
	return a, nil
}

func readActual(ctx context.Context, db database.SQLExecutor, id string) (Actual, error) {
	actual, err := scanActual(db.QueryRowContext(ctx, actualSelect+` WHERE m.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Actual{}, ErrActualNotFound{id}
	}
	return actual, err
}

func (r *sqliteRepository) CreateActual(ctx context.Context, actual Actual, in RecordActualInput) (Actual, error) {
	return r.runActualCommand(ctx, "record", in.IdempotencyKey, in, func(tx *sql.Tx) (Actual, error) {
		if err := r.resolveActualOverlap(ctx, tx, in); err != nil {
			return Actual{}, err
		}
		var replaced *Session
		if actual.SessionID != "" {
			source, err := readSession(ctx, tx, actual.SessionID)
			if err != nil {
				return Actual{}, err
			}
			if actual.Attribution == ActualReplaceSession {
				if source.Revision != in.ExpectedSessionRevision {
					return Actual{}, ErrRevisionConflict{source.ID}
				}
				if source.State != StateEnded && source.State != "needs_review" {
					return Actual{}, ErrInvalidTransition{source.State, "correct actual"}
				}
				var hasReplacement bool
				err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM focus_actual_evidence WHERE session_id=? AND attribution='replace_session')`, source.ID).Scan(&hasReplacement)
				if err != nil {
					return Actual{}, err
				}
				if hasReplacement {
					return Actual{}, ErrSessionConflict{"this session already has a correction; edit that actual to revise it"}
				}
				if _, err := tx.ExecContext(ctx, `UPDATE focus_sessions SET revision=revision+1 WHERE id=? AND revision=?`, source.ID, in.ExpectedSessionRevision); err != nil {
					return Actual{}, err
				}
				replaced = &source
				if actual.Title == "" {
					actual.Title = source.Title
				}
				if actual.WorkItemID == "" {
					actual.WorkItemID = source.WorkItemID
				}
			}
		}
		if actual.ID == "" {
			actual.ID = r.idGenerator()
		}
		if actual.AllocationID == "" {
			err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT id FROM calendar_allocations WHERE work_item_id=? AND local_date=? AND state='accepted'
			  ORDER BY (start_minutes<0),start_minutes,id LIMIT 1),'')`, actual.WorkItemID, actual.LocalDate).Scan(&actual.AllocationID)
			if err != nil {
				return Actual{}, fmt.Errorf("resolve plan allocation: %w", err)
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO manual_actuals(id,work_item_id,title,local_date,reported_minutes,certainty,note,allocation_id,created_at,revision)
			VALUES(?,?,?,?,?,?,?,?,?,?)`, actual.ID, actual.WorkItemID, actual.Title, actual.LocalDate, actual.ReportedMinutes, actual.Certainty, actual.Note, actual.AllocationID,
			unix(actual.CreatedAt), actual.Revision)
		if err != nil {
			return Actual{}, err
		}
		if actual.IntervalStart != nil || actual.Attribution != ActualExclusive {
			if _, err := tx.ExecContext(ctx, `INSERT INTO focus_actual_evidence(actual_id,session_id,interval_start,interval_end,attribution) VALUES(?,?,?,?,?)`,
				actual.ID, actual.SessionID, unixPtr(actual.IntervalStart), unixPtr(actual.IntervalEnd), actual.Attribution); err != nil {
				return Actual{}, err
			}
		}
		if replaced != nil {
			certainty := "timed_observed"
			if replaced.UnconfirmedSeconds > 0 {
				certainty = "inferred_needs_confirmation"
			}
			if err := r.recordCorrection(ctx, tx, actual, replaced.ActiveSeconds/60, certainty); err != nil {
				return Actual{}, err
			}
		}
		return actual, nil
	})
}

func (r *sqliteRepository) resolveActualOverlap(ctx context.Context, tx *sql.Tx, in RecordActualInput) error {
	if in.IntervalStart == nil {
		return nil
	}
	start, end, now := unix(*in.IntervalStart), unix(*in.IntervalEnd), unix(r.clock.Now())
	rows, err := tx.QueryContext(ctx, `WITH timer_intervals AS (
		SELECT s.id,s.revision,f.started_at AS begins,
			COALESCE(f.ended_at,CASE WHEN t.work_seconds>0 THEN min(?,f.started_at+max(0,t.work_seconds-t.phase_elapsed_seconds)) ELSE ? END) AS ends
		FROM focus_sessions s JOIN focus_session_segments f ON f.session_id=s.id AND f.kind='work'
		LEFT JOIN focus_session_timers t ON t.session_id=s.id
		UNION ALL
		SELECT s.id,s.revision,CASE WHEN s.ended_at>0 THEN s.started_at ELSE s.active_started_at END,
			CASE WHEN s.ended_at>0 THEN s.ended_at ELSE ? END
		FROM focus_sessions s WHERE s.mode<>'untimed'
		  AND (s.active_seconds>0 OR s.active_started_at IS NOT NULL)
		  AND NOT EXISTS(SELECT 1 FROM focus_session_segments f WHERE f.session_id=s.id)
	)
	SELECT DISTINCT id,revision FROM timer_intervals WHERE begins<? AND ends>? AND ends>begins ORDER BY id`, now, now, now, end, start)
	if err != nil {
		return err
	}
	defer rows.Close()
	var sessions []OverlapCandidate
	for rows.Next() {
		var candidate OverlapCandidate
		if err := rows.Scan(&candidate.SessionID, &candidate.Revision); err != nil {
			return errors.Join(err, rows.Close())
		}
		sessions = append(sessions, candidate)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var manual bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM focus_actual_evidence
		WHERE attribution IN ('exclusive','replace_session') AND interval_start<? AND interval_end>?)`, end, start).Scan(&manual)
	if err != nil {
		return err
	}
	if in.SessionID != "" && !slices.ContainsFunc(sessions, func(s OverlapCandidate) bool { return s.SessionID == in.SessionID }) {
		return ErrInvalidFocus{"session_id", "the specified interval does not overlap the selected session"}
	}
	if in.Attribution == ActualExclusive && (len(sessions) > 0 || manual) || in.Attribution == ActualReplaceSession && (len(sessions) > 1 || manual) {
		return ErrActualOverlap{sessions}
	}
	return nil
}

func (r *sqliteRepository) CorrectActual(ctx context.Context, update Actual, in CorrectActualInput) (Actual, error) {
	return r.runActualCommand(ctx, "correct", strings.TrimSpace(in.IdempotencyKey), in, func(tx *sql.Tx) (Actual, error) {
		current, err := readActual(ctx, tx, update.ID)
		if err != nil {
			return Actual{}, err
		}
		if current.Revision != in.ExpectedRevision {
			return Actual{}, ErrRevisionConflict{update.ID}
		}
		if update.ReportedMinutes == 0 && current.Attribution != ActualReplaceSession {
			return Actual{}, ErrInvalidFocus{"reported_minutes", "must be positive"}
		}
		if current.IntervalStart != nil && update.ReportedMinutes > maxSeconds(current.IntervalEnd.Sub(*current.IntervalStart))/60 {
			return Actual{}, ErrInvalidFocus{"reported_minutes", "cannot exceed the recorded interval"}
		}
		result, err := tx.ExecContext(ctx, `UPDATE manual_actuals SET reported_minutes=?,certainty=?,note=?,revision=revision+1 WHERE id=? AND revision=?`,
			update.ReportedMinutes, update.Certainty, update.Note, update.ID, in.ExpectedRevision)
		if err != nil {
			return Actual{}, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return Actual{}, err
		}
		if n != 1 {
			return Actual{}, ErrRevisionConflict{update.ID}
		}
		if err := r.recordCorrection(ctx, tx, update, current.ReportedMinutes, current.Certainty); err != nil {
			return Actual{}, err
		}
		current.ReportedMinutes, current.Certainty, current.Note = update.ReportedMinutes, update.Certainty, update.Note
		current.Revision++
		return current, nil
	})
}

func (r *sqliteRepository) recordCorrection(ctx context.Context, tx *sql.Tx, next Actual, previousMinutes int64, previousCertainty string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO actual_corrections(id,actual_id,previous_minutes,new_minutes,previous_certainty,new_certainty,reason,created_at)
		VALUES(?,?,?,?,?,?,?,?)`, r.idGenerator(), next.ID, previousMinutes, next.ReportedMinutes, previousCertainty, next.Certainty, next.Note, unix(r.clock.Now()))
	if err != nil {
		return fmt.Errorf("record actual correction %q: %w", next.ID, err)
	}
	return nil
}

func (r *sqliteRepository) runActualCommand(ctx context.Context, operation, key string, input any, apply func(*sql.Tx) (Actual, error)) (result Actual, err error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return Actual{}, err
	}
	defer func() { err = rollbackFocusWrite(tx, err) }()
	var request []byte
	if key != "" {
		request, err = json.Marshal(input)
		if err != nil {
			return Actual{}, err
		}
		var previous, saved string
		err = tx.QueryRowContext(ctx, `SELECT request_json,response_json FROM focus_actual_command_receipts WHERE operation=? AND idempotency_key=?`, operation, key).Scan(&previous, &saved)
		switch {
		case err == nil:
			if previous != string(request) {
				return Actual{}, ErrSessionConflict{"that actual command key already has a different request"}
			}
			var previousActual Actual
			err := json.Unmarshal([]byte(saved), &previousActual)
			return previousActual, err
		case !errors.Is(err, sql.ErrNoRows):
			return Actual{}, err
		}
	}
	actual, err := apply(tx)
	if err != nil {
		return Actual{}, err
	}
	if key != "" {
		payload, err := json.Marshal(actual)
		if err != nil {
			return Actual{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO focus_actual_command_receipts(operation,idempotency_key,actual_id,request_json,response_json) VALUES(?,?,?,?,?)`,
			operation, key, actual.ID, string(request), string(payload)); err != nil {
			return Actual{}, err
		}
	}
	return actual, tx.Commit()
}
