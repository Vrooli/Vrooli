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

// A verified paid subscription cycle has independent invoice identity.
// Initial invoices and plan changes have no cycle evidence. Grouping by
// invoice keeps retry notifications from duplicating retained revenue.
const PaidCycles = `
SELECT e.stripe_object_id AS invoice_id, MIN(i.subscription_id) AS subscription_id,
       MIN(i.paid_at) AS paid_at, MIN(i.amount_minor) AS amount_minor, MIN(i.currency) AS currency
FROM stripe_cycle_payment_evidence i JOIN stripe_webhook_events e USING(stripe_event_id)
WHERE e.status = 'processed' AND e.event_type = 'invoice.paid' AND e.stripe_object_id <> ''
GROUP BY e.stripe_object_id
HAVING bool_and(e.livemode) AND COUNT(DISTINCT (i.subscription_id, i.amount_minor, i.currency, i.paid_at)) = 1
`
