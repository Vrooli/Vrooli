# Observability — Secrets Manager


This document describes operator-visible signals without recording secret values.

## Signals

Check lifecycle health first. Check project credential availability separately. A healthy API may have a locked vault or an unavailable credential provider. While locked, use waiting and inside counts. After unlock, inspect individual requests and sessions. A single agent may hold several handles.

## Logs

Use `make logs` or `vrooli scenario logs secrets-manager`. Logs may contain resource and scenario identifiers but must not include secret values or access tokens. The API logger applies a final key/value and bearer-token redaction guard; audit details use the same guard and remain metadata-only.

## Metrics

Credential-use activity records successful and failed destination operations. Each
durable event has a workspace-scoped idempotency key and integrity digest, so a
retry after restart does not create a second logical event. `/api/v1/audit`
reports `verified`, `unknown`, or `tampered` evidence status, while
`/api/v1/audit/export` emits the same metadata-only projection with
`payload_policy: metadata_only`.

The iframe bridge captures no network bodies. Secrets Manager disables network
capture for its product iframe, and bridge metadata redacts credential-shaped
fields and sensitive query parameters before host delivery.

## Alerts / Health

Use `/health` and `/api/v1/health` for lifecycle-facing readiness. A missing required resource is an actionable degraded condition.

## Telemetry Gaps

Job completion is the agent’s own report. Verify external effects with the destination. The audit digest checks stored event content. It cannot prove that a privileged database writer has preserved every event. A daily reservation shows a budget commitment, not a provider invoice.

## Cross-References

- [Runbook](RUNBOOK.md)
- [Security](../internal/SECURITY.md)
