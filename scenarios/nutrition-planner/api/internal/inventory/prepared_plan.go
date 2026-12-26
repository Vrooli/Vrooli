package inventory

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
)

const plannedPortionPrefix = "plan-portion:"

type plannedPortion struct {
	Meal       planning.MealSlotKey
	OriginalID string
	Undo       bool
}

func parsePlannedPortion(id string) (plannedPortion, bool) {
	parts := strings.Split(id, ":")
	if len(parts) != 5 || parts[0] != strings.TrimSuffix(plannedPortionPrefix, ":") ||
		(parts[3] != "serve" && parts[3] != "undo") {
		return plannedPortion{}, false
	}
	if _, err := time.Parse(time.DateOnly, parts[1]); err != nil {
		return plannedPortion{}, false
	}
	slot, err := url.PathUnescape(parts[2])
	if err != nil || slot == "" {
		return plannedPortion{}, false
	}
	cycle, err := strconv.ParseUint(parts[4], 10, 64)
	if err != nil || strconv.FormatUint(cycle, 10) != parts[4] {
		return plannedPortion{}, false
	}
	original := slices.Clone(parts)
	original[3] = "serve"
	return plannedPortion{Meal: planning.MealSlotKey{Date: parts[1], Slot: slot}, OriginalID: strings.Join(original, ":"), Undo: parts[3] == "undo"}, true
}

func plannedBatchSource(id string) (planning.MealSlotKey, bool) {
	value, ok := strings.CutPrefix(id, "cook-session:planned.")
	if !ok {
		return planning.MealSlotKey{}, false
	}
	parts := strings.SplitN(value, ".", 3)
	if len(parts) != 3 || parts[2] == "" {
		return planning.MealSlotKey{}, false
	}
	if _, err := time.Parse(time.DateOnly, parts[0]); err != nil {
		return planning.MealSlotKey{}, false
	}
	slot, err := hex.DecodeString(parts[1])
	if err != nil || len(slot) == 0 {
		return planning.MealSlotKey{}, false
	}
	return planning.MealSlotKey{Date: parts[0], Slot: string(slot)}, true
}

type CookingSource struct {
	Meal   planning.MealSlotKey
	Recipe planning.RecipeVersion
}

// ConfirmedCookingSources identifies finished cooking by its original
// preparation receipt, independently of subsequent yield and serving events.
// A batch identity on its own is insufficient for older or imported records.
func (r *sqliteRepository) ConfirmedCookingSources(ctx context.Context, workspaceID string) (map[CookingSource]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT b.batch_id,b.recipe_id,b.recipe_revision,p.initial_yield
		FROM inventory_batches b JOIN inventory_batch_preparations p
		ON p.workspace_id=b.workspace_id AND p.batch_id=b.batch_id
		WHERE b.workspace_id=? AND b.recipe_id<>'' AND b.recipe_revision>0`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources := make(map[CookingSource]bool)
	for rows.Next() {
		var batchID, initialYield string
		var recipe planning.RecipeVersion
		if err := rows.Scan(&batchID, &recipe.ID, &recipe.Revision, &initialYield); err != nil {
			return nil, err
		}
		source, linked := plannedBatchSource(batchID)
		yield, err := decimalx.Parse(initialYield)
		if !linked || err != nil || !isPositive(yield) {
			continue
		}
		sources[CookingSource{Meal: source, Recipe: recipe}] = true
	}
	return sources, rows.Err()
}

// PreparedPlanningInputs translates durable batch/session identities and
// ledger records into the planner's engine-independent reservations.
func PreparedPlanningInputs(batches []Batch, events []Event) ([]planning.PreparedBatch, []planning.PreparedPortionEvent) {
	measured := make([]planning.PreparedBatch, 0, len(batches))
	for _, batch := range batches {
		if source, ok := plannedBatchSource(batch.ID); ok {
			measured = append(measured, planning.PreparedBatch{ID: batch.ID, Source: source,
				Recipe: planning.RecipeVersion{ID: batch.RecipeID, Revision: batch.RecipeRevision}, Unit: batch.Unit,
				Yield: batch.Yield, Available: batch.Available})
		}
	}
	var portions []planning.PreparedPortionEvent
	for _, event := range events {
		if (event.Kind == PreparedEaten || event.Kind == PreparedUndo) && event.Intake != nil {
			portions = append(portions, planning.PreparedPortionEvent{ID: event.ID, BatchID: event.BatchID,
				Meal:   planning.MealSlotKey{Date: event.Intake.Date, Slot: event.Intake.SlotName},
				Amount: event.Amount, Reverses: event.Intake.CorrectionOf})
			continue
		}
		if event.Kind != BatchPortion && event.Kind != PortionUndo {
			continue
		}
		ref, ok := parsePlannedPortion(event.ID)
		if !ok || ref.Undo != (event.Kind == PortionUndo) {
			continue
		}
		portion := planning.PreparedPortionEvent{ID: event.ID, BatchID: event.BatchID, Meal: ref.Meal, Amount: event.Amount}
		if ref.Undo {
			portion.Reverses = ref.OriginalID
		}
		portions = append(portions, portion)
	}
	return measured, portions
}

func (r *sqliteRepository) checkPlannedPortion(ctx context.Context, workspaceID, eventID, batchID string, amount decimalx.Decimal, unit string, undo bool) error {
	if !strings.HasPrefix(eventID, plannedPortionPrefix) {
		return nil
	}
	ref, ok := parsePlannedPortion(eventID)
	if !ok || ref.Undo != undo {
		return errors.New("invalid planned portion identity")
	}
	if undo {
		original, err := r.findEvent(ctx, workspaceID, ref.OriginalID)
		if err != nil || original.Kind != BatchPortion || original.BatchID != batchID || original.Unit != unit || original.Amount.String() != amount.String() {
			return errors.New("undo must match the original planned portion receipt")
		}
		return nil
	}
	tx, ok := r.db.(*sql.Tx)
	if !ok {
		return errors.New("planned serving requires a stock transaction")
	}
	_, raw, err := planning.ReadPlanTx(ctx, tx, workspaceID)
	if err != nil {
		return err
	}
	if raw == "" {
		return errors.New("the saved plan no longer contains this prepared meal")
	}
	var draft planning.Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return err
	}
	batches, err := r.ListBatches(ctx, workspaceID)
	if err != nil {
		return err
	}
	events, err := r.listEvents(ctx, workspaceID)
	if err != nil {
		return err
	}
	measured, portions := PreparedPlanningInputs(batches, events)
	for _, group := range planning.ProjectPreparedCoverage(draft.Occurrences, measured, portions) {
		if !slices.Contains(group.BatchIDs, batchID) {
			continue
		}
		for _, reservation := range group.Reservations {
			if reservation.Meal != ref.Meal {
				continue
			}
			room, err := decimalx.Compare(reservation.Reserved, amount)
			if err != nil || room < 0 || reservation.Shortfall.IsUnknown() || !reservation.Shortfall.IsZero() {
				return errors.New("this planned portion lacks measured coverage; review the batch shortfall in Week")
			}
			return nil
		}
	}
	return errors.New("the selected batch no longer covers this planned meal")
}
