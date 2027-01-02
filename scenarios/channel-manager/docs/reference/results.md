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

Enable **Settings → Integrations → Site analytics**, then open **Results → Check sales**. This view compares verified publication receipts with the [protected website report](../../../landing-page-business-suite/docs/reference/api/metrics.md#channel-manager-report). A link can be shared outside its original post, so treat a match as evidence of a path to purchase. Offer Desk can confirm catalog availability separately.

**Published links** use the URL, title and UTC timestamp recorded at publication. A unique `utm_content` placement key identifies each destination. Renaming a campaign, editing a post or switching campaigns does not change earlier receipts. The comparison covers verified website placements across the workspace, including links outside the current campaign. A manual publication report cannot substitute for the provider receipt. The reader rejects ambiguous keys or a selection beyond its supported bounds.

- **7 days and 30 days** measure activity from publication. The cohort follows each eligible first-week visit for seven days. It needs at least fourteen elapsed days and complete source coverage to support a final comparison. Late conversions remain distinct. Never add the windows.
- **Buying visits** count each qualifying visitor and session once. Several orders can come from one visit. Inspect the landing revision, publication reference, offer match, observation time and coverage before comparing rates. Unknown offer matching means the historical price has no verified mapping.
- **Money** is separated by currency. Gross is the initial payment. Open disputes and pending refunds can delay net sales. Processor net includes linked renewal balance movements and their fees. The bundle section includes unmatched payments once. Saved manual orders can refer to these same purchases and are kept separately.
- **Last saved comparison** works after a source failure. Check the observation time. A later refresh adds a new observation and keeps the earlier evidence available through **Previous comparison** for that selection. Open **Check the bundle and source coverage** to see changes in gross, individual adjustments and processor net against that receipt. A longer purchase window is labeled separately. Missing currencies and newly available settlement remain distinct from a change of zero. The older reader under **Legacy links** uses the `cm-<post-id>` medium and the active campaign across three or seven UTC calendar dates.

Authenticated operators can use the following routes. The server resolves frozen links and its own reporting authority. Neither report accepts an arbitrary upstream URL or caller-supplied totals.

| Request | Result |
| --- | --- |
| `GET /api/v1/results?source=site` | Current comparison, with legacy fallback when no verified placements exist |
| `POST /api/v1/results?source=site` with empty body | Refresh and save a verified placement observation |
| `GET /api/v1/results?source=site&snapshot=latest` | Replay the most recent local comparison |
| `GET /api/v1/results?source=site&snapshot=<report digest>` | Reopen the original observation by digest |
| `GET /api/v1/results?source=legacy` | Historical numeric tag format |
| `GET /api/v1/results?source=offers` | Active Offer Desk catalog |

Test-mode requests cannot read the connected services. For a local proof with synthetic evidence, use the [private placement rehearsal](../../../landing-page-business-suite/docs/reference/api/metrics.md#rehearse-a-private-comparison).

## Import contract

Use the [scenario API](../../.vrooli/endpoints.json) through the normal operator access path. Keep the endpoint private. A trusted server-side importer can send one JSON object per `POST /api/v1/results`. Each object requires a `kind`, an RFC 3339 `at` timestamp and a stable `ref` unique within the event kind across campaigns. Prefix IDs with the source system when importing from multiple services. IDs start with a letter or digit and use up to 128 ASCII letters, digits, periods, underscores, colons or hyphens. Exclude customer names, emails, tokens and credentials.

| Kind | Additional fields | Meaning |
| --- | --- | --- |
| `views` | `postId`, `count` | Positive integer increment up to one billion, attributed to the interval end |
| `visit` | `taggedUrl` | Full URL committed in the published workspace release, including the opaque `utm_content=pl_…`, platform source, campaign, `utm_medium=organic_social` and any fragment |
| `activation` | `visit` | First product use, with the original visit receipt ID |
| `signup` | `visit` | Accepted waitlist registration, with the original visit receipt ID |
| `order` | `visit` | Confirmed payment, with the original visit receipt ID |

Copy the original destination unchanged. The visit must follow actual publication. Legacy numeric post links are accepted only for older manual records, with a matching platform, campaign, scheme, host and path. The server discards the submitted URL after checking it. A conversion inherits its post from a previously recorded visit at or before the conversion time. Keep the same event time, count and reference on retries.

Example payloads for a post with ID 107 on X in the Spring launch campaign follow. Each line is a separate request.

```jsonl
{"kind":"views","ref":"x.107.interval1","at":"2026-04-03T12:00:00Z","postId":107,"count":33}
{"kind":"visit","ref":"site.42","at":"2026-04-03T11:23:00Z","taggedUrl":"https://example.org/start?utm_source=x&utm_medium=organic_social&utm_campaign=spring-launch&utm_content=pl_X10PyOkzQh_Dj09eiXdnWQ"}
{"kind":"order","ref":"checkout.92","at":"2026-04-03T12:10:00Z","visit":"site.42"}
```

HTTP 201 records a new receipt. HTTP 200 acknowledges an exact replay without changing totals. HTTP 409 signals a conflicting receipt. HTTP 400 indicates malformed input. HTTP 422 includes the failed evidence check in `error`.

## Interpret the report

`GET /api/v1/results` returns `through` and a `days` array across the workspace. Each row holds a UTC `day`, `postId`, `kind`, summed `count`, `latestRef`, latest timestamp `at` in Unix milliseconds and the associated `visit` for conversions. Earlier receipts stay in storage for deduplication and attribution. The waitlist goal displays sign-ups in place of first uses.

Visits per view, first uses or sign-ups per visit, and orders per visit describe activity in the selected period. A conversion may follow an earlier visit outside that period. Ratios may exceed 100%. A dash marks a zero denominator. A zero count means no matching evidence was recorded. It says nothing about unreported activity.
