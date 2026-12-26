package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"agent-manager/internal/domain"
	"agent-manager/internal/repository"

	"github.com/jmoiron/sqlx"
	"github.com/jmoiron/sqlx/reflectx"
)

// runListWhere renders the shared WHERE clause for List and Count so a
// page and its total always describe the same filtered population. The
// clause may reference the joined tasks table as t.
func runListWhere(filter repository.RunListFilter) (string, []interface{}, error) {
	var conditions []string
	var args []interface{}
	if filter.NonTerminalOnly {
		// Keep this set aligned with RunStatus.IsTerminal: unknown is terminal,
		// while parked and needs_review remain resumable/nonterminal.
		conditions = append(conditions, "runs.status IN (?, ?, ?, ?, ?)")
		args = append(args,
			string(domain.RunStatusPending), string(domain.RunStatusStarting), string(domain.RunStatusRunning),
			string(domain.RunStatusNeedsReview), string(domain.RunStatusParked),
		)
	}

	if len(filter.RunnerPIDs) > 0 {
		placeholders := make([]string, len(filter.RunnerPIDs))
		for i, pid := range filter.RunnerPIDs {
			if pid <= 1 {
				return "", nil, fmt.Errorf("invalid runner PID filter")
			}
			placeholders[i] = "?"
			args = append(args, pid)
		}
		conditions = append(conditions, "runs.runner_pid IN ("+strings.Join(placeholders, ",")+")")
	}

	if filter.TaskID != nil {
		conditions = append(conditions, "runs.task_id = ?")
		args = append(args, *filter.TaskID)
	}
	if filter.AgentProfileID != nil {
		conditions = append(conditions, "runs.agent_profile_id = ?")
		args = append(args, *filter.AgentProfileID)
	}
	if filter.PendingEngineDecision {
		conditions = append(conditions, `runs.status = ? AND runs.engine_goal_lifecycle = runs.lifecycle_version - 1
			AND (SELECT CASE WHEN json_valid(e.data) THEN json_extract(e.data, '$.status') END FROM run_events e
			     WHERE e.run_id = runs.id AND e.event_type = ? ORDER BY e.sequence DESC LIMIT 1) = 'active'`)
		args = append(args, string(domain.RunStatusComplete), string(domain.EventTypeGoalStatusChanged))
	}
	if filter.Status != nil {
		conditions = append(conditions, "runs.status = ?")
		args = append(args, string(*filter.Status))
	}
	if filter.EndedFrom != nil {
		conditions = append(conditions, "runs.ended_at >= ?")
		args = append(args, SQLiteTime(*filter.EndedFrom))
	}
	if filter.EndedTo != nil {
		conditions = append(conditions, "runs.ended_at < ?")
		args = append(args, SQLiteTime(*filter.EndedTo))
	}
	if filter.TagPrefix != "" {
		conditions = append(conditions, "runs.tag LIKE ?")
		args = append(args, filter.TagPrefix+"%")
	}
	if filter.ScopePrefix != "" {
		// Enumerate by the joined task's scope_path rather than an ad-hoc tag
		// LIKE: this is what the promote-quiesce drain uses to find every run
		// targeting a scenario (scope "scenarios/<name>"). The exact-boundary
		// refinement (scenarios/foo vs scenarios/foo-bar) is the caller's job;
		// the SQL is a cheap prefix narrowing on the existing tasks JOIN.
		conditions = append(conditions, "t.scope_path LIKE ?")
		args = append(args, filter.ScopePrefix+"%")
	}
	if filter.InvestigatesRunID != nil {
		conditions = append(conditions, "EXISTS (SELECT 1 FROM json_each(runs.source_run_ids) WHERE json_each.value = ?)")
		args = append(args, (*filter.InvestigatesRunID).String())
	}
	if filter.AppliesInvestigationRunID != nil {
		conditions = append(conditions, "runs.source_investigation_run_id = ?")
		args = append(args, *filter.AppliesInvestigationRunID)
	}
	if filter.ParentRunID != nil {
		conditions = append(conditions, "runs.parent_run_id = ?")
		args = append(args, *filter.ParentRunID)
	}
	if clause := runOriginClause(filter.Origin); clause != "" {
		conditions = append(conditions, clause)
	}
	if filter.TopLevelOnly {
		conditions = append(conditions, "runs.parent_run_id IS NULL")
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + strings.Join(conditions, " AND ")
	}
	return whereClause, args, nil
}

// workflowStepKind identifies a workflow step run by the workload the run carries, not by its label
// (a label is free text an operator can set).
const workflowStepKind = "runs.workload_kind = 'workflow_node'"

// runOriginClause restricts runs to who started them. Operator sessions are the
// imported, attached and interactive modes (the same set the Measures RunScope
// uses); workflow steps are Agent Manager executions labelled as such.
func runOriginClause(origin string) string {
	const mode = "COALESCE(runs.execution_mode, 'codec_pipe')"
	switch origin {
	case "operator_sessions":
		return mode + " IN " + operatorSessionModes
	case "workflows":
		return mode + " NOT IN " + operatorSessionModes + " AND " + workflowStepKind
	case "agent_manager":
		return mode + " NOT IN " + operatorSessionModes + " AND NOT (" + workflowStepKind + ")"
	}
	return ""
}

func runListQuery(filter repository.RunListFilter) (string, []interface{}, error) {
	whereClause, args, err := runListWhere(filter)
	if err != nil {
		return "", nil, err
	}

	// Use pruned column set — omits heavy fields (summary, resolved_config, etc.)
	colList := strings.ReplaceAll(listRunColumns, "\n", "")
	colList = strings.ReplaceAll(colList, "\t", " ")
	// Prefix each column with "runs." for the JOIN
	var prefixed []string
	for _, col := range strings.Split(colList, ",") {
		col = strings.TrimSpace(col)
		if col != "" {
			prefixed = append(prefixed, "runs."+col)
		}
	}

	base := fmt.Sprintf(
		"SELECT %s, SUBSTR(t.description, 1, 120) AS prompt_preview, (SELECT COUNT(*) FROM runs sub WHERE sub.parent_run_id = runs.id) AS sub_agent_count FROM runs LEFT JOIN tasks t ON runs.task_id = t.id%s ORDER BY runs.created_at DESC, runs.id DESC",
		strings.Join(prefixed, ", "),
		whereClause,
	)
	queryWithPaging, pagingArgs := appendLimitOffset(base, filter.Limit, filter.Offset)
	args = append(args, pagingArgs...)
	return queryWithPaging, args, nil
}

func runCountQuery(filter repository.RunListFilter) (string, []interface{}, error) {
	whereClause, args, err := runListWhere(filter)
	if err != nil {
		return "", nil, err
	}
	from := "runs"
	if filter.ScopePrefix != "" {
		from = "runs LEFT JOIN tasks t ON runs.task_id = t.id"
	}
	return "SELECT COUNT(*) FROM " + from + whereClause, args, nil
}

type runListQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readRunListPage(ctx context.Context, queryer runListQueryer, mapper *reflectx.Mapper, query string, args []interface{}) ([]listRunLiteRow, error) {
	cursor, err := queryer.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	if mapper == nil {
		mapper = reflectx.NewMapper("db")
	}
	rows := &sqlx.Rows{Rows: cursor, Mapper: mapper}
	var listed []listRunLiteRow
	for rows.Next() {
		var row listRunLiteRow
		if err := rows.StructScan(&row); err != nil {
			_ = rows.Close()
			return nil, err
		}
		listed = append(listed, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return listed, nil
}

func readRunListTotal(ctx context.Context, queryer runListQueryer, query string, args []interface{}) (int, error) {
	var total int
	if err := queryer.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func (r *runRepository) List(ctx context.Context, filter repository.RunListFilter) ([]*domain.Run, error) {
	query, args, err := runListQuery(filter)
	if err != nil {
		return nil, err
	}

	var rows []listRunLiteRow
	if err := r.db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, wrapDBError("list", "Run", "", err)
	}

	result := make([]*domain.Run, len(rows))
	for i, row := range rows {
		result[i] = row.toDomain()
	}
	return result, nil
}

// ListWithTotal reads the page and filtered population from one SQLite read
// transaction. The first SELECT pins the transaction's database snapshot, so
// a concurrent status transition cannot splice a page from one population
// together with a count from another.
func (r *runRepository) ListWithTotal(ctx context.Context, filter repository.RunListFilter) ([]*domain.Run, int, error) {
	listQuery, listArgs, err := runListQuery(filter)
	if err != nil {
		return nil, 0, err
	}
	countQuery, countArgs, err := runCountQuery(filter)
	if err != nil {
		return nil, 0, err
	}
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, 0, wrapDBError("list_with_total_begin", "Run", "", err)
	}
	defer tx.Rollback()

	listed, err := readRunListPage(ctx, tx, r.db.mapper, listQuery, listArgs)
	if err != nil {
		return nil, 0, wrapDBError("list_with_total_list", "Run", "", err)
	}
	total, err := readRunListTotal(ctx, tx, countQuery, countArgs)
	if err != nil {
		return nil, 0, wrapDBError("list_with_total_count", "Run", "", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, wrapDBError("list_with_total_commit", "Run", "", err)
	}
	result := make([]*domain.Run, len(listed))
	for i, row := range listed {
		result[i] = row.toDomain()
	}
	return result, total, nil
}

// Count returns how many runs match filter, ignoring Limit and Offset. It
// uses the same WHERE clause as List; the tasks join is added only when the
// filter needs it, so status/tag/profile counts stay on the runs indexes.
func (r *runRepository) Count(ctx context.Context, filter repository.RunListFilter) (int, error) {
	query, args, err := runCountQuery(filter)
	if err != nil {
		return 0, err
	}
	var total int
	if err := r.db.GetContext(ctx, &total, query, args...); err != nil {
		return 0, wrapDBError("count", "Run", "", err)
	}
	return total, nil
}
