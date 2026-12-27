# Domains — Vrooli Onboarding


Name the capabilities that own onboarding behaviour, so requirements, code, and
tests agree on where a decision lives.

## Domain inventory

| Domain | Responsibility | Primary Archetype | Owns data | Source Paths | Surfaces | Requirements |
|---|---|---|---|---|---|---|
| library | Answer with one list of every app and engine, say what needs a person, and turn wishes into one exact plan. | reporting | No | `api/internal/library/**`, `api/internal/wiring/library.go`, `api/handlers/library/**` | API, CLI, UI | `ONB-LIB-*` |
| house | Keep the rooms and the chosen world. A tried world goes home after one night. | mutation | `house.json` next to the operator state | `api/internal/house/**`, `api/handlers/house/**` | API, CLI, UI | `ONB-HOUSE-*` |
| setup | Say in one paragraph how this computer is set up, turn a whole setup into one plan for the library, and say whether the computer could be put back and what leaving would do. | reporting | No | `api/internal/setup/**`, `api/internal/wiring/setup.go`, `api/handlers/setup/**` | API, CLI, UI | `ONB-SETUP-*` |
| first-jobs | Run a ready-made job on a copy of a person's project, show it, keep it, undo it, and do it again at a time. | orchestration | `first-jobs/`, one file per run | `api/internal/firstjob/**`, `api/handlers/firstjob/**` | API, CLI, UI | `ONB-JOB-*` |
| computers | Show a person's computers, keep changes for one that sleeps, move an app, and follow a rental to its end. | orchestration | `computers/`: last answers, waiting changes, moves, rentals that end | `api/internal/computers/**`, `api/internal/wiring/computers.go`, `api/handlers/computers/**` | API, CLI, UI | `ONB-COMPUTERS-*`, `ONB-MOVE-*` |
| handoff | Keep the choices for another computer until it took them, with everything they bring along. | reporting | `handoffs` in the operator state | `api/internal/handoff/**`, `api/internal/installation/closure.go`, `api/handlers/handoff/**` | API, CLI | `ONB-SELECT-*` |
| settings | Write every wish through one service that merges named fields, checks the result, and keeps what it does not own. | mutation | `operator-state.json`, through the control plane | `internal/operatorstate/**`, `api/internal/operatorstateapi/**`, `api/internal/permissionowners/**` | API, CLI, control plane | `ONB-STATE-*` |
| keys | List the keys a person brings and who wants them, pass a new one to the key store, and try one at its own provider when asked. | service | `keys-tried.json`: the answer, the time and the version, never a value | `api/internal/keys/**`, `api/internal/keystore/**`, `api/handlers/{keys,credentials}/**` | API, CLI, UI | `ONB-KEY-*`, `ONB-CRED-*` |
| this-computer | Work out which tools and safeguards the chosen apps need, and name every change to the computer before the yes. | reporting | No | `api/internal/hostcheck/**`, `internal/tools/**`, `internal/safeguards/**` | API, CLI, UI | `ONB-HOST-*` |
| apply-and-readiness | Carry out every approved plan, from setup and from the library, through one engine that delegates to the control plane. Then probe and report honest readiness. | orchestration | The journal of runs | `api/internal/engine/**`, `api/internal/checkup/**`, `api/internal/{apply,readiness}/**` | API, UI, CLI | `ONB-APPLY-*`, `ONB-READY-*` |
| other-computers | Find catalog and settings on a repository install and in a desktop bundle, and give the last answer of a computer that is silent. | service | `computers/`, one file per computer | `api/internal/installation/**`, `api/internal/targetproxy/**`, `api/internal/library/remembered.go` | API, UI | `ONB-TIER-*`, `ONB-LIB-REMEMBERED` |
| screens | Show the house and everything in it, on a phone and on a computer. | orchestration | Where you were, in the browser | `ui/src/screens.tsx`, `ui/src/components/**`, `experience/**` | UI | `ONB-UX-*` |
| contract-evidence | Keep declared endpoint, CLI, and requirement contracts equal to the running code, enforced by tests. | reporting | No | `.vrooli/endpoints.json`, `requirements/**`, `api/internal/server/*_test.go` | API, CLI | `ONB-CONTRACT-*` |

## Domain relationships

```mermaid
flowchart TB
  LB["library"] --> AR["apply-and-readiness"]
  LB --> HO["house"]
  SU["setup"] --> LB
  FJ["first-jobs"] -. "repeats, on the shared clock" .-> SU
  KE["keys"] -- "who wants a key" --> LB
  SE["handoff"] --> AR
  TC["this-computer"] --> AR
  AR --> ST["settings"]
  SC["screens"] --> LB & SU & FJ & KE & TC
  OC["other-computers"] -. "carries every call to" .-> LB
  CE["contract-evidence"] -. "checks" .-> LB & SE & KE
```

`settings` is downstream of every decision domain and upstream of
none. That is deliberate: a domain that both decides and stores becomes the
second authority for whatever it stores.

`setup` plans and never changes anything: the library makes the change. A house
rule exists only when something on this computer really follows it.

## Shared concepts

Logical credential identities, deployment-tier provider policy, trust posture,
and how an app runs (its mode) are control-plane concepts. What is kept on
follows from the modes: locked apps, apps that are always on, and what those
need. There is no second list. Onboarding surfaces them
as metadata, patches only the fields it owns, and preserves the rest.

## Non-domains

- `api/main.go` — starts the program: as the server, or as the runner of one change.
- `api/internal/server/` — puts the parts of the API together and serves them.
- `api/internal/wiring/` — joins library, setup, computers and support to what really holds each answer here.
- `api/internal/installation/` and `api/internal/doors/` — where Vrooli is on this computer, and how to ask its control plane.
- `api/internal/neighbours/` — how setup, first jobs and computers ask other apps. It decides nothing.
- `api/internal/targetproxy/` — the one way to another computer, and the one place that refuses an answer from the wrong one.
- `api/internal/testutil/` — folders, answers and a small fake computer for tests.
- `ui/src/lib/` — transport support; owns no decision.
- `ui/src/components/pieces/` — small shared parts of the screens.
- `platforms/electron/` — a presentation host for the bundled runtime; see [SEAMS](../internal/SEAMS.md).

## Deferred domains

| Candidate | Why deferred | Revisit trigger |
|---|---|---|
| integrations | Show manifest requirements as deferred; do not query Hub or bind connections | Explicit manifest-to-connection workflow with scope and multi-binding semantics |

## Cross-References

- [Architecture](ARCHITECTURE.md) · [Data](DATA.md) · [Flows](FLOWS.md)
- [Screens](../SCREENS.md) · [`requirements/`](../../requirements/)
- [PRD](../../PRD.md) · [Problems](../internal/PROBLEMS.md)
