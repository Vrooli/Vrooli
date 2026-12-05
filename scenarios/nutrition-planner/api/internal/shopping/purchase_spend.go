package shopping

import (
	"context"
	"strings"
	"time"

	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
)

type PurchaseSpend struct {
	KnownAmount             string
	PricedLines, TotalLines int32
	ByLine                  map[string]string
}

type spendTotal struct {
	amount   decimalx.Decimal
	currency string
	priced   int32
	total    int32
	mixed    bool
}

func (s *spendTotal) add(amount decimalx.Decimal, currency string) {
	s.total++
	if amount.IsUnknown() {
		return
	}
	s.priced++
	if s.priced == 1 {
		s.amount, s.currency = amount, currency
		return
	}
	if s.currency != currency {
		s.mixed = true
		return
	}
	s.amount, _ = decimalx.Add(s.amount, amount)
}

func (s spendTotal) knownAmount() string {
	if s.priced == 0 || s.mixed {
		return ""
	}
	return s.amount.String() + " " + s.currency
}

// PurchaseSpend reads the active confirmations for the requested trip dates.
// A correction replaces its source receipt while retaining the original date.
func (r *sqliteRepository) PurchaseSpend(ctx context.Context, workspaceID string, from, until time.Time) (PurchaseSpend, error) {
	query := `SELECT l.line_key,l.price
		FROM shopping_purchase_reviews r
		JOIN shopping_purchase_review_lines l USING(workspace_id,review_id)
		LEFT JOIN shopping_purchase_recoveries c USING(workspace_id,review_id)
		WHERE r.workspace_id=? AND c.review_id IS NULL AND l.omitted=0`
	args := []any{workspaceID}
	if !until.IsZero() {
		query += ` AND RTRIM(r.created_at,'Z') >= ? AND RTRIM(r.created_at,'Z') < ?`
		args = append(args, receiptTimeBound(from), receiptTimeBound(until))
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return PurchaseSpend{}, err
	}
	defer rows.Close()
	var summary spendTotal
	byLine := map[string]spendTotal{}
	for rows.Next() {
		var key, price string
		if err := rows.Scan(&key, &price); err != nil {
			return PurchaseSpend{}, err
		}
		amount, currency := parseReceiptPrice(price)
		summary.add(amount, currency)
		line := byLine[key]
		line.add(amount, currency)
		byLine[key] = line
	}
	if err := rows.Err(); err != nil {
		return PurchaseSpend{}, err
	}
	result := PurchaseSpend{
		KnownAmount: summary.knownAmount(), PricedLines: summary.priced, TotalLines: summary.total,
		ByLine: make(map[string]string, len(byLine)),
	}
	for key, line := range byLine {
		if line.priced == line.total {
			result.ByLine[key] = line.knownAmount()
		}
	}
	return result, nil
}

func receiptTimeBound(t time.Time) string {
	return strings.TrimSuffix(t.UTC().Format(time.RFC3339Nano), "Z")
}

func parseReceiptPrice(price string) (decimalx.Decimal, string) {
	return cost.ParseReceiptPrice(price)
}
