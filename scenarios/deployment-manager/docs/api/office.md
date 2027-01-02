# Office and Your part

Office keeps one shared record for the seller. A company can record a business number’s status. A person skips that requirement. Enter only contact details intended for customers. Leave credentials, bank details and identity documents with their providers.

## Finish your part

1. Choose **Office → Your part**. Enter the seller name and public contact details.
2. For each paper, check the provider first. Record whether it is missing, on its way or in place. Enter the first date it will no longer be valid. Leave the date empty only when there is no expiry.
3. Set each app’s draft monthly price. Zero means free. Follow **Edit listing** for words, pictures, page links and answers.
4. Choose **Later** to defer an item across devices. Select that item in **For later** to resume it. Missing evidence still prevents opening.

Shared paperwork appears once for all affected shops. The Street warns during the final 30 days. On the expiry date at 00:00 UTC the affected shop needs a new confirmation before opening. Expiry alone leaves existing public files untouched. Saving a date records the operator’s observation. Renewal, payment and provider verification happen outside Nashira.

## Follow a provider request

From a shop’s opening checklist, expand **Forms** or **Till** and choose **Review** beside a paper. The link opens the shared record even if you deferred it earlier. Check the provider’s instructions, for example [Apple enrollment](https://developer.apple.com/programs/enroll/) or the [D‑U‑N‑S Number lookup](https://www.dnb.com/duns/get-a-duns.html). Following a link leaves the status unchanged.

Choose **On its way** after submitting the request. Office saves the first request date in UTC. Saving that status again preserves the date. Changing to **Missing** or **In place** clears it. The API projects `requested`, `estimate_days`, `follow_up` and `due` on the paper. Estimates come from the same planning calendar as the opening checklist. Providers may take longer.

While you wait, the shop still requires the paper but counts zero minutes of seller work. On the follow-up date, **Your part** asks you to check the provider again for planned shops once any prerequisites are ready. Older requests with no date need a check immediately. Only a confirmed paper can clear the requirement.

## Agent rules and reminders

**Ask me** blocks a delegated write until a human performs it or changes the rule. **Go ahead** still requires normal operation authority. These controls cover build preparation, listing pictures, words and draft prices. Only a human can change Office, attest answers or approve opening. Draft prices have no effect on billing. When a rule says **Ask me**, an agent proposes the change instead of applying it; the operator approves or rejects it with `office approve`/`office reject`.

**Alerts** schedules reminders shown in Office while the app is open. Daytime runs from 08:00 through 21:59 on the device clock. Weekly reminders appear on Mondays during that window. Paper warnings remain visible on the Street even outside these hours. There is no background push delivery. The Diary combines up to 100 recent office edits, shop receipts and shopper results. An unavailable source produces an error.

## Read or edit a record

```bash
deployment-manager office get
deployment-manager office edit change.json      # operator: applies the change
deployment-manager office propose change.json   # agent: proposes it for operator approval
deployment-manager office proposals             # list proposals and their decision
deployment-manager office approve 7             # operator: apply proposal 7
deployment-manager office reject 7              # operator: close proposal 7 unchanged
deployment-manager shops list "$SCENARIO"
deployment-manager listing get "$SCENARIO"
```

The CLI calls `GET /api/v1/office` and `PUT /api/v1/office`. Use the revision from the latest read. An edit changes one field group. If another device has saved a change, the server returns 409. Read again and review the change before retrying.

An operator's write applies at once. Any other admitted writer — the operator's own agent or a delegated agent — **proposes** instead: the edit is stored as a pending proposal and changes nothing until an operator approves it. A proposal names the revision it was written against; if Office has moved on, approving it returns 409 and the agent must propose again. An agent cannot approve or reject its own proposal. Read proposals with `office proposals`, `office get` (its `proposals` array) or `GET /api/v1/office/proposals`, and decide one with `POST /api/v1/office/proposals/{id}/approve` or `.../reject`. A newer proposal for the same subject supersedes the earlier one.

```json
{"revision":3,"kind":"rule","id":"price","value":"ask"}
```

| Kind | Fields |
|---|---|
| `seller` | `seller` object with `kind` of `me` or `company`, required `name`, optional `email`, `phone`, `address` |
| `paper` | `id` from papers and `record` with `status` of `missing`, `waiting` or `ok`. Optional `ends` in YYYY-MM-DD format for `ok` only |
| `rule` | `id` from rules and `value` of `ask` or `go` |
| `alert` | `id` from alerts and `value` of `any`, `day` or `week` |
| `later` | Task `id` and `value` of `later` or `now` |

Use the shop part’s `office_id` for shared tasks. Listing tasks use `price:<scenario>` or `listing:<scenario>`. Save the complete revisioned [listing draft](../guides/listing.md) with `deployment-manager listing save draft.json`.

## Estimate opening dates

Choose a seller, then choose an app under **Office → Papers**. The Street shows the same estimates. Select a bar in Office to work on a missing paper or visit the shop. For a machine-readable view, run `deployment-manager office calendar <app>` or read `opening` and `changes` from `GET /api/v1/shops?app=<app>`.

Each estimate starts today in UTC. Independent papers can proceed in parallel. Only the longest chain contributes to the date. For a paid company app that can mean business number, developer account, then permission to receive payments. Reporting a request starts the waiting period. The estimate counts down to one remaining day until someone confirms receipt. A date grants no permission to open.

## Track a Play test

For a personal seller, record the Play account creation date in `seller.play_joined` (YYYY-MM-DD). Company accounts and personal accounts created by 2023-11-13 skip the test. A missing personal creation date keeps the test on the calendar. Changing seller type or creation date clears previous test reports.

In **Your part**, report how many of the same people have stayed opted in and since when. Use Play Console as the source. The counter shows the current day, so day 14 still needs to finish. Fewer than 12 participants resets the clock. After 14 full days, record production access only if Google granted it. The app cannot pass this requirement on elapsed time alone.

The shop response exposes `opening.play.today` as the server’s UTC reporting date. The optional `earliest` date is the oldest continuous start the API will accept. It accounts for seller creation, the last report below the minimum and the last recorded start. The form uses those boundaries for the date picker. Street and Office compare `checked` to the same reporting date when deciding whether to remind you.

A zero count keeps preparation and listing time on the calendar. A running test overlaps unfinished paperwork. Only the days beyond the paperwork wait extend the estimate. The shop still displays the cohort’s whole test period. If you report fewer than the minimum, the server clears `since`. You must provide a fresh date when participation recovers.

For the equivalent Office edit, replace the revision with the current one and use your app ID and observed values.

```json
{"revision":8,"kind":"play","id":"notes","test":{"people":12,"since":"2026-12-18","access":false}}
```

## Keep questionnaires current

The dated rules in `api/internal/office/planning.json` supply estimates, dependencies, test thresholds and questionnaire changes. As of 2026-11-16 the app asks about location sharing, dating and relationship features, including romantic or sexual virtual companions for the [Apple age rating update](https://developer.apple.com/news/?id=yxkh08us) due 2027-01-12. Open the listing answers from the Street. Each reminder disappears once its questions have answers. Unanswered questions remain visible after the deadline. These rules ship with the API and require maintenance when providers change them.
