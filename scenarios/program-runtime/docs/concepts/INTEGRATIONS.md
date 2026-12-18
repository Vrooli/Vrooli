# Integrations — Program Runtime

## Dependency Inventory

| Dependency | Type | Required? | Used By | Contract | Failure Behavior |
|---|---|---|---|---|---|
| SQLite | embedded storage | yes | API, persistence-backed domains | resolved by `api-core/storage` from the scenario id | API reports unhealthy if unreachable. |
| Vrooli lifecycle | local platform | yes | API, UI, CLI | `.vrooli/service.json`, Makefile targets | Scenario should be started through lifecycle commands. |
| CPython + IPython | host runtime | yes | `sessions`, `programs` | Host requirement; kernel sidecar under `kernel/` | Session creation fails with a stated reason; the API stays healthy and other domains keep serving. |
| Proto descriptor image | build artifact | yes | `bindings` | `packages/proto/gen/descriptor/image.binpb` | Binding generation fails closed — no callables are produced rather than an unvalidated surface. |
| Scenario CLI manifests | repo contract | yes | `bindings`, `actspace` | `cli/manifest.json` per scenario, `.vrooli/schemas/cli-manifest.schema.json` | A scenario without a manifest contributes no bindings; this is reported, not hidden. |

## Vrooli Resources

This scenario declares no Vrooli resource. That is a real decision, not
scaffold residue: the kernel needs a CPython interpreter, which is a
**host requirement** resolved through the existing host-requirement path,
not a long-lived shared service with a port and a health check. Resources
are singletons; kernels are per-session child processes.

Every third-party package — Python or otherwise — is found and installed
through **Scenario Dependency Analyzer**. No raw `pip`, `pnpm add`, or
`go get`, and no hand-edited `.vrooli/dependencies/approved-dependencies.json`.

| Resource | Status | Reason | Revisit Trigger |
|---|---|---|---|
| None | deliberate | SQLite is embedded; the kernel interpreter is a host requirement, not a resource. | A domain needs shared, cross-scenario state or a service with its own lifecycle. |

## Scenario Dependencies (declared in `.vrooli/service.json`)

| Scenario | Enabled | Required | Startup policy | Declared purpose | Degraded behavior |
|---|---:|---:|---|---|---|
| vrooli-events | yes | no | try_start | Optional typed telemetry bus for program lifecycle events. | Program execution remains available; events persist in the local outbox and are retried until vrooli-events returns, with aged failures dead-lettered. |
| workspace-sandbox | yes | no | try_start | Optional copy-on-write workspace binding for session kernels. | Sessions without a declared workspace continue with a private scratch directory. Declared workspace identifiers are rejected while workspace-sandbox is unavailable; explicit absolute paths use local validation only and do not provide copy-on-write isolation. |
| ai-gateway | yes | no | try_start | Optional typed inference provider for governed classify, extract, and judge calls. | Program execution and non-inference bindings remain available; inference calls fail closed with an explicit provider-unavailable error. |
| agent-manager | yes | no | try_start | Optional delegated-agent workflow provider for bounded program handles. | Direct governed bindings remain available; delegated runs fail closed with an explicit agent-manager-unavailable error. |
| search-hub | yes | no | try_start | Optional intent-search provider for discovering governed bindings. | Intent resolution falls back to the local manifest registry and reports the fallback provenance. |
| vrooli-memory | yes | no | try_start | Optional outcome-linked learning store for the learn.* verbs, task capture delivery, and the improve setpoint's memory rows. | Programs run; recall reports unavailable, capture receipts queue for later delivery, and learn.feedback reports failed with the reason. |
| web-console | not set | no | try_start | Native thread and goal state for explicitly selected research subjects. | The research supervision read reports native thread state as unavailable or partial and preserves other selected evidence. |
| notification-hub | not set | no | try_start | Owner of operator asks and notification delivery receipts. | Research decision delivery remains unknown when Notification Hub is unavailable. |
| visited-tracker | not set | no | try_start | Revision-aware attention candidates for the improvement evidence program. | The improvement evidence program preserves the unavailable attention child as partial evidence and does not authorize a claim. |
| prompt-manager | not set | no | try_start | Owning skill content for preparing a selected reusable program. | Program preparation exposes missing or unavailable owning skill content instead of presenting it as a complete read. |
| swarm-manager | not set | no | try_start | Auto-detected dependency via program_binding | Availability is inferred from source evidence; verify this scenario's capability contract before relying on it. |
| client-rehearsal | yes | no | ignore | Program Runtime calls persisted F9 coding-job operations through governed Connect bindings. | bounty-replay returns unavailable for job persistence and never reports a completed replay without an owner receipt. |
| test-genie | yes | no | ignore | Program Runtime submits and reads immutable frozen three-way Test Genie replay receipts. | bounty-replay returns unavailable for evaluation and does not store a score without a Test Genie receipt. |
| flow-verifier | yes | no | ignore | Optional owner reads for the weekly debt ledger | The weekly debt ledger emits a partial report with this owner source marked unknown. |
| code-facts | yes | no | ignore | Optional owner reads for the weekly debt ledger | The weekly debt ledger emits a partial report with this owner source marked unknown. |
| template-manager | yes | no | ignore | Optional owner reads for the weekly debt ledger | The weekly debt ledger emits a partial report with this owner source marked unknown. |
| source-ledger | yes | no | ignore | Optional owner reads for the weekly debt ledger | The weekly debt ledger emits a partial report with this owner source marked unknown. |
| audio-tools | yes | no | ignore | Route declared Audio Tools programs through governed Connect bindings, including same-variant Audio Tools lab reads | Program execution remains available; Audio Tools reads report an explicit unavailable or partial source result when the selected variant is stopped or unreachable. |

All 18 declared scenario dependencies have `required: false`; the table preserves each entry’s declared enabled and startup-policy values, including omitted values. `meta-optimization-manager` is an inward consumer of this scenario’s ACT and registry output, not an outbound dependency.

## Live contract snapshots

The binding registry is backed by the shared `packages/proto/descriptorimage`
source. It validates the descriptor image and CLI-manifest stamps between
requests, publishes an immutable generation, and keeps the last known-good
generation when a reload is malformed. New kernels obtain binding specs from
the current generation; an existing kernel keeps the generation it received so
an in-flight program has a stable contract. Health metadata reports the digest,
generation, load time, artifact time, and any reload error. No scenario restart
is required after a staged proto or manifest publication.

## Third-Party Services

| Service | Status | Reason | Contract |
|---|---|---|---|
| None | deliberate | All outbound calls terminate at Vrooli-owned scenarios. Model providers are reached only through `ai-gateway`, which owns credentials and provider policy. | Revisit only if a capability cannot be expressed as a governed Vrooli operation. |

## External Obligations

Three pieces of required work sit outside this scenario's boundary. Each is
listed with an owner because in every case this scenario can reach 100% green
while the obligation stays unmet and the value stays unrealised. Mirrors
`PRD.md` §External obligations; keep the two in step.

| Obligation | Owner | Unblocks | If it stalls |
|---|---|---|---|
| Carry the live program-event subscription and delivered-event health | `agent-manager` | Friction analysis reading program evidence | Revisit if the subscription is removed or delivery health becomes unavailable |
| Raise `cli/manifest.json` coverage past 58/128 | fleet-wide; surfaced by `cli-health`, ranked by `meta-optimization-manager` `focus next` | The ceiling on the whole Act surface | Act coverage caps near 45% of the fleet however complete this scenario is |

None of the three blocks launch. The first two bound the realised value of
work that is otherwise complete; the third bounds a number this scenario
reports honestly rather than one it can raise.

## Identity Propagation — Known Gap

Agent identity reaches event receipts today because agent-manager sets
identity environment variables at spawn, and the shared Go packages
(`cli-core`, `api-core`) carry that identity into receipts with no
per-scenario work.

**That inheritance does not reach this scenario's kernel.** The chain
`agent → program-runtime → program → ai-gateway` crosses two hops it does
not traverse today, and the hard part is structural: the kernel is a
**non-Go sidecar**, so it cannot inherit propagation that lives in Go
shared packages. Identity must be carried explicitly across the sidecar
boundary and re-attached to outbound inference calls.

This is deliberately unsolved at design time and is **not a launch
blocker**. Bindings, handles, governance, and program-failure telemetry
are all correct without it. What it blocks is trustworthy attribution of
*in-program inference* back to the originating agent. Resolve it before
treating in-program inference telemetry as evidence.

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests |
|---|---|---|---|
| SQLite | `PingContext` error | `/health` returns unhealthy dependency status. | health handler tests |
| CPython kernel | spawn or handshake failure | Session creation fails with a stated reason; existing sessions are unaffected; the API stays healthy. | `sessions` lifecycle tests |
| Descriptor image | missing or unparsable | Binding generation fails closed and reports why. No partial or unvalidated callable surface is exposed. | `bindings` registry tests |
| `ai-gateway` | unreachable or timeout | Inference callables raise inside the program with a stated reason. Non-inference bindings keep working. | `programs` inference tests |
| `agent-manager` | unreachable | Delegation callables raise; the rest of the program continues. | `programs` delegation tests |
| `search-hub` | unreachable | Discovery degrades to a stated reason; direct binding calls are unaffected. | `bindings` discovery tests |
| `vrooli-events` | unreachable | Emission is fire-and-forget; program execution never blocks on telemetry. | `telemetry` tests |
| `workspace-sandbox` | unreachable or workspace identifier unknown | Sessions without a workspace use private scratch storage. Declared identifiers are rejected; an explicit absolute path may use local validation only and is not copy-on-write isolated. | `sessions` workspace resolver tests |

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries
- [`DATA.md`](DATA.md) — storage ownership
- [`../reference/configuration.md`](../reference/configuration.md) — environment and service manifest
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — deployment readiness
