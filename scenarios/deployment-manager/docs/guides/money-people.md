# Money and People

## Read a month

Open **Money** and choose a UTC calendar month. Switch between **Live** and **Test** and select a currency when more than one was used. From a selected app, **All apps** expands the report to the website’s catalog. Money checks again every 45 seconds while the page is active.

Selecting an app updates the URL. The Street, Money and People keep that selection when you move between them. Changing apps within Money keeps the chosen month and payment mode. The filters show the listing name or profile name. When names collide, use the app key in parentheses to distinguish them. Historical records for apps without a current profile still appear under their original keys.

The Street and Money use the same basis for every sale in the selection. When every checkout has a matching original charge fee, the headline subtracts those fees. Money shows the gross amount and the deduction separately. A verified fee of zero counts. If even one fee is missing, the whole selection shows gross sales. Changing app, currency or mode can change which basis is available.

The deduction covers original checkout processing fees only. A checkout after fees can still be refunded. Do not compare this number directly with a bank payout. Website sales confirmed by webhook can pick up a fee later. The provider [checks missing fees](../../../landing-page-business-suite/docs/reference/STRIPE_WEBHOOKS.md#processing-fees) separately from customer access. Older sales without attribution, subscriptions without a linked payment intent and currency conversions can lack fee evidence. Refreshing Money reads the latest report without triggering a Stripe request.

LPBS groups processed, signed payment receipts by checkout session. Two notifications for one checkout still count once. A missing mode, conflicting amounts or an unconfirmed payment cannot contribute to the total. A match means the site recorded the same amount and currency and marked the checkout complete. A discount or tax may explain a difference. The payment month follows processing time, which can differ from the payout date.

Only new checkouts whose offer covers a single app carry its key and shop. A bundle or an older payment with no reliable attribution stays out of app totals. Never split a shared price among apps using today’s catalog. The current website prices show the catalog today, even while inspecting another month. **Listing** saves a draft. Publish prices through the website’s human-controlled Plans workflow.

Nashira reads the local website service through discovery with the credential authority’s LPBS metrics reader. A missing credential or unavailable report produces an error. The service never falls back to a release or administrator credential. The report excludes payment and customer identifiers.

**Not proven with real money.** Renewal totals, payment processor fees, tax, payouts and first-sale notifications still need reconciliation. Downloads, first opens and checkout visits do not yet have a common customer identifier. A missing conversion count cannot establish a leak.

## Check where payments stop

Open **Your website** for one app. The six steps show separate counts for
authorized downloads, update requests and payments. **Not counted** means
there is no usable measurement for that step. The shopper result below a
count describes a test of one file. Customer activity cannot make that test
pass. Downloads include repeat requests across payment modes, so never
divide the number of payments by the number of downloads.

**Website checkout** follows the same sessions from start to payment.
Choose **Money → Live** to inspect an earlier UTC month. The checkout
breakdown includes all currencies for each selected app. The currency
selector applies to monetary amounts. Each eligible session must have a
single app, a positive amount due at creation, a live provider response
and 24 hours of observation. Test sessions, zero-due trials and older
sessions without creation evidence stay out of the comparison.

For example, five starts and one payment means four sessions had no signed
payment processed in the first 24 hours. Check for delayed webhooks before
investigating checkout failures. A session started on the last day of a
month belongs to that month even if the payment arrives the next morning.
The revenue report uses the payment processing month instead.

The optional `checkouts` array in the money response contains `app`, `shop`,
`started` and `paid`. Zero paid is a measured outcome. Missing, contradictory
or duplicated counts suppress the breakdown and leave verified sales
available. See the [website reporting contract](../../../landing-page-business-suite/docs/guides/ADMIN_GUIDE.md#website-checkout-reporting-and-refunds).

## Answer a customer

Street shows unanswered messages for the selected app, with the earliest refund deadline in local time. Choose **Read messages** to open that app in People. Office uses the refund and refusal schedules for in-app reminders while messages remain unanswered. Quiet hours leave Street and the separate private deadline handoff unchanged. Saving a draft leaves the reminder active. Mark a message answered after replying in the original shop.

Choose **People → Add a message**. Choose the app by name or select **Other app** and enter its key. If you opened the form with an app selected, that app is already chosen. Switching inbox filters leaves the message assigned to the original app. Enter the shop, original message ID and a summary without private details. Use a stable ID so repeating the same import preserves the draft. Reviews can include a public display name and a rating from one to five stars. Leave either blank when unavailable. Refund questions require a local deadline. The inbox shows pending questions by due date before undated messages.

Edit the suggested answer and use **Reply options (…) → Save draft**. **Copy reply** moves text to your clipboard. Send the reply in the original shop and then choose **Reply options (…) → Mark answered**. This records the operator’s confirmation. It sends no message and issues no refund. Import from external shops is still manual.

### Group requested changes

Enter a short **Requested change** when adding a message or use **Reply options → Save draft** before marking it answered. Reuse the same wording for matching requests. People groups messages by app and label, ignoring case and extra whitespace. Topics with more reports linked to a still-failing check appear first. Total message count breaks ties and the largest total sets the bar scale. Answered messages still count. Counts represent messages because one person can write more than once.

Choose **Plan it** to review the title. Remove any private details. **Open Plan Manager** puts only that title in the browser fragment of a new tab. The title can remain in browser history. Review it there and decide whether to start a session. If Plan Manager is unavailable, the title stays available to copy. This handoff starts no agent, publishes no release and makes no commitment to the customer.

The inbox API accepts an optional `wish` of up to 100 characters. Omit it to preserve an existing label on edit or set it to an empty string to clear it. Importing the original reference again preserves the current label.

### Compare repeated installation problems

Open **Check on** in the shop. **Recurring issues** appears when two or more reports describe the same failure on the same channel, version and file fingerprint. Update and saved-work failures also need the same starting version. Expand a group to read the original observations. Counts include repeat checks by one tester. Follow the [repair check guide](device-receipts.md#check-a-repair-against-a-failure) to repeat a failed step with the same tester. Compare those details with the customer’s message before recording a requested change in People. A later success leaves the original reports intact.

### Check a reported problem

In **People**, open **Reply options** on a pending Linux or website review
or request. Under **Failed shopper check**, select the matching step and
version, then **Save draft**. Confirm the app, shop and walk ID against
the original report. Choose **No linked check** to undo a mismatch before
answering. Only a person with write access can change the link.

Expand the result to see the original failed check, file digest and any
prepared Agent Manager task. A later walk can change the result even
after you mark the message answered. The original link stays intact.

| Result | Meaning |
| --- | --- |
| Still failing | The latest verified failure reproduces the failed step, or the original failure is still the latest attempt. |
| Passed | A later walk on another boot passed every step for the same app, shop and platform with matching checks through the original failure. |
| No comparable result | The latest attempt was incomplete, different or otherwise insufficient for comparison. |
| Linked check unavailable | People retained the original ID but could not read the evidence. |

A pass describes the tested file. Ask the customer whether their problem
is resolved. Linking a check does not send a message, run an agent,
approve a refund or authorize publication. Several messages can refer to
one failed check. The counts describe reports, not distinct devices.

For a scripted read, use `deployment-manager people repairs web-console linux --json`.
The API returns up to ten recent verified failures. A saved link remains
readable when it falls outside that list. To update a pending message,
include `link_walk_id` in the existing save request. Omit it to preserve
the link or use an empty string to clear it. The server checks the original
app, shop, category and revision. Never submit the read-only `repair_walk_id`
or `repair` fields as evidence.

### Refund deadlines

Recording a new refund question also queues one private high-priority alert. The alert gives the app, shop and UTC deadline, with a link to People. It excludes customer text, the original message ID and your draft. Notification Hub owns device routing, quiet hours and recipient preferences for the **refund-questions** category.

The server checks the queue on startup and every 15 seconds. It publishes the saved `deployment_manager.refund.notification.v1` event through Vrooli Events. A failed or interrupted attempt is eligible again after a minute with the same event identity. Answering before a pending attempt suppresses it. Earlier messages and test-mode imports produce no alerts. “Passed to Events” records a handoff, never confirmation that a phone displayed it.

The isolated `TestRefundNoticeDurabilityAndPrivacy` test exercises a failed publish, retry after reopening the inbox, duplicate import, deadline conversion and private payload. `TestRefundNoticeSkipsClosedTestAndNonRefund` covers the exclusion rules. Both use a fake publisher. Device delivery still needs a separately authorized check.

## Service calls

| Method and path | Result |
| --- | --- |
| GET /api/v1/business/money?month=2026-12 | Website checkout totals, matches, 24-hour session counts, authorized downloads, update downloads and current offer coverage |
| GET /api/v1/business/people/pending | Unanswered counts by app, including refunds, refusals and earliest refund deadline. Omits correspondence and provider IDs |
| GET /api/v1/business/people/repairs?app=web-console&shop=linux | Recent verified failures and the latest comparable result for each |
| GET /api/v1/business/people/planner | Plan Manager authoring URL, an empty object if no destination is configured, or HTTP 503 if discovery fails |
| GET /api/v1/business/people?app=hidden | Pending and answered messages. Omit the app to see all |
| GET /api/v1/business/people?app=hidden&refusals_for=App+Store | Unanswered refusals for this app and shop. Both names are required when filtering refusals |
| POST /api/v1/business/people | Record a message with app, shop, key, kind, body and optional RFC 3339 due time |
| PUT /api/v1/business/people | Save id, revision, app, draft and answered status. A stale revision returns 409 |

Use a verified reader to inspect the report or inbox and a writer to edit drafts. Only a human can confirm delivery. Message kinds are Review, Request, Refund and Store refusal. A repeated key with different content returns 409. Reload before resolving competing edits.

## A store refused a submission

In People choose **Add a message** and **Store refusal**. Enter the app key, store and review reference. Paste the reason after removing personal details. Nashira selects a draft clarification for disclosure, listing or reproduction questions. The original text stays in the inbox. Review the listing and version links, correct the issue and verify the affected build. Copy your edited response to the provider and mark it answered after replying there. Adding a refusal cannot execute a repair, submit an app or send a reply.

Choose the shop name from the suggestions to connect the refusal to its storefront. For example, choose **App Store** and follow **Open App Store refusal** from People. Choose a deployment profile if asked. From the shop, **Read store refusal** takes you to the original reason and the same editable draft. Save before switching screens. A shop can have several outstanding refusals. A message with an unknown shop name stays in People.

If Apple could not sign in, use **Check reviewer sign-in** in the App Store shop. This requires a version and SHA-256 digest. Compare both with the submission and try the reviewer account on a clean device. Keep credentials in App Store Connect. Choose **I signed in** only after reaching the app. That saves the draft and records a manual check. **Review reply** appears for a single outstanding refusal whose check matches the current build. The time is when you recorded the check. It does not indicate when Apple last tried the account.

The inbox accepts a human confirmation through `PUT /api/v1/business/people`. Include `confirm_sign_in` with the submitted `version` and `digest` alongside the existing app, message ID, revision and draft. The inbox checks the refusal type, shop and revision, then assigns the time itself. The build identity is supplied by the person doing the check. The returned `sign_in` is the latest manual observation for that message. It carries no approval, automated walk result or proof from Apple.

**Mark answered** removes the reminder from the shop. It leaves the publication status and shopper evidence unchanged. A reply alone cannot establish that the reviewer accepted a correction.

## Use the CLI

```sh
deployment-manager money 2026-12
deployment-manager people list web-console
deployment-manager people pending
deployment-manager people planner
deployment-manager people refusals nutrition-planner 'App Store'
deployment-manager people add message.json
deployment-manager people save answer.json
```

Omitting the month selects the current UTC month. Omit the app to read the whole inbox. To add a message, provide `app`, `shop`, `key` (the provider reference), `body` and `kind` (Review, Request, Refund or Store refusal). For a Review, optionally include `reviewer` (public alias up to 64 characters) and `stars` (integer 1–5). Include `due` as an RFC 3339 timestamp for refunds. To save a reply, edit the returned record's `draft`, retain its ID and revision and set `answered` only after sending it outside Nashira. A conflicting edit requires reading the record again.
