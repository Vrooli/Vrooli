package inventory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vrooli/api-core/database"
	"nutrition-planner/internal/decimalx"
)

// Snapshot contains the durable stock records of one workspace. Batches are
// current measurements, so a restore inserts the ledger without replaying it.
type Snapshot struct {
	Events   []Event           `json:"events,omitempty"`
	Batches  []Batch           `json:"batches,omitempty"`
	Receipts []ReceiptProposal `json:"receiptProposals,omitempty"`
}

// ReadSnapshot uses the caller's transaction for a consistent shelf, batch,
// and receipt view when one is available.
func ReadSnapshot(ctx context.Context, db database.SQLExecutor, workspaceID string) (Snapshot, error) {
	repo := sqliteRepository{db: db}
	events, err := repo.List(ctx, workspaceID)
	if err != nil {
		return Snapshot{}, err
	}
	batches, err := repo.ListBatches(ctx, workspaceID)
	if err != nil {
		return Snapshot{}, err
	}
	receipts, err := repo.ListReceiptProposals(ctx, workspaceID)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Events: events, Batches: batches, Receipts: receipts}, nil
}

func ValidateSnapshotEvent(event Event) error {
	if event.CreatedAt.IsZero() {
		return errors.New("inventory event requires its original timestamp")
	}
	if err := validateEvent(event); err != nil {
		return err
	}
	switch event.Kind {
	case Purchase, Assertion, Correction, Waste, Preparation:
		if event.ItemID == "" {
			return errors.New("stock event requires an item")
		}
	case PurchaseReversal:
		if event.ItemID == "" || event.LotID == "" {
			return errors.New("purchase reversal requires the original purchase event and item")
		}
	case BatchPortion, PortionUndo, YieldCorrection:
		if event.BatchID == "" || !isPositive(event.Amount) {
			return errors.New("batch event requires a batch and positive quantity")
		}
	default:
		return fmt.Errorf("unsupported inventory event kind %q", event.Kind)
	}
	return nil
}

func ValidateSnapshotBatch(batch Batch) error {
	if batch.ID == "" || batch.Unit == "" || !isPositive(batch.Yield) {
		return errors.New("batch requires an ID, serving unit, and positive yield")
	}
	if (batch.RecipeID == "" && batch.RecipeRevision != 0) || (batch.RecipeID != "" && batch.RecipeRevision <= 0) {
		return errors.New("batch recipe ID and revision must be pinned together")
	}
	if cmp, err := decimalx.Compare(batch.Available, decimalx.KnownInt(0)); err != nil || cmp < 0 {
		return errors.New("batch availability must be nonnegative")
	}
	if cmp, _ := decimalx.Compare(batch.Available, batch.Yield); cmp > 0 {
		return errors.New("batch availability exceeds its yield")
	}
	return nil
}

func ValidateSnapshotReceipt(receipt ReceiptProposal) error {
	if receipt.SourceID == "" || receipt.TransactionID == "" || receipt.LineKey == "" || receipt.ItemID == "" ||
		receipt.Amount.IsUnknown() || receipt.Amount.IsZero() || receipt.Unit == "" || receipt.CreatedAt.IsZero() {
		return errors.New("receipt proposal is missing its source, transaction, line, item, quantity, unit, or timestamp")
	}
	id := receiptProposalID(receipt.SourceID, receipt.TransactionID, receipt.LineKey)
	if receipt.ID != id || receipt.EventID != "receipt-purchase:"+id {
		return errors.New("receipt proposal identity does not match its source line")
	}
	switch receipt.Status {
	case ReceiptProposalPending:
		if !receipt.AppliedAt.IsZero() {
			return errors.New("pending receipt proposal cannot have an application timestamp")
		}
	case ReceiptProposalApplied:
		if receipt.AppliedAt.IsZero() || receipt.AppliedAt.Before(receipt.CreatedAt) {
			return errors.New("applied receipt proposal requires an application timestamp on or after creation")
		}
	default:
		return errors.New("invalid receipt proposal status")
	}
	return nil
}

// ReplaceSnapshot imports the original durable records inside the restore
// transaction. Inventory IDs are scoped by the destination workspace.
func ReplaceSnapshot(ctx context.Context, tx *sql.Tx, workspaceID string, snapshot Snapshot) error {
	for _, table := range []string{"inventory_receipt_proposals", "inventory_events", "inventory_batches"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE workspace_id=?`, workspaceID); err != nil {
			return err
		}
	}
	repo := sqliteRepository{db: tx}
	for _, batch := range snapshot.Batches {
		if _, err := tx.ExecContext(ctx, `INSERT INTO inventory_batches
			(workspace_id,batch_id,recipe_id,recipe_revision,yield_amount,available_amount,unit)
			VALUES(?,?,?,?,?,?,?)`, workspaceID, batch.ID, batch.RecipeID, batch.RecipeRevision, batch.Yield.String(), batch.Available.String(), batch.Unit); err != nil {
			return err
		}
	}
	for _, event := range snapshot.Events {
		if err := repo.appendEvent(ctx, workspaceID, event); err != nil {
			return err
		}
	}
	for _, proposal := range snapshot.Receipts {
		if err := repo.insertReceiptProposal(ctx, workspaceID, proposal); err != nil {
			return err
		}
	}
	return nil
}
