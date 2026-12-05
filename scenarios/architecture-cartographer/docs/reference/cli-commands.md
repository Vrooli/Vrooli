# CLI Commands — Architecture Cartographer

The scenario CLI is a thin Go wrapper over the API. Every command
calls a single API endpoint and renders the result; there is no
business logic in the CLI. If a command needs to make a decision the
API doesn't expose, the correct fix is to add the API endpoint —
**not** to compute it locally.

The CLI binary is built from `cli/`, installed by `make setup` to
`~/.vrooli/bin/architecture-cartographer`, and rebuilt automatically when its
sources change (cli-core's stale-detection rebuilds before any command
that touches the API).

## Source of truth: `cli/manifest.json`

The CLI's command surface (groups, commands, positionals, flags,
RPC bindings, governance metadata) is declared in
[`cli/manifest.json`](../../cli/manifest.json) and validated against
[`.vrooli/schemas/cli-manifest.schema.json`](../../../../.vrooli/schemas/cli-manifest.schema.json)
(schema id `cli-manifest/v1`). The manifest is loaded at startup by
`cliapp.LoadFromManifest`, which:

- builds each domain's `SubcommandGroup` from its manifest group
- wires each command's `binding.method` (e.g. `DomainsService.ExtractDomains`)
  to a handler registered in the domain's `register.go` bindings map
- fails loudly on missing handlers, dead handlers, or unknown groups

Per-domain tests use `cliapp.RequireProtoServiceCoverage` to assert
that every RPC on the bound proto service either has a manifest command
binding or appears in the manifest's `omitted[]` list with a reason —
adding a new RPC without exposing it as a CLI command (or explicitly
omitting it) fails the test.

The manifest's `governance` block (`effect`, `run_eligible`,
`permissions`, `requires_confirmation`) is consumed by prompt-manager
to derive action certainty automatically; scenarios that adopt the
manifest don't need hand-classified action-safety lists.

The manifest currently declares Connect-RPC commands and one local
helper. REST routes need explicit API ownership and supported CLI
registration; do not copy a multipart example into a new domain.

For environment-variable precedence and CLI config-file shape, see
[`configuration.md`](configuration.md).

## Global flags (provided by cli-core)

Every command supports the following flags. **Do not reimplement them
in scenario commands.**

| Flag | Purpose |
|---|---|
| `--api-base <url>` | Override the API endpoint for this invocation |
| `--auto-start` | Run `vrooli scenario start architecture-cartographer` if the API is unreachable |
| `--json` | Emit machine-readable JSON instead of the human report |
| `--no-color` | Disable ANSI color (also respects the `NO_COLOR` env var) |
| `--color` | Force-enable color (overrides terminal detection) |
| `--help`, `-h` | Show command help |
| `--version`, `-v` | Show the CLI version |

## Built-in commands (auto-provided by `cli-core`)

### `architecture-cartographer status`

Health check. Calls `GET /health` and renders status + dependency
details. The output uses the **operational contract**:
`Status → Triage → Next Steps`.

```bash
architecture-cartographer status
architecture-cartographer status --json
```

### `architecture-cartographer configure <key> <value>`

Persist a setting to the per-user CLI config file (location resolved
per [`configuration.md`](configuration.md#cli-config-file)).

```bash
architecture-cartographer configure api_base http://localhost:15001/api/v1
architecture-cartographer configure token <token>
```

Read values back without an argument:

```bash
architecture-cartographer configure api_base
```

## Scenario commands

These groups and commands are generated from [`cli/manifest.json`](../../cli/manifest.json). The table is kept current by `make cli-docs-check`; after editing the manifest, run `make cli-docs`. Built-in status/configuration commands above are provided by cli-core and are not part of this table.

<!-- BEGIN GENERATED CLI COMMAND TABLE -->
| Command | Purpose | Arguments | Owner |
|---|---|---|---|
| architecture-cartographer domains extract | Derive the domain map for a scenario from the extraction ladder | <scenario> | DomainsService.ExtractDomains |
| architecture-cartographer domains show | Show the derived domain map for a scenario | <scenario> | DomainsService.GetDomainMap |
| architecture-cartographer domains convergence | Report where a scenario's surfaces disagree on the domain set (advisory) | <scenario> | DomainsService.ConvergenceReport |
| architecture-cartographer domains draft | Print a proposed DOMAINS.md inventory from extracted evidence without writing it | <scenario> | DomainsService.DraftDomains |
| architecture-cartographer graph extract | Extract a normalized cross-language graph for a target scenario | <scenario>, --idempotency-key | GraphService.ExtractGraph |
| architecture-cartographer graph retention-preview | Preview reclaimable snapshot storage beyond the retention floor | --keep | GraphService.PreviewSnapshotRetention |
| architecture-cartographer graph retention-apply | Prune snapshots beyond the retention floor and return freed pages to the filesystem | --keep, --confirm | GraphService.ApplySnapshotRetention |
| architecture-cartographer zones show | Show the package-to-zone map for a target scenario | <scenario>, --snapshot-id | GraphService.GetZoneMap |
| architecture-cartographer drift search | Find structural docs-versus-API-source path matches, missing candidates, and undocumented source candidates | <scenario>, <query> | local |
| architecture-cartographer slice show | Show the implementation slice for a target scenario domain | <scenario>, <domain>, --snapshot-id | GraphService.GetSlice |
| architecture-cartographer archetype infer | Infer each domain's archetype from graph signals and report declared-vs-inferred drift | <scenario>, --domain, --snapshot-id | GraphService.InferArchetype |
| architecture-cartographer audit run | Audit a scenario for architectural drift and exit 0 (clean) / 1 (findings ≥ threshold) / 2 (tool error) / 3 (usage error) | <scenario>, --fail-on, --include-types, --exclude-types, --allow-low-authority, --skip-ts | AuditService.Run |
| architecture-cartographer audit run-all | Sweep every discoverable scenario and aggregate the audit reports | --fail-on, --include-types, --exclude-types, --include-scenarios, --exclude-scenarios, --concurrency, --allow-low-authority, --allow-low-authority-scenarios | AuditService.RunAll |
| architecture-cartographer conflicts detect | Run every registered Detector against a scenario's snapshot + manifest, persist, and list the conflicts | <scenario>, --snapshot-id, --idempotency-key | ConflictsService.DetectConflicts |
| architecture-cartographer conflicts list | List persisted conflicts for a scenario, filterable by type | <scenario>, --type, --page-size, --page-token | ConflictsService.ListConflicts |
| architecture-cartographer conflicts show | Show one persisted conflict with evidence and suggested fixes | <id> | ConflictsService.GetConflict |
| architecture-cartographer conflicts validate | Re-run detection against the current resolution state and report cartographer-clean closure | <scenario> | ConflictsService.ValidateConflicts |
| architecture-cartographer conflicts detectors | List the registered Detector plug-ins | — | ConflictsService.ListDetectors |
| architecture-cartographer conflicts resolvers | List the registered Resolver plug-ins | — | ConflictsService.ListResolvers |
| architecture-cartographer signals score | Run every enabled Signal against a file's chunk and show the aggregated verdict | <scenario>, <file> | SignalsService.ScoreChunk |
| architecture-cartographer signals explain | Explain a verdict with the full per-signal evidence breakdown | <scenario>, <file> | SignalsService.ExplainVerdict |
| architecture-cartographer signals list | List registered Signals with default weights and enable/disable state | --scenario | SignalsService.ListSignals |
| architecture-cartographer signals boundaries | Show per-domain coupling/boundary-health scores (advisory) | <scenario> | SignalsService.BoundaryHealth |
| architecture-cartographer analytics events | Page the append-only analytics event log for a scenario | <scenario>, --kind, --since, --page-size, --page-token | AnalyticsService.ListEvents |
| architecture-cartographer analytics stats | Show the analytics roll-up (verdict-success rate suppressed below the N>=5 threshold) | <scenario> | AnalyticsService.GetStats |
| architecture-cartographer analytics placements | List placement-outcome rows for a scenario | <scenario>, --outcome, --page-size, --page-token | AnalyticsService.ListPlacements |
| architecture-cartographer analytics override-record | Record an operator override of a verdict | <scenario>, --chunk-id, --verdict-domain, --chosen-domain, --note, --verdict-event-id, --idempotency-key | AnalyticsService.RecordOverride |
| architecture-cartographer apply plan | Deterministically derive the operation list that would resolve a domain's conflicts (v0.1: read-only, no toolchain) | <scenario>, <domain>, --conflict-id | ApplyService.PlanApply |
| architecture-cartographer apply run | Execute a planned apply. v0.1 always returns a capability-not-available message (execution lands in the apply-execution plan). | <plan_id>, --acknowledge | ApplyService.RunApply |
| architecture-cartographer apply history | List apply runs for a scenario (empty in v0.1) | <scenario>, --domain, --page-size, --page-token | ApplyService.ListApplyHistory |
| architecture-cartographer apply baseline | Show the toolchain build baseline (empty in v0.1; BuildGuard is unwired) | <scenario> | ApplyService.GetBuildBaseline |
| architecture-cartographer apply suppress | Write an in-repo // arch:allow marker sanctioning a finding as intentional | <scenario>, <file>, <id>, --reason, --expires, --line | ApplyService.WriteSuppression |
| architecture-cartographer campaign create | Open a campaign for a scenario and ingest findings from a test-genie audit report | <scenario>, --name, --from-audit | CampaignService.CreateCampaign |
| architecture-cartographer campaign list | List a scenario's campaigns (newest first), or every campaign when --scenario is omitted | --scenario | CampaignService.ListCampaigns |
| architecture-cartographer campaign status | Show a campaign's items and progress rollups | <campaign-id> | CampaignService.GetCampaignStatus |
| architecture-cartographer campaign next | Show the profile-ranked worklist of open items (fast = cheapest path to green; balanced = legacy regressions→cycles→severity; long-term = structural root-causes first) | <campaign-id>, --profile | CampaignService.NextCampaignStep |
| architecture-cartographer campaign resolve | Mark an item resolved with an operator note (the agent fixed it by hand) | <campaign-id>, --stable_id, --note | CampaignService.ResolveItem |
| architecture-cartographer campaign apply | Record an item fix as a status-only transition (auto-execution stays deferred to the apply-execution plan) | <campaign-id>, --stable_id | CampaignService.ApplyItem |
| architecture-cartographer campaign reaudit | Reconcile a fresh audit against the tracked items: absent→validated, present→stay, (re)appeared→regression | <campaign-id>, --from-audit | CampaignService.ReauditCampaign |
| architecture-cartographer campaign close | Close a campaign | <campaign-id> | CampaignService.CloseCampaign |
| architecture-cartographer search query | Search scenario domains by natural-language intent (e.g. "how does authoring work in plan-manager") | <query>, --limit, --mode | SearchService.Search |
| architecture-cartographer search status | Report domain-map search backend availability (ollama/qdrant reachability, indexed count) | — | SearchService.Status |
| architecture-cartographer reindex run | Start a reindex job | --scope, --dry-run, --control-token | SearchControlService.Reindex |
| architecture-cartographer reindex status | Poll a reindex job's progress | <job_id>, --control-token | SearchControlService.ReindexStatus |
| architecture-cartographer reindex cancel | Request cooperative cancellation of an in-flight reindex job | <job_id>, --control-token | SearchControlService.ReindexCancel |
<!-- END GENERATED CLI COMMAND TABLE -->

## Output contracts

Every scenario command should render through one of three human
contracts. Proto-backed commands should use `cliapp.RenderProtoList`
or `cliapp.RenderProtoMutation`: human consumers see the report, while
`--json` consumers receive the proto JSON response shape.

| Contract | Used by | Structure |
|---|---|---|
| **Operational** | `status`, `health`, `audit`, `validate`, `doctor` | Status → Triage → Next Steps |
| **Data Retrieval** | `list`, `get`, `view`, `search` | Summary → Results → Retrieval Hints |
| **Mutation** | `create`, `update`, `delete`, `start`, `stop` | Result → What Changed → Next Command |

For commands that aggregate multiple API calls or produce a
non-proto report, use the `RunContext` render helpers directly
(`ctx.RenderList`, `ctx.RenderMutation`, or the operational report
helpers).

## Adding a new command

For a new domain, scaffold a new group in `cli/manifest.json` and
matching `cli/domains/<domain>/` package per the canonical pattern;
the existing health command group is the simplest live example.

For a command inside an existing domain:

1. If the command needs a new API endpoint (RPC), add it first per
   [`api-endpoints.md`](api-endpoints.md#adding-a-new-endpoint). The
   manifest's coverage test will fail otherwise on the next CLI build.
2. Add a command entry to the matching group in
   [`cli/manifest.json`](../../cli/manifest.json): `name`, optional
   `description`, `positionals` / `flags`, the `binding` (service +
   method), and the `governance` block (`effect`, `run_eligible`,
   `permissions`, optional `requires_confirmation`). The schema in
   `.vrooli/schemas/cli-manifest.schema.json` is authoritative.
3. Implement the handler in `cli/domains/<domain>/handlers.go` (or a
   focused sibling file) with signature
   `func(ctx cliapp.RunContext) error`. Read values with
   `ctx.Flag(...)`, `ctx.BoolFlag(...)`, `ctx.Positional(...)`, and
   `ctx.JSON()`.
4. Add the handler to the bindings map in
   `cli/domains/<domain>/register.go` keyed by `"<Service>.<Method>"`
   so `cliapp.LoadFromManifest` can wire it. Missing handler or
   dead handler both fail at startup.
5. Handler implementation should:
   - Construct generated Connect clients with
     `cliapp.NewConnectHTTPClient(core)` for proto-typed operations.
   - Use generated Connect clients for manifest-bound commands. The
     manifest currently supports Connect-RPC plus a local helper; do not
     add a REST command without an owner-approved transport and runtime path.
   - Render proto-backed responses with `cliapp.RenderProtoList` or
     `cliapp.RenderProtoMutation`.
6. Add endpoint metadata in the API handler module and add a matching
   row to `api/cmd/gen-endpoints/cli_commands_seed.json`. Then run
   `make endpoints`; do not edit [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json)
   by hand.
7. Regenerate and verify the command table with `make cli-docs` and
   `make cli-docs-check`.
8. Add a handler test in
   `cli/domains/<domain>/handlers_test.go` using `clitest.NewTestApp`
   + `clitest.NewAPIServer` + `clitest.CaptureStdout` (see
   [`../internal/TESTING.md`](../internal/TESTING.md)). Driving the
   handler via `cliapp.NewTestRunContextFromArgs` against the manifest's
   schema gives the closest parity with the dispatched path.

## Command structure principles

- **Subcommand groups** (`domains show`, `campaign create`) over flat
  verbs. Discoverability via `--help` is the goal.
- **Positional for required, flags for optional.** Follow the manifest
  schema and generated help for the selected command.
- **One command per API endpoint.** If you find yourself making two
  endpoint calls, the API is missing a use-case.
- **Error messages must be actionable.** "API unreachable" is bad;
  "API unreachable at http://localhost:15001 — try `--auto-start` or
  `vrooli scenario start architecture-cartographer`" is good.

## Cross-references

- [`api-endpoints.md`](api-endpoints.md) — API endpoints these commands mirror
- [`configuration.md`](configuration.md) — env vars and config-file precedence
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for "API unreachable", auth, stale binary
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#inside-the-cli-thin-wrapper-domain-organized) — CLI architecture
