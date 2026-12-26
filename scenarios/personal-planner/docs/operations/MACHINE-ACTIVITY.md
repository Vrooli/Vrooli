# Machine activity (FYI)

Long-running jobs on this machine appear in Planner as "just so I know"
items: Image Tools jobs expected or observed to run at least two minutes, and
Storage Manager disk cleanups (routine temporary-file retention only when a
run takes two minutes or more), and Agent Manager scheduled agent batches
(`agent_run`, opening at `/runs/<id>`). They never take your time: they create no Work item, no reservation, and
never change capacity, forecasts, placement or the Inbox.

Each app publishes `<app>.activity.v1` events on Vrooli Events using the
shared `api-core/machineactivity` contract: job ID and object type, title,
category (`agent_batch`, `generation`, `training`, `backup`, `cleanup`,
`deploy`, `other`), state (`queued`, `running`, `done`, `failed`, `canceled`),
optional detail line and progress, planned and actual start and end, an
app-relative owner route, and a monotonic `sequence`. Publishing is best
effort: when Vrooli Events or Planner is down the job runs unchanged.

Planner keeps one subscription (`personal-planner-machine-activity`,
pattern `*.activity.v1`) and receives signed deliveries at
`POST /api/v1/source-intake/activity-events`. Only apps registered in `api/internal/apps/apps.json` with an `activity`
block are applied,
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
absolute address it opens: `openUrl` on activity jobs (REST), and `open_url` on
calendar feed items, Inbox items and time requests (Connect). The server
resolves it with api-core `discovery.ResolveExternalURL` for the host the
browser reached Planner at (forwarded host first), using the scenario
the app registry names for the app. It is `""` when the source
has no app, the route is not an in-app path, or the app cannot be resolved;
the UI then shows no "Open in" action.

To add a publisher, give its app entry an `activity` block (colour token and
object-type labels) in `api/internal/apps/apps.json` and publish with
`machineactivity.NewPublisher(ctx, "<app>")`. Apps that need the owner's
time use [Time Requests](TIME-REQUESTS.md) instead.
