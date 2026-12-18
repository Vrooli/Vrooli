package shopping

import (
	"strings"

	"nutrition-planner/internal/decimalx"
)

type AddedQuantity struct {
	Key, Label, Unit string
	Amount           decimalx.Decimal
}

// AddedQuantities compares planned demand. Stock, pickup, manual and receipt
// evidence are independent and can change without a plan revision.
func AddedQuantities(before, after []Line) []AddedQuantity {
	previous := make(map[string]Line, len(before))
	for _, line := range before {
		if strings.HasPrefix(line.Key, "recipe:") {
			return nil // An unavailable recipe can contribute to any ingredient.
		}
		previous[line.Key] = line
	}
	var added []AddedQuantity
	for _, line := range after {
		if strings.HasPrefix(line.Key, "recipe:") {
			return nil
		}
		if line.Manual || line.Amount.IsUnknown() || line.Unit == "" {
			continue
		}
		amount := line.Amount
		if prior, exists := previous[line.Key]; exists {
			comparable := convertPickupAmount(prior.Amount, prior.Unit, line.Unit)
			amount, _ = decimalx.Sub(amount, comparable)
		}
		if comparison, err := decimalx.Compare(amount, decimalx.KnownInt(0)); err == nil && comparison > 0 {
			added = append(added, AddedQuantity{Key: line.Key, Label: line.Label, Unit: line.Unit, Amount: amount})
		}
	}
	return added
}
