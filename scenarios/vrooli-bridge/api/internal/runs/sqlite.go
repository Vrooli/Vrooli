package runs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"github.com/google/uuid"
)

// Migrations only require the shared query interface.
type SQLExecutor = database.SQLExecutor

type sqliteRepository struct {
	db    database.SQLTxExecutor
	clock schedule.Clock
}

// NewSQLiteRepository constructs the production Repository.
func NewSQLiteRepository(db database.SQLTxExecutor, clk schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clk}
}

// Compile-time guarantee.
var _ Repository = (*sqliteRepository)(nil)

// runTimeFormat sorts lexicographically in time order for a fixed zone, so a
// string range/order comparison is a correct filter — matching the wire format
// and the registry domain convention.
const runTimeFormat = time.RFC3339Nano

const (
	insertRunSQL = `
INSERT INTO runs (id, owner_id, request_id, request_fingerprint, node_id, scenario, verb, args, status, exit_code, timeout_seconds, created_at, started_at, finished_at, artifact_refs, queued_since, pushed_at, acked_at, delivery_attempts, last_delivery_error, delivery_lease_expires_at, cancel_requested_at, cancellation_confirmed, status_reason)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (owner_id, request_id) WHERE request_id <> '' DO NOTHING
`

	selectRunColumns = `
SELECT id, owner_id, request_id, request_fingerprint, node_id, scenario, verb, args, status, exit_code, timeout_seconds, created_at, started_at, finished_at, artifact_refs, queued_since, pushed_at, acked_at, delivery_attempts, last_delivery_error, delivery_lease_expires_at, cancel_requested_at, cancellation_confirmed, status_reason
FROM runs
`

	selectRunByIDSQL = selectRunColumns + `WHERE id = ?`

	updateRunSQL = `
UPDATE runs
SET status = ?, exit_code = ?, started_at = ?, finished_at = ?, artifact_refs = ?, queued_since = ?, pushed_at = ?, acked_at = ?, delivery_attempts = ?, last_delivery_error = ?, delivery_lease_expires_at = ?, cancel_requested_at = ?, cancellation_confirmed = ?, status_reason = ?
WHERE id = ? AND status = ?
`

	insertRunEventSQL = `
INSERT INTO run_events (run_id, sequence, kind, log_chunk, status, exit_code, artifact_ref, emitted_at)
SELECT id, ?, ?, ?, ?, ?, ?, ? FROM runs WHERE id=? AND (?=0 OR status=?)
ON CONFLICT(run_id, sequence) DO NOTHING
`

	listRunEventsSQL = `
SELECT run_id, sequence, kind, log_chunk, status, exit_code, artifact_ref, emitted_at
FROM run_events
WHERE run_id = ?
ORDER BY sequence ASC
LIMIT 10000
`

	insertDeliveryAckSQL = `
INSERT OR IGNORE INTO delivery_acks (frame_id, node_id, run_id, op_id, received_at)
VALUES (?, ?, ?, ?, ?)
`
)

func (s *sqliteRepository) Create(ctx context.Context, r Run) (Run, error) {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = s.clock.Now().UTC()
	}
	if r.Status == StatusUnspecified {
		r.Status = StatusQueued
	}
	if r.Status != StatusQueued {
		return Run{}, ErrInvalidRun{Field: "status", Reason: "new runs must start queued"}
	}
	if r.QueuedSince.IsZero() {
		r.QueuedSince = r.CreatedAt
	}
	args, err := marshalStrings(r.Args)
	if err != nil {
		return Run{}, fmt.Errorf("encode args: %w", err)
	}
	refs, err := marshalStrings(r.ArtifactRefs)
	if err != nil {
		return Run{}, fmt.Errorf("encode artifact_refs: %w", err)
	}
	result, err := s.db.ExecContext(ctx, insertRunSQL,
		r.ID, r.OwnerID, r.RequestID, r.RequestFingerprint, r.NodeID, r.Scenario, r.Verb, args, int(r.Status), r.ExitCode, r.TimeoutSeconds,
		r.CreatedAt.Format(runTimeFormat), formatNullableTime(r.StartedAt), formatNullableTime(r.FinishedAt), refs,
		formatNullableTime(r.QueuedSince), formatNullableTime(r.PushedAt), formatNullableTime(r.AckedAt), r.DeliveryAttempts,
		r.LastDeliveryError, formatNullableTime(r.DeliveryLeaseExpiresAt), formatNullableTime(r.CancelRequestedAt), r.CancellationConfirmed, r.StatusReason,
	)
	if err != nil {
		return Run{}, fmt.Errorf("insert run %q: %w", r.ID, err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return Run{}, fmt.Errorf("inspect run insert %q: %w", r.ID, err)
	}
	if inserted == 0 && r.RequestID != "" {
		existing, err := scanRun(s.db.QueryRowContext(ctx, selectRunColumns+`WHERE owner_id = ? AND request_id = ?`, r.OwnerID, r.RequestID))
		if err != nil {
			return Run{}, fmt.Errorf("read idempotent run for request %q: %w", r.RequestID, err)
		}
		if existing.RequestFingerprint != r.RequestFingerprint {
			return Run{}, ErrIdempotencyConflict{OwnerID: r.OwnerID, RequestID: r.RequestID}
		}
		existing.IdempotentReplay = true
		return existing, nil
	}
	return r, nil
}

func (s *sqliteRepository) Get(ctx context.Context, id string) (Run, error) {
	row := s.db.QueryRowContext(ctx, selectRunByIDSQL, id)
	r, err := scanRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrRunNotFound{ID: id}
	}
	if err != nil {
		return Run{}, fmt.Errorf("get run %q: %w", id, err)
	}
	return r, nil
}

func (s *sqliteRepository) List(ctx context.Context, filter ListFilter) ([]Run, error) {
	query := selectRunColumns
	args := make([]any, 0, len(filter.Statuses)+2)
	where := make([]string, 0, 2)
	if filter.NodeID != "" {
		where = append(where, "node_id = ?")
		args = append(args, filter.NodeID)
	}
	if len(filter.Statuses) > 0 {
		placeholders := make([]string, len(filter.Statuses))
		for i, status := range filter.Statuses {
			placeholders[i] = "?"
			args = append(args, int(status))
		}
		where = append(where, "status IN ("+strings.Join(placeholders, ",")+")")
	}
	if len(where) > 0 {
		query += "WHERE " + strings.Join(where, " AND ") + " "
	}
	query += `ORDER BY created_at DESC, id DESC`
	if filter.Limit > 0 {
		query += ` LIMIT ?`
		args = append(args, filter.Limit)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	defer rows.Close()

	var runs []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, fmt.Errorf("scan run: %w", err)
		}
		runs = append(runs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate runs: %w", err)
	}
	return runs, nil
}

func (s *sqliteRepository) Update(ctx context.Context, r Run) (Run, error) {
	existing, err := s.Get(ctx, r.ID)
	if err != nil {
		return Run{}, err
	}
	if err := ValidateStatusTransition(existing.Status, r.Status); err != nil {
		return Run{}, err
	}
	expectedStatus := existing.Status
	existing.Status = r.Status
	existing.ExitCode = r.ExitCode
	existing.StartedAt = r.StartedAt
	existing.FinishedAt = r.FinishedAt
	existing.ArtifactRefs = r.ArtifactRefs
	existing.QueuedSince = r.QueuedSince
	existing.PushedAt = r.PushedAt
	existing.AckedAt = r.AckedAt
	existing.DeliveryAttempts = r.DeliveryAttempts
	existing.LastDeliveryError = r.LastDeliveryError
	existing.DeliveryLeaseExpiresAt = r.DeliveryLeaseExpiresAt
	existing.CancelRequestedAt = r.CancelRequestedAt
	existing.CancellationConfirmed = r.CancellationConfirmed
	existing.StatusReason = r.StatusReason

	if err := updateRun(ctx, s.db, existing, expectedStatus); err != nil {
		return Run{}, err
	}
	return existing, nil
}

func updateRun(ctx context.Context, db database.SQLExecutor, existing Run, expectedStatus RunStatus) error {
	refs, err := marshalStrings(existing.ArtifactRefs)
	if err != nil {
		return fmt.Errorf("encode artifact_refs: %w", err)
	}
	result, err := db.ExecContext(ctx, updateRunSQL,
		int(existing.Status), existing.ExitCode,
		formatNullableTime(existing.StartedAt), formatNullableTime(existing.FinishedAt), refs,
		formatNullableTime(existing.QueuedSince), formatNullableTime(existing.PushedAt), formatNullableTime(existing.AckedAt), existing.DeliveryAttempts,
		existing.LastDeliveryError, formatNullableTime(existing.DeliveryLeaseExpiresAt), formatNullableTime(existing.CancelRequestedAt), existing.CancellationConfirmed, existing.StatusReason, existing.ID, int(expectedStatus),
	)
	if err != nil {
		return fmt.Errorf("update run %q: %w", existing.ID, err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count updated run %q: %w", existing.ID, err)
	}
	if updated != 1 {
		return ErrInvalidRun{Field: "status", Reason: "run changed before its status update was saved"}
	}
	return nil
}

func (s *sqliteRepository) AppendEvent(ctx context.Context, ev RunEvent) error {
	_, err := insertEvent(ctx, s.db, ev, StatusUnspecified)
	return err
}

// ApplyEvent keeps the common log-only path to one conditional insert.
// Lifecycle events and their state changes share a single transaction.
func (s *sqliteRepository) ApplyEvent(ctx context.Context, ev RunEvent, expected RunStatus, next *Run) (bool, error) {
	if next == nil {
		return insertEvent(ctx, s.db, ev, expected)
	}
	if next.ID != ev.RunID {
		return false, ErrInvalidRun{Field: "run_id", Reason: "event belongs to another run"}
	}
	if err := ValidateStatusTransition(expected, next.Status); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	inserted, err := insertEvent(ctx, tx, ev, expected)
	if err != nil || !inserted {
		return false, err
	}
	if err := updateRun(ctx, tx, *next, expected); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func insertEvent(ctx context.Context, db database.SQLExecutor, ev RunEvent, expected RunStatus) (bool, error) {
	result, err := db.ExecContext(ctx, insertRunEventSQL, ev.Sequence, int(ev.Kind), ev.LogChunk, ev.Status, ev.ExitCode, ev.ArtifactRef,
		formatNullableTime(ev.EmittedAt), ev.RunID, int(expected), int(expected))
	if err != nil {
		return false, fmt.Errorf("append event for run %q: %w", ev.RunID, err)
	}
	rows, err := result.RowsAffected()
	if err != nil || rows > 0 {
		return rows > 0, err
	}
	// The state changed during ingestion or this event number was used.
	// Only an identical payload is an idempotent duplicate.
	var old RunEvent
	err = db.QueryRowContext(ctx, `SELECT kind, log_chunk, status, exit_code, artifact_ref FROM run_events WHERE run_id=? AND sequence=?`,
		ev.RunID, ev.Sequence).Scan(&old.Kind, &old.LogChunk, &old.Status, &old.ExitCode, &old.ArtifactRef)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrEventStateChanged
	}
	if err != nil {
		return false, err
	}
	return false, ev.CheckDuplicate(old)
}

func (s *sqliteRepository) Recorded(ctx context.Context, ev RunEvent) (bool, error) {
	var recorded bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM run_events
		WHERE run_id=? AND sequence=? AND kind=? AND exit_code=? AND emitted_at=?
		AND log_chunk=? AND status=? AND artifact_ref=?)`,
		ev.RunID, ev.Sequence, int(ev.Kind), ev.ExitCode, formatNullableTime(ev.EmittedAt),
		ev.LogChunk, ev.Status, ev.ArtifactRef).Scan(&recorded)
	return recorded, err
}

func (s *sqliteRepository) ListEvents(ctx context.Context, runID string) ([]RunEvent, error) {
	rows, err := s.db.QueryContext(ctx, listRunEventsSQL, runID)
	if err != nil {
		return nil, fmt.Errorf("list events for run %q: %w", runID, err)
	}
	defer rows.Close()

	var events []RunEvent
	for rows.Next() {
		var (
			ev         RunEvent
			kind       int
			emittedRaw string
		)
		if err := rows.Scan(&ev.RunID, &ev.Sequence, &kind, &ev.LogChunk, &ev.Status, &ev.ExitCode, &ev.ArtifactRef, &emittedRaw); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		ev.Kind = EventKind(kind)
		if ev.EmittedAt, err = parseNullableTime(emittedRaw); err != nil {
			return nil, fmt.Errorf("parse emitted_at %q: %w", emittedRaw, err)
		}
		events = append(events, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate events: %w", err)
	}
	return events, nil
}

func (s *sqliteRepository) RecordDeliveryAck(ctx context.Context, ack DeliveryAck) error {
	if ack.NodeID == "" || ack.FrameID == "" {
		return fmt.Errorf("delivery acknowledgement requires node_id and frame_id")
	}
	if ack.ReceivedAt.IsZero() {
		ack.ReceivedAt = s.clock.Now().UTC()
	}
	if _, err := s.db.ExecContext(ctx, insertDeliveryAckSQL,
		ack.FrameID, ack.NodeID, ack.RunID, ack.OpID, ack.ReceivedAt.Format(runTimeFormat)); err != nil {
		return fmt.Errorf("record delivery acknowledgement %q: %w", ack.FrameID, err)
	}
	return nil
}

// rowScanner unifies *sql.Row and *sql.Rows under their common Scan surface.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanRun(sc rowScanner) (Run, error) {
	var (
		r           Run
		argsRaw     string
		status      int
		createdRaw  string
		startedRaw  string
		finishedRaw string
		refsRaw     string
		queuedRaw   string
		pushedRaw   string
		ackedRaw    string
		leaseRaw    string
		cancelRaw   string
		cancelled   bool
		reason      string
	)
	if err := sc.Scan(&r.ID, &r.OwnerID, &r.RequestID, &r.RequestFingerprint, &r.NodeID, &r.Scenario, &r.Verb, &argsRaw, &status, &r.ExitCode,
		&r.TimeoutSeconds, &createdRaw, &startedRaw, &finishedRaw, &refsRaw, &queuedRaw, &pushedRaw, &ackedRaw,
		&r.DeliveryAttempts, &r.LastDeliveryError, &leaseRaw, &cancelRaw, &cancelled, &reason); err != nil {
		return Run{}, err
	}
	r.Status = RunStatus(status)
	if !r.Status.Valid() {
		return Run{}, ErrInvalidRun{Field: "status", Reason: fmt.Sprintf("unknown persisted status %d", status)}
	}

	args, err := unmarshalStrings(argsRaw)
	if err != nil {
		return Run{}, fmt.Errorf("decode args: %w", err)
	}
	refs, err := unmarshalStrings(refsRaw)
	if err != nil {
		return Run{}, fmt.Errorf("decode artifact_refs: %w", err)
	}
	r.Args = args
	r.ArtifactRefs = refs

	if r.CreatedAt, err = time.Parse(runTimeFormat, createdRaw); err != nil {
		return Run{}, fmt.Errorf("parse created_at %q: %w", createdRaw, err)
	}
	if r.StartedAt, err = parseNullableTime(startedRaw); err != nil {
		return Run{}, fmt.Errorf("parse started_at %q: %w", startedRaw, err)
	}
	if r.FinishedAt, err = parseNullableTime(finishedRaw); err != nil {
		return Run{}, fmt.Errorf("parse finished_at %q: %w", finishedRaw, err)
	}
	if r.QueuedSince, err = parseNullableTime(queuedRaw); err != nil {
		return Run{}, fmt.Errorf("parse queued_since %q: %w", queuedRaw, err)
	}
	if r.PushedAt, err = parseNullableTime(pushedRaw); err != nil {
		return Run{}, fmt.Errorf("parse pushed_at %q: %w", pushedRaw, err)
	}
	if r.AckedAt, err = parseNullableTime(ackedRaw); err != nil {
		return Run{}, fmt.Errorf("parse acked_at %q: %w", ackedRaw, err)
	}
	if r.DeliveryLeaseExpiresAt, err = parseNullableTime(leaseRaw); err != nil {
		return Run{}, fmt.Errorf("parse delivery_lease_expires_at %q: %w", leaseRaw, err)
	}
	if r.CancelRequestedAt, err = parseNullableTime(cancelRaw); err != nil {
		return Run{}, fmt.Errorf("parse cancel_requested_at %q: %w", cancelRaw, err)
	}
	r.CancellationConfirmed = cancelled
	r.StatusReason = reason
	return r, nil
}

// marshalStrings encodes a string slice as a JSON array, normalising nil to
// "[]" so the column never holds NULL/"".
func marshalStrings(v []string) (string, error) {
	if v == nil {
		v = []string{}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func unmarshalStrings(raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// formatNullableTime renders a zero time as "" (the column default) so absence
// is distinguishable from a real timestamp.
func formatNullableTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(runTimeFormat)
}

func parseNullableTime(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	return time.Parse(runTimeFormat, raw)
}
