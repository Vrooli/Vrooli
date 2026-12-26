# Error handling in Tarazed

Distinguish a rejected request, an accepted job that later failed, and a client that stopped waiting. For an existing job, read `image-tools jobs get JOB_ID` before deciding whether to try again. A disconnected browser, transport error or timeout does not cancel work.

## Request errors

Connect methods return Connect codes. REST handlers using [httpx](../../api/internal/httpx/errors.go) send the shared JSON error envelope. Some file endpoints return plain HTTP errors. Check the status and content type before decoding a body as an image.

| Result | Interpretation and next step |
|---|---|
| 400 `invalid_request` or Connect `invalid_argument` | Check JSON fields, the operation, upload names, mask dimensions and required references. |
| 401 `unauthenticated` | The shared installation needs a verified identity. Check the configured issuer and current credential. |
| 403 `forbidden` or Connect `permission_denied` | Check owner authority, Guest view, the caller's role and the decision reason. A different owner cannot be selected by request field. |
| 404 `not_found` | The ID may be absent, expired or outside this owner's scope. Verify the installation and original caller. |
| 409 `conflict` | Read current state before repeating a change. Restoring a library requires an empty destination. |
| 410 on linked media | Reconnect the source or restore an exact copy. A changed original cannot be served from its preview. |
| 429 `rate_limited` | Respect the wait. Guest-code attempts are throttled. |
| 500 `internal` | Correlate the failure with the server log. Preserve the original job or operation ID. |

**Send out** has a [specific contract](../reference/permissions.md#api). `POST /api/v1/safety/send` returns image bytes and `X-Decision-ID` on success, 409 with a question or refusal, or 422 for unavailable data or invalid export options. Read the answer before changing the request. A successful preview grants no permanent authority.

## Job failures

The [failure kinds](../../api/internal/jobs/failure.go) separate `invalid_input`, `interrupted`, `capacity` and review outcomes from a model or runtime `fault`. Unknown legacy kinds map to `fault`. A job still in admission can be waiting for capacity or weights. A drain can end `jobs wait` or `jobs watch` with `unavailable` while the job remains live. See [restart behavior](../operations/RUNBOOK.md#restarting-with-jobs-in-flight).

## Safety review outcomes

| Finding | AI submit gate | Accepted job |
|---|---|---|
| Policy refusal | 403 `forbidden` | `failure_kind=refused` |
| Required reviewer missing, timed out, crashed or returned invalid evidence | 503 `unavailable` | `failure_kind=safety_unavailable` |

Read `safety_action`, `safety_reason` and any structured evidence. A technical failure withholds the result and should prompt checker repair. Neither category counts as a model-quality failure. The server discards under-18 refusals. Only eligible adult-only holds can enter quarantine. A failed quarantine write discards the original and records `safety_quarantine_error`. See the [reviewer contract](SECURITY.md#reviewer-contract).

## Reviewer feedback errors

`RecordSafetyFeedback` labels an existing refusal or flag. An unknown job gives `not_found`. Missing evidence, an ineligible finding or an unrecognized variation gives `failed_precondition`. Invalid labels and notes over 1,000 characters give `invalid_argument`. An unwired feedback store returns `unimplemented`. A storage failure gives `internal`. Feedback cannot alter the original decision or recover bytes.

The [quarantine route](../../api/handlers/safety/quarantine.go) returns 410 for an expired entry and 404 after removal. A missing or incorrect required admin credential blocks image reads with 403. The list RPC distinguishes missing configuration (`failed_precondition`) from a denied request (`permission_denied`).

## AI Gateway generation outcomes

An ambiguous Submit or Wait is never automatically retried. An orderly failed or cancelled job can preserve `result_meta.gateway_execution_evidence_v1` with the execution ID, observed Gateway status, per-variation outcome and known costs. `cost_state=known` with `cost_usd=0` is a reported zero. `cost_state=unknown` omits the amount. `outcome_unknown` always leaves cost unknown.

Failed and cancelled work has no successful result reference or top-level success total. A provider can still report a charge. A successful job total requires provider costs for every dispatched variation. This evidence is written on terminal persistence, so a process crash or database write failure can lose the receipt link. Reconcile the provider record before another paid submission.
