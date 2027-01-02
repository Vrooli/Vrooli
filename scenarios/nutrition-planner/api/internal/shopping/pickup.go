package shopping

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/units"
)

const (
	pickupPending    = "pending"
	pickupSuperseded = "superseded"
	pickupCleared    = "cleared"
	pickupClaimed    = "claimed"
)

var (
	ErrPickupChanged        = errors.New("The picked-up quantity changed or was already confirmed. Reload Groceries to review the current pickup.")
	ErrPickupUnit           = errors.New("The picked-up unit has no supported conversion for Kitchen stock. Use a compatible unit or record the purchase without changing stock.")
	ErrChecklistPlanChanged = errors.New("The grocery plan changed before the pickup could sync. Review the current requirement.")
)

type Pickup struct {
	ID              string `json:"id"`
	Key             string `json:"lineKey"`
	ItemID          string `json:"itemId"`
	Label           string `json:"label"`
	Amount          string `json:"amount"`
	Unit            string `json:"unit"`
	StockCompatible bool   `json:"stockCompatible,omitempty"`
	PlannedNeed     string `json:"plannedNeed,omitempty"`
	PlannedUnit     string `json:"plannedUnit,omitempty"`
	Status          string `json:"status"`
}

const pickupColumns = "pickup_id,line_key,item_id,label,amount,unit,stock_compatible,status"
const pickupSelect = `SELECT p.pickup_id,p.line_key,p.item_id,p.label,p.amount,p.unit,p.stock_compatible,p.status,
	COALESCE(n.planned_need,''),COALESCE(n.unit,'') FROM shopping_pickups p
	LEFT JOIN shopping_pickup_need_snapshots n USING(workspace_id,pickup_id)`

type pickupScanner interface{ Scan(...any) error }

func scanPickup(row pickupScanner) (Pickup, error) {
	var p Pickup
	err := row.Scan(&p.ID, &p.Key, &p.ItemID, &p.Label, &p.Amount, &p.Unit, &p.StockCompatible, &p.Status, &p.PlannedNeed, &p.PlannedUnit)
	return p, err
}

func readPickups(ctx context.Context, db shoppingQuery, workspaceID string, pendingOnly bool) ([]Pickup, error) {
	query := pickupSelect + " WHERE p.workspace_id=?"
	if pendingOnly {
		query += " AND p.status='pending'"
	}
	rows, err := db.QueryContext(ctx, query+" ORDER BY p.pickup_id", workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Pickup
	for rows.Next() {
		p, err := scanPickup(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func (r *sqliteRepository) PendingPickups(ctx context.Context, workspaceID string) ([]Pickup, error) {
	return readPickups(ctx, r.db, workspaceID, true)
}

// Take SQLite's write lock before reading the current state. This serializes
// compare-and-claim even when two requests start on separate connections.
func (r *sqliteRepository) beginPurchaseMutation(ctx context.Context) (*sql.Tx, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE shopping_pickups SET status=status WHERE 0"); err != nil {
		return nil, errors.Join(err, tx.Rollback())
	}
	return tx, nil
}

func (r *sqliteRepository) SetPickup(ctx context.Context, workspaceID, expected string, input Pickup, evidence Line) (*Pickup, error) {
	return r.setPickup(ctx, workspaceID, expected, input, evidence, nil)
}

func (r *sqliteRepository) SetPickupAtRevision(ctx context.Context, workspaceID, expected string, input Pickup, evidence Line, revision int64) (*Pickup, error) {
	return r.setPickup(ctx, workspaceID, expected, input, evidence, &revision)
}

func (r *sqliteRepository) setPickup(ctx context.Context, workspaceID, expected string, input Pickup, evidence Line, revision *int64) (*Pickup, error) {
	amount, err := pickupInput(input)
	if err != nil {
		return nil, err
	}
	tx, err := r.beginPurchaseMutation(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	prior, err := scanPickup(tx.QueryRowContext(ctx, pickupSelect+" WHERE p.workspace_id=? AND p.pickup_id=?", workspaceID, input.ID))
	if err == nil {
		if prior.Key != input.Key || (prior.Status != pickupPending && prior.Status != pickupCleared) ||
			(!amount.IsZero() && convertPickupAmount(amount, input.Unit, prior.Unit).String() != prior.Amount) ||
			(amount.IsZero() != (prior.Status == pickupCleared)) {
			return nil, ErrPickupChanged
		}
		if prior.Status == pickupCleared {
			var active bool
			err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM shopping_pickups WHERE workspace_id=? AND line_key=? AND status='pending')", workspaceID, input.Key).Scan(&active)
			if err != nil {
				return nil, err
			}
			if active {
				return nil, ErrPickupChanged
			}
			return nil, tx.Commit()
		}
		return &prior, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if revision != nil {
		if err := requireChecklistPlan(ctx, tx, workspaceID, *revision); err != nil {
			return nil, err
		}
	}
	current, err := scanPickup(tx.QueryRowContext(ctx, pickupSelect+" WHERE p.workspace_id=? AND p.line_key=? AND p.status='pending'", workspaceID, input.Key))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if current.ID != expected || (amount.IsZero() && expected == "") {
		return nil, ErrPickupChanged
	}
	if IsManualKey(input.Key) {
		err = tx.QueryRowContext(ctx, "SELECT label,unit FROM shopping_manual_items WHERE workspace_id=? AND line_key=? AND removed=0", workspaceID, input.Key).Scan(&evidence.Label, &evidence.Unit)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrShoppingItemChanged
		}
		if err != nil {
			return nil, err
		}
		evidence.ItemID = input.Key
	}
	input.ItemID, input.Label = evidence.ItemID, evidence.Label
	if input.ItemID == "" && current.ID != "" {
		input.ItemID, input.Label = current.ItemID, current.Label
		if current.StockCompatible {
			evidence.Unit = current.Unit
		}
	}
	if input.ItemID == "" {
		return nil, ErrShoppingItemMissing
	}
	input.Amount = amount.String()
	input.Status = pickupPending
	input.PlannedNeed, input.PlannedUnit = "", ""
	if !evidence.Amount.IsUnknown() && evidence.Unit != "" && !amount.IsZero() {
		input.PlannedNeed, input.PlannedUnit = evidence.Amount.String(), evidence.Unit
	}
	if amount.IsZero() {
		input.Status = pickupCleared
		input.Unit = current.Unit
	} else if converted := convertPickupAmount(amount, input.Unit, evidence.Unit); !converted.IsUnknown() {
		input.Amount, input.Unit = converted.String(), evidence.Unit
		input.StockCompatible = !IsManualKey(input.Key)
	} else if IsManualKey(input.Key) {
		return nil, invalidPurchase("Use %s for the picked-up quantity of this manual item.", evidence.Unit)
	}
	if current.ID != "" {
		if _, err := tx.ExecContext(ctx, "UPDATE shopping_pickups SET status=? WHERE workspace_id=? AND pickup_id=?", pickupSuperseded, workspaceID, current.ID); err != nil {
			return nil, err
		}
	}
	if err := insertPickup(ctx, tx, workspaceID, input); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM shopping_checks WHERE workspace_id=? AND line_key=?", workspaceID, input.Key); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if input.Status == pickupCleared {
		return nil, nil
	}
	return &input, nil
}

func requireChecklistPlan(ctx context.Context, tx *sql.Tx, workspaceID string, expected int64) error {
	revision, err := planning.ReadPlanRevisionTx(ctx, tx, workspaceID)
	if err != nil {
		return err
	}
	if revision != expected {
		return ErrChecklistPlanChanged
	}
	return nil
}

func pickupInput(input Pickup) (decimalx.Decimal, error) {
	if !validItemText(input.ID, 128) || !validItemText(input.Key, 256) || len(input.Amount) > 64 {
		return decimalx.Unknown, invalidPurchase("A valid pickup ID, line and amount are required.")
	}
	amount, err := decimalx.Parse(input.Amount)
	comparison, compareErr := decimalx.Compare(amount, decimalx.KnownInt(0))
	if err != nil || compareErr != nil || comparison < 0 || (comparison > 0 && !validItemText(input.Unit, 24)) {
		return decimalx.Unknown, invalidPurchase("Enter a nonnegative picked-up quantity and provide its unit.")
	}
	return amount, nil
}

func insertPickup(ctx context.Context, tx *sql.Tx, workspaceID string, p Pickup) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO shopping_pickups(workspace_id,"+pickupColumns+") VALUES(?,?,?,?,?,?,?,?,?)",
		workspaceID, p.ID, p.Key, p.ItemID, p.Label, p.Amount, p.Unit, p.StockCompatible, p.Status)
	if err != nil {
		return err
	}
	if p.PlannedNeed == "" || p.PlannedUnit == "" {
		return nil
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO shopping_pickup_need_snapshots(workspace_id,pickup_id,planned_need,unit) VALUES(?,?,?,?)`,
		workspaceID, p.ID, p.PlannedNeed, p.PlannedUnit)
	return err
}

func convertPickupAmount(amount decimalx.Decimal, from, to string) decimalx.Decimal {
	if from == "" || to == "" {
		return decimalx.Unknown
	}
	return units.ConvertDecimal(amount, from, to)
}

// ApplyPickup preserves the shortage derived from stock while showing what is
// still unpicked. The absence of compatible quantity evidence remains explicit.
func (line *Line) ApplyPickup(p *Pickup) {
	line.Pickup = p
	line.PickupMismatch = false
	line.RemainingToPickUp = line.Missing
	if p == nil {
		return
	}
	if p.PlannedNeed != "" && p.PlannedUnit != "" && !line.Amount.IsUnknown() && line.Unit != "" {
		parsedNeed, parseErr := decimalx.Parse(p.PlannedNeed)
		plannedNeed := convertPickupAmount(parsedNeed, p.PlannedUnit, line.Unit)
		if parseErr == nil && !plannedNeed.IsUnknown() {
			equal, err := decimalx.Compare(plannedNeed, line.Amount)
			line.PickupMismatch = err == nil && equal != 0
		}
	}
	line.Checked = true
	amount, _ := decimalx.Parse(p.Amount)
	amount = convertPickupAmount(amount, p.Unit, line.Unit)
	shortage, _ := decimalx.Parse(line.PickupAmount)
	remaining, _ := decimalx.Sub(shortage, amount)
	compare, err := decimalx.Compare(remaining, decimalx.KnownInt(0))
	if err != nil {
		line.RemainingToPickUp = "unknown"
		return
	}
	if compare < 0 {
		remaining = decimalx.KnownInt(0)
	}
	line.RemainingToPickUp = remaining.String() + " " + line.Unit
}

func claimPickups(ctx context.Context, tx *sql.Tx, workspaceID string, lines []PurchaseLine) error {
	for i := range lines {
		line := &lines[i]
		if line.Omitted {
			continue
		}
		if line.PickupID == "" {
			var tracked bool
			err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM shopping_pickups WHERE workspace_id=? AND line_key=?)", workspaceID, line.Key).Scan(&tracked)
			if err != nil {
				return err
			}
			if tracked {
				return ErrPickupChanged
			}
			continue
		}
		pickup, err := scanPickup(tx.QueryRowContext(ctx, pickupSelect+" WHERE p.workspace_id=? AND p.pickup_id=?", workspaceID, line.PickupID))
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (pickup.Status != pickupPending || pickup.Key != line.Key || pickup.ItemID != line.ItemID || pickup.Amount != line.Amount.String() || pickup.Unit != line.Unit)) {
			return ErrPickupChanged
		}
		if err != nil {
			return err
		}
		var posted bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM inventory_events WHERE workspace_id=? AND event_id=?)",
			workspaceID, purchaseStockEventID("", *line)).Scan(&posted)
		if err != nil {
			return err
		}
		if posted {
			return ErrPickupChanged
		}
		if !line.PurchaseOnly && !IsManualKey(line.Key) && !pickup.StockCompatible {
			return ErrPickupUnit
		}
		line.Label = pickup.Label
		if _, err := tx.ExecContext(ctx, "UPDATE shopping_pickups SET status=? WHERE workspace_id=? AND pickup_id=?", pickupClaimed, workspaceID, line.PickupID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM shopping_checks WHERE workspace_id=? AND line_key=?", workspaceID, line.Key); err != nil {
			return err
		}
	}
	return nil
}

func RestorePickups(ctx context.Context, tx *sql.Tx, workspaceID string, pickups []Pickup) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM shopping_pickup_need_snapshots WHERE workspace_id=?", workspaceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM shopping_pickups WHERE workspace_id=?", workspaceID); err != nil {
		return err
	}
	for _, pickup := range pickups {
		if err := insertPickup(ctx, tx, workspaceID, pickup); err != nil {
			return err
		}
	}
	return nil
}

func ValidatePortablePickups(state PersistedState) error {
	seen := make(map[string]Pickup)
	pending := make(map[string]bool)
	for _, p := range state.Pickups {
		amount, err := pickupInput(p)
		if p.PlannedNeed == "" && p.PlannedUnit != "" {
			err = errors.New("planned need snapshot has no amount")
		}
		if p.PlannedNeed != "" {
			snapshotAmount, snapshotErr := decimalx.Parse(p.PlannedNeed)
			compare, compareErr := decimalx.Compare(snapshotAmount, decimalx.KnownInt(0))
			if snapshotErr == nil && (compareErr != nil || compare < 0 || !validItemText(p.PlannedUnit, 24)) {
				snapshotErr = errors.New("planned need snapshot has no unit")
			}
			if snapshotErr != nil {
				err = snapshotErr
			}
		}
		if err != nil || p.ItemID == "" || p.Unit == "" || seen[p.ID].ID != "" ||
			(p.Status != pickupPending && p.Status != pickupSuperseded && p.Status != pickupCleared && p.Status != pickupClaimed) ||
			(p.Status == pickupCleared) != amount.IsZero() || (p.Status == pickupPending && pending[p.Key]) {
			return fmt.Errorf("shopping pickup %q has invalid state", p.ID)
		}
		seen[p.ID] = p
		if p.Status == pickupPending {
			pending[p.Key] = true
		}
	}
	claimed := make(map[string]bool)
	for _, review := range state.Reviews {
		for _, line := range review.Lines {
			if line.PickupID == "" {
				continue
			}
			p := seen[line.PickupID]
			if p.Status != pickupClaimed || p.Key != line.Key || p.ItemID != line.ItemID || p.Amount != line.Amount || p.Unit != line.Unit || claimed[p.ID] || line.Omitted {
				return fmt.Errorf("shopping purchase line %q references an invalid pickup", line.Key)
			}
			claimed[p.ID] = true
		}
	}
	for _, p := range state.Pickups {
		if p.Status == pickupClaimed && !claimed[p.ID] {
			return fmt.Errorf("claimed shopping pickup %q has no receipt", p.ID)
		}
	}
	return nil
}
