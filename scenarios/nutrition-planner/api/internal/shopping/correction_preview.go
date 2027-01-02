package shopping

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
)

type PurchaseCorrection struct {
	Revision string
	Impacts  []PurchaseStockImpact
}

type PurchaseStockImpact struct {
	ItemID, Label, Unit                  string
	StockBefore, StockAfter, RecordedUse string
	Shortfall                            string
}

func (r *sqliteRepository) PreviewPurchaseCorrection(ctx context.Context, workspaceID, reviewID string, replacement []PurchaseLine) (PurchaseCorrection, error) {
	if workspaceID == "" || reviewID == "" {
		return PurchaseCorrection{}, invalidPurchase("workspace and review id are required")
	}
	replacement, hash, err := canonicalCorrection(replacement)
	if err != nil {
		return PurchaseCorrection{}, err
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return PurchaseCorrection{}, err
	}
	defer tx.Rollback()
	var recoveredAt string
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(c.created_at,'') FROM shopping_purchase_reviews r
		LEFT JOIN shopping_purchase_recoveries c USING(workspace_id,review_id)
		WHERE r.workspace_id=? AND r.review_id=?`, workspaceID, reviewID).Scan(&recoveredAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PurchaseCorrection{}, ErrPurchaseNotFound
	}
	if err != nil {
		return PurchaseCorrection{}, err
	}
	if recoveredAt != "" {
		return PurchaseCorrection{}, ErrPurchaseConflict
	}
	original, err := readRecoveryLines(ctx, tx, workspaceID, reviewID, replacement)
	if err != nil {
		return PurchaseCorrection{}, err
	}
	impacts, err := recoveryStockImpacts(ctx, tx, workspaceID, original, replacement)
	if err != nil {
		return PurchaseCorrection{}, err
	}
	revision, err := correctionRevision(workspaceID, reviewID, hash, impacts)
	if err != nil {
		return PurchaseCorrection{}, err
	}
	return PurchaseCorrection{Revision: revision, Impacts: impacts}, tx.Commit()
}

func canonicalCorrection(lines []PurchaseLine) ([]PurchaseLine, string, error) {
	lines = append([]PurchaseLine(nil), lines...)
	for i := range lines {
		lines[i].PickupID = ""
	}
	return canonicalPurchase(lines)
}

func readRecoveryLines(ctx context.Context, tx *sql.Tx, workspaceID, reviewID string, replacement []PurchaseLine) ([]PurchaseLine, error) {
	original, err := readPurchaseLines(ctx, tx, workspaceID, reviewID)
	if err != nil {
		return nil, err
	}
	if err := checkOriginalPurchaseStock(ctx, tx, workspaceID, reviewID, original); err != nil {
		return nil, err
	}
	if len(replacement) > 0 {
		if err := validateReplacement(original, replacement); err != nil {
			return nil, err
		}
		if err := validateManualPurchases(ctx, tx, workspaceID, replacement, true); err != nil {
			return nil, err
		}
	}
	return original, nil
}

func correctionRevision(workspaceID, reviewID, replacementHash string, impacts []PurchaseStockImpact) (string, error) {
	payload, err := json.Marshal(struct {
		WorkspaceID, ReviewID, ReplacementHash string
		Impacts                                []PurchaseStockImpact
	}{workspaceID, reviewID, replacementHash, impacts})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}

// A reversal uses the unit recorded on its original event. Compare each
// affected unit separately so a replacement in another unit cannot silently
// offset withdrawals recorded against the original stock pool.
func recoveryStockImpacts(ctx context.Context, tx *sql.Tx, workspaceID string, original, replacement []PurchaseLine) ([]PurchaseStockImpact, error) {
	type change struct {
		label string
		delta decimalx.Decimal
	}
	zero := decimalx.KnownInt(0)
	changes := make(map[stockUnit]change)
	var affected []stockUnit
	for _, group := range []struct {
		lines []PurchaseLine
		kind  inventory.EventKind
	}{{original, inventory.PurchaseReversal}, {replacement, inventory.Purchase}} {
		for _, row := range group.lines {
			if row.Omitted || row.PurchaseOnly || IsManualKey(row.Key) {
				continue
			}
			key := stockUnit{row.ItemID, row.Unit}
			entry, exists := changes[key]
			if !exists {
				affected = append(affected, key)
				entry = change{label: row.Label, delta: zero}
			}
			delta, _ := (inventory.Event{Kind: group.kind, Amount: row.Amount}).StockDelta()
			entry.delta, _ = decimalx.Add(entry.delta, delta)
			changes[key] = entry
		}
	}
	var impacts []PurchaseStockImpact
	for _, key := range affected {
		entry := changes[key]
		if entry.delta.IsZero() {
			continue
		}
		balance, used, err := recoveryStockEvidence(ctx, tx, workspaceID, key)
		if err != nil {
			return nil, err
		}
		adjusted, _ := decimalx.Add(balance, entry.delta)
		impact := PurchaseStockImpact{
			ItemID: key.item, Label: entry.label, Unit: key.unit,
			StockBefore: balance.String(), StockAfter: adjusted.String(), RecordedUse: used.String(),
		}
		reducing, _ := decimalx.Compare(entry.delta, zero)
		if after, _ := decimalx.Compare(adjusted, zero); reducing < 0 && after < 0 {
			shortfall, _ := decimalx.Sub(zero, adjusted)
			impact.Shortfall = shortfall.String()
		}
		impacts = append(impacts, impact)
	}
	return impacts, nil
}

func recoveryStockEvidence(ctx context.Context, tx *sql.Tx, workspaceID string, key stockUnit) (balance, used decimalx.Decimal, err error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT kind,amount FROM inventory_events
		WHERE workspace_id=? AND item_id=? AND unit=? AND amount_mode IN ('exact','estimated') AND kind IN (?,?,?,?,?,?)`,
		workspaceID, key.item, key.unit, inventory.Purchase, inventory.Assertion, inventory.Correction, inventory.Waste, inventory.Preparation, inventory.PurchaseReversal)
	if err != nil {
		return balance, used, err
	}
	defer rows.Close()
	balance, used = decimalx.KnownInt(0), decimalx.KnownInt(0)
	for rows.Next() {
		var kind inventory.EventKind
		var rawAmount string
		if err := rows.Scan(&kind, &rawAmount); err != nil {
			return balance, used, err
		}
		amount, err := decimalx.Parse(rawAmount)
		if err != nil {
			return balance, used, err
		}
		if amount.IsUnknown() {
			return balance, used, ErrMissingPurchaseStock
		}
		delta, _ := (inventory.Event{Kind: kind, Amount: amount}).StockDelta()
		balance, _ = decimalx.Add(balance, delta)
		if kind == inventory.Preparation || kind == inventory.Waste {
			used, _ = decimalx.Add(used, amount)
		}
	}
	return balance, used, rows.Err()
}
