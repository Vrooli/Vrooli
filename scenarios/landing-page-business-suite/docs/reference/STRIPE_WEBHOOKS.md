---
title: "Stripe Webhooks & Signing Secret"
description: "Set up the webhook endpoint and signing secret used by this template"
category: "operational"
order: 13
audience: ["developers", "operators"]
---

# Stripe Webhooks & Signing Secret

The Stripe webhook signing secret (`whsec_...`) is required to verify events in `POST /api/v1/webhooks/stripe`. Without it, the app rejects webhook calls and subscription/credits data will not sync.

## LPBS commerce environment policy

LPBS uses `https://vrooli.com` as its canonical origin. Configure that value
through the scenario's `PUBLIC_BASE_URL` setting and the credential-authority
entry `vrooli/landing-page-business-suite/public-base-url`; do not put a
customer email, Stripe secret, or webhook secret in source or browser code.

Stripe test and live mode are separate environments. Set `STRIPE_MODE=test` or
`STRIPE_MODE=live` at runtime. The publishable key, server key, webhook
endpoint/secret, customer, product, price, and coupon must all come from the
same mode. Test mode reads the strict authority fields
`stripe-test-publishable-key`, `stripe-test-secret-key`, and
`stripe-test-webhook-secret`; it never falls back to live credentials. Live
mode reads the corresponding `stripe-live-*` fields and temporarily falls back
to the legacy fields during migration. When `STRIPE_MODE` is absent, LPBS uses
the live-mode migration behavior. Test acceptance uses:

```text
https://vrooli.com/api/v1/webhooks/stripe
```

with test-mode credentials and test-mode catalog records. The live credentials
and live catalog remain readiness-only until an operator explicitly approves
live payment activity. Never use the live key to create test products or
prices.

The catalog is mode-bound as well as the credentials. For test acceptance,
point `STRIPE_PLANS_PATH` at a separately provisioned catalog whose bundle has
`"environment": "test"` (and set `BUNDLE_ENVIRONMENT=test`). The production
`.vrooli/plans.json` contains live price IDs and must not be used in test mode.
LPBS fails closed when an explicit `STRIPE_MODE` and the catalog environment do
not match. Live mode uses the production catalog by default.

Credit top-ups are one-time, non-expiring purchases. The production catalog
policy requires fixed `$10`, `$50`, and `$100` top-up prices, calculated with
the bundle's default `credits_per_usd` conversion of `1,000,000` internal
credits per USD (`1,000` displayed credits per USD). A top-up is accepted only
when its Stripe price is imported through the LPBS catalog path and its signed
checkout event is applied once to the account wallet.

## Refunds and disputes

A support request starts a review. It does not issue a refund or cancel a
subscription. For a signed `charge.refunded` notification the service checks
one-time purchases first, then matches funding by payment or charge in the
same mode. For a matched credit purchase, reconcile the cumulative refunded
amount, the remaining credit lot, any consumption and the Money Ledger
posting before considering a manual adjustment. Check for a pending outbox
delivery if the posting is missing. Replaying a partial refund must preserve
the original posting ID. Do not debit the buyer twice. A standalone
`refund.created` notification does not run this handler.

See [the event dispatcher](../../api/internal/commerce/stripe_webhook_service.go),
[funding reversals](../../api/internal/commerce/funding_reversal.go) and
[the posting replay test](../../api/journeytest/funding_ledger_test.go).

## Required events

For the complete checkout, subscription and funding flows, compare the
endpoint in each mode with these events handled by the service.

- `checkout.session.completed`, `checkout.session.async_payment_succeeded`
- `customer.updated`, `customer.subscription.created`, `customer.subscription.updated`, `customer.subscription.deleted`
- `customer.subscription.pending_update_applied`, `customer.subscription.pending_update_expired`
- `invoice.paid`, `invoice.payment_failed`
- `charge.refunded`
- `charge.dispute.created`, `charge.dispute.updated`, `charge.dispute.closed`, `charge.dispute.funds_withdrawn`, `charge.dispute.funds_reinstated`
- `radar.early_fraud_warning.created`, `radar.early_fraud_warning.updated`

Other valid signed events can be acknowledged without a domain handler.
Verify the actual wallet, entitlement and posting in the intended environment.
An HTTP acknowledgement alone cannot prove a reversal.

## When a webhook does not come

LPBS also asks Stripe about a checkout it has no outcome for. A paid answer runs
through the same receipt and handlers as a signed webhook, so a payment counts
once whichever way it arrives, and a refund or lost dispute already made is
taken back in the same step. It asks:

- when the buyer returns from Stripe (the success URL carries
  `session_id={CHECKOUT_SESSION_ID}`, and the page posts it to
  `POST /api/v1/checkout/confirm`);
- when a signed-in buyer or their app reads `GET /api/v1/entitlements`;
- once a minute, spaced out as the checkout ages (at most hourly).

One checkout is asked about at most every 15 seconds. Lapsed checkouts and
open checkouts older than 14 days are excluded from confirmation. Renewals,
cancellations and later refunds still arrive by webhook. The restricted key needs the read permissions listed in
[Stripe Restricted Keys](STRIPE_RESTRICTED_KEYS.md).

## Processing fees

Once a minute, after checking open sessions, the server spends up to 15 seconds
checking fees for up to ten completed website checkouts. This includes sales
first confirmed by webhook. A processed payment receipt must identify a single
payment intent, amount, currency and mode. Only sales attributed to an app in
the active bundle and mode qualify. An unknown key mode disables this check.

The server claims work in PostgreSQL before asking Stripe for the checkout
with its charge and balance transaction. If the fee is missing, the first
retry is due in five minutes. Later intervals grow fourfold up to one day.
The schedule survives restarts. A verified fee ends retries. No fee check can
grant or revoke access, issue a refund or create a payment.

A restricted key may be able to confirm a checkout without being able to
read its balance transaction. In that case the customer keeps access and
the report stays gross. Look for `checkout_fees_unavailable` in the provider
logs when Stripe reads fail. The report never exposes payment identifiers.

## Create the signing secret

1. Stripe Dashboard → **Developers → Webhooks**.  
2. Click **+ Add endpoint** (or edit the existing one).  
3. Endpoint URL: `https://<your-domain>/api/v1/webhooks/stripe`  
   - Local: `stripe listen --forward-to http://localhost:${API_PORT}/api/v1/webhooks/stripe`  
4. Select the events above and save.  
5. Stripe shows a **Signing secret** (`whsec_...`). Copy it and provision it in the LPBS credential authority.

## Wire it into the app

Set via admin portal (**Billing → Stripe → Webhook Secret**) or the governed credential command:
- `vrooli credentials provision --identity vrooli/landing-page-business-suite --field stripe-webhook-secret`

For test mode, provision `stripe-test-webhook-secret`; for an explicit live
configuration, provision `stripe-live-webhook-secret`. The publishable and
server keys use the matching `stripe-test-*` or `stripe-live-*` fields.

### How it’s used

- Loaded by `StripeService` through the credential-authority-backed payment-settings seam and cached at startup/refresh.
- Verified in `VerifyWebhookSignature` before any webhook event is processed. Missing or invalid secrets cause the endpoint to return an error and drop the event.

## Validation checklist

- With `stripe listen` forwarding locally, run `stripe trigger checkout.session.completed`; the webhook should return 200 (not signature error).  
- Admin “Stripe Configuration” card shows Webhook Secret as set.  
- Subscription status updates after webhook events (check `/api/v1/subscription/verify` if needed).

## Rotation

- Regenerate the signing secret on the webhook endpoint page, then update the app (admin form or env).  
- Keep separate webhook endpoints and secrets for test vs. live mode.  
- Remove old endpoints/secrets once the new one is live.

## One-time household licenses

A `household_license` price uses the `household` plan tier and a fixed
`one_time` amount. Declare one app in the price's `metadata.app_entitlements`
and list the purchased features there. The checkout saves that declaration at
purchase time. This code ships without an active household price.

Image Tools reads the shop's public `PricingService.GetPricing` catalog
when an owner checks the price. A compatible price must be displayed,
belong to the public bundle, grant `batch` for `image-tools` and include
no credits, introductory offer, variable amount or limits. The app only
quotes currencies with two decimal places. Only one such offer can be
displayed. Test catalogs carry a test label in both apps.

The app opens `/checkout` with `price_id`, `household_app=image-tools`
and `feature=batch`. Checkout reads the catalog again. If the plan still
matches, it shows the buyer the one-time price and waits for confirmation.
The API rejects retired household prices for new sessions. A cancellation
returns to review without starting a second checkout. Success returns to
`/thank-you`, where **Find my license** links to
`/account?household=image-tools`. These URLs only guide navigation. A
successful redirect cannot activate a license. The signed-in buyer can
recheck a delayed order or contact support from Account.

A signed, paid Checkout session must match the original amount and currency
and include a payment intent and customer email. The handler records the
payment evidence before Account can offer a download. A replay of the same
session cannot replace the original purchase. These purchases contribute no
subscription or hosted credit balance.

Account uses the authenticated `AccountService.GetHouseholdLicense` operation
with the selected app key. It signs the purchase using the existing entitlement
issuer. Each `.vrooli-license` file carries the app, its features, a receipt
identifier and a release cutoff one calendar year after UTC completion.
Existing eligible releases continue working offline after that date.

A full `charge.refunded` webhook changes future exports of that receipt to
a signed refund with no features. A partial refund leaves the purchase in
place. If another paid receipt is still active, Account offers the active one.
An offline computer learns of a refund when it imports the signed replacement.
It cannot receive a remote revocation while disconnected. See the
[Image Tools desktop import guide](../../../image-tools/docs/reference/license.md).

Run `go test . -run '^TestHouseholdPurchasePortableLicenseAndRefund$' -count=1`
in the API directory to exercise the complete path with a local provider
double, disposable signing key and isolated PostgreSQL fixture.
