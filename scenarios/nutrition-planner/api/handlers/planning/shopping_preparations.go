package planning

import (
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"nutrition-planner/internal/decimalx"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/shopping"
)

func shoppingPreparationMessages(preparations []shopping.Preparation) []*v1.ShoppingPreparation {
	var messages []*v1.ShoppingPreparation
	for _, preparation := range preparations {
		source := preparation.Source
		message := &v1.ShoppingPreparation{
			RecipeId: source.RecipeID, RecipeRevision: source.RecipeRevision, RecipeName: source.RecipeName,
			PrepQuantity: knownPortions(preparation.PrepQuantity), Source: shoppingAllocation(source),
		}
		for _, meal := range preparation.Leftovers {
			message.Leftovers = append(message.Leftovers, shoppingAllocation(meal))
		}
		messages = append(messages, message)
	}
	return messages
}

func shoppingAllocation(meal internal.Occurrence) *v1.ShoppingMealAllocation {
	return &v1.ShoppingMealAllocation{Date: meal.Date, SlotName: meal.Key().Slot, Quantity: knownPortions(meal.PrepQuantity())}
}

func knownPortions(value string) string {
	amount, _ := decimalx.Parse(value)
	if compare, err := decimalx.Compare(amount, decimalx.KnownInt(0)); err == nil && compare > 0 {
		return amount.String()
	}
	return ""
}
