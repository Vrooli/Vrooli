# API Reference

Base URL: `http://localhost:${API_PORT}/api/v1`

## Events

### POST /events — Ingest Event

[CODE: api/handlers.go#handleIngest] | [CODE: api/routes.go]

Accepts an event and stores it durably. Returns immediately (202 Accepted) — storage is synchronous but the caller should treat this as fire-and-forget.

**Request Body** (JSON, proto-JSON compatible):

```json
{
  "eventId": "swarm-manager.backlog.item-completed.v1",
  "eventType": "backlog.item-completed.v1",
  "sourceScenario": "swarm-manager",
  "targetScenario": "notification-hub",
  "correlationId": "trace-abc123",
  "payload": {},
  "metadata": {}
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| eventId | string | yes | Structured event ID: `{scenario}.{domain}.{action}.{version}` |
| eventType | string | yes | Event type (typically the last 3 segments of eventId) |
| sourceScenario | string | yes | Scenario that produced this event |
| targetScenario | string | no | Intended target scenario (if directed) |
| correlationId | string | no | Trace grouping identifier |
| payload | object | no | Event-specific data (proto-JSON) |
| metadata | object | no | Additional context (user agent, IP, etc.) |

**Response**: `202 Accepted` with `{"id": <store_id>}`

#### Receipt observations

`vrooli.events.receipt.v1` is the platform receipt type. It requires `correlationId` (the verified Agent Manager run ID), `metadata.operation`, and `metadata.outcome`; `metadata.safe_projection` is limited to 64 KiB. Receipt ingestion requires a valid `X-Agent-Identity-Token` verified by Agent Manager. An unverified header or claimed run ID returns `401` and is never stored as agent-attributed evidence.

Receipts are post-response, best-effort observations. Absence of a receipt means **unobserved**, not failed.

#### Publisher proof (observation only)

A publisher may present `Authorization: Bearer <token>` for its `<source>-event-publisher`
service principal (audience `scenario-authenticator:vrooli-events`, scope
`vrooli-events:publish`; api-core `eventpublisher`). Every accepted event is classified
against that proof and counted, and **nothing about acceptance changes**: an event is
accepted whatever it presents. See [GET /publisher-authentication](#get-publisher-authentication--publisher-proof-counts).

The result travels with the event's webhook deliveries: a delivery body carries
`"publisher_verified": true` only when the publisher's own principal proved the
claimed source (class `authenticated`); otherwise the field is absent. Existing
subscribers are unaffected. A subscriber that must not act on an unproven
source (for example Personal Planner's machine activity) refuses deliveries
without it. See [Webhook Request Format](../guides/creating-subscriptions.md#webhook-request-format).

### GET /publisher-authentication — Publisher proof counts

[CODE: api/internal/publisherauth] | [CODE: api/routes.go]

Read-only. Returns how the claimed `source.scenario` of every accepted event fared against
the proof it came with, since counting began:

| Class | Meaning |
|---|---|
| `authenticated` | a verified event-publisher principal whose source is the claimed source |
| `mismatch` | a verified event-publisher principal for a *different* source: a forgery or a mis-labelled publisher |
| `unauthenticated` | no bearer token; every publisher until its credential is issued |
| `invalid` | a token that did not verify, or verified but is not an event-publisher principal |
| `unverifiable` | a token that could not be checked because the authenticator was unreachable |

The response has `mode` (`observe`), `since`, `totals` by class, `by_family` (event families, the
high-consequence ones first: `answer` for `notification_hub.ask.*`, `decision` for
`*.decision_requested.v1` and `*.decision_withdrawn.v1`, `notification`, `other`) and `rows`
by claimed source, family, class and authenticated source, each with `count`, `first_seen`,
`last_seen` and a `sample_event_id` to find the latest event in the store. Counts are kept in
memory, flushed every 30 s and before each read. Enforcing a family is an operator decision made
from these counts; this endpoint does not enforce anything. `503` when observation is not enabled.

### Receipt projection rules

Receipt projection rules are the central allow-list for typed unary receipt data. Scenario code can propose a bounded candidate projection, but a matching rule is required before `api-core/eventbus` emits it and Vrooli Events independently validates it at ingestion. Fields outside `response_fields`, fields in `redact_fields`, payloads over `max_bytes`, and sampling exclusions are rejected or omitted; no matching rule means no receipt.

`retention_days` is copied from the matching rule into the receipt metadata and stored as an event-specific expiry. The normal pruner removes an expired receipt even when the service-wide event retention window is longer.

| Method | Path | Description |
|---|---|---|
| POST | /receipt-projections | Create a projection rule |
| GET | /receipt-projections | List rules (`source`, `target`, `enabled`) |
| GET | /receipt-projections/:id | Get a rule |
| PUT | /receipt-projections/:id | Replace a rule |
| DELETE | /receipt-projections/:id | Delete a rule |

```json
{
  "source_scenario": "agent-manager",
  "target_scenario": "plan-manager",
  "operation_pattern": "plans.create",
  "response_fields": ["plan_id", "status"],
  "redact_fields": ["internal_note"],
  "max_bytes": 1024,
  "sample_per_ten_k": 10000,
  "retention_days": 30,
  "enabled": true
}
```

### GET /events — Query Events

[CODE: api/handlers.go#handleQuery]

Returns stored events matching the given filters.

| Param | Type | Description |
|-------|------|-------------|
| type | string | Glob pattern on event type (e.g., `swarm-manager.**`) |
| source | string | Filter by source scenario |
| target | string | Filter by target scenario; useful for receipt investigations |
| correlation_id | string | Filter by correlation ID |
| since | string | ISO-8601 timestamp lower bound |
| until | string | ISO-8601 timestamp upper bound |
| order | string | `asc` (default) or `desc` by durable store order |
| before_event_id | string | Exclusive descending keyset cursor; requires `order=desc` and cannot be combined with `since` |
| limit | int | Max results (default: 100, max: 1000) |
| offset | int | Pagination offset |

`before_event_id` addresses a retained event by its public event ID; the store
resolves it to the durable row key and returns older rows. A missing or pruned
cursor returns `400 INVALID_PARAM`. Existing queries remain ascending unless
`order=desc` is explicitly requested.

**Response**: `200 OK` with `{"events": [...], "total": N}`

### GET /events/subscribe — SSE Event Stream

[CODE: api/handlers.go#handleSubscribe] | [CODE: internal/broker/broker.go#Subscribe]

Server-Sent Events stream of incoming events. Supports glob-pattern filtering and reconnection.

| Param | Type | Description |
|-------|------|-------------|
| type | string | Glob pattern filter on event type |
| source | string | Filter by source scenario |
| target | string | Filter by target scenario |

**Headers**:
- `Last-Event-ID`: Resume from this event store ID (replays missed events)

**SSE Format**:
```
id: 42
event: event
data: {"eventId":"swarm-manager.backlog.created.v1","sourceScenario":"swarm-manager",...}

:heartbeat {"subscribers":3,"dropped_count":0}

```

Heartbeat every 30s. Retry interval: 5000ms.

## Policies

### POST /policies — Create Policy Rule

**Request Body**:

```json
{
  "rule_type": "access",
  "source_scenario": "untrusted-scenario",
  "target_scenario": "agent-manager",
  "endpoint_pattern": "/api/v1/runs/**",
  "effect": "deny",
  "priority": 10,
  "enabled": true
}
```

Fields vary by `rule_type`:

| Field | access | rate_limit | circuit_breaker |
|-------|--------|------------|-----------------|
| source_scenario | glob | glob | glob |
| target_scenario | glob | glob | glob |
| endpoint_pattern | glob (optional) | glob (optional) | — |
| effect | allow\|deny | — | — |
| priority | int | — | — |
| max_requests | — | int | — |
| window_seconds | — | int | int |
| burst_allowance | — | int (optional) | — |
| failure_threshold | — | — | int |
| cooldown_seconds | — | — | int |
| success_threshold | — | — | int (default: 1) |

**Response**: `201 Created` with the created rule (including generated `id`)

### GET /policies — List Rules

| Param | Type | Description |
|-------|------|-------------|
| rule_type | string | Filter: access, rate_limit, circuit_breaker |
| source | string | Filter by source scenario pattern |
| target | string | Filter by target scenario pattern |
| enabled | bool | Filter by enabled state |

### GET /policies/snapshot — Fetch Atomic Policy Snapshot

Returns the enabled policy rules and a monotonic `version` for standard API clients. Clients replace their entire local snapshot only when the returned version is newer. This endpoint is for background refresh; it must not be called on the request path.

The snapshot also contains enabled `receipt_projections`; clients use them to decide whether post-response observations may be emitted.

### GET /policies/:id — Get Rule

### PUT /policies/:id — Update Rule

Partial update — only provided fields are changed.

### DELETE /policies/:id — Delete Rule

### POST /policies/:id/override — Circuit Breaker Override

Force a circuit breaker into a specific state. Override expires after TTL (default: 1 hour).

**Request Body**:
```json
{
  "state": "closed",
  "ttl_seconds": 3600
}
```

### POST /policies/evaluate — Evaluate Policy

[CODE: api/handlers_policy.go#handleEvaluatePolicy]

Evaluates all enabled access control rules for the given source/target/endpoint combination. Returns a structured decision.

**Request Body**:
```json
{
  "source": "scenario-a",
  "target": "scenario-b",
  "endpoint": "/api/v1/something"
}
```

**Response**: `200 OK`
```json
{
  "allowed": false,
  "rule_id": 3,
  "rule_type": "access",
  "reason": "denied by access control rule"
}
```

If denied, a violation is automatically logged in the policy_violations table.

### GET /policies/subscribe — SSE Policy Push

SSE stream of policy updates. Used by EmittingResolver and PolicyMiddleware to keep local caches current.

**SSE Events**:
- `policy_snapshot` — Full policy set (sent on initial connect)
- `policy_update` — Single rule created/updated/deleted
- `heartbeat` — Every 30s with `policy_version` counter

### GET /policies/violations — Query Violations

| Param | Type | Description |
|-------|------|-------------|
| source | string | Filter by source scenario |
| target | string | Filter by target scenario |
| rule_type | string | Filter by rule type |
| since | string | ISO-8601 lower bound |
| until | string | ISO-8601 upper bound |
| limit | int | Max results (default: 100) |

**Response**: `200 OK` with `{"violations": [...], "total": N}`

## Subscriptions

### POST /subscriptions — Create Subscription

**Request Body**:
```json
{
  "name": "backlog-notifications",
  "owner_scenario": "notification-hub",
  "event_pattern": "swarm-manager.backlog.**",
  "source_filter": "swarm-manager",
  "delivery_type": "webhook",
  "delivery_target": "http://localhost:15200/api/v1/hooks/events",
  "enabled": true
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| name | string | yes | Human-readable subscription name |
| owner_scenario | string | yes | Scenario that owns this subscription |
| event_pattern | string | yes | Glob pattern matching event types |
| source_filter | string | no | Glob pattern on source scenario |
| delivery_type | string | yes | `sse` or `webhook` |
| delivery_target | string | yes | Webhook URL or SSE reconnect key |
| enabled | bool | no | Default: true |

### GET /subscriptions — List Subscriptions

### GET /subscriptions/:id — Get Subscription

### PUT /subscriptions/:id — Update Subscription

### DELETE /subscriptions/:id — Delete Subscription

### GET /subscriptions/:id/health — Delivery Health

**Response**:
```json
{
  "subscription_id": 7,
  "total_delivered": 1234,
  "total_failed": 5,
  "consecutive_failures": 0,
  "last_delivered_at": "2026-04-05T10:30:00Z",
  "last_failed_at": "2026-04-04T08:15:00Z",
  "status": "active"
}
```

`status` is the delivery-health state: `active` or `circuit_broken`. A
`circuit_broken` value records that a delivery exhausted its automatic retry
budget; it does not disable the subscription or stop delivery of other events.
The direct `/deliver` endpoint below is a one-shot send and does not update the
durable queue or health counters.

### GET /subscriptions/:id/deliveries/:eventID — Read delivery retry metadata

Returns only the delivery status and cumulative failed-attempt count needed
to make a safe retry request. Successful delivery does not increment this
existing queue counter. The stored webhook payload, destination, and last
error are not returned.

**Response**:
```json
{
  "subscription_id": 7,
  "event_id": "example.audit.001",
  "status": "dead_letter",
  "attempts": 5
}
```

### POST /subscriptions/:id/deliveries/reconcile — Fill one missing delivery

For an event that was retained before a matching webhook subscription existed,
`POST /api/v1/subscriptions/:id/deliveries/reconcile` accepts one exact
`event_id`. Events verifies the enabled subscription and its filters, loads the
retained event itself, and inserts a missing delivery row. An existing row is
left untouched, including its payload, status and retry history. The
publisher proof is not stored with the event, so a reconciled delivery never
carries `publisher_verified`. An absent or
pruned event returns 404; a disabled or nonmatching subscription returns 409.
This is a bounded missing-row repair, not a time-range replay or a dead-letter
retry. The latter uses the separate operation below.

### POST /subscriptions/:id/deliveries/retry — Retry one dead-lettered delivery

Requeue one exact durable delivery after its target is repaired. This operation
uses the payload already stored for `(subscription_id, event_id)`; callers
cannot replace it. `expected_attempts` is the row's current cumulative failed-attempt
count and must be a positive multiple of five from a fully exhausted cycle.
Early terminal failures such as invalid stored payloads cannot be repaired
through this API because it never accepts replacement payload. The count makes
a lost-response retry safe: the first request changes the row
from `dead_letter` to `pending`, and a duplicate or stale request conflicts.

**Request Body**:
```json
{
  "event_id": "example.audit.001",
  "expected_attempts": 5
}
```

**Response**: `202 Accepted` with `{"status":"queued","subscription_id":7,"event_id":"example.audit.001","attempts":5}`.
The existing dispatcher performs the next delivery attempt. A matching row
that is absent, not dead-lettered, not at an exhausted five-failure boundary,
or has a different attempt count returns
`409 Conflict` without mutation. Each explicit retry starts one new bounded
cycle of at most five attempts; cumulative failed `attempts` and subscription
health totals remain intact. The cumulative count itself marks cycle boundaries,
so a restart cannot reset or extend the budget. Retry backoff starts again at
one second for the first failure in the new cycle.

### POST /subscriptions/:id/test — Send Test Event

Sends a synthetic event matching the subscription's pattern and returns the delivery result.

**Response**: `200 OK` with `{"success": true, "delivery_time_ms": 45}` or `{"success": false, "error": "connection refused"}`

## Settings & Health

### GET /health — System Health

[CODE: api/handlers.go#handleHealth]

**Response**:
```json
{
  "status": "ok",
  "store": {
    "total_events": 15234,
    "total_payload_bytes": 45678912,
    "oldest_event": "2026-03-06T00:00:00Z",
    "newest_event": "2026-04-05T12:00:00Z"
  },
  "subscribers": {
    "event_sse": 3,
    "policy_sse": 12
  },
  "policy_cache": {
    "rules_loaded": 8,
    "last_updated": "2026-04-05T11:59:30Z"
  }
}
```

### GET /settings/retention — Get Retention Settings

### PUT /settings/retention — Update Retention Settings

**Request Body**:
```json
{
  "retention_days": 60,
  "max_size_bytes": 4294967296,
  "prune_interval_hours": 12
}
```

### POST /settings/retention/prune — Manual Prune

Triggers an immediate prune cycle. Returns count of events deleted.
