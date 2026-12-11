package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
)

type previewNoTxExecutor struct{ database.SQLExecutor }

type previewQueryErrorExecutor struct{ database.SQLExecutor }

func (previewQueryErrorExecutor) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("batch list unavailable")
}

func TestPreparationStockUsesCurrentLotEvidence(t *testing.T) {
	first := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	events := []Event{
		{ID: "tofu-first", LotID: "tofu-lot", ItemID: "tofu", Kind: Assertion, Amount: decimalx.Unknown, AmountMode: AmountQualitative, CreatedAt: first},
		{ID: "tofu-recount", LotID: "tofu-lot", ItemID: "tofu", Kind: Assertion, Amount: decimalx.KnownInt(600), Unit: "g", CreatedAt: first.Add(time.Nanosecond)},
		{ID: "tofu-moved", LotID: "tofu-lot", ItemID: "tofu", Kind: Assertion, Amount: decimalx.KnownInt(600), Unit: "g", CreatedAt: first.Add(2 * time.Nanosecond)},
		{ID: "tofu-buy", LotID: "tofu-buy", ItemID: "tofu", Kind: Purchase, Amount: decimalx.KnownInt(1), Unit: "kg", CreatedAt: first},
		{ID: "tofu-undo", LotID: "tofu-buy", ItemID: "tofu", Kind: PurchaseReversal, Amount: decimalx.KnownInt(1), Unit: "kg", CreatedAt: first.Add(time.Second)},
		{ID: "tofu-waste", ItemID: "tofu", Kind: Waste, Amount: decimalx.KnownInt(100), Unit: "g", CreatedAt: first.Add(2 * time.Second)},
	}
	raw := []Event{
		{ItemID: "tofu", Kind: Preparation, Unit: "g", Amount: decimalx.KnownInt(200)},
		{ItemID: "tofu", Kind: Preparation, Unit: "kg", Amount: invDecimal(t, "0.1")},
	}
	changes, _ := projectPreparationStock(raw, events)
	require.Len(t, changes, 1)
	require.Equal(t, "500", changes[0].Before.String())
	require.Equal(t, "300", changes[0].Used.String())
	require.Equal(t, "200", changes[0].After.String())
}

func TestPreparationStockEstimateDoesNotClaimExactAvailability(t *testing.T) {
	events := []Event{
		{ID: "estimated-rice", LotID: "rice-lot", ItemID: "rice", Kind: Assertion, Amount: decimalx.KnownInt(500), AmountMode: AmountEstimated, Unit: "g"},
		{ID: "exact-oil", LotID: "oil-lot", ItemID: "oil", Kind: Assertion, Amount: decimalx.KnownInt(2), AmountMode: AmountExact, Unit: "tbsp"},
	}

	require.Equal(t, "500", ProjectRawStock(events, map[string]bool{"rice": true}, false).Amount("rice", "g").String(),
		"an estimate is still useful for ordinary stock projection")
	require.True(t, ExactRawStock(events, "rice", "g").IsUnknown(),
		"exact availability must not be inferred from an estimated lot")
	require.Equal(t, "2", ExactRawStock(events, "oil", "tbsp").String())
	require.True(t, ExactRawStock(events, "oil", "g").IsUnknown(),
		"an incompatible nonzero unit must not be reported as an exact quantity")
}

func TestPreparationEvidenceLotRules(t *testing.T) {
	tests := []struct {
		name  string
		event Event
		want  stockLot
		ok    bool
	}{
		{name: "assertion falls back to event id", event: Event{ID: "assertion", ItemID: "rice", Kind: Assertion}, want: stockLot{item: "rice", lot: "assertion"}, ok: true},
		{name: "purchase keeps explicit lot", event: Event{ID: "purchase", ItemID: "rice", LotID: "lot-1", Kind: Purchase}, want: stockLot{item: "rice", lot: "lot-1"}, ok: true},
		{name: "reversal requires lot", event: Event{ID: "reversal", ItemID: "rice", Kind: PurchaseReversal}, want: stockLot{item: "rice"}, ok: false},
		{name: "reversal with lot", event: Event{ID: "reversal", ItemID: "rice", LotID: "lot-1", Kind: PurchaseReversal}, want: stockLot{item: "rice", lot: "lot-1"}, ok: true},
		{name: "consumption is not lot evidence", event: Event{ID: "prep", ItemID: "rice", Kind: Preparation}, want: stockLot{}, ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := preparationEvidenceLot(tt.event)
			require.Equal(t, tt.ok, ok)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestPreparationStockProjectionHonorsUnknownsReversalsAndFilters(t *testing.T) {
	when := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	events := []Event{
		{ID: "old", LotID: "beans", ItemID: "beans", Kind: Purchase, Amount: decimalx.KnownInt(4), Unit: "can", CreatedAt: when},
		{ID: "new", LotID: "beans", ItemID: "beans", Kind: Assertion, Amount: decimalx.KnownInt(2), Unit: "can", CreatedAt: when.Add(time.Second)},
		{ID: "out", LotID: "out", ItemID: "beans", Kind: Assertion, Amount: decimalx.Unknown, AmountMode: AmountOut, Unit: "can", CreatedAt: when.Add(2 * time.Second)},
		{ID: "reversed", LotID: "reversed", ItemID: "beans", Kind: Purchase, Amount: decimalx.KnownInt(8), Unit: "can", CreatedAt: when},
		{ID: "undo", LotID: "reversed", ItemID: "beans", Kind: PurchaseReversal, Amount: decimalx.KnownInt(8), Unit: "can", CreatedAt: when.Add(-time.Second)},
		{ID: "other-item", ItemID: "rice", Kind: Purchase, Amount: decimalx.KnownInt(10), Unit: "g"},
		{ID: "not-stock", ItemID: "beans", Kind: BatchPortion, Amount: decimalx.KnownInt(1), Unit: "portion"},
	}

	stock, evidence := projectRawStock(events, map[string]bool{"beans": true}, false)
	require.Equal(t, "2", stock.Amount("beans", "can").String(), "an explicit out assertion and a purchase reversal contribute zero")
	require.Len(t, evidence, 5, "only raw stock events for requested items form evidence")

	known := ProjectRawStock([]Event{
		{ID: "old", LotID: "beans", ItemID: "beans", Kind: Purchase, Amount: decimalx.KnownInt(4), Unit: "can", CreatedAt: when},
		{ID: "new", LotID: "beans", ItemID: "beans", Kind: Assertion, Amount: decimalx.KnownInt(2), Unit: "can", CreatedAt: when.Add(time.Second)},
		{ID: "reversed", LotID: "reversed", ItemID: "beans", Kind: Purchase, Amount: decimalx.KnownInt(8), Unit: "can", CreatedAt: when},
		{ID: "undo", LotID: "reversed", ItemID: "beans", Kind: PurchaseReversal, Amount: decimalx.KnownInt(8), Unit: "can", CreatedAt: when.Add(-time.Second)},
	}, map[string]bool{"beans": true}, false)
	require.Equal(t, "2", known.Amount("beans", "can").String(), "the newest assertion replaces the earlier lot quantity and a reversal removes its lot")

	unmeasured := ProjectRawStock([]Event{{ID: "unknown", ItemID: "beans", Kind: Correction, Amount: decimalx.Unknown, Unit: "can"}}, map[string]bool{"beans": true}, false)
	require.True(t, unmeasured.Amount("beans", "can").IsUnknown())

	estimated := ProjectRawStock([]Event{{ID: "estimate", ItemID: "beans", Kind: Purchase, Amount: decimalx.KnownInt(2), AmountMode: AmountEstimated, Unit: "can"}}, map[string]bool{"beans": true}, true)
	require.True(t, estimated.Amount("beans", "can").IsUnknown(), "exact projections cannot treat an estimate as a known quantity")
}

func TestPreparationStockAmountsNormalizeUnitsAndIgnoreOnlyIncompatibleZero(t *testing.T) {
	stock := map[string]map[string]decimalx.Decimal{}
	addPreparationStock(stock, "rice", " G ", decimalx.KnownInt(500))
	addPreparationStock(stock, "rice", "g", decimalx.KnownInt(250))
	require.Equal(t, "0.75", amountInUnit(stock["rice"], "kg").String())
	require.True(t, amountInUnit(nil, "g").IsUnknown())
	require.Equal(t, "0", amountInUnit(map[string]decimalx.Decimal{"unknown-unit": decimalx.KnownInt(0)}, "g").String())
	require.True(t, amountInUnit(map[string]decimalx.Decimal{"unknown-unit": decimalx.KnownInt(1)}, "g").IsUnknown())
}

func TestBatchPreparationPreviewConfirmReplayAndStaleReview(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	repo := NewSQLiteRepository(db).(*sqliteRepository)
	require.NoError(t, repo.Append(ctx, "home", Event{ID: "rice-buy", LotID: "rice-lot", ItemID: "rice", Kind: Purchase, Amount: decimalx.KnownInt(500), Unit: "g"}))
	input := PreparationInput{
		EventID: "cook-1", BatchID: "batch-1", RecipeID: "rice-bowl", RecipeRevision: 2,
		Yield: decimalx.KnownInt(3), Unit: "serving", UnmeasuredRawCount: 1,
		Requirements: []Event{{ItemID: "rice", Amount: decimalx.KnownInt(100), Unit: "g"}},
	}

	preview, err := repo.PreviewBatchPreparation(ctx, "home", input)
	require.NoError(t, err)
	require.NotEmpty(t, preview.ReviewToken)
	require.Equal(t, "500", preview.StockChanges[0].Before.String())
	require.Equal(t, "100", preview.StockChanges[0].Used.String())
	require.Equal(t, "400", preview.StockChanges[0].After.String())
	costSummary, err := preview.Cost.Summary(decimalx.KnownInt(1), input.Yield)
	require.NoError(t, err)
	require.Equal(t, int32(2), costSummary.Total)

	batch, err := repo.ConfirmBatchPreparation(ctx, "home", input, preview.ReviewToken)
	require.NoError(t, err)
	require.Equal(t, "3", batch.Available.String())
	replayed, err := repo.PreviewBatchPreparation(ctx, "home", input)
	require.NoError(t, err)
	require.True(t, replayed.AlreadyRecorded)
	require.NotEmpty(t, replayed.ReviewToken)
	require.Empty(t, replayed.StockChanges, "replaying a receipt must not project its stock use again")
	conflictInput := input
	conflictInput.Yield = decimalx.KnownInt(4)
	_, err = repo.PreviewBatchPreparation(ctx, "home", conflictInput)
	require.Error(t, err, "reusing a preparation operation with changed details must be rejected")

	staleInput := input
	staleInput.EventID, staleInput.BatchID = "cook-2", "batch-2"
	stale, err := repo.PreviewBatchPreparation(ctx, "home", staleInput)
	require.NoError(t, err)
	require.NoError(t, repo.Append(ctx, "home", Event{ID: "rice-recount", LotID: "rice-lot", ItemID: "rice", Kind: Assertion, Amount: decimalx.KnownInt(700), Unit: "g", CreatedAt: time.Now().UTC().Add(time.Minute)}))
	_, err = repo.ConfirmBatchPreparation(ctx, "home", staleInput, stale.ReviewToken)
	require.ErrorIs(t, err, ErrPreparationReviewStale)
}

func TestBatchPreparationPreviewProjectsPlannedCoverageAndRejectsMalformedPlan(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	for _, schema := range []string{Schema(), planning.Schema()} {
		_, err = db.Exec(schema)
		require.NoError(t, err)
	}
	meal := planning.Occurrence{Date: "2026-12-01", SlotName: "dinner", RecipeID: "rice-bowl", RecipeRevision: 2, RecipeName: "Rice bowl", Quantity: "2"}
	encoded, err := json.Marshal(planning.Draft{Occurrences: []planning.Occurrence{meal}})
	require.NoError(t, err)
	plans := planning.NewSQLiteRepository(db, schedule.System())
	_, err = plans.Apply(ctx, "home", 0, string(encoded))
	require.NoError(t, err)
	repo := NewSQLiteRepository(db).(*sqliteRepository)
	input := PreparationInput{
		EventID: "cook-planned", BatchID: "cook-session:planned.2026-12-01.64696e6e6572.active", RecipeID: "rice-bowl", RecipeRevision: 2,
		Yield: decimalx.KnownInt(3), Unit: "servings",
		Requirements: []Event{{ItemID: "rice", Amount: decimalx.KnownInt(100), Unit: "g"}},
	}
	preview, err := repo.PreviewBatchPreparation(ctx, "home", input)
	require.NoError(t, err)
	require.NotNil(t, preview.Coverage)
	require.Equal(t, "Rice bowl", preview.RecipeName)
	require.Equal(t, "2", preview.Coverage.Planned.String())

	badPlan := repo
	_, err = db.ExecContext(ctx, `UPDATE plan_state SET metadata_json='not-json' WHERE workspace_id='home'`)
	require.NoError(t, err)
	_, err = badPlan.PreviewBatchPreparation(ctx, "home", input)
	require.Error(t, err, "malformed persisted plan data must not produce a review token")
	require.Error(t, repo.projectPreparationCoverage(ctx, "home", &PreparationPreview{}, &preparationEvidence{}, planning.MealSlotKey{Date: meal.Date, Slot: meal.SlotName}, "{", nil),
		"coverage projection must propagate malformed plan JSON")
	require.NoError(t, repo.projectPreparationCoverage(ctx, "home", &PreparationPreview{}, &preparationEvidence{}, planning.MealSlotKey{Date: meal.Date, Slot: meal.SlotName}, `{"occurrences":[]}`, nil),
		"a planned source absent from a valid plan has no coverage to project")
}

func TestBatchPreparationPreviewRejectsInvalidInputAndCancelledContext(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	repo := NewSQLiteRepository(db).(*sqliteRepository)
	_, err = repo.PreviewBatchPreparation(context.Background(), "", PreparationInput{})
	require.Error(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = repo.PreviewBatchPreparation(ctx, "home", PreparationInput{
		EventID: "cook", BatchID: "batch", RecipeID: "recipe", RecipeRevision: 1,
		Yield: decimalx.KnownInt(1), Unit: "serving",
	})
	require.Error(t, err)
	require.False(t, errors.Is(err, ErrPreparationReviewStale))
}

func TestBatchPreparationPreviewRequiresTransactionSupport(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	repo := &sqliteRepository{db: previewNoTxExecutor{SQLExecutor: db}}
	_, err = repo.PreviewBatchPreparation(context.Background(), "home", PreparationInput{
		EventID: "cook", BatchID: "batch", RecipeID: "recipe", RecipeRevision: 1,
		Yield: decimalx.KnownInt(1), Unit: "serving",
	})
	require.ErrorContains(t, err, "requires transaction support")

	regularRepo := NewSQLiteRepository(db).(*sqliteRepository)
	_, err = regularRepo.projectBatchPreparation(context.Background(), "home", "cook", Batch{
		ID: "cook-session:planned.2026-12-01.64696e6e6572.active", RecipeID: "recipe", RecipeRevision: 1,
		Yield: decimalx.KnownInt(1), Available: decimalx.KnownInt(1), Unit: "servings",
	}, nil, 0, true)
	require.ErrorContains(t, err, "planned batch preview requires transaction support")
}

func TestBatchPreparationPreviewPropagatesCostProviderFailure(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	repo := NewSQLiteRepository(db).(*sqliteRepository)
	require.NoError(t, repo.Append(ctx, "home", Event{ID: "purchase", ItemID: "rice", Kind: Purchase, Amount: decimalx.KnownInt(2), Unit: "kg"}))
	repo.prices = func(context.Context, database.SQLExecutor, string) (map[string]AcquisitionPrice, error) {
		return nil, errors.New("price store unavailable")
	}
	_, err = repo.PreviewBatchPreparation(ctx, "home", PreparationInput{
		EventID: "cook", BatchID: "batch", RecipeID: "recipe", RecipeRevision: 1,
		Yield: decimalx.KnownInt(1), Unit: "serving",
		Requirements: []Event{{ItemID: "rice", Amount: decimalx.KnownInt(100), Unit: "g"}},
	})
	require.ErrorContains(t, err, "price store unavailable")
}

func TestPlannedPreparationCoveragePropagatesBatchQueryFailure(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	repo := &sqliteRepository{db: previewQueryErrorExecutor{SQLExecutor: db}}
	meal := planning.Occurrence{Date: "2026-12-01", SlotName: "dinner", RecipeID: "recipe", RecipeRevision: 1, Quantity: "2"}
	plan, err := json.Marshal(planning.Draft{Occurrences: []planning.Occurrence{meal}})
	require.NoError(t, err)
	err = repo.projectPreparationCoverage(context.Background(), "home", &PreparationPreview{}, &preparationEvidence{
		Batch: Batch{ID: "batch", RecipeID: "recipe", RecipeRevision: 1, Yield: decimalx.KnownInt(2), Unit: "servings"},
	}, planning.MealSlotKey{Date: meal.Date, Slot: meal.SlotName}, string(plan), nil)
	require.ErrorContains(t, err, "batch list unavailable")
	_, err = repo.projectBatchPreparation(context.Background(), "home", "event", Batch{}, nil, 0, true)
	require.ErrorContains(t, err, "batch list unavailable")
}
