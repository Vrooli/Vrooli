# Creating Subscriptions

Persistent subscriptions let you react to events from other scenarios without modifying the source. This is how notification-hub enables "get notified when a backlog item completes" without changing swarm-manager.

Implementation: [CODE: internal/subscription/subscription.go] | Store: [CODE: internal/subscription/sqlite.go] | Webhook delivery: [CODE: internal/subscription/webhook.go] | CRUD API: [CODE: api/handlers_subscription.go] | UI: [CODE: ui/src/pages/SubscriptionsPage.tsx], [CODE: ui/src/pages/SubscriptionHealthPage.tsx]

## Subscription Types

| Type | Use Case | Delivery |
|------|----------|----------|
| **Webhook** | Service-to-service integration | POST to a URL with retry and HMAC signature |
| **SSE** | Real-time UI or long-lived consumer | Reconnectable SSE stream with Last-Event-ID |

## Creating a Webhook Subscription

```bash
curl -X POST http://localhost:${API_PORT}/api/v1/subscriptions \
  -H 'Content-Type: application/json' \
  -d '{"name":"notify-on-completion","owner_scenario":"notification-hub","event_pattern":"swarm-manager.backlog.item-completed.v1","delivery_type":"webhook","delivery_target":"http://localhost:15200/api/v1/hooks/events","enabled":true}'
```

Every time a `swarm-manager.backlog.item-completed.v1` event is ingested, vrooli-events POSTs it to the target URL.

### Webhook Request Format

```http
POST /api/v1/hooks/events HTTP/1.1
Host: localhost:15200
Content-Type: application/json
X-Vrooli-Events-Event-ID: 0f3c…
X-Vrooli-Events-Idempotency-Key: 0f3c…
X-Vrooli-Events-Signature: sha256=abc123def456...

{"event_id":"0f3c…","event_type":"swarm-manager.backlog.item-completed.v1","source_scenario":"swarm-manager","payload":{…},"delivered_at":"2026-12-19T07:30:00Z","publisher_verified":true}
```

The HMAC-SHA256 signature over the body lets receivers verify the event came
from vrooli-events.

`source_scenario` is what the publisher claimed. `publisher_verified` is present,
and `true`, only when vrooli-events proved that claim at ingest from the
publisher's own `<source>-event-publisher` principal (see
[Publisher proof](../reference/api-endpoints.md#publisher-proof-observation-only)).
It is absent when the publisher presented no credential, a credential for a
different source, an invalid one, or when the authenticator could not be reached.
The signature covers it, so a subscriber that acts on a source's claim can
refuse deliveries without it. A delivery filled later by
`deliveries/reconcile` is rebuilt from the stored event and never carries it.

## Using Glob Patterns

Subscribe to broad categories using globs:

```bash
curl -X POST "http://localhost:${API_PORT}/api/v1/subscriptions" \
  -H 'Content-Type: application/json' \
  -d '{"name":"all-swarm","owner_scenario":"notification-hub","event_pattern":"swarm-manager.**","delivery_type":"webhook","delivery_target":"http://localhost:15200/api/v1/hooks/events","enabled":true}'

curl -X POST "http://localhost:${API_PORT}/api/v1/subscriptions" \
  -H 'Content-Type: application/json' \
  -d '{"name":"all-completions","owner_scenario":"notification-hub","event_pattern":"**.completed.v1","delivery_type":"webhook","delivery_target":"http://localhost:15200/api/v1/hooks/events","enabled":true}'

curl -X POST "http://localhost:${API_PORT}/api/v1/subscriptions" \
  -H 'Content-Type: application/json' \
  -d '{"name":"all-backlog","owner_scenario":"notification-hub","event_pattern":"*.backlog.*","delivery_type":"webhook","delivery_target":"http://localhost:15200/api/v1/hooks/events","enabled":true}'
```

## Testing a Subscription

Before relying on it in production, verify delivery works:

```bash
SUBSCRIPTION_ID=123
curl -X POST "http://localhost:${API_PORT}/api/v1/subscriptions/${SUBSCRIPTION_ID}/test"
```

This sends a synthetic test event matching the pattern and reports whether delivery succeeded.

## Monitoring Subscription Health

```bash
curl "http://localhost:${API_PORT}/api/v1/subscriptions/${SUBSCRIPTION_ID}/health"
```

Shows: total delivered, total failed, consecutive failures, last delivery timestamps, and delivery status (`active` or `circuit_broken`). `circuit_broken` records an exhausted webhook delivery; it does not disable the subscription or prevent other queued events from being delivered.

After fixing the target, retry one exhausted dead-lettered event through `POST /api/v1/subscriptions/{id}/deliveries/retry`, supplying its event ID and the row's current cumulative failed-attempt count. The count must be a positive multiple of five; early terminal rows such as invalid stored payloads cannot be repaired through this API. Successful delivery does not increment the existing `attempts` field. The Events service requeues only that persisted event payload. The dispatcher makes at most five attempts in the new cycle, with backoff starting again at one second. A repeated or stale request conflicts instead of opening another cycle. The separate `POST /api/v1/subscriptions/{id}/deliver` endpoint remains a one-shot send and does not reconcile queue history.

```bash
curl -X PUT "http://localhost:${API_PORT}/api/v1/subscriptions/${SUBSCRIPTION_ID}" \
  -H 'Content-Type: application/json' -d '{"enabled":true}'
```

## Example: Notification Hub Integration

notification-hub subscribes to events and routes them to devices:

```bash
curl -X POST http://localhost:${API_PORT}/api/v1/subscriptions \
  -H 'Content-Type: application/json' \
  -d '{"name":"backlog-complete-notify","owner_scenario":"notification-hub","event_pattern":"swarm-manager.backlog.item-completed.v1","delivery_type":"webhook","delivery_target":"http://localhost:15200/api/v1/hooks/events","enabled":true}'

curl -X POST http://localhost:${API_PORT}/api/v1/subscriptions \
  -H 'Content-Type: application/json' \
  -d '{"name":"policy-violation-notify","owner_scenario":"notification-hub","event_pattern":"vrooli-events.policy.violation.v1","delivery_type":"webhook","delivery_target":"http://localhost:15200/api/v1/hooks/events","enabled":true}'

curl -X POST http://localhost:${API_PORT}/api/v1/subscriptions \
  -H 'Content-Type: application/json' \
  -d '{"name":"needs-attention-notify","owner_scenario":"notification-hub","event_pattern":"**.needs-attention.*","delivery_type":"webhook","delivery_target":"http://localhost:15200/api/v1/hooks/events","enabled":true}'
```

notification-hub receives these webhooks, matches them against user-configured notification preferences, and delivers via ntfy (iPhone push), email, SMS, or webhook.
