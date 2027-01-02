# Agent runtime contract

Agent Manager signs a workspace and run identity. Child identities inherit
the parent workspace and can only narrow scopes and expiry. Secrets Manager
rejects a workspace mismatch and evaluates the active grant at every use.

The typed credential contract has four stages:

1. `RequestAccess` creates a durable, digest-bound request. Send `places` with item IDs and operations, a `reason`, a deadline interval in `duration_seconds` and an `idempotency_key`. An existing grant is optional. Supply `replaces_id` when revising scope. Older clients may send a single item and operation.
2. `GetAccessRequest` or `WaitAccessRequest` returns status and decision metadata. On approval each place carries its grant ID. A timeout leaves the request available under the same ID.
3. `CreateBrokerSession` and `ExecuteBrokerOperation` perform a bounded,
   origin-pinned operation.
4. `RevokeBrokerSession` or the run terminal cleanup seam invalidates the
   capability.
5. Call `FinishAccessRequest` with the request ID and an optional short report. The caller must be the worker that asked. The service records the worker’s own words, retires job-specific grants and closes their sessions. A standing Always grant remains available for later jobs. The report is self-reported activity. Verify any external outcome separately.

Run-bound browser, SSH, and broker handles are revoked when the Agent Manager
run reaches a terminal state. A copied external machine enrollment token is
one-time and becomes unusable after principal revocation.

The broker response is labeled `brokered`. The Hermes-compatible process
hydration path is a separate, explicit `runtime_injection` mode: the receiving
process gets the raw value in its ephemeral environment and the caller receives
a time-bounded hydration lease. The control-plane lifecycle owner must revoke
that lease on stop, failure, and restart. Revocation reports two facts
separately: `future_delivery_stopped` means the authority will not hydrate a
new process, while `process_exposure: already_running_process` records that an
already-started process may still hold its inherited environment until it
exits. Metadata and capability discovery never include credential values or
unauthorized item metadata.

Deployment credentials use the same stable `logical_id` plus `field` address
across resources, scenarios, local services, desktop packages, and remote
targets. `generate`, `prompt`, `delegate`, and `strip` remain deployment
strategies: generated values are stored through the authority and included in
inventory and recovery coverage, prompt values remain operator supplied,
delegated values are fetched at runtime, and stripped values are omitted from
the package manifest so startup cannot request them. A provider outage is
reported as unavailable or absent; it is never converted into a request to
recreate an unknown value.
