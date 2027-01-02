# Quickstart — Compute Manager

Get this scenario running locally in under five minutes. The lifecycle
handles ports, environment variables, and dependencies — you should
not need to set anything by hand.

> Starting it rents nothing. Renting needs a connected provider and a monthly limit,
> and each change is shown with its price first.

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

Run it again when the lifecycle says that setup is needed.

## 2 — Start

```bash
make start
```

See [`.vrooli/service.json`](../.vrooli/service.json) for component and port
declarations, and [The Declared Scenario](../../../docs/architecture/the-declared-scenario.md) for
how the lifecycle uses them.

## 3 — Open

```bash
make open
```

Or check the URL directly:

```bash
vrooli scenario port compute-manager UI_PORT
```

You should see your computers, with this one first. Get more, Costs and Accounts are beside
it. See [EXPERIENCE.md](concepts/EXPERIENCE.md).

## 4 — Talk to the API

Through the scenario CLI (preferred — uses the resolved port and token
automatically):

```bash
compute-manager status
compute-manager computers list
compute-manager rental offers --for 3h
```

Every command is in [`reference/cli-commands.md`](reference/cli-commands.md).

Or directly via HTTP:

```bash
API_PORT=$(vrooli scenario port compute-manager API_PORT)
curl -s "http://localhost:${API_PORT}/health"
# Proto-typed calls hit /vrooli.compute_manager.v1.<domain>.<Service>/<Method>
```

## 5 — Run the tests

```bash
make test
```

This runs the whole suite. For a small change run only the tests it needs, after loading the
test environment: see [TESTING.md](internal/TESTING.md#before-any-test).

## Common follow-up commands

| Command | What it does |
|---|---|
| `make logs` | Tail API + UI logs (or `vrooli scenario logs`) |
| `make status` | Show running surfaces and their ports |
| `make stop` | Shut everything down cleanly |
| `make restart` | `stop` then `start` (preferred over manually restarting individual surfaces) |

For scenario-specific commands beyond the lifecycle, use the scenario
CLI (`compute-manager --help`) — see
[`reference/cli-commands.md`](reference/cli-commands.md).

## Troubleshooting

If anything misbehaves on first boot, check
[`guides/troubleshooting.md`](guides/troubleshooting.md). The most
common first-time issues are:

- A previous scenario instance still holding ports — `make restart`
- Stale build artifacts after editing source — `make setup` rebuilds
- Missing `vrooli` CLI — run workspace-root `make setup`

## Next steps

- [ARCHITECTURE.md](concepts/ARCHITECTURE.md): how it is built, and where new code goes
- [TESTING.md](internal/TESTING.md): before your first test
- [RUNBOOK.md](operations/RUNBOOK.md): renting, ending and repairing
