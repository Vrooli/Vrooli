# Scheduling source intake

## Nooch meal preparation

In Nooch, open a saved meal in **Week → Time & cost** and follow the prep
link to Personal Planner. The link lands on the Inbox's handoff card ("Nooch
wants to add"). **Add to Inbox** records the observation; the prep then waits
in the Inbox like any app request, and scheduling it checks the slot against
every obligation. A link already delivered shows where it stands (waiting,
already on the calendar, or newer in Planner) instead of adding it twice. The
meal plan, preparation method and consumption stay in Nooch.

The intent carries active preparation minutes; an unattended step adds no
human effort. Planner pins the imported revision and refuses an older one.
A lost reply is safe to retry from the same link.

When a meal is removed or moved, Nooch's **Review removed prep in Personal
Planner** link shows "Nooch removed this from its plan". **Remove it here
too** records the withdrawal; if time was booked, the card says so and
**Free that time** releases it. A refilled slot is a new prep identity, so
retrying the original observation cannot reopen the retired item.

Meal blocks (not prep) use the calendar event contract in
[`../nutrition-event-contract.md`](../nutrition-event-contract.md).

## Agent Manager review

For a task you own in Agent Manager, export its current review observation.

```bash
agent-manager task planner-review <task-id> --minutes 30 --timezone America/New_York --include-completion
```

Use your Planner timezone. Pipe the complete JSON output to
`personal-planner source-intake import --file -`. The review then waits in the
Inbox as an app request; scheduling it from there places it alongside fixed
events, routines and other obligations. `source-intake preview` and `accept`
do the same from the CLI.

The export observes the task revision and includes the estimate you supply.
If effort is unknown, omit `--minutes`. Retrying the same export reuses the
delivery key. Changing the estimate or timezone for an already imported task
revision returns a conflict. A newer task revision can carry updated values.
Export the task again after its status changes. A canceled task is withdrawn.
With `--include-completion`, a completed or approved task carries the Agent
Manager completion observation. Without that flag, the export keeps the
legacy withdrawal format. A pending review carries neither terminal outcome.
Planner schedules the imported revision and its 30-day validity period.

Synthetic human review tasks and passive run milestones are accepted for
testing. A milestone reserves no time. A review with unknown effort stays in
the Inbox until an updated observation or the owner's estimate supplies one.

## Content Desk work intent

Content Desk work reaches Planner only through Portfolio's owner work (below); Planner records only the approved `internal_project_metadata` for one Content Desk work intent and does not call Content Desk itself. The record retains the typed source ID, stable work-intent ID, monotonic item revision, and opaque source revision ID. Planner's Work ID, accepted allocation ID, and allocation revision remain separate.

Content Desk's `wanted_by_date` remains a due boundary. It does not prefill a Planner work date or reserve time. Content Desk does not export remaining effort in this projection, so Planner records effort as unknown and blocks preview until the owner enters a separate Planner estimate. That estimate is stored with Planner's intake record, not written to Content Desk. The title is a short label derived from the approved semantic type; the owner route stays attached to the source reference.

Only an open item may be registered as schedulable work. A newer item revision replaces the observed metadata and marks existing accepted time for review without moving it. Explicit withdrawal marks accepted time for review and holds it until the owner releases it in Planner. An incomplete/omitted import does not withdraw known work. Source completion remains in Content Desk; Planner does not mirror or set it.

Use an exact request key for retries. Same-revision replays return the existing intent, changed content at the same item revision conflicts, and lower item revisions cannot replace newer source data. After import, the owner explicitly records a Planner estimate, previews a slot, and accepts it. The resulting Planner Work item and allocation are visible in the source intent's revision details. PP6's separate move proposal flow can move that allocation and conditionally undo the move without changing Content Desk.

The bounded v1 intake is fixture/manual-import only; it does not establish a live Content Desk/Portfolio reader, current source-row binding, or cross-scenario authorization. See the [PP9 G5 Planner disposition](</home/matthalloran8/.vrooli/research/topics/personal-planner-maturity/work/PP9/SCHEDULE-INTEGRATION/G5-PLANNER-DISPOSITION-20261211.md>) for the exact synthetic proof.

## CLI handoff

You can pipe the complete export into Planner with the current workspace
authority. Use `--file /path/to/observation.json` for a saved export.

```bash
agent-manager task planner-review <task-id> --minutes 30 --timezone America/New_York --include-completion \
  | personal-planner source-intake import --file - --json
personal-planner source-intake list --source agent-manager --json
```

Use the Planner intent ID returned by import. Choose the civil day and
start minute in the source timezone. For example, `660` is 11:00.

```bash
personal-planner source-intake preview <intent-id> --date <date> --start-minute 660 --json
personal-planner source-intake accept <intent-id> --date <date> --start-minute 660 \
  --digest <preview-digest> --idempotency-key <accept-key>
personal-planner source-intake show <intent-id> --source agent-manager --json
personal-planner source-intake release <intent-id> \
  --revision <allocation-revision> --idempotency-key <release-key>
```

Import and preview work without reserving time. Use a fresh preview after a
conflict. After an uncertain command result, repeat the exact arguments and
retry key.

## Apply and release

Intake and preview leave the calendar unchanged. The explicit accept action
rechecks the observed source revision, its expiry, eligible windows, and
Planner’s current constraints together. A changed or occupied slot requires
a fresh preview. A source that supplies timed eligibility windows must use
the Planner timezone. A Nooch meal with only a civil date uses the
workspace timezone. The chosen slot must be within 28 days and unambiguous.

A newer observation or a terminal source withdrawal marks an accepted
reservation for review. Existing time stays reserved until the owner
releases it with the current allocation revision. Release changes only the
Planner reservation. Agent execution and completion remain at the source.
A withdrawn occurrence remains withdrawn across duplicate, delayed, and
higher-sequence deliveries. A new occurrence has its own identity.

Source observations and operational pins stay in the original workspace.
Native exports preserve already accepted local timing as Planner-owned
planning history. The returned backup carries no source authority.

## Machine activity (FYI)

Long-running jobs on this machine appear in Planner as "just so I know"
items: Image Tools jobs expected or observed to run at least two minutes, and
Storage Manager disk cleanups (routine temporary-file retention only when a
run takes two minutes or more), and Agent Manager scheduled agent batches
(`agent_run`, opening at `/runs/<id>`). They never take your time: Planner stores
them apart from schedulable source work, so they create no Work item, no
reservation, and never change capacity, forecasts, or the Inbox.

Each app publishes `<app>.activity.v1` events on Vrooli Events using the
shared `api-core/machineactivity` contract: job ID and object type, title,
category (`agent_batch`, `generation`, `training`, `backup`, `cleanup`,
`deploy`, `other`), state (`queued`, `running`, `done`, `failed`, `canceled`),
optional detail line and progress, planned and actual start and end, an
app-relative owner route, and a monotonic `sequence`. Publishing is best
effort: when Vrooli Events or Planner is down the job runs unchanged.

Planner keeps one subscription (`personal-planner-machine-activity`,
pattern `*.activity.v1`) and receives signed deliveries at
`POST /api/v1/source-intake/activity-events`. Only sources registered in
`GET /api/v1/source-intake/capabilities` with an `activity` feed are applied,
and only to the installation owner's workspace. The newest `sequence` wins; a
replay is a no-op and an older observation never rewinds a job. Finished
activity is kept for 35 days.

| Method and path | Purpose |
| --- | --- |
| `GET /api/v1/source-intake/activity?from=<RFC 3339>&to=<RFC 3339>` | Jobs whose window overlaps the range (up to 62 days). An unfinished job with no known end runs until now. |
| `GET /api/v1/source-intake/activity/{id}` | One job |
| `PUT /api/v1/source-intake/activity/{id}/watch` | `{"notifyWhenDone": true}`: "tell me when it ends". The choice survives later observations. |

### Opening an item in its app

An owner route is a path inside the source's own app (`/jobs/abc`), so the
browser cannot open it alone. Every response that shows one also carries the
absolute address it opens: `openUrl` on activity jobs and intents (REST), and
`open_url` on calendar feed items and Inbox items (Connect). The server
resolves it with api-core `discovery.ResolveExternalURL` for the host the
browser reached Planner at (forwarded host first), using the app named by the
source's `scenario` in the capabilities registry. It is `""` when the source
has no app, the route is not an in-app path, or the app cannot be resolved;
the UI then shows no "Open in" action.

The owner can also record activity through `POST /api/v1/source-intake/intents`
with `kind: "activity"`, `attention: "none"`, an `activity` facts object, an
`observedAt`, and no effort, timing window, constraints, or occurrence key.

To add a publisher, register its source with an `activity` feed in
`api/internal/sourceintake/contract.go` and publish with
`machineactivity.NewPublisher(ctx, "<app>")`.

## Source contract

All routes use the existing private Vrooli workspace. URLs, callbacks,
delegated service identities, and workspace identifiers are outside this
shape. Every identity and delivery key is scoped to the current
workspace. After a lost response, repeat the exact same request and key.

| Method and path | Purpose |
| --- | --- |
| `GET /api/v1/source-intake/capabilities` | Discover registered kinds and validation mode |
| `GET /api/v1/source-intake/intents?source=agent-manager` | Read the latest Agent Manager observations and owned reservations |
| `POST /api/v1/source-intake/intents` | Submit a versioned JSON observation or tombstone |
| `POST /api/v1/source-intake/intents/{id}/preview` | Evaluate a `localDate` and zero-based `startMinutes` |
| `POST /api/v1/source-intake/intents/{id}/apply` | Accept those exact fields with the preview `digest` and `idempotencyKey` |
| `POST /api/v1/source-intake/intents/{id}/release` | Release using the current `allocationRevision` and `idempotencyKey` |

An observed review uses schema version 1, `kind: "human_work"`,
`attention: "exclusive"`, `effort.basis: "source"`, and
`constraints.allowedActions: ["reserve_review"]`. An agent milestone uses
`kind: "marker"`, `attention: "none"`, and an empty action list.
Nooch active prep uses `appId: "nutrition-planner"`, `objectType:
"meal_prep"`, and `constraints.allowedActions: ["reserve_prep"]`.
It carries the saved meal's `timing.preferredLocalDate`.
Each reference includes `appId`, `objectType`, `objectId`, an optional
`occurrenceKey`, an opaque `sourceRevision`, and numeric `sequence`.
The sequence determines order. A tombstone supplies `removed: true`
and the same reference with the next observed sequence. Agent Manager can
also provide `outcome: "completed"` on a tombstone. Planner preserves the
imported outcome with the source revision. The outcome leaves any accepted
reservation in place until explicit owner release.

Content Desk uses `appId: "content-desk"` and `objectType:
"marketing.work-intent"`. Its item revision is the monotonic sequence and
`source_revision_id` is retained as the opaque source revision. The reference
also stores the exact item revision independently from the opaque token. Source
effort remains unknown; the Planner estimate (the Inbox `ESTIMATE` action) is
Planner-owned and available only for this registered source. `wanted_by_date` is not a preferred work date.
Only `open` source items are schedulable. Planner rejects source-completed
status; source completion stays with Content Desk.

Planner reads open Content Desk owner work from Portfolio's schedule
(`ownerWork`, contract `portfolio.owner-work` v1); the eligibility rule is
`portfolioread.ContentDeskOwnerWork`. Eligible work waits in the Inbox as
owner work until the owner decides: scheduling it, or giving its estimate,
delivers it through this intake path (the owner's decision is the delivery).
Every Portfolio schedule observation (the owner's refresh and the opted-in
reminder worker alike, through `sourceintake.ObservePortfolioSchedule`)
delivers newer revisions of work Planner already took in, and Content Desk's
withdrawals (its tombstone, relayed by Portfolio as `withdrawn`; see
`portfolioread.ContentDeskWithdrawals`). Held time for changed or withdrawn
work appears in the Inbox for keep or release; withdrawn work with no held
time simply leaves the Inbox. Planner derives the owner link from the stable
work id, so Portfolio need not publish a Content Desk route.
The owner records the Planner estimate with the Inbox `ESTIMATE` action
(`inbox triage --action estimate` in the CLI); there is no separate REST route.

Links of the form
`/plan/source-intents?source=agent-manager&intent=<planner-intent-id>` open the
Inbox, where the request waits.
