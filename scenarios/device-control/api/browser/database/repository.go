package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/sirupsen/logrus"
)

// Repository defines the interface for database operations.
// The database serves as an INDEX for queryable data.
// Actual workflow definitions and execution details live on disk as JSON files.
type Repository interface {
	// Project operations
	CreateProject(ctx context.Context, project *ProjectIndex) error
	GetProject(ctx context.Context, id uuid.UUID) (*ProjectIndex, error)
	GetProjectByName(ctx context.Context, name string) (*ProjectIndex, error)
	GetProjectByFolderPath(ctx context.Context, folderPath string) (*ProjectIndex, error)
	UpdateProject(ctx context.Context, project *ProjectIndex) error
	DeleteProject(ctx context.Context, id uuid.UUID) error
	ListProjects(ctx context.Context, limit, offset int) ([]*ProjectIndex, error)
	GetProjectStats(ctx context.Context, projectID uuid.UUID) (*ProjectStats, error)
	GetProjectsStats(ctx context.Context, projectIDs []uuid.UUID) (map[uuid.UUID]*ProjectStats, error)

	// Workflow index operations (actual data is on disk)
	CreateWorkflow(ctx context.Context, workflow *WorkflowIndex) error
	GetWorkflow(ctx context.Context, id uuid.UUID) (*WorkflowIndex, error)
	GetWorkflowByName(ctx context.Context, name, folderPath string) (*WorkflowIndex, error)
	GetWorkflowByNameInProject(ctx context.Context, projectID uuid.UUID, name, folderPath string) (*WorkflowIndex, error)
	UpdateWorkflow(ctx context.Context, workflow *WorkflowIndex) error
	DeleteWorkflow(ctx context.Context, id uuid.UUID) error
	ListWorkflows(ctx context.Context, folderPath string, limit, offset int) ([]*WorkflowIndex, error)
	ListWorkflowsByProject(ctx context.Context, projectID uuid.UUID, limit, offset int) ([]*WorkflowIndex, error)

	// Execution index operations (detailed results are on disk)
	CreateExecution(ctx context.Context, execution *ExecutionIndex) error
	GetExecution(ctx context.Context, id uuid.UUID) (*ExecutionIndex, error)
	// UpdateExecution updates the full execution row; prefer targeted updates for lifecycle/result path changes.
	UpdateExecution(ctx context.Context, execution *ExecutionIndex) error
	UpdateExecutionStatus(ctx context.Context, id uuid.UUID, status string, errorMessage *string, completedAt *time.Time, updatedAt time.Time) error
	UpdateExecutionResult(ctx context.Context, id uuid.UUID, resultPath string, counts ExecutionCounts, updatedAt time.Time) error
	DeleteExecution(ctx context.Context, id uuid.UUID) error
	ListExecutions(ctx context.Context, query ExecutionQuery) ([]*ExecutionIndex, int, error)

	// Settings operations (key-value store)
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	DeleteSetting(ctx context.Context, key string) error

	// Asset operations (project file index)
	CreateAsset(ctx context.Context, asset *AssetIndex) error
	GetAsset(ctx context.Context, projectID uuid.UUID, filePath string) (*AssetIndex, error)
	GetAssetByID(ctx context.Context, id uuid.UUID) (*AssetIndex, error)
	UpdateAsset(ctx context.Context, asset *AssetIndex) error
	DeleteAsset(ctx context.Context, id uuid.UUID) error
	DeleteAssetByPath(ctx context.Context, projectID uuid.UUID, filePath string) error
	DeleteAssetsByProject(ctx context.Context, projectID uuid.UUID) error
	ListAssetsByProject(ctx context.Context, projectID uuid.UUID, limit, offset int) ([]*AssetIndex, error)
}

// repository implements the Repository interface
type repository struct {
	db  *DB
	log *logrus.Logger
}

type executionWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// NewRepository creates a new repository instance
func NewRepository(db *DB, log *logrus.Logger) Repository {
	return &repository{
		db:  db,
		log: log,
	}
}

// Compile-time interface enforcement
var _ Repository = (*repository)(nil)

const (
	projectSelectColumns      = "id, name, folder_path, created_at, updated_at"
	workflowSelectColumns     = "id, project_id, name, folder_path, file_path, version, created_at, updated_at"
	executionProjectPredicate = "(adhoc_project_id = ? OR (adhoc_project_id IS NULL AND workflow_id IN (SELECT id FROM workflows WHERE project_id = ?)))"
	executionSelectColumns    = "id, workflow_id, adhoc_project_id, status, started_at, completed_at, COALESCE(error_message, '') as error_message, COALESCE(result_path, '') as result_path, resumed_from_id, created_at, updated_at"
	assetSelectColumns        = "id, project_id, file_path, file_name, COALESCE(file_size, 0) as file_size, COALESCE(mime_type, '') as mime_type, created_at, updated_at"
)

func appendLimitOffset(query string, limit, offset int) (string, []any) {
	var args []any
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}
	if offset > 0 {
		query += " OFFSET ?"
		args = append(args, offset)
	}
	return query, args
}

// ============================================================================
// Project Operations
// ============================================================================

func (r *repository) CreateProject(ctx context.Context, project *ProjectIndex) error {
	if project.ID == uuid.Nil {
		project.ID = uuid.New()
	}

	query := `INSERT INTO projects (id, name, folder_path) VALUES (:id, :name, :folder_path)`
	_, err := r.db.NamedExecContext(ctx, query, project)
	if err != nil {
		r.log.WithError(err).Error("Failed to create project")
		return fmt.Errorf("failed to create project: %w", err)
	}
	return nil
}

func (r *repository) GetProject(ctx context.Context, id uuid.UUID) (*ProjectIndex, error) {
	query := r.db.Rebind(fmt.Sprintf("SELECT %s FROM projects WHERE id = ?", projectSelectColumns))
	var project ProjectIndex
	if err := r.db.GetContext(ctx, &project, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get project: %w", err)
	}
	return &project, nil
}

func (r *repository) GetProjectByName(ctx context.Context, name string) (*ProjectIndex, error) {
	query := r.db.Rebind(fmt.Sprintf("SELECT %s FROM projects WHERE name = ?", projectSelectColumns))
	var project ProjectIndex
	if err := r.db.GetContext(ctx, &project, query, name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get project by name: %w", err)
	}
	return &project, nil
}

func (r *repository) GetProjectByFolderPath(ctx context.Context, folderPath string) (*ProjectIndex, error) {
	query := r.db.Rebind(fmt.Sprintf("SELECT %s FROM projects WHERE folder_path = ?", projectSelectColumns))
	var project ProjectIndex
	if err := r.db.GetContext(ctx, &project, query, folderPath); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get project by folder path: %w", err)
	}
	return &project, nil
}

func (r *repository) UpdateProject(ctx context.Context, project *ProjectIndex) error {
	query := `UPDATE projects SET name = :name, folder_path = :folder_path WHERE id = :id`
	_, err := r.db.NamedExecContext(ctx, query, project)
	if err != nil {
		return fmt.Errorf("failed to update project: %w", err)
	}
	return nil
}

func (r *repository) DeleteProject(ctx context.Context, id uuid.UUID) error {
	query := r.db.Rebind(`DELETE FROM projects WHERE id = ?`)
	_, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete project: %w", err)
	}
	return nil
}

func (r *repository) ListProjects(ctx context.Context, limit, offset int) ([]*ProjectIndex, error) {
	base := fmt.Sprintf("SELECT %s FROM projects ORDER BY updated_at DESC", projectSelectColumns)
	queryWithPaging, args := appendLimitOffset(base, limit, offset)
	query := r.db.Rebind(queryWithPaging)
	var projects []*ProjectIndex
	if err := r.db.SelectContext(ctx, &projects, query, args...); err != nil {
		return nil, fmt.Errorf("failed to list projects: %w", err)
	}
	return projects, nil
}

func (r *repository) GetProjectStats(ctx context.Context, projectID uuid.UUID) (*ProjectStats, error) {
	statsByID, err := r.GetProjectsStats(ctx, []uuid.UUID{projectID})
	if err != nil {
		return nil, err
	}
	if stats, ok := statsByID[projectID]; ok {
		return stats, nil
	}
	return &ProjectStats{ProjectID: projectID}, nil
}

func (r *repository) GetProjectsStats(ctx context.Context, projectIDs []uuid.UUID) (map[uuid.UUID]*ProjectStats, error) {
	result := make(map[uuid.UUID]*ProjectStats, len(projectIDs))
	if len(projectIDs) == 0 {
		return result, nil
	}

	// last_execution is an aggregate (MAX), so the result column has no
	// declared SQL type that the driver could use to auto-convert text
	// to time.Time. Scan into a string and parse explicitly — keeps the
	// time format contract (RFC3339Nano) visible in code instead of
	// relying on the driver's column-type heuristic.
	query, args, err := sqlx.In(`
		SELECT
			p.id AS project_id,
			COUNT(DISTINCT w.id) AS workflow_count,
			COUNT(DISTINCT e.id) AS execution_count,
			MAX(e.started_at) AS last_execution
		FROM projects p
		LEFT JOIN workflows w ON w.project_id = p.id
		LEFT JOIN executions e ON e.workflow_id = w.id
		WHERE p.id IN (?)
		GROUP BY p.id
	`, projectIDs)
	if err != nil {
		return nil, fmt.Errorf("prepare project stats query: %w", err)
	}

	query = r.db.Rebind(query)
	type rawStats struct {
		ProjectID      uuid.UUID      `db:"project_id"`
		WorkflowCount  int            `db:"workflow_count"`
		ExecutionCount int            `db:"execution_count"`
		LastExecution  sql.NullString `db:"last_execution"`
	}
	var rows []*rawStats
	if err := r.db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, fmt.Errorf("failed to get project stats: %w", err)
	}

	for _, row := range rows {
		if row == nil {
			continue
		}
		stats := &ProjectStats{
			ProjectID:      row.ProjectID,
			WorkflowCount:  row.WorkflowCount,
			ExecutionCount: row.ExecutionCount,
		}
		if row.LastExecution.Valid {
			parsed, err := parseTimestamp(row.LastExecution.String)
			if err != nil {
				return nil, fmt.Errorf("parse last_execution for project %s: %w", row.ProjectID, err)
			}
			stats.LastExecution = &parsed
		}
		result[row.ProjectID] = stats
	}
	for _, id := range projectIDs {
		if _, ok := result[id]; !ok {
			result[id] = &ProjectStats{ProjectID: id}
		}
	}
	return result, nil
}

// parseTimestamp parses the text shapes SQLite stores time values in
// for this scenario:
//
//   - modernc.org/sqlite's _time_format=sqlite shape (the production
//     and test DSN both opt into it):
//     "2006-01-02 15:04:05.999999999-07:00".
//   - SQLite's CURRENT_TIMESTAMP default ("2006-01-02 15:04:05"),
//     produced when a NULL value falls through to the column DEFAULT.
//   - RFC3339Nano.
//   - Go's historical time.Time.String() representation
//     ("2006-01-02 15:04:05.999999999 -0700 MST"). Parsing that durable
//     legacy form at the read boundary prevents one old execution from
//     making the entire project catalog unavailable.
//
// Aggregate columns (MAX(started_at), MIN(...)) strip the declared
// SQL type so the driver's auto-conversion can't fire; callers must
// scan as string and use this helper.
func parseTimestamp(raw string) (time.Time, error) {
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05",
		time.RFC3339Nano,
		time.RFC3339,
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized timestamp format: %q", raw)
}

// ============================================================================
// Workflow Index Operations
// ============================================================================

func (r *repository) CreateWorkflow(ctx context.Context, workflow *WorkflowIndex) error {
	if workflow.ID == uuid.Nil {
		workflow.ID = uuid.New()
	}
	if workflow.Version == 0 {
		workflow.Version = 1
	}

	query := `INSERT INTO workflows (id, project_id, name, folder_path, file_path, version)
	          VALUES (:id, :project_id, :name, :folder_path, :file_path, :version)`
	_, err := r.db.NamedExecContext(ctx, query, workflow)
	if err != nil {
		r.log.WithError(err).Error("Failed to create workflow")
		return fmt.Errorf("failed to create workflow: %w", err)
	}
	return nil
}

func (r *repository) GetWorkflow(ctx context.Context, id uuid.UUID) (*WorkflowIndex, error) {
	query := r.db.Rebind(fmt.Sprintf("SELECT %s FROM workflows WHERE id = ?", workflowSelectColumns))
	var workflow WorkflowIndex
	if err := r.db.GetContext(ctx, &workflow, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get workflow: %w", err)
	}
	return &workflow, nil
}

func (r *repository) GetWorkflowByName(ctx context.Context, name, folderPath string) (*WorkflowIndex, error) {
	query := r.db.Rebind(fmt.Sprintf("SELECT %s FROM workflows WHERE name = ? AND folder_path = ?", workflowSelectColumns))
	var workflow WorkflowIndex
	if err := r.db.GetContext(ctx, &workflow, query, name, folderPath); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get workflow by name: %w", err)
	}
	return &workflow, nil
}

func (r *repository) GetWorkflowByNameInProject(ctx context.Context, projectID uuid.UUID, name, folderPath string) (*WorkflowIndex, error) {
	query := r.db.Rebind(fmt.Sprintf("SELECT %s FROM workflows WHERE project_id = ? AND name = ? AND folder_path = ?", workflowSelectColumns))
	var workflow WorkflowIndex
	if err := r.db.GetContext(ctx, &workflow, query, projectID, name, folderPath); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get workflow by name in project: %w", err)
	}
	return &workflow, nil
}

func (r *repository) UpdateWorkflow(ctx context.Context, workflow *WorkflowIndex) error {
	query := `UPDATE workflows SET project_id = :project_id, name = :name, folder_path = :folder_path,
	          file_path = :file_path, version = :version WHERE id = :id`
	_, err := r.db.NamedExecContext(ctx, query, workflow)
	if err != nil {
		return fmt.Errorf("failed to update workflow: %w", err)
	}
	return nil
}

func (r *repository) DeleteWorkflow(ctx context.Context, id uuid.UUID) error {
	query := r.db.Rebind(`DELETE FROM workflows WHERE id = ?`)
	_, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete workflow: %w", err)
	}
	return nil
}

func (r *repository) ListWorkflows(ctx context.Context, folderPath string, limit, offset int) ([]*WorkflowIndex, error) {
	base := fmt.Sprintf("SELECT %s FROM workflows", workflowSelectColumns)
	var args []any
	if folderPath != "" {
		base += " WHERE folder_path = ?"
		args = append(args, folderPath)
	}
	base += " ORDER BY updated_at DESC"
	queryWithPaging, pagingArgs := appendLimitOffset(base, limit, offset)
	args = append(args, pagingArgs...)
	query := r.db.Rebind(queryWithPaging)

	var workflows []*WorkflowIndex
	if err := r.db.SelectContext(ctx, &workflows, query, args...); err != nil {
		return nil, fmt.Errorf("failed to list workflows: %w", err)
	}
	return workflows, nil
}

func (r *repository) ListWorkflowsByProject(ctx context.Context, projectID uuid.UUID, limit, offset int) ([]*WorkflowIndex, error) {
	base := fmt.Sprintf("SELECT %s FROM workflows WHERE project_id = ? ORDER BY updated_at DESC", workflowSelectColumns)
	queryWithPaging, pagingArgs := appendLimitOffset(base, limit, offset)
	args := append([]any{projectID}, pagingArgs...)
	query := r.db.Rebind(queryWithPaging)
	var workflows []*WorkflowIndex
	if err := r.db.SelectContext(ctx, &workflows, query, args...); err != nil {
		return nil, fmt.Errorf("failed to list workflows by project: %w", err)
	}
	return workflows, nil
}

// ============================================================================
// Execution Index Operations
// ============================================================================

func (r *repository) CreateExecution(ctx context.Context, execution *ExecutionIndex) error {
	if execution.ID == uuid.Nil {
		execution.ID = uuid.New()
	}
	if execution.TriggerType == "" {
		execution.TriggerType = "manual"
	}
	// Resolve the deployed schema before resume admission. Reading it through
	// the pool after Begin would starve a one-connection pool, and upgrading a
	// read transaction to a writer can fail under concurrent SQLite claims.
	query := `INSERT INTO executions (id, workflow_id, adhoc_project_id, status, started_at, error_message, result_path, resumed_from_id)
	          VALUES (:id, :workflow_id, :adhoc_project_id, :status, :started_at, :error_message, :result_path, :resumed_from_id)`
	if hasTriggerType, err := r.db.columnExists(ctx, "executions", "trigger_type"); err != nil {
		return fmt.Errorf("check executions.trigger_type column: %w", err)
	} else if hasTriggerType {
		query = `INSERT INTO executions (id, workflow_id, adhoc_project_id, status, trigger_type, started_at, error_message, result_path, resumed_from_id)
		          VALUES (:id, :workflow_id, :adhoc_project_id, :status, :trigger_type, :started_at, :error_message, :result_path, :resumed_from_id)`
	}
	if execution.ResumedFromID != nil || execution.Request != nil {
		return r.createClaimedExecution(ctx, execution, query)
	}
	return r.insertExecution(ctx, r.db, execution, query)
}

func (r *repository) insertExecution(ctx context.Context, exec executionWriter, execution *ExecutionIndex, query string) error {
	bound, args, err := sqlx.Named(query, execution)
	if err != nil {
		return err
	}
	_, err = exec.ExecContext(ctx, bound, args...)
	if err != nil {
		r.log.WithError(err).Error("Failed to create execution")
		return fmt.Errorf("failed to create execution: %w", err)
	}
	return nil
}

func (r *repository) createClaimedExecution(ctx context.Context, execution *ExecutionIndex, insert string) error {
	// BeginTx follows the request's routed pool, including a Test Genie lease.
	// The embedded sqlx.DB.BeginTxx always opens the primary database.
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin execution admission: %w", err)
	}
	defer tx.Rollback()

	if err := r.insertExecution(ctx, tx, execution, insert); err != nil {
		return err
	}
	if execution.Request != nil {
		if execution.ResumedFromID != nil {
			return ErrReconciliationRequired
		}
		if err := execution.Request.claim(ctx, tx, execution.ID); err != nil {
			return err
		}
	} else if err := claimResume(ctx, tx, execution); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit execution admission: %w", err)
	}
	return nil
}

func claimResume(ctx context.Context, tx *sql.Tx, execution *ExecutionIndex) error {
	var managed bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM workflow_execution_requests WHERE execution_id = ?)", execution.ResumedFromID.String()).Scan(&managed); err != nil {
		return err
	}
	if managed {
		return ErrReconciliationRequired
	}
	result, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO execution_resume_claims (source_execution_id, child_execution_id)
		VALUES (?, ?)
	`, execution.ResumedFromID.String(), execution.ID.String())
	if err != nil {
		return fmt.Errorf("claim resumable execution %s: %w", execution.ResumedFromID, err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read resumed execution claim result: %w", err)
	}
	if inserted == 0 {
		var childID, childStatus string
		query := `
			SELECT e.id, e.status
			FROM execution_resume_claims AS c
			JOIN executions AS e ON e.id = c.child_execution_id
			WHERE c.source_execution_id = ?
		`
		if err := tx.QueryRowContext(ctx, query, execution.ResumedFromID.String()).Scan(&childID, &childStatus); err != nil {
			return fmt.Errorf("load existing resume claim for %s: %w", execution.ResumedFromID, err)
		}
		if childStatus == ExecutionStatusPending || childStatus == ExecutionStatusRunning {
			return fmt.Errorf("%w: execution %s already has active resumed child %s", ErrResumeAlreadyActive, execution.ResumedFromID, childID)
		}
		update := `
			UPDATE execution_resume_claims
			SET child_execution_id = ?, created_at = CURRENT_TIMESTAMP
			WHERE source_execution_id = ? AND child_execution_id = ?
		`
		updated, err := tx.ExecContext(ctx, update, execution.ID.String(), execution.ResumedFromID.String(), childID)
		if err != nil {
			return fmt.Errorf("advance terminal resume claim for %s: %w", execution.ResumedFromID, err)
		}
		rows, err := updated.RowsAffected()
		if err != nil {
			return fmt.Errorf("read resume claim update result: %w", err)
		}
		if rows != 1 {
			return fmt.Errorf("%w: execution %s resume claim changed during admission", ErrResumeAlreadyActive, execution.ResumedFromID)
		}
	}
	return nil
}

func (r *repository) GetExecution(ctx context.Context, id uuid.UUID) (*ExecutionIndex, error) {
	query := r.db.Rebind(fmt.Sprintf("SELECT %s FROM executions WHERE id = ?", executionSelectColumns))
	var execution ExecutionIndex
	if err := r.db.GetContext(ctx, &execution, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get execution: %w", err)
	}
	return &execution, nil
}

func (r *repository) UpdateExecution(ctx context.Context, execution *ExecutionIndex) error {
	query := `UPDATE executions SET status = :status, completed_at = :completed_at,
	          error_message = :error_message, result_path = :result_path WHERE id = :id`
	_, err := r.db.NamedExecContext(ctx, query, execution)
	if err != nil {
		return fmt.Errorf("failed to update execution: %w", err)
	}
	return nil
}

func (r *repository) UpdateExecutionStatus(ctx context.Context, id uuid.UUID, status string, errorMessage *string, completedAt *time.Time, updatedAt time.Time) error {
	// First, fetch the current status to validate the transition
	current, err := r.GetExecution(ctx, id)
	if err != nil {
		return err
	}

	// Validate the status transition
	if err := ValidateStatusTransition(current.Status, status); err != nil {
		if r.log != nil {
			r.log.WithFields(logrus.Fields{
				"execution_id":   id,
				"current_status": current.Status,
				"new_status":     status,
			}).Warn("Invalid execution status transition attempted")
		}
		return err
	}

	query := r.db.Rebind("UPDATE executions SET status = ?, error_message = ?, completed_at = ?, updated_at = ? WHERE id = ?")
	errValue := ""
	if errorMessage != nil {
		errValue = *errorMessage
	}
	completeValue := sql.NullTime{}
	if completedAt != nil {
		completeValue = sql.NullTime{Time: *completedAt, Valid: true}
	}
	res, err := r.db.ExecContext(ctx, query, status, errValue, completeValue, updatedAt, id)
	if err != nil {
		return fmt.Errorf("failed to update execution status: %w", err)
	}
	if rows, rowsErr := res.RowsAffected(); rowsErr == nil && rows == 0 {
		return ErrNotFound
	}
	return nil
}

// ExecutionCounts describes final step outcomes in the result file. These
// absolute totals are safe to publish again after a retried index update.
type ExecutionCounts struct {
	Steps, FailedSteps, SelectorAttempts, FailedSelectors int
}

func (r *repository) UpdateExecutionResult(ctx context.Context, id uuid.UUID, resultPath string, counts ExecutionCounts, updatedAt time.Time) error {
	query := "UPDATE executions SET result_path = ?, updated_at = ?"
	args := []any{resultPath, updatedAt}
	if counts != (ExecutionCounts{}) {
		if counts.Steps < 1 || counts.FailedSteps < 0 || counts.FailedSteps > counts.Steps ||
			counts.FailedSelectors < 0 || counts.FailedSelectors > counts.SelectorAttempts ||
			counts.FailedSelectors > counts.FailedSteps || counts.SelectorAttempts-counts.FailedSelectors > counts.Steps-counts.FailedSteps {
			return errors.New("inconsistent execution observations")
		}
		query += ", observed_steps = ?, failed_steps = ?, selector_attempts = ?, failed_selectors = ?"
		args = append(args, counts.Steps, counts.FailedSteps, counts.SelectorAttempts, counts.FailedSelectors)
	}
	res, err := r.db.ExecContext(ctx, r.db.Rebind(query+" WHERE id = ?"), append(args, id)...)
	if err != nil {
		return fmt.Errorf("update execution result: %w", err)
	}
	if rows, rowsErr := res.RowsAffected(); rowsErr == nil && rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *repository) DeleteExecution(ctx context.Context, id uuid.UUID) error {
	query := r.db.Rebind(`DELETE FROM executions WHERE id = ?`)
	_, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete execution: %w", err)
	}
	return nil
}

// ListExecutions reads the matching count and page from the same routed
// transaction. Separate requests still observe separate history snapshots.
func (r *repository) ListExecutions(ctx context.Context, query ExecutionQuery) ([]*ExecutionIndex, int, error) {
	var conditions []string
	var args []any
	if query.ProjectID != nil {
		conditions = append(conditions, executionProjectPredicate)
		args = append(args, *query.ProjectID, *query.ProjectID)
	}
	if query.WorkflowID != nil {
		conditions = append(conditions, "workflow_id = ?")
		args = append(args, *query.WorkflowID)
	}
	if query.Status != "" {
		conditions = append(conditions, "status = ?")
		args = append(args, query.Status)
	}
	from := " FROM executions"
	if len(conditions) > 0 {
		from += " WHERE " + strings.Join(conditions, " AND ")
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, fmt.Errorf("begin execution query: %w", err)
	}
	defer tx.Rollback()
	var total int
	if err := tx.QueryRowContext(ctx, r.db.Rebind("SELECT COUNT(*)"+from), args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count executions: %w", err)
	}
	order := " ORDER BY started_at DESC, id DESC"
	if query.OldestFirst {
		order = " ORDER BY started_at ASC, id ASC"
	}
	paged, pagingArgs := appendLimitOffset("SELECT "+executionSelectColumns+from+order, query.Limit, query.Offset)
	rows, err := tx.QueryContext(ctx, r.db.Rebind(paged), append(args, pagingArgs...)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list executions: %w", err)
	}
	defer rows.Close()
	var executions []*ExecutionIndex
	if err := sqlx.StructScan(rows, &executions); err != nil {
		return nil, 0, fmt.Errorf("scan executions: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	return executions, total, nil
}

// ListLatestTerminalExecutionsPerWorkflow returns at most limit rows per
// workflow, ordered newest first within each workflow. Workflow IDs are
// chunked so the query remains below SQLite's bind-parameter limit.
func (r *repository) ListLatestTerminalExecutionsPerWorkflow(
	ctx context.Context,
	workflowIDs []uuid.UUID,
	projectID *uuid.UUID,
	statuses []string,
	limit int,
) ([]*ExecutionIndex, error) {
	if limit <= 0 || len(workflowIDs) == 0 || len(statuses) == 0 {
		return nil, nil
	}
	uniqueWorkflows := make([]uuid.UUID, 0, len(workflowIDs))
	seenWorkflows := make(map[uuid.UUID]struct{}, len(workflowIDs))
	for _, workflowID := range workflowIDs {
		if _, ok := seenWorkflows[workflowID]; ok {
			continue
		}
		seenWorkflows[workflowID] = struct{}{}
		uniqueWorkflows = append(uniqueWorkflows, workflowID)
	}
	for _, status := range statuses {
		if !IsTerminalStatus(status) {
			return nil, fmt.Errorf("status %q is not terminal", status)
		}
	}

	const workflowChunkSize = 400
	var executions []*ExecutionIndex
	for start := 0; start < len(uniqueWorkflows); start += workflowChunkSize {
		end := min(start+workflowChunkSize, len(uniqueWorkflows))
		workflowChunk := uniqueWorkflows[start:end]
		workflowMarks := strings.TrimSuffix(strings.Repeat("?,", len(workflowChunk)), ",")
		statusMarks := strings.TrimSuffix(strings.Repeat("?,", len(statuses)), ",")
		args := make([]any, 0, len(workflowChunk)+len(statuses)+2)
		for _, workflowID := range workflowChunk {
			args = append(args, workflowID)
		}
		for _, status := range statuses {
			args = append(args, status)
		}
		where := "workflow_id IN (" + workflowMarks + ") AND status IN (" + statusMarks + ")"
		if projectID != nil {
			where += " AND " + executionProjectPredicate
			args = append(args, *projectID, *projectID)
		}

		query := fmt.Sprintf(
			"SELECT %s FROM (SELECT %s, ROW_NUMBER() OVER (PARTITION BY workflow_id ORDER BY started_at DESC, id DESC) AS keep_rank FROM executions WHERE %s) AS ranked WHERE keep_rank <= ? ORDER BY workflow_id, started_at DESC, id DESC",
			executionSelectColumns,
			executionSelectColumns,
			where,
		)
		args = append(args, limit)
		rows, err := r.db.QueryxContext(ctx, r.db.Rebind(query), args...)
		if err != nil {
			return nil, fmt.Errorf("list latest terminal executions per workflow: %w", err)
		}
		var batch []*ExecutionIndex
		if err := sqlx.StructScan(rows, &batch); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan latest terminal executions per workflow: %w", err)
		}
		if err := rows.Close(); err != nil {
			return nil, fmt.Errorf("close latest terminal executions rows: %w", err)
		}
		executions = append(executions, batch...)
	}
	return executions, nil
}

// ============================================================================
// Settings Operations
// ============================================================================

func (r *repository) GetSetting(ctx context.Context, key string) (string, error) {
	query := r.db.Rebind(`SELECT value FROM settings WHERE key = ?`)
	var value string
	if err := r.db.GetContext(ctx, &value, query, key); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("failed to get setting: %w", err)
	}
	return value, nil
}

func (r *repository) SetSetting(ctx context.Context, key, value string) error {
	// Use UPSERT pattern
	query := r.db.Rebind(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value
	`)
	_, err := r.db.ExecContext(ctx, query, key, value)
	if err != nil {
		return fmt.Errorf("failed to set setting: %w", err)
	}
	return nil
}

func (r *repository) DeleteSetting(ctx context.Context, key string) error {
	query := r.db.Rebind(`DELETE FROM settings WHERE key = ?`)
	_, err := r.db.ExecContext(ctx, query, key)
	if err != nil {
		return fmt.Errorf("failed to delete setting: %w", err)
	}
	return nil
}

// ============================================================================
// Asset Operations
// ============================================================================

func (r *repository) CreateAsset(ctx context.Context, asset *AssetIndex) error {
	if asset.ID == uuid.Nil {
		asset.ID = uuid.New()
	}

	query := `INSERT INTO project_assets (id, project_id, file_path, file_name, file_size, mime_type)
	          VALUES (:id, :project_id, :file_path, :file_name, :file_size, :mime_type)`
	_, err := r.db.NamedExecContext(ctx, query, asset)
	if err != nil {
		r.log.WithError(err).Error("Failed to create asset")
		return fmt.Errorf("failed to create asset: %w", err)
	}
	return nil
}

func (r *repository) GetAsset(ctx context.Context, projectID uuid.UUID, filePath string) (*AssetIndex, error) {
	query := r.db.Rebind(fmt.Sprintf("SELECT %s FROM project_assets WHERE project_id = ? AND file_path = ?", assetSelectColumns))
	var asset AssetIndex
	if err := r.db.GetContext(ctx, &asset, query, projectID, filePath); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get asset: %w", err)
	}
	return &asset, nil
}

func (r *repository) GetAssetByID(ctx context.Context, id uuid.UUID) (*AssetIndex, error) {
	query := r.db.Rebind(fmt.Sprintf("SELECT %s FROM project_assets WHERE id = ?", assetSelectColumns))
	var asset AssetIndex
	if err := r.db.GetContext(ctx, &asset, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get asset by ID: %w", err)
	}
	return &asset, nil
}

func (r *repository) UpdateAsset(ctx context.Context, asset *AssetIndex) error {
	query := `UPDATE project_assets SET file_path = :file_path, file_name = :file_name,
	          file_size = :file_size, mime_type = :mime_type WHERE id = :id`
	_, err := r.db.NamedExecContext(ctx, query, asset)
	if err != nil {
		return fmt.Errorf("failed to update asset: %w", err)
	}
	return nil
}

func (r *repository) DeleteAsset(ctx context.Context, id uuid.UUID) error {
	query := r.db.Rebind(`DELETE FROM project_assets WHERE id = ?`)
	_, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete asset: %w", err)
	}
	return nil
}

func (r *repository) DeleteAssetByPath(ctx context.Context, projectID uuid.UUID, filePath string) error {
	query := r.db.Rebind(`DELETE FROM project_assets WHERE project_id = ? AND file_path = ?`)
	_, err := r.db.ExecContext(ctx, query, projectID, filePath)
	if err != nil {
		return fmt.Errorf("failed to delete asset by path: %w", err)
	}
	return nil
}

func (r *repository) DeleteAssetsByProject(ctx context.Context, projectID uuid.UUID) error {
	query := r.db.Rebind(`DELETE FROM project_assets WHERE project_id = ?`)
	_, err := r.db.ExecContext(ctx, query, projectID)
	if err != nil {
		return fmt.Errorf("failed to delete assets by project: %w", err)
	}
	return nil
}

func (r *repository) ListAssetsByProject(ctx context.Context, projectID uuid.UUID, limit, offset int) ([]*AssetIndex, error) {
	base := fmt.Sprintf("SELECT %s FROM project_assets WHERE project_id = ? ORDER BY file_path ASC", assetSelectColumns)
	queryWithPaging, pagingArgs := appendLimitOffset(base, limit, offset)
	args := append([]any{projectID}, pagingArgs...)
	query := r.db.Rebind(queryWithPaging)
	var assets []*AssetIndex
	if err := r.db.SelectContext(ctx, &assets, query, args...); err != nil {
		return nil, fmt.Errorf("failed to list assets by project: %w", err)
	}
	return assets, nil
}

// UpdateExportSettings cannot reset a terminal outcome or overwrite library fields.
