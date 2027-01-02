# Troubleshooting — Compute Manager

Symptoms with a stable diagnosis and a repeatable fix. Most of this guide
covers issues that surface across any scenario built from the
`react-vite` template; the last section covers the ones specific to
Compute Manager. Known defects, deliberate debt and blockers waiting on
another scenario belong in
[`internal/PROBLEMS.md`](../internal/PROBLEMS.md), not here. Incident
procedures, where the response is a sequence of decisions rather than one
fix, belong in
[`operations/RUNBOOK.md`](../operations/RUNBOOK.md).

## Lifecycle and ports

### "Port already in use" or "address already in use"

A previous scenario instance still holds the port. The lifecycle
allocates from declared ranges (`API_PORT 15000-19999`,
`UI_PORT 20000-24999`), so collisions usually mean a previous run
did not stop cleanly.

```bash
make restart
# or, if that doesn't recover:
make stop
make start
```

If a process is genuinely orphaned, let the control plane reconcile its owned state:

```bash
vrooli scenario status compute-manager
make stop
vrooli scenario start compute-manager --clean-stale
```

**Don't** use `make stop && make start` on autopilot — `make restart`
is the canonical command and gives the lifecycle a chance to clean
state in order.

### Vrooli CLI command not found

The Vrooli CLI isn't on your `PATH`. Run the workspace-root setup:

```bash
cd ../../..   # to the Vrooli repo root
make setup
```

Then re-source your shell or open a new terminal.

### Scenario won't open in browser

Confirm the UI server is running:

```bash
make status
vrooli scenario port compute-manager UI_PORT
```

Then open the localhost UI URL shown by the port command directly. If the URL works
but `make open` doesn't, the issue is your default-browser handler,
not the scenario.

## API and CLI

### CLI: "API not available at http://localhost:..."

The API isn't running, or it's running on a different port than the
CLI is looking at. Resolution order is documented in
[`../reference/configuration.md`](../reference/configuration.md#api-base-resolution-precedence).

Quick fixes:

```bash
# Start the API if it's not running
make start

# Or let the CLI auto-start it
compute-manager status --auto-start

# Or override the API base for this invocation
compute-manager status --api-base "http://localhost:$(vrooli scenario port compute-manager API_PORT)/api/v1"
```

### CLI behaves like an old version after editing source

cli-core auto-rebuilds the binary when sources change, but only
before commands marked `NeedsAPI: true`. If your edit landed in a
non-API command, force a rebuild:

```bash
make setup   # rebuilds CLI from sources
```

### `compute-manager configure` doesn't persist

Check which config-file path resolved (precedence in
[`../reference/configuration.md`](../reference/configuration.md#cli-config-file)).
Most commonly `~/.vrooli/config/compute-manager/config.json`. The
parent directory is created on first write — if that fails, your
home directory is read-only or `XDG_CONFIG_HOME` is set to an
unwritable path.

### "this page may not ask that"

A web page of another address called the API. That is refused by design, whoever is signed
in. Open the pages through their own address. A program sends its proof in an
`Authorization` header instead. See [which page asks](../internal/SECURITY.md#which-page-asks).

## Build and dependencies

### `go build` fails with `cgo` errors

The template requires `CGO_ENABLED=0`. SQLite is via `modernc.org/sqlite`
(pure-Go), and the CI gate proves no C dependency has snuck in. If
your build fails with cgo errors, a recently added dependency wants C:

```bash
cd api && go list -deps -f '{{.ImportPath}}: {{.CgoFiles}}' ./... | grep -v ': \[\]$'
```

Replace the offending dependency with a pure-Go alternative.

### Runtime UI dependency recovery

Vrooli's scenario lifecycle owns runtime dependency setup. When a scenario starts, the lifecycle checks its UI dependencies and repairs them when safe. If a shared scenario may be serving from its current `node_modules`, Vrooli keeps that runtime serving and reports the dependency condition instead of replacing its live tree. No manual package install, dependency deletion, or service stop is needed for runtime recovery.

If the scenario remains unavailable, check its health/status in the Vrooli interface used to manage your services and contact your Vrooli maintainer with the scenario name and displayed health error. Do not repair a runtime dependency tree manually.

### Development workflow: UI dependency setup from source

The following setup guidance is for developers changing this scenario's source checkout. It is not a runtime recovery procedure.

Run normal setup from the scenario directory:

```bash
make setup
```

For dependency additions or changes, use
`scenario-dependency-analyzer deps install` through
[package governance](../../../../docs/package-governance.md). Do not run a raw package manager.

The UI is a standalone pnpm project, isolated from the repo-root
`packages/*` workspace. The template's `ui/pnpm-workspace.yaml` is a
workspace boundary: it stops pnpm from discovering the parent workspace
and keeps the UI's lockfile and overrides in scope. Keep this file in place.

If setup reports "Scope: N workspace projects" and includes the repo-root
workspace, check `ui/pnpm-workspace.yaml`. Restore a missing boundary file
from the scenario's template, then rerun `make setup` from the scenario
directory. Workspace isolation does not replace dependency governance.

### UI build is slow (5–10 minutes)

`vite build` processes 4400+ modules in the production bundle. This
is expected. Use `pnpm dev` (via `make start`) for the fast iteration
loop and reserve `pnpm build` for verification.

### `pnpm strings:check` fails in CI

The codegen is out of sync with `en.json`. Regenerate locally:

```bash
cd ui
pnpm strings:gen
```

`en.json`, the locale files **and** `strings.generated.ts` belong
together — never one without the others.

## Tests

### Vitest test fails with `t('app.title')` returning the literal key

That's by design. The test runner sets i18next to `cimode` so
component tests are copy-independent. Assert against the typed
`strings.x.y` registry, not real translations. If your test needs
real-locale behaviour, opt back in with `await setLocale("en")` in
its own `beforeEach` (see `App.test.tsx` for an example).

### Go test fails with `dial tcp: connection refused` on `servertest.NewLiveServer`

The harness binds to `127.0.0.1:0` and lets the OS assign a port. If
this fails, you have a system-level limit (`ulimit -n`, IPv4 disabled).
Increase open-file limits or check that loopback is reachable.

### API E2E test (`go test -tags=e2e`) hangs

The E2E harness boots the actual binary and waits for `/health`. If
schema bootstrap fails (corrupt SQLite file, unwritable data
directory), `/health` never returns ready and the test times out.
Wipe the test data dir and retry. The default lives under
`${XDG_DATA_HOME:-~/.local/share}/vrooli/compute-manager/`.

### Coverage gate fails (`API coverage 71.4% < 75%`)

Coverage dropped below the floor. The fix is to add tests to the
file the report names — never to lower the threshold. Floors live in
[`../internal/TESTING.md`](../internal/TESTING.md#coverage-thresholds).

## Storage

### The resolved database directory is not writable

The default route is `${SCENARIO_DATA_DIR}/compute-manager.db` via
`api-core/storage`. If your filesystem is unusual (read-only home,
strict sandboxing), override:

```bash
export VROOLI_STORAGE_ROOT=/tmp/vrooli-storage
make start
```

The schema is embedded and idempotent, so a fresh path is always
safe.

### "database is locked"

SQLite single-writer behaviour. If two processes (e.g., a stale API
plus a new one) hold the file, find and kill the older one:

```bash
fuser "${SCENARIO_DATA_DIR}/compute-manager.db"
```

`make stop` followed by `make start` is usually sufficient.

## Proto codegen

### "type not found" after editing a `.proto`

You haven't regenerated. From the workspace root:

```bash
make generate
```

The generator runs entirely on local plugins (no BSR network calls) and
writes to language-specific output paths: Go under
`packages/proto/gen/go/compute-manager/v1/`, TypeScript under
`packages/proto/gen/typescript/compute-manager/v1/`, and Python under
`packages/proto/gen/python/compute_manager/v1/`.

### Codegen ran but Go imports still fail

The generated package paths follow `packages/proto/gen/go/compute-manager/v1/<domain>/`.
After a rename, run `go mod tidy` from the affected module (`api/`
and `cli/`) so the import paths resolve.

## Compute Manager specifics

### A change got no answer, and it is not clear whether a server exists

Don't start a new one. The record was written before the provider was asked, and the engine
looks for the server by itself for 15 minutes.

```bash
compute-manager rental operations
```

The operation says how far it got. Sending the same request with the same key gives the
same operation back. Only when it is finished and nothing was made does a new one make sense.

### A review can't be applied

The review says why, and nothing was spent.

| It says | Do this |
|---|---|
| No monthly limit | Choose one under Accounts, or `compute-manager limit set` |
| Over the limit | End something, choose less time, or raise the limit. Promises count too: later rounds, kept computers and parked images |
| Not connected, or only looking is allowed | Accounts: connect the provider, or allow renting |
| The key was refused | Type a new one from Accounts. `compute-manager accounts check <provider>` tests it |
| Not enough credit | Only for Vrooli credit. A rental on your own account needs none |
| An agent must ask | It waits for a person under "Needs you" |
| Sold out | Choose another size or region |
| Something changed since the review | Look at the new one. A price or a time is different |

### A later end does not count yet

The watcher has not confirmed the new list, and it would end the server at the old time.
`compute-manager watcher status` says when it last answered. If its computer is gone, remove
the watcher or choose another one. See
[the runbook](../operations/RUNBOOK.md#rentals-that-end-while-this-computer-is-off).

### Nothing is found in a provider account

An empty list is only worth something if the last comparison worked.

```bash
compute-manager accounts list
compute-manager accounts check <provider>
```

A refused key, a missing key and a provider that does not answer are each named
there. Until one comparison works again, the last findings stay as they were.

For a rental that does not end, see
[Respond To A Rental That Is Still On After Its End](../operations/RUNBOOK.md#respond-to-a-rental-that-is-still-on-after-its-end).

### A rented computer does not join

It costs money and ends on time all the same. Its page says what is missing. Joining is
Bridge's work, and `vrooli-bridge machines list --json` shows its side. The engine asks once
and looks a lost answer up, so don't join it by hand while it is still trying.

### The tasks of a computer are not known

System Monitor doesn't answer. The end time still counts, and nothing ends because of its
tasks until it answers again.

## When to add a new entry here

Add to this guide if:

- The issue can occur in **any** scenario from this template, or is a
  recurring Compute Manager symptom with a stable diagnosis
- The root cause is non-obvious from the error message
- The fix is a stable, repeatable command

Add to [`../internal/PROBLEMS.md`](../internal/PROBLEMS.md) if:

- The issue is specific to your scenario
- It's tech debt or a known workaround pending a real fix
- It needs scenario-specific context to act on

## Cross-references

- [`../QUICKSTART.md`](../QUICKSTART.md) — first-touch setup
- [`../reference/configuration.md`](../reference/configuration.md) — env vars and config precedence
- [`../reference/cli-commands.md`](../reference/cli-commands.md) — CLI command reference
- [`../operations/RUNBOOK.md`](../operations/RUNBOOK.md): operator procedures and incident responses
- [`../operations/OBSERVABILITY.md`](../operations/OBSERVABILITY.md): the signals these symptoms show up in
- [`../internal/TESTING.md`](../internal/TESTING.md) — test patterns and coverage gates
- [`../internal/PROBLEMS.md`](../internal/PROBLEMS.md) — scenario-specific issues
