package metrics

import "landing-page-business-suite-api/internal/stripefacts"

// Signed, processed notifications are the authority for Stripe mode. An
// unknown or conflicting mode stays NULL, including legacy rows with no match.
const stripeSubscriptionModes = `
WITH mode_evidence AS (
	SELECT stripe_object_id AS subscription_id, livemode, true AS recurring_evidence
	FROM stripe_webhook_events
	WHERE status = 'processed' AND event_type IN ('customer.subscription.created', 'customer.subscription.updated', 'customer.subscription.deleted')
	UNION ALL
	SELECT c.subscription_id, e.livemode, p.amount_minor IS NOT NULL
	FROM stripe_webhook_events e JOIN checkout_sessions c ON c.session_id = e.stripe_object_id
	LEFT JOIN stripe_checkout_payment_evidence p ON p.stripe_event_id = e.stripe_event_id
	WHERE e.status = 'processed' AND e.event_type IN ('checkout.session.completed', 'checkout.session.async_payment_succeeded')
		AND NULLIF(c.subscription_id, '') IS NOT NULL
), stripe_subscription_modes AS (
	SELECT subscription_id, CASE WHEN bool_and(livemode) THEN true WHEN NOT bool_or(livemode) THEN false END AS livemode,
		bool_or(recurring_evidence) AS recurring_evidence
	FROM mode_evidence GROUP BY subscription_id
)`

const stripeCheckoutEvidence = stripefacts.CheckoutEvidence
