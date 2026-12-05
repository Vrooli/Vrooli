package metrics

import (
	"time"

	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
)

const serviceOrderFunnelEvents = `
	SELECT bool_or(event_kind IN ('verification_passed','capture_requested','capture')) AS verified,
		bool_or(event_kind = 'capture') AS captured,
		bool_or(event_kind IN ('ledger_reconciled','treasury_ledger_receipt')) AS reconciled,
		bool_or(event_kind = 'result_issued') AS issued
	FROM service_order_events WHERE order_id=o.id AND created_at < $2`

// commerceFunnels reports order cohorts by creation time. The Stripe receipt
// joins exclude unauthenticated events and avoid counting webhook replays.
// Service orders only support sandbox mode and have an independent lifecycle.
func (s *Service) commerceFunnels(start, end time.Time) ([]*lpbsv1.CommerceFunnel, error) {
	rows, err := s.db.Query(stripeCheckoutEvidence+`, bundle_checkouts AS (
		SELECT CASE WHEN e.livemode IS FALSE OR (e.session_id IS NULL AND left(c.session_id, 8) = 'cs_test_') THEN 'test' ELSE 'live' END AS mode,
			c.completed_at < $2 AND c.status = 'complete' AS completed,
			CASE WHEN e.amount_minor IS NOT NULL THEN e.paid_at
				WHEN COALESCE(e.payment_facts,0)=0 THEN r.created_at END AS qualified_paid_at,
			r.money_ledger_status = 'posted' AND r.posted_at < $2 AS reconciled,
			sub.created_at < $2 AS activated
		FROM checkout_sessions c
		LEFT JOIN stripe_checkout_evidence e ON e.session_id=c.session_id
		LEFT JOIN py1_test_economic_receipts r ON r.checkout_session_id = c.session_id
		LEFT JOIN subscriptions sub ON sub.subscription_id = c.subscription_id
		WHERE c.created_at >= $1 AND c.created_at < $2
			AND c.session_type = 'subscription'
			AND c.metadata->>'bundle_key' IN ('business-suite', 'business_suite')
			AND (e.livemode IS NOT NULL OR (e.session_id IS NULL AND left(c.session_id, 8) IN ('cs_test_', 'cs_live_')))
	)
	SELECT mode, COUNT(*), COUNT(*) FILTER(WHERE completed),
		COUNT(*) FILTER(WHERE completed AND qualified_paid_at < $2),
		COUNT(*) FILTER(WHERE completed AND qualified_paid_at < $2 AND reconciled),
		COUNT(*) FILTER(WHERE completed AND qualified_paid_at < $2 AND activated)
	FROM bundle_checkouts GROUP BY mode ORDER BY mode`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	funnels := make([]*lpbsv1.CommerceFunnel, 0)
	for rows.Next() {
		var mode string
		var started, completed, paid, reconciled, activated int64
		if err := rows.Scan(&mode, &started, &completed, &paid, &reconciled, &activated); err != nil {
			return nil, err
		}
		funnel := &lpbsv1.CommerceFunnel{Key: "business-suite", Mode: mode, Steps: []*lpbsv1.FunnelStep{
			funnelStage("started", "Checkouts started", started, "", 0),
			funnelStage("completed", "Checkout completed", completed, "started", started),
		}}
		if mode == "test" {
			funnel.Steps = append(funnel.Steps,
				funnelStage("paid", "Paid with signed test receipt", paid, "completed", completed),
				funnelStage("reconciled", "Reconciled in test ledger", reconciled, "paid", paid),
				funnelStage("delivered", "Subscription provisioned", activated, "paid", paid),
			)
		}
		funnels = append(funnels, funnel)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	services, err := s.db.Query(`
		SELECT o.offer_id, COUNT(*),
			COUNT(*) FILTER (WHERE events.verified),
			COUNT(*) FILTER (WHERE events.captured),
			COUNT(*) FILTER (WHERE events.reconciled),
			COUNT(*) FILTER (WHERE events.issued)
		FROM service_orders o
		LEFT JOIN LATERAL (`+serviceOrderFunnelEvents+`) events ON TRUE
		WHERE o.mode = 'sandbox' AND o.created_at >= $1 AND o.created_at < $2
		GROUP BY o.offer_id
		ORDER BY o.offer_id`, start, end)
	if err != nil {
		return nil, err
	}
	defer services.Close()
	for services.Next() {
		var offer string
		var started, verified, paid, reconciled, issued int64
		if err := services.Scan(&offer, &started, &verified, &paid, &reconciled, &issued); err != nil {
			return nil, err
		}
		funnels = append(funnels, &lpbsv1.CommerceFunnel{Key: offer, Mode: "test", Steps: []*lpbsv1.FunnelStep{
			funnelStage("started", "Service orders started", started, "", 0),
			funnelStage("verified", "Result verified", verified, "started", started),
			funnelStage("paid", "Captured in test mode", paid, "verified", verified),
			funnelStage("reconciled", "Reconciled in test ledger", reconciled, "paid", paid),
			funnelStage("delivered", "Verified result issued", issued, "reconciled", reconciled),
		}})
	}
	return funnels, services.Err()
}

func funnelStage(key, label string, value int64, baseKey string, base int64) *lpbsv1.FunnelStep {
	return &lpbsv1.FunnelStep{Key: key, Label: label, Value: value, DenominatorKey: baseKey, Denominator: base}
}
