# Time Requests: asking for the owner's time

Any Vrooli app can ask Personal Planner for some of the owner's time — "45
minutes of meal prep by Friday, ideally in the evening". The app says what it
needs; Planner fits it into the owner's free time with the same placer that
places the owner's own work, reminds the owner when it is due, and answers
where it went. Planner never calls the app back: the app reads its requests'
state when it wants to.

## Integrate in a few lines (Go)

```go
import (
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/api-core/timerequests"
)

credential := credentialauthority.ServiceCredential(
	timerequests.CredentialIdentity("nutrition-planner"), timerequests.CredentialField)
planner := timerequests.NewClient("nutrition-planner", credential)

view, err := planner.Upsert(ctx, timerequests.Request{
	ExternalID:     "prep-2026-W52",      // your stable id for this need
	SourceRevision: plan.Revision,        // changes whenever the need changes
	Title:          "Meal prep for the week",
	Kind:           "meal_prep",          // a kind registered for your app
	DueDate:        "2026-12-21",         // place on or before (owner's timezone)
	Preferred: []timerequests.Window{{StartMinute: 17 * 60, EndMinute: 20 * 60, Strength: 0.6}},
})
if !timerequests.PlannerReminds(view, err) {
	// Planner is unavailable, the owner turned you off, or the request waits
	// for the owner: send your own reminder if you want one.
}
```

When the need goes away, `planner.Withdraw(ctx, "prep-2026-W52")`. To learn
what changed, `planner.List(ctx, sinceRevision)` returns your requests whose
answer changed after `sinceRevision` and the revision to pass next time;
`planner.Get(ctx, externalID)` reads one. `ErrPlannerUnavailable` means
Planner or its owner workspace cannot be reached; `ErrRefused` means Planner
refused the request (not registered, invalid field). Neither should stop
your app.

Other languages call the Connect service
`vrooli.personal_planner.v1.requests.TimeRequestService`
(`packages/proto/schemas/personal-planner/v1/requests/requests.proto`) at
Planner's discovered API with the same bearer token.

## What Planner does with a request

| Field | Meaning |
| --- | --- |
| `external_id` | The app's id; one request per app and id. |
| `source_revision` | The same revision again is a no-op, so retries are safe. A new revision replaces the facts. |
| `kind` | One of the kinds registered for the app; gives the default length and the Inbox label. |
| `minutes` | Length (at most 480). 0 uses the kind's default. |
| `earliest_local_date`, `due_local_date` | Not before, and on or before, in the owner's timezone. |
| `preferred[]` | Soft time-of-day windows (optional ISO weekdays, 0-1 strength). |
| `not_before_minute`, `not_after_minute` | Hard time-of-day bounds. |
| `needs_me` | Whether the block takes the owner's attention. Absent uses the app's default. |
| `placement_hint` | `ASK` to suggest the owner approves first; the owner's own choice wins. |
| `open_url` | Where the owner continues: an in-app path (`/plan`) or an absolute http(s) address. |

A request that needs the owner becomes the owner's flexible work (origin
`<app>:<external_id>`) and is placed like their own: inside working hours,
never over events that count or blocks the owner placed by hand, before its
due day, preferring its windows. Placed work stays put while its slot stays
valid. A slot whose time passes un-finished is never erased: Planner keeps it
as non-counting "missed" history on that day (visible on Today and the
Calendar) and re-places the work in the next free time, so the owner can see
what slipped and where it moved. If it cannot fit by its due day it is placed
at the earliest fit after and flagged ("Won't fit by Dec 22."). The owner can
move it (it is then pinned), hand it back to the planner, finish it, drop it
or put it off; the app sees each as the request's state.

A request that does not need the owner (`needs_me: false`, e.g. "thaw the
stock") is shown beside the owner's time without taking any of it, and
Planner does not remind for it (`planner_reminds` is false).

States: `PLACED` (see `placements`), `WAITING_FOR_OWNER` (in the owner's
Inbox), `UNPLACEABLE` (no free time in the next four weeks), `DECLINED` (the
owner said no, dropped it, or turned the app off), `DONE`, `WITHDRAWN`.

## Owner control

Settings > Apps (and `personal-planner time-requests apps` /
`set-policy <app> --policy auto|ask|off|default`) lists each registered app
with **Place automatically**, **Ask me first** or **Off**. The owner's choice
beats the request's hint, which beats the app's registered default. Waiting
requests appear in the Inbox with **Place** and **Drop**; both can be undone.
The choices travel in workspace backups; the requests themselves stay in the
installation they were filed in.

## Registering an app

Add one entry to `api/internal/apps/apps.json`: id, display name, the Vrooli
scenario whose interface opens its links, colour token, default placement
(`auto` or `ask`), default `needsMe`, and its kinds with default minutes. That
entry also makes the app a calendar source and an Inbox label. Apps that only
report machine activity (FYI) carry an `activity` block instead of kinds.

## Who may call

An app calls with a token for the scenario-authenticator service principal
`<app>-time-requests` (audience `scenario-authenticator:personal-planner-time-requests`,
scope `personal-planner:time-requests`). Planner reads the app id from the
principal name, never from the body, and files the request in the
installation owner's workspace. An app reads only its own requests and
cannot choose policies; the owner cannot file or withdraw requests.

Declare the principal in the calling scenario’s `.vrooli/service-principals.json`.
Preview it with `scenario-authenticator service-principals sync --only <app>-time-requests`.
Application uses the operator’s service-principal administration policy. The CLI supports delegated reconciliation unless the operator has disabled it.

## Studio reviews

Web, Book, Video and Prose Studio request `studio_review` time. Each studio
uses the shared api-core/studioreview worker to check its own queue at
startup, after settings changes and every five minutes. Each starts with
one session capped at 30 minutes. Web budgets five minutes per review,
Prose eight, Book and Video ten. The studio settings allow one to three
sessions per day and independent estimates and limits. Sessions use the
installation’s local date. Keep the host timezone aligned with the owner’s
Planner timezone.

Each visit has a stable date and slot ID. Empty queues and disabled scheduling
withdraw outstanding requests. Queue read failures preserve them. A completed
or declined visit stays closed. The link goes to the studio review queue.
When Planner does not cover reminders, the studio can send one daily
Notification Hub reminder between 8 am and 6 pm host time. Disable that
fallback in studio settings. Planner has separate phone reminder settings.

The registered default is 30 minutes with automatic placement. For a dated review Planner tries the
full duration first. If no continuous slot fits by the due date, Planner tries
successively shorter five-minute increments down to half the request rounded
up to five minutes, with a ten-minute floor. Smaller requests keep their
original length. The request retains its estimate and the returned placements
show the scheduled duration.

## Portfolio and Content Desk

Portfolio never calls Planner. On every placement pass Planner turns the
saved Portfolio schedule ([PORTFOLIO.md](PORTFOLIO.md)) into requests from
the apps that own the work: owner actions become `portfolio` requests due on
their Portfolio day (30 minutes unless Portfolio publishes effort; an
appointment keeps its stated time), recurring operator time of an active
line becomes one request per occurrence this week and next, and open Content
Desk work Portfolio relays becomes `content-desk` requests (ask first).
Agent-only slots and held lines ask for no time; milestones and line reviews
are day markers on the calendar. An unreadable or stale schedule withdraws
nothing.

## Retired paths

The source-intake intents (`/api/v1/source-intake/intents`,
`/capabilities`, preview/apply/release) and the `personal-planner
source-intake` CLI are retired. The addresses answer `410 Gone` with
`replacedBy: vrooli.personal_planner.v1.requests.TimeRequestService` and a
link to this page. Machine activity (FYI) keeps its own feed; see
[MACHINE-ACTIVITY.md](MACHINE-ACTIVITY.md).
