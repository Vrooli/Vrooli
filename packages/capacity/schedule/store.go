package schedule

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	// Importing modernc.org/sqlite registers the pure-Go SQLite driver.
	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	capacity "github.com/vrooli/vrooli/packages/capacity"
)

// SchemaVersion is stamped into the scheduler database via PRAGMA user_version.
// Only an empty v1 database can be rebuilt. Writers share v2 by naming
// columns explicitly. They may fill in missing extensions from addedColumns
// after verifying that the queue still satisfies the original contract.
const SchemaVersion = 2

const (
	scheduleTxRetryAttempts = 5
	// timeLayout is fixed-width UTC. Fixed width matters: these strings are
	// compared and ordered by SQLite, and RFC3339Nano drops trailing zeroes,
	// which would sort "12:00:00Z" after "12:00:00.5Z".
	timeLayout = "2006-01-02T15:04:05.000000000Z"
)

var (
	scheduleTxRetryBase = 5 * time.Millisecond
	scheduleTxRetryMax  = 250 * time.Millisecond
)

// Sentinel errors, so callers need not parse strings.
var (
	// ErrJobNotFound is returned when a job ID is unknown.
	ErrJobNotFound = errors.New("schedule: job not found")
	// ErrNotLeasable is returned when a job is not in a waiting state, is not
	// yet due, or its deadline has passed.
	ErrNotLeasable = errors.New("schedule: job is not leasable")
	// ErrLeaseLost is returned when a lease expired or was taken by another
	// owner before the mutation landed.
	ErrLeaseLost = errors.New("schedule: lease is no longer held")
)

// Config configures the scheduler store.
type Config struct {
	// Path is the SQLite file. It must be a distinct database from the capacity
	// broker's claim ledger.
	Path string
	// HomeDir may be supplied instead of Path; the ledger then lives at
	// <runtime-home>/state/capacity-schedule.db.
	HomeDir string
	// Clock is a test seam. Nil uses time.Now.
	Clock func() time.Time
}

// Store is the durable scheduler state: jobs, execution runs, and model dwell.
// It is not the capacity ledger; claims still live in the broker's database.
type Store struct {
	db     *sql.DB
	dbPath string
	clock  func() time.Time
}

// DefaultPath resolves the scheduler database beside the capacity ledger under
// the runtime-home state directory.
func DefaultPath(homeDir string) (string, error) {
	if strings.TrimSpace(homeDir) == "" {
		dir, err := config.HomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		homeDir = dir
	}
	stateDir, err := repocontract.RuntimeHomeEntryPath(homeDir, repocontract.HomeKeyState)
	if err != nil {
		return "", fmt.Errorf("resolve runtime-home state dir: %w", err)
	}
	return filepath.Join(stateDir, "capacity-schedule.db"), nil
}

// DefaultLogDir is where command jobs append their output:
// <runtime home>/logs/deferred.
func DefaultLogDir(homeDir string) (string, error) {
	if strings.TrimSpace(homeDir) == "" {
		dir, err := config.HomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		homeDir = dir
	}
	logs, err := repocontract.RuntimeHomeEntryPath(homeDir, repocontract.HomeKeyLogs)
	if err != nil {
		return "", fmt.Errorf("resolve runtime-home logs dir: %w", err)
	}
	return filepath.Join(logs, "deferred"), nil
}

// ResolveConfiguredPath validates isolation before resolving a default path.
// Under `go test` an implicit path would open the live scheduler database, so it
// is refused exactly like the capacity ledger refuses its live path.
func ResolveConfiguredPath(cfg Config) (string, error) {
	if testing.Testing() && strings.TrimSpace(cfg.Path) == "" && strings.TrimSpace(cfg.HomeDir) == "" {
		return "", errors.New("schedule store: tests must pass an explicit Config.Path (or HomeDir); refusing to open the live scheduler database")
	}
	if strings.TrimSpace(cfg.Path) == "" {
		return DefaultPath(cfg.HomeDir)
	}
	return cfg.Path, nil
}

// NewStore opens (and lazily creates) the scheduler database.
func NewStore(ctx context.Context, cfg Config) (*Store, error) {
	path, err := ResolveConfiguredPath(cfg)
	if err != nil {
		return nil, err
	}
	if path != ":memory:" {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("resolve scheduler database path: %w", err)
		}
		path = absolute
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("prepare scheduler database directory: %w", err)
		}
	}
	db, err := sql.Open("sqlite", buildDSN(path))
	if err != nil {
		return nil, fmt.Errorf("open scheduler database: %w", err)
	}
	db.SetMaxOpenConns(1)
	clock := cfg.Clock
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	store := &Store{db: db, dbPath: path, clock: clock}
	if err := store.ensureSchema(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// Close releases the database handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Path returns the database path this store opened.
func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.dbPath
}

func (s *Store) now() time.Time {
	if s == nil || s.clock == nil {
		return time.Now().UTC()
	}
	return s.clock().UTC()
}

// Submit stores a new job, or returns the first record of its ID with created
// false. The ID is remembered for good: a job that finished is returned with
// its outcome, never run again, whatever the second submission asked for.
func (s *Store) Submit(ctx context.Context, job Job) (stored Job, created bool, err error) {
	return s.submit(ctx, job, func(ctx context.Context, tx *sql.Tx, id string) (string, error) { return id, nil })
}

// roundSeparator joins an ID with its round number.
const roundSeparator = "#"

// SubmitNext stores the next round of a piece of work its owner knows by one
// ID: the ID itself first, then ID#2, ID#3. While a round is not finished it
// is returned with created false, so one press queues one round.
func (s *Store) SubmitNext(ctx context.Context, job Job) (stored Job, created bool, err error) {
	return s.submit(ctx, job, func(ctx context.Context, tx *sql.Tx, id string) (string, error) {
		round := id
		for n := 2; ; n++ {
			var state string
			err := tx.QueryRowContext(ctx, `SELECT state FROM schedule_jobs WHERE job_id = ?`, round).Scan(&state)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && !State(state).Terminal()) {
				return round, nil
			}
			if err != nil {
				return "", fmt.Errorf("read job %s: %w", round, err)
			}
			round = id + roundSeparator + strconv.Itoa(n)
		}
	})
}

func (s *Store) submit(ctx context.Context, job Job, resolve func(context.Context, *sql.Tx, string) (string, error)) (stored Job, created bool, err error) {
	job, err = job.normalize(s.now())
	if err != nil {
		return Job{}, false, err
	}
	command, err := encodeCommand(job.Command)
	if err != nil {
		return Job{}, false, err
	}
	err = s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		id, err := resolve(ctx, tx, job.ID)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO schedule_jobs (
			job_id, kind, owner, series, tier, ram_bytes, cpu_milli, vram_bytes, gpu_uuid,
			no_reclaim, self_admits, command, model_affinity,
			est_seconds, est_items, est_tokens,
			value, not_before_at, deadline_at, batch_key, max_batch, max_attempts,
			payload_ref, checkpoint, state, attempts, leases, deferrals, hold, last_reason,
			lease_owner, lease_expires_at, created_at, updated_at, started_at, finished_at,
			start_mode, asked_by_kind, asked_by, limit_seconds
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,0,0,'','','',NULL,?,?,NULL,NULL,?,?,?,?)
		ON CONFLICT(job_id) DO NOTHING`,
			id, job.Kind, job.Owner, job.Series, string(job.Tier), job.Demand.RAMBytes, job.Demand.CPUMilli, job.Demand.VRAMBytes, job.Demand.GPUUUID,
			boolToInt(job.NoReclaim), boolToInt(job.SelfAdmits), command, job.ModelAffinity,
			job.Estimate.Seconds, job.Estimate.Items, job.Estimate.Tokens,
			job.Value, formatTime(job.NotBefore), nullableTime(job.Deadline), job.BatchKey, job.MaxBatch, job.MaxAttempts,
			job.PayloadRef, job.Checkpoint, string(job.State), formatTime(job.CreatedAt), formatTime(job.UpdatedAt),
			string(job.Start), job.AskedByKind, job.AskedBy, job.LimitSeconds,
		)
		if err != nil {
			return fmt.Errorf("insert job %s: %w", id, err)
		}
		inserted, err := result.RowsAffected()
		if err != nil {
			return err
		}
		created = inserted == 1
		stored, err = getJobTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return Job{}, false, err
	}
	return stored, created, nil
}

// DropDetails forgets what jobs finished before a moment were made of: their
// command, environment, payload and checkpoint. The ID, who asked, the outcome
// and the measurements stay, so a late second submit still finds its answer.
func (s *Store) DropDetails(ctx context.Context, finishedBefore time.Time) (int, error) {
	var dropped int64
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET command = '', payload_ref = '', checkpoint = ''
			WHERE state IN (?,?,?) AND finished_at < ? AND (command <> '' OR payload_ref <> '' OR checkpoint <> '')`,
			string(StateCompleted), string(StateFailed), string(StateCanceled), formatTime(finishedBefore))
		if err != nil {
			return fmt.Errorf("drop details of finished jobs: %w", err)
		}
		dropped, err = result.RowsAffected()
		return err
	})
	return int(dropped), err
}

// readyFingerprint changes when the set of jobs that could start changes: one
// is submitted, comes due, is rescheduled or withdrawn. It is cheap enough to
// ask every second, which is how a runner notices another program's submission.
func (s *Store) readyFingerprint(ctx context.Context, kinds []string) (string, error) {
	args := []any{string(StateQueued), string(StateDeferred), formatTime(s.now())}
	for _, kind := range kinds {
		args = append(args, kind)
	}
	var count, leases int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(leases), 0) FROM schedule_jobs
		WHERE state IN (?,?) AND not_before_at <= ? AND kind IN (`+placeholders(len(kinds))+`)`, args...).Scan(&count, &leases)
	if err != nil {
		return "", fmt.Errorf("read the ready set: %w", err)
	}
	return fmt.Sprintf("%d:%d", count, leases), nil
}

// Ready returns waiting jobs of the given kinds whose NotBefore has arrived,
// oldest first. No kinds means every kind.
func (s *Store) Ready(ctx context.Context, kinds []string, limit int) ([]Job, error) {
	if limit <= 0 {
		limit = 500
	}
	now := s.now()
	query := jobSelectSQL + " WHERE state IN (?, ?) AND not_before_at <= ?"
	args := []any{string(StateQueued), string(StateDeferred), formatTime(now)}
	if len(kinds) > 0 {
		query += " AND kind IN (" + placeholders(len(kinds)) + ")"
		for _, kind := range kinds {
			args = append(args, kind)
		}
	}
	query += " ORDER BY not_before_at ASC, created_at ASC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query ready jobs: %w", err)
	}
	defer rows.Close()
	var jobs []Job
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

// List returns stored jobs matching the filter, oldest due first.
type ListFilter struct {
	States []State
	Kinds  []string
	Owners []string
	Models []string
	Limit  int
	// NewestFinishedFirst orders by finish time, newest first, instead of
	// oldest due first.
	NewestFinishedFirst bool
}

// List returns stored jobs matching the filter.
func (s *Store) List(ctx context.Context, filter ListFilter) ([]Job, error) {
	query := jobSelectSQL + " WHERE 1=1"
	var args []any
	if len(filter.States) > 0 {
		query += " AND state IN (" + placeholders(len(filter.States)) + ")"
		for _, state := range filter.States {
			args = append(args, string(state))
		}
	}
	if len(filter.Kinds) > 0 {
		query += " AND kind IN (" + placeholders(len(filter.Kinds)) + ")"
		for _, kind := range filter.Kinds {
			args = append(args, kind)
		}
	}
	if len(filter.Owners) > 0 {
		query += " AND owner IN (" + placeholders(len(filter.Owners)) + ")"
		for _, owner := range filter.Owners {
			args = append(args, owner)
		}
	}
	if len(filter.Models) > 0 {
		query += " AND model_affinity IN (" + placeholders(len(filter.Models)) + ")"
		for _, model := range filter.Models {
			args = append(args, model)
		}
	}
	if filter.NewestFinishedFirst {
		query += " ORDER BY finished_at DESC, updated_at DESC"
	} else {
		query += " ORDER BY not_before_at ASC, created_at ASC"
	}
	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	defer rows.Close()
	var jobs []Job
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

// Get returns one job.
func (s *Store) Get(ctx context.Context, jobID string) (Job, error) {
	row := s.db.QueryRowContext(ctx, jobSelectSQL+" WHERE job_id = ?", jobID)
	job, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, fmt.Errorf("%w: %s", ErrJobNotFound, jobID)
	}
	return job, err
}

// LeaseOptions describes one batch lease.
type LeaseOptions struct {
	// JobIDs are leased together. The operation is atomic: if any job is no
	// longer leasable, none is leased.
	JobIDs []string
	// Owner identifies this runner instance on the lease.
	Owner string
	// TTL bounds the lease without renewal.
	TTL time.Duration
	// ModelDwell is the window in which a model counts as already loaded.
	ModelDwell time.Duration
	// Seconds is the run time the scheduler used for each job, by id, when it
	// differs from the submitted estimate. It is recorded on the run so the
	// estimate shown beside the actual is the one that was acted on.
	Seconds map[string]float64
}

// LeasedJob is a job this process now owns plus its run identity.
type LeasedJob struct {
	Job       Job
	RunID     string
	ModelLoad bool
	ExpiresAt time.Time
}

// LeaseClaim is the fencing token returned with a running job. Lease is a
// generation, not an attempt count.
type LeaseClaim struct {
	JobID string
	Owner string
	Lease int
}

const activeLeaseWhere = "job_id = ? AND state = ? AND lease_owner = ? AND leases = ? AND lease_expires_at > ?"

func activeLeaseArgs(claim LeaseClaim, now time.Time) []any {
	return []any{claim.JobID, string(StateRunning), claim.Owner, claim.Lease, formatTime(now)}
}

// LeaseClaim returns the identity that may update this job's current lease.
func (j Job) LeaseClaim() LeaseClaim {
	return LeaseClaim{JobID: j.ID, Owner: j.LeaseOwner, Lease: j.leases}
}

func ownsActiveLease(job Job, claim LeaseClaim, now time.Time) bool {
	return claim.JobID != "" && claim.Owner != "" && claim.Lease > 0 &&
		job.ID == claim.JobID && job.State == StateRunning && job.LeaseOwner == claim.Owner &&
		job.leases == claim.Lease && job.LeaseExpiresAt != nil && job.LeaseExpiresAt.After(now)
}

// Lease atomically marks jobs running, records a run for each, and decides which
// of them pay for a cold model load. Lease is the only path into execution.
func (s *Store) Lease(ctx context.Context, opts LeaseOptions) ([]LeasedJob, error) {
	return s.lease(ctx, opts, nil)
}

func (s *Store) lease(ctx context.Context, opts LeaseOptions, selected []Job) ([]LeasedJob, error) {
	if len(opts.JobIDs) == 0 {
		return nil, fmt.Errorf("%w: no job ids", ErrNotLeasable)
	}
	if strings.TrimSpace(opts.Owner) == "" {
		return nil, fmt.Errorf("%w: lease owner is required", ErrNotLeasable)
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = DefaultLeaseTTL
	}
	dwell := opts.ModelDwell
	if dwell <= 0 {
		dwell = DefaultModelDwell
	}
	now := s.now()
	expiresAt := now.Add(ttl)
	leased := make([]LeasedJob, 0, len(opts.JobIDs))
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		leased = leased[:0]
		for i, jobID := range opts.JobIDs {
			job, err := getJobTx(ctx, tx, jobID)
			if err != nil {
				return err
			}
			if selected != nil && (i >= len(selected) || selected[i].ID != jobID || selected[i].leases != job.leases) {
				return fmt.Errorf("%w: job %s changed during admission", ErrNotLeasable, jobID)
			}
			if !job.State.Waiting() {
				return fmt.Errorf("%w: job %s is %s", ErrNotLeasable, jobID, job.State)
			}
			if !job.Due(now) {
				return fmt.Errorf("%w: job %s is not due until %s", ErrNotLeasable, jobID, formatTime(job.NotBefore))
			}
			if job.Overdue(now) {
				return fmt.Errorf("%w: job %s is past its deadline", ErrNotLeasable, jobID)
			}
			modelLoad, err := markModelUsedTx(ctx, tx, job.ModelAffinity, dwell, now)
			if err != nil {
				return err
			}
			runID := NewID("run")
			estimated := job.Estimate.Seconds
			if seconds, ok := opts.Seconds[jobID]; ok {
				estimated = seconds
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_runs (
				run_id, job_id, kind, owner, series, tier, model_affinity, started_at,
				estimated_seconds, actual_seconds, items, tokens, model_load, outcome
			) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				runID, job.ID, job.Kind, job.Owner, job.Series, string(job.Tier), job.ModelAffinity, formatTime(now),
				estimated, 0.0, 0, 0, boolToInt(modelLoad), runOutcomeRunning,
			); err != nil {
				return fmt.Errorf("record run for job %s: %w", jobID, err)
			}
			startedAt := now
			if job.StartedAt != nil {
				startedAt = *job.StartedAt
			}
			if _, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET
				state = ?, attempts = attempts + 1, leases = leases + 1, lease_owner = ?, lease_expires_at = ?,
				hold = '', started_at = ?, attempt_started_at = ?, updated_at = ?,
				failure_kind = '', exit_code = NULL, peak_ram_bytes = 0, peak_cpu_milli = 0, peak_vram_bytes = 0
				WHERE job_id = ?`,
				string(StateRunning), opts.Owner, formatTime(expiresAt), formatTime(startedAt), formatTime(now), formatTime(now), jobID,
			); err != nil {
				return fmt.Errorf("lease job %s: %w", jobID, err)
			}
			job, err = getJobTx(ctx, tx, jobID)
			if err != nil {
				return err
			}
			leased = append(leased, LeasedJob{Job: job, RunID: runID, ModelLoad: modelLoad, ExpiresAt: expiresAt})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return leased, nil
}

// HeartbeatLease extends a running lease. It fails with ErrLeaseLost when the
// lease expired or was taken over.
func (s *Store) HeartbeatLease(ctx context.Context, claim LeaseClaim, ttl time.Duration) (time.Time, error) {
	if claim.JobID == "" || claim.Owner == "" || claim.Lease <= 0 {
		return time.Time{}, fmt.Errorf("%w: lease claim is required", ErrLeaseLost)
	}
	if ttl <= 0 {
		ttl = DefaultLeaseTTL
	}
	now := s.now()
	expiresAt := now.Add(ttl)
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		args := append([]any{formatTime(expiresAt), formatTime(now)}, activeLeaseArgs(claim, now)...)
		result, err := tx.ExecContext(ctx, `UPDATE schedule_jobs
			SET lease_expires_at = ?, updated_at = ?
			WHERE `+activeLeaseWhere, args...)
		if err != nil {
			return fmt.Errorf("heartbeat job %s: %w", claim.JobID, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return fmt.Errorf("%w: job %s lease is expired or belongs to another attempt", ErrLeaseLost, claim.JobID)
		}
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return expiresAt, nil
}

// Checkpoint persists resumable progress while a job is waiting. A running
// executor must use CheckpointLeased so its write is fenced to its attempt.
func (s *Store) Checkpoint(ctx context.Context, jobID, checkpoint string) error {
	now := s.now()
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET checkpoint = ?, updated_at = ?
			WHERE job_id = ? AND state IN (?, ?)`,
			checkpoint, formatTime(now), jobID, string(StateQueued), string(StateDeferred))
		if err != nil {
			return fmt.Errorf("checkpoint waiting job %s: %w", jobID, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			current, err := getJobTx(ctx, tx, jobID)
			if err != nil {
				return err
			}
			return fmt.Errorf("%w: job %s is %s; running checkpoints require a lease claim", ErrNotLeasable, jobID, current.State)
		}
		return nil
	})
}

// CheckpointLeased persists progress from the active attempt. An expired or
// stale worker cannot overwrite a checkpoint from its successor.
func (s *Store) CheckpointLeased(ctx context.Context, claim LeaseClaim, checkpoint string) error {
	if claim.JobID == "" || claim.Owner == "" || claim.Lease <= 0 {
		return fmt.Errorf("%w: lease claim is required", ErrLeaseLost)
	}
	now := s.now()
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		args := append([]any{checkpoint, formatTime(now)}, activeLeaseArgs(claim, now)...)
		result, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET checkpoint = ?, updated_at = ?
			WHERE `+activeLeaseWhere, args...)
		if err != nil {
			return fmt.Errorf("checkpoint job %s: %w", claim.JobID, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			current, err := getJobTx(ctx, tx, claim.JobID)
			if err != nil {
				return err
			}
			return fmt.Errorf("%w: job %s lease is expired or belongs to another attempt (state %s)", ErrLeaseLost, claim.JobID, current.State)
		}
		return nil
	})
}

// Completion records the terminal outcome of a leased job.
type Completion struct {
	JobID string
	// Lease must match the running attempt, including its expiry, before it can
	// close that attempt's run.
	Lease         LeaseClaim
	Outcome       State // completed or failed
	ActualSeconds float64
	Items         int
	Tokens        int
	Checkpoint    string
	Reason        string
	Attempt
}

// Attempt is what one attempt left behind besides its cost.
type Attempt struct {
	// Failure and ExitCode are set when it failed.
	Failure  FailureKind
	ExitCode *int
	// Peak is the most it used. A zero pool was not measured.
	Peak capacity.Demand
}

const recordAttemptSQL = "failure_kind = ?, exit_code = ?, peak_ram_bytes = ?, peak_cpu_milli = ?, peak_vram_bytes = ?"

func (a Attempt) args() []any {
	var code any
	if a.ExitCode != nil {
		code = *a.ExitCode
	}
	return []any{string(a.Failure), code, a.Peak.RAMBytes, a.Peak.CPUMilli, a.Peak.VRAMBytes}
}

// Complete closes a leased job and its run, recording actual cost.
func (s *Store) Complete(ctx context.Context, completion Completion) (Job, error) {
	if completion.Outcome != StateCompleted && completion.Outcome != StateFailed {
		return Job{}, fmt.Errorf("%w: completion outcome must be completed or failed", ErrInvalidJob)
	}
	if completion.ActualSeconds < 0 || completion.Items < 0 || completion.Tokens < 0 {
		return Job{}, fmt.Errorf("%w: completion costs cannot be negative", ErrInvalidJob)
	}
	if err := validatePeak(completion.Peak); err != nil {
		return Job{}, err
	}
	now := s.now()
	var job Job
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		current, err := getJobTx(ctx, tx, completion.JobID)
		if err != nil {
			return err
		}
		if completion.Lease.JobID != completion.JobID || !ownsActiveLease(current, completion.Lease, now) {
			return fmt.Errorf("%w: job %s lease is expired or belongs to another attempt", ErrLeaseLost, completion.JobID)
		}
		actual := completion.ActualSeconds
		if actual <= 0 {
			actual = current.Estimate.Seconds
		}
		if err := finishOpenRunTx(ctx, tx, current, runOutcome(completion.Outcome), actual, completion.Items, completion.Tokens, completion.Attempt, now); err != nil {
			return err
		}
		checkpoint := completion.Checkpoint
		if checkpoint == "" {
			checkpoint = current.Checkpoint
		}
		args := append([]any{string(completion.Outcome), checkpoint, completion.Reason, formatTime(now), formatTime(now)}, completion.args()...)
		args = append(args, activeLeaseArgs(completion.Lease, now)...)
		result, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET
			state = ?, checkpoint = ?, last_reason = ?, finished_at = ?, updated_at = ?,
			`+recordAttemptSQL+`, lease_owner = '', lease_expires_at = NULL
			WHERE `+activeLeaseWhere, args...)
		if err != nil {
			return fmt.Errorf("complete job %s: %w", completion.JobID, err)
		}
		if affected, err := result.RowsAffected(); err != nil {
			return err
		} else if affected == 0 {
			return fmt.Errorf("%w: job %s lease is expired or belongs to another attempt", ErrLeaseLost, completion.JobID)
		}
		if current.ModelAffinity != "" {
			if err := touchModelTx(ctx, tx, current.ModelAffinity, now); err != nil {
				return err
			}
		}
		job, err = getJobTx(ctx, tx, completion.JobID)
		return err
	})
	if err != nil {
		return Job{}, err
	}
	return job, nil
}

// DeferOptions reschedules a job after a denial or a recoverable failure.
type DeferOptions struct {
	JobID string
	// Lease is required when the job is running; queued/deferred admission
	// deferrals are not owned by an executor attempt.
	Lease     LeaseClaim
	Reason    string
	NotBefore time.Time // zero means "as soon as the backoff allows"
	// Backoff computes NotBefore from the job's deferral count when NotBefore
	// is zero. Nil uses DefaultDeferBase/DefaultDeferCap.
	Backoff func(deferrals int) time.Duration
	// Failed marks the run outcome as failed instead of deferred. The job still
	// returns to the queue; use Completion{Outcome: StateFailed} for terminal
	// failure.
	Failed bool
	// GiveBack returns the running attempt: the work refused to run for want
	// of capacity, which is not a failure and must not use up the job.
	GiveBack bool
	// ActualSeconds, Items and Tokens record what a failed attempt consumed.
	// Zero actual seconds falls back to the elapsed lease time.
	ActualSeconds float64
	Items         int
	Tokens        int
	Attempt
}

// Defer returns a job to the waiting set with a reason and a next-due time. A
// running job's open run is closed as deferred, so its elapsed time still counts
// against the seconds budget.
func (s *Store) Defer(ctx context.Context, opts DeferOptions) (Job, error) {
	now := s.now()
	var job Job
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		current, err := getJobTx(ctx, tx, opts.JobID)
		if err != nil {
			return err
		}
		if current.State.Terminal() {
			return fmt.Errorf("%w: job %s is %s", ErrNotLeasable, opts.JobID, current.State)
		}
		if current.State == StateRunning && (opts.Lease.JobID != opts.JobID || !ownsActiveLease(current, opts.Lease, now)) {
			return fmt.Errorf("%w: job %s lease is expired or belongs to another attempt", ErrLeaseLost, opts.JobID)
		}
		notBefore := opts.NotBefore
		if notBefore.IsZero() {
			deferrals := current.Deferrals + 1
			delay := DefaultDeferBase
			if opts.Backoff != nil {
				delay = opts.Backoff(deferrals)
			}
			if delay < 0 {
				delay = 0
			}
			notBefore = now.Add(delay)
		}
		if current.State == StateRunning {
			actual := opts.ActualSeconds
			if actual <= 0 {
				actual = elapsedSeconds(current, now)
			}
			outcome := runOutcomeDeferred
			if opts.Failed {
				outcome = runOutcomeFailed
			}
			if err := finishOpenRunTx(ctx, tx, current, outcome, actual, opts.Items, opts.Tokens, opts.Attempt, now); err != nil {
				return err
			}
		}
		giveBack := 0
		if opts.GiveBack && current.State == StateRunning && current.Attempts > 0 {
			giveBack = 1
		}
		args := append([]any{string(StateDeferred), formatTime(notBefore), giveBack, opts.Reason, formatTime(now)}, opts.args()...)
		result, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET
			state = ?, not_before_at = ?, deferrals = deferrals + 1, attempts = attempts - ?, last_reason = ?,
			updated_at = ?, `+recordAttemptSQL+`, lease_owner = '', lease_expires_at = NULL
			WHERE job_id = ? AND state = ?`,
			append(args, opts.JobID, string(current.State))...,
		)
		if err != nil {
			return fmt.Errorf("defer job %s: %w", opts.JobID, err)
		}
		if affected, err := result.RowsAffected(); err != nil {
			return err
		} else if affected == 0 {
			return fmt.Errorf("%w: job %s changed during deferral", ErrLeaseLost, opts.JobID)
		}
		job, err = getJobTx(ctx, tx, opts.JobID)
		return err
	})
	if err != nil {
		return Job{}, err
	}
	return job, nil
}

// Hold records why waiting jobs did not start: the start rule's hold kind
// and its worded reason. A hold is not a failure: it uses no attempt and
// leaves NotBefore alone, so the jobs are asked again on the next tick.
func (s *Store) Hold(ctx context.Context, jobIDs []string, hold, reason string) error {
	_, err := s.hold(ctx, jobIDs, nil, hold, reason)
	return err
}

// A hold explains the selected batch as a whole. Discard it if any member
// changed while the broker was deciding.
func (s *Store) hold(ctx context.Context, jobIDs []string, selected []Job, hold, reason string) (int, error) {
	if len(jobIDs) == 0 {
		return 0, nil
	}
	now := s.now()
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		args := []any{hold, reason, formatTime(now), string(StateQueued), string(StateDeferred)}
		match := "job_id IN (" + placeholders(len(jobIDs)) + ")"
		if selected == nil {
			for _, id := range jobIDs {
				args = append(args, id)
			}
		} else {
			match = "(job_id,leases) IN (VALUES " + strings.TrimSuffix(strings.Repeat("(?,?),", len(selected)), ",") + ")"
			for _, job := range selected {
				args = append(args, job.ID, job.leases)
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET hold=?,last_reason=?,updated_at=? WHERE state IN (?,?) AND `+match, args...)
		if err != nil {
			return fmt.Errorf("record hold: %w", err)
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if selected != nil && int(n) != len(selected) {
			return ErrNotLeasable
		}
		return nil
	})
	if errors.Is(err, ErrNotLeasable) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return len(jobIDs), nil
}

// MeasuredRuns is how many recent completed runs Measured reads.
const MeasuredRuns = 5

// Measurement is what the last completed runs of a series took.
type Measurement struct {
	// Runs is how many it comes from.
	Runs    int
	Seconds float64
	// Peak is the most any of them used. A zero pool was never measured.
	Peak capacity.Demand
}

// Measured is what a series of work takes: the longest run and the highest
// peaks of the last MeasuredRuns completed runs of that kind, owner and
// series. Runs is zero when series is empty or has no completed run, and what
// was submitted stands. Only a series the submitter names is measured: one
// owner's commands need not have anything in common (a 3-minute LoRA and a
// 20-minute QLoRA are both Model Forge's), so neither owner nor program is a
// series.
//
// The longest is used, not the mean or the median, because the run time is
// the window the start rule reads the forecast over: a run that outlasts that
// window can run into a busy hour, while one that ends early only waited for
// a slightly longer quiet stretch than it needed. With a handful of samples a
// high percentile is the maximum anyway, and the short window lets the
// measure follow work that has changed.
func (s *Store) Measured(ctx context.Context, kind, owner, series string) (Measurement, error) {
	var out Measurement
	if strings.TrimSpace(series) == "" {
		return out, nil
	}
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(actual_seconds), 0),
		COALESCE(MAX(peak_ram_bytes), 0), COALESCE(MAX(peak_cpu_milli), 0), COALESCE(MAX(peak_vram_bytes), 0) FROM (
		SELECT * FROM schedule_runs
		WHERE kind = ? AND owner = ? AND series = ? AND outcome = ? AND actual_seconds > 0
		ORDER BY finished_at DESC LIMIT ?)`, kind, owner, series, runOutcomeCompleted, MeasuredRuns).
		Scan(&out.Runs, &out.Seconds, &out.Peak.RAMBytes, &out.Peak.CPUMilli, &out.Peak.VRAMBytes)
	if err != nil {
		return Measurement{}, fmt.Errorf("read what the series measured: %w", err)
	}
	return out, nil
}

// Reschedule changes when waiting work starts: now, at a time, or when the
// host is quiet, not before an optional time. Lease acquisition rechecks the
// stored time under the same transaction discipline, even if a runner selected
// this job before it changed. A person's own moment may cut a retry delay
// short; the wait for a quiet spell may not.
func (s *Store) Reschedule(ctx context.Context, jobID string, start StartMode, after time.Time) (Job, error) {
	if !start.Valid() {
		return Job{}, fmt.Errorf("%w: unknown start %q (want now, quiet or at)", ErrInvalidJob, start)
	}
	after = after.UTC()
	var job Job
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		current, err := getJobTx(ctx, tx, jobID)
		if err != nil {
			return err
		}
		if !current.State.Waiting() {
			return fmt.Errorf("%w: job %s is %s", ErrNotLeasable, jobID, current.State)
		}
		now := s.now()
		notBefore := after
		switch {
		case start == StartNow:
			notBefore = now
			if current.Start == StartNow && current.Due(now) {
				notBefore = current.NotBefore
			}
		case start == StartQuiet && after.IsZero():
			notBefore = now
			if current.State == StateDeferred || current.Start == StartQuiet && current.Due(now) {
				notBefore = current.NotBefore
			}
		case !after.After(now) || after.Year() > 9999:
			return fmt.Errorf("%w: choose a start in the future", ErrInvalidJob)
		case start == StartQuiet && current.State == StateDeferred && after.Before(current.NotBefore):
			return fmt.Errorf("%w: cannot shorten the retry delay", ErrNotLeasable)
		}
		if current.Deadline != nil && !notBefore.Before(*current.Deadline) {
			return fmt.Errorf("%w: choose a start before the job's deadline", ErrInvalidJob)
		}
		if current.Start == start && current.NotBefore.Equal(notBefore) {
			job = current
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET start_mode=?,not_before_at=?,leases=leases+1,hold='',last_reason='',updated_at=? WHERE job_id=?`,
			string(start), formatTime(notBefore), formatTime(now), jobID); err != nil {
			return fmt.Errorf("reschedule job %s: %w", jobID, err)
		}
		job, err = getJobTx(ctx, tx, jobID)
		return err
	})
	if err != nil {
		return Job{}, err
	}
	return job, nil
}

// SetLimit changes how long an attempt may run, counted from its start, also
// while it runs. It names the whole limit rather than the time to add, so a
// repeated call changes nothing. A limit is only ever raised, and a job without
// one has nothing to extend.
func (s *Store) SetLimit(ctx context.Context, jobID string, limitSeconds float64) (Job, error) {
	if !(limitSeconds > 0) || math.IsInf(limitSeconds, 0) {
		return Job{}, fmt.Errorf("%w: a time limit must be positive", ErrInvalidJob)
	}
	var job Job
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		current, err := getJobTx(ctx, tx, jobID)
		if err != nil {
			return err
		}
		switch {
		case current.State.Terminal():
			return fmt.Errorf("%w: job %s is already %s", ErrNotLeasable, jobID, current.State)
		case current.LimitSeconds == 0:
			return fmt.Errorf("%w: job %s has no time limit to extend", ErrInvalidJob, jobID)
		case limitSeconds < current.LimitSeconds:
			return fmt.Errorf("%w: job %s may already run for %.0fs; a limit is only raised", ErrInvalidJob, jobID, current.LimitSeconds)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET limit_seconds = ?, updated_at = ? WHERE job_id = ?`,
			limitSeconds, formatTime(s.now()), jobID); err != nil {
			return fmt.Errorf("extend job %s: %w", jobID, err)
		}
		job, err = getJobTx(ctx, tx, jobID)
		return err
	})
	if err != nil {
		return Job{}, err
	}
	return job, nil
}

// RecordPeak keeps what an attempt used when something else already closed it:
// a canceled command is measured until it has stopped.
func (s *Store) RecordPeak(ctx context.Context, runID string, claim LeaseClaim, peak capacity.Demand) error {
	if err := validatePeak(peak); err != nil {
		return err
	}
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		values := []any{peak.RAMBytes, peak.CPUMilli, peak.VRAMBytes}
		if _, err := tx.ExecContext(ctx, `UPDATE schedule_runs SET peak_ram_bytes = ?, peak_cpu_milli = ?, peak_vram_bytes = ? WHERE run_id = ?`, append(values, runID)...); err != nil {
			return fmt.Errorf("record peak of run %s: %w", runID, err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET peak_ram_bytes = ?, peak_cpu_milli = ?, peak_vram_bytes = ? WHERE job_id = ? AND leases = ?`, append(values, claim.JobID, claim.Lease)...); err != nil {
			return fmt.Errorf("record peak of job %s: %w", claim.JobID, err)
		}
		return nil
	})
}

// Cancel withdraws a job. Canceling a running job closes its open run and
// charges the elapsed time.
func (s *Store) Cancel(ctx context.Context, jobID, reason string) (Job, error) {
	return s.cancel(ctx, jobID, reason, State.Terminal)
}

// Withdraw cancels a job only while it still waits. Work that started in the
// meantime is left alone, so a caller can move a job without ever running it
// twice or stopping it half way.
func (s *Store) Withdraw(ctx context.Context, jobID, reason string) (Job, error) {
	return s.cancel(ctx, jobID, reason, func(state State) bool { return !state.Waiting() })
}

func (s *Store) cancel(ctx context.Context, jobID, reason string, tooLate func(State) bool) (Job, error) {
	now := s.now()
	var job Job
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		current, err := getJobTx(ctx, tx, jobID)
		if err != nil {
			return err
		}
		if tooLate(current.State) {
			return fmt.Errorf("%w: job %s is already %s", ErrNotLeasable, jobID, current.State)
		}
		if current.State == StateRunning {
			if err := finishOpenRunTx(ctx, tx, current, runOutcomeCanceled, elapsedSeconds(current, now), current.Estimate.Items, current.Estimate.Tokens, Attempt{}, now); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET
			state = ?, hold = '', last_reason = ?, finished_at = ?, updated_at = ?,
			lease_owner = '', lease_expires_at = NULL
			WHERE job_id = ?`,
			string(StateCanceled), reason, formatTime(now), formatTime(now), jobID,
		); err != nil {
			return fmt.Errorf("cancel job %s: %w", jobID, err)
		}
		job, err = getJobTx(ctx, tx, jobID)
		return err
	})
	if err != nil {
		return Job{}, err
	}
	return job, nil
}

// ReapExpiredLeases requeues running jobs whose lease expired (a crashed or
// partitioned runner) and fails those that exhausted their attempts. The next
// tick calls it before selecting, which is what makes crash recovery automatic.
func (s *Store) ReapExpiredLeases(ctx context.Context) ([]Job, error) {
	now := s.now()
	var recovered []Job
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		recovered = recovered[:0]
		rows, err := tx.QueryContext(ctx, jobSelectSQL+`
WHERE state = ? AND lease_expires_at IS NOT NULL AND lease_expires_at <= ?
ORDER BY lease_expires_at ASC`, string(StateRunning), formatTime(now))
		if err != nil {
			return fmt.Errorf("query expired leases: %w", err)
		}
		var expired []Job
		for rows.Next() {
			job, err := scanJob(rows)
			if err != nil {
				rows.Close()
				return err
			}
			expired = append(expired, job)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, job := range expired {
			updated, err := s.interruptTx(ctx, tx, job, runOutcomeExpired, "its runner stopped answering", Attempt{}, now)
			if err != nil {
				return err
			}
			recovered = append(recovered, updated)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return recovered, nil
}

// Interrupt gives up a running attempt because its runner is stopping: the job
// waits again, or fails as lease_lost when that was its last attempt.
func (s *Store) Interrupt(ctx context.Context, claim LeaseClaim, attempt Attempt) (Job, error) {
	now := s.now()
	var job Job
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		current, err := getJobTx(ctx, tx, claim.JobID)
		if err != nil {
			return err
		}
		if !ownsActiveLease(current, claim, now) {
			return fmt.Errorf("%w: job %s lease is expired or belongs to another attempt", ErrLeaseLost, claim.JobID)
		}
		job, err = s.interruptTx(ctx, tx, current, runOutcomeExpired, "its runner was stopped", attempt, now)
		return err
	})
	return job, err
}

func (s *Store) interruptTx(ctx context.Context, tx *sql.Tx, job Job, outcome, why string, attempt Attempt, now time.Time) (Job, error) {
	attempt.Failure = FailureLeaseLost
	if err := finishOpenRunTx(ctx, tx, job, outcome, elapsedSeconds(job, now), job.Estimate.Items, job.Estimate.Tokens, attempt, now); err != nil {
		return Job{}, err
	}
	reason := fmt.Sprintf("%s during attempt %d of %d; it waits again", why, job.Attempts, job.MaxAttempts)
	state := StateDeferred
	finished := any(nil)
	if job.Attempts >= job.MaxAttempts {
		state = StateFailed
		reason = fmt.Sprintf("%s on the final attempt (%d of %d)", why, job.Attempts, job.MaxAttempts)
		finished = formatTime(now)
	}
	args := append([]any{string(state), formatTime(now), reason, formatTime(now), finished}, attempt.args()...)
	if _, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET
		state = ?, not_before_at = ?, last_reason = ?, updated_at = ?, finished_at = ?,
		`+recordAttemptSQL+`, lease_owner = '', lease_expires_at = NULL
		WHERE job_id = ? AND state = ? AND leases = ?`,
		append(args, job.ID, string(StateRunning), job.leases)...,
	); err != nil {
		return Job{}, fmt.Errorf("give up the attempt of job %s: %w", job.ID, err)
	}
	return getJobTx(ctx, tx, job.ID)
}

// ExpireOverdue fails waiting jobs whose deadline passed.
func (s *Store) ExpireOverdue(ctx context.Context) (int, error) {
	now := s.now()
	var expired int64
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE schedule_jobs SET
			state = ?, last_reason = ?, finished_at = ?, updated_at = ?
			WHERE state IN (?, ?) AND deadline_at IS NOT NULL AND deadline_at <= ?`,
			string(StateFailed), "deadline exceeded", formatTime(now), formatTime(now),
			string(StateQueued), string(StateDeferred), formatTime(now))
		if err != nil {
			return fmt.Errorf("expire overdue jobs: %w", err)
		}
		expired, err = result.RowsAffected()
		return err
	})
	if err != nil {
		return 0, err
	}
	return int(expired), nil
}

// budgetSnapshot is the rolling-hour consumption used by selection and status.
type budgetSnapshot struct {
	From       time.Time
	Seconds    float64
	Jobs       int
	ModelLoads int
	ByOwner    map[string]float64
}

// Budget returns the consumption inside the rolling hour ending now.
func (s *Store) Budget(ctx context.Context) (BudgetStatus, error) {
	snapshot, err := s.budgetSnapshot(ctx, s.now())
	if err != nil {
		return BudgetStatus{}, err
	}
	return BudgetStatus{
		WindowStart: snapshot.From,
		SecondsUsed: snapshot.Seconds,
		JobsUsed:    snapshot.Jobs,
		ModelLoads:  snapshot.ModelLoads,
	}, nil
}

func (s *Store) budgetSnapshot(ctx context.Context, at time.Time) (budgetSnapshot, error) {
	from := at.Add(-time.Hour)
	snapshot := budgetSnapshot{From: from, ByOwner: map[string]float64{}}
	rows, err := s.db.QueryContext(ctx, `SELECT owner,
		COALESCE(SUM(CASE WHEN outcome = ? OR actual_seconds <= 0 THEN estimated_seconds ELSE actual_seconds END), 0),
		COUNT(*),
		COALESCE(SUM(model_load), 0)
		FROM schedule_runs WHERE started_at >= ? GROUP BY owner`,
		runOutcomeRunning, formatTime(from))
	if err != nil {
		return budgetSnapshot{}, fmt.Errorf("read scheduler budget: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var owner string
		var seconds float64
		var jobs, loads int
		if err := rows.Scan(&owner, &seconds, &jobs, &loads); err != nil {
			return budgetSnapshot{}, err
		}
		snapshot.Seconds += seconds
		snapshot.Jobs += jobs
		snapshot.ModelLoads += loads
		snapshot.ByOwner[owner] += seconds
	}
	return snapshot, rows.Err()
}

func getJobTx(ctx context.Context, tx *sql.Tx, jobID string) (Job, error) {
	row := tx.QueryRowContext(ctx, jobSelectSQL+" WHERE job_id = ?", jobID)
	job, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, fmt.Errorf("%w: %s", ErrJobNotFound, jobID)
	}
	return job, err
}

const jobSelectSQL = `SELECT
  job_id, kind, owner, series, tier, ram_bytes, cpu_milli, vram_bytes, gpu_uuid,
  no_reclaim, self_admits, command, model_affinity,
  est_seconds, est_items, est_tokens,
  value, not_before_at, deadline_at, batch_key, max_batch, max_attempts,
  payload_ref, checkpoint, state, attempts, leases, deferrals, hold, last_reason,
  lease_owner, lease_expires_at, created_at, updated_at, started_at, finished_at,
  start_mode, asked_by_kind, asked_by, limit_seconds, attempt_started_at,
  failure_kind, exit_code, peak_ram_bytes, peak_cpu_milli, peak_vram_bytes
FROM schedule_jobs`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanJob(row rowScanner) (Job, error) {
	var (
		job                                               Job
		tier, state, command                              string
		noReclaim, selfAdmits                             int
		notBefore, createdAt, updatedAt                   string
		deadlineAt, leaseExpiresAt, startedAt, finishedAt sql.NullString
		attemptStartedAt                                  sql.NullString
		exitCode                                          sql.NullInt64
	)
	err := row.Scan(
		&job.ID, &job.Kind, &job.Owner, &job.Series, &tier, &job.Demand.RAMBytes, &job.Demand.CPUMilli, &job.Demand.VRAMBytes, &job.Demand.GPUUUID,
		&noReclaim, &selfAdmits, &command, &job.ModelAffinity,
		&job.Estimate.Seconds, &job.Estimate.Items, &job.Estimate.Tokens,
		&job.Value, &notBefore, &deadlineAt, &job.BatchKey, &job.MaxBatch, &job.MaxAttempts,
		&job.PayloadRef, &job.Checkpoint, &state, &job.Attempts, &job.leases, &job.Deferrals, &job.Hold, &job.LastReason,
		&job.LeaseOwner, &leaseExpiresAt, &createdAt, &updatedAt, &startedAt, &finishedAt,
		&job.Start, &job.AskedByKind, &job.AskedBy, &job.LimitSeconds, &attemptStartedAt,
		&job.FailureKind, &exitCode, &job.Peak.RAMBytes, &job.Peak.CPUMilli, &job.Peak.VRAMBytes,
	)
	if err != nil {
		return Job{}, err
	}
	job.Tier = Tier(tier)
	job.State = State(state)
	job.NoReclaim, job.SelfAdmits = noReclaim != 0, selfAdmits != 0
	if job.Command, err = decodeCommand(command); err != nil {
		return Job{}, fmt.Errorf("job %s: %w", job.ID, err)
	}
	if job.NotBefore, err = parseTime(notBefore); err != nil {
		return Job{}, err
	}
	if job.CreatedAt, err = parseTime(createdAt); err != nil {
		return Job{}, err
	}
	if job.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return Job{}, err
	}
	if job.Deadline, err = scanOptionalTime(deadlineAt); err != nil {
		return Job{}, err
	}
	if job.LeaseExpiresAt, err = scanOptionalTime(leaseExpiresAt); err != nil {
		return Job{}, err
	}
	if job.StartedAt, err = scanOptionalTime(startedAt); err != nil {
		return Job{}, err
	}
	if job.FinishedAt, err = scanOptionalTime(finishedAt); err != nil {
		return Job{}, err
	}
	if job.AttemptStartedAt, err = scanOptionalTime(attemptStartedAt); err != nil {
		return Job{}, err
	}
	if exitCode.Valid {
		code := int(exitCode.Int64)
		job.ExitCode = &code
	}
	return job, nil
}

// Run outcomes as stored.
const (
	runOutcomeRunning   = "running"
	runOutcomeCompleted = "completed"
	runOutcomeFailed    = "failed"
	runOutcomeCanceled  = "canceled"
	runOutcomeDeferred  = "deferred"
	runOutcomeExpired   = "expired"
)

func runOutcome(state State) string {
	if state == StateFailed {
		return runOutcomeFailed
	}
	return runOutcomeCompleted
}

// finishOpenRunTx closes the newest open run for job. A missing open run is not
// an error: it means the job never reached execution (or was already closed).
func finishOpenRunTx(ctx context.Context, tx *sql.Tx, job Job, outcome string, actualSeconds float64, items, tokens int, attempt Attempt, now time.Time) error {
	var runID string
	err := tx.QueryRowContext(ctx, `SELECT run_id FROM schedule_runs
		WHERE job_id = ? AND outcome = ? ORDER BY started_at DESC LIMIT 1`,
		job.ID, runOutcomeRunning).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read open run for job %s: %w", job.ID, err)
	}
	if actualSeconds < 0 {
		actualSeconds = 0
	}
	if _, err := tx.ExecContext(ctx, `UPDATE schedule_runs SET
		outcome = ?, finished_at = ?, actual_seconds = ?, items = ?, tokens = ?,
		failure_kind = ?, peak_ram_bytes = ?, peak_cpu_milli = ?, peak_vram_bytes = ?
		WHERE run_id = ?`,
		outcome, formatTime(now), actualSeconds, items, tokens,
		string(attempt.Failure), attempt.Peak.RAMBytes, attempt.Peak.CPUMilli, attempt.Peak.VRAMBytes, runID); err != nil {
		return fmt.Errorf("close run for job %s: %w", job.ID, err)
	}
	return nil
}

func markModelUsedTx(ctx context.Context, tx *sql.Tx, model string, dwell time.Duration, now time.Time) (bool, error) {
	if strings.TrimSpace(model) == "" {
		return false, nil
	}
	var lastUsed string
	err := tx.QueryRowContext(ctx, `SELECT last_used_at FROM schedule_models WHERE model = ?`, model).Scan(&lastUsed)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_models (model, first_loaded_at, last_used_at) VALUES (?,?,?)`,
			model, formatTime(now), formatTime(now)); err != nil {
			return false, fmt.Errorf("record first model load %s: %w", model, err)
		}
		return true, nil
	case err != nil:
		return false, fmt.Errorf("read model dwell for %s: %w", model, err)
	}
	last, err := parseTime(lastUsed)
	if err != nil {
		return false, err
	}
	hot := dwell > 0 && now.Sub(last) < dwell
	if err := touchModelTx(ctx, tx, model, now); err != nil {
		return false, err
	}
	return !hot, nil
}

func touchModelTx(ctx context.Context, tx *sql.Tx, model string, now time.Time) error {
	if strings.TrimSpace(model) == "" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_models (model, first_loaded_at, last_used_at)
		VALUES (?,?,?)
		ON CONFLICT(model) DO UPDATE SET last_used_at = excluded.last_used_at`,
		model, formatTime(now), formatTime(now)); err != nil {
		return fmt.Errorf("touch model %s: %w", model, err)
	}
	return nil
}

// HotModels returns the models still inside their dwell window at now.
func (s *Store) HotModels(ctx context.Context, dwell time.Duration) (map[string]time.Time, error) {
	if dwell <= 0 {
		dwell = DefaultModelDwell
	}
	now := s.now()
	cutoff := now.Add(-dwell)
	rows, err := s.db.QueryContext(ctx, `SELECT model, last_used_at FROM schedule_models WHERE last_used_at > ?`, formatTime(cutoff))
	if err != nil {
		return nil, fmt.Errorf("read hot models: %w", err)
	}
	defer rows.Close()
	hot := map[string]time.Time{}
	for rows.Next() {
		var model, lastUsed string
		if err := rows.Scan(&model, &lastUsed); err != nil {
			return nil, err
		}
		at, err := parseTime(lastUsed)
		if err != nil {
			return nil, err
		}
		hot[model] = at
	}
	return hot, rows.Err()
}

// elapsedSeconds is how long the current attempt has run.
func elapsedSeconds(job Job, now time.Time) float64 {
	started := job.AttemptStartedAt
	if started == nil {
		started = job.StartedAt
	}
	if started == nil {
		return 0
	}
	elapsed := now.Sub(*started).Seconds()
	if elapsed < 0 {
		return 0
	}
	return elapsed
}

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func formatTimePointer(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTime(*t)
}

func parseTime(raw string) (time.Time, error) {
	parsed, err := time.Parse(timeLayout, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse scheduler timestamp %q: %w", raw, err)
	}
	return parsed.UTC(), nil
}

func nullableTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTime(*t)
}

func scanOptionalTime(raw sql.NullString) (*time.Time, error) {
	if !raw.Valid || raw.String == "" {
		return nil, nil
	}
	parsed, err := parseTime(raw.String)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

// encodeCommand stores a command as JSON; no command is the empty string.
func encodeCommand(command *Command) (string, error) {
	if command == nil {
		return "", nil
	}
	raw, err := json.Marshal(command)
	if err != nil {
		return "", fmt.Errorf("encode job command: %w", err)
	}
	return string(raw), nil
}

func decodeCommand(raw string) (*Command, error) {
	if raw == "" {
		return nil, nil
	}
	var command Command
	if err := json.Unmarshal([]byte(raw), &command); err != nil {
		return nil, fmt.Errorf("decode job command: %w", err)
	}
	return &command, nil
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimRight(strings.Repeat("?,", n), ",")
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func buildDSN(path string) string {
	return "file:" + url.PathEscape(path) + "?_txlock=immediate&_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=temp_store(MEMORY)"
}

func (s *Store) withTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin scheduler transaction: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit scheduler transaction: %w", err)
	}
	return nil
}

func (s *Store) withRetryableTx(ctx context.Context, fn func(*sql.Tx) error) error {
	var err error
	delay := scheduleTxRetryBase
	for attempt := 1; attempt <= scheduleTxRetryAttempts; attempt++ {
		err = s.withTx(ctx, fn)
		if err == nil || !isSQLiteLockContention(err) || attempt == scheduleTxRetryAttempts {
			return err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		delay *= 2
		if delay > scheduleTxRetryMax {
			delay = scheduleTxRetryMax
		}
	}
	return err
}

func isSQLiteLockContention(err error) bool {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		switch sqliteErr.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "table in the database is locked")
}
