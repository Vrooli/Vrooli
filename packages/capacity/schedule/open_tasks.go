package schedule

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

// OpenTask is the part of a scheduler job the installer can display safely.
type OpenTask struct {
	ID, Owner string
	Running   bool
	NotBefore time.Time
}

// OpenTasks reports running jobs and those that may start through until.
// Inspect the schema and the rows in one read-only snapshot. NewStore would
// create a missing queue or add columns before the operator confirms.
func OpenTasks(ctx context.Context, cfg Config, until time.Time) ([]OpenTask, error) {
	path, err := ResolveConfiguredPath(cfg)
	if err != nil {
		return nil, err
	}
	return sqliteutil.Inspect(ctx, path, func(tx *sql.Tx) ([]OpenTask, error) { return openTasks(ctx, tx, until) })
}

func openTasks(ctx context.Context, tx *sql.Tx, until time.Time) ([]OpenTask, error) {
	version, err := schemaVersion(ctx, tx)
	if err != nil {
		return nil, err
	}
	if version != SchemaVersion {
		return nil, unsupportedVersion(version)
	}
	if _, err := checkSchema(ctx, tx); err != nil {
		return nil, err
	}
	// Unknown states and malformed timestamps must not look like a quiet
	// queue. Read every nonterminal job, without fetching command payloads.
	rows, err := tx.QueryContext(ctx, `SELECT job_id, owner, state, not_before_at FROM schedule_jobs
		WHERE state NOT IN (?, ?, ?) ORDER BY state = ? DESC, job_id`,
		StateCompleted, StateFailed, StateCanceled, StateRunning)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []OpenTask
	for rows.Next() {
		var task OpenTask
		var state State
		var notBefore string
		if err := rows.Scan(&task.ID, &task.Owner, &state, &notBefore); err != nil {
			return nil, err
		}
		switch {
		case state == StateRunning:
			task.Running = true
		case state.Waiting():
			if task.NotBefore, err = parseTime(notBefore); err != nil {
				return nil, err
			}
			if task.NotBefore.After(until) {
				continue
			}
		default:
			return nil, fmt.Errorf("job %s has unknown scheduler state %q", task.ID, state)
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}
