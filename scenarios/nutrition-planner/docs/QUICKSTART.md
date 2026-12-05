# Quickstart — Nutrition Planner

Get this scenario running locally. The lifecycle
handles ports, environment variables, and dependencies — you should
not need to set anything by hand.

If the scenario is already running, go directly to the operation you need.

## Prerequisites

- **Vrooli CLI** installed and on `PATH`
- **Go** matching the versions declared in `api/go.mod` and `cli/go.mod`
- **Node 20+** for the UI bundle and the pnpm version declared in
  [`ui/package.json`](../ui/package.json)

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

See [`.vrooli/service.json`](../.vrooli/service.json) for component and port
declarations, and [The Declared Scenario](../../../docs/architecture/the-declared-scenario.md) for
how the lifecycle uses them.

## 3 — Open

```bash
make open
```

Or check the URL directly:

```bash
vrooli scenario port nutrition-planner UI_PORT
```

The index route opens **Today** without sign-in. The five destinations are Today, Week, Meals, Groceries, and Kitchen, with Settings
in the header (see [`concepts/EXPERIENCE.md`](concepts/EXPERIENCE.md)).

## 4 — Try the demo week

Run `make demo`, then choose **Nooch demo** under **Settings → Active workspace**. On a running instance, `/?workspace=nooch-demo` opens the demo directly.
The demo includes six starter meals and a saved seven-day plan. It starts with
example stock, one logged breakfast, illustrative nutrition targets, and three
meals linked to earlier batches. Running the command again preserves edits.

The [shared demo's Time & cost view](https://nutrition-planner.itsagitime.com/week?workspace=nooch-demo&start=2026-11-30&range=all&view=time-cost)
shows the 21-meal example. Use the shared demo to view the plan and its recipe
maps. Use a disposable local workspace for the steps that save changes.

1. Open **Today** and expand **Your whole day** to compare Planned, Recorded,
   and Expected nutrition. Select another meal to inspect its actions.
2. Open **Week → Time & cost** to see the estimated hands-on and elapsed
   workload. Open a batch source to see its recipe and later uses.
3. Open **Groceries** to compare needs against Kitchen stock. **Shop** is for
   marking items picked up. Review actual quantities before confirming a
   purchase.
4. Open a pinned recipe and switch between **Reading** and **Recipe map**.
   Start cooking, complete a step, then reload to verify that progress is
   retained.
5. Confirm measured yield to put a batch in Kitchen. Open a later linked
   meal to serve its planned portion. **Undo portion** returns it to the batch.
6. In **Week → Meals**, preview a dinner swap and inspect the nutrition,
   shopping, and prep changes. Use **Keep plan** to leave the saved week as it is.
7. Print the selected week from Week, or choose A4 or US Letter from Groceries
   or **Settings → Open backup and restore**. The latter also offers native JSON
   backups and restore review.

To bring in an earlier prototype export, open the same Transfer page and choose
**Import from the earlier prototype**. Review the saved recipe values before
adding drafts. Prototype workspace files also offer an undated week template
download with the original completion marks and grocery checks for reference.
Reopen that template on Transfer or continue from the import. Choose a start
date and a meal slot, then review which choices fit your current rules and can
be added to days without a saved plan.

For a personal baseline, time the same menu and quantities from the same
starting information through a usable grocery list. Planning minutes saved
equal manual minutes minus Nooch minutes. Record first-time setup separately.
For prep, track active work including cleanup, portioning and reheating in each
version. Track elapsed time from the first task to the last task within a
session, including waiting that overlaps other work. The app's modeled
comparison appears under **How these estimates work** in Time & cost and
identifies meals with missing timing evidence.

## 5 — Talk to the API

The scenario CLI resolves the API port automatically.

```bash
nutrition-planner status
nutrition-planner workspace list
nutrition-planner recipe list --workspace-id "<workspace-id>"
```

Or directly via HTTP:

```bash
API_PORT=$(vrooli scenario port nutrition-planner API_PORT)
curl -s "http://localhost:${API_PORT}/health"
# Proto-typed calls hit /vrooli.nutrition_planner.v1.<domain>.<Service>/<Method>
```

## 6 — Run the tests

Run the full suite for scaffold validation or when your change warrants it.
For a focused change, select the relevant phases with
`vrooli scenario test <name> --phases <relevant-phases>`.

```bash
make test
```

This runs the scenario test lifecycle. The current phase list and
coverage expectations live in [`.vrooli/testing.json`](../.vrooli/testing.json),
[`.github/workflows/test.yml`](../.github/workflows/test.yml), and
[`internal/TESTING.md`](internal/TESTING.md).

## Common follow-up commands

| Command | What it does |
|---|---|
| `make logs` | Tail API + UI logs (or `vrooli scenario logs`) |
| `make status` | Show running surfaces and their ports |
| `make stop` | Shut everything down cleanly |
| `make restart` | `stop` then `start` (preferred over manually restarting individual surfaces) |

For scenario-specific commands beyond the lifecycle, use the scenario
CLI (`nutrition-planner --help`) — see
[`reference/cli-commands.md`](reference/cli-commands.md).

## Troubleshooting

If anything misbehaves on first boot, check
[`guides/troubleshooting.md`](guides/troubleshooting.md). The most
common first-time issues are:

- A sign-in or access error on the registered hostname — verify the host is forwarding to the Nooch UI port.
- A previous scenario instance still holding ports — `make restart`
- Stale build artifacts after editing source — `make setup` rebuilds
- Missing `vrooli` CLI — run workspace-root `make setup`

## Next steps

- Read the [product specification](reference/product-specification.md)
  and [selected visual references](reference/selected-2026-10-03/VISUAL-ACCEPTANCE.md)
  before delivery work.
- Read [`START-HERE.md`](START-HERE.md) for the template initialization gates.
- Read [`concepts/ARCHITECTURE.md`](concepts/ARCHITECTURE.md) for the
  mental model: three surfaces, proto bridge, layered API, where to
  add code.
- Read [`internal/TESTING.md`](internal/TESTING.md) before writing
  your first non-trivial test.
- Append a one-line entry to [`internal/PROGRESS.md`](internal/PROGRESS.md)
  whenever you land work, so future agents can replay the lifecycle.
