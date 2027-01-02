# Nutrition Planner calendar event contract

Personal Planner owns the accepted calendar event. Nutrition Planner sends commands to Personal Planner and keeps its own nutrition records; the scenarios do not share a database.

## Create

`POST /api/v1/calendar/events` accepts the existing native-event body plus `event_kind`, `idempotency_key`, and `nutrition_origin`. Set `event_kind` to `meal`, `prep`, `cook`, `shopping`, or `fast`. The existing no-origin `personal` event shape and legacy `meal_origin` prep/cook caller remain supported.

```json
{
  "title": "Overnight fast",
  "subject": "Nutrition plan",
  "notes": "Water allowed",
  "event_kind": "fast",
  "availability": "busy",
  "timezone": "America/New_York",
  "all_day": false,
  "start_at": "2026-12-10T20:00:00-05:00",
  "end_at": "2026-12-11T08:00:00-05:00",
  "idempotency_key": "nutrition.v1.home.fast.2026-12-10",
  "nutrition_origin": {
    "contract_version": 1,
    "workspace_id": "home",
    "source_event_id": "fast-2026-12-10",
    "event_kind": "fast",
    "plan_revision": "12"
  }
}
```

`nutrition_origin` fields are `contract_version: 1`, `workspace_id`, stable `source_event_id`, `event_kind`, and positive decimal-string `plan_revision`. `recipe_id` and positive decimal-string `recipe_revision` are optional as a pair for meal, prep, and cook. Shopping and fast must omit recipe identity. Fast events must use a timed interval. The top-level `event_kind` must match provenance. The key must remain unchanged for retries of the same create; using the same key with different content returns `409`.

The `201` response is the complete durable event, including generated `id`, `revision: 1`, timestamps, normalized `event_kind`, and the exact `nutrition_origin`. Replaying an identical create returns the original event. A key lookup after an uncertain response is `GET /api/v1/calendar/event-commands/{idempotency_key}` and returns the same event or `404`.

## Review and update

List an inclusive local-date range with `GET /api/v1/calendar/events?start_local_date=YYYY-MM-DD&end_local_date=YYYY-MM-DD`; response shape is `{ "events": [ ... ] }`. Fetch one current event and revision with `GET /api/v1/calendar/events/{event_id}`.

Update with `PUT /api/v1/calendar/events/{event_id}` using the editable event fields and `expected_revision`. A successful response is the complete event at the next revision. A stale revision returns `409`; reload the event before retrying. Nutrition provenance and type are immutable after create and are returned on update.

## Cancel

`POST /api/v1/calendar/events/{event_id}/cancel` accepts `{ "expected_revision": 2, "canceled": true }` and returns the complete event with its new revision and `canceled: true`. Repeating an already completed cancellation returns the unchanged event. A stale revision for an event that is not already canceled returns `409`.

Restoring an event uses the same endpoint with `canceled: false` and the current revision. It restores the same event ID, advances its revision, and retains its command lookup and immutable provenance. Reopening a Nutrition handoff checks the owner-scoped command key first, so it presents the accepted event for review instead of trying a second create.

## Prefilled create handoff

Open Personal Planner at `/plan` (it redirects to Calendar on the proposed day and opens the nutrition drawer) with these URL encoded query fields:

| Query field | Required | Meaning |
| --- | --- | --- |
| `nutrition_event_kind` | yes | `meal`, `prep`, `cook`, `shopping`, or `fast` |
| `nutrition_title` | yes | Proposed calendar title |
| `nutrition_notes` | no | Proposed notes; pass an empty value when none |
| `nutrition_start_at` | yes | RFC3339 start instant with an explicit offset |
| `nutrition_end_at` | yes | RFC3339 end instant with an explicit offset, after start |
| `nutrition_timezone` | yes | IANA timezone for the event |
| `nutrition_workspace_id` | yes | Nutrition Planner workspace ID, 1–100 letters, digits, `.`, `_`, or `-` |
| `nutrition_source_event_id` | yes | Stable source ID for this planned Nutrition event |
| `nutrition_plan_revision` | yes | Positive decimal-string plan revision |
| `nutrition_recipe_id` | optional pair | Recipe identity for meal, prep, or cook |
| `nutrition_recipe_revision` | optional pair | Positive decimal-string revision for the recipe |

For example, construct the URL with `URLSearchParams` using the field names above. Personal Planner derives the calendar date from the start instant and timezone. It opens the nutrition drawer with the event fields and provenance prefilled; opening the link never creates an event. The owner must review the proposal and click **Add to calendar**. The editor uses the existing create API and a stable key of `nutrition.v1.{workspace_hex}.{source_event_hex}`; each component encodes each Unicode code point as six lowercase hexadecimal digits. Reopening the same handoff cannot create a duplicate. After a successful save, Calendar moves to the event's day and opens the accepted event in its drawer.

An existing-event link (`/plan?event={event_id}&date=YYYY-MM-DD`) loads the owner-scoped event and presents its current revision and Nutrition Planner provenance for review. Existing generic event links and legacy meal-block links remain supported.

## Prep and cooking time review

Prep and cooking sources use the same typed `nutrition_origin` record and `nutrition.v1` command namespace. Their Nutrition Planner link carries the stable source identity, plan revision, pinned recipe identity, preferred local date, timezone, and an optional duration. It opens `/plan/meal-block`, which redirects to Calendar and opens the nutrition drawer, where the owner chooses the local start time and explicitly selects the earlier or later occurrence when a daylight-saving fold repeats that time. A nonexistent local time is rejected. The editor converts the reviewed wall time into an offset-bearing instant and only creates the event after **Add to calendar**. This preserves the typed source while keeping schedule time and DST interpretation under the Personal Planner owner.

Older prep/cook links without `contract=nutrition.v1` still create and read their original `meal_origin` records. Those records remain immutable and are not rewritten by typed handoffs. Typed source keys are `nutrition.v1.{workspace_hex}.{source_event_hex}`, with each Unicode code point encoded as six lowercase hexadecimal digits, and are namespaced to the verified Personal Planner owner. Repeating the source handoff first looks up the accepted event. The owner can reopen that event, edit its calendar fields, cancel it, or restore it; these operations retain the original Nutrition provenance and revision history.
