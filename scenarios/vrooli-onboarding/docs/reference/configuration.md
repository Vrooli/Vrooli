# Configuration

Every operator-controllable decision in a Vrooli install, where its truth lives,
and who may write it. The fleet-wide contract this implements is
[`/docs/configuration/`](../../../../docs/configuration/); this page is the
onboarding-side index of it.

## The two-file model

```mermaid
flowchart LR
  M[("Manifests<br/>service.json · resource.json<br/>tool.json · safeguard.json")]
  S[("operator-state.json")]
  E["Resolution order<br/>internal/operatorstate"]
  V["Effective value"]
  M -- "what exists + defaults" --> E
  S -- "what this install chose" --> E
  E --> V

  classDef store fill:none,stroke-dasharray:4 3
  class M,S store
```

Manifests are declarative, source-controlled, and slow-changing. Operator state
is mutable, per-install, and machine-local. Nothing else is configuration:
lifecycle markers, caches, and generated runtime state are not.

## The decision table

| Decision | Truth | Written by |
|---|---|---|
| Scenario exists, and what it needs | `scenarios/<n>/.vrooli/service.json` | Scenario author |
| Scenario is system-required | `service.system_required` | Scenario author |
| **How a scenario runs on this install** | `operator-state.apps.<n>.mode` | Operator, through the control plane |
| What is kept on | Locked scenarios, `always_on` scenarios, and what those need | Computed by the control plane |
| Scenario runtime shape | `runtime.kind` | Scenario author |
| Scenario → scenario dependencies | `dependencies.scenarios` | Scenario author |
| Resource required by a scenario | `dependencies.resources` | Scenario author |
| Resource optional for a scenario | `optional_dependencies` | Scenario author |
| **Resource enabled on this install** | `operator-state.resources.<n>.enabled` | Operator |
| Credential declared | `credentials.descriptors[]` on a manifest | Author |
| Credential **value** | Credential authority | Write through provisioning. Only an authorized human can confirm a single reveal. |
| Host tool required | `hostTools[]` on a manifest | Author |
| Host tool opted in | `operator-state.host_tools.<n>.opted_in` | Operator |
| Safeguard declared, with its risk | `internal/safeguards/<n>/safeguard.json` | Author |
| Safeguard opted in | `operator-state.host_safeguards.<n>.opted_in` | Operator |
| Safeguard config values | `operator-state.host_safeguards.<n>.config` | Operator |
| Setup completed, and with what | `operator-state` completion marker | Apply |
| Trust posture | `operator-state.trust_posture` | Control plane |
| Scenario integration requirement | `service.json#integrations[]` | Scenario author; Onboarding reports deferred readiness |
| Hub scenario/context binding | Integration Hub connection metadata | Not managed by Onboarding |

`mode` is the one setting for how a scenario runs. Resource
enablement lives in operator state and nowhere else: `vrooli resource enable`
writes it there, the library writes it there, and the repository service manifest
carries only declarative dependency data.

## One writer

`internal/operatorstate` is the only component that writes
`~/.vrooli/state/vrooli/vrooli-onboarding/operator-state.json`. Every other component — this app,
`vrooli resource enable`, setup, autoheal, vrooli-bridge — patches through it.

Its write is: **load → merge the field-scoped patch → validate against the schema
→ atomic write under a process and native cross-process sidecar lock**. The
sidecar remains present across replacements, and lock acquisition supports
context cancellation. Three consequences:

- A field the writing binary does not model is preserved. An older binary cannot
  truncate a newer document.
- An invalid merge is rejected before anything is written, with the failing path
  named. The schema sets `additionalProperties: false`, so a bad write would
  otherwise need hand repair.
- Two surfaces patching disjoint fields concurrently both succeed.

Adding a writer that bypasses the service is a test failure.

What is kept on is never stored. It is worked out from the modes by the same
supervision service the control plane uses, so the two cannot disagree.

## Resolution order

To answer "what is the effective value of X", the service walks a fixed order
per concern. These are the contract; no surface reimplements them.

**How a scenario runs**
```
1. service.json   → service.system_required = true →  always_on, cannot be changed
2. operator-state → apps.<n>.mode                 →  if present
3. no mode                                         →  never set up on this install
```

| Mode | What it means |
|---|---|
| `always_on` | Started with the computer, and started again when it stops |
| `when_needed` | Asleep until somebody or something needs it |
| `put_away` | Does not start. Its data stays |

A scenario that is set up starts as `always_on`, unless it only comes along for
another one: then it is `when_needed`.

**Host tool / safeguard**
```
1. operator-state → host_*.<n>.opted_in            →  if present
2. manifest `required` field
```

**Safeguard config value**
```
1. operator-state → host_safeguards.<n>.config.<key>  →  if present and schema-valid
2. safeguard manifest's declared default
```

## Where something is changed

Tools, protections, parts and keys come from the files of what is installed. A new
one appears on the screens by itself.

`api/internal/glossary/places.json` lists the screens on which a person changes
something: what each is for, its address and the words people use for it. Search Hub
asks for it through [`.vrooli/search.json`](../../.vrooli/search.json). It never holds
a value or a key. A new screen of that sort gets a row; a test checks that every
address exists.

## Data files

No app is named in code. These files are built into the API; a wrong one fails
its tests.

| File | Holds |
|---|---|
| `api/internal/setup/rules.json` | The paragraph, every rule with its words, the job behind "Updates", and for coding agents: how each kind of bill is said and the maker's page. Not which agents there are |
| `api/internal/setup/wants.json` | The wishes of the first day and their apps |
| `api/internal/glossary/places.json` | The screens on which something is changed |
| `api/internal/firstjob/jobs.json` | The ready-made jobs: paragraph, choices and what the agent is told |
| `api/internal/firstjob/toolkits.json` | Kinds of project: how their tests run and how the result is counted |
| `api/internal/computers/apps.json` | Which app rents computers |
| `.vrooli/agent-manager/first-job.json` | How a coding agent works on a first job |

A new rule also needs a provider in `api/internal/wiring/setup.go`. A new kind of project
needs only a row.

## Environment

The lifecycle exports these. Set them yourself only when running a piece by hand.

| Variable | Purpose |
|---|---|
| `API_PORT` | Go API port |
| `UI_PORT` | UI port |
| `VITE_API_BASE_URL` | UI → API base, `http://localhost:${API_PORT}` |
| `VROOLI_ROOT` | Repository root; selects the repository catalog and state document |
| `BUNDLE_ROOT` | Desktop bundle root; selects the staged catalog |
| `VROOLI_STORAGE_ROOT` | Storage root for a bundled install's operator state |

`VROOLI_ROOT` selects the repository catalog when set; unset it to select a
bundle catalog through `BUNDLE_ROOT`. `VROOLI_STORAGE_ROOT` can keep operator
state at the same location across that catalog transition.

If Portal advertises a custom name on the home network, give the Onboarding
API the same `PORTAL_HOME_HOST` value. Supply only the host name, without a
scheme or port. It permits a home device to [read this computer's lists](../internal/SECURITY.md#who-can-see-the-lists).
Changing anything still requires the usual authority.

## Startup order

The API runs lifecycle preflight before it resolves any operator state or
ownership path. A source/developer build also runs the lifecycle freshness
manifest check there. A packaged install identified by its compiled desktop pin
skips that source discovery and rebuild check, so it never searches an
inherited `VROOLI_ROOT`, a nearby checkout, or tries to rebuild. Preflight still
enforces the lifecycle guard. Immediately after preflight, a packaged process
pins its compiled runtime-home authority; missing or malformed authority fails
startup at `runtime_home` before state roots, the apply runner, or the API
start.

## Find a setting through Search Hub

At startup Onboarding registers its [provider and questions](../../.vrooli/search.json).
The response tells people which screen to open. The title, address and
description come from the [public screen list](../../api/internal/glossary/places.json).
No chosen values or keys belong there.

After upgrading Onboarding, run the following from the repository root with
Search Hub and Onboarding already running.

```sh
bats scenarios/vrooli-onboarding/test/api_integration.bats
```

The suite checks the running API, the production registration, the reviewed
question set and the screens returned by federated queries. It makes no
configuration changes. A healthy provider can still have the previous
release's questions. Check that the credential question opens **Keys** and
that undo opens **Earlier changes**. The nonsense query must produce no strong hit.
Resolve any stale app version or registration before recording a live
validation for `ONB-CONFIG-DISCOVERY`. The isolated server test covers
the proposed registration before deployment.

## Cross-References

- [`/docs/configuration/architecture.md`](../../../../docs/configuration/architecture.md) — the fleet-wide contract
- [`/.vrooli/schemas/operator-state.schema.json`](../../../../.vrooli/schemas/operator-state.schema.json)
- [Data](../concepts/DATA.md) · [Screens](../SCREENS.md)
