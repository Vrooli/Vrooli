package portability

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/cooking"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/supplement"
)

func TestReadWorkspaceHistoryCapturesRelatedDomainEvidenceTogether(t *testing.T) {
	ctx := context.Background()
	db := restoreDB(t)
	if _, err := db.Exec(cooking.Schema()); err != nil {
		t.Fatal(err)
	}
	clock := schedule.System()
	shoppingRepo := shopping.NewSQLiteRepository(db, clock)
	if err := shoppingRepo.AddManualItem(ctx, "w1", shopping.ManualItem{Key: "manual:rice", Label: "Rice", Amount: "2", Unit: "bags", Aisle: "pantry"}); err != nil {
		t.Fatal(err)
	}
	stock := inventory.NewSQLiteRepository(db)
	if err := stock.Append(ctx, "w1", inventory.Event{ID: "rice-buy", LotID: "rice-buy", Kind: inventory.Purchase, ItemID: "rice", Amount: decimalx.KnownInt(1000), Unit: "g", CreatedAt: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	food, err := catalog.NewSQLiteRepository(db, clock).Create(ctx, catalog.Revision{WorkspaceID: "w1", ConceptID: "vitamin-c", Name: "Vitamin C",
		ProductName: "Vitamin C 500 mg", ServingQuantity: decimalx.KnownInt(1), ServingUnit: "capsule"})
	if err != nil {
		t.Fatal(err)
	}
	productPin := "catalog:" + food.ID + ":" + decimalx.KnownInt(food.Revision).String()
	day := "2026-11-30"
	scheduleRepo := supplement.NewSQLiteRepository(db, clock)
	plan, err := scheduleRepo.Create(ctx, supplement.Schedule{ID: "daily-vitamin", WorkspaceID: "w1", ProductRevisionID: productPin, Dose: decimalx.KnownInt(1), DoseUnit: "capsule",
		Weekdays: []int{1}, LocalTimes: []string{"08:00"}, StartDate: "2026-01-01", Confirmed: true})
	if err != nil {
		t.Fatal(err)
	}
	intake, err := supplement.RecordIntake(ctx, db, clock, supplement.Intake{ID: "vitamin-intake", WorkspaceID: "w1", Date: day,
		ProductRevisionID: productPin, Quantity: decimalx.KnownInt(1), Unit: "capsule", ScheduleID: plan.ID, ScheduleRevision: plan.Revision, ScheduledLocalTime: "08:00"})
	if err != nil {
		t.Fatal(err)
	}
	before := clock.Now().UTC()
	history, err := ReadWorkspaceHistory(ctx, db, clock, "w1")
	if err != nil {
		t.Fatal(err)
	}
	if history.Stock == nil || len(history.Stock.Events) != 1 || history.Stock.Events[0].ID != "rice-buy" || history.Cooking == nil || len(history.Cooking.Sessions) != 0 {
		t.Fatalf("stock/cooking history=%+v/%+v", history.Stock, history.Cooking)
	}
	if len(history.Shopping.ManualItems) != 1 || history.Shopping.ManualItems[0].Key != "manual:rice" || len(history.CatalogRevisions) != 1 || history.CatalogRevisions[0].ID != food.ID {
		t.Fatalf("shopping/catalog history=%+v/%+v", history.Shopping, history.CatalogRevisions)
	}
	if len(history.SupplementSchedules) != 1 || history.SupplementSchedules[0].ID != plan.ID || len(history.SupplementIntakes) != 1 || history.SupplementIntakes[0].ID != intake.ID {
		t.Fatalf("supplement history=%+v/%+v", history.SupplementSchedules, history.SupplementIntakes)
	}
	if history.Cooking.CapturedAt.Before(before) || history.Cooking.CapturedAt.After(clock.Now().UTC()) {
		t.Fatalf("cooking capture timestamp was not taken from the injected clock: %s", history.Cooking.CapturedAt)
	}
}

func TestWorkspaceHistoryOmissionsReflectAbsentSnapshots(t *testing.T) {
	full := workspaceHistoryOmissions(&StockSnapshot{}, &CookingSnapshot{})
	want := []string{"prices", "routines", "feedback", "capture_sources", "artwork", "jobs", "provider_credentials", "authentication", "entitlements"}
	if !reflect.DeepEqual(full, want) {
		t.Fatalf("complete history omissions=%v, want %v", full, want)
	}
	legacy := workspaceHistoryOmissions(nil, nil)
	if !reflect.DeepEqual(legacy, append(want, "inventory", cookingOmission)) {
		t.Fatalf("legacy history omissions=%v", legacy)
	}
}
