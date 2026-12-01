package shopping

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"nutrition-planner/internal/decimalx"
)

const DefaultAisle = "other"

var defaultAisles = []string{"produce", "bakery", "meat-seafood", "dairy-eggs", "pantry", "frozen", "household", DefaultAisle}
var manualKey = regexp.MustCompile(`^manual:[A-Za-z0-9_-]{1,80}$`)

var (
	ErrInvalidShoppingItem = errors.New("invalid shopping item")
	ErrShoppingItemMissing = errors.New("shopping item could not be found")
	ErrShoppingItemChanged = errors.New("the manual item changed. Refresh groceries and review the quantity again")
)

func IsManualKey(key string) bool { return strings.HasPrefix(key, "manual:") }

type ManualItem struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Amount    string `json:"amount"`
	Unit      string `json:"unit"`
	Aisle     string `json:"aisle"`
	Removed   bool   `json:"removed,omitempty"`
	CreatedAt string `json:"createdAt"`
}

type Aisles struct {
	Order      []string          `json:"order,omitempty"`
	Assignment map[string]string `json:"assignment,omitempty"`
}

type ManualList struct {
	Active, History []Line
	Aisles          Aisles
}

func (r *sqliteRepository) AddManualItem(ctx context.Context, workspaceID string, item ManualItem) error {
	item.Label, item.Unit = strings.TrimSpace(item.Label), strings.TrimSpace(item.Unit)
	if item.Aisle == "" {
		item.Aisle = DefaultAisle
	}
	amount, err := validateManualItem(item)
	if err != nil {
		return err
	}
	item.Amount = amount.String()
	item.CreatedAt = r.clock.Now().UTC().Format(time.RFC3339Nano)
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO shopping_manual_items(workspace_id,line_key,label,amount,unit,aisle,created_at)
		VALUES(?,?,?,?,?,?,?) ON CONFLICT(workspace_id,line_key) DO NOTHING`,
		workspaceID, item.Key, item.Label, item.Amount, item.Unit, item.Aisle, item.CreatedAt)
	if err != nil {
		return err
	}
	var label, quantity, unit string
	err = r.db.QueryRowContext(ctx, `SELECT label,amount,unit FROM shopping_manual_items WHERE workspace_id=? AND line_key=?`, workspaceID, item.Key).Scan(&label, &quantity, &unit)
	if err != nil {
		return err
	}
	if label != item.Label || quantity != item.Amount || unit != item.Unit {
		return ErrShoppingItemChanged
	}
	return nil
}

func validateManualItem(item ManualItem) (decimalx.Decimal, error) {
	if !manualKey.MatchString(item.Key) {
		return decimalx.Unknown, fmt.Errorf("%w: a manual line key is required", ErrInvalidShoppingItem)
	}
	if !validItemText(item.Label, 120) || !validItemText(item.Unit, 24) || !slices.Contains(defaultAisles, item.Aisle) {
		return decimalx.Unknown, fmt.Errorf("%w: enter an item name, a unit, and a valid aisle", ErrInvalidShoppingItem)
	}
	if len(item.Amount) <= 24 {
		amount, err := decimalx.Parse(strings.TrimSpace(item.Amount))
		if err == nil {
			if comparison, err := decimalx.Compare(amount, decimalx.KnownInt(0)); err == nil && comparison > 0 {
				return amount, nil
			}
		}
	}
	return decimalx.Unknown, fmt.Errorf("%w: quantity must be a positive number", ErrInvalidShoppingItem)
}

func validItemText(value string, max int) bool {
	return strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= max && strings.IndexFunc(value, unicode.IsControl) == -1
}

func (r *sqliteRepository) SetManualItemRemoved(ctx context.Context, workspaceID, key string, removed bool) error {
	if !manualKey.MatchString(key) {
		return ErrInvalidShoppingItem
	}
	tx, err := r.beginPurchaseMutation(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE shopping_manual_items SET removed=? WHERE workspace_id=? AND line_key=?`, removed, workspaceID, key)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil {
		return err
	} else if count == 0 {
		return ErrShoppingItemMissing
	}
	if removed {
		var hasPickup bool
		err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM shopping_pickups WHERE workspace_id=? AND line_key=? AND status='pending')", workspaceID, key).Scan(&hasPickup)
		if err != nil {
			return err
		}
		if hasPickup {
			return fmt.Errorf("%w: clear the pending pickup before removing this item", ErrShoppingItemChanged)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM shopping_checks WHERE workspace_id=? AND line_key=?`, workspaceID, key); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *sqliteRepository) SetAisles(ctx context.Context, workspaceID string, order []string, key, aisle string) error {
	if key == "" && aisle == "" {
		return writeAisleOrder(ctx, r.db, workspaceID, order)
	}
	if len(order) != 0 {
		return ErrInvalidShoppingItem
	}
	return writeAisleAssignment(ctx, r.db, workspaceID, key, aisle)
}

type shoppingQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type shoppingWrite interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func writeAisleOrder(ctx context.Context, db shoppingWrite, workspaceID string, order []string) error {
	sections := make(map[string]bool, len(order))
	for _, aisle := range order {
		if !slices.Contains(defaultAisles, aisle) || sections[aisle] {
			return fmt.Errorf("%w: each aisle must appear once", ErrInvalidShoppingItem)
		}
		sections[aisle] = true
	}
	if len(sections) != len(defaultAisles) {
		return fmt.Errorf("%w: include every aisle", ErrInvalidShoppingItem)
	}
	encoded, err := json.Marshal(order)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO shopping_aisle_orders(workspace_id,aisle_order_json) VALUES(?,?)
		ON CONFLICT(workspace_id) DO UPDATE SET aisle_order_json=excluded.aisle_order_json`, workspaceID, string(encoded))
	return err
}

func writeAisleAssignment(ctx context.Context, db shoppingWrite, workspaceID, key, aisle string) error {
	if !slices.Contains(defaultAisles, aisle) || !validItemText(key, 240) {
		return ErrInvalidShoppingItem
	}
	if IsManualKey(key) {
		result, err := db.ExecContext(ctx, `UPDATE shopping_manual_items SET aisle=? WHERE workspace_id=? AND line_key=?`, aisle, workspaceID, key)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err == nil && count == 0 {
			return ErrShoppingItemMissing
		}
		return err
	}
	if !strings.HasPrefix(key, "ingredient:") && !strings.HasPrefix(key, "recipe:") {
		return ErrInvalidShoppingItem
	}
	_, err := db.ExecContext(ctx, `INSERT INTO shopping_line_aisles(workspace_id,line_key,aisle) VALUES(?,?,?)
		ON CONFLICT(workspace_id,line_key) DO UPDATE SET aisle=excluded.aisle`, workspaceID, key, aisle)
	return err
}

func readAisles(ctx context.Context, db shoppingQuery, workspaceID string) (Aisles, error) {
	var aisles Aisles
	var order string
	err := db.QueryRowContext(ctx, `SELECT aisle_order_json FROM shopping_aisle_orders WHERE workspace_id=?`, workspaceID).Scan(&order)
	if err == nil {
		if err := json.Unmarshal([]byte(order), &aisles.Order); err != nil {
			return Aisles{}, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Aisles{}, err
	}
	rows, err := db.QueryContext(ctx, `SELECT line_key,aisle FROM shopping_line_aisles WHERE workspace_id=?`, workspaceID)
	if err != nil {
		return Aisles{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, aisle string
		if err := rows.Scan(&key, &aisle); err != nil {
			return Aisles{}, err
		}
		if aisles.Assignment == nil {
			aisles.Assignment = map[string]string{}
		}
		aisles.Assignment[key] = aisle
	}
	return aisles, rows.Err()
}

func readManualItems(ctx context.Context, db shoppingQuery, workspaceID string) ([]ManualItem, error) {
	rows, err := db.QueryContext(ctx, `SELECT line_key,label,amount,unit,aisle,removed,created_at FROM shopping_manual_items
		WHERE workspace_id=? ORDER BY created_at,line_key`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []ManualItem
	for rows.Next() {
		var item ManualItem
		if err := rows.Scan(&item.Key, &item.Label, &item.Amount, &item.Unit, &item.Aisle, &item.Removed, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// RestoreManualState restores only shopping records. The receipt data is
// restored by the caller and supplies the fulfilled quantities on the next read.
func RestoreManualState(ctx context.Context, tx *sql.Tx, workspaceID string, state PersistedState) error {
	for _, statement := range []string{
		`DELETE FROM shopping_manual_items WHERE workspace_id=?`,
		`DELETE FROM shopping_aisle_orders WHERE workspace_id=?`,
		`DELETE FROM shopping_line_aisles WHERE workspace_id=?`,
	} {
		if _, err := tx.ExecContext(ctx, statement, workspaceID); err != nil {
			return err
		}
	}
	for _, item := range state.ManualItems {
		if _, err := validateManualItem(item); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO shopping_manual_items(workspace_id,line_key,label,amount,unit,aisle,removed,created_at)
			VALUES(?,?,?,?,?,?,?,?)`, workspaceID, item.Key, item.Label, item.Amount, item.Unit, item.Aisle, item.Removed, item.CreatedAt); err != nil {
			return err
		}
	}
	if len(state.Aisles.Order) != 0 {
		if err := writeAisleOrder(ctx, tx, workspaceID, state.Aisles.Order); err != nil {
			return err
		}
	}
	for key, aisle := range state.Aisles.Assignment {
		if err := writeAisleAssignment(ctx, tx, workspaceID, key, aisle); err != nil {
			return err
		}
	}
	return nil
}

func (r *sqliteRepository) ManualList(ctx context.Context, workspaceID string) (ManualList, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return ManualList{}, err
	}
	defer tx.Rollback()
	items, err := readManualItems(ctx, tx, workspaceID)
	if err != nil {
		return ManualList{}, err
	}
	aisles, err := readAisles(ctx, tx, workspaceID)
	if err != nil {
		return ManualList{}, err
	}
	if len(aisles.Order) == 0 {
		aisles.Order = slices.Clone(defaultAisles)
	}
	purchased, err := manualPurchases(ctx, tx, workspaceID, "")
	if err != nil {
		return ManualList{}, err
	}
	result := ManualList{Aisles: aisles}
	for _, item := range items {
		quantity, err := decimalx.Parse(item.Amount)
		if err != nil {
			return ManualList{}, err
		}
		fulfilled := purchased[item.Key]
		if fulfilled.IsUnknown() {
			fulfilled = decimalx.KnownInt(0)
		}
		remaining, _ := decimalx.Sub(quantity, fulfilled)
		comparison, _ := decimalx.Compare(remaining, decimalx.KnownInt(0))
		fullyPurchased := comparison <= 0
		if fullyPurchased {
			remaining = decimalx.KnownInt(0)
		}
		line := Line{Key: item.Key, Label: item.Label, Need: quantity.String() + " " + item.Unit,
			Missing: remaining.String() + " " + item.Unit, Amount: quantity, Unit: item.Unit, PickupAmount: remaining.String(), ItemID: item.Key, Manual: true, Aisle: item.Aisle, ManualRemoved: item.Removed}
		if !fulfilled.IsZero() {
			line.ManualFulfilled = fulfilled.String() + " " + item.Unit
		}
		if item.Removed || fullyPurchased {
			result.History = append(result.History, line)
		} else {
			result.Active = append(result.Active, line)
		}
	}
	slices.Reverse(result.History)
	return result, tx.Commit()
}

func (a Aisles) Sort(lines []Line) {
	for i := range lines {
		if lines[i].Aisle == "" {
			lines[i].Aisle = a.Assignment[lines[i].Key]
		}
		if lines[i].Aisle == "" {
			lines[i].Aisle = DefaultAisle
		}
	}
	sort.SliceStable(lines, func(i, j int) bool {
		return slices.Index(a.Order, lines[i].Aisle) < slices.Index(a.Order, lines[j].Aisle)
	})
}

func manualPurchases(ctx context.Context, db shoppingQuery, workspaceID, key string) (map[string]decimalx.Decimal, error) {
	query := `SELECT l.line_key,l.amount FROM shopping_manual_items m
		JOIN shopping_purchase_review_lines l USING(workspace_id,line_key)
		LEFT JOIN shopping_purchase_recoveries c USING(workspace_id,review_id)
		WHERE m.workspace_id=? AND l.item_id=m.line_key AND l.unit=m.unit AND l.omitted=0 AND c.review_id IS NULL`
	args := []any{workspaceID}
	if key != "" {
		query += " AND m.line_key=?"
		args = append(args, key)
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	purchased := map[string]decimalx.Decimal{}
	for rows.Next() {
		var lineKey, raw string
		if err := rows.Scan(&lineKey, &raw); err != nil {
			return nil, err
		}
		amount, err := decimalx.Parse(raw)
		if err != nil {
			return nil, err
		}
		if prior, exists := purchased[lineKey]; exists {
			amount, err = decimalx.Add(prior, amount)
			if err != nil {
				return nil, err
			}
		}
		purchased[lineKey] = amount
	}
	return purchased, rows.Err()
}

func validateManualPurchases(ctx context.Context, tx *sql.Tx, workspaceID string, lines []PurchaseLine, correction bool) error {
	for _, line := range lines {
		if !IsManualKey(line.Key) {
			if IsManualKey(line.ItemID) {
				return invalidPurchase("A manual item must use its own shopping line.")
			}
			continue
		}
		var unit, raw string
		var removed bool
		err := tx.QueryRowContext(ctx, `SELECT unit,amount,removed FROM shopping_manual_items WHERE workspace_id=? AND line_key=?`,
			workspaceID, line.Key).Scan(&unit, &raw, &removed)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && removed && !correction) {
			return ErrShoppingItemChanged
		}
		if err != nil {
			return err
		}
		if line.ItemID != line.Key || line.Unit != unit {
			return invalidPurchase("Use %s for the recorded quantity of this manual item.", unit)
		}
		if correction || line.Omitted {
			continue
		}
		purchased, err := manualPurchases(ctx, tx, workspaceID, line.Key)
		if err != nil {
			return err
		}
		if quantity, ok := purchased[line.Key]; ok {
			requested, err := decimalx.Parse(raw)
			if err != nil {
				return err
			}
			if comparison, _ := decimalx.Compare(quantity, requested); comparison >= 0 {
				return ErrShoppingItemChanged
			}
		}
	}
	return nil
}
