# Scheduling source intake

## Nooch meal preparation

In Nooch, open a saved meal in **Week → Time & cost** and follow the active
prep link to Personal Planner. The link opens **Nooch meal prep** with a draft
from the saved meal plan. Select **Record observation**, then preview a time
on or before the meal date. Calendar checks the slot against other
obligations, including those outside the current source filter. Accept or
release the reservation explicitly in Planner. The meal plan, preparation
method, and consumption stay in Nooch.

The intent carries active preparation minutes. An unattended step adds no
human effort. If the meal changes, open its latest Nooch handoff before
previewing again. Planner pins the imported revision and refuses an older
preview once it records the newer one.

A Nooch meal date stays the same across devices. Reopen the same saved meal
to retry an import after a lost reply. Planner reuses the recorded
observation and uses the workspace's timezone when previewing or accepting
a prep slot.

After removing or moving a saved meal, open the original day in Nooch's
**Week → Time & cost**. Follow **Review removed prep in Personal Planner**
and record the withdrawal. Planner closes new placement for that prep
item and keeps an existing hold for explicit review and release.
If the slot is filled again, the new meal has a separate prep identity.
Retrying the original source observation cannot reopen the retired item.

## Agent Manager review

For a task you own in Agent Manager, export its current review observation.

```bash
agent-manager task planner-review <task-id> --minutes 30 --timezone America/New_York --include-completion
```

Use your Planner timezone. In **Plan**, choose **Agent Manager review**, open
**Import an Agent Manager review**, and paste the complete JSON output.
Review the source revision and constraints, then preview and accept a date
and time. The accepted slot appears in the shared Plan alongside fixed
events, routines, and other obligations. The Agent Manager view only lists
records from that source.

The export observes the task revision and includes the estimate you supply.
If effort is unknown, omit `--minutes`. Retrying the same export reuses the
delivery key. Changing the estimate or timezone for an already imported task
revision returns a conflict. A newer task revision can carry updated values.
Export the task again after its status changes. A canceled task is withdrawn.
With `--include-completion`, a completed or approved task carries the Agent
Manager completion observation. Without that flag, the export keeps the
legacy withdrawal format. A pending review carries neither terminal outcome.
Planner schedules the imported revision and its 30-day validity period.

The **Agent work (fixture)** view accepts synthetic human review tasks and
passive run milestones. A milestone reserves no time. A review with unknown
effort stays visible until an updated observation supplies an estimate.

## Content Desk work intent

From **Plan → Content Desk work**, record only the approved `internal_project_metadata` for one Content Desk work intent. This manual transfer keeps Planner usable while Content Desk is unavailable; it does not call Content Desk, Portfolio, or another scenario. The import retains the typed source ID, stable work-intent ID, monotonic item revision, and opaque source revision ID. Planner's Work ID, accepted allocation ID, and allocation revision remain separate.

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
| `POST /api/v1/source-intake/content-desk` | Import approved Content Desk owner metadata through the existing intake path |
| `POST /api/v1/source-intake/intents/{id}/preview` | Evaluate a `localDate` and zero-based `startMinutes` |
| `POST /api/v1/source-intake/intents/{id}/apply` | Accept those exact fields with the preview `digest` and `idempotencyKey` |
| `POST /api/v1/source-intake/intents/{id}/release` | Release using the current `allocationRevision` and `idempotencyKey` |
| `POST /api/v1/source-intake/intents/{id}/planner-estimate` | Record a human-supplied Planner estimate separately from source effort |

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
effort remains unknown; the estimate endpoint is Planner-owned and available
only for this registered source. `wanted_by_date` is not a preferred work date.
Only `open` source items are schedulable. Planner rejects source-completed
status; source completion stays with Content Desk.

The owner’s view can be linked with
`/plan/source-intents?source=agent-manager&intent=<planner-intent-id>`.
