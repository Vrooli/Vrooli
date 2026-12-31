# Commercial readiness

Decide when Channel Manager can support a paying business and what evidence would justify an offer.

## Role In Vrooli

First help the operator sell portfolio products. The useful commercial proof is a trace from a reviewed post through a customer conversation or tagged visit to an independently confirmed outcome.

## Customer / Buyer

The person preparing posts may represent a public account and work for a paying business. Verify each role separately. An authorized publisher may have no billing authority.

## Packaging

Keep local planning, manual handoffs and evidence collection available independently of paid assistance. A Business Bundle listing needs an approved catalog entry, supported distribution, server-side grants and a verified hosted purchase return. Billing and subscription changes belong to Landing Page Business Suite.

The [meter declaration](../../.vrooli/monetization.json) identifies the optional credit-backed review. Channel Manager checks the approved facts, payer and ceiling. Device Control owns the run-review feature and sends the charge through its existing credit gateway. Channel Manager must never create a second debit or infer a Business Bundle entitlement from this declaration.

## Pricing Hypothesis

No price or monthly allowance is established by the Web Studio example. Evaluate an optional Device Control AI operation using the cost per successful assisted task. Include failed attempts in the cost and distinguish spendable wallet funds from remaining allowances. Avoid introducing a second Channel Manager meter.

## Validation Plan

1. Compare usage for two verified accounts. Change selection while a request is pending. Hide the old balance immediately and ignore late responses. Sign-out must preserve local work.
2. Confirm the offer, role and entitlement with their owners. Check web and store purchase rules, renewal, expiry and a failed or canceled purchase.
3. Before a paid operation, show the exact shared inputs, payer and maximum charge. Require authorization. Verify a durable reservation, interruption recovery, settlement once per request, release of unused credit and duplicate receipt handling.
4. Reconcile the result against the same payer after reconnecting. A top-up must leave independent spending limits unchanged.

## Current Status

**Settings → Plan & credits** links this computer through Vrooli device approval, reads account memberships and shows verified usage. Hosted billing handles subscriptions, top-ups and invoices. Check the account displayed there before paying. A credit top-up does not change the monthly cap.

**What would a task cost?** reviews a failed Device Control execution. Choose manual inspection, local inference or one hosted diagnosis. The hosted route uses the [Device Control run review feature](../../../device-control/.vrooli/monetization.json) and the [AI Gateway role catalog](../../../ai-gateway/config/inference-role-catalog.json). It shares the action, issue, step, total steps, elapsed time and language. The operator sees the provider cost ceiling in USD before approval. Landing Page Business Suite owns the reservation and final debit. The provider ceiling cannot be treated as an exact wallet hold.

Only the linked owner’s default business account can fund this route. Device Control verifies the issuer, default payer and AI grant. It requests a one-day privacy grant and Channel Manager requests withdrawal immediately after the attempt. If interrupted, check permissions in Device Control. The tab keeps the operation ID and lookup terms for **Check receipt**. Device Control retains the actual result. Read the [recovery contract](../reference/api-endpoints.md#device-control-review) before investigating an unknown outcome.

Isolated tests cover payer changes, duplicate requests, an interrupted response, receipt recovery and consent withdrawal. No live payment, model charge or production grant was exercised. There is no verified Channel Manager Business Bundle offer. Device Control’s feature grant covers its own diagnosis only.

## Cross-References

[Launch experiment](GO-TO-MARKET.md) · [Service ownership](../concepts/INTEGRATIONS.md) · [Acceptance matrix](../internal/TESTING.md)
