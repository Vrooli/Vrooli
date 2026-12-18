package focus

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
)

const sessionSelect = `SELECT s.id,s.work_item_id,s.title,s.mode,s.state,s.started_at,s.active_started_at,s.ended_at,s.active_seconds,s.wall_seconds,s.revision,
	COALESCE(t.work_seconds,0),COALESCE(t.break_seconds,0),COALESCE(t.cycle_count,0),COALESCE(t.cycle_index,0),
	COALESCE(t.phase,CASE WHEN s.mode='untimed' THEN 'unclassified' ELSE 'work' END),
	CASE WHEN t.session_id IS NULL THEN s.active_started_at ELSE t.phase_started_at END,COALESCE(t.phase_elapsed_seconds,0),
	COALESCE(u.review_after_seconds,10800), CASE WHEN e.actual_id IS NOT NULL THEN 0 ELSE COALESCE(u.unconfirmed_seconds,0) END
	FROM focus_sessions s LEFT JOIN focus_session_timers t ON t.session_id=s.id
	LEFT JOIN focus_session_actual_reviews u ON u.session_id=s.id
	LEFT JOIN focus_actual_evidence e ON e.session_id=s.id AND e.attribution='replace_session' `

func (r *sqliteRepository) Current(ctx context.Context) (Session, bool, error) {
	session, err := scanSession(r.db.QueryRowContext(ctx, sessionSelect+`WHERE s.state IN ('running','paused') ORDER BY s.started_at DESC,s.id LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, false, nil
	}
	return session, err == nil, err
}

func (r *sqliteRepository) Get(ctx context.Context, id string) (Session, error) {
	return readSession(ctx, r.db, id)
}

func readSession(ctx context.Context, db database.SQLExecutor, id string) (Session, error) {
	session, err := scanSession(db.QueryRowContext(ctx, sessionSelect+`WHERE s.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrSessionNotFound{id}
	}
	return session, err
}

func scanSession(row interface{ Scan(...any) error }) (Session, error) {
	var s Session
	var started, ended int64
	var active, phaseStart sql.NullInt64
	if err := row.Scan(&s.ID, &s.WorkItemID, &s.Title, &s.Mode, &s.State, &started, &active, &ended, &s.ActiveSeconds, &s.WallSeconds, &s.Revision,
		&s.WorkSeconds, &s.BreakSeconds, &s.CycleCount, &s.CycleIndex, &s.Phase, &phaseStart, &s.PhaseElapsedSeconds, &s.ReviewAfterSeconds, &s.UnconfirmedSeconds); err != nil {
		return Session{}, err
	}
	s.StartedAt = time.Unix(started, 0).UTC()
	if active.Valid && s.Phase == PhaseWork {
		t := time.Unix(active.Int64, 0).UTC()
		s.ActiveStartedAt = &t
	}
	if phaseStart.Valid {
		t := time.Unix(phaseStart.Int64, 0).UTC()
		s.PhaseStartedAt = &t
	}
	if ended != 0 {
		s.EndedAt = time.Unix(ended, 0).UTC()
	}
	return s, nil
}

func (r *sqliteRepository) Create(ctx context.Context, session Session, key string) (Session, error) {
	payload := StartInput{WorkItemID: session.WorkItemID, Title: session.Title, Mode: session.Mode, WorkSeconds: session.WorkSeconds,
		BreakSeconds: session.BreakSeconds, CycleCount: session.CycleCount, ReviewAfterSeconds: session.ReviewAfterSeconds}
	return r.runCommand(ctx, "start", "", key, payload, func(tx *sql.Tx) (Session, error) {
		var active bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM focus_sessions WHERE state IN ('running','paused'))`).Scan(&active); err != nil {
			return Session{}, err
		}
		if active {
			return Session{}, ErrSessionConflict{"a session is already current; continue or end it before starting another"}
		}
		if session.WorkItemID != "" {
			var status string
			err := tx.QueryRowContext(ctx, `SELECT status FROM work_items WHERE id=?`, session.WorkItemID).Scan(&status)
			if errors.Is(err, sql.ErrNoRows) || err == nil && (status == "archived" || status == "cancelled" || status == "complete") {
				return Session{}, ErrInvalidFocus{"work_item_id", "the linked open work item is unavailable"}
			}
			if err != nil {
				return Session{}, err
			}
		}
		if session.ID == "" {
			session.ID = r.idGenerator()
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO focus_sessions(id,work_item_id,title,mode,state,started_at,active_started_at,ended_at,active_seconds,wall_seconds,revision)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)`, session.ID, session.WorkItemID, session.Title, session.Mode, session.State,
			unix(session.StartedAt), unixPtr(session.ActiveStartedAt), unix(session.EndedAt), session.ActiveSeconds, session.WallSeconds, session.Revision)
		if err != nil {
			return Session{}, mapExclusiveError(err)
		}
		if err := writeActualReview(ctx, tx, session); err != nil {
			return Session{}, err
		}
		if err := writeTimer(ctx, tx, session); err != nil {
			return Session{}, err
		}
		if err := r.appendSegment(ctx, tx, session.ID, session.Phase, *session.PhaseStartedAt, nil); err != nil {
			return Session{}, err
		}
		return session, nil
	})
}

func (r *sqliteRepository) ApplyTransition(ctx context.Context, in TransitionInput, now time.Time) (Session, error) {
	return r.runCommand(ctx, in.Action, in.SessionID, in.IdempotencyKey, in, func(tx *sql.Tx) (Session, error) {
		current, err := readSession(ctx, tx, in.SessionID)
		if err != nil {
			return Session{}, err
		}
		next, closure, err := changeSession(current, in, now)
		if err != nil {
			return Session{}, err
		}
		result, err := tx.ExecContext(ctx, `UPDATE focus_sessions SET state=?,active_started_at=?,ended_at=?,active_seconds=?,wall_seconds=?,revision=revision+1 WHERE id=? AND revision=?`,
			next.State, unixPtr(next.ActiveStartedAt), unix(next.EndedAt), next.ActiveSeconds, next.WallSeconds, next.ID, in.ExpectedRevision)
		if err != nil {
			return Session{}, mapExclusiveError(err)
		}
		n, err := result.RowsAffected()
		if err != nil {
			return Session{}, err
		}
		if n != 1 {
			return Session{}, ErrRevisionConflict{next.ID}
		}
		next.Revision++
		if closure != nil && closure.Kind == PhaseWork && maxSeconds(closure.End.Sub(closure.Start)) > next.ReviewAfterSeconds {
			next.UnconfirmedSeconds += maxSeconds(closure.End.Sub(closure.Start))
			if err := writeActualReview(ctx, tx, next); err != nil {
				return Session{}, err
			}
		}
		if err := writeTimer(ctx, tx, next); err != nil {
			return Session{}, err
		}
		if closure != nil {
			result, err := tx.ExecContext(ctx, `UPDATE focus_session_segments SET ended_at=? WHERE session_id=? AND ended_at IS NULL`, unix(closure.End), next.ID)
			if err != nil {
				return Session{}, err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return Session{}, err
			}
			if n == 0 {
				// A legacy session may have an open segment from before the
				// ledger existed. Complete only that observable interval.
				if err := r.appendSegment(ctx, tx, next.ID, closure.Kind, closure.Start, &closure.End); err != nil {
					return Session{}, err
				}
			}
		}
		if next.PhaseStartedAt != nil {
			if err := r.appendSegment(ctx, tx, next.ID, next.Phase, *next.PhaseStartedAt, nil); err != nil {
				return Session{}, err
			}
		}
		if in.PauseReason != "" {
			stoppedAt := next.StartedAt.Add(time.Duration(next.WallSeconds) * time.Second)
			if _, err := tx.ExecContext(ctx, `INSERT INTO focus_pause_events(id,session_id,local_date,reason,recorded_at) VALUES(?,?,?,?,?)`,
				r.idGenerator(), next.ID, stoppedAt.In(r.clock.Now().Location()).Format("2006-01-02"), in.PauseReason, unix(stoppedAt)); err != nil {
				return Session{}, err
			}
		}
		return next, nil
	})
}

func writeActualReview(ctx context.Context, db database.SQLExecutor, s Session) error {
	_, err := db.ExecContext(ctx, `INSERT INTO focus_session_actual_reviews(session_id,review_after_seconds,unconfirmed_seconds) VALUES(?,?,?)
		ON CONFLICT(session_id) DO UPDATE SET unconfirmed_seconds=excluded.unconfirmed_seconds`, s.ID, s.ReviewAfterSeconds, s.UnconfirmedSeconds)
	return err
}

func (r *sqliteRepository) ListUnconfirmedSessions(ctx context.Context, localDate string) ([]Session, error) {
	query := sessionSelect + `WHERE (s.state='needs_review' OR (s.state='ended' AND u.unconfirmed_seconds>0)) AND e.actual_id IS NULL`
	var args []any
	if localDate != "" {
		start, _ := time.ParseInLocation("2006-01-02", localDate, r.clock.Now().Location())
		query += ` AND s.started_at>=? AND s.started_at<?`
		args = append(args, unix(start), unix(start.AddDate(0, 0, 1)))
	}
	rows, err := r.db.QueryContext(ctx, query+` ORDER BY s.started_at DESC,s.id LIMIT 100`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []Session
	for rows.Next() {
		session, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, observedSession(session, r.clock.Now()))
	}
	return sessions, rows.Err()
}

func writeTimer(ctx context.Context, db database.SQLExecutor, s Session) error {
	_, err := db.ExecContext(ctx, `INSERT INTO focus_session_timers(session_id,work_seconds,break_seconds,cycle_count,cycle_index,phase,phase_started_at,phase_elapsed_seconds) VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(session_id) DO UPDATE SET cycle_index=excluded.cycle_index,phase=excluded.phase,
		phase_started_at=excluded.phase_started_at,phase_elapsed_seconds=excluded.phase_elapsed_seconds`,
		s.ID, s.WorkSeconds, s.BreakSeconds, s.CycleCount, s.CycleIndex, s.Phase, unixPtr(s.PhaseStartedAt), s.PhaseElapsedSeconds)
	return err
}

func (r *sqliteRepository) appendSegment(ctx context.Context, db database.SQLExecutor, sessionID, kind string, start time.Time, end *time.Time) error {
	_, err := db.ExecContext(ctx, `INSERT INTO focus_session_segments(id,session_id,kind,started_at,ended_at) VALUES(?,?,?,?,?)`,
		r.idGenerator(), sessionID, kind, unix(start), unixPtr(end))
	return err
}

func (r *sqliteRepository) runCommand(ctx context.Context, kind, target, key string, input any, apply func(*sql.Tx) (Session, error)) (session Session, err error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return Session{}, err
	}
	defer func() { err = rollbackFocusWrite(tx, err) }()

	var request []byte
	if key != "" {
		request, err = json.Marshal(input)
		if err != nil {
			return Session{}, err
		}
		var previous, response string
		err = tx.QueryRowContext(ctx, `SELECT request_json,response_json FROM focus_command_receipts WHERE command_kind=? AND target_id=? AND idempotency_key=?`,
			kind, target, key).Scan(&previous, &response)
		switch {
		case err == nil:
			if previous != string(request) {
				return Session{}, ErrSessionConflict{"that command key already has a different request"}
			}
			var saved Session
			err := json.Unmarshal([]byte(response), &saved)
			return saved, err
		case !errors.Is(err, sql.ErrNoRows):
			return Session{}, err
		}
	}
	session, err = apply(tx)
	if err != nil {
		return Session{}, err
	}
	if key != "" {
		response, err := json.Marshal(session)
		if err != nil {
			return Session{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO focus_command_receipts(command_kind,target_id,idempotency_key,session_id,request_json,response_json) VALUES(?,?,?,?,?,?)`,
			kind, target, key, session.ID, string(request), string(response)); err != nil {
			return Session{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Session{}, fmt.Errorf("commit focus %s: %w", kind, err)
	}
	return session, nil
}

func (r *sqliteRepository) beginWrite(ctx context.Context) (*sql.Tx, error) {
	store, ok := r.db.(database.SQLTxExecutor)
	if !ok {
		return nil, errors.New("focus storage does not support transactions")
	}
	tx, err := store.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	// Acquire the SQLite writer before reading a revision or receipt.
	if _, err := tx.ExecContext(ctx, `UPDATE focus_sessions SET revision=revision WHERE 0`); err != nil {
		return nil, rollbackFocusWrite(tx, err)
	}
	return tx, nil
}

func rollbackFocusWrite(tx *sql.Tx, cause error) error {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return errors.Join(cause, fmt.Errorf("roll back focus write: %w", err))
	}
	return cause
}

func mapExclusiveError(err error) error {
	if strings.Contains(err.Error(), "focus session already current") || strings.Contains(err.Error(), "focus_sessions.state") {
		return ErrSessionConflict{"a session is already current"}
	}
	return err
}
