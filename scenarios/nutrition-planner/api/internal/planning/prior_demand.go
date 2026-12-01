package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// ShoppingPlan reads the current plan and the source occurrences before its
// latest demand change from the same database snapshot.
func (r *sqliteRepository) ShoppingPlan(ctx context.Context, id string) (int64, Draft, *Draft, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return 0, Draft{}, nil, err
	}
	defer tx.Rollback()
	current, revision, err := readDraft(ctx, tx, id)
	if err != nil || revision == 0 {
		return revision, current, nil, err
	}
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT prior_occurrences_json FROM plan_prior_demand WHERE workspace_id=? AND current_revision=?`, id, revision).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return revision, current, nil, nil
	}
	if err != nil {
		return 0, Draft{}, nil, err
	}
	var previous Draft
	if err := json.Unmarshal([]byte(raw), &previous.Occurrences); err != nil {
		return 0, Draft{}, nil, err
	}
	return revision, current, &previous, nil
}

func writePriorDemand(ctx context.Context, tx *sql.Tx, id string, revision int64, before, after Draft) error {
	if revision == 0 {
		return nil
	}
	priorDemand, err := planDemandSources(before)
	if err != nil {
		return err
	}
	currentDemand, err := planDemandSources(after)
	if err != nil {
		return err
	}
	if slices.EqualFunc(priorDemand, currentDemand, func(a, b Occurrence) bool {
		return a.Key() == b.Key() && a.RecipeVersion() == b.RecipeVersion() && a.PrepQuantity() == b.PrepQuantity()
	}) {
		_, err := tx.ExecContext(ctx, `UPDATE plan_prior_demand SET current_revision=? WHERE workspace_id=? AND current_revision=?`, revision+1, id, revision)
		return err
	}
	raw, err := json.Marshal(before.Occurrences)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO plan_prior_demand(workspace_id,current_revision,prior_occurrences_json) VALUES(?,?,?)
		ON CONFLICT(workspace_id) DO UPDATE SET current_revision=excluded.current_revision,prior_occurrences_json=excluded.prior_occurrences_json`, id, revision+1, string(raw))
	return err
}

func planDemandSources(draft Draft) ([]Occurrence, error) {
	meals, err := FreshCookingDemand(draft.Occurrences)
	return slices.DeleteFunc(meals, func(meal Occurrence) bool { return meal.RecipeID == "" }), err
}
