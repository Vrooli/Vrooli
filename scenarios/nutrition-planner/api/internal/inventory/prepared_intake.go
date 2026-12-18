package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/vrooli/api-core/database"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
)

const preparedIntakePrefix = "prepared-intake:"

var (
	ErrPreparedIntakeInvalid     = errors.New("prepared intake requires a saved meal, batch, operation ID and positive quantity")
	ErrPreparedIntakeConflict    = errors.New("the prepared intake operation ID is already used for a different event")
	ErrPreparedIntakeStale       = errors.New("the saved meal changed; refresh the plan before recording intake")
	ErrPreparedIntakeUnavailable = errors.New("the selected batch has no available measured portion for this meal")
	ErrPreparedIntakeReversed    = errors.New("this prepared intake has already been undone")
	ErrPreparedIntakeNotFound    = errors.New("the prepared intake to undo was not found")
)

type PreparedIntake struct {
	Date           string           `json:"date"`
	SlotName       string           `json:"slotName"`
	RecipeRevision int64            `json:"recipeRevision"`
	CorrectionOf   string           `json:"correctionOf,omitempty"`
	MeasuredYield  decimalx.Decimal `json:"measuredYield"`
	Cost           *CostSummary     `json:"-"`
}

func PreparedOperationID(eventID string) string {
	return strings.TrimPrefix(eventID, preparedIntakePrefix)
}

type PreparedIntakeInput struct {
	OperationID  string
	Meal         planning.MealSlotKey
	Recipe       planning.RecipeVersion
	PlanRevision int64
	BatchID      string
	Quantity     decimalx.Decimal
}

func validPreparedOperation(id string) bool {
	return id != "" && len(id) <= 128 && !strings.ContainsFunc(id, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	})
}

// PreparedIntakes serializes both the receipt and its prepared-stock effect
// with the other SQLite writers. The receipt is the source of recorded nutrition.
type PreparedIntakes struct {
	db database.SQLExecutor
}

func NewPreparedIntakes(db database.SQLExecutor) PreparedIntakes {
	return PreparedIntakes{db: db}
}

func (r PreparedIntakes) Available() bool { return r.db != nil }

// WithWrite takes the writer lock before any cross-domain reviews. It also
// protects a generic meal write against a competing linked intake.
func (r PreparedIntakes) WithWrite(ctx context.Context, workspaceID string, apply func(*sql.Tx) error) error {
	db, ok := r.db.(database.SQLTxExecutor)
	if !ok {
		return errors.New("prepared intake requires transaction support")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE inventory_prepared_intakes SET event_id=event_id WHERE workspace_id=? AND event_id=''`, workspaceID); err != nil {
		return err
	}
	if err := apply(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (r PreparedIntakes) Record(ctx context.Context, workspaceID string, input PreparedIntakeInput, checkGeneric func(*sql.Tx) error) (Event, error) {
	if _, err := time.Parse(time.DateOnly, input.Meal.Date); err != nil || !validPreparedOperation(input.OperationID) ||
		input.Meal.Slot == "" || input.Recipe.ID == "" || input.Recipe.Revision < 1 ||
		input.PlanRevision < 1 || input.BatchID == "" || !isPositive(input.Quantity) {
		return Event{}, ErrPreparedIntakeInvalid
	}
	var receipt Event
	err := r.WithWrite(ctx, workspaceID, func(tx *sql.Tx) error {
		repo := sqliteRepository{db: tx}
		id := preparedIntakePrefix + input.OperationID
		existing, err := repo.findEvent(ctx, workspaceID, id)
		if err == nil {
			m := existing.Intake
			if existing.Kind != PreparedEaten || m == nil || m.Date != input.Meal.Date || m.SlotName != input.Meal.Slot ||
				existing.BatchID != input.BatchID || existing.RecipeID != input.Recipe.ID || m.RecipeRevision != input.Recipe.Revision ||
				existing.Amount.String() != input.Quantity.String() {
				return ErrPreparedIntakeConflict
			}
			receipt = existing
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		batch, err := repo.reviewPreparedIntake(ctx, tx, workspaceID, input)
		if err != nil {
			return err
		}
		if err := checkGeneric(tx); err != nil {
			return err
		}
		receipt = Event{ID: id, Kind: PreparedEaten, BatchID: batch.ID, RecipeID: batch.RecipeID, Unit: batch.Unit,
			Amount: input.Quantity, CreatedAt: time.Now().UTC(),
			Intake: &PreparedIntake{Date: input.Meal.Date, SlotName: input.Meal.Slot, RecipeRevision: batch.RecipeRevision, MeasuredYield: batch.Yield}}
		if batch.Cost != nil {
			summary, err := batch.Cost.Summary(input.Quantity, batch.Yield)
			if err != nil {
				return err
			}
			receipt.Intake.Cost = &summary
		}
		available, _ := decimalx.Sub(batch.Available, input.Quantity)
		return repo.appendPreparedIntake(ctx, workspaceID, receipt, available)
	})
	return receipt, err
}

func (r *sqliteRepository) reviewPreparedIntake(ctx context.Context, tx *sql.Tx, workspaceID string, input PreparedIntakeInput) (Batch, error) {
	revision, raw, err := planning.ReadPlanTx(ctx, tx, workspaceID)
	if err != nil {
		return Batch{}, err
	}
	if revision != input.PlanRevision || raw == "" {
		return Batch{}, ErrPreparedIntakeStale
	}
	var draft planning.Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return Batch{}, err
	}
	i := slices.IndexFunc(draft.Occurrences, func(meal planning.Occurrence) bool { return meal.Key() == input.Meal })
	if i < 0 || draft.Occurrences[i].RecipeVersion() != input.Recipe {
		return Batch{}, ErrPreparedIntakeStale
	}
	meal := draft.Occurrences[i]
	personal, _ := decimalx.Parse(meal.Quantity)
	batch, err := r.batch(ctx, workspaceID, input.BatchID)
	if errors.Is(err, sql.ErrNoRows) {
		return Batch{}, ErrPreparedIntakeUnavailable
	}
	if err != nil {
		return Batch{}, err
	}
	measurement := planning.PreparedBatch{Unit: batch.Unit, Yield: batch.Yield, Available: batch.Available}
	if room, _ := decimalx.Compare(batch.Available, input.Quantity); !measurement.Measured() || room < 0 {
		return Batch{}, ErrPreparedIntakeUnavailable
	}
	batches, err := r.ListBatches(ctx, workspaceID)
	if err != nil {
		return Batch{}, err
	}
	events, err := r.listEvents(ctx, workspaceID)
	if err != nil {
		return Batch{}, err
	}
	measured, portions := PreparedPlanningInputs(batches, events)
	for _, group := range planning.ProjectPreparedCoverage(draft.Occurrences, measured, portions) {
		if !slices.Contains(group.BatchIDs, batch.ID) || group.Recipe != input.Recipe {
			continue
		}
		for _, reservation := range group.Reservations {
			if reservation.Meal == input.Meal {
				remaining, _ := decimalx.Sub(personal, reservation.Consumed)
				room, personalErr := decimalx.Compare(remaining, input.Quantity)
				reserved, reservedErr := decimalx.Compare(reservation.Reserved, input.Quantity)
				if personalErr == nil && reservedErr == nil && room >= 0 && reserved >= 0 {
					return batch, nil
				}
			}
		}
	}
	return Batch{}, ErrPreparedIntakeUnavailable
}

func (r PreparedIntakes) Undo(ctx context.Context, workspaceID, operationID, intakeID string) (Event, error) {
	if !validPreparedOperation(operationID) || !validPreparedOperation(intakeID) || operationID == intakeID {
		return Event{}, ErrPreparedIntakeInvalid
	}
	var receipt Event
	err := r.WithWrite(ctx, workspaceID, func(tx *sql.Tx) error {
		repo := sqliteRepository{db: tx}
		id, originalID := preparedIntakePrefix+operationID, preparedIntakePrefix+intakeID
		existing, err := repo.findEvent(ctx, workspaceID, id)
		if err == nil {
			if existing.Kind != PreparedUndo || existing.Intake == nil || existing.Intake.CorrectionOf != originalID {
				return ErrPreparedIntakeConflict
			}
			receipt = existing
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		original, err := repo.findEvent(ctx, workspaceID, originalID)
		if errors.Is(err, sql.ErrNoRows) || err == nil && (original.Kind != PreparedEaten || original.Intake == nil) {
			return ErrPreparedIntakeNotFound
		}
		if err != nil {
			return err
		}
		var reversed bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM inventory_prepared_intakes WHERE workspace_id=? AND correction_of=?)`, workspaceID, originalID).Scan(&reversed); err != nil {
			return err
		}
		if reversed {
			return ErrPreparedIntakeReversed
		}
		batch, err := repo.batch(ctx, workspaceID, original.BatchID)
		if err != nil {
			return err
		}
		available, _ := decimalx.Add(batch.Available, original.Amount)
		if order, err := decimalx.Compare(available, batch.Yield); err != nil || order > 0 {
			return ErrPreparedIntakeUnavailable
		}
		metadata := *original.Intake
		metadata.CorrectionOf = original.ID
		recordedAt := time.Now().UTC()
		if !recordedAt.After(original.CreatedAt) {
			recordedAt = original.CreatedAt.Add(time.Nanosecond)
		}
		receipt = original
		receipt.ID, receipt.Kind, receipt.CreatedAt, receipt.Intake = id, PreparedUndo, recordedAt, &metadata
		return repo.appendPreparedIntake(ctx, workspaceID, receipt, available)
	})
	return receipt, err
}

func (r *sqliteRepository) appendPreparedIntake(ctx context.Context, workspaceID string, receipt Event, available decimalx.Decimal) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE inventory_batches SET available_amount=? WHERE workspace_id=? AND batch_id=?`, available.String(), workspaceID, receipt.BatchID); err != nil {
		return err
	}
	if err := r.appendEvent(ctx, workspaceID, receipt); err != nil {
		return err
	}
	return r.insertPreparedIntake(ctx, workspaceID, receipt)
}

func (r *sqliteRepository) insertPreparedIntake(ctx context.Context, workspaceID string, event Event) error {
	m := event.Intake
	_, err := r.db.ExecContext(ctx, `INSERT INTO inventory_prepared_intakes(workspace_id,event_id,meal_date,meal_slot,recipe_revision,correction_of,measured_yield)
		VALUES(?,?,?,?,?,?,?)`, workspaceID, event.ID, m.Date, m.SlotName, m.RecipeRevision, m.CorrectionOf, m.MeasuredYield.String())
	return err
}

func (r *sqliteRepository) preparedIntake(ctx context.Context, workspaceID string, event Event) (*PreparedIntake, error) {
	var item PreparedIntake
	var yield string
	var snapshot sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT i.meal_date,i.meal_slot,i.recipe_revision,i.correction_of,i.measured_yield,c.snapshot
		FROM inventory_prepared_intakes i LEFT JOIN inventory_preparation_costs c
		ON c.workspace_id=i.workspace_id AND c.batch_id=?
		WHERE i.workspace_id=? AND i.event_id=?`, event.BatchID, workspaceID, event.ID).Scan(
		&item.Date, &item.SlotName, &item.RecipeRevision, &item.CorrectionOf, &yield, &snapshot)
	if err != nil {
		return nil, err
	}
	item.MeasuredYield, err = decimalx.Parse(yield)
	if err != nil {
		return nil, err
	}
	if snapshot.Valid {
		var cost PreparationCost
		if err := json.Unmarshal([]byte(snapshot.String), &cost); err != nil {
			return nil, err
		}
		summary, err := cost.Summary(event.Amount, item.MeasuredYield)
		if err != nil {
			return nil, err
		}
		item.Cost = &summary
	}
	return &item, nil
}

func (r PreparedIntakes) List(ctx context.Context, workspaceID, from, to string) ([]Event, error) {
	repo := sqliteRepository{db: r.db}
	rows, err := r.db.QueryContext(ctx, `SELECT event_id FROM inventory_prepared_intakes WHERE workspace_id=? AND meal_date BETWEEN ? AND ?`, workspaceID, from, to)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Join(err, rows.Close())
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	events := make([]Event, 0, len(ids))
	for _, id := range ids {
		event, err := repo.findEvent(ctx, workspaceID, id)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	slices.SortFunc(events, func(a, b Event) int {
		if order := a.CreatedAt.Compare(b.CreatedAt); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return events, nil
}

func (r PreparedIntakes) HasActive(ctx context.Context, workspaceID string, meal planning.MealSlotKey) (bool, error) {
	var active bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM inventory_prepared_intakes AS original
		WHERE original.workspace_id=? AND original.meal_date=? AND original.meal_slot=? AND original.correction_of=''
		AND NOT EXISTS (SELECT 1 FROM inventory_prepared_intakes AS correction
			WHERE correction.workspace_id=original.workspace_id AND correction.correction_of=original.event_id))`,
		workspaceID, meal.Date, meal.Slot).Scan(&active)
	return active, err
}

// ActivePrepared returns the receipts that still contribute stock and nutrition.
func ActivePrepared(events []Event) []Event {
	reversed := make(map[string]bool)
	for _, event := range events {
		if event.Kind == PreparedUndo {
			reversed[event.Intake.CorrectionOf] = true
		}
	}
	var active []Event
	for _, event := range events {
		if event.Kind == PreparedEaten && !reversed[event.ID] {
			active = append(active, event)
		}
	}
	return active
}

func (r PreparedIntakes) ActiveSlots(ctx context.Context, workspaceID, from, to string) (map[planning.MealSlotKey]bool, error) {
	if !r.Available() {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT original.meal_date, original.meal_slot
		FROM inventory_prepared_intakes AS original
		WHERE original.workspace_id=? AND original.meal_date BETWEEN ? AND ? AND original.correction_of=''
		AND NOT EXISTS (SELECT 1 FROM inventory_prepared_intakes AS correction
			WHERE correction.workspace_id=original.workspace_id AND correction.correction_of=original.event_id)`,
		workspaceID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	active := map[planning.MealSlotKey]bool{}
	for rows.Next() {
		var key planning.MealSlotKey
		if err := rows.Scan(&key.Date, &key.Slot); err != nil {
			return nil, err
		}
		active[key] = true
	}
	return active, rows.Err()
}

// RawBasis returns only the raw observations named by the batch's immutable
// preparation receipt. Empty evidence stays unknown for legacy batches.
func (r PreparedIntakes) RawBasis(ctx context.Context, workspaceID, batchID string) ([]Event, error) {
	repo := sqliteRepository{db: r.db}
	_, receipt, err := scanPreparation(r.db.QueryRowContext(ctx, `SELECT batch_id,event_id,initial_yield,raw_event_ids
		FROM inventory_batch_preparations WHERE workspace_id=? AND batch_id=?`, workspaceID, batchID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var raw []Event
	for _, id := range receipt.RawEventIDs {
		item, err := repo.findEvent(ctx, workspaceID, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if item.Kind == Preparation && item.BatchID == batchID {
			raw = append(raw, item)
		}
	}
	return raw, nil
}

// Stock-only undo must leave the outstanding linked debits intact.
func (r *sqliteRepository) checkUnlinkedUndo(ctx context.Context, workspaceID string, batch Batch, amount decimalx.Decimal) error {
	rows, err := r.db.QueryContext(ctx, `SELECT e.amount FROM inventory_events AS e JOIN inventory_prepared_intakes AS original
		ON original.workspace_id=e.workspace_id AND original.event_id=e.event_id
		WHERE e.workspace_id=? AND e.batch_id=? AND e.kind=? AND NOT EXISTS (
			SELECT 1 FROM inventory_prepared_intakes AS correction
			WHERE correction.workspace_id=original.workspace_id AND correction.correction_of=original.event_id)`,
		workspaceID, batch.ID, PreparedEaten)
	if err != nil {
		return err
	}
	defer rows.Close()
	unlinked, _ := decimalx.Sub(batch.Yield, batch.Available)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		q, err := decimalx.Parse(raw)
		if err != nil {
			return err
		}
		unlinked, _ = decimalx.Sub(unlinked, q)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if remaining, err := decimalx.Compare(unlinked, amount); err != nil || remaining < 0 {
		return errors.New("undo exceeds the batch's stock-only portions; use the corresponding prepared intake receipt")
	}
	return nil
}
