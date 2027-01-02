# Data Backup Manager

Data Backup Manager gives Vrooli a local, engine-backed backup and
verified-restore control plane for runtime state that should stay out
of git. Owning scenarios register the state they own as backup targets;
operators create encrypted kopia destinations, bind targets and
destinations through plans, trigger or schedule runs, and verify that a
snapshot can restore before treating the backup as recovery-grade.

If the old computer is unavailable, [recover selected files from a mounted
backup](docs/mounted-recovery.md) in Vrooli Onboarding. Each item goes into
a new private folder after verification. Existing apps keep their data.

## What You Get

This scenario packages the standard full-stack Vrooli shape:

- Go API (`api/`)
- React + TypeScript + Vite UI (`ui/`)
- CLI wrapper (`cli/`)
- Lifecycle + health wiring (`.vrooli/service.json`)
- Requirements registry + progress log (`requirements/`, `docs/internal/PROGRESS.md`)

The implemented product domains are targets, destinations, discovery,
plans, runs, restores, [kept copies](docs/concepts/DOMAINS.md#kept), and health/posture. The scenario is ready for
implementation validation and first real backup validation; it does not
back up anything until at least one destination and one plan exist.

### Self-describing destination bundles

A filesystem destination is a **self-describing bundle**, not a bare encrypted
folder. At the operator-facing bundle root you'll find `README.txt`,
`RECOVERY.txt`, and a non-secret `vrooli-backup-destination.json` manifest; the
vanilla, encrypted kopia repository is nested under
`repositories/<slug>.kopia`. A detached drive therefore explains what it is and
how to recover it — with plain kopia plus the credential-authority passphrase — even with
Vrooli down. Bundle files never contain a secret, only a credential-authority
*reference*. Delete operations are precise: DBM never removes the encrypted
repository bytes on the backend. See
[docs/concepts/DATA.md](docs/concepts/DATA.md) for the full layout and deletion
rules.

## What's In This Scenario

- Go API (`api/`), Go CLI (`cli/`), and React/Vite UI (`ui/`)
  coordinated through generated proto contracts.
- Lifecycle metadata, Makefile entrypoints, health checks, endpoint
  metadata, testing config, and CLI install wiring.
- Domain-first API shape with per-domain service, repository, schema,
  handler module, mocks, and tests.
- SQLite by default. Add external resources to `.vrooli/service.json`
  only when this scenario actually needs them.
- UI/CLI guardrails for i18n, accessibility, API base resolution,
  declarative command args, generated Connect clients, and report-shaped
  output.
- Baseline PWA branding metadata: web app manifest, standalone-mode
  mobile tags, and generic placeholder icons ready for scenario-specific
  replacement.
- Root-level `DESIGN.md` plus generated UI token assets from the
  selected design kit.
- A documentation contract in `docs/manifest.json`, with stubs for
  domains, flows, data, integrations, monetization, deployment,
  runbooks, observability, security, performance, and durable
  decisions.

## Customize Safely

The generated scaffold has already been replaced with backup-manager
domains. Preserve these durable seams when extending it:

- i18n wiring (`SUPPORTED_LOCALES`, `useTranslation`, `setLocale`).
- Accessibility primitives (`role`, `aria-*`, `data-testid` selectors).
- Design tokens (`bg-app-background`, `rounded-panel`, etc.).
- The feature-folder pattern under `ui/src/features/<name>/`.
- The proto → API → CLI → UI vertical-slice shape.

**Connect-RPC is the default transport.** Every domain endpoint goes
through a proto service and generated Connect handlers/clients. If
you find yourself writing `Path: "/api/v1/..."` as a literal string in
an `EndpointDescriptor`, stop — use a proto service method instead.
Codegen rejects literal Paths that lack an explicit `RESTException`
tag; the four allowed REST reasons (multipart upload, webhook
receiver, third-party shape, ops probe) are enumerated in
`api/internal/modulecontract/module.go`. Use REST only for the documented
exception cases; current product domains use Connect-RPC.

## Running The Scenario

```bash
# Build API + UI, install pnpm deps, install scenario CLI
make setup   # wraps `vrooli scenario setup`

# Start API + UI in the background
make start   # wraps `vrooli scenario start`
```

See [`docs/QUICKSTART.md`](docs/QUICKSTART.md) for the full clone-to-running flow.

Run tests with `make test` (which runs `vrooli scenario test`) or invoke
`test-genie execute data-backup-manager --preset comprehensive` directly for
finer-grained presets.

## Operational Status

The lifecycle can start API and UI, and the CLI exposes the real domain
commands (`data-backup-manager --help`). A healthy `/health` response
means the service and catalog are reachable; it does not prove that a
target is protected. A target is actually protected only after:

1. A target is registered.
2. A destination exists and its kopia repository is reachable.
3. A plan binds the target to that destination.
4. A run completes with a snapshot id.
5. A verify restore succeeds and records evidence.

## Documentation Map

| Need | Start Here |
|---|---|
| Initialize after generation | [`docs/START-HERE.md`](docs/START-HERE.md) |
| Establish UI design language | `DESIGN.md` at this scenario's root |
| Run the scenario | [`docs/QUICKSTART.md`](docs/QUICKSTART.md) |
| Understand the architecture | [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md) |
| Map product domains | [`docs/concepts/DOMAINS.md`](docs/concepts/DOMAINS.md) |
| Track workflows, data, and integrations | [`docs/concepts/FLOWS.md`](docs/concepts/FLOWS.md), [`docs/concepts/DATA.md`](docs/concepts/DATA.md), [`docs/concepts/INTEGRATIONS.md`](docs/concepts/INTEGRATIONS.md) |
| Capture monetization and launch strategy | [`docs/business/MONETIZATION.md`](docs/business/MONETIZATION.md), [`docs/business/GO-TO-MARKET.md`](docs/business/GO-TO-MARKET.md) |
| Prepare deployment and operations | [`docs/operations/DEPLOYMENT.md`](docs/operations/DEPLOYMENT.md), [`docs/operations/RUNBOOK.md`](docs/operations/RUNBOOK.md), [`docs/operations/OBSERVABILITY.md`](docs/operations/OBSERVABILITY.md) |
| Write tests | [`docs/internal/TESTING.md`](docs/internal/TESTING.md) |
| Add or update seams/fakes | [`docs/internal/SEAMS.md`](docs/internal/SEAMS.md) |
| Configure env vars, ports, CLI config | [`docs/reference/configuration.md`](docs/reference/configuration.md) |
| Add API endpoints | [`docs/reference/api-endpoints.md`](docs/reference/api-endpoints.md) |
| Add CLI commands | [`docs/reference/cli-commands.md`](docs/reference/cli-commands.md) |
| Use DBM as an agent | [`skills/data-backup-manager/SKILL.md`](skills/data-backup-manager/SKILL.md) |
| Improve DBM's protection and recovery evidence | [`skills/data-backup-manager-improve/SKILL.md`](skills/data-backup-manager-improve/SKILL.md) |
| Repair or migrate a backup drive | Operator-local `.private/scripts/repair-drive.sh`; generate it with `prompt-manager skill read safe-operator-script` |

## Agent Skills

- **Usage** (`skills/data-backup-manager/SKILL.md`) — the decision tree for
  registering targets, protecting state, proving restores, and handling a
  damaged destination. It is declared as the `usage` role in
  `.vrooli/service.json`.
- **Improve** (`skills/data-backup-manager-improve/SKILL.md`) — the setpoint,
  sensors, routes, and anti-gaming rules for raising protection coverage,
  restore proof, and destination repairability. It is declared as the `improve`
  role because five scenarios depend on DBM.
- **Drive repair** (`.private/scripts/repair-drive.sh`, operator-local and not
  tracked) — a resumable, preview-first filesystem migration for a drive this
  host cannot repair. Generate it with the global `safe-operator-script` skill;
  the `.private/` directory is git-ignored.

## Working Rules

1. **Read [`docs/START-HERE.md`](docs/START-HERE.md) when orienting on historical scaffold gates.**
2. **Run `make orient`** as a progress check — it reports initialization gates from `.vrooli/orientation.json`.
3. **Update `PRD.md` and `requirements/`** before feature work. Operational targets drive code + tests.
4. **Read root `DESIGN.md` before UI work.** Tokens, motion, and status semantics are binding; specific component lists in the design are illustrative — implement everything your scenario actually needs.
5. **Update `docs/concepts/DOMAINS.md`** before adding product code.
6. **Keep `docs/manifest.json` accurate.** Durable docs should be registered there with a truthful maturity value.
7. **Append progress entries** to `docs/internal/PROGRESS.md` whenever you land work.
8. **Keep resource declarations accurate.** Kopia and the credential authority are foundational; source-kind resources stay conditional until their source kinds are used.
9. **Keep boundaries**: only edit within this scenario's directory.

## pnpm Everywhere

This scenario assumes pnpm. If you run another package manager, convert
lockfiles yourself before committing. Scripts use `pnpm` directly (no
`npm` fallbacks) to reduce drift.

## Need Inspiration?

Open `scenarios/browser-automation-studio/` to see the same template
shape taken to completion.
