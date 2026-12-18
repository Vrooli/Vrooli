package planning

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

type PrepWithdrawal struct {
	PrepSlot
	ObjectID   string `json:"objectId"`
	Revision   string `json:"revision"`
	Sequence   int64  `json:"sequence"`
	Generation int64  `json:"-"`
}

// PrepObjectID preserves IDs issued before the first withdrawal. A new
// object takes over the slot after each withdrawal.
func PrepObjectID(workspaceID string, slot PrepSlot, generation int64) string {
	var key []byte
	if generation == 0 {
		key, _ = json.Marshal([3]string{workspaceID, slot.Date, slot.SlotName})
	} else {
		key, _ = json.Marshal([4]any{workspaceID, slot.Date, slot.SlotName, generation})
	}
	return fmt.Sprintf("prep-%x", sha256.Sum256(key))
}

// PrepObservationRevision orders observations by workspace, plan, then
// kitchen revision within the 53 bits available to JSON consumers.
func PrepObservationRevision(workspace, plan, kitchen int64) (string, int64) {
	const workspaceLimit, planLimit, kitchenLimit = 1 << 9, 1 << 22, 1 << 22
	if workspace < 1 || workspace > workspaceLimit || plan < 1 || plan >= planLimit ||
		kitchen < 0 || kitchen >= kitchenLimit {
		return "", 0
	}
	return fmt.Sprintf("workspace-%d.plan-%d.profile-%d", workspace, plan, kitchen),
		((workspace-1)*planLimit+plan)*kitchenLimit + kitchen
}

func readPrepWithdrawals(ctx context.Context, tx *sql.Tx, workspaceID, from, to string) ([]PrepWithdrawal, error) {
	rows, err := tx.QueryContext(ctx, `SELECT date,slot_name,generation,workspace_revision,plan_revision
		FROM plan_prep_withdrawals WHERE workspace_id=? AND date BETWEEN ? AND ?
		ORDER BY date,slot_name,generation`, workspaceID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []PrepWithdrawal
	for rows.Next() {
		var value PrepWithdrawal
		var workspaceRevision, planRevision int64
		if err := rows.Scan(&value.Date, &value.SlotName, &value.Generation, &workspaceRevision, &planRevision); err != nil {
			return nil, err
		}
		value.Revision, value.Sequence = PrepObservationRevision(workspaceRevision, planRevision, 0)
		value.ObjectID = PrepObjectID(workspaceID, value.PrepSlot, value.Generation)
		result = append(result, value)
	}
	return result, rows.Err()
}

func writePrepWithdrawals(ctx context.Context, tx *sql.Tx, workspaceID string, planRevision int64, before Draft, change planChange) error {
	if len(change.changed) == 0 || len(before.Occurrences) == 0 {
		return nil
	}
	previous := indexPlanSlots(before).meals
	recipes := recipe.NewSQLiteRepository(tx, nil)
	var workspaceRevision int64
	for _, key := range change.changed {
		original, replacement := previous[key], change.after[key]
		if !freshPrepSource(original) ||
			freshPrepSource(replacement) && original.RecipeVersion() == replacement.RecipeVersion() {
			continue
		}
		available, timed, err := sourcePrepTiming(ctx, recipes, workspaceID, original)
		if err != nil {
			return err
		}
		if !available || !timed {
			continue
		}
		if freshPrepSource(replacement) {
			available, timed, err := sourcePrepTiming(ctx, recipes, workspaceID, replacement)
			if err != nil {
				return err
			}
			if !available || timed {
				continue
			}
		}
		if workspaceRevision == 0 {
			owner, err := workspace.NewSQLiteRepository(tx, nil).Get(ctx, workspaceID, workspace.LocalOwnerSubject)
			if err != nil {
				return err
			}
			workspaceRevision = owner.Revision
			if _, sequence := PrepObservationRevision(workspaceRevision, planRevision, 0); sequence == 0 {
				return nil
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO plan_prep_withdrawals(workspace_id,date,slot_name,generation,workspace_revision,plan_revision)
			SELECT ?,?,?,COALESCE(MAX(generation)+1,0),?,? FROM plan_prep_withdrawals
			WHERE workspace_id=? AND date=? AND slot_name=?`, workspaceID, key.Date, key.Slot, workspaceRevision, planRevision, workspaceID, key.Date, key.Slot); err != nil {
			return err
		}
	}
	return nil
}

func freshPrepSource(meal Occurrence) bool {
	return meal.RecipeID != "" && meal.RecipeRevision > 0 && meal.LeftoverSource() == (MealSlotKey{})
}

// Use the pinned recipe's own timing evidence. A method that is currently
// incompatible with the kitchen can become available without a plan edit.
func sourcePrepTiming(ctx context.Context, recipes recipe.Repository, workspaceID string, meal Occurrence) (available, timed bool, err error) {
	item, err := recipes.GetRevision(ctx, meal.RecipeID, workspaceID, meal.RecipeRevision)
	var missing recipe.ErrNotFound
	if errors.As(err, &missing) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if _, err := positivePortions(item.CanonicalYield); err != nil {
		return true, false, nil
	}
	for _, method := range item.Methods {
		active := methodActiveMinutes(method)
		if active > 0 || active == 0 && method.PreparationMode != "ready_to_eat" {
			return true, true, nil
		}
	}
	return true, false, nil
}
