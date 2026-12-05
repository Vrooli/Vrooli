package planning

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/cooking"
	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/feedback"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
)

// These repositories reuse their established readers while sharing the
// guarded plan transaction. None may start a nested transaction or write.
type swapReadDB struct{ readOnlyGuardExecutor }

func (swapReadDB) BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error) {
	return nil, errors.New("swap evidence must use the current transaction")
}

func (h *connectHandler) swapReader(db database.SQLExecutor) *connectHandler {
	reader := *h
	reader.planFacts = db
	clock := schedule.System()
	ro := swapReadDB{readOnlyGuardExecutor{db}}
	reader.recipes = recipe.NewService(recipe.NewSQLiteRepository(ro, clock))
	if h.profiles != nil {
		reader.profiles = profile.NewService(profile.NewSQLiteRepository(ro, clock))
	}
	if h.coverage != nil {
		reader.coverage = nutrition.NewSQLiteCoverageService(ro, clock, reader.recipes)
		if !h.coverage.PreparedIntakes.Available() {
			reader.coverage.PreparedIntakes = inventory.PreparedIntakes{}
		}
	}
	if h.feedback != nil {
		reader.feedback = feedback.NewSQLiteRepository(ro, clock)
	}
	if h.shopping != nil {
		reader.shopping = shopping.NewSQLiteRepository(ro, clock)
	}
	if h.shoppingEvidence.Inventory != nil {
		reader.shoppingEvidence.Inventory = inventory.NewSQLiteRepository(ro)
	}
	if h.shoppingEvidence.Costs != nil {
		reader.shoppingEvidence.Costs = cost.NewSQLiteRepository(ro)
	}
	return &reader
}

func swapScopeError() error {
	return connect.NewError(connect.CodeAborted, errors.New("the meals or their shopping, cooking, or nutrition inputs changed; review the latest plan"))
}

func (h *connectHandler) swapEvidence(ctx context.Context, db database.SQLExecutor, workspace string, scope []internal.MealSlotKey, before, after internal.Draft) (string, error) {
	active := h.swapReader(db)
	ordered := slices.Clone(scope)
	slices.SortFunc(ordered, func(a, b internal.MealSlotKey) int {
		if a.Date != b.Date {
			return strings.Compare(a.Date, b.Date)
		}
		return strings.Compare(a.Slot, b.Slot)
	})
	wanted := make(map[internal.MealSlotKey]bool, len(ordered))
	changed := make(map[internal.MealSlotKey]bool, len(ordered))
	previous, proposed := make(map[internal.MealSlotKey]internal.Occurrence), make(map[internal.MealSlotKey]internal.Occurrence)
	for _, item := range before.Occurrences {
		previous[item.Key()] = item
	}
	for _, item := range internal.MergeOccurrences(before, after) {
		proposed[item.Key()] = item
	}
	var prefixes []string
	for _, slot := range ordered {
		if _, err := parseLocalDate(slot.Date); err != nil {
			return "", err
		}
		old, hadOccurrence := previous[slot]
		newMeal, hasOccurrence := proposed[slot]
		changed[slot] = old != newMeal || !hadOccurrence && !hasOccurrence
		if changed[slot] && slot.Date < h.planningLocalDate() {
			return "", swapScopeError()
		}
		wanted[slot] = true
		prefixes = append(prefixes, "planned."+slot.Date+"."+hex.EncodeToString([]byte(slot.Slot))+".")
	}
	pins := make(map[recipeVersion]bool)
	for _, draft := range []internal.Draft{before, after} {
		for _, item := range draft.Occurrences {
			if wanted[item.Key()] && item.RecipeID != "" {
				pins[recipeVersion{id: item.RecipeID, revision: item.RecipeRevision}] = true
			}
		}
	}
	ids := make(map[string]int64)
	ingredients := make(map[string]bool)
	for pin := range pins {
		current, err := active.recipes.Get(ctx, pin.id, workspace)
		if err != nil {
			return "", err
		}
		ids[pin.id] = current.Revision
		item := current
		if pin.revision != 0 && pin.revision != current.Revision {
			item, err = active.recipes.GetRevision(ctx, pin.id, workspace, pin.revision)
			if err != nil {
				return "", err
			}
		}
		for _, ingredient := range item.Ingredients {
			id := ingredient.ID
			if id == "" {
				id = ingredient.Name
			}
			ingredients[id] = true
		}
	}

	type evidence struct {
		ProfileRevision int64
		RecipeRevisions map[string]int64
		Preferences     map[string]feedback.RecipePreference
		Checks          map[string]bool
		HaveThis        map[string]bool
		Stock           []inventory.Event
		Batches         []inventory.Batch
		Cost            map[string][]cost.Observation
		Sessions        []cooking.Session
		Targets         []nutrition.Target
		Intakes         []nutrition.MealIntake
		PreparedIntakes []inventory.Event `json:"PreparedIntakes,omitempty"`
	}
	snapshot := evidence{
		RecipeRevisions: ids, Preferences: make(map[string]feedback.RecipePreference), Checks: make(map[string]bool),
		HaveThis: make(map[string]bool), Cost: make(map[string][]cost.Observation),
	}
	profile, err := active.activeSwapProfile(ctx, workspace)
	if err != nil {
		return "", err
	}
	snapshot.ProfileRevision = profile.Revision
	preferences, err := active.preferenceState(ctx, workspace)
	if err != nil {
		return "", err
	}
	for id := range ids {
		snapshot.Preferences[id] = preferences.Recipes[id]
	}
	if active.coverage != nil && len(ordered) > 0 {
		logged, err := active.coverage.MealIntakes.List(ctx, workspace, ordered[0].Date, ordered[len(ordered)-1].Date)
		if err != nil {
			return "", err
		}
		for _, meal := range logged {
			occurrence := internal.Occurrence{Date: meal.Date, SlotName: meal.SlotName}
			if changed[occurrence.Key()] {
				return "", swapScopeError()
			}
			if wanted[occurrence.Key()] {
				snapshot.Intakes = append(snapshot.Intakes, meal)
			}
		}
		if active.coverage.PreparedIntakes.Available() {
			prepared, err := active.coverage.PreparedIntakes.List(ctx, workspace, ordered[0].Date, ordered[len(ordered)-1].Date)
			if err != nil {
				return "", err
			}
			for _, event := range inventory.ActivePrepared(prepared) {
				if changed[preparedIntakeSlot(event)] {
					return "", swapScopeError()
				}
			}
			for _, event := range prepared {
				if wanted[preparedIntakeSlot(event)] {
					snapshot.PreparedIntakes = append(snapshot.PreparedIntakes, event)
				}
			}
		}
		snapshot.Targets, err = active.coverage.Targets.List(ctx, workspace)
		if err != nil {
			return "", err
		}
	}
	sessions, err := cooking.ReadSessions(ctx, db, workspace)
	if err != nil {
		return "", err
	}
	for _, session := range sessions {
		for _, prefix := range prefixes {
			if strings.HasPrefix(session.ID, prefix) {
				snapshot.Sessions = append(snapshot.Sessions, session)
				break
			}
		}
	}
	if active.shopping != nil {
		checks, checkErr := active.shopping.Checked(ctx, workspace)
		hold, holdErr := active.shopping.HaveThis(ctx, workspace)
		if err := errors.Join(checkErr, holdErr); err != nil {
			return "", err
		}
		for item := range ingredients {
			key := "ingredient:" + item
			snapshot.Checks[key], snapshot.HaveThis[key] = checks[key], hold[key]
		}
	}
	if active.shoppingEvidence.Inventory != nil {
		stock, err := active.shoppingEvidence.Inventory.List(ctx, workspace)
		if err != nil {
			return "", err
		}
		if batches, ok := active.shoppingEvidence.Inventory.(inventory.BatchRepository); ok {
			items, err := batches.ListBatches(ctx, workspace)
			if err != nil {
				return "", err
			}
			for _, batch := range items {
				if ids[batch.RecipeID] != 0 {
					snapshot.Batches = append(snapshot.Batches, batch)
				}
			}
		}
		batchIDs := make(map[string]bool)
		for _, batch := range snapshot.Batches {
			batchIDs[batch.ID] = true
		}
		for _, event := range stock {
			if ingredients[event.ItemID] || ids[event.RecipeID] != 0 || batchIDs[event.BatchID] {
				snapshot.Stock = append(snapshot.Stock, event)
			}
		}
	}
	if active.shoppingEvidence.Costs != nil {
		for _, id := range slices.Sorted(maps.Keys(ingredients)) {
			observations, err := active.shoppingEvidence.Costs.List(ctx, workspace, id)
			if err != nil {
				return "", err
			}
			snapshot.Cost[id] = observations
		}
	}
	return jsonImpactReference(swapEvidenceImpact, snapshot)
}

func preparedIntakeSlot(event inventory.Event) internal.MealSlotKey {
	return internal.MealSlotKey{Date: event.Intake.Date, Slot: event.Intake.SlotName}
}
