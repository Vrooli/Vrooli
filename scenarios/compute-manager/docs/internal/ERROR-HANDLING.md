# Error Handling

> **Status: partially implemented.** The provider, intent, provisioning,
> enrollment, reconciliation, expiry and transport packages now implement
> typed errors and bounded failure paths. The taxonomy below still includes
> post-launch branches that are not implemented.

Most scenarios treat error handling as a presentation problem: turn a
failure into a message a caller can act on. Here it is a cost problem
first. Every error in this scenario is one of four things, and which
one it is decides what happens next:

1. **A refusal**, where nothing was spent and nothing was created. This
   is the cheapest outcome available and it is often the correct one.
2. **A retryable fault**, where the same call may work later and
   retrying it does not risk creating a second billable machine.
3. **A non-retryable fault**, where retrying either cannot help or
   would cost money.
4. **A finding**, which is not an error at all in the transport sense.
   It is a durable observation an operator acts on.

The mistake this document exists to prevent is collapsing those four
into one path. That collapse is not hypothetical: the upstream
reference metering client does exactly it, and the consequence is
recorded in [`PROBLEMS.md`](PROBLEMS.md).

## Proto-Typed Operations

Proto-typed UI, CLI, and inter-scenario calls use Connect-RPC. Errors
move through three layers:

1. Domain and service code returns typed sentinels such as
   `intent.ErrDuplicateKey` or `instance.ErrNotFound`.
2. The API transport edge maps those sentinels to `connect.Error`
   values in `internal/<domain>/service_error_mapping.go`.
3. The UI receives `ConnectError`, maps `ConnectError.code` to an
   `errors.<code>` i18n key with `ui/src/lib/errorMessage.ts`, and
   renders localized copy.

The CLI uses the same `connect.Error` values through cli-core. Human
output is English for now; future CLI i18n should use the same code
names as the UI catalog instead of string-matching messages.

Two rules are specific to this scenario and neither is optional.

**A sentinel must survive the boundary it describes.** A provider
timeout, a rate limit, a quota exhaustion and an authentication failure
are four different situations with four different correct responses, so
they are four sentinels rather than one wrapped transport error. A
caller that cannot tell them apart cannot decide whether to retry, and
a caller that retries the wrong one creates a second machine.

**An error that may have created something is not the same as an error
that definitely did not.** The provider client returns a distinct
sentinel for a call whose outcome is unknown, and every caller treats
it as "possibly created" rather than "failed." This is the failure the
intent-before-action ordering exists for, and it only works if the
error path preserves the distinction that the ordering makes
recoverable.

## Sentinel Mapping

### Provider errors

The provider adapter's four methods produce one of these. The retry
column is the load-bearing one: **retryable here means it is safe to
issue the same call again**, which for `Create` means safe only with
the original idempotency key.

| Sentinel | Cause | Connect code | Retryable | What must happen |
|---|---|---|---|---|
| `provider.ErrTimeout` | The call did not return in time | `deadline_exceeded` | **No, not blindly.** | The outcome is unknown, so the instance may exist. Never re-issue a create without the original idempotency key. Mark the intent for reconciliation and let the sweep resolve it. This is the most dangerous error in the file, because it looks transient and is not. |
| `provider.ErrRateLimited` | The provider is throttling us | `resource_exhausted` | Yes, with backoff | Back off and retry. Carry the original idempotency key on a create. A sweep that trips this should slow down rather than drop the remaining pages, because a partial sweep reads as a clean one. |
| `provider.ErrQuotaExceeded` | The provider's own account limit is reached | `resource_exhausted` | No | Retrying cannot help; the limit is on their side and needs an operator. Distinct from a rate limit despite sharing a code, because one clears on its own and the other does not. Release the reservation and mark the intent refused. |
| `provider.ErrUnauthenticated` | The credential is missing, expired or revoked | `unauthenticated` | No | Fail fast and loudly. Never log the credential, the request, or a truncated form of either. A revoked token is the expected case, not an exotic one, because credentials resolve per call rather than at boot. |
| `provider.ErrInvalidSpec` | The requested size or region does not exist at this provider | `invalid_argument` | No | Refuse before any provider call where the adapter's declared facts already make the answer knowable. A validation that only happens at the provider is a round trip spent to learn something we could have known. |
| `provider.ErrNotFound` | The instance is absent at the provider | `not_found` | No | On `Destroy` this is success, not failure. See the destroy section below. On `Describe` it is a reconciliation finding. |
| `provider.ErrUnknownOutcome` | The call failed after the request was sent, with no usable response | `unavailable` | No | Treat as possibly created. The intent is already durable, so the sweep will match whatever exists. |

### Domain errors

| Domain error | Connect code | UI i18n key |
|---|---|---|
| `ErrInvalid<Entity>` | `invalid_argument` | `errors.invalid_argument` |
| `Err<Entity>NotFound` | `not_found` | `errors.not_found` |
| `meter.ErrOutOfCredit` | `resource_exhausted` | `errors.out_of_credit` |
| `meter.ErrCeilingExceeded` | `resource_exhausted` | `errors.ceiling_exceeded` |
| `enroll.ErrOnboardingKeyUnavailable` | `failed_precondition` | `errors.enrollment_unavailable` |
| Unknown service or repository error | `internal` | `errors.internal` |

When you add a domain, keep the mapping file next to that domain's
service layer. The handler should call the mapper instead of switching
on domain error types inline.

### The out-of-credit refusal, and why its branch order matters

A tenant with no credit is not a fault. It is the system working: the
reservation is refused, no provider call is made, nothing is created,
and the caller is told which ceiling it hit so it can do something
about it. The response must name the ceiling, because "refused" with no
number is indistinguishable from a bug to the person receiving it.

**Branch on the out-of-credit status before any circuit-breaker
logic.** This is the specific ordering that must not be reversed, and
it is written here rather than left to the client library because the
reference client gets it wrong. That client discards the decoded error
body on any non-success status and returns only the code, so a genuine
refusal and a server fault arrive identically, and it counts refusals
toward its breaker. The consequence is that a handful of users out of
credit opens the breaker for everyone, which converts a correct
per-tenant refusal into a fleet-wide outage. A working example exists
in the fleet: the switchboard metering client surfaces the response
body.

So the order is fixed:

```
response arrives
  -> is this the out-of-credit status?    -> refusal. Do not touch the breaker.
  -> is this a ceiling refusal?           -> refusal. Do not touch the breaker.
  -> otherwise                            -> fault. Now the breaker may count it.
```

A refusal is never a breaker event, never an alarm, and never an
`internal` code. It is a `resource_exhausted` that names a limit.

The same discipline applies to the per-tenant ceiling in
`COMPUTEM-P1-002`. Refusing a request that would cross a ceiling is the
product working, and a provider spend alert that only sends mail is
what this replaces.

### Reconciler findings are not errors

The reconciler produces rows, not failures. A finding is written,
returned in a list, and acted on by something else. Four things follow
from that and each has bitten a real implementation somewhere:

- **A sweep that produces findings is a successful sweep.** It does not
  return an error, does not alarm on its own, and does not fail a
  health check. Findings are the output, not the exception.
- **The reconciler never resolves.** It destroys nothing, settles
  nothing, releases nothing and adjusts nothing. A reconciler defect
  that can act is a reconciler defect that can destroy a paying
  customer's running node, which is why automated resolution would be a
  contract change rather than a feature.
- **A finding that the reconciler cannot classify is still a finding.**
  Divergence it does not understand is recorded as divergence, not
  swallowed. The row is the point.
- **A sweep that fails partway is an error, and it must not be reported
  as a clean sweep.** A provider rate limit that truncates the
  inventory listing produces a partial comparison, and a partial
  comparison that reads as complete will report every unlisted instance
  as missing. Fail the sweep, record why, and retry.

The one error the reconciler does raise is a cost divergence beyond
threshold, and even that is an alarm rather than an action. Provider
billing data lags by hours to more than a day, so it is a
reconciliation signal and never a control.

### A destroy that fails or times out

A failed destroy can still cost money. Keep the original release key.
An untouched pending claim can resume after a crash. Once dispatch was
recorded, verify the exact provider ID without another delete. A timeout,
rate limit, accepted request or missing inventory row leaves the outcome
uncertain. Escalate continued visibility to the owner. An exact absence
permits settlement. Recover a failed settlement under the original hold.
[The operator procedure](../operations/RUNBOOK.md#verify-the-instance-side-drain)
also covers a stalled sweeper. Bridge trust cleanup is separate.

### Enrollment failures before and after acquisition

Without a usable owner-authorized Bridge key and fixed deadline, refuse
the purchase as `refused_bootstrap` before the reservation. If the server
already exists, preserve billing and original expiry while enrollment
is pending. An ambiguous dispatch needs the original Bridge operation.
A stale or conflicting binding needs explicit owner review. Suppress
deployment settings until an active, online, trusted membership matches.

### What must never reach an error path

- **A credential value.** Not in a message, not in a wrapped error, not
  in a log line, not in a debug dump, not truncated. A provider token
  is the ability to create unlimited billable machines, so its
  appearance in an error string is the worst outcome available in this
  scenario. Provider call logging records the idempotency key and the
  outcome, not the request.
- **A raw provider response body**, which can carry account
  identifiers, quota details and occasionally echoed request material.
  Map it to a sentinel at the adapter boundary and log the sentinel.
- **A stack trace on a refusal.** A refusal is an expected outcome.
  Rendering it like a crash trains the reader to ignore real crashes.

## Multipart REST Exceptions

Opaque file bytes are not proto payloads, so a future upload would need a
documented REST multipart exception with proto-typed metadata. Compute Manager
currently has no multipart route; active endpoint errors use Connect-RPC and
the UI maps `ApiError.code` through `errorMessage(...)`.

**This scenario has no multipart endpoints and is not expected to grow
one.** Everything it moves is structured and small: instance records,
intents, reservations, findings, and a rendered first-boot
configuration. The exception is documented here so that its absence is
a decision rather than an oversight, and so that anyone who reaches for
it has to justify the reach.

Use this split:

- Connect-RPC for messages that can be described by proto.
- REST multipart for file bytes, if bytes ever appear.
- Proto metadata responses for REST upload results.

Do not introduce a second general JSON transport for internal scenario
calls. If the payload is structured and Vrooli-owned, add a proto
service method.

## Cross-references

- [`PROBLEMS.md`](PROBLEMS.md): the reference client that collapses refusals into faults, the ten-minute reservation window, and the refund path that silently does nothing
- [`DECISIONS.md`](DECISIONS.md) records the distinct failure modes before and after allocation
- [`SEAMS.md`](SEAMS.md): the boundaries these errors cross
- [`SECURITY.md`](SECURITY.md): the credential handling rules the error paths must not break
- [`../concepts/FLOWS.md`](../concepts/FLOWS.md): the orderings a failure has to unwind correctly
- [`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md): what each dependency does when it is unavailable
