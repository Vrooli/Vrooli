# SEO due-work source

SEO Optimizer owns the revisioned work record exposed by `GET /api/v1/due-work`. It reads the scenario's durable `SCENARIO_DATA_DIR/due-work/events.jsonl` ledger (or the committed owner seed on first read); it does not call Portfolio, Personal Planner, the audit endpoint, or an external provider. The endpoint is a read-only projection for consumers. SEO item updates use `POST /api/v1/due-work/items` with the current `expected_snapshot_revision`, `completeness`, and a complete revised `item`.

The `seo.due-work` v1 envelope includes a snapshot revision, UTC `observed_at`, completeness, freshness, and stable items. Each item has a monotonically increasing revision and an explicit lifecycle status: proposed work can be accepted, blocked, or withdrawn; accepted work can be blocked, executed, or withdrawn; blocked work can be accepted or withdrawn; executed work can be verified. Verified and withdrawn are terminal. Withdrawal remains in the ledger as a tombstone. A partial snapshot never deletes omitted items. Replaying the same item revision is idempotent; a reused revision with changed content, an invalid lifecycle transition, or a stale snapshot revision conflicts.

`due_at` is paired with `due_meaning` (`wanted_by` or `forecast`) and `date_precision` (`date` or `instant`). Instants use RFC3339; date-only values include a timezone. Optional `portfolio_ref` contains only typed `line_id` and `milestone_id` values. `owner_route`, `source_revision`, and `evidence_uri` preserve provenance. The projection intentionally omits private account, personal calendar, and credential fields.

Freshness is derived from the durable snapshot's UTC observation time; the HTTP route currently marks a snapshot stale after 24 hours. Stale or partial is not an empty source. Consumers retain the last-good snapshot and surface its freshness/completeness.

## Owner inspection and recovery

Use the read route with an approved, verified Scenario Authenticator service
principal carrying **seo-optimizer:read**. The API rejects other principal
sources. Keep the token in the approved secret/session mechanism; never print
it in a transcript or receipt.

```sh
curl --fail-with-body --silent --show-error \
  -H "Authorization: Bearer ${VERIFIED_SERVICE_TOKEN:?inject an approved service token}" \
  "${SEO_OPTIMIZER_API_BASE:?set the owner API base}/api/v1/due-work" |
  jq '{contract, source_id, snapshot_revision, observed_at, completeness, freshness,
       items: [.items[] | {id, revision, status, semantic_type, due_at, due_meaning,
                            date_precision, portfolio_ref, owner_route, source_revision,
                            evidence_uri, updated_at}]}'
```

Check `contract`=`seo.due-work`, `source_id`=`seo-optimizer`, the snapshot
revision and observation time, then each item ID and item revision. `freshness`
is computed at read time: the API uses a 24-hour maximum age. A partial snapshot
means omitted rows were not observed; it does not withdraw them. A stale or
partial response is not an empty source. For date-only due values, keep
`due_meaning` (`wanted_by` or `forecast`), `date_precision`=`date`, and the
timezone together; an instant uses RFC3339 and `date_precision`=`instant`.

### Source correction and withdrawal

The owner write is `POST /api/v1/due-work/items`. It accepts one complete
revision-checked item plus `expected_snapshot_revision` and snapshot
`completeness`; it is not a patch operation. Read immediately before a change,
review the exact ID, increment that item's `revision` by one, and set
`expected_snapshot_revision` to the observed snapshot revision. The API checks
**seo-optimizer:write** plus the item-specific operation `seo.due_work.upsert`
and target **seo-optimizer:due-work/item/ID**, and requires same-origin or
loopback access. The Search and Web Presence manager has not yet accepted the
source-verification owner mapping or the item's acceptance workflow; do not
change the seed item's status or create an owner write until that decision is
recorded.

To withdraw, submit the complete next item revision with `status`=`withdrawn`
and operation `seo.due_work.withdraw`; preserve the tombstone. Do not represent
withdrawal by omitting the item or by publishing an incomplete snapshot. The
state machine makes `verified` and `withdrawn` terminal. A correction to an
active, nonterminal item is a new item revision; it is not a deletion or a
rollback.

### Replay, conflict, and outage handling

| Result | Source-backed operation |
|---|---|
| Same item revision and byte-equivalent content | Idempotent replay; returns the current snapshot without advancing its revision, provided `expected_snapshot_revision` is current. |
| HTTP 409 on write | Snapshot or item revision conflict. Re-read, compare item and snapshot revisions/status, and prepare a new owner-reviewed request; do not blindly retry an old body. |
| HTTP 400 on write | Invalid JSON/item/completeness/transition returns 400. **Current limitation:** any other non-conflict `Apply` error (including ledger read/replay or append failure) also maps to 400, and the handler does not log that error. Do not assume the source stayed unchanged; re-read and compare revisions before any retry. |
| HTTP 401/403 | Missing/invalid service identity returns 401; wrong principal source/capability or failed write operation/same-origin authority returns 403. Resolve the approved owner grant; do not broaden it for a consumer. |
| HTTP 503 on read | Store unavailable or ledger read/replay failed. Check `make status` and `make logs` from `scenarios/seo-optimizer`; the read handler logs `due-work projection read failed` for a replay/read error. Preserve consumer last-good data and its stale state while the owner route is down. |
| HTTP 503 on write | The store has not been initialized. Other `Apply` errors currently map to 400 as described above. |
| Service/store recovery | Retry the read route. `Read` replays the append-only `events.jsonl` ledger and recalculates freshness. It does not call Portfolio, Planner, audits, timers, or providers. A new process/store reads the same ledger. |

There is no dedicated replay endpoint or CLI command. Ledger replay is part of
the read path. Freshness recovery also has no read-only refresh operation:
`observed_at` advances when an accepted owner write appends a snapshot. A GET
after recovery can therefore remain stale until the owner records a legitimate
new revision. Do not create a no-op work revision solely to make the projection
look fresh.

### Rollback and unsupported operations

The inspected API has no delete, undo, rollback, restore, manual replay, or
consumer write route. It appends newline-delimited snapshot events under
`SCENARIO_DATA_DIR/due-work/events.jsonl` (default `data/due-work/events.jsonl`)
with an exclusive file lock and `fsync`; it does not edit prior events. Do not
repair the file by hand. If the ledger is corrupt or a terminal item is wrong,
stop and ask the SEO owner/platform manager for an approved backup/restore or
forward-correction decision. No such procedure was found in the inspected
owner route. The Portfolio/Planner projection does not run SEO verification,
change a site, or create accepted personal time.

The committed first snapshot projects the existing `seo-canonical-live` verification item as proposed, with its wanted-by date and O15:M3 reference. The source item originated in the dated Portfolio delivery feed; Search and Web Presence owner confirmation of this source-to-SEO handoff remains open. Its stale seed makes that uncertainty and overdue date visible without asserting that the production verification was completed. SEO Optimizer does not run that audit or timer as a side effect of reading the projection.

The existing page audit, baseline comparison, one-shot systemd recheck, and immutable audit receipts remain governed by [the page audit runbook](page-audit-rechecks.md). This due-work API does not replace or duplicate those mechanisms.

For PP9 owner responsibilities and the other current schedule-source lanes, see
the [cross-owner map](../../../../../.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/OWNER-MAP.md)
and [G6 owner receipt](../../../../../.vrooli/research/topics/search-and-web-presence/work/G6/OWNER-DUE-WORK.md)
and [G11 SEO owner runbook evidence](../../../../../.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/G11-SEO-OWNER-RUNBOOK-20261210.md).
This projection documents SEO's current source contract; it does not establish
manager acceptance, a Portfolio or Planner row mapping, or a production
consumer identity/grant. The route remains an owner interface, not permission
for an unconfigured caller to read the source.
