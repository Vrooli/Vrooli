# Observability — Prose Studio

## Diagnosing interrupted work

Distinguish an unavailable studio from a stalled writing request or a blocked training service.

## Signals

Check lifecycle readiness, then the affected operation. Compare the last confirmed generation with the copy open in the browser. For training, record the job ID and the last owner event.

## Logs

Use `make logs` in the scenario directory. Share only redacted errors and operation IDs. Exclude briefs, drafts, sample text, personal paths and access tokens.

## Metrics

Time filtered library requests against a known dataset. Report the percentile, dataset size and host conditions with each [measurement](../internal/PERFORMANCE.md). For generation, check the model receipt. Missing usage cannot establish a zero bill.

## Alerts / Health

After a restart, run `vrooli scenario wait prose-studio`. On failure, inspect the [runbook](RUNBOOK.md) before retrying writes. A healthy API does not establish that a provider can run a particular model.

## Telemetry Gaps

A lost response may follow a successful write. Reconcile the request by ID before submitting another. Check paid work and permissions with the owner.

## Cross-References

See [storage recovery](DESK.md), [release checks](DEPLOYMENT.md) and the [observability guide](../../../../docs/architecture/scenario-observability.md).
