package jobs

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const jobTimeFormat = time.RFC3339Nano
const maxJobPageSize = 500

var ErrInvalidListCursor = fmt.Errorf("jobs: invalid list cursor")

type jobListCursor struct {
	CreatedAt string `json:"created_at"`
	ID        string `json:"id"`
}

// SQLExecutor is the narrow database surface the store depends on. Both *sql.DB
// (unit tests) and *database.RoutedDB (production) satisfy it.
type SQLExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// store persists Job records.
type store struct {
	db SQLExecutor
}

func newStore(db SQLExecutor) *store { return &store{db: db} }

// migrate adds columns to an install created before they existed. SQLite has no
// ADD COLUMN IF NOT EXISTS, so a duplicate-column error is the steady state
// rather than a failure. Without this a running install keeps the old table —
// CREATE TABLE IF NOT EXISTS is a no-op there — and every insert fails on the
// column count.
func (s *store) migrate(ctx context.Context) error {
	for _, stmt := range []string{
		`ALTER TABLE jobs ADD COLUMN meta TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE jobs ADD COLUMN client_operation_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE jobs ADD COLUMN request_fingerprint TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE jobs ADD COLUMN execution_timeout_seconds INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE jobs ADD COLUMN test_mode INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE jobs ADD COLUMN priority TEXT NOT NULL DEFAULT 'service'`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil && !strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
			return fmt.Errorf("jobs: migrate schema: %w", err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS idx_jobs_client_operation ON jobs(client_operation_id) WHERE client_operation_id <> ''`); err != nil {
		return fmt.Errorf("jobs: migrate operation index: %w", err)
	}
	return nil
}

const insertJobSQL = `
INSERT INTO jobs (id, operation, lane, state, progress, message, error, result_ref, meta, payload, client_operation_id, request_fingerprint, execution_timeout_seconds, estimated_seconds, test_mode, created_at, started_at, finished_at, priority)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

func (s *store) insert(ctx context.Context, j Job) error {
	_, err := s.db.ExecContext(ctx, insertJobSQL,
		j.ID, j.Operation, string(j.Lane), string(j.State), j.Progress, j.Message, j.Error, j.ResultRef, encodeMeta(j.Meta),
		j.Payload, j.ClientOperationID, j.RequestFingerprint, j.ExecutionTimeoutSeconds, j.EstimatedSeconds, j.TestMode, j.CreatedAt.Format(jobTimeFormat), formatTimePtr(j.StartedAt), formatTimePtr(j.FinishedAt), string(normalizePriority(j.Priority)),
	)
	if err != nil {
		return fmt.Errorf("jobs: insert: %w", err)
	}
	return nil
}

const updateJobSQL = `
UPDATE jobs SET state=?, progress=?, message=?, error=?, result_ref=?, meta=?, started_at=?, finished_at=?, lane=?, payload=?, estimated_seconds=?
WHERE id=?`

func (s *store) update(ctx context.Context, j Job) error {
	_, err := s.db.ExecContext(ctx, updateJobSQL,
		string(j.State), j.Progress, j.Message, j.Error, j.ResultRef, encodeMeta(j.Meta),
		formatTimePtr(j.StartedAt), formatTimePtr(j.FinishedAt), string(j.Lane), j.Payload, j.EstimatedSeconds, j.ID,
	)
	if err != nil {
		return fmt.Errorf("jobs: update: %w", err)
	}
	return nil
}

const selectJobColumns = `id, operation, lane, state, progress, message, error, result_ref, meta, payload, client_operation_id, request_fingerprint, execution_timeout_seconds, estimated_seconds, test_mode, created_at, started_at, finished_at, priority`

// encodeMeta stores an absent map as the empty string rather than "{}" so a row
// that carries no backend record is distinguishable from one that carries an
// empty record, which is the same distinction aigateway.MetaCostUSD is written
// to preserve: "cost nothing" and "nobody reported a cost" are different facts.
func encodeMeta(meta map[string]string) string {
	if len(meta) == 0 {
		return ""
	}
	encoded, err := json.Marshal(meta)
	if err != nil {
		// Unreachable: a map[string]string always marshals.
		return ""
	}
	return string(encoded)
}

func decodeMeta(raw string) map[string]string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var meta map[string]string
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return nil
	}
	return meta
}

func (s *store) get(ctx context.Context, id string) (Job, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+selectJobColumns+" FROM jobs WHERE id=?", id)
	return scanJob(row)
}

func (s *store) getByClientOperation(ctx context.Context, operationID string) (Job, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+selectJobColumns+" FROM jobs WHERE client_operation_id=?", operationID)
	return scanJob(row)
}

func (s *store) list(ctx context.Context, limit int) ([]Job, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+selectJobColumns+" FROM jobs ORDER BY created_at DESC LIMIT ?", limit)
	if err != nil {
		return nil, fmt.Errorf("jobs: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("jobs: list rows: %w", err)
	}
	return out, nil
}

func (s *store) listPage(ctx context.Context, limit int, cursor string) ([]Job, string, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > maxJobPageSize {
		limit = maxJobPageSize
	}
	var anchor jobListCursor
	if cursor != "" {
		if len(cursor) > 1024 {
			return nil, "", ErrInvalidListCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(decoded, &anchor) != nil || anchor.ID == "" {
			return nil, "", ErrInvalidListCursor
		}
		if _, err := time.Parse(jobTimeFormat, anchor.CreatedAt); err != nil {
			return nil, "", ErrInvalidListCursor
		}
	}

	query := "SELECT " + selectJobColumns + " FROM jobs"
	args := []any{}
	if cursor != "" {
		query += " WHERE julianday(created_at) < julianday(?) OR (julianday(created_at) = julianday(?) AND id < ?)"
		args = append(args, anchor.CreatedAt, anchor.CreatedAt, anchor.ID)
	}
	query += " ORDER BY julianday(created_at) DESC, id DESC LIMIT ?"
	args = append(args, limit+1)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("jobs: list page: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]Job, 0, limit+1)
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, job)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("jobs: list page rows: %w", err)
	}
	if len(out) <= limit {
		return out, "", nil
	}
	out = out[:limit]
	last := out[len(out)-1]
	encoded, err := json.Marshal(jobListCursor{CreatedAt: last.CreatedAt.UTC().Format(jobTimeFormat), ID: last.ID})
	if err != nil {
		return nil, "", fmt.Errorf("jobs: encode list cursor: %w", err)
	}
	return out, base64.RawURLEncoding.EncodeToString(encoded), nil
}

// listRetentionCandidates returns the oldest terminal jobs whose managed
// output is eligible for owner-side retention. The query deliberately requires
// an out/ blob reference: inputs, conditioning assets, model-install paths,
// and caller-owned absolute paths are not reclaimable through this owner.
func (s *store) listRetentionCandidates(ctx context.Context, before time.Time, limit int) ([]Job, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+selectJobColumns+" FROM jobs WHERE state=? AND result_ref LIKE 'out/%' AND finished_at<>'' AND finished_at<? ORDER BY finished_at ASC LIMIT ?", string(StateSucceeded), before.Format(jobTimeFormat), limit)
	if err != nil {
		return nil, fmt.Errorf("jobs: list retention candidates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("jobs: list retention candidates rows: %w", err)
	}
	return out, nil
}

// listManagedOutputs returns every successful job that owns a managed out/
// blob, oldest first. Unlike listRetentionCandidates it applies no age cutoff:
// the owner retention loop compares parsed times in Go (stored offsets vary, so
// a lexical SQL comparison is only approximate) and needs every reference to a
// shared content-addressed key to decide its effective age.
func (s *store) listManagedOutputs(ctx context.Context, limit int) ([]Job, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+selectJobColumns+" FROM jobs WHERE state=? AND result_ref LIKE 'out/%' ORDER BY finished_at ASC LIMIT ?", string(StateSucceeded), limit)
	if err != nil {
		return nil, fmt.Errorf("jobs: list managed outputs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("jobs: list managed outputs rows: %w", err)
	}
	return out, nil
}

// listCostRecords returns the newest finished jobs whose meta mentions a
// recorded cost. The spend ledger reads it: a succeeded job carries cost_usd,
// and a failed one may carry known per-attempt costs in its gateway evidence.
// The time window is applied by the caller on parsed timestamps because stored
// offsets vary and a lexical SQL comparison is only approximate.
func (s *store) listCostRecords(ctx context.Context, limit int) ([]Job, error) {
	if limit <= 0 {
		limit = 1000
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+selectJobColumns+" FROM jobs WHERE finished_at<>'' AND meta LIKE '%cost_usd%' ORDER BY created_at DESC LIMIT ?", limit)
	if err != nil {
		return nil, fmt.Errorf("jobs: list cost records: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("jobs: list cost records rows: %w", err)
	}
	return out, nil
}

// listRouteRefusals returns the newest jobs, in any state, whose meta records a
// refused cloud route. The cloud cooldown reads it: the record is written to the
// job when the refusal happens, so the pause survives restarts and is shared by
// every waiting job. The time window is applied by the caller.
func (s *store) listRouteRefusals(ctx context.Context, limit int) ([]Job, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+selectJobColumns+" FROM jobs WHERE meta LIKE '%route_cloud_refused_at%' ORDER BY created_at DESC LIMIT ?", limit)
	if err != nil {
		return nil, fmt.Errorf("jobs: list route refusals: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// listNonTerminal returns jobs still queued/running (used at boot for recovery).
func (s *store) listNonTerminal(ctx context.Context) ([]Job, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+selectJobColumns+" FROM jobs WHERE state IN (?, ?, ?, ?)", string(StateQueued), string(StateAdmitting), string(StateRunning), string(StateCanceling))
	if err != nil {
		return nil, fmt.Errorf("jobs: list non-terminal: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanJob(sc scanner) (Job, error) {
	var (
		j                                     Job
		lane, state                           string
		createdAt                             string
		startedAt, finishedAt                 string
		meta                                  string
		clientOperationID, requestFingerprint string
		payload                               []byte
		testMode                              bool
	)
	if err := sc.Scan(
		&j.ID, &j.Operation, &lane, &state, &j.Progress, &j.Message, &j.Error, &j.ResultRef, &meta,
		&payload, &clientOperationID, &requestFingerprint, &j.ExecutionTimeoutSeconds, &j.EstimatedSeconds, &testMode, &createdAt, &startedAt, &finishedAt, &j.Priority,
	); err != nil {
		return Job{}, fmt.Errorf("jobs: scan: %w", err)
	}
	j.Lane = Lane(lane)
	j.State = State(state)
	j.Meta = decodeMeta(meta)
	j.Payload = payload
	j.ClientOperationID = clientOperationID
	j.RequestFingerprint = requestFingerprint
	j.TestMode = testMode
	t, err := time.Parse(jobTimeFormat, createdAt)
	if err != nil {
		return Job{}, fmt.Errorf("jobs: parse created_at: %w", err)
	}
	j.CreatedAt = t
	j.StartedAt = parseTimePtr(startedAt)
	j.FinishedAt = parseTimePtr(finishedAt)
	return j, nil
}

func formatTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Format(jobTimeFormat)
}

func parseTimePtr(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(jobTimeFormat, s)
	if err != nil {
		return nil
	}
	return &t
}
