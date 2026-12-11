package portability

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/vrooli/api-core/database"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
)

const (
	stockEventKind           = "stock_event"
	stockBatchKind           = "stock_batch"
	stockReceiptProposalKind = "stock_receipt_proposal"
)

var stockRecordKinds = []string{stockEventKind, stockBatchKind, stockReceiptProposalKind}

// A nil stock snapshot represents a legacy or explicitly limited backup.
// A non-nil empty snapshot represents an intentionally empty inventory.
type StockSnapshot = inventory.Snapshot

func readStockSnapshot(ctx context.Context, db database.SQLExecutor, workspaceID string) (*StockSnapshot, error) {
	snapshot, err := inventory.ReadSnapshot(ctx, db, workspaceID)
	if err != nil {
		return nil, err
	}
	return &snapshot, nil
}

type stockEventRecord struct {
	WorkspaceID string `json:"workspaceId"`
	inventory.Event
}

type stockBatchRecord struct {
	WorkspaceID string `json:"workspaceId"`
	inventory.Batch
}

type stockReceiptProposalRecord struct {
	WorkspaceID string `json:"workspaceId"`
	inventory.ReceiptProposal
}

func appendStockRecords(out *Export, workspaceID string, snapshot *StockSnapshot) error {
	if snapshot == nil {
		return nil
	}
	out.Manifest.RecordKinds = append(out.Manifest.RecordKinds, stockRecordKinds...)
	for _, event := range snapshot.Events {
		if err := appendStockRecord(out, stockEventKind, event.ID, 1, stockEventRecord{workspaceID, event}); err != nil {
			return err
		}
	}
	for _, batch := range snapshot.Batches {
		revision := int64(1)
		if batch.Cost != nil {
			revision = 2
		}
		if err := appendStockRecord(out, stockBatchKind, batch.ID, revision, stockBatchRecord{workspaceID, batch}); err != nil {
			return err
		}
	}
	for _, receipt := range snapshot.Receipts {
		if err := appendStockRecord(out, stockReceiptProposalKind, receipt.ID, 1, stockReceiptProposalRecord{workspaceID, receipt}); err != nil {
			return err
		}
	}
	return nil
}

func appendStockRecord(out *Export, kind, id string, revision int64, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	record := Record{Kind: kind, ID: id, Revision: revision, Data: data}
	if err := validateStockRecord(record); err != nil {
		return err
	}
	out.Records = append(out.Records, record)
	return nil
}

type stockRecord struct {
	workspaceID string
	event       *inventory.Event
	batch       *inventory.Batch
	receipt     *inventory.ReceiptProposal
}

func validateStockRecord(record Record) error {
	_, err := decodeStockRecord(record)
	return err
}

func decodeStockRecord(record Record) (stockRecord, error) {
	if record.ID == "" || record.Revision != 1 && (record.Kind != stockBatchKind || record.Revision != 2) {
		return stockRecord{}, fmt.Errorf("invalid %s record identity %q", record.Kind, record.ID)
	}
	unmarshal := func(value any) error {
		if err := json.Unmarshal(record.Data, value); err != nil {
			return fmt.Errorf("invalid %s %q: %w", record.Kind, record.ID, err)
		}
		return nil
	}
	validated := func(id, workspaceID string, err error) error {
		if id != record.ID || workspaceID == "" {
			return fmt.Errorf("invalid %s %q identity or workspace", record.Kind, record.ID)
		}
		if err != nil {
			return fmt.Errorf("invalid %s %q: %w", record.Kind, record.ID, err)
		}
		return nil
	}
	switch record.Kind {
	case stockEventKind:
		var item stockEventRecord
		if err := unmarshal(&item); err != nil {
			return stockRecord{}, err
		}
		return stockRecord{workspaceID: item.WorkspaceID, event: &item.Event}, validated(item.ID, item.WorkspaceID, inventory.ValidateSnapshotEvent(item.Event))
	case stockBatchKind:
		var item stockBatchRecord
		if err := unmarshal(&item); err != nil {
			return stockRecord{}, err
		}
		if (record.Revision == 2) != (item.Cost != nil) {
			return stockRecord{}, fmt.Errorf("inventory batch %q cost must match its record version", record.ID)
		}
		return stockRecord{workspaceID: item.WorkspaceID, batch: &item.Batch}, validated(item.ID, item.WorkspaceID, inventory.ValidateSnapshotBatch(item.Batch))
	case stockReceiptProposalKind:
		var item stockReceiptProposalRecord
		if err := unmarshal(&item); err != nil {
			return stockRecord{}, err
		}
		return stockRecord{workspaceID: item.WorkspaceID, receipt: &item.ReceiptProposal}, validated(item.ID, item.WorkspaceID, inventory.ValidateSnapshotReceipt(item.ReceiptProposal))
	default:
		return stockRecord{}, fmt.Errorf("unsupported inventory record kind %q", record.Kind)
	}
}

func validateStockRecords(envelope Export) error {
	_, err := stockRecords(envelope)
	return err
}

func stockRecords(envelope Export) (*StockSnapshot, error) {
	var declared int
	for _, kind := range stockRecordKinds {
		if containsString(envelope.Manifest.RecordKinds, kind) {
			declared++
		}
	}
	if declared != 0 && declared != len(stockRecordKinds) {
		return nil, errors.New("workspace manifest must declare all inventory record kinds together")
	}
	if declared != 0 && containsString(envelope.Manifest.Omissions, "inventory") {
		return nil, errors.New("workspace manifest both declares and omits inventory")
	}
	sourceWorkspace := ""
	for _, record := range envelope.Records {
		if record.Kind == "workspace" {
			sourceWorkspace = record.ID
			break
		}
	}
	snapshot := &StockSnapshot{}
	seen := make(map[[2]string]bool)
	for _, record := range envelope.Records {
		switch record.Kind {
		case stockEventKind, stockBatchKind, stockReceiptProposalKind:
		default:
			continue
		}
		if declared == 0 {
			return nil, errors.New("workspace inventory records are not declared by manifest")
		}
		key := [2]string{record.Kind, record.ID}
		if seen[key] {
			return nil, fmt.Errorf("duplicate %s record %q", record.Kind, record.ID)
		}
		seen[key] = true
		item, err := decodeStockRecord(record)
		if err != nil {
			return nil, err
		}
		if item.workspaceID != sourceWorkspace {
			return nil, fmt.Errorf("%s record %q belongs to a different workspace", record.Kind, record.ID)
		}
		switch {
		case item.event != nil:
			snapshot.Events = append(snapshot.Events, *item.event)
		case item.batch != nil:
			snapshot.Batches = append(snapshot.Batches, *item.batch)
		case item.receipt != nil:
			snapshot.Receipts = append(snapshot.Receipts, *item.receipt)
		}
	}
	if declared == 0 {
		return nil, nil
	}
	return snapshot, validateStockLinks(*snapshot)
}

func validateStockLinks(snapshot StockSnapshot) error {
	batches := make(map[string]inventory.Batch, len(snapshot.Batches))
	for _, batch := range snapshot.Batches {
		batches[batch.ID] = batch
	}
	events := make(map[string]inventory.Event, len(snapshot.Events))
	for _, event := range snapshot.Events {
		events[event.ID] = event
	}
	reversed := make(map[string]bool)
	reversedIntakes := make(map[string]bool)
	used := make(map[string]decimalx.Decimal)
	linkedUsed := make(map[string]decimalx.Decimal)
	latestYield := make(map[string]inventory.Event)
	for _, event := range snapshot.Events {
		if event.Kind == inventory.PurchaseReversal {
			purchase, found := events[event.LotID]
			if !found || !matchesStockPurchase(purchase, event.ItemID, event.Unit, event.Amount) || reversed[event.LotID] {
				return fmt.Errorf("purchase reversal %q has no matching unreversed purchase", event.ID)
			}
			reversed[event.LotID] = true
		}
		if event.BatchID == "" {
			continue
		}
		batch, exists := batches[event.BatchID]
		if !exists || (event.RecipeID != "" && event.RecipeID != batch.RecipeID) {
			return fmt.Errorf("inventory event %q references a missing or mismatched batch", event.ID)
		}
		switch event.Kind {
		case inventory.BatchPortion, inventory.PortionUndo, inventory.YieldCorrection, inventory.PreparedEaten, inventory.PreparedUndo:
			if event.Unit != batch.Unit {
				return fmt.Errorf("inventory event %q uses a different serving unit from its batch", event.ID)
			}
			if event.Kind == inventory.YieldCorrection {
				previous := latestYield[batch.ID]
				if event.CreatedAt.After(previous.CreatedAt) || (event.CreatedAt.Equal(previous.CreatedAt) && event.ID > previous.ID) {
					latestYield[batch.ID] = event
				}
			} else {
				if used[batch.ID].IsUnknown() {
					used[batch.ID] = decimalx.KnownInt(0)
				}
				delta := event.Amount
				if event.Kind == inventory.PortionUndo || event.Kind == inventory.PreparedUndo {
					delta, _ = decimalx.Sub(decimalx.KnownInt(0), delta)
				}
				used[batch.ID], _ = decimalx.Add(used[batch.ID], delta)
				if event.Intake != nil {
					if linkedUsed[batch.ID].IsUnknown() {
						linkedUsed[batch.ID] = decimalx.KnownInt(0)
					}
					linkedUsed[batch.ID], _ = decimalx.Add(linkedUsed[batch.ID], delta)
				}
			}
		}
		if event.Intake != nil && event.Intake.RecipeRevision != batch.RecipeRevision {
			return fmt.Errorf("prepared intake %q references a different recipe revision from its batch", event.ID)
		}
		if event.Kind == inventory.PreparedUndo {
			m := event.Intake
			original, found := events[m.CorrectionOf]
			if !found || original.Kind != inventory.PreparedEaten || original.Intake == nil || original.BatchID != event.BatchID ||
				original.Amount.String() != event.Amount.String() || original.Intake.Date != m.Date ||
				original.Intake.SlotName != m.SlotName || original.Intake.MeasuredYield.String() != m.MeasuredYield.String() ||
				reversedIntakes[m.CorrectionOf] || event.CreatedAt.Before(original.CreatedAt) {
				return fmt.Errorf("prepared correction %q has no matching unreversed intake", event.ID)
			}
			reversedIntakes[m.CorrectionOf] = true
		}
	}
	if err := inventory.ValidatePreparationCosts(snapshot.Batches, events); err != nil {
		return err
	}
	preparationIDs := make(map[string]bool)
	for _, batch := range snapshot.Batches {
		consumed := used[batch.ID]
		if consumed.IsUnknown() {
			consumed = decimalx.KnownInt(0)
		}
		if linked, ok := linkedUsed[batch.ID]; ok {
			if order, _ := decimalx.Compare(consumed, linked); order < 0 {
				return fmt.Errorf("batch %q has stock-only reversals against a linked intake", batch.ID)
			}
		}
		balance, _ := decimalx.Sub(batch.Yield, consumed)
		if cmp, _ := decimalx.Compare(balance, batch.Available); cmp != 0 {
			return fmt.Errorf("batch %q availability does not match its recorded portions", batch.ID)
		}
		if event, ok := latestYield[batch.ID]; ok {
			if cmp, _ := decimalx.Compare(event.Amount, batch.Yield); cmp != 0 {
				return fmt.Errorf("batch %q yield does not match its latest correction", batch.ID)
			}
		} else if batch.Preparation != nil && batch.Preparation.InitialYield.String() != batch.Yield.String() {
			return fmt.Errorf("batch %q yield does not match its preparation", batch.ID)
		}
		if receipt := batch.Preparation; receipt != nil {
			if preparationIDs[receipt.EventID] {
				return fmt.Errorf("duplicate preparation event %q", receipt.EventID)
			}
			preparationIDs[receipt.EventID] = true
			for _, rawID := range receipt.RawEventIDs {
				raw, found := events[rawID]
				cmp, _ := decimalx.Compare(raw.Amount, decimalx.KnownInt(0))
				if !found || raw.Kind != inventory.Preparation || raw.BatchID != batch.ID || cmp <= 0 {
					return fmt.Errorf("batch %q preparation has no matching raw-use event %q", batch.ID, rawID)
				}
			}
		}
	}
	for _, receipt := range snapshot.Receipts {
		purchase, exists := events[receipt.EventID]
		// Older writes could leave the matching event committed while the
		// proposal stays pending. Its normal retry can still finish the update.
		if (exists && !matchesStockPurchase(purchase, receipt.ItemID, receipt.Unit, receipt.Amount)) ||
			(!exists && receipt.Status == inventory.ReceiptProposalApplied) {
			return fmt.Errorf("receipt proposal %q has no matching purchase event", receipt.ID)
		}
	}
	return nil
}

func matchesStockPurchase(event inventory.Event, item, unit string, amount decimalx.Decimal) bool {
	cmp, err := decimalx.Compare(event.Amount, amount)
	return event.Kind == inventory.Purchase && event.ItemID == item && event.Unit == unit && cmp == 0 && err == nil
}

func replaceStockRecords(ctx context.Context, tx *sql.Tx, workspaceID string, envelope Export, recipeRemap map[string]string) error {
	snapshot, err := stockRecords(envelope)
	if err != nil || snapshot == nil {
		return err
	}
	type recipeReference struct {
		id       string
		revision int64
	}
	checked := make(map[recipeReference]bool)
	remapRecipe := func(id string, revision int64) (string, error) {
		if id == "" {
			return "", nil
		}
		if mapped := recipeRemap[id]; mapped != "" {
			id = mapped
		}
		key := recipeReference{id, revision}
		if checked[key] {
			return id, nil
		}
		var found int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM recipe_revisions WHERE workspace_id=? AND recipe_id=? AND (?=0 OR revision=?) LIMIT 1`, workspaceID, id, revision, revision).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("inventory recipe %q revision %d is missing in the destination workspace", id, revision)
		}
		if err != nil {
			return "", err
		}
		checked[key] = true
		return id, nil
	}
	for index := range snapshot.Batches {
		batch := &snapshot.Batches[index]
		batch.RecipeID, err = remapRecipe(batch.RecipeID, batch.RecipeRevision)
		if err != nil {
			return fmt.Errorf("batch %q: %w", batch.ID, err)
		}
	}
	for index := range snapshot.Events {
		event := &snapshot.Events[index]
		event.RecipeID, err = remapRecipe(event.RecipeID, 0)
		if err != nil {
			return fmt.Errorf("inventory event %q: %w", event.ID, err)
		}
	}
	return inventory.ReplaceSnapshot(ctx, tx, workspaceID, *snapshot)
}
