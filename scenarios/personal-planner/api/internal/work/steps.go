package work

import (
	"context"
	"database/sql"

	"github.com/vrooli/api-core/database"
)

func listSteps(ctx context.Context, db database.SQLExecutor, workID string) ([]Step, error) {
	rows, err := db.QueryContext(ctx, `SELECT id,title,done FROM work_item_steps WHERE work_item_id=? ORDER BY position`, workID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	steps := []Step{}
	for rows.Next() {
		var step Step
		if err := rows.Scan(&step.ID, &step.Title, &step.Done); err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return steps, rows.Err()
}

func (s *Store) Steps(ctx context.Context, workID string) ([]Step, error) {
	if _, err := s.Get(ctx, workID); err != nil {
		return nil, err
	}
	return listSteps(ctx, s.db, workID)
}

// ReplaceSteps stores the full ordered checklist. Steps keep their ids when
// the caller sends them back; new steps get one.
func (s *Store) ReplaceSteps(ctx context.Context, workID string, expected int64, steps []Step) (WorkItem, []Step, error) {
	if expected < 1 {
		return WorkItem{}, nil, ErrInvalidWorkItem{"expected_revision", "required"}
	}
	steps, err := normalizeSteps(steps)
	if err != nil {
		return WorkItem{}, nil, err
	}
	var item WorkItem
	var out []Step
	err = s.write(ctx, func(tx *sql.Tx) error {
		if _, err := commandTarget(ctx, tx, workID, expected); err != nil {
			return err
		}
		current, err := listSteps(ctx, tx, workID)
		if err != nil {
			return err
		}
		owned := make(map[string]bool, len(current))
		for _, step := range current {
			owned[step.ID] = true
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM work_item_steps WHERE work_item_id=?`, workID); err != nil {
			return err
		}
		for position, step := range steps {
			if step.ID == "" || !owned[step.ID] {
				step.ID = s.newID()
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_steps(id,work_item_id,position,title,done) VALUES(?,?,?,?,?)`,
				step.ID, workID, position, step.Title, step.Done); err != nil {
				return err
			}
		}
		if err := s.touch(ctx, tx, workID); err != nil {
			return err
		}
		if item, err = loadItem(ctx, tx, workID); err != nil {
			return err
		}
		out, err = listSteps(ctx, tx, workID)
		return err
	})
	return item, out, err
}

// SetStepDone checks or unchecks one step. It is a toggle on a single row, so
// it needs no revision: concurrent toggles of different steps both apply.
func (s *Store) SetStepDone(ctx context.Context, workID, stepID string, done bool) (WorkItem, []Step, error) {
	var item WorkItem
	var out []Step
	err := s.write(ctx, func(tx *sql.Tx) error {
		if _, err := commandTarget(ctx, tx, workID, 0); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE work_item_steps SET done=? WHERE id=? AND work_item_id=?`, done, stepID, workID)
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil {
			return err
		} else if changed != 1 {
			return ErrInvalidWorkItem{"step_id", "this step is no longer on the task"}
		}
		if err := s.touch(ctx, tx, workID); err != nil {
			return err
		}
		if item, err = loadItem(ctx, tx, workID); err != nil {
			return err
		}
		out, err = listSteps(ctx, tx, workID)
		return err
	})
	return item, out, err
}
