package restores

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vrooli/api-core/database"
	"strings"
	"time"

	"github.com/vrooli/api-core/schedule"

	"github.com/google/uuid"
)

// SQLExecutor is the shared database surface the repository depends on.
type sqliteRepository struct {
	db    database.SQLExecutor
	clock schedule.Clock
}

// NewSQLiteRepository constructs the production Repository.
func NewSQLiteRepository(db database.SQLExecutor, clk schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clk}
}

var _ Repository = (*sqliteRepository)(nil)

const restoreTimeFormat = time.RFC3339Nano

// restoreColumns are the columns scanRestore reads, in its order.
const restoreColumns = `id, target_id, destination_id, snapshot_id, mode, status, location, checksum,
	last_verified_at, requested_at, finished_at, error, updated_at, cancel_requested_at, cancel_reason,
	started_at, bytes, limit_seconds, cut_off`

func (s *sqliteRepository) CreateRestore(ctx context.Context, r Restore) (Restore, error) {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	if r.RequestedAt.IsZero() {
		r.RequestedAt = s.clock.Now().UTC()
	}
	if r.Status == "" {
		r.Status = RestoreRequested
	}
	if r.UpdatedAt.IsZero() {
		r.UpdatedAt = s.clock.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO restores
			(id, target_id, destination_id, snapshot_id, mode, status, location, checksum,
			 last_verified_at, requested_at, finished_at, error, updated_at, cancel_requested_at, cancel_reason,
			 started_at, bytes, limit_seconds, cut_off)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.TargetID, r.DestinationID, r.SnapshotID,
		string(r.Mode), string(r.Status),
		r.Location, r.Checksum,
		formatTime(r.LastVerifiedAt), r.RequestedAt.UTC().Format(restoreTimeFormat),
		formatTime(r.FinishedAt), r.Error, formatTime(r.UpdatedAt), formatTime(r.CancelRequestedAt), r.CancelReason,
		formatTime(r.StartedAt), r.Bytes, wholeSeconds(r.Limit), string(r.CutOff),
	)
	if err != nil {
		return Restore{}, fmt.Errorf("insert restore: %w", err)
	}
	return r, nil
}

func (s *sqliteRepository) RequestVerifyCancellation(ctx context.Context, id string, expectedRequestedAt, requestedAt time.Time, reason string) (Restore, error) {
	if expectedRequestedAt.IsZero() || requestedAt.IsZero() || strings.TrimSpace(reason) == "" {
		return Restore{}, fmt.Errorf("restore cancellation requires request identity, timestamp, and reason")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE restores
		SET cancel_requested_at = ?, cancel_reason = ?, updated_at = ?
		WHERE id = ? AND mode = ? AND requested_at = ? AND status IN (?, ?, ?)
		  AND cancel_requested_at = ''`,
		formatTime(requestedAt), reason, formatTime(requestedAt), id, string(ModeVerify), formatTime(expectedRequestedAt),
		string(RestoreRequested), string(RestoreRestoring), string(RestoreVerifying))
	if err != nil {
		return Restore{}, fmt.Errorf("persist cancellation request for restore %q: %w", id, err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return Restore{}, fmt.Errorf("check cancellation request for restore %q: %w", id, err)
	}
	current, getErr := s.GetRestore(ctx, id)
	if getErr != nil {
		return Restore{}, getErr
	}
	if rows == 1 || (!current.CancelRequestedAt.IsZero() && current.CancelReason == reason && current.RequestedAt.Equal(expectedRequestedAt)) {
		return current, nil
	}
	return Restore{}, ErrRestoreCancellationPrecondition{ID: id, Reason: "restore changed or cancellation intent conflicts with stored state"}
}

func (s *sqliteRepository) UpdateRestoreStatus(ctx context.Context, id string, event RestoreEvent) error {
	return s.transitionRestore(ctx, id, event, func(next, current RestoreStatus) error {
		if terminal(next) {
			return fmt.Errorf("non-terminal restore update cannot persist terminal state %q", next)
		}
		now := formatTime(s.clock.Now().UTC())
		result, err := s.db.ExecContext(ctx,
			`UPDATE restores SET status = ?, started_at = ?, updated_at = ? WHERE id = ? AND status = ?`,
			string(next), now, now, id, string(current),
		)
		return requireRestoreTransitionWrite(result, err, id, current, event)
	})
}

func (s *sqliteRepository) FinishRestore(ctx context.Context, id string, event RestoreEvent, checksum string, lastVerifiedAt, finishedAt time.Time, errMsg string) error {
	return s.transitionRestore(ctx, id, event, func(next, current RestoreStatus) error {
		if !terminal(next) {
			return fmt.Errorf("finish restore requires terminal state, got %q", next)
		}
		candidate := Restore{Status: next, Checksum: checksum, LastVerifiedAt: lastVerifiedAt}
		if err := CheckInvariants(candidate); err != nil {
			return err
		}
		result, err := s.db.ExecContext(ctx,
			`UPDATE restores SET status = ?, checksum = ?, last_verified_at = ?, finished_at = ?, error = ?, updated_at = ? WHERE id = ? AND status = ?`,
			string(next), checksum, formatTime(lastVerifiedAt), formatTime(finishedAt), errMsg, formatTime(s.clock.Now().UTC()), id, string(current),
		)
		return requireRestoreTransitionWrite(result, err, id, current, event)
	})
}

// transitionRestore reads the stored source state, applies the lifecycle owner,
// then lets the caller persist with a compare-and-swap predicate. The final
// UPDATE prevents concurrent workers from overwriting a newer state.
func (s *sqliteRepository) transitionRestore(ctx context.Context, id string, event RestoreEvent, persist func(next, current RestoreStatus) error) error {
	var currentText string
	err := s.db.QueryRowContext(ctx, `SELECT status FROM restores WHERE id = ?`, id).Scan(&currentText)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRestoreNotFound{ID: id}
	}
	if err != nil {
		return fmt.Errorf("read restore %q before transition: %w", id, err)
	}
	current := RestoreStatus(currentText)
	record := Restore{Status: current}
	if err := record.Transition(event); err != nil {
		return err
	}
	return persist(record.Status, current)
}

func requireRestoreTransitionWrite(result sql.Result, err error, id string, from RestoreStatus, event RestoreEvent) error {
	if err != nil {
		return fmt.Errorf("persist restore %q transition from %q via %q: %w", id, from, event, err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check restore %q transition write: %w", id, err)
	}
	if rows != 1 {
		return fmt.Errorf("restore %q changed after reading state %q; transition via %q was not applied", id, from, event)
	}
	return nil
}

func (s *sqliteRepository) RecordCutOff(ctx context.Context, id string, why CutOff) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE restores SET cut_off = ? WHERE id = ? AND mode = ? AND status IN (?, ?)`,
		string(why), id, string(ModeVerify), string(RestoreRequested), string(RestoreVerifying)); err != nil {
		return fmt.Errorf("record why restore %q was cut off: %w", id, err)
	}
	return nil
}

func (s *sqliteRepository) LastMeasured(ctx context.Context, destinationID string, atLeast int64, limit int) ([]Restore, error) {
	return s.queryRestores(ctx, `SELECT `+restoreColumns+` FROM restores
		WHERE destination_id = ? AND mode = ? AND status = ? AND started_at <> '' AND bytes >= ?
		ORDER BY finished_at DESC, id DESC LIMIT ?`,
		destinationID, string(ModeVerify), string(RestoreVerified), atLeast, limit)
}

func (s *sqliteRepository) queryRestores(ctx context.Context, query string, args ...any) ([]Restore, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list restores: %w", err)
	}
	defer rows.Close()
	var out []Restore
	for rows.Next() {
		r, err := scanRestore(rows)
		if err != nil {
			return nil, fmt.Errorf("scan restore: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate restores: %w", err)
	}
	return out, nil
}

func (s *sqliteRepository) ListNonTerminalRestores(ctx context.Context) ([]Restore, error) {
	return s.queryRestores(ctx,
		`SELECT `+restoreColumns+` FROM restores WHERE status IN (?, ?, ?) ORDER BY requested_at ASC, id ASC`,
		string(RestoreRequested), string(RestoreRestoring), string(RestoreVerifying))
}

func (s *sqliteRepository) GetRestore(ctx context.Context, id string) (Restore, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+restoreColumns+`
		 FROM restores WHERE id = ?`, id)
	r, err := scanRestore(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Restore{}, ErrRestoreNotFound{ID: id}
	}
	if err != nil {
		return Restore{}, fmt.Errorf("get restore %q: %w", id, err)
	}
	return r, nil
}

func (s *sqliteRepository) ListRestores(ctx context.Context, targetID string, limit int) ([]Restore, error) {
	if limit <= 0 {
		return nil, nil
	}
	return s.queryRestores(ctx,
		`SELECT `+restoreColumns+` FROM restores WHERE ? = '' OR target_id = ? ORDER BY requested_at DESC, id DESC LIMIT ?`,
		targetID, targetID, limit)
}

func (s *sqliteRepository) LastVerifiedByTarget(ctx context.Context, targetIDs []string) ([]VerifiedStatus, error) {
	// Newest verified-first; the first row seen per target is its latest verify.
	query := `
SELECT target_id, last_verified_at, snapshot_id
FROM restores
WHERE status = ? AND mode = ? %s
ORDER BY last_verified_at DESC, id DESC`
	where := ""
	args := []any{string(RestoreVerified), string(ModeVerify)}
	if len(targetIDs) > 0 {
		where = "AND target_id IN (" + placeholders(len(targetIDs)) + ")"
		for _, id := range targetIDs {
			args = append(args, id)
		}
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(query, where), args...)
	if err != nil {
		return nil, fmt.Errorf("last verified by target: %w", err)
	}
	defer rows.Close()

	seen := map[string]struct{}{}
	var out []VerifiedStatus
	for rows.Next() {
		var targetID, verifiedRaw, snapshotID string
		if err := rows.Scan(&targetID, &verifiedRaw, &snapshotID); err != nil {
			return nil, fmt.Errorf("scan verified status: %w", err)
		}
		if _, ok := seen[targetID]; ok {
			continue // first row per target is the latest verify
		}
		seen[targetID] = struct{}{}
		out = append(out, VerifiedStatus{
			TargetID:       targetID,
			LastVerifiedAt: parseTime(verifiedRaw),
			SnapshotID:     snapshotID,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate verified statuses: %w", err)
	}
	return out, nil
}

func (s *sqliteRepository) LastVerifiedByTargetDestination(ctx context.Context, targetIDs []string) ([]DestinationVerifiedStatus, error) {
	query := `
SELECT target_id, destination_id, last_verified_at, snapshot_id
FROM restores
WHERE status = ? AND mode = ? %s
ORDER BY last_verified_at DESC, id DESC`
	where := ""
	args := []any{string(RestoreVerified), string(ModeVerify)}
	if len(targetIDs) > 0 {
		where = "AND target_id IN (" + placeholders(len(targetIDs)) + ")"
		for _, id := range targetIDs {
			args = append(args, id)
		}
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(query, where), args...)
	if err != nil {
		return nil, fmt.Errorf("last verified by target and destination: %w", err)
	}
	defer rows.Close()
	seen := map[string]struct{}{}
	var out []DestinationVerifiedStatus
	for rows.Next() {
		var status DestinationVerifiedStatus
		var verifiedRaw string
		if err := rows.Scan(&status.TargetID, &status.DestinationID, &verifiedRaw, &status.SnapshotID); err != nil {
			return nil, fmt.Errorf("scan destination verified status: %w", err)
		}
		key := status.TargetID + "\x00" + status.DestinationID
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		status.LastVerifiedAt = parseTime(verifiedRaw)
		out = append(out, status)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate destination verified statuses: %w", err)
	}
	return out, nil
}

// placeholders returns "?,?,…" with n placeholders for an IN clause.
func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

type rowScanner interface{ Scan(dest ...any) error }

func scanRestore(sc rowScanner) (Restore, error) {
	var (
		r                                                                          Restore
		mode, status                                                               string
		lastVerifiedRaw, requestedRaw, finishedRaw, updatedRaw, cancelRequestedRaw string
		startedRaw, cutOff                                                         string
		limitSeconds                                                               int64
	)
	if err := sc.Scan(
		&r.ID, &r.TargetID, &r.DestinationID, &r.SnapshotID,
		&mode, &status,
		&r.Location, &r.Checksum,
		&lastVerifiedRaw, &requestedRaw, &finishedRaw, &r.Error, &updatedRaw, &cancelRequestedRaw, &r.CancelReason,
		&startedRaw, &r.Bytes, &limitSeconds, &cutOff,
	); err != nil {
		return Restore{}, err
	}
	r.Mode = RestoreMode(mode)
	r.Status = RestoreStatus(status)
	r.LastVerifiedAt = parseTime(lastVerifiedRaw)
	r.RequestedAt = parseTime(requestedRaw)
	r.FinishedAt = parseTime(finishedRaw)
	r.UpdatedAt = parseTime(updatedRaw)
	r.CancelRequestedAt = parseTime(cancelRequestedRaw)
	r.StartedAt = parseTime(startedRaw)
	r.Limit = time.Duration(limitSeconds) * time.Second
	r.CutOff = CutOff(cutOff)
	return r, nil
}

// wholeSeconds rounds up, so that a short limit is not read back as none.
func wholeSeconds(d time.Duration) int64 { return int64((d + time.Second - 1) / time.Second) }

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(restoreTimeFormat)
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(restoreTimeFormat, s)
	if err != nil {
		return time.Time{}
	}
	return t
}
