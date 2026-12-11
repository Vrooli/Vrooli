# CLI Commands — React Component Library

Behavioral claims are current only within the specific checks in the register. Other guidance and unverified descriptions below are **design intent**, not claims of current implementation. See the [behavior claim register](../internal/TESTING.md#behavior-claim-register).

Most scenario CLI commands are thin wrappers over one API endpoint. Local
package operations perform their declared offline verification or bounded
conversion before calling the owner API; they do not replace server-side
ownership, revision checks, or persistence.

The CLI binary is built from `cli/`, installed by `make setup` to
`~/.vrooli/bin/react-component-library`, and rebuilt automatically when its
sources change (cli-core's stale-detection rebuilds before any command
that touches the API).

### `workspaces import-interchange <package-directory> --region <id> [--actor <identity>]`

Imports one verified LPBS semantic region or the bounded Device Studio screen
reference into a new RCL workspace:

```bash
react-component-library workspaces import-interchange ./presentation-package \
  --region page/home
```

The importer checks the producer manifest, common packet, and package bytes
before creating the workspace. LPBS imports map one semantic region. Device
Studio imports require `--region screen-content` and `--actor <identity>`;
they show the verified screen source as a reference-only image, retain unknown
rights without a rights assertion, and do not represent a screenshot as an
editable page or shipping-ready material. Other Device Studio image MIME types
are currently refused; PNG and JPEG are supported. The original package must
be retained for native bytes and source semantics. Both adapters create a new
workspace only and do not synchronize source updates or merge receiver edits.
See the [workspace package contract](../contracts/workspace-package-v1.md).

### `workspaces update-lpbs-source <workspace-id> <package-directory> [--apply --actor <identity>]`

Previews a three-way merge of a newer LPBS package against the imported region
baseline and current RCL receiver. Preview is the default and reports conflicts
without saving. Pass `--apply --actor <identity>` to save a conflict-free merge.
The route requires the same LPBS document and exact stable region selector;
same-property edits conflict, while independent source additions and receiver
edits are preserved. Replaying the exact retained packet is a no-op.

### Device Studio native archive commands

`workspaces import-device-archive <package-directory>` verifies the complete
`device-studio.shot-package/v1` and stores the owner-native package in RCL's
immutable archive API. This route creates no Workspace or editable page. A
same-package retry is idempotent; a different package for the same source shot
revision conflicts.

`workspaces get-device-archive <archive-id>` returns owner/source identity,
package, native payload, packet and media hashes, sizes, and UNKNOWN rights.
`workspaces export-device-archive <archive-id> --output <new-zip-path>` fetches
the exact stored ZIP, checks its response digest and every package member, and
refuses to overwrite an existing path. The original package remains suitable
for Device Studio's owner-native import. See the
[workspace package contract](../contracts/workspace-package-v1.md).

For environment-variable precedence and CLI config-file shape, see
[`configuration.md`](configuration.md).

## Global flags (provided by cli-core)

Every command supports the following flags. **Do not reimplement them
in scenario commands.**

| Flag | Purpose |
|---|---|
| `--api-base <url>` | Override the API endpoint for this invocation |
| `--auto-start` | Run `vrooli scenario start react-component-library` if the API is unreachable |
| `--json` | Emit machine-readable JSON instead of the human report |
| `--no-color` | Disable ANSI color (also respects the `NO_COLOR` env var) |
| `--color` | Force-enable color (overrides terminal detection) |
| `--help`, `-h` | Show command help |
| `--version`, `-v` | Show the CLI version |

## Built-in commands (auto-provided by `cli-core`)

### `react-component-library status`

Health check. Calls `GET /health` and renders status + dependency
details. The output uses the **operational contract**:
`Status → Triage → Next Steps`.

```bash
react-component-library status
react-component-library status --json
```

### `react-component-library configure <key> <value>`

Persist a setting to the per-user CLI config file (location resolved
per [`configuration.md`](configuration.md#cli-config-file)).

```bash
react-component-library configure api_base http://localhost:15001/api/v1
react-component-library configure token "<token>"
```

Read values back without an argument:

```bash
react-component-library configure api_base
```

## Scenario commands — `components`

### `catalog build` derivation stages

`catalog build` is the single entry point for derived catalog artifacts. Use
`--list-stages` to inspect the owned stages without changing the tree:

```bash
react-component-library catalog build --list-stages
```

The stages are `sync-exports`, `generate-manifests`, `release-hashes`,
`story-contracts`, and `dependency-locks`. `--check` runs the same sequence in
read-only stale-output mode.

The `components` group is the authoring and registry surface for the
Git-tracked library source tree.

```bash
react-component-library components draft-begin react-component-library:Button --json
react-component-library components manifest-update "<component-id>" --latest-version 1.0.0
react-component-library components index
react-component-library components list --match header --tags layout,navigation
react-component-library components get "<component-id>"
react-component-library components content-set "<component-id>" ./Header.tsx --expected-sha256 "<sha>"
react-component-library components content-delete "<component-id>" --path selectors.json
react-component-library versions list "<component-id>"
react-component-library versions show "<component-id>" 0.1.0
react-component-library components ingest web-console ui/src/components/DrawerShell.tsx drawer-shell --slot ui-pattern
```

`ingest` creates a new asset as a draft only (`<version>-draft.1`, default
`0.1.0`), with no release; the first release is made by `draft-publish`, so it
passes the publish checks and gets a provenance record like any other release.
Re-harvesting an existing asset drafts the next patch unless `--version` names a
newer release. `--slot` must be `ui-primitive`, `ui-pattern` or `layout-nav`;
anything else is refused before files are written.

Use `draft-begin`, edit a temporary copy of its returned draft source path,
and submit it through `content-set`; remove a companion file from the draft with
`content-delete --path <file>` (draft only; it refuses the entry source and
refreshes the derived catalog like a write); abandon the whole draft with
`draft-discard <library-id> [--apply] [--force]` (preview by default; refuses a
draft whose content differs from its release beyond the version stamp unless
forced). `draft-begin` leaves behind legacy
files the version-shape rule rejects unless the version imports them, and gives
a component draft a minimal `usage-contract.json` when its release had none.
`draft-publish` validates and publishes that mutable draft: the draft check, a browser component test of the draft (refusing on any non-passing result), the publish, then a browser component test of the release (see step 5 of
[asset-update-flow.md](../guides/asset-update-flow.md)). The Git-tracked library is the canonical source; SQLite
is the indexed registry and adoption ledger. See the checked edit loop in
[asset-update-flow.md](../guides/asset-update-flow.md).

`sweep [--resume] [--closure] [--component-id <id>] [--no-wait]` runs the five-stage test
pipeline over every live library version as a server-owned job: the command starts (or
joins) it, waits by polling and prints progress, and exits non-zero only for a blocked,
interrupted, cancelled or errored sweep. `sweep-status [<sweep-id>]` reads its progress and
failures; `sweep-cancel <sweep-id>` stops it after the version in flight. See
[asset-update-flow.md](../guides/asset-update-flow.md).

`asset check <catalog-id>` verifies generated catalog projections, runs scoped
gates, and reuses existing component-test evidence. It is read-only, including
when generated output or test evidence is stale; the result names the required
write action. `asset record-check <catalog-id>` refreshes generated catalog
files and records scoped gate evidence. Its appearance gates may start BAS
capture, so use it only when that exact capture route is cleared.

`asset check` judges only what its asset owns. Its generator stage runs the catalog
generator scoped to that asset (manifest, story contract, lock and the asset's own
`package.json` export entries), so another asset's missing export or stale projection
never fails it; the whole-library `catalog build --check` is where those surface.

`asset check` is about one version. `--version <version>` (an open draft is valid) pins
every gate to that version in either profile, so findings on the immutable release
beside a draft never reach its verdict. Without `--version` the edit profile pins the
latest release and the publish profile leaves the gates unpinned. A fixture migration
accepts a draft with `asset check <catalog-id> --version <draft> --json`: the `gates`
stage must pass and carry no `catalog.story_*` finding.

The result names the validation profile, the gate version when pinned, and the
version resolved for the component test and publish preflight when known. An
unpinned gate scope can include other versions of the same asset.
For a successful pinned check, the CLI requires the server to attest the
requested asset, profile, gate version, and resolved component version.

## Scenario commands — `versions`

Version cleanup is deliberately plan-first. Released versions are eligible
only when they are not latest or draft, have no adoption or dependency
references, and satisfy the optional age filter. The ledger row and audit
history remain after retirement; only the version source folder is reclaimed.

```bash
react-component-library versions reap --component-id "react-component-library:Button" --older-than-days 30
react-component-library versions reap --older-than-days 90
react-component-library versions reap --component-id "react-component-library:Button" --older-than-days 14 --plan-hash "<hash-from-dry-run>" --confirm
```

`reap` is read-only by default and returns blocked items plus an exact plan
hash. It applies only when `--confirm` and the matching plan hash are provided.
Draft cleanup remains an internal lifecycle operation; drafts are mutable
work-in-progress and are removed from the manifest rather than retained as
released history.

Materialized version placement uses the same API-owned reference graph as
adoption hooks and indexing. Preview or apply that reconciliation with:

```bash
react-component-library versions reconcile-presence --component-id "react-component-library:Button"
react-component-library versions reconcile-presence --component-id "react-component-library:Button" --apply
```

Without `--apply`, the command only reports the proposed tier moves. Applying
evicts unreachable version bytes into the SQLite file mirror, where
`versions materialize` can restore them. There is no workspace scanner or
filesystem-only deletion mode.

## Scenario commands — `adoptions`

Use `adoptions preflight`, `adoptions link`, and `adoptions obligations` for
current governed adoption operations. Consult each command's `--help` for its
required arguments. Before first adoption, prepare the token ramp with
`adoptions tokens-sync <scenario> --candidate <component-id> --version <released-version>`.
Preflight is read-only and blocks until the selected release's dependency,
style, token, i18n and selector checks pass. If i18n or selector evidence is
missing for the current catalog release, the report prints the exact `catalog
record-gate` command for its asset ID; run it to persist the measurement, then
repeat the exact-version preflight before linking. Older pins need exact-version gate evidence. The former `apply`
and `suggest` command paths are retired.

## Output contracts

### Scoped catalog gates

`react-component-library catalog gates <gate> --asset-id <catalog-id>` runs one
registered gate against one catalog asset without writing catalog evidence or
starting BAS capture. It can reuse a current stored component-test report for
appearance gates; when that report is absent or stale, the result is explicitly
unmeasured. Omit `--asset-id` for the full corpus; do not combine it with
`--all`.

Use `react-component-library catalog record-gate <gate>` when the gate result
should become durable evidence. This is a separate write operation and its
appearance gates can start BAS story capture; clear the exact capture route
before using it. `catalog record-gate --all` runs and records the declared gate
matrix. `--json` includes the evidence row count written by this operation.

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

For a new domain, copy the notes command group first, then replace it
once your real domain is green.

For a command inside an existing domain:

1. If the command needs a new API endpoint, add it first per
   [`api-endpoints.md`](api-endpoints.md#adding-a-new-endpoint).
2. Add the command to `cli/domains/<domain>/register.go`.
3. Implement its handler in `cli/domains/<domain>/handlers.go` or a
   focused sibling file.
4. The handler should:
   - Declare flags and positionals in `cliapp.ArgSchema`; cli-core
     uses the schema for parsing and help output.
   - Implement `RunCtx func(ctx cliapp.RunContext) error`, then read
     values with `ctx.Flag(...)`, `ctx.Positional(...)`, and
     `ctx.JSON()`.
   - Construct generated Connect clients with
     `cliapp.NewConnectHTTPClient(core)` for proto-typed operations.
   - Use `cliapp.UploadFile` only for documented multipart REST
     exceptions.
   - Mark the command with `NeedsAPI: true` so stale-checking,
     token validation, and `--auto-start` preflight all stay
     connected automatically
   - Render proto-backed responses with `cliapp.RenderProtoList` or
     `cliapp.RenderProtoMutation`.
5. Add endpoint metadata in the API handler module and add a matching
   row to `api/cmd/gen-endpoints/cli_commands_seed.json`. Then run
   `make endpoints`; do not edit [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json)
   by hand.
6. Add a row to this document.
7. Add a handler test in
   `cli/domains/<domain>/handlers_test.go` using `clitest.NewTestApp`
   + `clitest.NewAPIServer` + `clitest.CaptureStdout` (see
   [`../internal/TESTING.md`](../internal/TESTING.md)).

## Command structure principles

- **Subcommand groups** (`notes list`, `notes create`) over flat
  verbs (`list-notes`, `create-note`). Discoverability via `--help`
  is the goal.
- **Positional for required, flags for optional.** `notes get <id>`
  not `notes get --id <id>`.
- **One command per API endpoint.** If you find yourself making two
  endpoint calls, the API is missing a use-case.
- **Error messages must be actionable.** "API unreachable" is bad;
  "API unreachable at http://localhost:15001 — try `--auto-start` or
  `vrooli scenario start react-component-library`" is good.

## Catalog graph commands

The catalog group exposes the dependency projection without performing graph
math in the CLI:

- `react-component-library catalog graph <asset-id>` reports direct
  dependencies, closure bands, direct dependents, and blast radius. Add
  `--json` for the generated response.
- `react-component-library catalog graph-reconcile` compares catalog,
  manifest, and TypeScript import edges and reports one typed verdict per
  asset. It never repairs manifests.
- `react-component-library catalog ports <asset-id>` reports unmet port-facet
  capabilities, demanding closure assets, and candidate satisfiers.

## Cross-references

- [`api-endpoints.md`](api-endpoints.md) — API endpoints these commands mirror
- [`configuration.md`](configuration.md) — env vars and config-file precedence
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for "API unreachable", auth, stale binary
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#inside-the-cli-thin-wrapper-domain-organized) — CLI architecture

## Inspect a running page

```bash
react-component-library page inspect react-component-library /coverage --json
react-component-library page inspect react-component-library /
```

`page inspect <scenario> <route>` consumes the shared GCT `ux-capture.v1`
bundle from one BAS browser session. The response includes the bundle id,
outline counts, source attribution, and any available screenshot or component
identity artifact. RCL fetches declared artifacts through BAS's bundle artifact
endpoint and verifies size and SHA-256 against the manifest; `screenshot_url`
is the portable BAS artifact URL, while `screenshot_path` is empty because BAS's
private filesystem path is not accessible to RCL. Use
`--wait-selector` to wait for a visible page state;
without it the capture proceeds after BAS navigation readiness. Each outline
node retains its selected observation fields; `source` reports `resolved`,
`unresolved` with a reason, or `unstamped`. Unstamped nodes are never attributed
from their parent. JSON retains every outline node.

Source resolution calls the same `resolveLibrarySpecifier` used by package
consumers. Exact releases report `exact-release`; major selectors report
`consumer-major-alias` and the selected full version. A major alias describes
current consumer resolution and cannot prove which historical build rendered a
page. Only canonical library IDs drive attribution. `data-rcl-source-slot` preserves the old catalog/source-slot annotation for compatibility and is not an identity alias.
Routes must be concrete and same-origin; there is no unresolved-route fallback.
Page inspection consumes GCT's `ux-capture.v1` scenario bundle: its screenshot,
bounded L2 outline, and L4 component identity artifact. The result counts outline
nodes, not every DOM element. BAS records unavailable or partial lenses as warnings;
an unavailable screenshot or identity lens does not discard the remaining evidence,
but a missing outline fails inspection. A requested wait selector
uses BAS's visible-element wait, bounded to ten seconds and to the local scenario
origin. These behaviors are exercised by `api/internal/pageinspect/service_test.go`.

RCL visual preview jobs use `git-control-tower ux-capture` for both viewport
matrices and released-version story previews. The scripts verify the selected
artifact against its bundle size and digest, copy the PNG into the RCL output,
and retain the BAS bundle as the source evidence under BAS's private capture
retention policy.

## Application page stories

Place `<PageName>.story.json` beside its TSX source. Use `kind: page`, a concrete root `route`, and optional concrete per-story route overrides for aliases/detail URLs. Run `components test page:<PageName> --version workspace --json`. Explicit `apiState` fixtures match method plus exact path before the app mounts; undeclared POST/mutation calls return unavailable rather than reaching production. Source changes invalidate workspace evidence. Enforcing checks: `api/internal/components/page_stories_test.go`, `api/internal/componenttests/bas_executor_test.go`, and `ui/src/page-stories.test.tsx`.
