# API Endpoints: Compute Manager

Human-readable reference for the API. The machine-readable source of
truth is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json), which
doc generators, Postman collection builders and SDK stubs read directly.
The CI gate fails if that JSON drifts from the registered handlers or
from the CLI commands it claims to mirror.

## Read this first: implementation status

**Compute Manager is partially implemented.** The scenario was generated
from the `react-vite` template, but the instance, intent, meter and
reconciliation domain contracts and handlers now exist alongside the
health and capabilities endpoints. Provider-live enrollment and several
operator-only/post-launch surfaces remain open.

This document is therefore split into two parts, and they must not be
confused:

| Part | What it describes | Trust level |
|---|---|---|
| Part 1: The surface that exists today | Endpoints that are registered, mounted and reachable right now | Verified against `api/handlers/` and `.vrooli/endpoints.json` |
| Part 2: Remaining/planned surface | Domain methods not yet exposed through the current API/CLI surface | Proposal or deferred work; verify against generated endpoints |

The generated endpoint inventory is authoritative for what is callable.
When a remaining planned method becomes real, update this reference and
regenerate the endpoint inventory in the same change.

Wire shapes for every implemented endpoint live in
`packages/proto/schemas/compute-manager/v1/<domain>/<file>.proto`.
Proto-typed calls use generated Connect-RPC handlers and clients. Tests,
handlers, UI clients and CLI handlers all consume generated types, so no
hand-written struct mirror exists to drift.

Connect-RPC errors use Connect's canonical error envelope and code set.
REST exceptions, such as multipart uploads, use the template error
envelope (`packages/proto/schemas/compute-manager/v1/shared/errors.proto`):

```json
{ "code": "<canonical_code>", "message": "<human readable>", "details": [...] }
```

Canonical REST codes used today: `invalid_request` (400), `not_found`
(404), `internal` (500). Add to the proto enum when a new REST-exception
failure mode appears.

---

## Part 1: The surface that exists today

Everything in this part is registered in
`api/internal/modules/registry.go` and mounted by
`api/internal/server/server.go`.

### System

#### `GET /health`

Service health check. Returns API readiness plus dependency status.
Also mounted at `/api/v1/health` for client callers. This is an
operational REST exception by design: lifecycle systems, load balancers
and curl probes must be able to read it without a Connect client.

| | |
|---|---|
| **Auth** | None |
| **Response** | `Response { status: string, readiness: bool, service: string, timestamp: string, version: string, uptime_seconds: int64, dependencies: map<string, DependencyStatus> }` |
| **Errors** | None. The endpoint answers 200 with an unhealthy status, or 503 when a critical dependency check fails |
| **CLI** | `compute-manager status` |

```bash
curl "http://localhost:${API_PORT}/health"
```

The handler is built in `api/handlers/health/handler.go` on
`api-core/health`. It registers exactly one dependency check today,
`database`, backed by the local `database.Pinger` seam and marked
critical, so a failed SQLite ping flips the response to `unhealthy` with
HTTP 503. The proto type lives at
`packages/proto/schemas/compute-manager/v1/shared/health.proto` and
mirrors `api-core/health.Response` field for field.

The dependency map currently reports the declared scenario dependencies;
provider and business-suite call health remain separate integration
signals. A green `/health` proves the database is reachable, not that
live provider enrollment has succeeded.

#### `GET /api/v1/capabilities/describe`

Describes the scenario's declared dependencies and the recovery actions
currently associated with them, read from the capabilities registry in
`api/internal/capabilities/registry.go`.

| | |
|---|---|
| **Auth** | None |
| **Response** | Registry-rendered JSON |
| **Errors** | `503` when the registry is unconfigured or fails to render |
| **CLI** | None |

```bash
curl "http://localhost:${API_PORT}/api/v1/capabilities/describe"
```

All four scenario dependencies named in the PRD are declared in
`.vrooli/service.json` under `dependencies.scenarios`, and
`api/internal/capabilities/registry.go` declares one capability per
dependency: `landing-page-business-suite`, `vrooli-bridge`, `treasury`
and `offer-desk`. Each carries the manifest's `required` and
`startup_policy` values plus a `vrooli scenario start <slug>` operator
action, and each is probed by a checker that shells out to `vrooli
scenario status <slug> --json`.

What the response does **not** describe is provider adapter state or
domain-level lifecycle state. The registry describes declared dependencies,
not working integrations: an
`available` verdict means the dependency scenario is running, never that
this scenario can call it.

---

## Part 2: Remaining and planned surface

The proto contracts and several handlers for these services now exist.
Methods absent from the generated endpoint inventory remain planned.
Treat the generated bindings and endpoint inventory as the callable
contract.

Each service section maps to exactly one domain, and each domain owns
the operational targets listed against it.

### `intent`, implemented `IntentService` (partial surface)

Owns `OT-P0-002`. The durable record that a request was made, written
with its idempotency key before any provider client is reachable.

| Planned method | Purpose | Notes |
|---|---|---|
| `ListIntents` | Read intents, filtered by state | Read only |
| `GetIntent` | Read one intent by id or idempotency key | Replaying a known key returns the original intent |

There is no `CreateIntent` on the wire. Intent is written by the
instance request path, because the ordering guarantee is worthless if a
caller can request an instance without one.

### `instance`, implemented `InstanceService`

Owns `OT-P0-001`. The lifecycle state machine over `requested`,
`creating`, `running`, `draining` and `destroyed`, plus the two states
reconciliation assigns, `orphaned` and `unknown`.

| Planned method | Purpose | Notes |
|---|---|---|
| `PreviewInstance` | Review provider-billed capacity | Reads price and setup evidence. Returns monthly terms and a digest when ready. No intent or reservation. |
| `RequestInstance` | Ask for capacity | Direct cloud purchases require a verified operator and the reviewed digest. Changed terms abort before intent. Spend admission runs before the provider call. |
| `GetSpendReceipt` | Recover by original request key | Owner-scoped quote and admission evidence, independent of provider settlement. |
| `ListFleetRentals` | Read linked running rentals for the current owner | Matches Bridge enrollment to approved Hetzner and DigitalOcean terms or an adopted VPS estimate. A cleanup deadline does not confirm that billing stopped. |
| `GetInstance` | Read the owned instance and latest release receipt, including expiry or reconciliation | A human writer may receive a release_review value bound to this target and lease. Missing review means the UI cannot offer a new release. |
| `ListInstances` | Read live inventory | Backs `OT-P1-005` |
| `ExtendInstance` | Legacy extension | Always refused. Use the quote-bound renewal flow to check eligibility. |
| `DestroyInstance` | Request release with a stable key and optional release_review from GetInstance | The review checks for changed targets. Authorization is checked independently. An ambiguous receipt means charges may continue. |
| `GetDestroyReceipt` | Read an authorized release by its original key | Includes the durable machine state after deletion. A missing or changed target fails readback without authorizing a repeat deletion. |

Direct rental requests name the selected provider, region, size, image
and lifetime. The reviewed terms remain bound to the request key.

### Recover a rental receipt

Keep the request reference when confirming a rental. After a connection
loss, reload the original tab to resume receipt lookup. In a new tab, open
`/request`, choose **Find a previous request**, and enter that reference.
The equivalent read is `compute-manager instance spend-receipt <key>`. The owner
check still applies. A missing receipt leaves the outcome unknown. Check
the original request before creating another one. The stored monthly price
and admission decision do not establish the final charge or prove release.

### `setup`, implemented `SetupService.ListProviders`

The request screen compares a linked job with the selected catalogue offer.
Use `vcpu_count` and `memory_gb` for comparison. Zero or omitted values mean
unknown. The `cpu` and `memory` labels are for display. Nominal GB can differ
from GiB, so a requirement between the decimal and binary limits needs
verification. Neither value guarantees usable resources or GPU availability.

Vega can open `/request#job?cpuMillis=2000&memoryMib=8192&minutes=90&vramMib=4096`.
The last two amounts are optional. This fragment supplies comparison amounts
only and cannot select an offer, change its lifetime, request a quote or
authorize spending. Keep machine identifiers and job descriptions out of it.

An offer's optional `workloads` array describes candidate job sizes for
comparison. `website-verification` advertises one Device Control browser slot,
the execution and drain limits, a one-hour maximum lease, Ubuntu image, CPU
and memory targets, a review fragment and the private deployment preflight
path. The catalogue describes the candidate even when no account or usable
capacity exists. [Compare a worker](../operations/RUNBOOK.md#compare-a-website-verification-worker)
before reviewing the actual account, price and machine.

An authorized `GetReadiness` uses credential status and recorded observations.
`VerifyProvider` is the separate owner operation that probes the selected
account and offer. For Hetzner it requires matching fresh location, x86
type, CPU, memory, disk and net price including IPv4. A failed refresh
removes the old eligibility. Akash wallet metadata cannot activate
signing, tenant funding or customer admission.

### `provider`, planned `ProviderService`

Owns `OT-P0-001`, `OT-P0-007` and `OT-P1-004`. The adapter interface has
exactly four methods internally: create, describe, list and destroy.

| Planned method | Purpose | Notes |
|---|---|---|
| `ListProviders` | Enumerate registered adapters by identifier | Selection is by identifier alone |
| `DescribeProvider` | Return an adapter's declared billing facts | Rounding behaviour, minimum billable unit, whether a stopped instance bills, whether inbound traffic counts against the transfer allowance |

Billing facts are data an adapter declares, never assumptions buried in
adapter code, because product decisions depend on them.

### `meter`, implemented `MeterService`

Owns `OT-P0-006` and `OT-P1-002`. Reserve, provision, re-reserve on a
heartbeat, settle on teardown, release on failure.

| Method | Purpose | What counts |
|---|---|---|
| `Usage` | Metered usage for an instance or tenant | Recorded usage intervals |
| `Reservations` | Open and settled reservations | The business suite owns the wallet |
| `Ceiling` | Check tenant compute minutes | Held reservations plus unexpired admission holds |

Run `compute-manager meter ceiling` to check your committed minutes and remaining allowance.
Usage, reservations and limits follow the authenticated owner. A legacy tenant field
must match that identity. The ceiling measures concurrent commitments. It cannot
predict invoice totals or confirm wallet balance.

Compute Manager stores each quote and pricing decision in one transaction.
Even when the price is approved, the credit reservation or tenant ceiling
can still refuse the request. Check the intent state before assuming that
an instance exists. Only a live hold can become a reservation. Successful
settlement frees room. An uncertain provider response keeps the reservation
held until reconciliation.

A credit refresh keeps the original intent and expiry. It can replace only
the current reservation of a running instance with no active release claim.
If the predecessor cannot be released, both holds remain visible and further
refreshes pause for reconciliation.

### `reconcile`, implemented `ReconcileService` (partial surface)

Owns `OT-P0-003` and `OT-P1-003`. Compares provider inventory against
local records in both directions. All reconciliation RPCs and provider setup beyond the public static catalogue require a verified personal desktop operator.

| Method | Purpose | Notes |
|---|---|---|
| `RunReconciliation` | Compare inventory with durable records | May settle confirmed absence |
| `QuarantineFinding` | Mark an active provider-only finding | Leaves the resource and provider billing unchanged |
| `ListFindings` | Read divergences | Present at the provider and absent locally is unaccounted. Present locally and absent at the provider closes the usage window |
| `GetFinding` | Read one finding with its evidence | Operator acts on it, the sweep does not |
| `CompareCost` | Compare metered usage against a provider statement | Alarms beyond a threshold. Provider billing lags, so it is a signal and never a control |

This service reports and never destroys. There is no `ResolveFinding`
that destroys anything, because a reconciler bug must not be able to
delete a paying customer's node. A local-only observation may settle its
known usage window through the meter-owned callback. Mark, then let an
operator handle any provider-side action. The
operator procedure is
[Quarantine An Unaccounted Instance](../operations/RUNBOOK.md#quarantine-an-unaccounted-instance).

### Rental expiry

The API owns the automatic sweeper. There is no operator RPC to force it.
The guest's independent systemd timer powers off at the original deadline.
Use `GetInstance` and the release receipt to check provider absence and
settlement through the [operator procedure](../operations/RUNBOOK.md#verify-the-instance-side-drain).

### Rental enrollment through `InstanceService`

The authenticated Deployment Manager lifecycle calls `EnrollInstance` and
`GetEnrollmentReceipt` for a managed acquisition. A direct operator request
queues enrollment through its own instance owner. Inspect that rental with
`GetInstance` and the original `GetSpendReceipt`.
First boot requires the public Ed25519 key and matching fingerprint from
Bridge's owner-authorized `GetOnboardingPublicKey`. Compute Manager renders
the fixed UTC shutdown timer and key before reserving. It contains no SSH
client. A new cloud rental cannot proceed without that bootstrap.

After provider allocation the instance and charge remain visible during
onboarding. Check the original active owner, reservation and target. Bridge
registers the rental at one public address. Prior enrollment, multiple
locators, identity drift and a release in progress preclude a new binding.
A lost onboarding reply requires the matching operation. An unresolved
dispatch remains pending for review. See [the owner procedure](../operations/RUNBOOK.md#first-unattended-enrollment).
`AdoptInstance` handles a separately owned existing host.

### Endpoints that will never exist

| Never | Why |
|---|---|
| `PauseInstance`, `StopInstance`, `SuspendInstance`, `HaltInstance`, `ShutdownInstance` | `OT-P0-007`. A stopped instance still bills at the full rate on five of the seven providers surveyed, so a pause control costs full price for zero value. Destroy is the only stop, and a structural test asserts no such method, handler or domain function exists anywhere in the scenario |
| Any wallet, plan, entitlement or invoice endpoint | Owned by `landing-page-business-suite` |
| Any node identity, pairing, scope or dispatch endpoint | Owned by `vrooli-bridge` |
| Any hostname, DNS or ingress endpoint | Owned by `tunnel-manager` |
| Any endpoint that deploys a scenario onto a machine | Owned by `scenario-to-cloud` and `deployment-manager` |
| Any second `Machine` object | Bridge owns Machine. This scenario owns Instance, and one bridge Machine may point at the instance backing it |

## Adding a new endpoint

For a new domain, take the worked vertical slice from
`templates/scenarios/react-vite/`, because the copy this scenario shipped
with was removed by `template-manager detemplate compute-manager`.

For an endpoint inside an existing domain:

1. Add or extend the `.proto` messages and service in
   `packages/proto/schemas/compute-manager/v1/<domain>/`, then run
   `make generate`.
2. Implement the generated handler method in
   `api/handlers/<domain>/connect_handler.go`, and keep it thin.
3. Update endpoint metadata in `api/handlers/<domain>/module.go`, and add
   the domain's two lines to `api/internal/modules/registry.go`.
4. If the endpoint has a CLI mirror, bind it in `cli/manifest.json`, or
   list it in `omitted[]` with a reason. That manifest is the single
   source of truth for the CLI surface.
5. Run `make endpoints`. Do not edit
   [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) by hand.
6. Move the endpoint's row out of Part 2 and into Part 1 of this
   document in the same change, and add tests for the touched layers.
7. Add a row to [`../internal/SEAMS.md`](../internal/SEAMS.md) if you
   introduced a new interface that production wires once and tests
   substitute.

The CI gate enforces endpoint-manifest freshness and the API to CLI
mapping contract, so every Connect endpoint is either bound or omitted
in `cli/manifest.json`.

## Cross-references

- [`cli-commands.md`](cli-commands.md): CLI commands that mirror these endpoints
- [`configuration.md`](configuration.md): environment variables, credentials and interval settings
- [`../concepts/DOMAINS.md`](../concepts/DOMAINS.md): the seven domains the planned services map to
- [`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md): what each dependency does when it is unavailable
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md): proto as the canonical contract
- [`../internal/SEAMS.md`](../internal/SEAMS.md): handler, service and repository seams
- [`../internal/TESTING.md`](../internal/TESTING.md): endpoint test patterns
- [`../operations/RUNBOOK.md`](../operations/RUNBOOK.md): operator procedures the planned endpoints support
