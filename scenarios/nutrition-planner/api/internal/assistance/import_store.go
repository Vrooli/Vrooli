package assistance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/vrooli/api-core/database"

	"nutrition-planner/internal/jobs"
)

var ErrImportNotFound = errors.New("meal import not found")
var ErrImportAttemptsOutOfRange = errors.New("meal import attempts are outside the supported range")

func validateImportAttempts(attempts int) error {
	if attempts < 0 || attempts > math.MaxInt32 {
		return ErrImportAttemptsOutOfRange
	}
	return nil
}

type ImportSource struct {
	Kind  string
	Name  string
	Text  string
	Image []byte
}

type ImportedRecipe struct {
	OriginalText string
	FinalURL     string
	ObservedAt   string
	SourceDigest string
	Proposal     MealProposal
	Instructions []string
}

type ImportJob struct {
	ID          string
	WorkspaceID string
	Source      ImportSource
	State       jobs.State
	Attempts    int
	LeaseUntil  int64
	Result      ImportedRecipe
	ErrorCode   string
}

type ImportRepository interface {
	Stage(context.Context, ImportJob) (ImportJob, error)
	Get(context.Context, string, string) (ImportJob, error)
	Replace(context.Context, ImportJob, ImportJob) (bool, error)
}

type sqliteImportRepository struct {
	db database.SQLExecutor
}

func NewSQLiteImportRepository(db database.SQLExecutor) ImportRepository {
	return &sqliteImportRepository{db: db}
}

func (r *sqliteImportRepository) Stage(ctx context.Context, job ImportJob) (ImportJob, error) {
	_, err := r.db.ExecContext(ctx, `INSERT INTO meal_capture_imports(id,workspace_id,source_kind,source_name,source_text,source_image,state)
		VALUES(?,?,?,?,?,COALESCE(?,X''),?) ON CONFLICT(id) DO NOTHING`, job.ID, job.WorkspaceID, job.Source.Kind, job.Source.Name, job.Source.Text, job.Source.Image, jobs.Queued)
	if err != nil {
		return ImportJob{}, err
	}
	return r.Get(ctx, job.WorkspaceID, job.ID)
}

func (r *sqliteImportRepository) Get(ctx context.Context, workspaceID, id string) (ImportJob, error) {
	job := ImportJob{ID: id, WorkspaceID: workspaceID}
	var raw string
	err := r.db.QueryRowContext(ctx, `SELECT source_kind, source_name, source_text, source_image, state, attempts, lease_until_unix, result_json, error_code
		FROM meal_capture_imports WHERE workspace_id=? AND id=?`, workspaceID, id).Scan(
		&job.Source.Kind, &job.Source.Name, &job.Source.Text, &job.Source.Image, &job.State, &job.Attempts, &job.LeaseUntil, &raw, &job.ErrorCode)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportJob{}, ErrImportNotFound
	}
	if err != nil {
		return ImportJob{}, err
	}
	if err := validateImportAttempts(job.Attempts); err != nil {
		return ImportJob{}, err
	}
	return job, json.Unmarshal([]byte(raw), &job.Result)
}

func (r *sqliteImportRepository) Replace(ctx context.Context, previous, next ImportJob) (bool, error) {
	if err := validateImportAttempts(next.Attempts); err != nil {
		return false, err
	}
	resultJSON, err := json.Marshal(next.Result)
	if err != nil {
		return false, err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE meal_capture_imports SET state=?, attempts=?, lease_until_unix=?, result_json=?, error_code=?
		WHERE workspace_id=? AND id=? AND state=? AND attempts=?`,
		next.State, next.Attempts, next.LeaseUntil, string(resultJSON), next.ErrorCode,
		previous.WorkspaceID, previous.ID, previous.State, previous.Attempts)
	if err != nil {
		return false, err
	}
	updated, err := result.RowsAffected()
	return updated > 0, err
}

func (j ImportJob) interrupted(now time.Time) bool {
	return j.State == jobs.Running && j.LeaseUntil <= now.Unix()
}
