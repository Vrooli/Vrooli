package metrics

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ChannelDay exposes only aggregates. Keep customer, visit and provider
// identifiers in the service that can verify the payment.
type ChannelDay struct {
	Day    string `json:"day"`
	Medium string `json:"medium"`
	Source string `json:"source"`
	Path   string `json:"path"`
	Visits int64  `json:"visits"`
	Orders int64  `json:"orders"`
}

// The medium carries the post ID through the same first-touch attribution
// tuple used by analytics and checkout. Client-side conversion events have no
// authority here. Only signed, processed, unambiguous live payments count.
func ChannelResults(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, bundle, campaign string, through time.Time) ([]ChannelDay, error) {
	start := through.UTC().Truncate(24*time.Hour).AddDate(0, 0, -6)
	rows, err := db.QueryContext(ctx, stripeCheckoutEvidence+`,
 visits AS (
  SELECT session_id,visitor_id,min(created_at) AS visited_at,
         min(utm_medium) AS medium,min(utm_source) AS source,min(landing_path) AS path
  FROM metrics_events
  WHERE event_type='page_view' AND traffic_class='human'
    AND utm_campaign=$1 AND utm_medium ~ '^cm-[1-9][0-9]{0,15}$'
    AND utm_source IN ('linkedin','x','instagram','website','youtube')
    AND landing_path LIKE '/%' AND created_at <= $3
    AND NULLIF(session_id,'') IS NOT NULL AND NULLIF(visitor_id,'') IS NOT NULL
  GROUP BY session_id,visitor_id
  HAVING count(DISTINCT (utm_medium,utm_source,landing_path))=1
 ), activity AS (
  SELECT visited_at AS happened,medium,source,path,1 AS visits,0 AS orders
  FROM visits WHERE visited_at >= $2
  UNION ALL
  SELECT e.paid_at AS happened,v.medium,v.source,v.path,0,1
  FROM checkout_sessions c
  JOIN stripe_checkout_evidence e ON e.session_id=c.session_id
  JOIN visits v ON v.session_id=c.attribution_session_id AND v.visitor_id=c.visitor_id
    AND v.medium=c.utm_medium AND v.source=c.utm_source AND v.path=c.landing_path
  WHERE c.utm_campaign=$1 AND c.metadata->>'bundle_key'=$4
    AND NOT (c.metadata ? 'lpbs_py1_test_run_id')
    AND e.livemode IS TRUE AND e.amount_minor>0
    AND v.visited_at<=c.created_at AND c.created_at<=e.paid_at
    AND e.paid_at BETWEEN $2 AND $3
 )
 SELECT to_char(happened,'YYYY-MM-DD'),medium,source,path,sum(visits),sum(orders)
 FROM activity GROUP BY 1,2,3,4 ORDER BY 1,2,3,4 LIMIT 5001`, campaign, start, through.UTC(), bundle)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	days := []ChannelDay{}
	for rows.Next() {
		var row ChannelDay
		if err := rows.Scan(&row.Day, &row.Medium, &row.Source, &row.Path, &row.Visits, &row.Orders); err != nil {
			return nil, err
		}
		if len(days) == 5000 {
			return nil, errors.New("channel results exceed the reporting limit")
		}
		days = append(days, row)
	}
	return days, rows.Err()
}
