# Quickstart — Personal Planner

Get this scenario running locally in under five minutes. The lifecycle
handles ports, environment variables, and dependencies — you should
not need to set anything by hand.

Personal Planner is an adaptive personal planning + focus app with a
calm, editorial **Observatory** UI. It works entirely as a manual tool:
**no AI provider or model is required** to plan, focus, and review. It
opens through the current Vrooli Desktop or managed Access session.
**scenario-authenticator** verifies existing native API credentials and
recipient identities. **notification-hub** delivers optional notices.

If the scenario is already running, go directly to the operation you need.

## Prerequisites

- **Vrooli CLI** installed and on `PATH`
- **Go** matching the versions declared in `api/go.mod` and `cli/go.mod`
- **Node 20+ and pnpm 9+** for the UI bundle

If the Vrooli CLI is missing, run `make setup` from the Vrooli repository root.

## 1 — Setup

From this scenario's directory:

```bash
make setup
```

The setup plan is declared in [`.vrooli/service.json`](../.vrooli/service.json). See
[The Declared Scenario](../../../docs/architecture/the-declared-scenario.md) for
the shared lifecycle contract.

Use setup for a fresh scaffold or when the lifecycle or dependency gateway
reports that setup is needed.

## 2 — Start

```bash
make start
```

This starts the API, UI, and the declared startup dependencies. See
[`.vrooli/service.json`](../.vrooli/service.json) for
component and port declarations. [The Declared Scenario](../../../docs/architecture/the-declared-scenario.md)
describes how the lifecycle uses them. The API listens on a port in the `15000-19999`
range and the UI in `20000-24999`; readiness is reported at `/health`.

## 3 — Open

In Vrooli Desktop, open **Integrations**, then select **Personal Planner**
under **Private browser sessions**. On another device, use the configured
direct Planner HTTPS address with your existing managed Access session.
Start by capturing a task on Today or adding a fixed calendar obligation
in Plan. For existing Planner data, follow the offline adoption procedure
in the [operator runbook](operations/RUNBOOK.md#adopt-the-legacy-database-into-a-private-workspace).

## 4 — Talk to the API

The CLI discovers the API port. For product commands, use your existing
Vrooli credential for the `personal-planner` resource through the
`PERSONAL_PLANNER_API_TOKEN` credential source.

```bash
personal-planner status
personal-planner work list
```

Or directly via HTTP:

```bash
API_PORT=$(vrooli scenario port personal-planner API_PORT)
curl -s "http://localhost:${API_PORT}/health"
# Proto-typed calls hit /vrooli.personal_planner.v1.<domain>.<Service>/<Method>
```

## 5 — Run the tests

Run the full suite for scaffold validation or when your change warrants it.
For a focused change, select the relevant phases with
`vrooli scenario test <name> --phases <relevant-phases>`.

```bash
make test
```

This runs the scenario test lifecycle. The current phase list and
coverage expectations live in `.vrooli/testing.json`,
`.github/workflows/test.yml`, and [`internal/TESTING.md`](internal/TESTING.md).

## Common follow-up commands

| Command | What it does |
|---|---|
| `make logs` | Tail API + UI logs (or `vrooli scenario logs`) |
| `make status` | Show running surfaces and their ports |
| `make stop` | Shut everything down cleanly |
| `make restart` | `stop` then `start` (preferred over manually restarting individual surfaces) |

For scenario-specific commands beyond the lifecycle, use the scenario
CLI (`personal-planner --help`) — see
[`reference/cli-commands.md`](reference/cli-commands.md).

## Troubleshooting

If anything misbehaves on first boot, check
[`guides/troubleshooting.md`](guides/troubleshooting.md). The most
common first-time issues are:

- A previous scenario instance still holding ports — `make restart`
- Stale build artifacts after editing source — `make setup` rebuilds
- Missing `vrooli` CLI — run workspace-root `make setup`

## Next steps

- Read [`START-HERE.md`](START-HERE.md) before implementing product
  behavior. It owns the first-session workflow after generation.
- Read [`concepts/ARCHITECTURE.md`](concepts/ARCHITECTURE.md) for the
  mental model: three surfaces, proto bridge, layered API, where to
  add code.
- Read [`internal/TESTING.md`](internal/TESTING.md) before writing
  your first non-trivial test.
- Update `PRD.md` with your operational targets, then add requirement
  modules under `requirements/`.
- Append a one-line entry to [`internal/PROGRESS.md`](internal/PROGRESS.md)
  whenever you land work, so future agents can replay the lifecycle.
