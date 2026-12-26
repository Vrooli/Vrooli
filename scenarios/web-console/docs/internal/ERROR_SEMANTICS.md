# Web Console Error Semantics

This page records the stable rules and links to their owners. It does not
duplicate error codes, transport inventories, or per-action behavior.

## Structured API errors

### Structured Error Type (TypeScript)

The UI representation is `ErrorInfo` in [`ui/src/lib/errors.ts`](../../ui/src/lib/errors.ts).

The server error catalog owns code, category, recovery guidance, and status
mapping: [CODE: api/internal/errorcontract/catalog.go]. The generated
[`ErrorEnvelope`](../../../../packages/proto/schemas/web-console/v1/errors/errors.proto)
owns the response shape. REST and Connect adapters add transport metadata at
their boundaries.

Retry is an action property. A failure is retryable only when the action
boundary can establish that replay is safe, including any required operation
key. A transient cause alone is not sufficient. Unknown failures default to
no retry unless the owning action explicitly declares a stable replay-safety
contract. The error catalog classifies failures; it does not grant replay
safety.

The shared browser error type and REST normalization live in
[`ui/src/lib/errors.ts`](../../ui/src/lib/errors.ts). Structured errors preserve
the stable code, category, retry decision, request reference, and operation
reference where available. Free-form server diagnostics are not copied into
telemetry logs.
React Query metadata type-checks `meta.operation`; missing metadata is logged
with an unclassified operation and an `operation_metadata_missing` signal.
Queries are treated as replay-safe reads for unclassified failures, while
mutations must declare replay safety at their action boundary.

## Correlation and API logs

HTTP requests carry an `X-Request-ID`, which is shared by the response and API
failure record. Operation IDs identify a replay or reconciliation identity;
they are separate from per-attempt request IDs. The shared structured log
writer is [`apihttp.LogAPIFailure`](../../../../packages/api-core/apihttp/failure_log.go);
scenario boundaries provide the domain operation, classification, status,
transport, and safe cause type.

Request completion logging, REST response fallback, and Connect interception
are implemented at their respective transport boundaries. Domain-specific
catalog entries remain in the web-console error catalog, not in this page.

## WebSocket Error Protocol

Before upgrade, errors use the HTTP error contract. After upgrade, the existing
wire frame is `{ "type": "error", "data": "..." }`. The API records
server-side transport failures with request and resource correlation. A normal
client disconnect is not a service failure.

The browser cannot read a failed WebSocket handshake response. It reports
handshake and post-upgrade failures with a stable operation and request ID;
post-upgrade failures also use the client outbox because the successful
handshake does not prove that the later failure reached the API log.
Transport recovery behavior belongs in [SEAMS.md](SEAMS.md) and its owning UI
transport code.

## Client-Side Failure Handling

The browser emits `web_console_action_failure` and queues a bounded report
when a request ID is unavailable or a post-upgrade failure needs client-side
evidence. Its payload is defined and validated by the generated
[`ClientFailureReport`](../../../../packages/proto/schemas/web-console/v1/errors/errors.proto)
schema. The API enforces the schema with Protovalidate; the browser uses the
generated message for serialization and leaves semantic validation to the
receiver. Reports contain stable identifiers and classifications, not raw
messages or arbitrary context.

The receiver is same-origin, accepts at most 2 KiB, and responds with `204`
after logging or suppressing a duplicate event. Its process-local deduplication
window is bounded to 1024 event IDs. The browser retries network and transient
server failures, drops permanently rejected reports with a diagnostic
containing the response classification, and continues to later events.

Delivery is best effort, not durable telemetry: browser storage can be
unavailable, capacity evicts oldest entries, `sendBeacon` has no acknowledgement,
and a browser that never returns cannot deliver its queue. This path improves
correlation for failures without a server request reference; it does not
replace server logs or an auditable event store. The implementation is in
[`ui/src/lib/errors.ts`](../../ui/src/lib/errors.ts),
[`ui/src/api/clientFailures.ts`](../../ui/src/api/clientFailures.ts) and
[`api/client_failures.go`](../../api/client_failures.go).

## Sync Warning Data Loss Notification

Session broadcast coalesces output for slow clients. Crossing its bounded
pending buffer discards the pending suffix and marks the client for a resync;
consumers must treat that signal as data loss and request a fresh snapshot.
The implementation owns the threshold and wire notification in
[`api/session/broadcast.go`](../../api/session/broadcast.go).

## Maintainers

Keep the catalog, protobuf schema, shared log writer, and transport adapters as
the sources of truth. Add new semantics at the boundary that can classify the
failure, then link that owner here only when it changes the stable contract.
