# What a buyer gets

## Purpose Of This Document

Use this decision record to price a verification, decide what counts as delivery and diagnose who can charge for it. [Offer Desk](../../../offer-desk/api/internal/serviceoffer/testdata/website-verification-offer.json) owns the offer and terms. Recheck the exact version before giving anyone a quote.

## Role In Vrooli

A release engineer or coding agent can ask a precise question. Can a visitor on a narrow screen open the pickup hours and read the address? Device Control provides an independent Chromium run, per-screen findings and evidence. The buyer can hand the failed expectation to the developer and use it again to check the fix.

## Customer / Buyer

Start with small teams that ship frequently and maintain acceptance checks by hand. The person defines the expected change and authorizes the site. A CI job or agent can request the check within its budget. Anyone with an installed workspace can try a failing example in **Runs** before considering a purchase.

## Packaging

| Purchase decision | Included | Boundary |
| --- | --- | --- |
| Work locally | Control authorized screens, record and replay, inspect checks and try local verification | No account to enter the workspace. Personal Chrome and physical hardware still require explicit access. |
| Verify a page | One approved anonymous HTTPS page, up to one read-only interaction per viewport, JSON results and JPEGs in a private ZIP | The standard profile emulates narrow and wide screens in Chromium. No physical phone, account login or AI inference. |
| Request analysis | Explicitly funded planning, writing or run review where available | [Feature and credit declarations](../../.vrooli/monetization.json) apply to AI calls. A failed funding check cannot switch payment source. |
| Add capacity | Compare a provisioned worker against owned capacity | A separate compute reservation requires a qualified host, cost ceiling, expiration and cleanup. Renting and its price are shown in Compute Manager. A website verification offer grants no shell or private network access. |

## Pricing Hypothesis

Version 1 proposes **USD 1.00 per complete report in test mode**. Its delivery target is two minutes and its retrieval window is 24 hours. The browser job has a 45-second cap. Discovery is free. Neither a discovery response nor an old price authorizes a purchase. Require the exact currency, amount, version, capacity and explicit caller ceiling at checkout.

Sell a result, with a clear distinction between these cases.

- A missing address on one screen is a valid finding. If both checks and their required evidence are complete, the order can be fulfilled.
- An unavailable worker, lost screenshot or incomplete report leaves the promise unmet. Void authorization before collection. Uncertain settlement requires reconciliation against the original order before release or retry.
- When the client loses a reply, reopen the saved order with its private buyer credential. Reuse the purchase identity. A deliberate check of a new build gets a new identity.

The [x402 payment identifier](https://docs.x402.org/extensions/payment-identifier) supports safe retries between compatible parties. Order identity, a unique settlement and ledger posting remain separate checks. See the [order procedure](../../../landing-page-business-suite/docs/reference/WEBSITE_VERIFICATION.md).

## Validation Plan

Price against **cost per delivered report**. Add worker time including failed attempts and cold starts, reserved idle capacity, evidence storage, transfer, settlement costs, refunds and support for a cohort. Divide by complete deliveries. Track authorization voids separately. Deduct real variable costs from net receipts in one accounting currency. Preserve money amounts as integers in the currency's smallest unit or native token units.

Measure paid conversion and subsequent reuse on another build. Compare the same build, expected text and screen sizes with an existing CI script. Record total time to a correct verdict, missed defects, false alarms and minutes of operator assistance. [Browserbase](https://www.browserbase.com/pricing) meters browser time. [AWS Device Farm](https://docs.aws.amazon.com/devicefarm/latest/developerguide/how-to-purchase-device-slots.html) sells device minutes and slots. These are different inputs to a cost estimate. Neither establishes what a team will pay for this report.

## Current Status

The seller is staged and approval is pending. The signed client, test checkout and dedicated worker can be rehearsed privately. No real payment, provider invoice, public distribution or demand is established by those checks. Keep live sales closed until a real isolated worker can be created, verified and removed, privacy and terms are approved, and the finance owners authorize a bounded pilot with appropriate settlement and recovery controls.

## Cross-References

- [Client, checks and evidence](../../verification/README.md)
- [Private worker boundary](../../verification/DEDICATED.md)
- [Release qualification](../../verification/RELEASE.md)
- [Pilot and acquisition](GO-TO-MARKET.md)
