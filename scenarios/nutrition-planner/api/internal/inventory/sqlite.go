package inventory

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"nutrition-planner/internal/decimalx"
)

type sqliteRepository struct{ db database.SQLExecutor }

func NewSQLiteRepository(db database.SQLExecutor) Repository { return &sqliteRepository{db: db} }

func (r *sqliteRepository) Append(ctx context.Context, workspaceID string, event Event) error {
	if err := r.ensureEvidenceColumns(ctx); err != nil {
		return err
	}
	return r.appendEvent(ctx, workspaceID, event)
}

func (r *sqliteRepository) appendEvent(ctx context.Context, workspaceID string, event Event) error {
	if workspaceID == "" {
		return errors.New("workspace_id is required")
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = time.Now().UTC()
	}
	if err := validateEvent(event); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO inventory_events(workspace_id,event_id,kind,item_id,batch_id,amount,amount_mode,expression,storage,best_before_date,use_soon,lot_id,unit,recipe_id,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, workspaceID, event.ID, event.Kind, event.ItemID, event.BatchID, event.Amount.String(), modeOrExact(event.AmountMode), event.Expression, event.Storage, event.BestBeforeDate, event.UseSoon, event.LotID, event.Unit, event.RecipeID, event.CreatedAt.UTC().Format(time.RFC3339Nano))
	if err == nil {
		return nil
	}
	var existing Event
	row := r.db.QueryRowContext(ctx, `SELECT kind,item_id,batch_id,amount,amount_mode,expression,storage,best_before_date,use_soon,lot_id,unit,recipe_id,created_at FROM inventory_events WHERE workspace_id=? AND event_id=?`, workspaceID, event.ID)
	var existingAmount, existingMode, created string
	if scanErr := row.Scan(&existing.Kind, &existing.ItemID, &existing.BatchID, &existingAmount, &existingMode, &existing.Expression, &existing.Storage, &existing.BestBeforeDate, &existing.UseSoon, &existing.LotID, &existing.Unit, &existing.RecipeID, &created); scanErr != nil {
		return fmt.Errorf("append inventory event: %w", err)
	}
	existing.Amount, _ = decimalx.Parse(existingAmount)
	existing.AmountMode = AmountMode(existingMode)
	if existing.Kind != event.Kind || existing.ItemID != event.ItemID || existing.BatchID != event.BatchID || existing.Amount.String() != event.Amount.String() || modeOrExact(existing.AmountMode) != modeOrExact(event.AmountMode) || existing.Expression != event.Expression || existing.Storage != event.Storage || existing.BestBeforeDate != event.BestBeforeDate || existing.UseSoon != event.UseSoon || existing.LotID != event.LotID || existing.Unit != event.Unit || existing.RecipeID != event.RecipeID {
		return fmt.Errorf("idempotency key %q reused with different payload", event.ID)
	}
	return nil
}

func (r *sqliteRepository) List(ctx context.Context, workspaceID string) ([]Event, error) {
	if err := r.ensureEvidenceColumns(ctx); err != nil {
		return nil, err
	}
	return r.listEvents(ctx, workspaceID)
}

func (r *sqliteRepository) listEvents(ctx context.Context, workspaceID string) ([]Event, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT event_id,kind,item_id,batch_id,amount,amount_mode,expression,storage,best_before_date,use_soon,lot_id,unit,recipe_id,created_at FROM inventory_events WHERE workspace_id=? ORDER BY created_at,event_id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var event Event
		var amount, mode, created string
		if err := rows.Scan(&event.ID, &event.Kind, &event.ItemID, &event.BatchID, &amount, &mode, &event.Expression, &event.Storage, &event.BestBeforeDate, &event.UseSoon, &event.LotID, &event.Unit, &event.RecipeID, &created); err != nil {
			return nil, err
		}
		var parseErr error
		event.Amount, parseErr = parseAmount(amount)
		event.AmountMode = AmountMode(mode)
		if parseErr != nil {
			return nil, parseErr
		}
		event.CreatedAt, parseErr = time.Parse(time.RFC3339Nano, created)
		if parseErr != nil {
			return nil, parseErr
		}
		out = append(out, event)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) AppendStockDraft(ctx context.Context, workspaceID string, event Event, base StockDraftBase) error {
	if event.Kind != Assertion || event.LotID == "" {
		return errors.New("a stock draft must assert evidence for a lot")
	}
	if err := r.ensureEvidenceColumns(ctx); err != nil {
		return err
	}
	if _, nested := r.db.(*sql.Tx); nested {
		return r.appendReviewedStock(ctx, workspaceID, event, base)
	}
	db, ok := r.db.(database.SQLTxExecutor)
	if !ok {
		return errors.New("stock draft confirmation requires transaction support")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Take the SQLite writer lock before checking the current lot evidence.
	if _, err := tx.ExecContext(ctx, `UPDATE inventory_events SET event_id=event_id WHERE workspace_id=? AND event_id=?`, workspaceID, event.ID); err != nil {
		return err
	}
	if err := (&sqliteRepository{db: tx}).appendReviewedStock(ctx, workspaceID, event, base); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *sqliteRepository) appendReviewedStock(ctx context.Context, workspaceID string, event Event, base StockDraftBase) error {
	events, err := r.listEvents(ctx, workspaceID)
	if err != nil {
		return err
	}
	latest := map[string]Event{}
	for _, recorded := range events {
		if recorded.ID == event.ID {
			// Append compares the immutable payload when this ID already exists.
			return r.appendEvent(ctx, workspaceID, event)
		}
		if recorded.ItemID == "" {
			continue
		}
		lot := recorded.LotID
		if lot == "" {
			lot = recorded.ID
		}
		current, found := latest[lot]
		if !found || stockEvidenceFollows(recorded, current) {
			latest[lot] = recorded
		}
	}
	current := latest[event.LotID]
	if current.ID != base.LatestEventID {
		return ErrStockDraftStale
	}
	if base.LatestEventID != "" {
		if current.ItemID != event.ItemID || current.Kind == PurchaseReversal {
			return ErrStockDraftStale
		}
	} else {
		matching := make([]string, 0, len(base.MatchingEventIDs))
		for _, recorded := range latest {
			if strings.ToLower(recorded.ItemID) == strings.ToLower(event.ItemID) {
				matching = append(matching, recorded.ID)
			}
		}
		sort.Strings(matching)
		expected := slices.Clone(base.MatchingEventIDs)
		sort.Strings(expected)
		if !slices.Equal(matching, expected) {
			return ErrStockDraftStale
		}
	}
	return r.appendEvent(ctx, workspaceID, event)
}

func stockEvidenceFollows(next, current Event) bool {
	if (next.Kind == PurchaseReversal) != (current.Kind == PurchaseReversal) {
		return next.Kind == PurchaseReversal
	}
	return next.CreatedAt.After(current.CreatedAt) || next.CreatedAt.Equal(current.CreatedAt) && next.ID >= current.ID
}

// ensureEvidenceColumns upgrades databases created before amount mode evidence
// was added. Legacy numeric rows retain the exact default and empty expression.
func (r *sqliteRepository) ensureEvidenceColumns(ctx context.Context) error {
	rows, err := r.db.QueryContext(ctx, `PRAGMA table_info(inventory_events)`)
	if err != nil {
		return err
	}
	columns := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notnull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if !columns["amount_mode"] {
		if _, err := r.db.ExecContext(ctx, `ALTER TABLE inventory_events ADD COLUMN amount_mode TEXT NOT NULL DEFAULT 'exact'`); err != nil {
			return err
		}
	}
	if !columns["expression"] {
		if _, err := r.db.ExecContext(ctx, `ALTER TABLE inventory_events ADD COLUMN expression TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	for name, definition := range map[string]string{"storage": "TEXT NOT NULL DEFAULT ''", "best_before_date": "TEXT NOT NULL DEFAULT ''", "use_soon": "INTEGER NOT NULL DEFAULT 0", "lot_id": "TEXT NOT NULL DEFAULT ''"} {
		if !columns[name] {
			if _, err := r.db.ExecContext(ctx, `ALTER TABLE inventory_events ADD COLUMN `+name+` `+definition); err != nil {
				return err
			}
		}
	}
	return nil
}

// Batch balance and ledger changes commit together. The first statement in
// an owned transaction acquires SQLite's writer lock before any balance reads.
func (r *sqliteRepository) withBatchTx(ctx context.Context, workspaceID, batchID string, change func(*sqliteRepository) (Batch, error)) (Batch, error) {
	if err := r.ensureEvidenceColumns(ctx); err != nil {
		return Batch{}, err
	}
	if _, nested := r.db.(*sql.Tx); nested {
		return change(r)
	}
	db, ok := r.db.(database.SQLTxExecutor)
	if !ok {
		return Batch{}, errors.New("batch updates require transaction support")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Batch{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE inventory_batches SET available_amount=available_amount WHERE workspace_id=? AND batch_id=?`, workspaceID, batchID); err != nil {
		return Batch{}, err
	}
	batch, err := change(&sqliteRepository{db: tx})
	if err != nil {
		return Batch{}, err
	}
	return batch, tx.Commit()
}

func (r *sqliteRepository) PrepareBatch(ctx context.Context, workspaceID, eventID, batchID, recipeID string, recipeRevision int64, yield decimalx.Decimal, unit string, requirements []Event) (Batch, error) {
	return r.withBatchTx(ctx, workspaceID, batchID, func(tx *sqliteRepository) (Batch, error) {
		return tx.prepareBatch(ctx, workspaceID, eventID, batchID, recipeID, recipeRevision, yield, unit, requirements)
	})
}

func (r *sqliteRepository) prepareBatch(ctx context.Context, workspaceID, eventID, batchID, recipeID string, recipeRevision int64, yield decimalx.Decimal, unit string, requirements []Event) (Batch, error) {
	if workspaceID == "" || eventID == "" || batchID == "" || !isPositive(yield) || unit == "" {
		return Batch{}, errors.New("preparation requires workspace, event, batch, known yield, and unit")
	}
	if existing, err := r.batch(ctx, workspaceID, batchID); err == nil {
		if existing.RecipeID != recipeID || existing.RecipeRevision != recipeRevision || existing.Unit != unit {
			return Batch{}, errors.New("batch ID already refers to another recipe or serving unit")
		}
		return existing, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Batch{}, err
	}
	for _, requirement := range requirements {
		requirement.BatchID = batchID
		if requirement.Kind == "" {
			requirement.Kind = Preparation
		}
		if requirement.ID == "" {
			requirement.ID = eventID + ":" + requirement.ItemID
		}
		if err := r.appendEvent(ctx, workspaceID, requirement); err != nil {
			return Batch{}, err
		}
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO inventory_batches(workspace_id,batch_id,recipe_id,recipe_revision,yield_amount,available_amount,unit) VALUES(?,?,?,?,?,?,?)`, workspaceID, batchID, recipeID, recipeRevision, yield.String(), yield.String(), unit)
	if err != nil {
		return Batch{}, err
	}
	return Batch{ID: batchID, RecipeID: recipeID, RecipeRevision: recipeRevision, Yield: yield, Available: yield, Unit: unit}, nil
}

func (r *sqliteRepository) ListBatches(ctx context.Context, workspaceID string) ([]Batch, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT batch_id,recipe_id,recipe_revision,yield_amount,available_amount,unit FROM inventory_batches WHERE workspace_id=? ORDER BY batch_id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Batch, 0)
	for rows.Next() {
		var b Batch
		var yield, available string
		if err := rows.Scan(&b.ID, &b.RecipeID, &b.RecipeRevision, &yield, &available, &b.Unit); err != nil {
			return nil, err
		}
		var err error
		b.Yield, err = decimalx.Parse(yield)
		if err != nil {
			return nil, err
		}
		b.Available, err = decimalx.Parse(available)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) CorrectBatchYield(ctx context.Context, workspaceID, eventID, batchID string, yield decimalx.Decimal, unit string) (Batch, error) {
	return r.withBatchTx(ctx, workspaceID, batchID, func(tx *sqliteRepository) (Batch, error) {
		return tx.correctBatchYield(ctx, workspaceID, eventID, batchID, yield, unit)
	})
}

func (r *sqliteRepository) correctBatchYield(ctx context.Context, workspaceID, eventID, batchID string, yield decimalx.Decimal, unit string) (Batch, error) {
	if workspaceID == "" || eventID == "" || batchID == "" || !isPositive(yield) || unit == "" {
		return Batch{}, errors.New("yield correction requires workspace, event, batch, known yield, and unit")
	}
	if existing, err := r.findEvent(ctx, workspaceID, eventID); err == nil {
		if existing.Kind != YieldCorrection || existing.BatchID != batchID || existing.Amount.String() != yield.String() || existing.Unit != unit {
			return Batch{}, fmt.Errorf("idempotency key %q reused with different correction", eventID)
		}
		return r.batch(ctx, workspaceID, batchID)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Batch{}, err
	}
	batch, err := r.batch(ctx, workspaceID, batchID)
	if err != nil {
		return Batch{}, err
	}
	if batch.Unit != unit {
		return Batch{}, errors.New("corrected yield unit does not match batch")
	}
	consumed, _ := decimalx.Sub(batch.Yield, batch.Available)
	if comparison, _ := decimalx.Compare(yield, consumed); comparison < 0 {
		return Batch{}, errors.New("corrected yield is below portions already consumed")
	}
	available, _ := decimalx.Sub(yield, consumed)
	if _, err = r.db.ExecContext(ctx, `UPDATE inventory_batches SET yield_amount=?,available_amount=? WHERE workspace_id=? AND batch_id=?`, yield.String(), available.String(), workspaceID, batchID); err != nil {
		return Batch{}, err
	}
	event := Event{ID: eventID, Kind: YieldCorrection, BatchID: batchID, Amount: yield, Unit: unit, RecipeID: batch.RecipeID, CreatedAt: time.Now().UTC()}
	if err = r.appendEvent(ctx, workspaceID, event); err != nil {
		return Batch{}, err
	}
	batch.Yield = yield
	batch.Available = available
	return batch, nil
}

func (r *sqliteRepository) ConsumeBatchPortion(ctx context.Context, workspaceID, eventID, batchID string, amount decimalx.Decimal, unit, recipeID string, undo bool) (Batch, error) {
	return r.withBatchTx(ctx, workspaceID, batchID, func(tx *sqliteRepository) (Batch, error) {
		return tx.consumeBatchPortion(ctx, workspaceID, eventID, batchID, amount, unit, recipeID, undo)
	})
}

func (r *sqliteRepository) consumeBatchPortion(ctx context.Context, workspaceID, eventID, batchID string, amount decimalx.Decimal, unit, recipeID string, undo bool) (Batch, error) {
	if eventID == "" || batchID == "" || !isPositive(amount) || unit == "" {
		return Batch{}, errors.New("batch portion requires event, batch, known amount, and unit")
	}
	kind := BatchPortion
	if undo {
		kind = PortionUndo
	}
	if existing, err := r.findEvent(ctx, workspaceID, eventID); err == nil {
		if existing.Kind != kind || existing.BatchID != batchID || existing.Amount.String() != amount.String() || existing.Unit != unit || (recipeID != "" && existing.RecipeID != recipeID) {
			return Batch{}, fmt.Errorf("idempotency key %q reused with different payload", eventID)
		}
		return r.batch(ctx, workspaceID, batchID)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Batch{}, err
	}
	batch, err := r.batch(ctx, workspaceID, batchID)
	if err != nil {
		return Batch{}, err
	}
	if batch.Unit != unit {
		return Batch{}, errors.New("batch portion unit does not match batch")
	}
	if recipeID != "" && recipeID != batch.RecipeID {
		return Batch{}, errors.New("batch portion recipe does not match batch")
	}
	if !undo {
		comparison, _ := decimalx.Compare(amount, batch.Available)
		if comparison > 0 {
			return Batch{}, errors.New("batch portion exceeds available yield")
		}
		batch.Available, _ = decimalx.Sub(batch.Available, amount)
	} else {
		batch.Available, _ = decimalx.Add(batch.Available, amount)
		if comparison, _ := decimalx.Compare(batch.Available, batch.Yield); comparison > 0 {
			return Batch{}, errors.New("undo exceeds portions previously taken from batch")
		}
	}
	if _, err = r.db.ExecContext(ctx, `UPDATE inventory_batches SET available_amount=? WHERE workspace_id=? AND batch_id=?`, batch.Available.String(), workspaceID, batchID); err != nil {
		return Batch{}, err
	}
	if err = r.appendEvent(ctx, workspaceID, Event{ID: eventID, Kind: kind, BatchID: batchID, Amount: amount, Unit: unit, RecipeID: batch.RecipeID, CreatedAt: time.Now().UTC()}); err != nil {
		return Batch{}, err
	}
	return batch, nil
}

func (r *sqliteRepository) batch(ctx context.Context, workspaceID, batchID string) (Batch, error) {
	var out Batch
	var yield, available string
	err := r.db.QueryRowContext(ctx, `SELECT recipe_id,recipe_revision,yield_amount,available_amount,unit FROM inventory_batches WHERE workspace_id=? AND batch_id=?`, workspaceID, batchID).Scan(&out.RecipeID, &out.RecipeRevision, &yield, &available, &out.Unit)
	if err != nil {
		return Batch{}, fmt.Errorf("batch %q: %w", batchID, err)
	}
	out.ID = batchID
	out.Yield, err = decimalx.Parse(yield)
	if err != nil {
		return Batch{}, err
	}
	out.Available, err = decimalx.Parse(available)
	return out, err
}

func (r *sqliteRepository) findEvent(ctx context.Context, workspaceID, eventID string) (Event, error) {
	var event Event
	var amount, mode, created string
	err := r.db.QueryRowContext(ctx, `SELECT kind,item_id,batch_id,amount,amount_mode,expression,storage,best_before_date,use_soon,lot_id,unit,recipe_id,created_at FROM inventory_events WHERE workspace_id=? AND event_id=?`, workspaceID, eventID).Scan(&event.Kind, &event.ItemID, &event.BatchID, &amount, &mode, &event.Expression, &event.Storage, &event.BestBeforeDate, &event.UseSoon, &event.LotID, &event.Unit, &event.RecipeID, &created)
	if err != nil {
		return Event{}, err
	}
	event.ID = eventID
	event.Amount, err = decimalx.Parse(amount)
	event.AmountMode = AmountMode(mode)
	if err != nil {
		return Event{}, err
	}
	event.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	return event, err
}

func isPositive(amount decimalx.Decimal) bool {
	comparison, err := decimalx.Compare(amount, decimalx.KnownInt(0))
	return err == nil && comparison > 0
}

func validateEvent(event Event) error {
	if event.Storage != "" && event.Storage != "fridge" && event.Storage != "freezer" && event.Storage != "pantry" {
		return errors.New("unsupported inventory storage")
	}
	if event.BestBeforeDate != "" {
		parsed, err := time.Parse("2006-01-02", event.BestBeforeDate)
		if err != nil || parsed.Format("2006-01-02") != event.BestBeforeDate {
			return errors.New("best-before date must be YYYY-MM-DD")
		}
	}
	if event.AmountMode == "" {
		event.AmountMode = AmountExact
	}
	if event.ID == "" {
		return errors.New("event requires id")
	}
	if event.AmountMode == AmountQualitative || event.AmountMode == AmountOut || event.AmountMode == AmountUnknown {
		if event.Kind != Assertion || event.ItemID == "" || !event.Amount.IsUnknown() || (event.AmountMode == AmountQualitative && strings.TrimSpace(event.Expression) == "") {
			return errors.New("non-numeric stock assertion requires an item, original expression when qualitative, and no numeric amount")
		}
		return nil
	}
	if event.AmountMode != AmountExact && event.AmountMode != AmountEstimated {
		return errors.New("unsupported inventory amount mode")
	}
	if event.Amount.IsUnknown() || event.Amount.IsZero() || event.Unit == "" {
		return errors.New("event requires id, known non-zero amount, and unit")
	}
	return nil
}

func parseAmount(value string) (decimalx.Decimal, error) { return decimalx.Parse(value) }

func (r *sqliteRepository) StageReceiptProposal(ctx context.Context, workspaceID string, proposal ReceiptProposal) (ReceiptProposal, error) {
	if workspaceID == "" || proposal.SourceID == "" || proposal.TransactionID == "" || proposal.ItemID == "" || proposal.Amount.IsUnknown() || proposal.Amount.IsZero() || proposal.Unit == "" {
		return ReceiptProposal{}, errors.New("receipt proposal requires workspace, source, transaction, item, known amount, and unit")
	}
	proposal.LineKey = strings.TrimSpace(proposal.LineKey)
	if proposal.LineKey == "" {
		proposal.LineKey = normalizeReceiptLine(proposal)
	}
	proposal.ID = receiptProposalID(proposal.SourceID, proposal.TransactionID, proposal.LineKey)
	proposal.EventID = "receipt-purchase:" + proposal.ID
	proposal.Status = ReceiptProposalPending
	if proposal.CreatedAt.IsZero() {
		proposal.CreatedAt = time.Now().UTC()
	}
	err := r.insertReceiptProposal(ctx, workspaceID, proposal)
	if err != nil {
		existing, readErr := r.receiptProposal(ctx, workspaceID, proposal.ID)
		if readErr != nil {
			return ReceiptProposal{}, err
		}
		if existing.SourceID != proposal.SourceID || existing.TransactionID != proposal.TransactionID || existing.LineKey != proposal.LineKey || existing.Description != proposal.Description || existing.ItemID != proposal.ItemID || existing.Amount.String() != proposal.Amount.String() || existing.Unit != proposal.Unit || existing.Price != proposal.Price {
			return ReceiptProposal{}, fmt.Errorf("receipt proposal idempotency key %q reused with different payload", proposal.ID)
		}
		return existing, nil
	}
	return proposal, nil
}

func (r *sqliteRepository) insertReceiptProposal(ctx context.Context, workspaceID string, proposal ReceiptProposal) error {
	appliedAt := ""
	if !proposal.AppliedAt.IsZero() {
		appliedAt = proposal.AppliedAt.UTC().Format(time.RFC3339Nano)
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO inventory_receipt_proposals(workspace_id,proposal_id,source_id,transaction_id,line_key,description,item_id,amount,unit,price,status,event_id,created_at,applied_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, workspaceID, proposal.ID, proposal.SourceID, proposal.TransactionID, proposal.LineKey, proposal.Description, proposal.ItemID, proposal.Amount.String(), proposal.Unit, proposal.Price, proposal.Status, proposal.EventID, proposal.CreatedAt.UTC().Format(time.RFC3339Nano), appliedAt)
	return err
}

func (r *sqliteRepository) ListReceiptProposals(ctx context.Context, workspaceID string) ([]ReceiptProposal, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT proposal_id,source_id,transaction_id,line_key,description,item_id,amount,unit,price,status,event_id,created_at,applied_at FROM inventory_receipt_proposals WHERE workspace_id=? ORDER BY created_at,proposal_id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReceiptProposal
	for rows.Next() {
		proposal, err := scanReceiptProposal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, proposal)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) ApplyReceiptProposal(ctx context.Context, workspaceID, proposalID string) (ReceiptProposal, error) {
	proposal, err := r.receiptProposal(ctx, workspaceID, proposalID)
	if err != nil {
		return ReceiptProposal{}, err
	}
	if proposal.Status == ReceiptProposalApplied {
		return proposal, nil
	}
	if err := r.Append(ctx, workspaceID, Event{ID: proposal.EventID, Kind: Purchase, ItemID: proposal.ItemID, Amount: proposal.Amount, Unit: proposal.Unit, CreatedAt: time.Now().UTC()}); err != nil {
		return ReceiptProposal{}, err
	}
	proposal.Status = ReceiptProposalApplied
	proposal.AppliedAt = time.Now().UTC()
	if _, err := r.db.ExecContext(ctx, `UPDATE inventory_receipt_proposals SET status=?,applied_at=? WHERE workspace_id=? AND proposal_id=? AND status=?`, proposal.Status, proposal.AppliedAt.Format(time.RFC3339Nano), workspaceID, proposalID, ReceiptProposalPending); err != nil {
		// The event is already durable. A retry will observe the idempotent event.
		return ReceiptProposal{}, err
	}
	return proposal, nil
}

type rowScanner interface{ Scan(...any) error }

func (r *sqliteRepository) receiptProposal(ctx context.Context, workspaceID, proposalID string) (ReceiptProposal, error) {
	row := r.db.QueryRowContext(ctx, `SELECT proposal_id,source_id,transaction_id,line_key,description,item_id,amount,unit,price,status,event_id,created_at,applied_at FROM inventory_receipt_proposals WHERE workspace_id=? AND proposal_id=?`, workspaceID, proposalID)
	return scanReceiptProposal(row)
}

func scanReceiptProposal(row rowScanner) (ReceiptProposal, error) {
	var proposal ReceiptProposal
	var amount, status, created, applied string
	if err := row.Scan(&proposal.ID, &proposal.SourceID, &proposal.TransactionID, &proposal.LineKey, &proposal.Description, &proposal.ItemID, &amount, &proposal.Unit, &proposal.Price, &status, &proposal.EventID, &created, &applied); err != nil {
		return ReceiptProposal{}, err
	}
	var err error
	proposal.Amount, err = decimalx.Parse(amount)
	if err != nil {
		return ReceiptProposal{}, err
	}
	proposal.Status = ReceiptProposalStatus(status)
	proposal.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return ReceiptProposal{}, err
	}
	if applied != "" {
		proposal.AppliedAt, err = time.Parse(time.RFC3339Nano, applied)
		if err != nil {
			return ReceiptProposal{}, err
		}
	}
	return proposal, nil
}

func normalizeReceiptLine(proposal ReceiptProposal) string {
	return strings.Join([]string{strings.ToLower(strings.TrimSpace(proposal.ItemID)), strings.ToLower(strings.TrimSpace(proposal.Description)), proposal.Amount.String(), strings.ToLower(strings.TrimSpace(proposal.Unit)), strings.TrimSpace(proposal.Price)}, "\x1f")
}

func receiptProposalID(sourceID, transactionID, lineKey string) string {
	h := sha256.Sum256([]byte(strings.Join([]string{sourceID, transactionID, lineKey}, "|")))
	return hex.EncodeToString(h[:])
}

func modeOrExact(mode AmountMode) AmountMode {
	if mode == "" {
		return AmountExact
	}
	return mode
}
