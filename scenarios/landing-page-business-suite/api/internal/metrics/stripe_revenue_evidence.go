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

// Keep the checkout identity until after selecting the earliest payment.
// The traffic breakdown and account series use the same buyer population.
const paidSubscriptions = stripeCheckoutEvidence + `, modes AS (
    ` + stripeSubscriptionModes + ` SELECT * FROM stripe_subscription_modes
), paid_subscriptions AS (
    SELECT c.subscription_id, c.visitor_id, c.completed_at, e.paid_at
    FROM checkout_sessions c JOIN stripe_checkout_evidence e USING (session_id)
    WHERE c.session_type = 'subscription' AND e.livemode IS TRUE AND e.amount_minor > 0
)`

const firstSubscriptionPayments = paidSubscriptions + `, first_paid AS (
    SELECT subscription_id, MIN(paid_at) AS paid_at FROM paid_subscriptions GROUP BY subscription_id
)`

// Never attribute a later purchase when the first visit is missing. If two
// simultaneous first payments disagree on visitor, count the account only
// in the overall series. A canceled subscription still records a first sale.
const suiteBuyers = paidSubscriptions + `, ranked_payments AS (
    SELECT s.business_account_id, p.*,
        MIN(p.paid_at) OVER (PARTITION BY s.business_account_id) AS first_at
    FROM subscriptions s
    JOIN modes m ON m.subscription_id = s.subscription_id AND m.livemode IS TRUE
    JOIN paid_subscriptions p ON p.subscription_id = s.subscription_id
    WHERE NULLIF(BTRIM(s.business_account_id), '') IS NOT NULL
      AND s.bundle_key IN ('business_suite', 'business-suite')
), buyers AS (
    SELECT business_account_id, first_at, MIN(completed_at) AS completed_at,
        CASE WHEN COUNT(DISTINCT visitor_id) = 1 AND COUNT(visitor_id) = COUNT(*)
             THEN MIN(NULLIF(BTRIM(visitor_id), '')) END AS visitor_id
    FROM ranked_payments WHERE paid_at = first_at
    GROUP BY business_account_id, first_at
)`

const firstPaidSuiteAccounts = suiteBuyers + `
SELECT date_trunc('day', first_at), COUNT(*)
FROM buyers WHERE first_at >= $1 AND first_at <= $2 GROUP BY 1 ORDER BY 1`

const subscriptionCohortQuery = firstSubscriptionPayments + `, paid_cycles AS (
	SELECT MIN(i.subscription_id) AS subscription_id, MIN(i.paid_at) AS paid_at
	FROM stripe_cycle_payment_evidence i JOIN stripe_webhook_events e USING(stripe_event_id)
	WHERE e.status = 'processed' AND e.event_type = 'invoice.paid' AND e.stripe_object_id <> ''
	GROUP BY e.stripe_object_id
	HAVING bool_and(e.livemode) AND COUNT(DISTINCT (i.subscription_id, i.amount_minor, i.currency, i.paid_at)) = 1
)
SELECT COUNT(*) FILTER (WHERE p.paid_at BETWEEN $1 AND $2),
		COUNT(*) FILTER (WHERE s.status = 'trialing' AND s.created_at BETWEEN $1 AND $2),
		COUNT(*) FILTER (WHERE p.paid_at >= $3 AND p.paid_at < $4),
		COUNT(*) FILTER (WHERE p.paid_at >= $3 AND p.paid_at < $4 AND s.status = 'active'),
	COUNT(*) FILTER (WHERE p.paid_at >= $3 AND p.paid_at < $4 AND EXISTS (
		SELECT 1 FROM paid_cycles i WHERE i.subscription_id = s.subscription_id AND i.paid_at > p.paid_at AND i.paid_at <= $2))
FROM subscriptions s
	JOIN modes m ON m.subscription_id = s.subscription_id AND m.livemode IS TRUE
	LEFT JOIN first_paid p ON p.subscription_id = s.subscription_id`
