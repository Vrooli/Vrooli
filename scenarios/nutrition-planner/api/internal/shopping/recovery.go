package shopping

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
)

var (
	ErrInvalidPurchase        = errors.New("invalid purchase details")
	ErrPurchaseNotFound       = errors.New("This purchase review could not be found. Reload Groceries to see the current receipt.")
	ErrPurchaseConflict       = errors.New("This purchase review has conflicting recorded details. Reload Groceries before making another change.")
	ErrMissingPurchaseStock   = errors.New("This receipt has no matching stock history in this workspace. Review the current stock in Kitchen.")
	ErrPurchaseStockShortfall = errors.New("The change would leave less stock than has already been used.")
	ErrPurchasePreviewChanged = errors.New("Stock changed since your preview. Preview the correction again before applying.")
)

type purchaseValidationError string

func (e purchaseValidationError) Error() string { return string(e) }
func (e purchaseValidationError) Unwrap() error { return ErrInvalidPurchase }

func invalidPurchase(format string, args ...any) error {
	return purchaseValidationError(fmt.Sprintf(format, args...))
}

func (r *sqliteRepository) LatestPurchaseReview(ctx context.Context, workspaceID string) (*RecordedReview, error) {
	return r.readPurchaseReview(ctx, workspaceID, "")
}

func (r *sqliteRepository) PurchaseReview(ctx context.Context, workspaceID, reviewID string) (*RecordedReview, error) {
	if reviewID == "" {
		return nil, invalidPurchase("review id is required")
	}
	return r.readPurchaseReview(ctx, workspaceID, reviewID)
}

const purchaseReviewSelect = `SELECT r.review_id,r.created_at,COALESCE(c.created_at,''),COALESCE(c.replacement_review_id,'')
	FROM shopping_purchase_reviews r
	LEFT JOIN shopping_purchase_recoveries c USING(workspace_id,review_id)
	WHERE r.workspace_id=?`

const purchaseReviewHistoryPageSize = 12

func (r *sqliteRepository) PurchaseHistory(ctx context.Context, workspaceID, beforeReviewID string) (PurchaseHistoryPage, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return PurchaseHistoryPage{}, err
	}
	defer tx.Rollback()
	query := purchaseReviewSelect
	args := []any{workspaceID}
	if beforeReviewID != "" {
		// Keep the same tie-break as the latest receipt read. Restored receipts
		// and corrections can share a timestamp with another purchase.
		query += ` AND (RTRIM(r.created_at,'Z'),r.rowid) <
			(SELECT RTRIM(created_at,'Z'),rowid FROM shopping_purchase_reviews WHERE workspace_id=? AND review_id=?)`
		args = append(args, workspaceID, beforeReviewID)
	}
	query += ` ORDER BY RTRIM(r.created_at,'Z') DESC,r.rowid DESC LIMIT ?`
	rows, err := tx.QueryContext(ctx, query, append(args, purchaseReviewHistoryPageSize+1)...)
	if err != nil {
		return PurchaseHistoryPage{}, err
	}
	var reviews []RecordedReview
	for rows.Next() {
		var review RecordedReview
		if err := rows.Scan(&review.ID, &review.CreatedAt, &review.RecoveredAt, &review.ReplacementReviewID); err != nil {
			return PurchaseHistoryPage{}, errors.Join(err, rows.Close())
		}
		reviews = append(reviews, review)
	}
	if err := rows.Err(); err != nil {
		return PurchaseHistoryPage{}, errors.Join(err, rows.Close())
	}
	if err := rows.Close(); err != nil {
		return PurchaseHistoryPage{}, err
	}
	next := ""
	if len(reviews) > purchaseReviewHistoryPageSize {
		reviews = reviews[:purchaseReviewHistoryPageSize]
		next = reviews[len(reviews)-1].ID
	}
	for i := range reviews {
		review := &reviews[i]
		review.Lines, err = readPurchaseLines(ctx, tx, workspaceID, review.ID)
		if err != nil {
			return PurchaseHistoryPage{}, err
		}
	}
	page := PurchaseHistoryPage{Reviews: reviews, NextBeforeReviewID: next}
	if len(reviews) > 0 {
		// A correction changes its receipt and stock together. Read both in the
		// same snapshot so the history never pairs an earlier receipt state
		// with stock recorded after that state changed.
		page.Stock, err = inventory.NewSQLiteRepository(tx).List(ctx, workspaceID)
		if err != nil {
			return PurchaseHistoryPage{}, err
		}
	}
	return page, tx.Commit()
}

func (r *sqliteRepository) readPurchaseReview(ctx context.Context, workspaceID, reviewID string) (*RecordedReview, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var review RecordedReview
	query := purchaseReviewSelect + ` AND c.review_id IS NULL ORDER BY RTRIM(r.created_at,'Z') DESC, r.rowid DESC LIMIT 1`
	args := []any{workspaceID}
	if reviewID != "" {
		query = purchaseReviewSelect + ` AND r.review_id=?`
		args = []any{workspaceID, reviewID}
	}
	err = tx.QueryRowContext(ctx, query, args...).Scan(&review.ID, &review.CreatedAt, &review.RecoveredAt, &review.ReplacementReviewID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	review.Lines, err = readPurchaseLines(ctx, tx, workspaceID, review.ID)
	if err != nil {
		return nil, err
	}
	if review.RecoveredAt == "" {
		err = checkOriginalPurchaseStock(ctx, tx, workspaceID, review.ID, review.Lines)
		if err != nil && !errors.Is(err, ErrMissingPurchaseStock) {
			return nil, err
		}
		review.RecoveryAvailable = err == nil
	}
	return &review, tx.Commit()
}

func (r *sqliteRepository) RecoverPurchase(ctx context.Context, workspaceID, reviewID, replacementID string, replacement []PurchaseLine, expectedRevision string) error {
	if workspaceID == "" || reviewID == "" {
		return invalidPurchase("workspace and review id are required")
	}
	var replacementHash string
	switch {
	case replacementID == reviewID:
		return invalidPurchase("Corrected purchase requires a new review ID.")
	case replacementID == "" && (len(replacement) > 0 || expectedRevision != ""):
		return invalidPurchase("Corrected purchase details require a replacement review ID.")
	case replacementID != "":
		var err error
		replacement, replacementHash, err = canonicalCorrection(replacement)
		if err != nil {
			return err
		}
	}

	tx, err := r.beginPurchaseMutation(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var receiptTime, recoveredAt, recordedReplacement, recordedHash string
	err = tx.QueryRowContext(ctx, `
		SELECT r.created_at,COALESCE(c.created_at,''),COALESCE(c.replacement_review_id,''),COALESCE(new.payload_hash,'')
		FROM shopping_purchase_reviews r
		LEFT JOIN shopping_purchase_recoveries c USING(workspace_id,review_id)
		LEFT JOIN shopping_purchase_reviews new ON new.workspace_id=r.workspace_id AND new.review_id=c.replacement_review_id
		WHERE r.workspace_id=? AND r.review_id=?`, workspaceID, reviewID).Scan(&receiptTime, &recoveredAt, &recordedReplacement, &recordedHash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPurchaseNotFound
	}
	if err != nil {
		return err
	}
	if recoveredAt != "" {
		if recordedReplacement == replacementID && recordedHash == replacementHash {
			return tx.Commit()
		}
		return ErrPurchaseConflict
	}

	original, err := readRecoveryLines(ctx, tx, workspaceID, reviewID, replacement)
	if err != nil {
		return err
	}
	if replacementID != "" {
		var exists bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM shopping_purchase_reviews WHERE workspace_id=? AND review_id=?)`, workspaceID, replacementID).Scan(&exists)
		if err != nil {
			return err
		}
		if exists {
			return ErrPurchaseConflict
		}
	}
	impacts, err := recoveryStockImpacts(ctx, tx, workspaceID, original, replacement)
	if err != nil {
		return err
	}
	if expectedRevision != "" {
		revision, err := correctionRevision(workspaceID, reviewID, replacementHash, impacts)
		if err != nil {
			return err
		}
		if revision != expectedRevision {
			return ErrPurchasePreviewChanged
		}
	}
	for _, impact := range impacts {
		if impact.Shortfall != "" {
			return fmt.Errorf("%w Keep %s more %s of %s in the corrected receipt, or review its stock in Kitchen.", ErrPurchaseStockShortfall, impact.Shortfall, impact.Unit, impact.ItemID)
		}
	}

	created := r.clock.Now().UTC().Format(time.RFC3339Nano)
	if replacementID != "" {
		if err := storePurchase(ctx, tx, workspaceID, replacementID, replacementHash, replacement, receiptTime, created); err != nil {
			return err
		}
	}
	for _, line := range original {
		if line.Omitted || line.PurchaseOnly || IsManualKey(line.Key) {
			continue
		}
		originalID := purchaseStockEventID(reviewID, line)
		if err := appendPurchaseStock(ctx, tx, workspaceID, reversalEventID(originalID), inventory.PurchaseReversal, originalID, line, created); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO shopping_purchase_recoveries(workspace_id,review_id,replacement_review_id,created_at) VALUES(?,?,?,?)`, workspaceID, reviewID, replacementID, created); err != nil {
		return err
	}
	return tx.Commit()
}

func reversalEventID(originalEventID string) string {
	return "shopping-reversal:" + strings.TrimPrefix(originalEventID, "shopping-purchase:")
}

func readPurchaseLines(ctx context.Context, tx *sql.Tx, workspaceID, reviewID string) ([]PurchaseLine, error) {
	rows, err := tx.QueryContext(ctx, `SELECT l.line_key,l.item_id,l.amount,l.unit,l.price,l.omitted,COALESCE(d.label,m.label,''),COALESCE(d.pickup_id,''),COALESCE(d.purchase_only,0)
		FROM shopping_purchase_review_lines l LEFT JOIN shopping_manual_items m USING(workspace_id,line_key)
		LEFT JOIN shopping_purchase_line_details d USING(workspace_id,review_id,line_key)
		WHERE l.workspace_id=? AND l.review_id=? ORDER BY l.line_key`, workspaceID, reviewID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []PurchaseLine
	for rows.Next() {
		var line PurchaseLine
		var amount string
		if err := rows.Scan(&line.Key, &line.ItemID, &amount, &line.Unit, &line.Price, &line.Omitted, &line.Label, &line.PickupID, &line.PurchaseOnly); err != nil {
			return nil, err
		}
		line.Amount = decimalx.Unknown
		if !line.Omitted {
			line.Amount, err = decimalx.Parse(amount)
			if err != nil {
				return nil, err
			}
		}
		lines = append(lines, line)
	}
	return lines, rows.Err()
}

func checkOriginalPurchaseStock(ctx context.Context, tx *sql.Tx, workspaceID, reviewID string, original []PurchaseLine) error {
	if len(original) == 0 {
		return ErrMissingPurchaseStock
	}
	for _, line := range original {
		if line.Omitted || line.PurchaseOnly || IsManualKey(line.Key) {
			continue
		}
		var exists bool
		originalID := purchaseStockEventID(reviewID, line)
		err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM inventory_events
			WHERE workspace_id=? AND event_id=? AND kind=? AND item_id=? AND unit=? AND amount=?)
			AND NOT EXISTS (SELECT 1 FROM inventory_events WHERE workspace_id=? AND event_id=?)`,
			workspaceID, originalID, inventory.Purchase, line.ItemID, line.Unit, line.Amount.String(), workspaceID, reversalEventID(originalID)).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			return ErrMissingPurchaseStock
		}
	}
	return nil
}

func validateReplacement(original, replacement []PurchaseLine) error {
	if len(original) != len(replacement) {
		return invalidPurchase("Keep each recorded row. Mark a row as omitted if it was skipped.")
	}
	for i, row := range original {
		if row.Key != replacement[i].Key || row.ItemID != replacement[i].ItemID {
			return invalidPurchase("Corrected details must use the same grocery rows as the recorded receipt.")
		}
		if row.PurchaseOnly != replacement[i].PurchaseOnly && !replacement[i].Omitted {
			return invalidPurchase("Keep the same Kitchen stock choice as the recorded receipt.")
		}
		if next := replacement[i]; !next.Omitted && !next.PurchaseOnly && !IsManualKey(next.Key) && convertPickupAmount(next.Amount, next.Unit, row.Unit).IsUnknown() {
			return invalidPurchase("Enter a quantity in %s or a compatible unit for this Kitchen item.", row.Unit)
		}
		replacement[i].Label = row.Label
	}
	return nil
}

type stockUnit struct{ item, unit string }
