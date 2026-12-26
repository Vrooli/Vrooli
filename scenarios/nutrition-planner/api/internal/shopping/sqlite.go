package shopping

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"

	"github.com/vrooli/api-core/schedule"
)

type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

func (r *sqliteRepository) HaveThis(ctx context.Context, workspaceID string) (map[string]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT line_key,asserted FROM shopping_have_this WHERE workspace_id=?`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var key string
		var asserted int
		if err := rows.Scan(&key, &asserted); err != nil {
			return nil, err
		}
		out[key] = asserted != 0
	}
	return out, rows.Err()
}

func (r *sqliteRepository) SetHaveThis(ctx context.Context, workspaceID, key string, asserted bool) error {
	if workspaceID == "" || key == "" {
		return errors.New("workspace and line key are required")
	}
	value := 0
	if asserted {
		value = 1
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO shopping_have_this(workspace_id,line_key,asserted,updated_at) VALUES(?,?,?,?) ON CONFLICT(workspace_id,line_key) DO UPDATE SET asserted=excluded.asserted,updated_at=excluded.updated_at`, workspaceID, key, value, r.clock.Now().UTC().Format(time.RFC3339Nano))
	return err
}

// PersistedState reads every portable shopping choice and purchase review,
// including omitted rows. Inventory events are intentionally not read.
func (r *sqliteRepository) PersistedState(ctx context.Context, workspaceID string) (PersistedState, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return PersistedState{}, err
	}
	defer tx.Rollback()
	state, err := ReadPersistedState(ctx, tx, workspaceID)
	if err != nil {
		return PersistedState{}, err
	}
	return state, tx.Commit()
}

// ReadPersistedState reads the shopping records inside the caller's snapshot.
func ReadPersistedState(ctx context.Context, tx *sql.Tx, workspaceID string) (PersistedState, error) {
	state := PersistedState{Checks: map[string]bool{}, HaveThis: map[string]bool{}, Reviews: []PersistedReview{}}
	for _, query := range []struct {
		statement string
		dest      map[string]bool
	}{
		{`SELECT line_key,checked FROM shopping_checks WHERE workspace_id=?`, state.Checks},
		{`SELECT line_key,asserted FROM shopping_have_this WHERE workspace_id=?`, state.HaveThis},
	} {
		rows, err := tx.QueryContext(ctx, query.statement, workspaceID)
		if err != nil {
			return PersistedState{}, err
		}
		for rows.Next() {
			var key string
			var value int
			if err := rows.Scan(&key, &value); err != nil {
				return PersistedState{}, errors.Join(err, rows.Close())
			}
			query.dest[key] = value != 0
		}
		if err := rows.Err(); err != nil {
			return PersistedState{}, errors.Join(err, rows.Close())
		}
		if err := rows.Close(); err != nil {
			return PersistedState{}, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.review_id,r.payload_hash,r.created_at,COALESCE(c.created_at,''),COALESCE(c.replacement_review_id,'') FROM shopping_purchase_reviews r LEFT JOIN shopping_purchase_recoveries c USING(workspace_id,review_id) WHERE r.workspace_id=? ORDER BY r.review_id`, workspaceID)
	if err != nil {
		return PersistedState{}, err
	}
	for rows.Next() {
		var review PersistedReview
		if err := rows.Scan(&review.ID, &review.PayloadHash, &review.CreatedAt, &review.RecoveredAt, &review.ReplacementReviewID); err != nil {
			return PersistedState{}, errors.Join(err, rows.Close())
		}
		state.Reviews = append(state.Reviews, review)
	}
	if err := rows.Err(); err != nil {
		return PersistedState{}, errors.Join(err, rows.Close())
	}
	if err := rows.Close(); err != nil {
		return PersistedState{}, err
	}
	for i := range state.Reviews {
		review := &state.Reviews[i]
		lines, err := tx.QueryContext(ctx, `SELECT l.line_key,l.item_id,l.amount,l.unit,l.price,l.omitted,COALESCE(d.pickup_id,''),COALESCE(d.purchase_only,0),COALESCE(d.label,'') FROM shopping_purchase_review_lines l LEFT JOIN shopping_purchase_line_details d USING(workspace_id,review_id,line_key) WHERE l.workspace_id=? AND l.review_id=? ORDER BY l.line_key`, workspaceID, review.ID)
		if err != nil {
			return PersistedState{}, err
		}
		for lines.Next() {
			var line PersistedLine
			var omitted int
			if err := lines.Scan(&line.Key, &line.ItemID, &line.Amount, &line.Unit, &line.Price, &omitted, &line.PickupID, &line.PurchaseOnly, &line.Label); err != nil {
				return PersistedState{}, errors.Join(err, lines.Close())
			}
			line.Omitted = omitted != 0
			review.Lines = append(review.Lines, line)
		}
		if err := lines.Err(); err != nil {
			return PersistedState{}, errors.Join(err, lines.Close())
		}
		if err := lines.Close(); err != nil {
			return PersistedState{}, err
		}
	}
	state.ManualItems, err = readManualItems(ctx, tx, workspaceID)
	if err != nil {
		return PersistedState{}, err
	}
	state.Aisles, err = readAisles(ctx, tx, workspaceID)
	if err != nil {
		return PersistedState{}, err
	}
	state.Pickups, err = readPickups(ctx, tx, workspaceID, false)
	return state, err
}

// ConfirmPurchases stores the reviewed trip and appends all actual purchase events
// in one transaction. Repeating an identical review is safe; changing its payload conflicts.
func (r *sqliteRepository) ConfirmPurchases(ctx context.Context, workspaceID, reviewID string, lines []PurchaseLine) error {
	if workspaceID == "" || reviewID == "" {
		return invalidPurchase("workspace and review id are required")
	}
	lines, payloadHash, err := canonicalPurchase(lines)
	if err != nil {
		return err
	}
	tx, err := r.beginPurchaseMutation(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var existing string
	err = tx.QueryRowContext(ctx, `SELECT payload_hash FROM shopping_purchase_reviews WHERE workspace_id=? AND review_id=?`, workspaceID, reviewID).Scan(&existing)
	if err == nil {
		if existing != payloadHash {
			return fmt.Errorf("%w: purchase review ID %q already has different recorded details", ErrPurchaseConflict, reviewID)
		}
		return tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := validateManualPurchases(ctx, tx, workspaceID, lines, false); err != nil {
		return err
	}
	if err := claimPickups(ctx, tx, workspaceID, lines); err != nil {
		return err
	}
	created := r.clock.Now().UTC().Format(time.RFC3339Nano)
	if err := storePurchase(ctx, tx, workspaceID, reviewID, payloadHash, lines, created, created); err != nil {
		return err
	}
	return tx.Commit()
}

func canonicalPurchase(lines []PurchaseLine) ([]PurchaseLine, string, error) {
	if len(lines) == 0 {
		return nil, "", invalidPurchase("purchase review must include reviewed rows")
	}
	lines = append([]PurchaseLine(nil), lines...)
	sort.Slice(lines, func(i, j int) bool { return lines[i].Key < lines[j].Key })
	seen := map[string]bool{}
	for i, line := range lines {
		if line.Key == "" || line.ItemID == "" || line.Unit == "" || seen[line.Key] {
			return nil, "", invalidPurchase("purchase review rows require unique keys, item ids, and units")
		}
		seen[line.Key] = true
		if line.Omitted {
			lines[i].PickupID = ""
			continue
		}
		if comparison, err := decimalx.Compare(line.Amount, decimalx.KnownInt(0)); err != nil || comparison <= 0 {
			return nil, "", invalidPurchase("purchase row %q requires a positive actual quantity", line.Key)
		}
	}
	type canonicalLine struct {
		Key, ItemID, Amount, Unit, Price string
		Omitted                          bool
		PickupID                         string `json:",omitempty"`
		PurchaseOnly                     bool   `json:",omitempty"`
	}
	canonical := make([]canonicalLine, 0, len(lines))
	for _, line := range lines {
		amount := ""
		if !line.Omitted {
			amount = line.Amount.String()
		}
		canonical = append(canonical, canonicalLine{line.Key, line.ItemID, amount, line.Unit, line.Price, line.Omitted, line.PickupID, line.PurchaseOnly})
	}
	payload, err := json.Marshal(canonical)
	if err != nil {
		return nil, "", err
	}
	digest := sha256.Sum256(payload)
	return lines, hex.EncodeToString(digest[:]), nil
}

func storePurchase(ctx context.Context, tx *sql.Tx, workspaceID, reviewID, payloadHash string, lines []PurchaseLine, receiptTime, eventTime string) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO shopping_purchase_reviews(workspace_id,review_id,payload_hash,created_at) VALUES(?,?,?,?)`, workspaceID, reviewID, payloadHash, receiptTime); err != nil {
		return err
	}
	for _, line := range lines {
		amount := ""
		if !line.Omitted {
			amount = line.Amount.String()
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO shopping_purchase_review_lines(workspace_id,review_id,line_key,item_id,amount,unit,price,omitted) VALUES(?,?,?,?,?,?,?,?)`, workspaceID, reviewID, line.Key, line.ItemID, amount, line.Unit, line.Price, boolInt(line.Omitted)); err != nil {
			return err
		}
		if err := WritePurchaseLineDetails(ctx, tx, workspaceID, reviewID, PersistedLine{
			Key: line.Key, PickupID: line.PickupID, PurchaseOnly: line.PurchaseOnly, Label: line.Label,
		}); err != nil {
			return err
		}
		if line.Omitted {
			continue
		}
		if IsManualKey(line.Key) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM shopping_checks WHERE workspace_id=? AND line_key=?`, workspaceID, line.Key); err != nil {
				return err
			}
			continue
		}
		if line.PurchaseOnly {
			continue
		}
		if err := appendPurchaseStock(ctx, tx, workspaceID, purchaseStockEventID(reviewID, line), inventory.Purchase, "", line, eventTime); err != nil {
			return err
		}
	}
	return nil
}

func WritePurchaseLineDetails(ctx context.Context, tx *sql.Tx, workspaceID, reviewID string, line PersistedLine) error {
	if line.PickupID == "" && !line.PurchaseOnly && line.Label == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO shopping_purchase_line_details(workspace_id,review_id,line_key,pickup_id,purchase_only,label) VALUES(?,?,?,?,?,?)`,
		workspaceID, reviewID, line.Key, line.PickupID, line.PurchaseOnly, line.Label)
	return err
}

// Typed stock effects are keyed by pickup so restoring an older shopping
// snapshot cannot post the same physical acquisition under a new review ID.
func purchaseStockEventID(reviewID string, line PurchaseLine) string {
	if line.PickupID == "" {
		return purchaseEventID(reviewID, line.Key)
	}
	digest := sha256.Sum256([]byte(line.PickupID))
	return "shopping-purchase:pickup:" + hex.EncodeToString(digest[:])
}

func purchaseEventID(reviewID, lineKey string) string {
	digest := sha256.Sum256([]byte(reviewID + "\x1f" + lineKey))
	return "shopping-purchase:" + hex.EncodeToString(digest[:])
}

func appendPurchaseStock(ctx context.Context, tx *sql.Tx, workspaceID, eventID string, kind inventory.EventKind, lotID string, line PurchaseLine, created string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO inventory_events(workspace_id,event_id,kind,item_id,amount,unit,created_at,lot_id) VALUES(?,?,?,?,?,?,?,?)`, workspaceID, eventID, kind, line.ItemID, line.Amount.String(), line.Unit, created, lotID)
	return err
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

type sqliteRepository struct {
	db    SQLExecutor
	clock schedule.Clock
}

func NewSQLiteRepository(db SQLExecutor, clock schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clock}
}

func (r *sqliteRepository) Checked(ctx context.Context, workspaceID string) (map[string]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT line_key,checked FROM shopping_checks WHERE workspace_id=?`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var key string
		var checked int
		if err := rows.Scan(&key, &checked); err != nil {
			return nil, err
		}
		out[key] = checked != 0
	}
	return out, rows.Err()
}

func (r *sqliteRepository) SetChecked(ctx context.Context, workspaceID, key string, checked bool) error {
	return r.writeCheck(ctx, r.db, workspaceID, key, checked)
}

func (r *sqliteRepository) SetCheckedAtRevision(ctx context.Context, workspaceID, key string, checked bool, revision int64) error {
	tx, err := r.beginPurchaseMutation(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireChecklistPlan(ctx, tx, workspaceID, revision); err != nil {
		return err
	}
	if err := r.writeCheck(ctx, tx, workspaceID, key, checked); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *sqliteRepository) writeCheck(ctx context.Context, db shoppingWrite, workspaceID, key string, checked bool) error {
	updatedAt := r.clock.Now().UTC().Format(time.RFC3339Nano)
	if IsManualKey(key) {
		// A queued pickup can arrive after another device removed the item.
		// Treat it as already resolved so it does not block the rest of the queue.
		_, err := db.ExecContext(ctx, `INSERT INTO shopping_checks(workspace_id,line_key,checked,updated_at)
			SELECT workspace_id, line_key, ?, ? FROM shopping_manual_items
			WHERE workspace_id=? AND line_key=? AND removed=0
			ON CONFLICT(workspace_id,line_key) DO UPDATE SET checked=excluded.checked,updated_at=excluded.updated_at WHERE checked != excluded.checked`, boolInt(checked), updatedAt, workspaceID, key)
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT INTO shopping_checks(workspace_id,line_key,checked,updated_at)
		VALUES(?,?,?,?) ON CONFLICT(workspace_id,line_key) DO UPDATE SET checked=excluded.checked,updated_at=excluded.updated_at WHERE checked != excluded.checked`, workspaceID, key, boolInt(checked), updatedAt)
	return err
}
