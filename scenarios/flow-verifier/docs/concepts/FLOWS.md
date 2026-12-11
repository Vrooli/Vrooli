# Flows — Flow Verifier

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

| Flow | Domain | Trigger | Outcome | Statefulness | Validation |
|---|---|---|---|---|---|
| Attachment upload | notes | User/CLI uploads a file for a note. | Blob is stored and metadata is persisted. | Stateful upload request with validation and failure paths. | Level 5 workflow tests: matrix, traces, declarative spec, checked Quint model, generated artifacts, and production replay. |
| Verification run | verifications / runs | A caller verifies one or more discovered flows. | Request returns verification output and terminal history rows for completed per-flow work. | Temporal flows execute in deterministic order; the first temporal failure stops later temporal flows. Selected navigation checks run independently afterward. The database stores terminal snapshots after the request, not live queued/running transitions. | `api/internal/pipeline` tests cover ordered failure attribution; the run contract replay currently checks the pure generated transition function. |

## Flow Details

### Attachment upload

- Owner domain: notes.
- Trigger: multipart upload request from UI or CLI.
- Inputs: note id, file key/name, file bytes, content type, file size.
- Steps:
  1. Parse multipart request.
  2. Validate note id and file metadata.
  3. Store opaque bytes through BlobStore.
  4. Persist attachment metadata through notes repository seam.
  5. Return proto-typed metadata response.
- Outputs: uploaded attachment metadata or typed error response.
- Failure modes: missing note id, missing file, invalid metadata, blob
  write failure, metadata persistence failure.
- Retry/cancel behavior: caller may retry after transport/storage
  failure; duplicate handling belongs to the owning real domain when
  product requirements demand it.
- Tests: `api/handlers/notes/attachments_handler_test.go`,
  `api/internal/notes/attachments_service_test.go`,
  `api/internal/notes/flow/flow_test.go`,
  `ui/src/features/notes/AttachmentUpload.test.tsx`, and
  `ui/src/features/notes/flow/flow.test.ts`.
- Generated subpackages: `api/internal/notes/flow/generated/`
  (`model.qnt`, `artifact.json`, `runtime.go`, `replay.go`) and
  `ui/src/features/notes/flow/generated/` (`model.qnt`, `artifact.json`,
  `runtime.ts`, `replay.helper.ts`).
- Requirements: template starter only.

### Verification run

- Owner domain: verifications; terminal history is stored by `internal/runs`.
- Trigger: a caller invokes verification for one flow or a selected set of flows.
- Steps: discover and filter flows; validate conventional files; execute selected temporal flows in order; record per-flow terminal history; run selected navigation checks independently afterward.
- Partial failure: completed temporal flows before the first failed temporal flow are recorded as passed, that flow as failed, and later temporal flows have no row for that request. Selected navigation checks still run and record their own results. The recorder uses a flow identity carried by the execution error; stdout is retained as evidence but does not determine failure identity. A failure before any flow-specific operation has no per-flow identity and keeps the current first-flow fallback.
- Persistence boundary: `verification_runs.status` accepts only `passed`, `failed` and `error`. `api/internal/runs/flow/flow.json` declares queued/running/terminal transitions as an execution model, but production does not create or update a durable row for queued or running, nor replay crash/cancellation transitions against the repository. Treat durable active-run recovery as unimplemented.
- Tests: `api/internal/pipeline/pipeline_test.go` covers flow identity on preflight failure; `api/internal/pipeline/freshness_test.go` covers partial history attribution. `api/internal/runs/sqlite_test.go` covers terminal snapshot persistence and history ordering. `api/internal/runs/flow/flow_test.go` replays the pure generated model only.

## State Machines

| Domain/Flow | States | Illegal Transitions | Enforcement |
|---|---|---|---|
| notes / attachment upload API | received, bytes_stored, metadata_recorded, failed | metadata before bytes, terminal-state escape, duplicate terminal events | `*.flow.json` contract, generated Quint model, generated formal artifact replay, side-effect cleanup tests |
| notes / attachment upload UI | idle, selected, uploading, succeeded, failed | start before select, stale completion after reset/reselect, retry without file context | `*.flow.json` contract, generated Quint model, generated formal artifact replay, attempt-id stale completion tests |
| verifications / verification run | queued, running, passed, failed, errored (declarative execution model) | illegal and terminal transitions | `api/internal/runs/flow/flow.json` plus pure generated transition replay. Storage enforces only terminal `passed` / `failed` / `error` snapshots; it does not persist the modeled active states. |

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

The check and generation commands require the named traces to visit every
declared state and exercise every declared event. They report missing IDs
before invoking Quint. Use those IDs to add or extend scenarios that express
the intended behavior, including rejection paths. The check command reports
stale Quint source without rewriting it.

If the Flow Verifier service is unavailable, run the owning package's
replay tests against its checked-in artifacts. For example, from
`scenarios/integration-hub/api` run
`go test ./internal/googleauth/flow -run TestAttemptFormalReplayAgainstSQLiteAttempts`.
Replay still checks the implementation against the existing artifact.
Rerun `flow-verifier verify check` when service returns to recheck Quint
and artifact freshness through the normal workflow.

Schema v6 contracts may opt into the additive `product` field. It declares
finite typed variables, complete tuple transitions, invariants, and named
product traces. Quint generation emits each finite domain, the tuple update
relation, product invariants, and trace assertions. Go generation also emits
typed product observations and `AssertProductTraceObservations`; the adapter
requires the complete tuple and exact effect map projected by the production
owner. Scalar contracts omit `product` and retain their existing model and
replay behavior. A product trace is accepted only when its Go test supplies
observations from the owning production path; generated expectations alone do
not establish production equivalence.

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
fails the check. Both `verify check` and `verify run` exit nonzero on a
failed verification and still print the report, including in JSON mode.
The synchronous start request has a two-minute work budget with time to
send the final report. Canceling the request also cancels verification work.

To scaffold a new flow:

```bash
flow-verifier flows new ui/src/features/<feature> --flow-id <flow-id> --lang ts --root .
flow-verifier flows new api/internal/<domain>     --flow-id <flow-id> --lang go --root .
```

Flow CLI commands resolve a nonempty `--root` against the caller's working
directory before contacting the service. For example, `--root .` means the
checkout from which the command runs, not the Flow Verifier server's directory.

`flows new` writes the hand-authored files. It does not generate the
formal artifacts. Edit the contract and wrapper, then run
`flow-verifier verify run --root <root> --flow <flow-id>` to generate
the Quint model, formal artifact, declarations, and replay helper. Run
`flow-verifier verify check` afterward to confirm those generated files
are current and the model verifies.

To add or rename a state/event:

1. Edit the owning `*.flow.json`.
2. Regenerate that flow with `flow-verifier verify run --flow <flow-id>`.
3. Update only payload-specific wrapper branches that need new runtime
   data; the abstract transition table is generated.
4. Update the UI replay fixture module. The generated formal replay fixture
   interface should make missing state/event fixtures a type error.
5. Run `make temporal-models` and the scenario tests.

## Deferred / Unmodeled Flows

| Flow | Risk | Next Step |
|---|---|---|
| None yet. | Generated scaffold. | Add real scenario workflows when domains have stateful behavior. |

## Cross-References

- [`DOMAINS.md`](DOMAINS.md) — owning domain map
- [`DATA.md`](DATA.md) — persisted state and retention
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — side-effect boundaries
- [`../internal/TESTING.md`](../internal/TESTING.md#temporal-workflow-tests) — matrix and trace testing
