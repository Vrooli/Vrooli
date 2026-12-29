# Architecture


Describe how onboarding is composed: what reads, what writes, who owns which
decision, and how the same flow serves every deployment tier.

## Reading the catalog and changing settings

Onboarding builds the app list from manifests and sends settings changes
through the operator-state service. It also keeps [local records](DATA.md)
for display preferences, pending work and recovery.

```mermaid
flowchart TB
  subgraph CAT["Manifest catalog — declares what exists"]
    direction LR
    SC["scenarios/*/.vrooli/service.json"]
    RS["resources/*/resource.json"]
    TL["internal/tools/*/tool.json"]
    SG["internal/safeguards/*/safeguard.json"]
  end

  subgraph API["Onboarding API — derives, never authors"]
    CL["what the choice needs<br/>apps and parts, nothing optional"]
    HR["host requirement resolver"]
    RD["readiness composer"]
    LB["library<br/>one list of every app and engine"]
    AP["one engine — orders, does not implement"]
    UN["handoff"]
  end

  subgraph SURF["Surfaces"]
    UI["Web UI"]
    CLI["CLI — interactive + declarative"]
    EXT["API clients<br/>bridge · cloud · desktop"]
  end

  OS["internal/operatorstate<br/>single writer · single evaluator"]
  ST[("operator-state.json")]
  CA["credential authority"]
  CP["control plane<br/>modes · engines · packages · host"]
  SITE["vrooli.com<br/>signed list, kept on disk"]

  CAT --> CL & HR & LB
  CP -->|"what runs, last known"| LB
  SITE --> LB
  LB -->|"plan"| AP
  CL --> UN
  CL & HR --> RD
  API --> SURF
  SURF -->|"field-scoped patch"| OS
  OS --> ST
  ST -->|"resolution order"| API
  SURF -->|"value, relay only"| CA
  CA -->|"configured / unconfigured"| RD
  AP --> CP
  CP -->|"outcome + remediation"| AP
  UN -->|"what a target must carry"| EXT

  classDef store fill:none,stroke-dasharray:4 3
  class ST store
```

The read half recomputes from manifests on every entry, so a newly installed
scenario appears without re-running anything. The write half is a client: every
decision is a patch to a service onboarding does not own.

## The library

The library is the one list of every app and engine on a computer. It joins
three sources by the app's id: its own files, what the control plane says, and
the kept list from vrooli.com. Every screen, the terminal, and other programs
read this list through `LibraryService`.

- **It decides and explains; it does no work.** Starting, stopping, sleeping and
  waking go through `internal/controlplane`. Adding, updating and removing go
  through `internal/appinstall`.
- **No app declares anything for it.** The kind of room, the shelf, the parts an
  app uses and who needs it are worked out from what its files already say.
- **Every source may fail alone.** A damaged file costs one row, which is listed
  with its reason. Without the site the list still works and says how old the
  offers are. What was not measured is absent, never estimated.
- **Group alerts by cause.** A stopped engine needs attention once, however
  many apps are waiting for it.
- **Share each snapshot.** A snapshot lasts for one second and has a
  revision. `AwaitChange` returns when the revision differs. It is an ordinary
  call of at most 10 seconds, so it also works through the relay to another
  computer.

## One engine for every change

The setup steps and the library plan differently and do the work in one way.

```mermaid
flowchart LR
  S["Setup choices"] --> P1["selection planner"]
  W["Wishes from the library"] --> P2["library planner"]
  P1 & P2 --> D["exact plan + digest"]
  D -->|"yes, to this digest"| J["journal"]
  J --> R["own process"]
  R --> E["one table: action → control plane"]
```

An approval names a plan digest. If the computer changes and the new digest
differs, the person reviews the plan again. Repeating an approval resumes the
same change. A failed step blocks only the steps that depend on it. Reversing a
change also requires a plan and is unavailable after a permanent deletion.

The [detached runner](../../api/internal/engine/runner.go) takes a lock for
the run before it reads the journal. This prevents a retry from executing the
same change twice. The [runner image](../../api/internal/engine/runner_image.go)
lives under the account's state directory. The API verifies it against the
running executable and reuses matching bytes. A new version gets its own
file so a running change can finish across an update. If there is too little
space to prepare the file, installed apps remain available. A new change
requires successful verification before it can start.

`api/internal/engine/executor.go` holds the only table of actions. A new kind of change is
one row there and one planner rule.

## How setup requests reach the planner

The first day, the house rules, a file and an agent all describe a computer in the
same shape: apps, rules and wishes. `SetupService` turns it into the library's own
wishes in one fixed order, so the same setup has the same digest whoever sent it.

- `api/internal/setup/rules.json` holds each rule's words. Its provider reads the
  current answer and the possible choices. `api/internal/wiring/setup.go` connects
  the provider to the owner of the setting. After four seconds without an answer
  the paragraph uses the rule's unknown wording, if any, or omits its sentence.
- The payment rule reads the money guard from `vrooli-policy-runner guard-mode list`.
  A confirmed change goes through `vrooli guard-mode` and is read back. A temporary
  pause cannot be exported or restored as a permanent switch. An unreadable
  guard is visible, read-only and excluded from exports.
- **A rule that another app keeps is a link** to that app's page. Quiet hours, copies
  and who does the work are like that.
- **What always happens is text, not a choice.** An update that breaks an app goes
  back by itself.

## A first job

```mermaid
flowchart LR
  F["agree to a paragraph"] --> C["tests on a copy"]
  C -->|"something fails"| A["coding agent on a copy"]
  A --> P["the same tests, run by us"]
  P --> Y["yes: into the project"]
  Y --> U["undo, while nobody worked on"]
```

`api/internal/firstjob/jobs.json` names each job and its required apps. Setup
checks them against the same library it uses to plan the wish. For a coding
job it includes Agent Manager and Workspace Sandbox in the plan. The project's
test command comes from `toolkits.json`.

The form and the start operation check the prerequisites separately. The
`what=tell` choice reports the availability of a project and safe copy. A fix
also requires the agent service and an available `who` choice. A supported
worker must be on this computer, signed in or keyed, and have a role for the
job; an unavailable one says why and still leaves the free report available.
The run records the selected helper, role and cost category. Dispatch
rechecks them, records the task ID before launch and reuses the same task and
retry key after a restart. If the agent service accepted a run but the
response was lost, the client checks the task, retry key and execution mode
before following it.

Scheduling is separate from a finished job. Saving an enabled repeat checks
the same safe copy and worker readiness now: a report repeat needs a ready
copy, and a fix repeat needs a ready copy, a ready agent service and a
supported worker. An unavailable prerequisite refuses the schedule with the
reason instead of promising overnight work. Turning an existing repeat off
never needs those services and keeps its saved command and schedule.

Agent Manager runs the agent in a protected copy with automatic application
disabled. Workspace Sandbox runs the tests again. The changed files must be
verifiable and match before and after testing and again at Keep. Agent Manager
can require the person to approve the changes there.

The reusable integration fixture
[`api/internal/firstjob/integration_fixture_test.go`](../../api/internal/firstjob/integration_fixture_test.go)
tests this path with a real temporary project and the real offline Go test
command. Separate agent and copy owners keep the original unchanged until Keep,
compute the review digest from the copy, reject missing or changed proof, and
cover undo, refusal and cancellation without a real agent or operator project.

## Other computers

```mermaid
flowchart LR
  S["any screen or command"] -->|"names a computer"| T["one way there<br/>checks who answered"]
  T --> B["Vrooli Bridge"] --> O["the same services<br/>on the other computer"]
```

There is no second set of services for another computer: a request names one, and
`internal/targetproxy` passes it on. The answer must carry the id of the computer
that was asked, or it is refused. `library.ThisComputer` fills in the id, for every
service at once. An old service whose answer has no place for it cannot be checked.
The person at the first computer goes there without a sign-in. Somebody this computer
does not know goes nowhere.

`ComputersService` is about the whole set and always answers here. `MovingService`
is one computer's side of a move, and is asked on both. The rules are in
`internal/computers`, which knows no other app; `api/internal/wiring/computers.go` joins it to
this computer, `internal/neighbours` to Vrooli Bridge and Compute Manager.

## Ownership

| Concern | Owner | Onboarding's role |
|---|---|---|
| What exists | Manifests | Reads |
| What this install chose | `internal/operatorstate` | Patches through the service |
| Credential values | Credential authority | Relays; never stores or reads |
| Host detection and remediation | Control plane | Orders the work, reports the outcome |
| Starting, stopping, sleeping, waking | Control plane | Asks, and shows the answer |
| Packages of added apps, and the site's signed list | `internal/appinstall` | Plans and asks; shows its sentences |
| How the house looks | This scenario, `house.json` | Owns |
| Runs of coding agents | Agent Manager | Gives it a task on a copy, and shows the work |
| Copies of a project, keep and undo | Workspace Sandbox | Asks; names the files when undo is refused |
| Copies of this computer, and practising with them | Data Backup Manager | Shows them, starts a practice, and asks for a manual app-data backup |
| One app's saved data, kept copies and reset | `internal/appdata` + `internal/appinstall` | Plans and asks; shows sentences; keeps a copy by default |
| Connection metadata and explicit bindings | Integration Hub (supported connector catalog and specialized Google flow) | Reports manifest requirements as deferred; no Hub lookup or binding |
| Requirement status | Requirement sync from test evidence | Never asserts |

The row that matters most: **onboarding never implements host remediation.** The
repository contract reserves detection and repair for the control plane; a
scenario may observe, schedule, and report that state but must not carry a
private implementation. Apply therefore delegates every action and owns only the
ordering and the report.

## Why the write authority is separate

Several programs change settings: this app, `vrooli resource enable`, `vrooli setup`
and Autoheal. A writer that models a subset of the document
and writes the whole document silently deletes everything it does not model —
and under an `additionalProperties: false` schema, that loss is unrecoverable
without hand repair.

The service therefore accepts a **field-scoped patch** and performs
load → merge → validate → atomic write under a process lock and a native
cross-process sidecar lock. The lock covers the replaceable state path, not the
data inode. Disjoint concurrent patches both survive; stale callers receive a
revision conflict instead of overwriting a newer choice.

It is also the single **evaluator** of the resolution orders declared in
[`/docs/configuration/architecture.md`](../../../../docs/configuration/architecture.md),
so "what is the effective value of X" has one answer rather than one per caller.

## Deployment-tier resolution

Tier is resolved once, at the edge. No step contains tier logic.

| Tier | Manifest catalog | Operator state |
|---|---|---|
| Repository install | Repository root | `~/.vrooli/state/vrooli/vrooli-onboarding/operator-state.json` |
| Desktop bundle | Staged bundle catalog | App-data storage root |
| Remote host / VPS | That host's own catalog, driven over vrooli-bridge | That host's state |

A desktop app and a local install on one machine are separate installs by
design. Where a tier cannot supply a catalog, the affected step returns a typed
degraded state naming the missing catalog — never an unhandled error, because
"this tier does not carry that catalog" and "this host is broken" have different
operator responses.

The bundle contract declares every catalog path onboarding reads, and packaging
verifies them, so an omission fails our build instead of an operator's first
launch.

## Surfaces

The UI, the CLI, and API clients are peers over one API and one write service.
Parity is structural: identical choices produce byte-identical state because
there is one write path, not three code paths kept in step by review.

The UI is a `react-vite` surface with a scenario-owned manifest overlay. The
overlay maps the template's shell, page, feature, and theme slots onto the
existing `ui/src/components` tree while preserving the shared selector,
provider, token, and lifecycle contracts. Published React Component Library
primitives are consumed by production code; adopter tests assert only the
scenario boundary, while component-library assertions remain with the
versioned library source.

## Security posture

- A credential value crosses exactly one provisioning boundary: request body or
  standard input → credential authority. It appears in no API response, log,
  URL, argument, operator-state field, or browser store. The only
  exception is showing one key once, on its own page, to a person who asked.
- What needs the password of the computer is named in the plan, and asked for that
  one thing.
- Trust posture lives in operator state and is owned by another component;
  onboarding preserves it and never rewrites it as a side effect of an
  unrelated choice.
- The person at this computer needs no sign-in. Away from it the owner is known by
  Cloudflare Access at their own address. Everybody else looks and changes nothing:
  [Security](../internal/SECURITY.md).
- Only a verified person with `vrooli-onboarding:write` can say yes to a plan,
  choose a world, or have a key tried. Making a plan changes nothing and needs
  only the right to read. So does opening an app on this computer; opening one
  on another computer needs that person.
- A key that is tried goes to the one address in `api/internal/keys/providers.json`
  for that key, and a redirect is not followed. What is kept is the answer, the
  time and the version of the key.

## Cross-References

- [Data](DATA.md) · [Domains](DOMAINS.md) · [Flows](FLOWS.md)
- [Screens](../SCREENS.md)
- [Configuration reference](../reference/configuration.md)
## Current API surface

Business operations use the generated Connect contract. The machine-readable
endpoint catalog at [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) is
the authoritative list of operator procedures, CLI mappings and [REST
exceptions](../internal/REST_EXCEPTIONS.md). Browser login has a
[separate route](../reference/api-endpoints.md#auxiliary-browser-authentication).

| Domain | Connect service | API maturity | Terminal, or who else |
|---|---|---|---|
| operator inputs | `OperatorInputsService` | boundary and typed errors | `operator inputs` |
| readiness | `ReadinessService` | boundary, auth, typed errors | `readiness` |
| apply | `ApplyService` | durable start and read pair | Web Console, for a prepared selection |
| library | `LibraryService` | catalog, plans and changes | `library` commands |
| support | `SupportService`, `AccountService` | [supporter benefits](SUPPORT.md) and website sign-in | `support` and `account` commands |
| permissions | `PermissionRegistryService` | registered permissions and decisions | `permissions` commands |
| held copy | Data Backup Manager's `HeldCopyService` | authorized recovery relay | recovery screens |
| keys | `KeysService` | list and one free check, never a value | `keys` commands |
| house | `HouseService` | own small file | `library world`, `library set-world` |
| setup | `SetupService` | reads, one plan for the library | `setup` commands |
| computers | `ComputersService`, `MovingService` | last answers, waiting changes, moves | `computers` commands |
| first jobs | `FirstJobService` | durable runs, one file each | `job` commands |
| handoff | `SelectionService` | choices for another computer | `handoff` commands |
| credentials | `CredentialsService` | Provision without echoing. Audit a confirmed human reveal without recording the value. | `credentials` commands |
| host | `HostService` | control-plane delegation | `host` commands |
| operator state | `OperatorStateService` | field-mask single writer | `operator` commands |
| glossary | `GlossaryService` | typed static reference data | `glossary`, `configuration-search` |

The shared substrate is explicit: the target interceptor forwards a typed
request by its generated procedure address; one shared mutation interceptor
requires a verified human principal and the onboarding write capability; and
Connect error mapping
preserves invalid input, missing scope, unavailable node, and internal failure
as distinct codes. Health remains a plain `ops_probe` REST exception for
lifecycle managers and load balancers; its entries are recorded in
[`REST_EXCEPTIONS.md`](../internal/REST_EXCEPTIONS.md).

## Architecture maturity

| Surface | Level | Evidence | Remaining drift |
|---|---|---|---|
| API | 4 | Domain handlers mount generated Connect procedures; registry and transport tests cover the public surface. | None known. |
| UI | 4 | Each domain has a generated Connect client; the only raw HTTP client is the health probe. | Existing UI health and coverage debt remains in the scenario test contract. |
| CLI | 3 | The embedded manifest drives command construction and generated descriptor parity covers every RPC or omission. | Installed CLI Health reports primitive evidence warnings until its binary is rebuilt against current cli-core. |
| Documentation | 3 | Architecture, seams, errors, security, and API reference point to the current service contract. | Dated investigation records retain historical route examples. |
