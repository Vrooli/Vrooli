package planning

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMealMovePreservesRecipePinsAndFollowsTheCookedBatch(t *testing.T) {
	source := Occurrence{Date: "2030-04-03", SlotName: "dinner", RecipeID: "tofu", RecipeRevision: 2, Quantity: "1", HouseholdQuantity: "3"}
	target := Occurrence{Date: "2030-04-04", SlotName: "dinner", RecipeID: "salad", RecipeRevision: 4, Quantity: "2"}
	leftover := Occurrence{Date: "2030-04-06", SlotName: "lunch", RecipeID: "tofu", RecipeRevision: 2, Quantity: "2",
		LeftoverSourceDate: source.Date, LeftoverSourceSlot: source.SlotName}
	saved := Draft{Occurrences: []Occurrence{source, target, leftover}}
	move := MealMove{source.Key(), target.Key(), SwapMeals}
	proposed, changed, err := PreviewMealMove(saved, move)
	require.NoError(t, err)
	require.Equal(t, []MealSlotKey{source.Key(), target.Key(), leftover.Key()}, changed)
	require.Equal(t, "3", proposed.Occurrences[1].HouseholdQuantity)
	require.Equal(t, int64(2), proposed.Occurrences[1].RecipeRevision)
	require.Equal(t, int64(4), proposed.Occurrences[0].RecipeRevision)
	require.Equal(t, target.Key(), proposed.Occurrences[2].LeftoverSource())
	require.Equal(t, source.Key(), saved.Occurrences[2].LeftoverSource())

	move.Source, move.Destination, move.Action = target.Key(), source.Key(), ReplaceMeal
	_, _, err = PreviewMealMove(saved, move)
	require.ErrorContains(t, err, "supplies leftover meals")

	move.Source, move.Destination, move.Action = source.Key(), MealSlotKey{leftover.Date, "dinner"}, MoveToOpenSlot
	_, _, err = PreviewMealMove(saved, move)
	require.ErrorContains(t, err, "cannot preserve")

	saved.Occurrences[2].Locked = true
	move.Destination = target.Key()
	move.Action = SwapMeals
	_, _, err = PreviewMealMove(saved, move)
	require.ErrorContains(t, err, "locked leftover")
}
