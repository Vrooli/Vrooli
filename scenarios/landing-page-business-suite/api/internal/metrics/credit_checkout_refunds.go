package metrics

import (
	"time"

	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
)

// Credit checkout refunds are backed by the funding owner's applied reversal
// events. Count a paid checkout once even if Stripe emits several partial
// refunds, duplicate events, or events out of order.
func (s *Service) creditCheckoutRefunds(start, end time.Time) ([]*lpbsv1.CommerceFunnel, error) {
	rows, err := s.db.Query(stripeCheckoutEvidence+`, owned_credit_checkouts AS (
		SELECT e.livemode, e.amount_minor IS NOT NULL AND e.paid_at < $2 AS paid,
			EXISTS (
				SELECT 1 FROM credit_funding_lots lot
				JOIN funding_provider_events reversal ON reversal.livemode=lot.livemode
				JOIN stripe_webhook_events receipt ON receipt.stripe_event_id=reversal.event_id AND receipt.livemode=reversal.livemode
				WHERE lot.provider='stripe' AND lot.livemode=e.livemode AND lot.provider_ref=e.payment_intent_id
					AND receipt.event_type='charge.refunded' AND receipt.status='processed' AND receipt.processed_at < $2
					AND NULLIF(reversal.payload->'object'->>'amount_refunded','')::bigint > 0
					AND (COALESCE(reversal.payload->'object'->'payment_intent'->>'id',
						reversal.payload->'object'->>'payment_intent')=lot.provider_ref
						OR reversal.payload->'object'->>'id'=lot.provider_ref2)
			) AS refunded
		FROM checkout_sessions c JOIN stripe_checkout_evidence e ON e.session_id=c.session_id AND e.livemode IS NOT NULL
		WHERE c.created_at >= $1 AND c.created_at < $2 AND c.session_type='credits_topup'
	)
	SELECT livemode,COUNT(*),COUNT(*) FILTER(WHERE paid),COUNT(*) FILTER(WHERE paid AND refunded)
	FROM owned_credit_checkouts GROUP BY livemode ORDER BY livemode`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cohorts []*lpbsv1.CommerceFunnel
	for rows.Next() {
		var live bool
		var started, paid, refunded int64
		if err := rows.Scan(&live, &started, &paid, &refunded); err != nil {
			return nil, err
		}
		mode := "test"
		if live {
			mode = "live"
		}
		cohorts = append(cohorts, &lpbsv1.CommerceFunnel{Key: "credit-top-up", Mode: mode, RefundedOrders: &refunded, Steps: []*lpbsv1.FunnelStep{
			funnelStage("started", "Credit checkouts started", started, "", 0),
			funnelStage("paid", "Paid with signed receipt", paid, "started", started),
		}})
	}
	return cohorts, rows.Err()
}
