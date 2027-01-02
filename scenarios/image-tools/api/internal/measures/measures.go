// Package measures records runtime and model usage in the evidence store.
// Each terminal job contributes a trace for its owner. Storage policy can read
// last-use dates across owners without exposing another person's job details.
package measures

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"image-tools/internal/access"
)

// SQLExecutor is the narrow DB surface the recorder needs. Both *sql.DB (tests)
// and *database.RoutedDB (production) satisfy it.
type SQLExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Sample is one recorded operation execution.
type Sample struct {
	Operation    string
	ModelID      string // "" when not model-backed (deterministic ops)
	Tier         string // provider tier (local-gpu/local-cpu/byok); "" when n/a
	State        string // terminal state: succeeded/failed/canceled
	DurationMS   int64  // run wall-clock (StartedAt → FinishedAt)
	QueueWaitMS  int64  // CreatedAt → StartedAt
	FallbackUsed bool   // true when the chosen tier was not the preferred local-gpu
}

// JobTrace is one terminal job trace row. It is intentionally denormalized for
// operator/debug reads: a single row answers what ran, which model/backend/tier
// was selected, and how much time was spent queued vs running.
type JobTrace struct {
	FallbackUsed bool
	JobID        string
	Operation    string
	ModelID      string
	Backend      string
	Tier         string
	Lane         string
	State        string
	DurationMS   int64
	QueueWaitMS  int64
	ResultRef    string
	Error        string
	// FailureKind is jobs.FailureKind as text for a failed job ("" when it succeeded or
	// predates the record, which reads as a fault).
	FailureKind string
}

// ModelUsage is derived only from successful, durable model-backed job traces.
// Models with no row are intentionally absent so callers can report use as
// unknown instead of guessing that an unobserved model is unused.
type ModelUsage struct {
	ModelID          string `json:"model_id"`
	SuccessfulJobs   int64  `json:"successful_jobs"`
	LastSuccessfulAt string `json:"last_successful_at"`
	LastOperation    string `json:"last_operation"`
	LastTier         string `json:"last_tier"`
}

// Recorder persists samples and answers aggregate queries.
type Recorder struct {
	db  SQLExecutor
	now func() time.Time
}

// NewRecorder constructs a Recorder over db.
func NewRecorder(db SQLExecutor) *Recorder { return &Recorder{db: db, now: time.Now} }

const insertSampleSQL = `
INSERT INTO model_evidence (kind, owner_key, operation, model_id, tier, state, duration_ms, queue_wait_ms, fallback_used, recorded_at)
VALUES ('sample', ?, ?, ?, ?, ?, ?, ?, ?, ?)`

// Record persists one sample.
func (r *Recorder) Record(ctx context.Context, s Sample) error {
	if s.Operation == "" {
		return fmt.Errorf("measures: operation is required")
	}
	_, err := r.db.ExecContext(ctx, insertSampleSQL, access.Owner(ctx),
		s.Operation, s.ModelID, s.Tier, s.State, s.DurationMS, s.QueueWaitMS,
		boolToInt(s.FallbackUsed), r.now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("measures: record %q: %w", s.Operation, err)
	}
	return nil
}

// ModelUsageSummary returns successful work that belongs to the caller.
func (r *Recorder) ModelUsageSummary(ctx context.Context, modelID string) ([]ModelUsage, error) {
	return r.usage(ctx, access.Owner(ctx), modelID)
}

// StorageUsage is for deciding which shared model weights are still in use.
// Protecting them must account for every owner. Never return these rows as history.
func (r *Recorder) StorageUsage(ctx context.Context) ([]ModelUsage, error) {
	return r.usage(ctx, "", "")
}

func (r *Recorder) usage(ctx context.Context, owner, modelID string) ([]ModelUsage, error) {
	query := `WITH ranked AS (
 SELECT model_id,operation,tier,recorded_at, COUNT(*) OVER (PARTITION BY model_id) AS successes,
 row_number() OVER (PARTITION BY model_id ORDER BY recorded_at DESC, job_id DESC) AS latest
 FROM model_evidence WHERE kind='run' AND state='succeeded' AND model_id<>''`
	args := []any{}
	if owner != "" {
		query += ` AND owner_key=?`
		args = append(args, owner)
	}
	if modelID != "" {
		query += ` AND model_id=?`
		args = append(args, modelID)
	}
	query += `) SELECT model_id,successes,recorded_at,operation,tier FROM ranked WHERE latest=1 ORDER BY model_id`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("measures: query model usage: %w", err)
	}
	defer rows.Close()
	var out []ModelUsage
	for rows.Next() {
		var usage ModelUsage
		if err := rows.Scan(&usage.ModelID, &usage.SuccessfulJobs, &usage.LastSuccessfulAt, &usage.LastOperation, &usage.LastTier); err != nil {
			return nil, fmt.Errorf("measures: scan model usage: %w", err)
		}
		out = append(out, usage)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("measures: iterate model usage: %w", err)
	}
	return out, nil
}

const insertJobTraceSQL = `
INSERT INTO model_evidence (kind,owner_key,fallback_used,job_id, operation, model_id, backend, tier, lane, state, duration_ms, queue_wait_ms, result_ref, error, failure_kind, recorded_at)
VALUES ('run', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(owner_key,kind,job_id) DO UPDATE SET
  fallback_used=excluded.fallback_used,
  operation=excluded.operation,
  model_id=excluded.model_id,
  backend=excluded.backend,
  tier=excluded.tier,
  lane=excluded.lane,
  state=excluded.state,
  duration_ms=excluded.duration_ms,
  queue_wait_ms=excluded.queue_wait_ms,
  result_ref=excluded.result_ref,
  error=excluded.error,
  failure_kind=excluded.failure_kind,
  recorded_at=excluded.recorded_at`

// RecordJobTrace persists one terminal job trace. It upserts by job id so replay
// or recovery paths can safely re-observe a final job without duplicating rows.
func (r *Recorder) RecordJobTrace(ctx context.Context, tr JobTrace) error {
	if tr.JobID == "" {
		return fmt.Errorf("measures: job trace id is required")
	}
	if tr.Operation == "" {
		return fmt.Errorf("measures: job trace operation is required")
	}
	_, err := r.db.ExecContext(ctx, insertJobTraceSQL, access.Owner(ctx), boolToInt(tr.FallbackUsed),
		tr.JobID, tr.Operation, tr.ModelID, tr.Backend, tr.Tier, tr.Lane, tr.State,
		tr.DurationMS, tr.QueueWaitMS, tr.ResultRef, tr.Error, tr.FailureKind, r.now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("measures: record job trace %q: %w", tr.JobID, err)
	}
	return nil
}

// JobLike is the subset of a finalized job the Observe path reads. internal/jobs'
// Job satisfies it structurally via ObserveJob in the wiring layer.
type JobLike struct {
	Operation  string
	State      string
	DurationMS int64
	QueueMS    int64
}

// Observe records the op-level facts of a finalized job (no model/tier). Use it
// from the Manager's OnComplete hook.
func (r *Recorder) Observe(ctx context.Context, j JobLike) error {
	return r.Record(ctx, Sample{
		Operation:   j.Operation,
		State:       j.State,
		DurationMS:  j.DurationMS,
		QueueWaitMS: j.QueueMS,
	})
}

// JobTraceByID returns the structured trace for one finalized job.
func (r *Recorder) JobTraceByID(ctx context.Context, jobID string) (JobTrace, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT job_id, operation, model_id, backend, tier, lane, state, duration_ms, queue_wait_ms, result_ref, error, failure_kind FROM model_evidence WHERE owner_key=? AND kind='run' AND job_id = ?`, access.Owner(ctx), jobID)
	if err != nil {
		return JobTrace{}, fmt.Errorf("measures: query job trace %q: %w", jobID, err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return JobTrace{}, fmt.Errorf("measures: iterate job trace %q: %w", jobID, err)
		}
		return JobTrace{}, sql.ErrNoRows
	}
	var tr JobTrace
	if err := rows.Scan(&tr.JobID, &tr.Operation, &tr.ModelID, &tr.Backend, &tr.Tier, &tr.Lane, &tr.State, &tr.DurationMS, &tr.QueueWaitMS, &tr.ResultRef, &tr.Error, &tr.FailureKind); err != nil {
		return JobTrace{}, fmt.Errorf("measures: scan job trace %q: %w", jobID, err)
	}
	return tr, rows.Err()
}

// OpStat is the aggregated measure for one operation.
type OpStat struct {
	Operation     string
	Count         int
	Succeeded     int
	Failed        int
	Canceled      int
	LatencyP50MS  int64
	LatencyP95MS  int64
	QueueWaitP50  int64
	FallbackCount int
}

// Stats returns aggregated measures per operation (optionally filtered to one).
func (r *Recorder) Stats(ctx context.Context, operation string) ([]OpStat, error) {
	query := "SELECT operation, state, duration_ms, queue_wait_ms, fallback_used FROM model_evidence WHERE kind IN ('run','sample') AND owner_key=?"
	args := []any{access.Owner(ctx)}
	if operation != "" {
		query += " AND operation = ?"
		args = append(args, operation)
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("measures: query stats: %w", err)
	}
	defer rows.Close()

	type acc struct {
		durations []int64
		queues    []int64
		stat      OpStat
	}
	byOp := map[string]*acc{}
	order := []string{}
	for rows.Next() {
		var (
			op, state string
			dur, q    int64
			fb        int
		)
		if err := rows.Scan(&op, &state, &dur, &q, &fb); err != nil {
			return nil, fmt.Errorf("measures: scan stat: %w", err)
		}
		a := byOp[op]
		if a == nil {
			a = &acc{stat: OpStat{Operation: op}}
			byOp[op] = a
			order = append(order, op)
		}
		a.stat.Count++
		switch state {
		case "succeeded":
			a.stat.Succeeded++
		case "failed":
			a.stat.Failed++
		case "canceled":
			a.stat.Canceled++
		}
		if fb != 0 {
			a.stat.FallbackCount++
		}
		a.durations = append(a.durations, dur)
		a.queues = append(a.queues, q)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("measures: iterate stats: %w", err)
	}

	out := make([]OpStat, 0, len(order))
	for _, op := range order {
		a := byOp[op]
		a.stat.LatencyP50MS = percentile(a.durations, 50)
		a.stat.LatencyP95MS = percentile(a.durations, 95)
		a.stat.QueueWaitP50 = percentile(a.queues, 50)
		out = append(out, a.stat)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Operation < out[j].Operation })
	return out, nil
}

// percentile returns the p-th percentile (nearest-rank) of vs, or 0 when empty.
func percentile(vs []int64, p int) int64 {
	if len(vs) == 0 {
		return 0
	}
	s := append([]int64(nil), vs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	rank := (p*len(s) + 99) / 100 // ceil(p/100 * n)
	if rank < 1 {
		rank = 1
	}
	if rank > len(s) {
		rank = len(s)
	}
	return s[rank-1]
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
