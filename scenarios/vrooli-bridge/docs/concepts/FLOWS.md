# Flows — Vrooli Bridge

This document is the canonical workflow and state-transition map for
the scenario. Use it when behavior depends on ordered states, retries,
cancellation, stale completion, background jobs, polling, or mutually
exclusive UI modes.


Use this document to answer:

- Which user/system workflows matter?
- Which workflows have explicit states and events?
- Which transitions are illegal?
- Which tests prove workflow correctness?
- Which flows are known but not modeled yet?

Plain CRUD with no meaningful ordering constraints does not need a
workflow model.

## Flow Inventory

`health` is a stateless reporting domain and ships no workflows. List
each real stateful flow your domains add below, with its owner, trigger,
outcome, statefulness, and validation level.

These are bridge's intended stateful flows. None is modeled yet — this is the documentation-first foundation, so each is at **Level 1 (inventory)** and listed again under Deferred / Unmodeled Flows with its next step. Several (dispatch+run, provisioning) are genuinely Level-5-worthy because they carry retries, cancellation, rollback, and stale-completion risk across a network boundary.

| Flow | Domain | Trigger | Outcome | Statefulness | Validation |
|---|---|---|---|---|---|
| Node bootstrap & pairing | pairing | Operator runs the one-touch installer with a pairing token. | A paired, mutually-authenticated, online node. | issued → installing → dialed-out → redeemed → trusted; failure/expiry paths. | Target Level 4–5. |
| Asking for more | access | A person at a node limited it, and an app or a person here needs more. | A person there says yes or no; a yes lifts that limit to the level asked for. | waiting → allowed, refused or expired (7 days). Survives a restart of either side, and an answer given while the agent is off. | `api/internal/access/service_test.go`, `agent/internal/access/keeper_test.go` |
| One-shot node onboarding | onboard | Operator points the control plane at a raw SSH host. | A paired, ONLINE, auto-starting node — driven end-to-end from bare OS. | pending → ssh_setup → pushing_script → bootstrapping → verifying → (succeeded \| failed \| cancelled); durable, cancellable, restart-reconciled. | **Level 3 (built, tested).** |
| Job dispatch & durable run | dispatch + runs | Operator/automation dispatches a typed job to a node. | A terminal run verdict with logs/artifacts, re-attachable by id. | queued → dispatched → running → (passed/failed/aborted); survives disconnect; stale-completion risk on reconnect. | Target Level 5. |
| Provisioning / sync-to-revision | provisioning | Control plane brings a node to revision R (or updates the fleet). | Node at revision R with reported version, or rolled back. | requested → fetching → setup → verify → (ready/rolled-back); idempotent re-runs. | Target Level 5. |
| Cross-OS deployment gate | gate | deployment-manager requests a cross-OS validation. | Aggregated per-OS verdict → single pass/fail. | fan-out → per-node runs → aggregate → terminal; any-OS-fails-fails-gate. | Target Level 4. |
| Folder transfer | artifacts | An owner sends a folder to a node, or wants one back. | The same files at the other end, each read back. | sending → sent, or waiting → returning → home; failed. Survives a dropped connection and a restart of either side. | `api/folder_roundtrip_test.go`, `api/internal/artifacts/folder_*_test.go`, `agent/internal/foldercarry/`, `packages/api-core/folders/`. |
| Node presence | presence | Agent dial-out connect/disconnect/heartbeat. | Accurate online/offline + readiness state. | offline → online → (heartbeat) → offline; ephemeral. | Target Level 2–3. |

## Flow Details

Document each real flow here with its owner domain, trigger, inputs,
ordered steps, outputs, failure modes, retry/cancel behavior, tests, and
generated subpackages. The worked example below shows the expected shape.

### Folder transfer

Owner domain: artifacts. The engine is `packages/api-core/folders`, and the
node's half is `agent/internal/foldercarry`.

1. The side that has the folder reads it once. It writes a manifest (path,
   kind, permissions, size and hash of every file) and joins all contents into
   one stream, cut into pieces of 2 MiB with a hash each. Many small files so
   cost no more requests than one large file.
2. The control plane sends a signed `FolderCommand`. The node makes the
   requests itself, over its own outbound connection.
3. The receiving side checks room first, then writes into
   `.vrooli-incoming-<id>` beside the destination. A piece with a wrong hash is
   asked for again. After a dropped connection only missing pieces travel.
4. It reads every file back and compares it with the manifest, then renames
   the folder into place. Nothing half done is ever at the destination.

**Replacing a folder** (`if_there: replace`). The old folder steps aside to
`replaced-<id>`, beside its place. It is deleted only once the new one stands
there. When placing fails it goes back at once, and after a restart in between
when the transfer is taken up again. If it cannot go back, for example because
something else is there now, both stay, and `reason_detail` names the path, also for
a folder on a node after a cancelled send. An agent that is not up to date
names it only in its log. Never clear such a folder away without looking: it can be the only copy.

Paths that leave the folder, and names the receiving system cannot hold, are
refused. Links that lead out of the folder and special files are left out and
counted in `left_out_count`.

**When the control plane is off.** A return can be prepared with `leave_at` and
a standby node. The node keeps that order on disk. At that time it tries home
first. After a minute without an answer, or when home has no room, the files go
straight to the standby node and wait there (`waiting`, `place_name`). They come
home by themselves once the control plane is back. A prepared return reports how
large the folder is, so its owner can move `leave_at` as the folder grows.

A computer that only shares its readings is never a place for files. The agent
refuses, and the control plane does not offer it as a standby (`not_allowed`, with
what would change it in `reason_detail`). The return itself stands, so the files
still come home when home is on. A computer limited to readings later drops its
open order. Only files it had accepted before still go home, because they may be
the only copy.

**When a limit is set during a transfer.** It counts at once, in either direction,
wherever it was [set](../internal/SECURITY.md). The transfer fails with
`not_allowed`, `reason_detail` names the limit, nothing half done stays, and the
original is untouched. A folder the limit still allows goes on: `operate` keeps the
files folder and ends full paths. Lifting the limit does not revive a transfer that
failed; it has to be started again. Three cases differ:

- A prepared return waits until its time (`waiting`, `not_allowed`) and is prepared
  again once the limit is lifted. After a limit set from here, the node gets the
  order anew.
- Once its time has come, a return with a standby node that agreed is not given up
  at once for a limit set from here. That node must first have reported again, more
  than ten minutes after that time, without having the files.
- Files a standby node holds already still come home.

**What the state says.** A return is `home` as soon as its folder stands here, also
when nobody asked, when this computer restarted, or when the node was deleted
meanwhile. Cancelling it in that moment is too late and changes nothing. A send can
be `sent` with a reason: `cancelled`, or `not_allowed` for a limit set from here. It
was ended in the moment the node put it in place, so the whole folder is there. Read
the reason before going on with it. Nothing removes that folder by itself;
`RemoveSentFolder` does.

`digest` covers names, contents and links, but not permissions or times, which
some disks do not keep. So the same files have one digest on every computer.

### Remote run

The dispatch → durable-run flow (OT-P0-004/005, built in Phase 3). Owner
dispatches a typed `{scenario, verb, args}` job to a node; the control plane
validates it against the allowlist + the node's scopes, creates a server-owned
run, audits the dispatch, and pushes the typed `JobPush` down the node's held
dial-out channel. The node-agent runs it as the non-privileged runner and
streams `RunEvent`s (STATUS/LOG/EXIT/ARTIFACT_REF) back via the node-facing
`RunsService.ReportRunEvent`.

States: `queued → running → (passed | failed | aborted)`, with
`cancel_requested` and `uncertain` retained until a node EXIT confirms
termination. The run is
**server-owned and durable**: it survives the dispatching client disconnecting
and is re-attachable by id (`runs get`), with a block-once `runs wait` that
returns exactly once on the terminal transition (no polling) or `timed_out` when
its wait window elapses. **Stale-completion safety:** a late event for an
already-terminal run is acknowledged but never changes the verdict. Implemented
at Level 1 (inventory) today; the Level-5 Quint model is future work (the
service's `coordinator` already centralises the transition logic for it).

Code: `internal/dispatch`, `internal/runs`, `agent/internal/exec`. Tests:
`internal/runs/durable_test.go`, `internal/runs/results_test.go`,
`handlers/runs/connect_handler_test.go`.

### Current one-shot onboarding

### Machine enrollment and recovery

The Machine is created before contact. An enrollment request creates a fresh
EnrollmentAttempt with an immutable input snapshot and opaque correlation ID;
the attempt does not reuse a failed terminal operation. First-time CLI onboarding
creates the Machine and returns its durable ID. Reconnects and retries must pass
that explicit ID (`onboard start --machine-id <id>`), which reuses the Machine's
Bridge-managed SSH key and trust record. Bridge never infers historic Machine
identity from a hostname, IP, username, display name, or Node name.

| Checkpoint | Durable write before proceeding | Retry class | Reconciliation / compensation |
|---|---|---|---|
| Machine intent accepted | Machine + ordered locator rows | idempotent create by Machine UUID/version | return existing version conflict or composed detail; never match by locator |
| Attempt created | attempt input snapshot + correlation | new attempt on explicit retry | terminal attempts remain history |
| SSH trust verified | trust reference + host fingerprint state | revalidate before reuse | mismatch fails closed and requires host-key review |
| Pairing issued | correlation-bound issue record | safely resumable only while code valid | expired/burned code creates a new attempt or typed repair |
| Node redeemed | Registry Node + credential + correlation + lineage | idempotent reconciliation | exactly one current Node; never infer it from bootstrap text |
| Service install / Presence | attempt checkpoint + observed result | resume only after checkpoint postcondition revalidation | paired-but-install-failed remains linked and exposes retry/repair |
| Terminal result | immutable terminal outcome + diagnostics | no revival | retry creates `retry_of_attempt_id` |

Enrollment attempt state starts as `created`; only `created` or `running` can
transition to a terminal result. The repository compares the observed state on
write, and the domain owner rejects unknown states and terminal reversal. A
retry is a new linked row, never an update that reopens the old attempt.

Readiness is derived, never written as a single mutable flag:

`MachineService.GetMachine` returns this read-time explanation as
`MachineReadiness`: lifecycle, SSH host-key verification, current Node,
Presence, required observed capabilities, and approval of policy-suggested
scopes are evaluated from their respective owners. A missing suggested scope
is reported as `scope_not_approved:<scope>`; it does not grant that scope.

| Machine lifecycle | SSH trust | paired current Node | Presence | policy approval | Derived readiness |
|---|---|---|---|---|---|
| active | verified | yes | online | approved | ready |
| active | verified | yes | offline | approved | paired_not_present |
| active | mismatch/review | any | any | any | trust_action_required |
| archived/removed | any | any | any | any | unavailable |
| active | verified | no | any | any | managed_connection_only / enrollment_needed |

The current failure trace is specifically **paired then service-install
failed**. Node redemption must durably associate Machine, attempt, and Node
before service installation can fail. The operator receives a typed
`interrupted_or_repair_required` result, not an uncorrelated bootstrap log; a
retry must converge on that Node or create an explicit replacement lineage.

The current `onboard` domain is the orchestration tier that turns a raw,
SSH-reachable host into a paired, ONLINE, auto-starting fleet node in one durable
`OnboardingOp`. It sequences the artifacts the earlier phases built — SSH
first-touch (phase 1), the server-side pairing code (phase 3), and the idempotent
node bootstrap script (phase 4) — so the operator kicks off `onboard start` and
walks away.

It is now the execution engine beneath the Machine/EnrollmentAttempt path.
`StartMachineEnrollment` creates immutable pre-contact intent and an opaque
correlation before SSH starts; the operation remains progress transport,
not the aggregate of record.

**States (persisted):** `pending → ssh_setup → pushing_script → bootstrapping →
verifying → (succeeded | failed | cancelled)`. `succeeded/failed/cancelled` are
terminal; `WaitOnboarding` is the block-once verb that returns exactly once on a
terminal transition (no polling) or `timed_out` when its window elapses.

**Ordered steps (server-side orchestration on a detached context):**

1. **ssh_setup** — SSH first-touch: generate the bridge key, install it with the
   owner's password, retest passwordless. The password is used once and zeroed.
2. **pushing_script** — SCP the bootstrap script to the node.
3. **bootstrapping** — issue a single-use pairing code SERVER-SIDE, then run the
   bootstrap script remotely, injecting the code over **stdin** (env-only, never
   argv/logs). Each `VBOOTSTRAP` stdout marker is parsed into a persisted
   `OnboardingStepEvent` (the 12 bootstrap steps + the run envelope), so the
   progress trail matches the script's actual emitted steps.
4. **correlation resolve** — the orchestrator resolves the Node solely through
   the durable pairing saga correlation, records Machine lineage before
   interpreting bootstrap/service-install failure, and never parses Node identity
   from marker text.
5. **verifying** — the orchestrator confirms that correlated Node is ONLINE in
   the fleet (holds a live dial-out channel ⇒ its control-plane key is pinned).

**Failure taxonomy** (recorded on the FAILED op, machine-branchable):
`ssh_setup_failed`, `script_push_failed`, `pairing_issue_failed`,
`bootstrap_usage_error` (exit 2), `unsupported_platform` (exit 3),
`pairing_failed` (exit 4), `bootstrap_failed` (exit 1/other),
`verify_online_failed`, `interrupted_by_restart`. Every step is idempotent, so a
FAILED op is always safe to retry.

**Durability & interruption:** the op is server-owned and survives the operator
disconnecting. `CancelOnboarding` cancels the op-scoped context; the orchestrator
(the single writer of op state) observes it at the next boundary and drives the op
to CANCELLED. On a control-plane restart, `ResumeInterrupted` (run once at boot)
reconciles any op left non-terminal to FAILED/`interrupted_by_restart` and
terminalizes its correlated Machine attempt as interrupted. Op and attempt writes
are separate; if the attempt write fails after the op is terminal, a later startup
scans terminal correlated ops and retries that write. The old attempt then becomes
a valid immutable predecessor for a new linked retry. A mid-flight SSH/bootstrap
is not checkpointable, and a re-run converges (idempotent).

**Secrets never persist:** there is no column or event field for the SSH password
(request-scoped, zeroed after the key install) or the pairing code (issued
server-side, injected over stdin, zeroed after the remote exec). Both are asserted
absent from DB rows, step events, and captured logs in tests.

**Tests:** `internal/onboard/service_test.go` (state machine incl. cancel +
failure at each phase, dry-run, resume, secret-non-persistence, block-once wait),
`internal/onboard/attempts_test.go` (immutable attempt/retry, pre-contact Machine
intent, and SQLite-seeded restart recovery after an attempt-store failure),
`internal/pairing/correlation_test.go` (correlated redemption replay),
`internal/onboard/sqlite_test.go` (durable round-trip + migrate-never-recreate),
`handlers/onboard/integration_test.go` (full flow through the Connect handler over
a real SSH/SCP/streaming round-trip against an in-process sshd + stub bootstrap;
env-only code delivery + non-leakage; real-SQLite restart-resume). Generated
subpackage: `packages/proto/.../v1/onboard`.

### Cross-OS deployment gate

The cross-OS validation flow (OT-P1-002, built in Phase 6). Owner — or
deployment-manager on the owner's behalf — calls `RunGate(scenario,
target_revision, target_oses[])`. The gate domain:

1. **Selects** one eligible node per target OS — registered + online +
   protocol-compatible + not-revoked + matching OS (lowest node id wins for
   determinism). A target OS with no eligible node is recorded `NO_NODE`.
2. **Fans out** a validation run per selected node by delegating to the SHARED
   dispatch service (the default verb is `scenario test <scenario>`), so each run
   is allowlist-checked, scoped, audited, and tracked as a durable run exactly
   like any other job. Gate reimplements neither dispatch nor run management.
3. **Records** a durable `Gate` + per-OS ledger and returns the gate id
   immediately (the per-OS runs execute concurrently on their nodes).

The aggregate verdict is **recomputed live** from the per-OS runs:
`GetGate` reads the current state without blocking; `WaitGate` blocks once until
every target run is terminal (or the wait window elapses) and returns the final
verdict — no polling. **Aggregation rule:** PASSED only when every OS is green;
ANY failing OS — a non-zero/aborted run OR a `NO_NODE` target — fails the gate
(fail-fast, even while other targets still run), with the offending OS's run id
surfaced for log drill-in. A timed-out gate stays PENDING (`timed_out=true`); it
is durable and re-attachable by id, never assumed green.

deployment-manager consumes this over Connect/JSON (`crossosgate`) and owns the
resulting production-readiness decision (see [`INTEGRATIONS.md`](INTEGRATIONS.md#deployment-manager)).

Code: `internal/gate`, `handlers/gate` (delegates to `internal/dispatch` +
`internal/runs`). Tests: `internal/gate/aggregate_test.go`,
`internal/gate/service_test.go`, `handlers/gate/deployment_manager_test.go`.

## State Machines

List each modeled flow's states, illegal transitions, and how they are
enforced. Plain CRUD with no ordering constraints does not appear here.

| Domain/Flow | States | Illegal Transitions | Enforcement |
|---|---|---|---|
| _(your flow)_ | The ordered/terminal states. | Transitions the contract forbids. | `*.flow.json` contract, generated Quint model, replay tests. |

## Maturity Ladder

Temporal workflows mature in layers. Do not skip the executable layers
to add a standalone formal document.

| Level | Name | What exists |
|---|---|---|
| 0 | Unmodeled risk | Lifecycle behavior exists only inside handlers, components, callbacks, or jobs. |
| 1 | Inventory | The flow is listed here with owner, source links, risk, and next step. |
| 2 | Workflow model | State/status values, event values, `Transition`, and `CheckInvariants` live beside the owning domain or feature. |
| 3 | Matrix + traces | Tests cover every state/event pair and replay representative traces against production transition logic. |
| 4 | Declarative contract | A domain-local `*.flow.json` declares states, events, transitions, invariants, and named traces. |
| 5 | Checked formal model | Quint/TLA+ or an equivalent tool is generated from the contract, checked, and replayed by production tests. |

## Production Shape

Three (Go) or four (UI) files per flow at the top of the feature folder,
plus one `generated/` sibling. Everything in `generated/` is codegen output.

Every flow lives in a `flow/` subdirectory next to its consumer with
conventional file names. API domains that own durable lifecycle state use:

```text
api/internal/<domain>/
  flow/
    flow.json                   # hand: source of truth (schema v6)
    transition.go               # hand: wrapper (package flow)
    flow_test.go                # hand: thin replay delegation (package flow)
    generated/
      model.qnt
      artifact.json
      runtime.go                # package generated
      replay.go
```

UI features that own client-side modes use:

```text
ui/src/features/<domain>/
  flow/
    flow.json                   # hand: source of truth (schema v6)
    transition.ts               # hand: wrapper
    fixtures.ts                 # hand: replay fixtures
    flow.test.ts                # hand: thin replay delegation
    generated/
      model.qnt
      artifact.json
      runtime.ts
      replay.helper.ts
```

Every flow uses the same file names. The `flow/` directory IS the unit;
the contract no longer declares any output paths or module names.

The workflow owns state/status values, events, `Transition`, and
`CheckInvariants`. It should be pure or nearly pure. Effects live
outside the workflow behind seams: repositories, BlobStore, clocks,
timers, HTTP clients, or UI API modules.

The `*.flow.json` contract is the source of truth. Level 5 generated
Quint models, formal artifacts, and Go/TypeScript declarations are
checked-in source artifacts for reviewability, but they are refreshed
and checked by the `flow-verifier` scenario CLI; the
scenario lifecycle runs `make temporal-models` (which calls
`flow-verifier verify check`) before the normal test
suite. A Quint file by itself is not accepted: the model must typecheck,
test, verify named invariants, emit deterministic artifacts, and those
artifacts must replay against the production Go/TypeScript transition
functions.

The generated declarations keep state/event topology and formal
freshness metadata out of hand-maintained test lists. They also provide
pure status-transition helpers generated from the `*.flow.json`
transition matrix. For TypeScript flows, the same declarations can own
the discriminated state/event union shape and replay fixture contract.
Production workflow wrappers call those helpers for abstract validity
and next-status outcomes, while keeping payload validation, side-effect
orchestration, and rich state construction in hand-authored code. API
replay tests get expected paths, hashes, invariants, and generated checks
from `generated/<folder>/runtime.go`; UI replay tests import the same metadata
from `generated/<folder>/runtime.ts`. The generated `replay.{go,helper.ts}`
files own the assertion calls; the hand-authored top-level test simply binds
the wrapper's transition function and the fixtures and invokes
`RunReplay`/`runFormalReplay` once.

Formal artifacts use schema v6 coverage metadata. Matrix completeness,
terminal transition checks, named trace coverage, and generated MBT trace
coverage are separate fields. Do not treat generated trace
`allPairsCovered` as required proof of correctness; replay tests require
the complete transition matrix and named traces, while generated trace
coverage reports how much the model explorer happened to visit.

Schema v6 `flow.json` files carry no path or module information. The
`replay` block declares only `transition.function` (plus
`transition.statusAccessor` for TS or `transition.stateType` /
`transition.statusField` for Go). Everything else is derived from the
flow directory.

Go flows emit `flow/generated/replay.go` and require a hand-authored
`flow/flow_test.go` (package `flow`) that calls `generated.RunReplay`.
TypeScript flows emit `flow/generated/replay.helper.ts` and require a
hand-authored `flow/flow.test.ts` that calls
`runFormalReplay({ transition, fixtures })` at module top level.
`flow-verifier verify check` byte-compares every generated file and runs an
AST-level lint over the hand-authored test, so a silent bypass — missing
import, stubbed transition, or call buried inside a guarded block —
fails the check.

To scaffold a new flow:

```bash
flow-verifier flows new ui/src/features/<feature> --flow-id <flow-id> --lang ts --root .
flow-verifier flows new api/internal/<domain>     --flow-id <flow-id> --lang go --root .
```

The scaffold writes the hand-authored files and immediately runs
`generate`, so `check` is green from the moment it returns.

To add or rename a state/event:

1. Edit the owning `*.flow.json`.
2. Regenerate that flow with `flow-verifier verify run --flow <flow-id>`.
3. Update only payload-specific wrapper branches that need new runtime
   data; the abstract transition table is generated.
4. Update the UI replay fixture module. The generated formal replay fixture
   interface should make missing state/event fixtures a type error.
5. Run `make temporal-models` and the scenario tests.

## Deferred / Unmodeled Flows

## Interactive Desktop Session

The desktop flow is a durable-control-plane workflow around an ephemeral
media session:

```mermaid
sequenceDiagram
  participant W as Web Console
  participant B as Bridge
  participant A as node-agent
  participant D as Device Control companion
  W->>B: OpenDesktop(node, display, intent)
  B->>A: authorize + create channel
  A->>D: readiness/open request
  D-->>A: permission/display/capture readiness
  A-->>B: typed readiness + signaling offer
  B-->>W: signaling + lease receipt
  W-->>A: ICE/DTLS WebRTC media/data
  W->>B: input/clipboard control frame
  B->>A: authenticated frame with lease epoch
  A->>D: apply only if lease is current
  B-->>W: revoke/close/reconnect state
```

Required terminal states are `ready`, `permission_required`,
`no_active_gui_session`, `display_unavailable`, `transport_failed`,
`revoked`, `closed`, and `failed`. A reconnect must create a fresh transport
and revalidate the lease; it must not resurrect an old input channel.

| Flow | Risk | Next Step |
|---|---|---|
| Job dispatch & durable run | High — network boundary + disconnect + cancellation + stale completion; mirrors the risks test-genie's durable runs already solve. | Model at Level 5 once the runs domain exists; reuse test-genie run-lifecycle semantics rather than reinventing. |
| Provisioning / sync-to-revision | High — partial/failed setup must roll back cleanly; idempotency is load-bearing. | Model at Level 5 with explicit rollback states when the provisioning domain exists. |
| Node bootstrap & pairing | Medium — single-use codes, expiry, and mutual-auth handshake have ordering constraints. | Model at Level 4 when the pairing domain exists. |
| Cross-OS deployment gate | Modeled (Level 1 inventory + detail above) as of Phase 6. | Lift to a Level-4/5 Quint model of the fan-out + partial-failure aggregation when the live A/B warrants it. |
| Node presence | Low — simple online/offline with heartbeat. | Model at Level 2–3 when the presence domain exists. |

## Cross-References

- [`DOMAINS.md`](DOMAINS.md) — owning domain map
- [`DATA.md`](DATA.md) — persisted state and retention
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — side-effect boundaries
- [Shared harness recipes](/scenarios/template-manager/docs/internal/TESTING-RECIPES.md#temporal-workflow-tests) — matrix and trace testing

## Historical readiness review

The 2026-08-11 review describes the earlier delivery, identity, and session
contract. Its machine counts and failure rates are dated observations.
The exact source is retained beneath runtime home at
`plan-artifacts/docs-cleanup-20260907-final-txumdx73/scenarios/vrooli-bridge/docs/internal/readiness-review-2026-08-11.html`.
Current flows are documented above. Outstanding delivery and identity work is
owned by `plan-manager plans get vrooli-bridge-acknowledged-delivery-idempotent-machine`;
the archived review does not establish that a gap remains open or is resolved.
