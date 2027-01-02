package inventory

import (
	"context"
	"encoding/json"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/inventory"
	"google.golang.org/protobuf/proto"

	"nutrition-planner/internal/planning"
)

func TestMountedPreparationPreviewIsReadOnlyAndFencesStockAndPlan(t *testing.T) {
	ctx := context.Background()
	f := mountStock(t)
	_, err := f.db.ExecContext(ctx, planning.Schema())
	require.NoError(t, err)
	plans := planning.NewSQLiteRepository(f.db, schedule.System())
	const monday, tuesday = "2026-11-30", "2026-12-01"
	source := planning.Occurrence{Date: monday, SlotName: "dinner", Mode: "flexible", Quantity: "2",
		HouseholdQuantity: "2", RecipeID: "sesame-tofu", RecipeRevision: 7, RecipeName: "Sesame tofu"}
	lunch := source
	lunch.Date, lunch.SlotName = tuesday, "lunch"
	lunch.LeftoverSourceDate, lunch.LeftoverSourceSlot = monday, "dinner"
	savePlan := func(expected int64, lunch planning.Occurrence) int64 {
		t.Helper()
		raw, err := json.Marshal(planning.Draft{Occurrences: []planning.Occurrence{source, lunch}})
		require.NoError(t, err)
		rev, err := plans.Apply(ctx, f.home, expected, string(raw))
		require.NoError(t, err)
		return rev
	}
	revision := savePlan(0, lunch)
	_, originalPlan, err := plans.Get(ctx, f.home)
	require.NoError(t, err)
	record := func(id, kind, item, amount, unit string) {
		t.Helper()
		_, err := f.client.RecordEvent(ctx, connect.NewRequest(&v1.RecordEventRequest{
			WorkspaceId: f.home, Id: id, Kind: kind, ItemId: item, Amount: amount, Unit: unit,
		}))
		require.NoError(t, err)
	}
	record("existing-tofu", "assertion", "tofu", "100", "g")
	record("purchase-a", "purchase", "tofu", "400", "g")
	record("purchase-b", "purchase", "tofu", "0.4", "kg")
	input := &v1.PrepareBatchRequest{
		WorkspaceId: f.home, EventId: "cook-tofu", BatchId: "cook-session:planned.2026-11-30.64696e6e6572.synthetic",
		RecipeId: source.RecipeID, RecipeRevision: source.RecipeRevision, YieldAmount: "3", Unit: "servings",
		Requirements: []*v1.PrepareRequirement{{ItemId: "tofu", Amount: "800", Unit: "g"}},
	}
	preview := func(input *v1.PrepareBatchRequest) *v1.PreviewBatchPreparationResponse {
		t.Helper()
		out, err := f.client.PreviewBatchPreparation(ctx, connect.NewRequest(input))
		require.NoError(t, err)
		require.NotEmpty(t, out.Msg.ReviewToken)
		return out.Msg
	}
	first := preview(input)
	require.Equal(t, first.ReviewToken, preview(input).ReviewToken)
	require.Len(t, first.StockChanges, 1)
	require.True(t, proto.Equal(&v1.PreparationStockChange{
		ItemId: "tofu", Unit: "g", BeforeAmount: "900", UsedAmount: "800", AfterAmount: "100",
	}, first.StockChanges[0]))
	group := first.Coverage
	require.NotNil(t, group)
	require.Equal(t, monday, group.Source.Date)
	require.Equal(t, "dinner", group.Source.SlotName)
	require.Equal(t, "4", group.Planned)
	require.Equal(t, "3", group.Actual)
	require.Equal(t, "1", group.Shortfall)
	require.Len(t, group.Reservations, 2)
	require.Equal(t, "2", group.Reservations[0].Covered)
	require.Equal(t, "0", group.Reservations[0].Shortfall)
	require.Equal(t, tuesday, group.Reservations[1].Meal.Date)
	require.Equal(t, "1", group.Reservations[1].Covered)
	require.Equal(t, "1", group.Reservations[1].Shortfall)
	require.Equal(t, "0", group.Reservations[1].Taken)
	require.Len(t, f.events(t, f.home), 3)
	assertNoBatch := func() {
		t.Helper()
		out, err := f.client.ListBatches(ctx, connect.NewRequest(&v1.ListEventsRequest{WorkspaceId: f.home}))
		require.NoError(t, err)
		require.Empty(t, out.Msg.Batches)
	}
	assertNoBatch()
	afterRevision, afterPlan, err := plans.Get(ctx, f.home)
	require.NoError(t, err)
	require.Equal(t, revision, afterRevision)
	require.JSONEq(t, originalPlan, afterPlan)

	record("unrelated", "purchase", "rice", "30", "g")
	require.Equal(t, first.ReviewToken, preview(input).ReviewToken)
	unrelatedMeal := source
	unrelatedMeal.Date, unrelatedMeal.SlotName, unrelatedMeal.RecipeID = "2026-12-02", "breakfast", "oats"
	unrelatedDraft, err := json.Marshal(planning.Draft{Occurrences: []planning.Occurrence{unrelatedMeal}})
	require.NoError(t, err)
	revision, err = plans.Apply(ctx, f.home, revision, string(unrelatedDraft))
	require.NoError(t, err)
	_, originalPlan, err = plans.Get(ctx, f.home)
	require.NoError(t, err)
	require.Equal(t, first.ReviewToken, preview(input).ReviewToken, "an unrelated meal does not invalidate the reviewed batch")
	units := proto.CloneOf(input)
	units.Unit = "bowl"
	require.Equal(t, "unknown", preview(units).Coverage.Actual, "a bowl cannot be converted to household servings")
	ambiguous := proto.CloneOf(input)
	ambiguous.Requirements[0].Unit = "package"
	ambiguousStock := preview(ambiguous).StockChanges[0]
	require.Equal(t, "unknown", ambiguousStock.BeforeAmount)
	require.Equal(t, "unknown", ambiguousStock.AfterAmount)

	assertStale := func(input *v1.PrepareBatchRequest, token string) {
		t.Helper()
		stale := proto.CloneOf(input)
		stale.ReviewToken = token
		_, err := f.client.PrepareBatch(ctx, connect.NewRequest(stale))
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		assertNoBatch()
	}
	changedYield := proto.CloneOf(input)
	changedYield.YieldAmount = "4"
	assertStale(changedYield, first.ReviewToken)
	record("new-tofu-stock", "purchase", "tofu", "50", "g")
	assertStale(input, first.ReviewToken)
	second := preview(input)
	require.Equal(t, "950", second.StockChanges[0].BeforeAmount)

	lunch.Quantity, lunch.HouseholdQuantity = "1", "1"
	revision = savePlan(revision, lunch)
	assertStale(input, second.ReviewToken)
	require.Len(t, f.events(t, f.home), 5, "stale confirmations write no ingredient movements")
	require.Equal(t, "0", preview(input).Coverage.Shortfall)
	lunch.Quantity, lunch.HouseholdQuantity = "2", "2"
	revision = savePlan(revision, lunch)
	record("adjust-to-original-balance", "waste", "tofu", "50", "g")
	reviewed := preview(input)
	require.True(t, proto.Equal(first.Coverage, reviewed.Coverage))
	require.True(t, proto.Equal(first.StockChanges[0], reviewed.StockChanges[0]))
	input.ReviewToken = reviewed.ReviewToken
	committed, err := f.client.PrepareBatch(ctx, connect.NewRequest(input))
	require.NoError(t, err)
	require.Equal(t, "3", committed.Msg.Batch.AvailableAmount)

	record("later", "purchase", "tofu", "50", "g")
	replayed, err := f.client.PrepareBatch(ctx, connect.NewRequest(input))
	require.NoError(t, err, "the original review token can replay a completed receipt")
	require.True(t, proto.Equal(committed.Msg.Batch, replayed.Msg.Batch))
	recovery := preview(input)
	require.True(t, recovery.AlreadyRecorded)
	require.Empty(t, recovery.StockChanges)
	require.True(t, proto.Equal(reviewed.Coverage, recovery.Coverage))
	ledger := f.events(t, f.home)
	require.Len(t, ledger, 8)
	var recordedUses []string
	for _, event := range ledger {
		if event.Kind == "preparation" {
			recordedUses = append(recordedUses, event.Amount)
		}
	}
	require.Equal(t, []string{"800"}, recordedUses)
	afterRevision, afterPlan, err = plans.Get(ctx, f.home)
	require.NoError(t, err)
	require.Equal(t, revision, afterRevision)
	require.JSONEq(t, originalPlan, afterPlan)
}
