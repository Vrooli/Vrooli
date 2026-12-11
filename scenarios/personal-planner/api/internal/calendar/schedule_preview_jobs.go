package calendar

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

//go:embed schedule_preview_jobs.sql
var schedulePreviewJobsSchema string

const (
	maxBackgroundPreviewCandidates = 1000
	maxBackgroundPreviewDays       = 90
	maxQueuedSchedulePreviews      = 16
	maxTrackedSchedulePreviews     = 1024
	schedulePreviewJobLifetime     = 24 * time.Hour
	schedulePreviewJobTimeout      = 45 * time.Second
)

var (
	ErrSchedulePreviewJobMissing = errors.New("schedule preview job is unavailable")
	ErrSchedulePreviewJobsBusy   = errors.New("a schedule preview is already running or the queue is full")
)

type schedulePreviewWorkspaces interface {
	WithExistingWorkspace(context.Context, string, func(*database.RoutedDB) error) error
	WithBackgroundWorkspace(context.Context, string, func(*database.RoutedDB) error) error
}

type SchedulePreviewJob struct {
	ID, State, Failure string
	Completed          int
	Input              SchedulePreviewInput
	Proposal           *ScheduleProposal
}

type SchedulePreviewJobs struct {
	db         *sql.DB
	workspaces schedulePreviewWorkspaces
	clock      schedule.Clock
	logger     *log.Logger
	wake       chan struct{}
	stop       context.CancelFunc
	done       chan struct{}
	mu         sync.Mutex
	activeID   string
	cancel     context.CancelFunc
}

func NewSchedulePreviewJobs(ctx context.Context, db *sql.DB, workspaces schedulePreviewWorkspaces, clock schedule.Clock, logger *log.Logger) (*SchedulePreviewJobs, error) {
	if err := database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(func() string { return schedulePreviewJobsSchema })); err != nil {
		return nil, err
	}
	// A worker is owned by the Planner runtime. A restarter reuses the same
	// private-workspace proposal receipt if the last worker committed the result.
	if _, err := db.ExecContext(ctx, `UPDATE calendar_schedule_preview_jobs SET state='queued',completed=0 WHERE state='running'`); err != nil {
		return nil, err
	}
	worker, stop := context.WithCancel(ctx)
	jobs := &SchedulePreviewJobs{db: db, workspaces: workspaces, clock: clock, logger: logger, wake: make(chan struct{}, 1), stop: stop, done: make(chan struct{})}
	go jobs.run(worker)
	return jobs, nil
}

func (s *SchedulePreviewJobs) Close() {
	s.stop()
	<-s.done
}

func validPreviewJobID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.String() == value
}

const schedulePreviewJobColumns = `id,state,completed,failure,input_json`
const selectSchedulePreviewJob = `SELECT ` + schedulePreviewJobColumns + ` FROM calendar_schedule_preview_jobs`

func scanSchedulePreviewJob(row interface{ Scan(...any) error }) (SchedulePreviewJob, error) {
	var job SchedulePreviewJob
	var payload []byte
	if err := row.Scan(&job.ID, &job.State, &job.Completed, &job.Failure, &payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return job, ErrSchedulePreviewJobMissing
		}
		return job, err
	}
	if err := readSchedulePreviewJobInput(payload, &job.Input); err != nil {
		return SchedulePreviewJob{}, err
	}
	return job, checkSchedulePreviewJobProgress(job)
}

func validateBackgroundSchedulePreview(in SchedulePreviewInput) error {
	if err := validateSchedulePreview(in, maxBackgroundPreviewCandidates, maxBackgroundPreviewDays); err != nil {
		return err
	}
	for _, id := range in.WorkItemIDs {
		if len(id) > 256 {
			return ErrInvalidAllocation{"work_item_ids", "work item IDs must be at most 256 bytes"}
		}
	}
	return nil
}

func readSchedulePreviewJobInput(payload []byte, input *SchedulePreviewInput) error {
	if err := json.Unmarshal(payload, input); err != nil {
		return ErrInvalidCalendarData{Field: "schedule preview input"}
	}
	if err := validateBackgroundSchedulePreview(*input); err != nil {
		return ErrInvalidCalendarData{Field: "schedule preview input"}
	}
	return nil
}

func checkSchedulePreviewJobProgress(job SchedulePreviewJob) error {
	if job.Completed < 0 || job.Completed > len(job.Input.WorkItemIDs) {
		return ErrInvalidCalendarData{Field: "schedule preview progress"}
	}
	return nil
}

func (s *SchedulePreviewJobs) Start(ctx context.Context, ownerKey, ownerSubject, requestKey string, in SchedulePreviewInput) (SchedulePreviewJob, error) {
	if !validPreviewJobID(requestKey) {
		return SchedulePreviewJob{}, ErrInvalidAllocation{"request_key", "provide a UUID"}
	}
	if err := validateBackgroundSchedulePreview(in); err != nil {
		return SchedulePreviewJob{}, err
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return SchedulePreviewJob{}, err
	}
	job, err := s.enqueue(ctx, ownerKey, ownerSubject, requestKey, in, string(payload))
	if err != nil {
		return SchedulePreviewJob{}, err
	}
	s.signal()
	return s.loadResult(ctx, ownerKey, job, false)
}

func (s *SchedulePreviewJobs) enqueue(ctx context.Context, ownerKey, ownerSubject, requestKey string, in SchedulePreviewInput, payload string) (SchedulePreviewJob, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SchedulePreviewJob{}, err
	}
	defer tx.Rollback()
	now := s.clock.Now()
	// The pruning write acquires the queue lock before replay and capacity
	// checks, including when another caller uses a different DB connection.
	if _, err := tx.ExecContext(ctx, `DELETE FROM calendar_schedule_preview_jobs WHERE expires_at<=?`, now.Unix()); err != nil {
		return SchedulePreviewJob{}, err
	}
	var previous string
	var job SchedulePreviewJob
	err = tx.QueryRowContext(ctx, `SELECT id,state,completed,failure,input_json
		FROM calendar_schedule_preview_jobs WHERE owner_key=? AND request_key=?`, ownerKey, requestKey).
		Scan(&job.ID, &job.State, &job.Completed, &job.Failure, &previous)
	switch {
	case err == nil:
		if previous != payload {
			return SchedulePreviewJob{}, ErrScheduleCommandConflict{"background schedule preview"}
		}
		job.Input = in
		return job, checkSchedulePreviewJobProgress(job)
	case !errors.Is(err, sql.ErrNoRows):
		return SchedulePreviewJob{}, err
	}

	var active, pending, tracked int
	if err := tx.QueryRowContext(ctx, `SELECT
		COUNT(*) FILTER (WHERE owner_key=? AND state IN ('queued','running')),
		COUNT(*) FILTER (WHERE state IN ('queued','running')),COUNT(*)
		FROM calendar_schedule_preview_jobs`, ownerKey).Scan(&active, &pending, &tracked); err != nil {
		return SchedulePreviewJob{}, err
	}
	if active > 0 || pending >= maxQueuedSchedulePreviews || tracked >= maxTrackedSchedulePreviews {
		return SchedulePreviewJob{}, ErrSchedulePreviewJobsBusy
	}
	job = SchedulePreviewJob{ID: uuid.NewString(), State: "queued", Input: in}
	if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_schedule_preview_jobs
		(id,owner_key,owner_subject,request_key,input_json,state,created_at,expires_at)
		VALUES(?,?,?,?,?,'queued',?,?)`, job.ID, ownerKey, ownerSubject, requestKey, payload, now.Unix(), now.Add(schedulePreviewJobLifetime).Unix()); err != nil {
		return SchedulePreviewJob{}, err
	}
	return job, tx.Commit()
}

func (s *SchedulePreviewJobs) Get(ctx context.Context, ownerKey, id string) (SchedulePreviewJob, error) {
	job, err := s.find(ctx, ownerKey, id)
	if err != nil {
		return SchedulePreviewJob{}, err
	}
	return s.loadResult(ctx, ownerKey, job, id == "")
}

func (s *SchedulePreviewJobs) find(ctx context.Context, ownerKey, id string) (SchedulePreviewJob, error) {
	latest := id == ""
	query := selectSchedulePreviewJob + ` WHERE owner_key=? AND expires_at>?`
	args := []any{ownerKey, s.clock.Now().Unix()}
	if latest {
		query += ` ORDER BY created_at DESC,rowid DESC LIMIT 1`
	} else {
		if !validPreviewJobID(id) {
			return SchedulePreviewJob{}, ErrSchedulePreviewJobMissing
		}
		query += ` AND id=?`
		args = append(args, id)
	}
	return scanSchedulePreviewJob(s.db.QueryRowContext(ctx, query, args...))
}

func (s *SchedulePreviewJobs) Cancel(ctx context.Context, ownerKey, id string) (SchedulePreviewJob, error) {
	if !validPreviewJobID(id) {
		return SchedulePreviewJob{}, ErrSchedulePreviewJobMissing
	}
	job, err := scanSchedulePreviewJob(s.db.QueryRowContext(ctx, `UPDATE calendar_schedule_preview_jobs
		SET state='canceled',owner_subject='' WHERE owner_key=? AND id=? AND expires_at>?
		AND state IN ('queued','running') RETURNING `+schedulePreviewJobColumns, ownerKey, id, s.clock.Now().Unix()))
	if errors.Is(err, ErrSchedulePreviewJobMissing) {
		job, err = s.find(ctx, ownerKey, id)
		if err != nil || job.State != "ready" {
			return job, err
		}
		return s.discardReady(ctx, ownerKey, job)
	}
	if err != nil {
		return SchedulePreviewJob{}, err
	}
	s.mu.Lock()
	if s.activeID == id {
		s.cancel()
	}
	s.mu.Unlock()
	return job, nil
}

func (s *SchedulePreviewJobs) discardReady(ctx context.Context, ownerKey string, job SchedulePreviewJob) (SchedulePreviewJob, error) {
	// Revoke the proposal in the same workspace transaction that serializes
	// Apply. Publish cancellation only after the draft is no longer usable.
	err := s.workspaces.WithBackgroundWorkspace(ctx, ownerKey, func(db *database.RoutedDB) error {
		return discardSchedulePreviewReceipt(ctx, db, job.ID)
	})
	if err != nil {
		return SchedulePreviewJob{}, err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE calendar_schedule_preview_jobs SET state='canceled'
		WHERE owner_key=? AND id=? AND state='ready'`, ownerKey, job.ID)
	job.State = "canceled"
	return job, err
}

func (s *SchedulePreviewJobs) loadResult(ctx context.Context, ownerKey string, job SchedulePreviewJob, latest bool) (SchedulePreviewJob, error) {
	if job.State != "ready" {
		return job, nil
	}
	err := s.workspaces.WithExistingWorkspace(ctx, ownerKey, func(db *database.RoutedDB) error {
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return err
		}
		defer tx.Rollback()
		proposal, applied, err := readSchedulePreviewReceipt(ctx, tx, job.ID)
		if errors.Is(err, errSchedulePreviewDiscarded) {
			// The workspace transaction may have committed before cancellation
			// could be published to the queue.
			job.State = "canceled"
			return nil
		}
		if err != nil {
			return err
		}
		if latest && applied {
			return ErrSchedulePreviewJobMissing
		}
		job.Proposal = &proposal
		return nil
	})
	return job, err
}

func (s *SchedulePreviewJobs) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
