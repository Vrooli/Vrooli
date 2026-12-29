# Personal Planner

A personal planner that makes realistic commitments, follows through, and plans
better from what actually happens, inside the calm **Observatory** interface:
a scenery world that follows the sun behind every page. The differentiators are
**beauty** and **honest accounting**: the server's numbers, shown as computed,
never lie green.

Shape: Go API (`api/`), Go CLI (`cli/`), React + TypeScript + Vite UI (`ui/`),
generated Connect contracts (`packages/proto`), lifecycle wiring
(`.vrooli/service.json`), requirements (`requirements/`) and page specs
(`experience/`).

## What You Get

- **Today, Inbox, Calendar, Goals, Review** and **Settings**, a rule-for-rule
  port of the approved v4 Observatory redesign (`ui/src/observatory`). Capture,
  focus, search and what-if are modes over a page.
- A server that owns every figure: day capacity and free intervals, slot
  suggestions, goal forecasts, estimate ratios, the composed Inbox, undo tokens.
- Automatic placement: flexible work (the owner's own, app time requests,
  Portfolio actions and operator time) is placed into free time by one
  server-owned placer; the owner's hand moves pin a block. A block whose time
  passes un-finished is kept as honest "missed" history (shown on Today and
  the Calendar with a link to where it moved) and re-placed, never erased.
- Sync with other apps: Nutrition Planner meal blocks, app time requests
  through one Time Requests contract, Portfolio changes, machine activity from
  Vrooli Events, connected Google calendars, and server-resolved "open in app"
  links.
- A private workspace opened through Vrooli Desktop or the managed network
  connection; Scenario Authenticator verifies identities when configured;
  Notification Hub delivers reminders optionally; SQLite in process.
- en, ar and ja; an axe sweep of every page in both skies as a test gate;
  PWA metadata and a minimal service worker.
- A documentation contract in `docs/manifest.json`.

## Customize Safely

- `DESIGN.md` is the design contract and v4 is its oracle: match v4, keep time
  geometry truthful, keep the world decorative, keep honest state copy.
- Components render view models; data hooks in `ui/src/observatory/data` are
  the only place protos appear; the UI never recomputes a server figure.
- Every visible string goes through the registry in en, ar and ja.
- Keep the proto, API, CLI and UI slice shape and the per-domain packages.
- Library components come through `react-component-library adoptions`; the
  shell is a recorded ejection
  ([`docs/reference/component-library-gaps.md`](docs/reference/component-library-gaps.md)).

## Private workspace access

Planner uses the Vrooli session that opens it. In Vrooli Desktop, select
**Personal Planner** under **Private browser sessions** to open the OS-owned
workspace. A direct managed Access route uses the current verified Access
identity. API and CLI clients can present a native credential issued for
the `personal-planner` resource. Each verified owner opens a private SQLite
database. Explicit host bindings can let linked identities share one
workspace.

Existing data remains in the legacy database until the operator chooses
its owner and runs the [offline adoption procedure](docs/operations/RUNBOOK.md#adopt-the-legacy-database-into-a-private-workspace).

**Connect-RPC is the default transport.** Every domain endpoint goes
through a proto service and generated Connect handlers/clients. If
you find yourself writing `Path: "/api/v1/..."` as a literal string in
an `EndpointDescriptor`, stop — use a proto service method instead.
Codegen rejects literal Paths that lack an explicit `RESTException`
tag; the four allowed REST reasons (multipart upload, webhook
receiver, third-party shape, ops probe) are enumerated in
`api/internal/module/module.go`. The notes attachments endpoint is
the worked REST example.

[`docs/START-HERE.md`](docs/START-HERE.md) separates current delivery and
source authority from the historical template replacement workflow.

## Running The Scenario

```bash
# Build API + UI, install pnpm deps, install scenario CLI
make setup   # wraps `vrooli scenario setup`

# Start API + UI in the background
make start   # wraps `vrooli scenario start`
```

See [`docs/QUICKSTART.md`](docs/QUICKSTART.md) for the full clone-to-running flow.

Choose validation scope using repository `docs/TESTING.md` and the active
goal gates. Run relevant phases with
`vrooli scenario test personal-planner --phases <relevant-phases>`; `make test`
is the scenario entrypoint. Initialization history does not require repeating
a comprehensive suite for a documentation-only change.

## Documentation Map

| Need | Start Here |
|---|---|
| Orient | [`docs/START-HERE.md`](docs/START-HERE.md) |
| Product and implementation references | [`source implementation plan`](docs/reference/source-implementation-plan.md) |
| Design language | [`DESIGN.md`](DESIGN.md) |
| Surfaces and information architecture | [`docs/concepts/EXPERIENCE.md`](docs/concepts/EXPERIENCE.md) |
| UI code, data flow and sync routes | [`docs/concepts/UI-ARCHITECTURE.md`](docs/concepts/UI-ARCHITECTURE.md) |
| How the UI was chosen | [`docs/guides/choosing-ui.md`](docs/guides/choosing-ui.md) |
| Page specs | [`experience/README.md`](experience/README.md) |
| Run the scenario | [`docs/QUICKSTART.md`](docs/QUICKSTART.md) |
| Architecture and domains | [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md), [`docs/concepts/DOMAINS.md`](docs/concepts/DOMAINS.md) |
| Workflows, data, integrations | [`docs/concepts/FLOWS.md`](docs/concepts/FLOWS.md), [`docs/concepts/DATA.md`](docs/concepts/DATA.md), [`docs/concepts/INTEGRATIONS.md`](docs/concepts/INTEGRATIONS.md) |
| App time requests and the app registry | [`docs/operations/TIME-REQUESTS.md`](docs/operations/TIME-REQUESTS.md) |
| Machine activity, open URLs | [`docs/operations/MACHINE-ACTIVITY.md`](docs/operations/MACHINE-ACTIVITY.md) |
| Nutrition Planner events | [`docs/nutrition-event-contract.md`](docs/nutrition-event-contract.md) |
| Portfolio | [`docs/operations/PORTFOLIO.md`](docs/operations/PORTFOLIO.md) |
| Monetization and launch | [`docs/business/MONETIZATION.md`](docs/business/MONETIZATION.md), [`docs/business/GO-TO-MARKET.md`](docs/business/GO-TO-MARKET.md) |
| Deployment and operations | [`docs/operations/DEPLOYMENT.md`](docs/operations/DEPLOYMENT.md), [`docs/operations/RUNBOOK.md`](docs/operations/RUNBOOK.md), [`docs/operations/OBSERVABILITY.md`](docs/operations/OBSERVABILITY.md) |
| Tests and seams | [`docs/internal/TESTING.md`](docs/internal/TESTING.md), [`docs/internal/SEAMS.md`](docs/internal/SEAMS.md) |
| Configuration, endpoints, CLI | [`docs/reference/configuration.md`](docs/reference/configuration.md), [`docs/reference/api-endpoints.md`](docs/reference/api-endpoints.md), [`docs/reference/cli-commands.md`](docs/reference/cli-commands.md) |

## Working Rules

1. Read [`docs/START-HERE.md`](docs/START-HERE.md) and `DESIGN.md` before UI work.
2. Update [`docs/concepts/DOMAINS.md`](docs/concepts/DOMAINS.md) before adding product code.
3. Keep `experience/` aligned with routes and `docs/manifest.json` with the docs.
4. Record landed work in [`docs/internal/PROGRESS.md`](docs/internal/PROGRESS.md).
5. Add resources to `.vrooli/service.json` only when needed (SQLite is in process).
6. Change dependencies through Scenario Dependency Analyzer; scripts use pnpm.
7. Edit only within this scenario's directory unless a contract owner agrees.
