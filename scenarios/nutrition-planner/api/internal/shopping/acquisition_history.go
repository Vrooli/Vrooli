package shopping

import (
	"time"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
)

// AcquisitionStock identifies the original stock posting and its historical balances.
type AcquisitionStock struct {
	EventID        string
	Before, After  decimalx.Decimal
}

func AcquisitionStockHistory(review RecordedReview, events []inventory.Event) map[string]AcquisitionStock {
	byLine := make(map[string]AcquisitionStock)
	posted := make(map[string]PurchaseLine)
	for _, line := range review.Lines {
		if !line.Omitted && !line.PurchaseOnly && !IsManualKey(line.Key) {
			posted[purchaseEventID(review.ID, line.Key)] = line
		}
	}
	stamp, _ := time.Parse(time.RFC3339Nano, review.CreatedAt)
	var earlier, through []inventory.Event
	ambiguous := make(map[string]bool)
	for _, event := range events {
		if event.CreatedAt.Before(stamp) {
			earlier = append(earlier, event)
			through = append(through, event)
		}
		if line, exists := posted[event.ID]; exists && event.Kind == inventory.Purchase &&
			event.ItemID == line.ItemID && event.Unit == line.Unit && event.Amount.String() == line.Amount.String() {
			byLine[line.Key] = AcquisitionStock{EventID: event.ID}
			if event.CreatedAt.Equal(stamp) {
				through = append(through, event)
			} else {
				// A corrected receipt retains the shop date, while its replacement
				// stock event was posted when the correction was confirmed.
				ambiguous[event.ItemID] = true
			}
			continue
		}
		if _, contributes := event.StockDelta(); contributes && event.CreatedAt.Equal(stamp) {
			ambiguous[event.ItemID] = true
		}
	}
	for _, line := range review.Lines {
		if evidence, exists := byLine[line.Key]; exists && !ambiguous[line.ItemID] {
			evidence.Before = inventory.ExactRawStock(earlier, line.ItemID, line.Unit)
			evidence.After = inventory.ExactRawStock(through, line.ItemID, line.Unit)
			byLine[line.Key] = evidence
		}
	}
	return byLine
}
