package work

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"personal-planner/internal/workdeps"
)

type DependencyCommands struct{ db database.SQLTxExecutor }

func NewDependencyCommands(db database.SQLTxExecutor) DependencyCommands {
	return DependencyCommands{db: db}
}

func (s DependencyCommands) Readiness(ctx context.Context, ids []string) (map[string]workdeps.Readiness, error) {
	if s.db == nil {
		return nil, nil
	}
	return workdeps.ReadReadiness(ctx, s.db, ids)
}

func (s DependencyCommands) Get(ctx context.Context, id string) (workdeps.Set, error) {
	if strings.TrimSpace(id) == "" {
		return workdeps.Set{}, ErrInvalidWorkItem{"work_item_id", "required"}
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return workdeps.Set{}, err
	}
	defer tx.Rollback()
	if _, err := lookupWorkStatus(ctx, tx, id); err != nil {
		return workdeps.Set{}, err
	}
	set, err := readDependencySet(ctx, tx, id)
	if err != nil {
		return workdeps.Set{}, err
	}
	return set, tx.Commit()
}

func (s DependencyCommands) Set(ctx context.Context, in workdeps.Edit) (workdeps.Set, error) {
	in.WorkItemID = strings.TrimSpace(in.WorkItemID)
	in.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
	if in.WorkItemID == "" || in.IdempotencyKey == "" || in.ExpectedRevision < 1 {
		return workdeps.Set{}, ErrInvalidWorkItem{"prerequisites", "work item, expected revision, and idempotency key are required"}
	}
	edges, err := workdeps.ValidateEdges(in.WorkItemID, in.Edges)
	if err != nil {
		return workdeps.Set{}, err
	}
	in.Edges = edges
	payload, err := json.Marshal(in)
	if err != nil {
		return workdeps.Set{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return workdeps.Set{}, err
	}
	defer tx.Rollback()

	// Acquire the writer before checking reachable nodes, so simultaneous
	// inverse edits cannot both validate against the same old graph.
	if _, err := tx.ExecContext(ctx, `UPDATE work_dependency_sets SET revision=revision WHERE 0`); err != nil {
		return workdeps.Set{}, err
	}
	var stored, saved string
	err = tx.QueryRowContext(ctx, `SELECT request_json,response_json FROM work_dependency_commands WHERE work_item_id=? AND idempotency_key=?`,
		in.WorkItemID, in.IdempotencyKey).Scan(&stored, &saved)
	if err == nil {
		if stored != string(payload) {
			return workdeps.Set{}, workdeps.ErrGraphCommandConflict{}
		}
		var receipt workdeps.Set
		err := json.Unmarshal([]byte(saved), &receipt)
		return receipt, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return workdeps.Set{}, err
	}
	status, err := lookupWorkStatus(ctx, tx, in.WorkItemID)
	if err != nil {
		return workdeps.Set{}, err
	}
	if status == "archived" || status == "cancelled" || status == "complete" {
		return workdeps.Set{}, ErrInvalidWorkItem{"work_item_id", "prerequisites can only be changed for open work"}
	}
	revision, err := dependencyRevision(ctx, tx, in.WorkItemID)
	if err != nil {
		return workdeps.Set{}, err
	}
	if revision != in.ExpectedRevision {
		return workdeps.Set{}, workdeps.ErrGraphRevision{}
	}
	for _, edge := range edges {
		if edge.PredecessorID == "" {
			continue
		}
		status, err := lookupWorkStatus(ctx, tx, edge.PredecessorID)
		if errors.Is(err, ErrWorkItemNotFound{edge.PredecessorID}) || status == "archived" || status == "cancelled" {
			return workdeps.Set{}, workdeps.ErrInvalidGraph{Reason: "the prerequisite is not available in this workspace"}
		}
		if err != nil {
			return workdeps.Set{}, err
		}
		var cycle bool
		err = tx.QueryRowContext(ctx, `WITH RECURSIVE predecessors(id) AS (
			SELECT ? UNION SELECT d.predecessor_id FROM work_dependencies d JOIN predecessors p ON p.id=d.work_item_id WHERE d.predecessor_id<>''
		) SELECT EXISTS(SELECT 1 FROM predecessors WHERE id=?)`, edge.PredecessorID, in.WorkItemID).Scan(&cycle)
		if err != nil {
			return workdeps.Set{}, err
		}
		if cycle {
			return workdeps.Set{}, workdeps.ErrInvalidGraph{Reason: "these prerequisites would create a dependency cycle"}
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO work_dependency_sets(work_item_id,revision) VALUES(?,?)
		ON CONFLICT(work_item_id) DO UPDATE SET revision=excluded.revision`, in.WorkItemID, revision+1); err != nil {
		return workdeps.Set{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM work_dependencies WHERE work_item_id=?`, in.WorkItemID); err != nil {
		return workdeps.Set{}, err
	}
	for i, edge := range edges {
		if _, err := tx.ExecContext(ctx, `INSERT INTO work_dependencies(work_item_id,position,predecessor_id,wait_label,release_earliest,release_latest,lag_minutes)
			VALUES(?,?,?,?,?,?,?)`, in.WorkItemID, i, edge.PredecessorID, edge.WaitLabel, edge.Earliest, edge.Latest, edge.LagMinutes); err != nil {
			return workdeps.Set{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_schedule_state SET revision=revision+1 WHERE id='default'`); err != nil {
		return workdeps.Set{}, err
	}
	set, err := readDependencySet(ctx, tx, in.WorkItemID)
	if err != nil {
		return workdeps.Set{}, err
	}
	response, err := json.Marshal(set)
	if err != nil {
		return workdeps.Set{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO work_dependency_commands(work_item_id,idempotency_key,request_json,response_json) VALUES(?,?,?,?)`,
		in.WorkItemID, in.IdempotencyKey, string(payload), string(response)); err != nil {
		return workdeps.Set{}, err
	}
	return set, tx.Commit()
}

func readDependencySet(ctx context.Context, db database.SQLExecutor, id string) (workdeps.Set, error) {
	revision, err := dependencyRevision(ctx, db, id)
	if err != nil {
		return workdeps.Set{}, err
	}
	deps, err := workdeps.Read(ctx, db, id)
	return workdeps.Set{WorkItemID: id, Revision: revision, Dependencies: deps}, err
}

func dependencyRevision(ctx context.Context, db database.SQLExecutor, id string) (int64, error) {
	var revision int64
	err := db.QueryRowContext(ctx, `SELECT revision FROM work_dependency_sets WHERE work_item_id=?`, id).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 1, nil
	}
	return revision, err
}

func lookupWorkStatus(ctx context.Context, db database.SQLExecutor, id string) (string, error) {
	var status string
	err := db.QueryRowContext(ctx, `SELECT status FROM work_items WHERE id=?`, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrWorkItemNotFound{id}
	}
	return status, err
}

// FilterToday applies prerequisites to the older work-only suggestion
// projection. Authoritative placement stays on the Calendar command.
func (s DependencyCommands) FilterToday(ctx context.Context, plan TodayPlan, at time.Time) (TodayPlan, error) {
	if s.db == nil {
		return plan, nil
	}
	deps, err := workdeps.ReadAll(ctx, s.db)
	if err != nil {
		return TodayPlan{}, err
	}
	entries := plan.Entries[:0]
	plan.PlannedMinutes = 0
	for _, entry := range plan.Entries {
		after, reason := workdeps.AuthoritativeReadiness(deps[entry.WorkItemID])
		start := time.Date(at.Year(), at.Month(), at.Day(), entry.StartMinutes/60, entry.StartMinutes%60, 0, 0, at.Location())
		if reason != "" || start.Before(after) {
			continue
		}
		entries = append(entries, entry)
		plan.PlannedMinutes += entry.DurationMinutes
	}
	plan.Entries = entries
	plan.BreathingRoom = max(0, plan.AvailableMinutes-plan.PlannedMinutes)
	return plan, nil
}
