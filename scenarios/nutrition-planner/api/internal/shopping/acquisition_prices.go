package shopping

import (
	"context"

	"github.com/vrooli/api-core/database"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
)

// AcquisitionPrices resolves a stock effect to the receipt line that created it.
// The same identities are used by purchase confirmation and correction.
func AcquisitionPrices(ctx context.Context, db database.SQLExecutor, workspaceID string) (map[string]inventory.AcquisitionPrice, error) {
	rows, err := db.QueryContext(ctx, `SELECT l.review_id,l.line_key,l.item_id,l.amount,l.unit,l.price,COALESCE(d.pickup_id,'')
		FROM shopping_purchase_review_lines l
		LEFT JOIN shopping_purchase_line_details d USING(workspace_id,review_id,line_key)
		LEFT JOIN shopping_purchase_recoveries c USING(workspace_id,review_id)
		WHERE l.workspace_id=? AND l.omitted=0 AND l.price<>'' AND c.review_id IS NULL
		    AND COALESCE(d.purchase_only,0)=0`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prices := make(map[string]inventory.AcquisitionPrice)
	for rows.Next() {
		var review, amount string
		var line PurchaseLine
		if err := rows.Scan(&review, &line.Key, &line.ItemID, &amount, &line.Unit, &line.Price, &line.PickupID); err != nil {
			return nil, err
		}
		if IsManualKey(line.Key) {
			continue
		}
		quantity, err := decimalx.Parse(amount)
		if err != nil {
			return nil, err
		}
		prices[purchaseStockEventID(review, line)] = inventory.AcquisitionPrice{
			ItemID: line.ItemID, Quantity: quantity, Unit: line.Unit, Price: line.Price,
		}
	}
	return prices, rows.Err()
}
