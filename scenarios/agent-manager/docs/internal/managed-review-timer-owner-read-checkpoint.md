# Managed review timer owner-read checkpoint

> “Most problems are solved by removing patches and making the topology more pure and idiomatic. And we are trying to make Vrooli’s understanding of its own work operational: something it can query, execute, check, and improve.”

## Scope

Source-only managed Research Desk → Agent Manager review timer callback slice.
No credentials were issued, deployment was performed, or live runtime action
was run.

## Durable owner path

Research dispatch reservations retain a commission-keyed `ResearchDispatch`
row whose `entity_id` is the reserved task UUID. The new reservation read
interface resolves by commission or task UUID, does not filter on ordinary
receipt expiry, and validates reservation type/status, task identity, timestamp,
key-to-commission binding, and the canonical packet/input digest fields. Generic
idempotency checks continue to reject the reserved namespace.

An exact-session lookup can now resolve a candidate run from Agent Manager's
existing run repository, then use that run's persisted task UUID to identify its
unique retained Research Desk reservation. Multiple reservations for one task
are rejected as ambiguous. The Web Console must use its live
session/thread/owner/turn binding before invoking the new callback endpoint.

## Source-owned run lookup

Agent Manager now has an orchestration lookup that takes only an exact Web
Console session and Codex thread. It first uses the persisted session index,
then requires one candidate with live or parked status, interactive Codex
execution, the managed Research caller marker, and the Research orchestration
scope. It resolves that candidate's task UUID through the durable reservation
read; missing reservation, duplicate reservations, duplicate run candidates,
and non-managed runs are rejected.

## Callback intent registration

The dedicated Web Console callback role can register a source-owned intent
only after that exact lookup and retained reservation read. The intent stores
run, task, commission, reservation key, Web Console session, app-server owner
generation, thread, turn and provider call ID. Its deterministic identity key
hashes run/session/generation/thread/turn/call; retries with the same exact
coordinates return the same pending receipt, while a conflicting binding is
rejected. Pending receipts survive expiry cleanup and are listed in bounded
pages after restart. Generic idempotency check/reserve/complete/fail paths
cannot reinterpret them.

`owner_generation` is a required callback coordinate captured by Web Console
from its managed owner object; it is not a tool argument. It fences intent
identity across owner replacement. Agent Manager does not independently query
the app-server's active turn ID at registration, so Web Console integration
must call this route only after its provider decoder accepts that exact active
turn. This route does not claim independent turn freshness proof.

Registration means `awaiting_settlement` only. The endpoint has no park/wake
effect and does not treat a provider request as turn-settlement evidence. It
also does not arm a timer: a later owner must read the retained due time from
Research Desk and separately obtain authoritative Web Console settlement
proof before acting. No model-proposed due time is accepted.

## Park generation fence

`ParkRunInput` now carries `ExpectedNativeOwnerGeneration`. Interactive Codex
review timers require that exact value; the park owner first checks the live
retained Web Console session against it, then checks native observation
generation against both the retained session and expected generation before it
mutates the provider goal or writes a parked run. The legacy in-run park path
captures its expected generation from the current retained session server-side.
Non-review park producers retain their existing behavior. Replaced session or
observation generations leave the native goal and run lifecycle unchanged.

Managed Codex review parks also require `ExpectedNativeGoalObjective`. The park
owner derives the admitted native objective from the persisted run and current
Codex runner capabilities, compares the supplied settlement objective with
that value, and passes the derived objective into Web Console's automatic goal
mutation. That mutation re-reads the current native goal under the owner lock
and refuses if the objective changed. The in-run review path derives this value
server-side; a future settlement consumer must compare the Web Console receipt
objective through this same park contract before calling `ParkRun`. A changed
objective leaves the run unparked and the native goal unchanged.

## Evidence

`cd scenarios/agent-manager && (cd api && go test ./internal/adapters/database -run 'TestResearchDispatch(Read|)' -count=1)` passed.

`go test ./internal/adapters/database -run 'TestManagedReviewTimerIntent' -count=1`
passed. Focused callback auth canaries passed with the handler production files
and `managed_review_timer_callback_test.go`; they cover the dedicated verified
Web Console principal, wrong subject/scope, unverified and human callers,
child-bearer mixing, caller run-ID refusal, missing coordinates, and owner
refusal. Focused source-owned orchestration canaries compiled and passed with
production orchestration files plus `research_dispatch_owner_test.go`. Wiring
compiled via `go test ./internal/wiring -run '^$'`.

The generation/objective canary passed with production orchestration files and
`managed_review_park_generation_test.go`; it accepts an exact session/native
generation and refuses missing, replaced-session, or replaced-observation
generations with zero goal writes and no parked handle. It also refuses a
changed objective: the owner receives the compare request and rejects it
without changing goal status. The ordinary package test command remains
blocked by unrelated `mail_waiter_test.go` references to undefined
`orchestration.RunWaiter`; the focused canary passed by compiling the production
orchestration source files and this test file directly.

Focused tests cover successful commission/task lookup after ordinary expiry,
namespace isolation, missing owners, binding/key mismatch, malformed checksums,
trailing JSON, and ambiguous task ownership. The callback storage verifies
restart recovery, exact duplicate idempotency, generation-fenced replacement,
and that generic complete/fail/cleanup calls cannot advance a pending intent.
Repository-backed orchestration
canaries cover exact session/thread lookup, decoy sessions/threads, live and
parked eligible ownership, non-managed candidates, duplicate reservations,
duplicate run candidates, and missing selectors. The orchestration package's
normal test command is currently blocked at compile time by unrelated existing
`mail_waiter_test.go` references to missing `RunWaiter`; the focused test was
compiled and passed with only the orchestration production source files and
this canary file.

## Remaining

Web Console does not yet call this endpoint from its decoded provider callback;
its dedicated principal is declared in source only. There is no authoritative
endpoint yet to read current/settled turn state or Research Desk's next-review
due time, and no owner consumes pending records. Therefore no timer is armed and
no park/wake occurs. The live missed-wake proof remains unimplemented; this
checkpoint does not claim those acceptance criteria.
