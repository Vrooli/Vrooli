package jobs

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"image-tools/internal/access"
)

const jobTimeFormat = time.RFC3339Nano
const maxJobPageSize = 500

var ErrInvalidListCursor = fmt.Errorf("jobs: invalid list cursor")

type jobListCursor struct {
	CreatedAt string `json:"created_at"`
	ID        string `json:"id"`
	Activity  bool   `json:"activity,omitempty"`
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
		`ALTER TABLE jobs ADD COLUMN owner_key TEXT NOT NULL DEFAULT 'personal-local-owner'`,
		`ALTER TABLE jobs ADD COLUMN actor_kind TEXT NOT NULL DEFAULT 'owner'`,
		`ALTER TABLE jobs ADD COLUMN caller_app TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil && !strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
			return fmt.Errorf("jobs: migrate schema: %w", err)
		}
	}
	return EnsureOwnerIndexes(ctx, s.db)
}

// EnsureOwnerIndexes runs after additive schema reconciliation on both the
// primary pool and fresh test pools. A retry key belongs to one owner.
func EnsureOwnerIndexes(ctx context.Context, db SQLExecutor) error {
	for _, stmt := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_jobs_owner_operation ON jobs(owner_key, client_operation_id) WHERE client_operation_id <> ''`,
		`DROP INDEX IF EXISTS idx_jobs_client_operation`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_owner_created ON jobs(owner_key, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_active ON jobs(owner_key,test_mode,julianday(created_at),id) WHERE ` + activeRows,
		`CREATE INDEX IF NOT EXISTS idx_jobs_charges ON jobs(julianday(finished_at) DESC,id) WHERE ` + chargeRows,
		`CREATE INDEX IF NOT EXISTS idx_jobs_activity ON jobs(owner_key,test_mode,` + finishedOrder + ` DESC,id DESC) WHERE ` + terminalRows,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("jobs: migrate owner index: %w", err)
		}
	}
	return nil
}

const insertJobSQL = `
INSERT INTO jobs (id, operation, lane, state, progress, message, error, result_ref, meta, payload, client_operation_id, request_fingerprint, execution_timeout_seconds, estimated_seconds, test_mode, created_at, started_at, finished_at, priority, owner_key, actor_kind, caller_app)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

func (s *store) insert(ctx context.Context, j Job) error {
	_, err := s.db.ExecContext(ctx, insertJobSQL,
		j.ID, j.Operation, string(j.Lane), string(j.State), j.Progress, j.Message, j.Error, j.ResultRef, encodeMeta(j.Meta),
		j.Payload, j.ClientOperationID, j.RequestFingerprint, j.ExecutionTimeoutSeconds, j.EstimatedSeconds, j.TestMode, j.CreatedAt.Format(jobTimeFormat), formatTimePtr(j.StartedAt), formatTimePtr(j.FinishedAt), string(normalizePriority(j.Priority)), access.Owner(ctx), access.Caller(ctx).Kind, access.Caller(ctx).App,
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

const selectJobColumns = `id, operation, lane, state, progress, message, error, result_ref, meta, payload, client_operation_id, request_fingerprint, execution_timeout_seconds, estimated_seconds, test_mode, created_at, started_at, finished_at, priority, owner_key, actor_kind, caller_app`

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
	// A retained output must keep its original cover even on a pre-decision job.
	if meta["sensitive"] == "true" {
		meta[MetaCover] = "true"
		meta[MetaCoverReason] = meta["sensitive_reason"]
		meta[MetaCoverRefs] = meta["sensitive_refs"]
	}
	return meta
}

func (s *store) get(ctx context.Context, id string) (Job, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+selectJobColumns+" FROM jobs WHERE id=? AND owner_key=? AND test_mode=?", id, access.Owner(ctx), database.IsTestMode(ctx))
	return scanJob(row)
}

func (s *store) getByClientOperation(ctx context.Context, operationID string) (Job, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+selectJobColumns+" FROM jobs WHERE client_operation_id=? AND owner_key=? AND test_mode=?", operationID, access.Owner(ctx), database.IsTestMode(ctx))
	return scanJob(row)
}

// All job collections use the same durable row projection. Each caller
// supplies its own visibility, ordering and page policy in SQL.
func (s *store) queryJobs(ctx context.Context, what, query string, args ...any) ([]Job, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("jobs: %s: %w", what, err)
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("jobs: %s rows: %w", what, err)
	}
	return out, nil
}

func (s *store) list(ctx context.Context, limit int) ([]Job, error) {
	if limit <= 0 {
		limit = 100
	}
	return s.queryJobs(ctx, "list", "SELECT "+selectJobColumns+" FROM jobs WHERE owner_key=? AND test_mode=? ORDER BY created_at DESC LIMIT ?", access.Owner(ctx), database.IsTestMode(ctx), limit)
}

func parseJobCursor(cursor string) (jobListCursor, error) {
	var anchor jobListCursor
	if cursor != "" {
		if len(cursor) > 1024 {
			return jobListCursor{}, ErrInvalidListCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(decoded, &anchor) != nil || anchor.ID == "" {
			return jobListCursor{}, ErrInvalidListCursor
		}
		if _, err := time.Parse(jobTimeFormat, anchor.CreatedAt); err != nil {
			return jobListCursor{}, ErrInvalidListCursor
		}
	}

	return anchor, nil
}

const activeRows = "state IN ('queued','admitting','running','canceling')"
const terminalRows = "state IN ('succeeded','failed','canceled')"

// Pre-migration jobs can have an empty finish time.
const finishedOrder = "julianday(coalesce(nullif(finished_at,''),created_at))"

func (s *store) listPage(ctx context.Context, limit int, cursor string) ([]Job, string, error) {
	return s.page(ctx, limit, cursor, false)
}

func (s *store) page(ctx context.Context, limit int, cursor string, activity bool) ([]Job, string, error) {
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, maxJobPageSize)
	anchor, err := parseJobCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if cursor != "" && activity != anchor.Activity {
		return nil, "", ErrInvalidListCursor
	}
	const scoped = "SELECT " + selectJobColumns + " FROM jobs WHERE owner_key=? AND test_mode=?"
	query, order := scoped, "julianday(created_at)"
	partition := []any{access.Owner(ctx), database.IsTestMode(ctx)}
	args := partition
	if activity {
		query += " AND " + terminalRows
		order = finishedOrder
	}
	if cursor != "" {
		query += " AND (" + order + ", id) < (julianday(?), ?)"
		args = append(args, anchor.CreatedAt, anchor.ID)
	}
	query += " ORDER BY " + order + " DESC, id DESC LIMIT ?"
	args = append(args, limit+1)
	if activity && cursor == "" {
		// One SQLite snapshot prevents a job finishing between two reads from
		// disappearing or being returned twice. The live portion is bounded by
		// queue capacity. Only the terminal portion spends the history limit.
		query = "SELECT * FROM (" + scoped + " AND " + activeRows + " ORDER BY julianday(created_at), id) UNION ALL SELECT * FROM (" + query + ")"
		args = append(partition, args...)
	}
	out, err := s.queryJobs(ctx, "list page", query, args...)
	if err != nil {
		return nil, "", err
	}
	if out == nil {
		return []Job{}, "", nil
	}
	if activity {
		for _, j := range out {
			if j.State.Terminal() {
				break
			}
			limit++
		}
	}
	if len(out) <= limit {
		return out, "", nil
	}
	out = out[:limit]
	last := out[len(out)-1]
	at := last.CreatedAt
	if activity && last.FinishedAt != nil {
		at = *last.FinishedAt
	}
	encoded, err := json.Marshal(jobListCursor{CreatedAt: at.UTC().Format(jobTimeFormat), ID: last.ID, Activity: activity})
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
	// Collapse references before applying the age and page bounds. A repeated
	// result is only eligible after its newest use ages out, with no pin on
	// any job or revision. Prefer the newest job as the preview identity.
	return s.queryJobs(ctx, "list retention candidates", `WITH refs AS (
		SELECT j.*,
			row_number() OVER (PARTITION BY owner_key,result_ref ORDER BY julianday(finished_at) DESC,id DESC) AS rank,
			max(CASE WHEN json_valid(meta) THEN
				(lower(trim(json_extract(meta,'$.retention_pinned')))='true' OR lower(trim(json_extract(meta,'$.pinned')))='true')
				ELSE 0 END) OVER (PARTITION BY owner_key,result_ref) AS pinned
		FROM jobs j WHERE (? OR owner_key=?) AND state=? AND result_ref LIKE 'out/%'
	) SELECT `+selectJobColumns+` FROM refs WHERE rank=1 AND COALESCE(pinned,0)=0
		AND finished_at<>'' AND julianday(finished_at)<julianday(?)
		AND NOT EXISTS (SELECT 1 FROM protected_output u WHERE u.owner_key=refs.owner_key AND u.ref=refs.result_ref
			AND (u.kept=1 OR julianday(u.last_used)>=julianday(?)))
		ORDER BY julianday(finished_at),id LIMIT ?`, !access.Shared(ctx), access.Owner(ctx), string(StateSucceeded), before.Format(jobTimeFormat), before.Format(jobTimeFormat), limit)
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
	return s.queryJobs(ctx, "list managed outputs", "SELECT "+selectJobColumns+" FROM jobs WHERE (? OR owner_key=?) AND state=? AND result_ref LIKE 'out/%' ORDER BY finished_at ASC LIMIT ?", !access.Shared(ctx), access.Owner(ctx), string(StateSucceeded), limit)
}

// listRouteRefusals returns the newest jobs, in any state, whose meta records a
// refused cloud route. The cloud cooldown reads it: the record is written to the
// job when the refusal happens, so the pause survives restarts and is shared by
// every waiting job. The time window is applied by the caller.
func (s *store) listRouteRefusals(ctx context.Context, limit int) ([]Job, error) {
	if limit <= 0 {
		limit = 50
	}
	return s.queryJobs(ctx, "list route refusals", "SELECT "+selectJobColumns+" FROM jobs WHERE meta LIKE '%route_cloud_refused_at%' ORDER BY created_at DESC LIMIT ?", limit)
}

// listNonTerminal returns jobs still queued/running (used at boot for recovery).
func (s *store) listNonTerminal(ctx context.Context) ([]Job, error) {
	return s.queryJobs(ctx, "list non-terminal", "SELECT "+selectJobColumns+" FROM jobs WHERE (? OR owner_key=?) AND state IN (?, ?, ?, ?)", !access.Shared(ctx), access.Owner(ctx), string(StateQueued), string(StateAdmitting), string(StateRunning), string(StateCanceling))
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
		&payload, &clientOperationID, &requestFingerprint, &j.ExecutionTimeoutSeconds, &j.EstimatedSeconds, &testMode, &createdAt, &startedAt, &finishedAt, &j.Priority, &j.Owner, &j.Caller.Kind, &j.Caller.App,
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
