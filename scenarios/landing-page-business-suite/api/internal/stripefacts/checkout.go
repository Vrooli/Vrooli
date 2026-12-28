// Package stripefacts defines the receipt rules shared by commerce and reporting.
package stripefacts

// Multiple signed events for one Checkout Session count once. Conflicting
// mode, amount, or currency cannot contribute to a cash figure.
const CheckoutEvidence = `
WITH stripe_checkout_evidence AS (
	SELECT e.stripe_object_id AS session_id,
		CASE WHEN bool_and(e.livemode) THEN true WHEN NOT bool_or(e.livemode) THEN false END AS livemode,
		COUNT(DISTINCT (p.amount_minor, p.currency)) FILTER (WHERE p.amount_minor IS NOT NULL) AS payment_facts,
		CASE WHEN COUNT(DISTINCT (p.amount_minor, p.currency)) FILTER (WHERE p.amount_minor IS NOT NULL) = 1
			THEN MIN(p.amount_minor) END AS amount_minor,
		MIN(p.currency) AS currency,
		CASE WHEN COUNT(DISTINCT p.payment_intent_id)=1 THEN min(p.payment_intent_id) END AS payment_intent_id,
		MIN(e.processed_at) FILTER (WHERE p.amount_minor IS NOT NULL) AS paid_at
	FROM stripe_webhook_events e
	LEFT JOIN stripe_checkout_payment_evidence p ON p.stripe_event_id = e.stripe_event_id
	WHERE e.status = 'processed' AND e.event_type IN ('checkout.session.completed', 'checkout.session.async_payment_succeeded')
	GROUP BY e.stripe_object_id
)`
