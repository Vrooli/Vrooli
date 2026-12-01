package inventory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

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
	if err := repo.readPreparationReceipts(ctx, workspaceID, batches); err != nil {
		return Snapshot{}, err
	}
	receipts, err := repo.ListReceiptProposals(ctx, workspaceID)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Events: events, Batches: batches, Receipts: receipts}, nil
}

func (r *sqliteRepository) readPreparationReceipts(ctx context.Context, workspaceID string, batches []Batch) error {
	byID := make(map[string]*Batch, len(batches))
	for i := range batches {
		byID[batches[i].ID] = &batches[i]
	}
	rows, err := r.db.QueryContext(ctx, `SELECT batch_id,event_id,initial_yield,raw_event_ids FROM inventory_batch_preparations WHERE workspace_id=?`, workspaceID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		batchID, receipt, err := scanPreparation(rows)
		if err != nil {
			return err
		}
		batch := byID[batchID]
		if batch == nil {
			return fmt.Errorf("preparation %q refers to a missing batch", receipt.EventID)
		}
		batch.Preparation = &receipt
	}
	return rows.Err()
}

func ValidateSnapshotEvent(event Event) error {
	if event.CreatedAt.IsZero() {
		return errors.New("inventory event requires its original timestamp")
	}
	if err := validateEvent(event); err != nil {
		return err
	}
	linked := event.Kind == PreparedEaten || event.Kind == PreparedUndo
	if linked != (event.Intake != nil) || linked && !strings.HasPrefix(event.ID, preparedIntakePrefix) {
		return errors.New("prepared intake metadata is only valid on a linked intake event")
	}
	if linked {
		m := event.Intake
		_, dateErr := time.Parse(time.DateOnly, m.Date)
		quantityOrder, _ := decimalx.Compare(event.Amount, m.MeasuredYield)
		if dateErr != nil || strings.TrimSpace(m.SlotName) == "" || m.RecipeRevision <= 0 || event.RecipeID == "" ||
			!isPositive(m.MeasuredYield) || quantityOrder > 0 || !validPreparedOperation(PreparedOperationID(event.ID)) ||
			(event.Kind == PreparedUndo) != (m.CorrectionOf != "") {
			return errors.New("invalid prepared intake evidence")
		}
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
	case BatchPortion, PortionUndo, YieldCorrection, PreparedEaten, PreparedUndo:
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
	if receipt := batch.Preparation; receipt != nil {
		if strings.TrimSpace(receipt.EventID) == "" || !isPositive(receipt.InitialYield) {
			return errors.New("batch preparation receipt requires an event ID and positive initial yield")
		}
		for i, eventID := range receipt.RawEventIDs {
			if eventID == "" || (i > 0 && eventID <= receipt.RawEventIDs[i-1]) {
				return errors.New("batch preparation receipt requires sorted, unique raw-use event IDs")
			}
		}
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
	for _, statement := range []string{
		`DELETE FROM inventory_preparation_costs WHERE workspace_id=?`,
		`DELETE FROM inventory_receipt_proposals WHERE workspace_id=?`,
		`DELETE FROM inventory_batch_preparations WHERE workspace_id=?`,
		`DELETE FROM inventory_prepared_intakes WHERE workspace_id=?`,
		`DELETE FROM inventory_events WHERE workspace_id=?`,
		`DELETE FROM inventory_batches WHERE workspace_id=?`,
	} {
		if _, err := tx.ExecContext(ctx, statement, workspaceID); err != nil {
			return err
		}
	}
	repo := sqliteRepository{db: tx}
	for _, batch := range snapshot.Batches {
		if err := repo.insertBatch(ctx, workspaceID, batch); err != nil {
			return err
		}
	}
	for _, event := range snapshot.Events {
		if err := repo.appendEvent(ctx, workspaceID, event); err != nil {
			return err
		}
		if event.Intake != nil {
			if err := repo.insertPreparedIntake(ctx, workspaceID, event); err != nil {
				return err
			}
		}
	}
	for _, proposal := range snapshot.Receipts {
		if err := repo.insertReceiptProposal(ctx, workspaceID, proposal); err != nil {
			return err
		}
	}
	return nil
}
