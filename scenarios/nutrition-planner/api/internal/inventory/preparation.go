package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"nutrition-planner/internal/decimalx"
)

func (r *sqliteRepository) PrepareBatch(ctx context.Context, workspaceID, eventID, batchID, recipeID string, recipeRevision int64, yield decimalx.Decimal, unit string, requirements []Event) (Batch, error) {
	return r.ConfirmBatchPreparation(ctx, workspaceID, PreparationInput{
		EventID: eventID, BatchID: batchID, RecipeID: recipeID, RecipeRevision: recipeRevision,
		Yield: yield, Unit: unit, Requirements: requirements,
	}, "")
}

func (r *sqliteRepository) ConfirmBatchPreparation(ctx context.Context, workspaceID string, input PreparationInput, reviewToken string) (Batch, error) {
	batch, raw, err := input.normalize(workspaceID)
	if err != nil {
		return Batch{}, err
	}
	return r.withBatchTx(ctx, workspaceID, batch.ID, func(tx *sqliteRepository) (Batch, error) {
		return tx.prepareBatch(ctx, workspaceID, input.EventID, batch, raw, input.UnmeasuredRawCount, reviewToken)
	})
}

func (input PreparationInput) normalize(workspaceID string) (Batch, []Event, error) {
	batch := Batch{ID: input.BatchID, RecipeID: input.RecipeID, RecipeRevision: input.RecipeRevision, Yield: input.Yield, Available: input.Yield, Unit: strings.TrimSpace(input.Unit)}
	if input.UnmeasuredRawCount < 0 || input.UnmeasuredRawCount > 10000 {
		return Batch{}, nil, errors.New("invalid unmeasured ingredient count")
	}
	if workspaceID == "" || strings.TrimSpace(input.EventID) == "" {
		return Batch{}, nil, errors.New("preparation requires a workspace and event ID")
	}
	if err := ValidateSnapshotBatch(batch); err != nil {
		return Batch{}, nil, err
	}
	raw, err := normalizePreparation(input.EventID, input.BatchID, input.Requirements)
	return batch, raw, err
}

func normalizePreparation(eventID, batchID string, requirements []Event) ([]Event, error) {
	type pendingRequirement struct {
		event Event
		key   string
	}
	var pending []pendingRequirement
	used := make(map[string]bool, len(requirements))
	for _, raw := range requirements {
		if raw.Kind != "" && raw.Kind != Preparation {
			return nil, errors.New("batch raw use requires preparation events")
		}
		if raw.BatchID != "" && raw.BatchID != batchID {
			return nil, errors.New("raw use refers to a different batch")
		}
		raw.Kind, raw.BatchID = Preparation, batchID
		raw.ItemID, raw.Unit = strings.TrimSpace(raw.ItemID), strings.TrimSpace(raw.Unit)
		raw.AmountMode = modeOrExact(raw.AmountMode)
		if raw.ItemID == "" || !isPositive(raw.Amount) {
			return nil, errors.New("batch raw use requires an item and a positive measured amount")
		}
		if raw.ID != "" {
			if used[raw.ID] {
				return nil, fmt.Errorf("duplicate raw-use event %q", raw.ID)
			}
			used[raw.ID] = true
			pending = append(pending, pendingRequirement{event: raw})
			continue
		}
		// Decide the generated identity of repeated ingredients in payload
		// order. Timestamps do not change the meaning of an idempotent request.
		payload := raw
		payload.CreatedAt = time.Time{}
		key, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		pending = append(pending, pendingRequirement{event: raw, key: string(key)})
	}
	slices.SortFunc(pending, func(a, b pendingRequirement) int { return strings.Compare(a.key, b.key) })
	var normalized []Event
	nextSuffix := map[string]int{}
	for _, entry := range pending {
		raw := entry.event
		if raw.ID == "" {
			base := eventID + ":" + raw.ItemID
			raw.ID = base
			for used[raw.ID] {
				nextSuffix[base]++
				raw.ID = fmt.Sprintf("%s:%d", base, nextSuffix[base])
			}
			used[raw.ID] = true
		}
		if err := validateEvent(raw); err != nil {
			return nil, fmt.Errorf("raw use for %q: %w", raw.ItemID, err)
		}
		normalized = append(normalized, raw)
	}
	slices.SortFunc(normalized, func(a, b Event) int { return strings.Compare(a.ID, b.ID) })
	return normalized, nil
}

// An existing receipt precedes freshness checks so a lost confirmation response can
// be retried after the batch, its raw inventory, or the plan has changed.
func (r *sqliteRepository) existingPreparation(ctx context.Context, workspaceID, eventID string, batch Batch, raw []Event, unmeasured int32) (Batch, bool, error) {
	conflict := fmt.Errorf("preparation key %q reused with different batch details", eventID)
	receiptBatchID, receipt, err := scanPreparation(r.db.QueryRowContext(ctx, `SELECT batch_id,event_id,initial_yield,raw_event_ids FROM inventory_batch_preparations WHERE workspace_id=? AND event_id=?`, workspaceID, eventID))
	if err == nil {
		if receiptBatchID != batch.ID || receipt.InitialYield.String() != batch.Yield.String() || len(receipt.RawEventIDs) != len(raw) {
			return Batch{}, false, conflict
		}
		existing, err := r.batch(ctx, workspaceID, batch.ID)
		if err != nil {
			return Batch{}, false, err
		}
		if existing.RecipeID != batch.RecipeID || existing.RecipeRevision != batch.RecipeRevision || existing.Unit != batch.Unit ||
			(existing.Cost != nil && existing.Cost.Unmeasured != unmeasured) {
			return Batch{}, false, conflict
		}
		for i, req := range raw {
			if receipt.RawEventIDs[i] != req.ID {
				return Batch{}, false, conflict
			}
			stored, err := r.findEvent(ctx, workspaceID, req.ID)
			if err != nil {
				return Batch{}, false, err
			}
			if !sameEventPayload(stored, req) {
				return Batch{}, false, conflict
			}
		}
		return existing, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Batch{}, false, err
	}
	if _, err := r.batch(ctx, workspaceID, batch.ID); err == nil {
		// Legacy batches have no original operation identity or initial yield.
		return Batch{}, false, fmt.Errorf("batch %q already exists and has no matching preparation receipt", batch.ID)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Batch{}, false, err
	}
	for _, req := range raw {
		if _, err := r.findEvent(ctx, workspaceID, req.ID); err == nil {
			return Batch{}, false, fmt.Errorf("raw-use event %q is already recorded", req.ID)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return Batch{}, false, err
		}
	}
	return Batch{}, false, nil
}

func (r *sqliteRepository) prepareBatch(ctx context.Context, workspaceID, eventID string, batch Batch, raw []Event, unmeasured int32, reviewToken string) (Batch, error) {
	if existing, replay, err := r.existingPreparation(ctx, workspaceID, eventID, batch, raw, unmeasured); replay || err != nil {
		return existing, err
	}
	if reviewToken != "" {
		preview, err := r.projectBatchPreparation(ctx, workspaceID, eventID, batch, raw, unmeasured, false)
		if err != nil {
			return Batch{}, err
		}
		if preview.ReviewToken != reviewToken {
			return Batch{}, ErrPreparationReviewStale
		}
		batch.Cost = preview.Cost
	} else {
		events, err := r.listEvents(ctx, workspaceID)
		if err != nil {
			return Batch{}, err
		}
		_, stockEvents := projectPreparationStock(raw, events)
		batch.Cost, err = r.preparationCost(ctx, workspaceID, raw, stockEvents, unmeasured)
		if err != nil {
			return Batch{}, err
		}
	}
	receipt := PreparationReceipt{EventID: eventID, InitialYield: batch.Yield}
	for _, req := range raw {
		if err := r.appendEvent(ctx, workspaceID, req); err != nil {
			return Batch{}, err
		}
		receipt.RawEventIDs = append(receipt.RawEventIDs, req.ID)
	}
	batch.Preparation = &receipt
	if err := r.insertBatch(ctx, workspaceID, batch); err != nil {
		return Batch{}, err
	}
	batch.Preparation = nil
	return batch, nil
}

func (r *sqliteRepository) insertBatch(ctx context.Context, workspaceID string, batch Batch) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO inventory_batches(workspace_id,batch_id,recipe_id,recipe_revision,yield_amount,available_amount,unit) VALUES(?,?,?,?,?,?,?)`, workspaceID, batch.ID, batch.RecipeID, batch.RecipeRevision, batch.Yield.String(), batch.Available.String(), batch.Unit)
	if err != nil || batch.Preparation == nil {
		return err
	}
	receipt := batch.Preparation
	rawIDs, err := json.Marshal(receipt.RawEventIDs)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO inventory_batch_preparations(workspace_id,batch_id,event_id,initial_yield,raw_event_ids) VALUES(?,?,?,?,?)`, workspaceID, batch.ID, receipt.EventID, receipt.InitialYield.String(), string(rawIDs))
	if err != nil || batch.Cost == nil {
		return err
	}
	snapshot, err := json.Marshal(batch.Cost)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO inventory_preparation_costs(workspace_id,batch_id,snapshot) VALUES(?,?,?)`, workspaceID, batch.ID, string(snapshot))
	return err
}

func scanPreparation(row interface{ Scan(...any) error }) (string, PreparationReceipt, error) {
	var batchID, yield, rawIDs string
	var receipt PreparationReceipt
	if err := row.Scan(&batchID, &receipt.EventID, &yield, &rawIDs); err != nil {
		return "", PreparationReceipt{}, err
	}
	var err error
	receipt.InitialYield, err = decimalx.Parse(yield)
	if err != nil {
		return "", PreparationReceipt{}, err
	}
	if err := json.Unmarshal([]byte(rawIDs), &receipt.RawEventIDs); err != nil {
		return "", PreparationReceipt{}, err
	}
	return batchID, receipt, nil
}
