package metrics

import (
	"time"

	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
)

// Each visit belongs to an explicit site, offer and version. Order events
// without an acquisition link never dilute a website's conversion rate.
func (s *Service) commerceAcquisition(start, end time.Time) ([]*lpbsv1.CommerceFunnel, error) {
	rows, err := s.db.Query(`
		WITH events AS (
			SELECT session_id, event_type, created_at, COALESCE(NULLIF(referrer_kind,''),'unknown') AS referrer,
				event_data->>'commerce_site' AS site, event_data->>'commerce_offer' AS offer,
				event_data->>'commerce_version' AS version
			FROM metrics_events
			WHERE traffic_class='internal' AND variant_slug='test-commerce' AND created_at >= $1 AND created_at < $2
		), flow AS (
			SELECT views.site, views.offer, views.version, views.referrer, cta.at IS NOT NULL AS clicked,
				outcome.orders, outcome.paid, outcome.reconciled, outcome.delivered
			FROM events views
			LEFT JOIN LATERAL (SELECT min(clicks.created_at) AS at FROM events clicks
				WHERE clicks.event_type='click' AND clicks.site=views.site AND clicks.offer=views.offer AND clicks.version=views.version
					AND clicks.session_id=views.session_id AND clicks.created_at >= views.created_at) cta ON true
			LEFT JOIN LATERAL (
				SELECT count(*) AS orders,
					bool_or(events.captured) AS paid,
					bool_or(events.captured AND events.reconciled) AS reconciled,
					bool_or(events.captured AND events.reconciled AND events.issued) AS delivered
				FROM service_order_acquisition acquisition
				JOIN service_orders o ON o.id=acquisition.order_id
				LEFT JOIN LATERAL (`+serviceOrderFunnelEvents+`) events ON true
				WHERE o.mode='sandbox' AND acquisition.site_key=views.site
					AND acquisition.visit_id::text=views.session_id AND o.offer_id=views.offer
					AND o.offer_version::text=views.version AND o.created_at >= cta.at AND o.created_at < $2
			) outcome ON true
			WHERE views.event_type='page_view' AND views.site IS NOT NULL AND views.offer IS NOT NULL AND views.version IS NOT NULL
		)
		SELECT site,offer,version,referrer,COUNT(*),COUNT(*) FILTER(WHERE clicked),COUNT(*) FILTER(WHERE orders > 0),
			COUNT(*) FILTER(WHERE paid),COUNT(*) FILTER(WHERE reconciled),COUNT(*) FILTER(WHERE delivered)
		FROM flow GROUP BY site,offer,version,referrer ORDER BY site,offer,version,referrer`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cohorts := make(map[string]*lpbsv1.CommerceFunnel)
	var funnels []*lpbsv1.CommerceFunnel
	for rows.Next() {
		var site, offer, version, referrer string
		var visits, clicks, orders, paid, reconciled, delivered int64
		if err := rows.Scan(&site, &offer, &version, &referrer, &visits, &clicks, &orders, &paid, &reconciled, &delivered); err != nil {
			return nil, err
		}
		key := "acquisition:" + site + ":" + offer + ":" + version
		funnel := cohorts[key]
		if funnel == nil {
			funnel = &lpbsv1.CommerceFunnel{Key: key, Mode: "test", ReferrerCounts: make(map[string]int64), Steps: []*lpbsv1.FunnelStep{
				funnelStage("started", "Offer visits", 0, "", 0),
				funnelStage("cta", "Clicked checkout", 0, "started", 0),
				funnelStage("order", "Started a test order", 0, "cta", 0),
				funnelStage("paid", "Test payment captured", 0, "order", 0),
				funnelStage("reconciled", "Reconciled in test ledger", 0, "paid", 0),
				funnelStage("delivered", "Verified result issued", 0, "reconciled", 0),
			}}
			cohorts[key] = funnel
			funnels = append(funnels, funnel)
		}
		funnel.ReferrerCounts[referrer] += visits
		counts := [...]int64{visits, clicks, orders, paid, reconciled, delivered}
		for i, count := range counts {
			funnel.Steps[i].Value += count
			if i > 0 {
				funnel.Steps[i].Denominator += counts[i-1]
			}
		}
	}
	return funnels, rows.Err()
}
