package inventory

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/units"
)

var ErrPreparationReviewStale = errors.New("stock or the saved plan changed; review the batch again")

type PreparationInput struct {
	EventID, BatchID, RecipeID string
	RecipeRevision             int64
	Yield                      decimalx.Decimal
	Unit                       string
	Requirements               []Event
}

type PreparationReviewRepository interface {
	PreviewBatchPreparation(context.Context, string, PreparationInput) (PreparationPreview, error)
	ConfirmBatchPreparation(context.Context, string, PreparationInput, string) (Batch, error)
}

type PreparationPreview struct {
	ReviewToken     string
	StockChanges    []PreparationStockChange
	Coverage        *planning.PreparedCoverage
	RecipeName      string
	AlreadyRecorded bool
}

type PreparationStockChange struct {
	ItemID string
	Unit   string
	Before decimalx.Decimal
	Used   decimalx.Decimal
	After  decimalx.Decimal
}

func (r *sqliteRepository) PreviewBatchPreparation(ctx context.Context, workspaceID string, input PreparationInput) (PreparationPreview, error) {
	batch, raw, err := input.normalize(workspaceID)
	if err != nil {
		return PreparationPreview{}, err
	}
	db, ok := r.db.(database.SQLTxExecutor)
	if !ok {
		return PreparationPreview{}, errors.New("batch preview requires transaction support")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return PreparationPreview{}, err
	}
	defer tx.Rollback()
	read := &sqliteRepository{db: tx}
	existing, replay, err := read.existingPreparation(ctx, workspaceID, input.EventID, batch, raw)
	if err != nil {
		return PreparationPreview{}, err
	}
	if replay {
		batch = existing
	}
	return read.projectBatchPreparation(ctx, workspaceID, input.EventID, batch, raw, replay)
}

func (r *sqliteRepository) projectBatchPreparation(ctx context.Context, workspaceID, eventID string, batch Batch, raw []Event, replay bool) (PreparationPreview, error) {
	events, err := r.listEvents(ctx, workspaceID)
	if err != nil {
		return PreparationPreview{}, err
	}
	preview := PreparationPreview{AlreadyRecorded: replay}
	evidence := preparationEvidence{WorkspaceID: workspaceID, EventID: eventID, Batch: batch}
	if !replay {
		evidence.Requirements = slices.Clone(raw)
		for i := range evidence.Requirements {
			evidence.Requirements[i].CreatedAt = time.Time{}
		}
		preview.StockChanges, evidence.StockEvents = projectPreparationStock(raw, events)
	}
	if source, linked := plannedBatchSource(batch.ID); linked {
		tx, ok := r.db.(*sql.Tx)
		if !ok {
			return PreparationPreview{}, errors.New("planned batch preview requires transaction support")
		}
		_, rawPlan, err := planning.ReadPlanTx(ctx, tx, workspaceID)
		if err != nil {
			return PreparationPreview{}, err
		}
		if rawPlan != "" {
			if err := r.projectPreparationCoverage(ctx, workspaceID, &preview, &evidence, source, rawPlan, events); err != nil {
				return PreparationPreview{}, err
			}
		}
	}
	encoded, err := json.Marshal(evidence)
	if err != nil {
		return PreparationPreview{}, err
	}
	digest := sha256.Sum256(encoded)
	preview.ReviewToken = hex.EncodeToString(digest[:])
	return preview, nil
}

type preparationEvidence struct {
	WorkspaceID, EventID string
	Batch                Batch
	Requirements         []Event
	StockEvents          []Event
	Meals                []planning.Occurrence
	Batches              []planning.PreparedBatch
	Portions             []planning.PreparedPortionEvent
}

func (r *sqliteRepository) projectPreparationCoverage(ctx context.Context, workspaceID string, preview *PreparationPreview, evidence *preparationEvidence, source planning.MealSlotKey, rawPlan string, events []Event) error {
	var draft planning.Draft
	if err := json.Unmarshal([]byte(rawPlan), &draft); err != nil {
		return err
	}
	for _, meal := range draft.Occurrences {
		if meal.Key() == source || meal.LeftoverSource() == source {
			evidence.Meals = append(evidence.Meals, meal)
		}
	}
	if len(evidence.Meals) == 0 {
		return nil
	}
	batch := evidence.Batch
	recipe := planning.RecipeVersion{ID: batch.RecipeID, Revision: batch.RecipeRevision}
	batches, err := r.ListBatches(ctx, workspaceID)
	if err != nil {
		return err
	}
	measured, portions := PreparedPlanningInputs(batches, events)
	batchIDs := make(map[string]bool)
	for _, existing := range measured {
		if existing.Source == source && existing.Recipe == recipe {
			evidence.Batches = append(evidence.Batches, existing)
			batchIDs[existing.ID] = true
		}
	}
	for _, portion := range portions {
		if batchIDs[portion.BatchID] {
			evidence.Portions = append(evidence.Portions, portion)
		}
	}
	candidate := slices.Clone(evidence.Batches)
	if !preview.AlreadyRecorded {
		candidate = append(candidate, planning.PreparedBatch{
			ID: batch.ID, Source: source, Recipe: recipe, Unit: batch.Unit, Yield: batch.Yield, Available: batch.Available,
		})
	}
	for _, group := range planning.ProjectPreparedCoverage(evidence.Meals, candidate, evidence.Portions) {
		if group.Source == source && group.Recipe == recipe && slices.Contains(group.BatchIDs, batch.ID) {
			preview.Coverage = &group
			for _, meal := range evidence.Meals {
				if meal.Key() == source {
					preview.RecipeName = meal.RecipeName
					break
				}
			}
			break
		}
	}
	return nil
}

func projectPreparationStock(raw, events []Event) ([]PreparationStockChange, []Event) {
	var changes []PreparationStockChange
	items := make(map[string]bool)
	for _, req := range raw {
		items[req.ItemID] = true
		index := slices.IndexFunc(changes, func(row PreparationStockChange) bool {
			return row.ItemID == req.ItemID && !units.ConvertDecimal(req.Amount, req.Unit, row.Unit).IsUnknown()
		})
		if index < 0 {
			changes = append(changes, PreparationStockChange{ItemID: req.ItemID, Unit: req.Unit, Used: req.Amount})
			continue
		}
		row := &changes[index]
		amount := units.ConvertDecimal(req.Amount, req.Unit, row.Unit)
		row.Used, _ = decimalx.Add(row.Used, amount)
	}
	stock, unknown, evidence := preparationStock(events, items, false)
	for i := range changes {
		row := &changes[i]
		if !unknown[row.ItemID] {
			row.Before = knownPreparationStock(stock[row.ItemID], row.Unit)
		}
	}
	for _, req := range raw {
		delta, _ := req.StockDelta()
		addPreparationStock(stock, req.ItemID, req.Unit, delta)
	}
	for i := range changes {
		row := &changes[i]
		if !row.Before.IsUnknown() {
			row.After = knownPreparationStock(stock[row.ItemID], row.Unit)
		}
	}
	return changes, evidence
}

// ExactRawStock uses the same lot and movement semantics as preparation.
// An estimated lot, unresolved quantity or incompatible nonzero unit prevents an exact total.
func ExactRawStock(events []Event, item, unit string) decimalx.Decimal {
	stock, unknown, _ := preparationStock(events, map[string]bool{item: true}, true)
	if unknown[item] {
		return decimalx.Unknown
	}
	return knownPreparationStock(stock[item], unit)
}

func preparationStock(events []Event, items map[string]bool, exact bool) (map[string]map[string]decimalx.Decimal, map[string]bool, []Event) {
	stock := make(map[string]map[string]decimalx.Decimal)
	unknown := make(map[string]bool)
	var evidence []Event
	lots := make(map[string]Event)
	for _, event := range events {
		_, contributes := event.StockDelta()
		if !contributes || !items[event.ItemID] {
			continue
		}
		evidence = append(evidence, event)
		if lot, ok := preparationEvidenceLot(event); ok {
			if current, exists := lots[lot]; !exists || stockEvidenceFollows(event, current) {
				lots[lot] = event
			}
		}
	}
	for _, event := range evidence {
		delta, _ := event.StockDelta()
		if lot, ok := preparationEvidenceLot(event); ok {
			if lots[lot].ID != event.ID {
				continue
			}
			if event.Kind == PurchaseReversal || event.AmountMode == AmountOut {
				delta = decimalx.KnownInt(0)
			}
		}
		if delta.IsUnknown() || exact && event.AmountMode == AmountEstimated {
			unknown[event.ItemID] = true
			continue
		}
		addPreparationStock(stock, event.ItemID, event.Unit, delta)
	}
	return stock, unknown, evidence
}

// Acquisitions and assertions describe the evidence for individual lots.
// Prepared use, waste, and corrections are separate signed stock movements.
func preparationEvidenceLot(event Event) (string, bool) {
	switch event.Kind {
	case Assertion, Purchase:
		if event.LotID == "" {
			return event.ID, true
		}
		return event.LotID, true
	case PurchaseReversal:
		// Older reversals without a lot ID can only be replayed as a debit.
		return event.LotID, event.LotID != ""
	default:
		return "", false
	}
}

func addPreparationStock(stock map[string]map[string]decimalx.Decimal, item, unit string, delta decimalx.Decimal) {
	balances := stock[item]
	if balances == nil {
		balances = make(map[string]decimalx.Decimal)
		stock[item] = balances
	}
	unit = strings.ToLower(strings.TrimSpace(unit))
	total, exists := balances[unit]
	if !exists {
		total = decimalx.KnownInt(0)
	}
	balances[unit], _ = decimalx.Add(total, delta)
}

func knownPreparationStock(balances map[string]decimalx.Decimal, targetUnit string) decimalx.Decimal {
	var sum decimalx.Decimal
	for unit, balance := range balances {
		converted := units.ConvertDecimal(balance, unit, targetUnit)
		if converted.IsUnknown() {
			if !balance.IsZero() {
				return decimalx.Unknown
			}
			continue
		}
		if sum.IsUnknown() {
			sum = converted
		} else {
			sum, _ = decimalx.Add(sum, converted)
		}
	}
	return sum
}
