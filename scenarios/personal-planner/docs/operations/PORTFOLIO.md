# Portfolio schedule reads in Planner

Planner currently has two read surfaces with different contracts. The
line-specific milestone comparison below uses `portfolio.schedule-projection`
v1. The Plan page's general Commitments view uses the standalone aggregate
`portfolio.schedule` v2 described later in this document. Neither surface
writes to Portfolio.

## Discoverable aggregate capability

Portfolio exposes the aggregate as the read-only
`portfolio-schedule-projection` CLI operation. The producer-owned contract,
minimal output, and current capability limit are documented in the [Portfolio
producer contract](../../../../../../.vrooli/portfolio/steward/guides/PORTFOLIO-SCHEDULE-PRODUCER-CONTRACT.md).
Planner invokes that operation through its configured reader; it does not read
Portfolio feed files. Its consumer API is declared in
[`../../.vrooli/endpoints.json`](../../.vrooli/endpoints.json):
`GET /api/v1/portfolio-read/schedule` reads the saved observation and last-good
copy, and `POST /api/v1/portfolio-read/schedule/refresh` requests a refresh.
These routes are private-workspace Planner operations; other scenarios should
consume the Portfolio producer contract directly rather than use Planner as a
proxy or depend on the Planner installation path.

The Portfolio owner publishes the same-host locator
`${HOME}/.vrooli/portfolio/steward/bin/steward.py`. In `personal_local` mode,
Planner resolves it as a filesystem path at startup and invokes
`["python3", "/resolved/home/.vrooli/portfolio/steward/bin/steward.py"]` as
JSON argv. No shell expansion is used. Discovery is enabled only when `HOME`
matches the current OS account's home and the resolved script stays inside
that home. Missing or invalid home/install state leaves the optional reader
disabled, so local planning continues. The automatic locator is same-host and
same-OS-user only; it does not discover Portfolio across hosts or service
identities.

For managed deployments, `PERSONAL_PLANNER_PORTFOLIO_READER` remains the
explicit JSON argv deployment seam. Set it only where that Planner instance
is authorized to read the corresponding Portfolio; cross-host use requires an
operator-provided transport. A non-empty explicit value takes precedence over
local discovery. No Planner route proxies Portfolio to other scenarios.

## Line-specific milestone comparison (v1)

For milestone comparisons, Planner calls the independent Portfolio CLI after an owner
selects a line and requests a refresh. For managed deployments, set `PERSONAL_PLANNER_PORTFOLIO_READER` on the
Planner API process to a JSON argv array, such as:

```json
["python3", "/opt/portfolio/steward/bin/steward.py"]
```

Planner appends `portfolio-projection --line <ID>` as separate arguments.
Do not configure a shell string, a pipeline, or a write operation. The owner
route is `POST /api/v1/portfolio-read/refresh/{line}`. It returns a
versioned comparison and persists only in the selected private Planner
workspace. The existing `POST /api/v1/portfolio-read/projection` accepts a
projection directly for offline contract exercises.

Refresh has a 15-second deadline and a 1 MiB stdout limit. The consumer
rejects partial, stale, future-dated, or incompatible projections. Failed
reads leave the last observation and accepted baselines intact. Check
`GET /api/v1/portfolio-read/projection` for revision, observation time,
freshness, and current differences. The `/{ref}/acceptance` route accepts or
undoes a local baseline; neither action mutates Portfolio.

The consumer contract is `portfolio.schedule-projection` v1. Dates use
`date-only` civil-date semantics. Revisions and item identities are stable
producer values. Forecast ranges, dependencies, target history and
uncertainty are explicit optional data; absence must not be rendered as a
known forecast. An omitted item in a complete observation remains distinct
from an explicit withdrawal.

The local `personal_local` Planner instance detects the standard Portfolio CLI
only for the same OS account on the same host. Managed deployments use explicit
JSON argv scoped to the instance whose operator owns that Portfolio. Verify the
command and its line authorization before enabling it. Never place Portfolio
data or credentials in logs.

For an upstream change marked `schedule review needed`, Plan can list the
accepted allocations on the affected local date. `POST
/api/v1/calendar/move-proposals` previews a selected allocation at a chosen
date and start time without changing it. Apply the returned proposal through
`POST /api/v1/calendar/move-proposals/{proposalID}/apply`, passing its base
schedule revision and a stable idempotency key. If the original slot remains
valid and the moved allocation is unchanged, `POST
/api/v1/calendar/move-proposals/{proposalID}/undo` restores it. Otherwise,
undo returns a reverse preview and leaves the schedule as-is. These operations
change Planner allocations only; they do not write to Portfolio.

## Plan Commitments aggregate (v2)

The Plan page's Commitments view reads `portfolio.schedule` v2 through the
read-only `portfolio-schedule-projection` CLI operation, with no user arguments.
The envelope carries a content revision, observation and freshness timestamps,
availability, completeness, timezone, events, roadmap windows, and per-source
observation metadata. Planner stores the last complete schedule in the selected
private workspace and refreshes once a minute while the view is open. Partial,
unavailable, incompatible, or expired observations do not erase that saved copy;
the view labels the source state and continues to show the last known schedule.
If no complete snapshot exists yet, the latest partial snapshot remains visible
with an explicit incomplete label. Legacy v1 input remains visible with
freshness marked unknown during migration.
The schedule includes dated roadmap windows and the Portfolio delivery,
publication and SEO feed. Event and roadmap provenance stays typed: events expose
their source ID, optional `{line, milestone}` Portfolio reference, and time
meaning; roadmap windows expose their source ID and window time meaning.
The optional `ownerWork` field carries the separate `portfolio.owner-work` v1
projection. Planner preserves its source states and typed work items, including
owner lifecycle, source freshness/completeness, event-time meaning, owner route,
Portfolio reference, and separate provider, accepted-allocation, and outcome
states. It is shown as read-only owner context; absence or unavailable source
states remain unknown rather than an empty successful source.

### Empty and non-fresh schedule states

The UI distinguishes a complete fresh empty schedule from incomplete or saved
empty data. For a partial response with no dated rows, it says that other work
may be missing and keeps the read-only retry available. If Portfolio is
unavailable, stale, incompatible, or still on the legacy contract, an empty
last-good snapshot is identified as saved content while the source state and
freshness are shown above it. This wording does not infer that the current
Portfolio schedule is empty. A healthy complete empty response retains the
ordinary “no dated work” message.

The primary Month calendar follows the same rule while preserving personal
events, accepted allocations, deadlines, and the date-grid add flow. A complete
fresh empty month gets the ordinary empty-calendar note. A partial empty month
warns that other work may be missing. An unavailable source with no last-good
snapshot says no saved Portfolio schedule is available, and a stale or
unavailable last-good empty month is explicitly identified as saved schedule
content. These empty notes describe Portfolio visibility; they do not claim
that the user's local calendar has no events unless all local and source rows
are empty. Unknown or legacy observations without a saved schedule also say
that no complete schedule is confirmed.

This is presentation over the existing versioned read projection. It does not
change owner mappings, import partial source work into Planner commitments, or
grant a live source read. Synthetic component tests cover partial-empty and
unavailable-empty cases and retry availability.

Operator stance (verbatim): “...the most reliable setup is one where the agents are antifagile to our infra, meaning that all of the planning should still work just fine even if personal-planner or other scenarios are broken or experience downtime. But at the same time, I do want to make sure that all things we have planned to progress these projects are properly stored in a data-driven, ssot way and that the portfolio steward can see everything and that personal-planner can see it too.”

Operator stance (verbatim): “Most problems are solved by removing patches and making the topology more pure and idiomatic. And we are trying to make Vrooli’s understanding of its own work operational: something it can query, execute, check, and improve.”

### Owner context and safe detail links

Planner renders only fields in the current source allowlists. For Content Desk
that is the owner-approved completion meaning and per-item observation time
under `ownerMetadata`; for SEO it is the approved `ownerContext` and item update
time, with `privacyClass: internal_project_metadata`. The Plan view keeps
source freshness, completeness, lifecycle, date meaning, and the separate
accepted-allocation state visible. It does not turn wanted-by dates into time
blocks or accept work implicitly.

Owner links are created by Portfolio and Planner validates the returned route
before rendering an external link. SEO's generated `http://127.0.0.1:<port>`
detail route is linked only when its source-specific item path, snapshot
revision query, and `ownerRouteState: available` match. Portfolio now resolves
the Content Desk UI origin at projection time with the supported
`vrooli scenario port content-desk UI_PORT` locator, joins it to the approved
`/content?workIntentId=<id>` path, and does not persist the port. When Content
Desk is stopped or the port cannot be resolved, Portfolio marks the link
unavailable; Planner shows approved context without rendering a link. Planner
does not start Content Desk or add an auth grant; the SEO owner page still
requires its existing `seo-optimizer:read` authority. Last-good
stale/unavailable labels remain visible, and these fields create no approval,
Planner allocation, provider schedule, or source write. Current authorized
owner observations and allocation linkage remain open PP9 evidence.

Month-calendar owner-work date cards use this same source-specific route
validator. Their detail disclosure opens a link only for the approved local
Content Desk/SEO route shape and shows the unresolved-route message for
relative, unavailable, mismatched, or unsafe routes. They keep approved owner
context in the card title and add no fields beyond the existing allowlist.
The displayed freshness combines the item's source state with the saved
schedule state, so a failed refresh cannot make a previously fresh item look
current. Synthetic regression evidence is recorded in the [PP9 calendar
freshness receipt](../../../../../.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/G10-CALENDAR-OWNER-WORK-FRESHNESS-20261211.md).
Synthetic verification is recorded in the [PP9 Calendar owner details
receipt](../../../../../.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/G10-PLANNER-CALENDAR-OWNER-ROUTES-20261211.md).
The weekly report captures those same owner records when it generates a meeting
edition. Planner displays the live source and keeps dates in the source time
zone. Expand an event for the operator action, agent action, completion check,
and linked milestone name. The weekly report opens the draft and routes the
same item to its project milestone. Portfolio resolves that title from the
current line plan. To move an event or revise an assignment, edit its owning
Portfolio schedule record. The next Planner read and weekly capture use the
new record.

### Minimal envelope examples

This synthetic partial envelope matches the current producer's empty-input
shape. Empty event and roadmap arrays mean the producer successfully observed
no rows for this fixture; they must not be used to represent a failed read.
`partial` remains important: successful reads of these two inputs do not prove
that all domain-owned work is represented.

```json
{
  "contract": "portfolio.schedule",
  "producer": "portfolio",
  "version": 2,
  "revision": "sha256:14614778700776a1e06a2edc4555ac6ff88e40cd51b9efcf6f31a8888babb21c",
  "observedAt": "2026-12-10T12:00:00Z",
  "freshUntil": "2026-12-11T12:00:00Z",
  "availability": "available",
  "completeness": "partial",
  "timezone": "America/New_York",
  "events": [],
  "roadmap": [],
  "sources": [
    {
      "id": "portfolio.operator-schedule",
      "revision": "sha256:4f53cda18c2baa0c0354bb5f9a3ecbe5ed12ab4d8e11ba873c2f11161202b945",
      "observedAt": "2026-12-10T12:00:00Z",
      "availability": "available",
      "completeness": "partial"
    },
    {
      "id": "portfolio.roadmap",
      "revision": "sha256:4f53cda18c2baa0c0354bb5f9a3ecbe5ed12ab4d8e11ba873c2f11161202b945",
      "observedAt": "2026-12-10T12:00:00Z",
      "availability": "available",
      "completeness": "partial"
    }
  ]
}
```

These fragments are incompatible with the current consumer: `version: 3` is
unsupported, and a v2 envelope without `sources` lacks required source
observation metadata. A stale or partial observation can remain visible as
last-known context, but it cannot silently replace the last complete snapshot.

```json
{"contract":"portfolio.schedule","producer":"portfolio","version":3}
```

```json
{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"synthetic-r2","observedAt":"2026-12-10T12:00:00Z","freshUntil":"2026-12-11T12:00:00Z","availability":"available","completeness":"complete","timezone":"America/New_York","events":[],"roadmap":[]}
```

## Independent schedule read fault handling

Planner's cached Portfolio schedule boundary is tested with a synthetic incompatible source and transport error. Refresh responses expose `incompatible` or `unavailable`, retain the last-good rows, and preserve the accepted Planner baseline; the focused command and exact assertions are recorded in the [PP9 independent error-detection receipt](../../../../../.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/G10-INDEPENDENT-ERROR-DETECTION-20261211.md). These are isolated handler tests, not a live Portfolio outage or deployed source-identity qualification.

## Daily Portfolio reminders

A linked owner can enable **Daily Portfolio actions (background refresh)** in
Settings → Reminders. The deployment needs a configured Portfolio reader and
Notification Hub delivery. With reminders enabled and the sender ready, Planner
checks the private workspace observation outside quiet hours, refreshing after
15 minutes even when Plan is closed. Opening Plan still refreshes independently.

Planner groups current operator requests into one private reminder per local
day. The notification opens Today and contains no project text. An available
operator schedule can supply requests even when other sources are missing.
Expired, future-dated, unavailable and incompatible observations cannot trigger
a reminder. The v2 schedule currently marks times as unspecified, so the
reminder uses the workspace date and does not imply a booked start. Agent-only
slots, explicit terminal statuses and previous dates are excluded. Hub
acceptance and device delivery are separate receipts.

Today requests the authenticated schedule on open and every minute while
visible. Its private in-app reminders show the current title and operator
action when Show reminders is enabled and quiet hours allow. An observation
older than 15 minutes cannot create a reminder. The local view works with a
configured reader while Hub setup is pending. The background worker starts
from the same schedule contract after opt-in, with no need to open Plan first.
