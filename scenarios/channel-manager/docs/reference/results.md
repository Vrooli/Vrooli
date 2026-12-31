# Campaign results and attribution

**Today** and **Results** use the same seven UTC calendar days, including the current partial day. Results also offers the last three days. Both screens filter the report to published posts in the active campaign.

## Record evidence

1. Publish a post with its tagged link. Keep the publication receipt in Channel Manager. The site needs to preserve the landing URL and a visit ID, then pass that ID to signup, first use or checkout.
2. In **Results → Record event**, choose **Tagged visit**. Paste the URL observed in site analytics and enter the visit ID and observed time. A click count alone cannot identify a visit.
3. For a confirmed payment, choose **Paid order**. Enter the original visit ID, payment confirmation ID and confirmation time. Use a distinct source receipt for each paid order. An open checkout is insufficient.
4. Choose **Attribution** to inspect the most recent order receipt and visit reference per post and day. Compare the references with the originating reports. Use **Draft a follow-up** to open a new editable post. Approval and publication remain separate actions.

The form accepts device-local time. The server uses UTC for grouping. Platform view increments require distinct, non-overlapping intervals. Keep lifetime totals, likes and manual snapshots in post observations. Those observations and practice runs never enter the chart.

These are operator or importer assertions. Channel Manager checks tags, order of events and duplicate receipts. Confirm payment at the source before submitting an order. Receipt records are append-only.

## Check sales at the source

For a campaign linking to `https://vrooli.com`, enable **Site analytics** under **Settings → Integrations**. Open **Results → Check sales** after publishing. Choose the three-day or seven-day window. Select a post to inspect its publication record. **Offer Desk** shows a searchable list of active offers if that integration is enabled. Catalog availability alone cannot establish a sale.

- **Site analytics** reads the current report from Landing Page Business Suite on demand. It uses the website’s first-touch visitor, session, landing path, campaign, source and medium. New Channel Manager links put the post ID in both `utm_content` and `utm_medium=cm-<id>`, because the site carries the medium through checkout. Older links lacking that medium, other sites, and checkouts without matching human visits are excluded.
- **Paid orders** count each live Stripe checkout with a signed, processed positive payment once, on its processing date. Test payments and conflicting payment evidence do not qualify. Renewals and later refunds are outside this count. An earlier visit can qualify a payment in the selected period.
- **Saved receipts** remain separate from this comparison. A payment can appear in both reports. The reporting service returns daily aggregates without buyer or payment identifiers, so the browser cannot reconcile individual IDs. Closing the report discards the comparison. Manual reporting remains available during a source outage.

Authenticated operators may read `GET /api/v1/results?source=site` or `?source=offers` after enabling the corresponding integration. Channel Manager resolves the saved campaign and published posts server-side. The site read uses the existing `metrics-reader-token` from the Landing Page Business Suite credential authority and its [protected channel report](../../../landing-page-business-suite/docs/reference/api/metrics.md#channel-manager-report). The catalog read uses Offer Desk’s `CatalogService.ListNodes` with kind OFFER and status ACTIVE. No customer credentials belong in these requests. Test-mode requests cannot read either live service.

## Import contract

Use the [scenario API](../../.vrooli/endpoints.json) through the normal operator access path. Keep the endpoint private. A trusted server-side importer can send one JSON object per `POST /api/v1/results`. Each object requires a `kind`, an RFC 3339 `at` timestamp and a stable `ref` unique within the event kind across campaigns. Prefix IDs with the source system when importing from multiple services. IDs start with a letter or digit and use up to 128 ASCII letters, digits, periods, underscores, colons or hyphens. Exclude customer names, emails, tokens and credentials.

| Kind | Additional fields | Meaning |
| --- | --- | --- |
| `views` | `postId`, `count` | Positive integer increment up to one billion, attributed to the interval end |
| `visit` | `taggedUrl` | Landing URL with one each of `utm_content` (numeric post ID), `utm_source` (lowercase platform) and `utm_campaign` (lowercase campaign name with spaces replaced by hyphens) |
| `activation` | `visit` | First product use, with the original visit receipt ID |
| `signup` | `visit` | Accepted waitlist registration, with the original visit receipt ID |
| `order` | `visit` | Confirmed payment, with the original visit receipt ID |

The visit must match the scheme, host and path of the post destination. The server discards the submitted URL after checking it. A conversion inherits its post from a previously recorded visit at or before the conversion time. Keep the same event time, count and reference on retries.

Example payloads for a post with ID 107 on X in the Spring launch campaign follow. Each line is a separate request.

```jsonl
{"kind":"views","ref":"x.107.interval1","at":"2026-04-03T12:00:00Z","postId":107,"count":33}
{"kind":"visit","ref":"site.42","at":"2026-04-03T11:23:00Z","taggedUrl":"https://example.org/start?utm_content=107&utm_source=x&utm_campaign=spring-launch"}
{"kind":"order","ref":"checkout.92","at":"2026-04-03T12:10:00Z","visit":"site.42"}
```

HTTP 201 records a new receipt. HTTP 200 acknowledges an exact replay without changing totals. HTTP 409 signals a conflicting receipt. HTTP 400 indicates malformed input. HTTP 422 includes the failed evidence check in `error`.

## Interpret the report

`GET /api/v1/results` returns `through` and a `days` array across the workspace. Each row holds a UTC `day`, `postId`, `kind`, summed `count`, `latestRef`, latest timestamp `at` in Unix milliseconds and the associated `visit` for conversions. Earlier receipts stay in storage for deduplication and attribution. The waitlist goal displays sign-ups in place of first uses.

Visits per view, first uses or sign-ups per visit, and orders per visit describe activity in the selected period. A conversion may follow an earlier visit outside that period. Ratios may exceed 100%. A dash marks a zero denominator. A zero count means no matching evidence was recorded. It says nothing about unreported activity.
