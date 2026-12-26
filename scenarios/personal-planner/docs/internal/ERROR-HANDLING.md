# Error Handling

## Shared contract

This is the canonical Planner policy for turning failures into safe, actionable
feedback. The [shared transport guide](../../../template-manager/docs/internal/ERROR-HANDLING.md)
owns the common Connect and REST envelope pattern. Planner owns domain meaning,
user recovery, and routing a recurring failure to its owner.

## Scenario details

### Current boundaries

- Proto operations return typed domain errors. Each domain maps them to
  Connect codes in `api/internal/<domain>/service_error_mapping.go`. The UI
  reads them in `ui/src/observatory/data/rpcErrors.ts`: conflicts
  (`aborted`, `failed_precondition`) re-read before writing again, and
  `unimplemented` falls back quietly. Failure toasts ("Not saved: …") keep the
  input and take their reason from `reasonOf`, one function driven by a
  code → behaviour table:

  | Connect code | Owner sees |
  |---|---|
  | `invalid_argument`, `failed_precondition`, `already_exists`, `aborted` | The server's message when it is one plain sentence; otherwise the code's localized line (`observatory.errors.invalid`, `precondition`, `duplicate`, `conflict`). |
  | `not_found`, `unauthenticated`, `permission_denied`, `resource_exhausted`, `unavailable`, `deadline_exceeded`, `canceled`, `unimplemented` | Only the localized line for the code (`notFound`, `signedOut`, `notAllowed`, `busy`, `unreachable`, `unsupported`). |
  | `internal`, `unknown`, `data_loss`, any other code, network failures and non-Connect errors | Only `observatory.errors.generic`. Server text is never shown. |

  "One plain sentence" is a rule, not a review: non-empty, at most 200
  characters, a single line, no double quotes or backticks (Go's `%q`
  identifiers: ids, idempotency keys, provider identities), no leading
  `field:` prefix, and no braces or angle brackets. Domain messages that
  should reach the owner must meet it; anything else falls back to the
  localized line automatically. Known messages that fall back today because
  they quote identifiers or prefix field names: goals, focus, work, workspace,
  inbox and integrations `Invalid*` errors (`field: reason`), and the
  revision/duplicate errors that quote an id or key in calendar, goals, focus
  and integrations. Rewording them as plain sentences is owned by each domain.
  Tests: `ui/src/observatory/data/rpcErrors.test.ts`.
- REST operations use `api/internal/httpx.WriteError` and the shared error
  envelope. A few handlers currently use route-specific string codes.
- Domain errors are not yet all classified into the shared categories below
  by one runtime mechanism, and no single owner-feedback signal has been
  proven across the scenario. Per-domain mappings and route-specific codes
  remain the implementation facts; this policy does not claim that every
  failure is logged, correlated, alerted, or tested.
- The calendar event REST handler now maps invalid, missing, conflicting, and
  internal failures to the shared error envelope with safe recovery copy in
  `api/handlers/calendar/events_http.go`; it no longer returns `err.Error()`
  values that can contain an event ID, idempotency key, provider identity, or
  revision. Its focused handler coverage still needs to assert those values
  are absent before PP4 can treat this remediation as verified.

Do not add a second transport or duplicate the shared envelope. When a local
code is needed, preserve the transport contract and document the semantic
category and recovery below. Do not expose SQL, provider payloads, credentials,
private source content, or stack traces in user-facing copy. If the current
path cannot provide a safe actionable message, record that gap for PP4 instead
of forwarding an unknown internal error to the UI.

### Failure classes and recovery

Classify the observed failure at the boundary that owns the failed fact or
action. Use the transport code as evidence, not as the whole diagnosis: one
Connect code can represent multiple domain outcomes.

| Failure class | Evidence and signal | User action and recovery | Owner |
|---|---|---|---|
| Invalid request or unsupported value | Reproducible input and field/contract validation result; normally `invalid_argument` or `invalid_request`. | Keep the draft, identify the field or supported range, and let the user correct it. Do not retry unchanged input. | The domain that validates the request. |
| Missing or unauthorized record | Authenticated subject, requested operation, and privacy-safe `not_found`/`unauthenticated`/permission result. Do not use unauthorized probes to reveal record existence. | Reopen the correct workspace or select an available record. Retry only after access or identity changes. | Workspace/access boundary and record owner. |
| Stale revision, duplicate command, or invalid transition | Expected/current revision or idempotency identity and before/after state; commonly `aborted`, `already_exists`, or `failed_precondition`. | Preserve the current state, refresh it, explain the conflict, then require a deliberate new action. A retry must not imply success. | The authoritative writer for that state. |
| Dependency unavailable or timed out | Named dependency, request outcome, retryability, last-known revision/freshness, and whether a healthy control succeeds. | Keep last-known accepted facts with honest freshness; offer bounded retry or a supported fallback. Missing input is never free time, completion, or approval. | The integration owner for the failed dependency; Planner owns its fallback. |
| Stale, partial, incompatible, or corrupt source data | Source identity/revision, validation result and prior accepted revision. Distinguish source defects from consumer parsing/storage failures. | Preserve the last-good view and accepted allocations, label freshness/partiality, and direct correction to the source owner. Do not silently accept or discard the observation. | Source owner for source data; Planner for consumer validation and preservation. |
| Capacity, limit, or policy refusal | Exact constraint and schedule inputs that made the action infeasible; commonly `resource_exhausted`, `out_of_range`, or `failed_precondition`. | Explain the constraint and safe alternatives. Never relax protection or move fixed time silently. | Scheduling policy owner. |
| Internal or unknown failure | Operation, boundary, safe error code, trace/correlation identity if available, and a healthy control. `internal` alone is not a root cause. | State that the operation did not complete, preserve the prior state/draft, and offer retry only when it is safe. Show no internal detail. | Owner of the failing boundary until evidence routes it elsewhere. |

### Signal and debt feedback

For every confirmed defect, outage, refusal, or unknown failure selected for
PP4 evidence, record a short receipt with:

1. **Observed behavior:** user-visible symptom, trigger, affected workflow, and
   exact failing boundary.
2. **Classification:** confirmed defect, expected refusal, dependency outage,
   stale/partial/incompatible input, or unknown cause. Keep unknown until
   evidence narrows it.
3. **Signal:** the stable safe code and the existing log, metric, alert, or
   owner inbox route that detects it. Include a request/correlation identity
   only if the active boundary provides one. If no signal or route exists, name
   that as the gap; do not invent an unowned dispatcher or hardcoded address.
4. **Recovery:** the invariant preserved, user action, retry/idempotency rule,
   and the source or service that must recover.
5. **Owner and recurrence:** the responsible owner, recurrence or user-impact
   evidence, prioritization disposition, and a regression guard at the seam
   that owns the behavior.

Exercise one planted fault and one healthy control through the same detector.
The planted fault must produce the expected categorized signal and route;
the healthy control must not create a failure signal. An unrun detector,
missing owner route, or absent recurrence disposition keeps the corresponding
PP4 evidence open. Repeated costly failures return to the owning workstream's
priority review with the receipt; logs and status summaries alone do not close
the feedback loop.

### Related policy

- [Planner Flows](../concepts/FLOWS.md) defines the user-visible state and
  transition invariants.
- [Planner Integrations](../concepts/INTEGRATIONS.md) defines dependency
  outage and freshness behavior.
- [Security](SECURITY.md) defines privacy and redaction requirements.
- Engineering maturity checklist (`~/.vrooli/research/topics/personal-planner-maturity/knowledge/ENGINEERING-MATURITY-CHECKLIST.md`)
  routes PP4's planted-fault, healthy-control, owner-feedback, boundary, and
  test-seam evidence.
