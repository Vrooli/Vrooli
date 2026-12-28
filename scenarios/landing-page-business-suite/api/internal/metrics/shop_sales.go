package metrics

import (
	"context"
	"database/sql"
	"time"
)

type ShopTotal struct {
	App      string `json:"app"`
	Shop     string `json:"shop"`
	Currency string `json:"currency"`
	Live     bool   `json:"live"`
	Orders   int64  `json:"orders"`
	Gross    int64  `json:"gross"`
	Fees     *int64 `json:"fees,omitempty"`
	Matched  int64  `json:"matched"`
}
type Activity struct {
	App       string `json:"app"`
	Downloads int64  `json:"downloads"`
	Updates   int64  `json:"updates"`
}
type CheckoutCohort struct {
	App     string `json:"app"`
	Shop    string `json:"shop"`
	Started int64  `json:"started"`
	Paid    int64  `json:"paid"`
}

type Sales struct {
	Checkouts  []CheckoutCohort `json:"checkouts"`
	Activity   []Activity       `json:"activity"`
	Month      string           `json:"month"`
	Sales      []ShopTotal      `json:"sales"`
	Unassigned int64            `json:"unassigned"`
}

// ShopSales counts signed initial checkout payments once per session in the
// month LPBS processed them. Renewals, app opens, fees and payouts cannot be
// inferred from a checkout. Missing historical attribution stays unassigned.
func ShopSales(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, bundle string, start time.Time) (Sales, error) {
	result := Sales{Checkouts: []CheckoutCohort{}, Month: start.Format("2006-01"), Sales: []ShopTotal{}, Activity: []Activity{}}
	rows, err := db.QueryContext(ctx, stripeCheckoutEvidence+`
 SELECT COALESCE(c.metadata->>'app_key',''),COALESCE(c.metadata->>'shop',''),
 e.currency,e.livemode,COUNT(*),SUM(e.amount_minor),
 CASE WHEN COUNT(f.transaction_id)=COUNT(*) THEN SUM(f.fee_minor) END,
 COUNT(*) FILTER(WHERE c.amount_cents=e.amount_minor AND c.status='complete' AND LOWER(c.metadata->>'currency')=e.currency)
 FROM checkout_sessions c JOIN stripe_checkout_evidence e ON e.session_id=c.session_id
 LEFT JOIN stripe_checkout_fees f ON f.session_id=e.session_id AND f.livemode=e.livemode
 AND f.amount_minor=e.amount_minor AND f.currency=e.currency AND f.payment_intent_id=e.payment_intent_id
 WHERE e.amount_minor IS NOT NULL AND e.livemode IS NOT NULL
 AND e.paid_at >= $1 AND e.paid_at < $2 AND c.metadata->>'bundle_key'=$3
 GROUP BY 1,2,3,4 ORDER BY 4,3,1,2`, start, start.AddDate(0, 1, 0), bundle)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var row ShopTotal
		if err := rows.Scan(&row.App, &row.Shop, &row.Currency, &row.Live, &row.Orders, &row.Gross, &row.Fees, &row.Matched); err != nil {
			return result, err
		}
		if row.App == "" || row.Shop != "website" {
			result.Unassigned += row.Orders
			continue
		}
		result.Sales = append(result.Sales, row)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	// Delivery is counted independently of Stripe mode. These are events,
	// not unique visitors, installations or conversion percentages.
	events, err := db.QueryContext(ctx, `SELECT app_key,
 COUNT(*) FILTER(WHERE event_type='download_authorized'),
 COUNT(*) FILTER(WHERE event_type='update_download')
 FROM delivery_events WHERE bundle_key=$3 AND created_at >= $1 AND created_at < $2
 AND event_type IN ('download_authorized','update_download')
 GROUP BY app_key ORDER BY app_key`, start, start.AddDate(0, 1, 0), bundle)
	if err != nil {
		return result, err
	}
	defer events.Close()
	for events.Next() {
		var row Activity
		if err := events.Scan(&row.App, &row.Downloads, &row.Updates); err != nil {
			return result, err
		}
		result.Activity = append(result.Activity, row)
	}
	if err := events.Err(); err != nil {
		return result, err
	}
	// Starts own the month, including sessions paid across a month boundary.
	// Abandoned sessions have no webhook. Use Stripe's creation response for
	// mode and amount due, and only signed evidence for the numerator.
	cohorts, err := db.QueryContext(ctx, stripeCheckoutEvidence+`
 SELECT c.metadata->>'app_key', c.metadata->>'shop', COUNT(*),
 COUNT(*) FILTER (WHERE e.livemode AND e.amount_minor > 0
    AND e.paid_at >= c.created_at AND e.paid_at < c.created_at + interval '24 hours')
 FROM checkout_sessions c
 LEFT JOIN stripe_checkout_evidence e ON e.session_id=c.session_id
 WHERE c.created_at >= $1 AND c.created_at < $2
 AND c.created_at <= CURRENT_TIMESTAMP - interval '24 hours'
 AND c.metadata->>'bundle_key'=$3 AND btrim($3)<>''
 AND c.metadata->>'shop'='website'
 AND jsonb_typeof(c.metadata->'app_key')='string' AND btrim(c.metadata->>'app_key')<>''
 AND c.metadata @> '{"stripe_live":true}'
 AND jsonb_typeof(c.metadata->'stripe_amount_due')='number'
 AND c.metadata->'stripe_amount_due' > '0'::jsonb
 AND c.amount_cents > 0 AND c.session_id ~ '^cs_live_.+'
 AND NOT (c.metadata ? 'lpbs_py1_test_run_id')
 AND (e.session_id IS NULL OR e.livemode)
 GROUP BY 1,2 ORDER BY 1,2`, start, start.AddDate(0, 1, 0), bundle)
	if err != nil {
		return result, err
	}
	defer cohorts.Close()
	for cohorts.Next() {
		var row CheckoutCohort
		if err := cohorts.Scan(&row.App, &row.Shop, &row.Started, &row.Paid); err != nil {
			return result, err
		}
		result.Checkouts = append(result.Checkouts, row)
	}
	return result, cohorts.Err()
}
