# Find the right owner

Start with the [architecture](ARCHITECTURE.md) for the path of an action. Use this map to change a behavior without introducing a second owner.

## Domain Inventory

Paths are relative to this scenario. A domain owns each decision even when another component carries it over the wire.

| Domain | Responsibility | Owns Data | Primary Archetype | Source Paths |
|---|---|---|---|---|
| Workspace | Resolve the authenticated principal or local operator | Request identity | classification | api/internal/operator |
| Surface | Resolve available observation and controls for that principal | Connection references and capture timeline | aggregation | api/internal/surfaces |
| Native control | Discover devices, lease a target and dispatch supported actions | Device state and leases | orchestration | api/internal/control, api/internal/sessions |
| Native transports | Execute a modality on a specific platform | Adapter state | provider | api/strategy, api/internal/native |
| Browser control | Select the requested target and apply a scoped grant | Targets, grants and browser sessions | service | api/browser/automation |
| Browser providers | Perform managed or shared-tab actions and emit observations | Live driver state | provider | playwright-driver, extension |
| Programs | Run native flows and repository browser tests | Execution records | orchestration | api/internal/flows, api/browser/workflow |
| Workbench | Organize assets and run reviewed revisions under limits | Library, schedules and run history | orchestration | api/internal/workbench |
| Verification | Deliver reproducible checks to a local operator or authorized buyer | Jobs, results and time-limited evidence | validation | api/internal/verification |
| Studio | Present only actions the server offers for the current surface | Local view preferences | query | ui/src |

## Editing a behavior

| Change | Start here | Check the next consumer |
| --- | --- | --- |
| Add an input, observation or recording modality | [Strategies](../../api/strategy), [capability contract](STRATEGY-CONTRACT.md) | [Surface inventory](../../api/internal/surfaces/inventory.go) and the viewer |
| Recognize a device across transports | [Device model](DEVICE-MODEL.md), [native control](../../api/internal/control) | Discovery, lease conflicts and reconnect |
| Authorize agent access | [Operator](../../api/internal/operator), [browser broker](../../api/browser/automation/agentaccess) | CLI, Web Console handoff and grant revocation |
| Add a browser provider | [Targets](../../api/browser/automation/browsertargets) | Ownership, resource limits, release and remote viewing |
| Change managed interaction | [Playwright driver](../../playwright-driver), [automation engine](../../api/browser/automation/engine) | Program outcome, human input and observation |
| Change shared tab interaction | [Extension](../../extension) | Exact target approval, tab closure and sensitive handoff |
| Add a native step | [Flow executor](../../api/internal/flows) | Capability preview, live evidence and outcome assertion |
| Add a graph operation | [Action contract and compiler](../../api/browser/automation) | Existing repository files, editor and typed provider dispatch |
| Record, organize or schedule a journey | [Surface actions](../../api/internal/surfaces/recordings.go), [workbench](../../api/internal/workbench) | Revision review, one-time admission and run history |
| Change a check or usability metric | [Check policy](../../api/internal/workbench/check_policy.go) | Owner receipt and [specialist evaluator](INTEGRATIONS.md) |
| Offer independent verification | [Worker](../../api/internal/verification), [client](../../verification) | Order, evidence expiry and buyer access |
| Add a Studio affordance | [Design](../../DESIGN.md), [UI source map](UI-ARCHITECTURE.md) | Phone width, keyboard, reduced motion and embedded mode |

## Boundaries

A driver cannot mint a grant. A target resolver cannot choose a different account. A viewer cannot prolong a lease by refreshing. A recording cannot silently become a schedule. A service order cannot delegate the operator's browser.

The UI, CLI and agent adapters expose the same operations through different presentations. Keep checks on the server and persist only what [the data owner](DATA.md) needs to verify an outcome.

Trace the [journeys](FLOWS.md) across owners, then choose a [test boundary](../internal/SEAMS.md).