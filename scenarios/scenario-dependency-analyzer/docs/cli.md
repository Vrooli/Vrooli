# Scenario Dependency Analyzer - CLI Reference

Complete command-line interface reference for analyzing and visualizing scenario dependencies within Vrooli.

## Table of Contents
- [Installation](#installation)
- [Quick Start](#quick-start)
- [Commands](#commands)
  - [analyze](#analyze)
  - [scan](#scan)
  - [dag](#dag)
  - [graph](#graph)
  - [cycles](#cycles)
  - [impact](#impact)
  - [propose](#propose)
  - [optimize](#optimize)
  - [list](#list)
  - [deployment](#deployment)
  - [health](#health)
  - [deps approved](#deps-approved)
  - [status](#status)
- [Examples](#examples)
- [Output Formats](#output-formats)
- [Integration](#integration)

---

## Installation

The CLI is automatically installed when you set up the scenario:

```bash
cd scenarios/scenario-dependency-analyzer
vrooli scenario setup scenario-dependency-analyzer
```

The `scenario-dependency-analyzer` command will be available at:
`~/.vrooli/bin/scenario-dependency-analyzer`

Verify installation:
```bash
scenario-dependency-analyzer --version
```

---

## Quick Start

```bash
# Check service status
scenario-dependency-analyzer status

# Analyze a scenario's dependencies
scenario-dependency-analyzer analyze swarm-manager

# Scan and detect dependencies from code
scenario-dependency-analyzer scan swarm-manager

# Export recursive dependency DAG

Use `--include-program-bindings` to add program-to-scenario evidence to the
export. The default remains manifest-only. Live library evidence is marked
`source: "program-binding"`; when program-runtime is unavailable, checked-in
program contracts are marked `source: "program-binding-file"`. These edges are
also exposed as `program_binding_peers` in bundle skeletons so existing peer
consumers remain unchanged until they opt in.

```bash
scenario-dependency-analyzer dag export browser-automation-studio --include-program-bindings --json
```
scenario-dependency-analyzer dag export swarm-manager --recursive

# Generate dependency graph
scenario-dependency-analyzer graph combined --format json

# Generate the actual import-evidence interface graph
scenario-dependency-analyzer graph actual --json

# Report declared-vs-actual drift
scenario-dependency-analyzer drift swarm-manager --json

# Validate dependency health through the Test Genie producer contract
scenario-dependency-analyzer health swarm-manager --json

# Search approved dependency governance memory
scenario-dependency-analyzer deps approved search "React graph library" --json

# Check deployment readiness
scenario-dependency-analyzer deployment swarm-manager

# Compatibility view of the control-plane supervision set
scenario-dependency-analyzer core-set --json
```

The `core-set` verb is retained for Scenario Dependency Analyzer consumers. It
uses the same database-free service as `vrooli supervision-set`; it does not
own a separate seed or dependency list. New platform consumers should prefer
`vrooli supervision-set --json` or the in-process supervision service.

---

## Commands

### analyze

Analyze dependencies for a specific scenario or all scenarios.

**Usage:**
```bash
scenario-dependency-analyzer analyze <scenario> [OPTIONS]
```

**Arguments:**
- `scenario` - Scenario name (or "all" for system-wide analysis)

**Options:**
- `--transitive` - Include transitive dependencies
- `--json` - Output in JSON format
- `--output <format>` - Alias for format selection (supports: json)
- `--verbose` - Show detailed analysis

**Examples:**
```bash
# Analyze a single scenario
scenario-dependency-analyzer analyze swarm-manager

# Analyze with transitive dependencies
scenario-dependency-analyzer analyze api-manager --transitive

# Analyze all scenarios with JSON output
scenario-dependency-analyzer analyze all --json

# Verbose analysis
scenario-dependency-analyzer analyze chart-generator --verbose
```

**Output:**
```
🔍 Analyzing dependencies for: swarm-manager
✅ Analysis complete

📊 Dependency Summary:
   Resources: 5
   Scenarios: 3
   Shared Workflows: 0
```

---

### deps declare-resource

Declare one optional resource dependency after confirming that its resource
manifest exists. The command is local, previews by default, and requires the
preview digest to apply. It preserves unrelated service manifest bytes. The
default `startup_policy=ignore` keeps opt-in resources stopped; use
`try_start` only when the consumer should request startup.

```bash
scenario-dependency-analyzer deps declare-resource --scenario <consumer> --resource <slug> --description '<purpose>' --degraded-behavior '<fallback>' --startup-policy ignore --json
# Repeat with --apply --expected-sha256 <before_sha256> to apply.
```

### deps update-resource

Update selected fields among `description`, `degraded_behavior`, and
`startup_policy` on an existing optional resource dependency (`required: false`). Both supported
startup policies, `ignore` and `try_start`, are allowed. Preview is the default;
apply requires the exact consumer manifest digest from preview. Unknown fields
and unrelated manifest bytes are retained. The command refuses absent
dependencies, duplicate keys, structural mismatches, malformed files, symlinked
scenario/resource paths, and stale preview digests. `declare-resource` remains
insert-only.

```bash
scenario-dependency-analyzer deps update-resource --scenario <consumer> --resource <slug> --startup-policy ignore --json
# Repeat the same flags with --apply --expected-sha256 <before_sha256>.
```

### deps declare-runtime

Declare one explicitly selected optional runtime-only scenario dependency whose
source must never be started by the consumer. This local SDA-owned operation
needs no API or lifecycle activation. It is not inference: both scenario
manifests must exist, and the operator supplies the description, runtime-only
rationale and degraded behavior. It fixes `required: false`, `runtime_only: true`
and `startup_policy: ignore`; it does not grant access or contact the source.
When the consumer already has a `dependencies` object but no `scenarios` member,
the command creates that member through its normal preview and digest-guarded
apply flow while preserving the existing resource declarations.

```bash
scenario-dependency-analyzer deps declare-runtime --scenario <consumer> --dependency <source> --description '<purpose>' --rationale '<runtime boundary>' --degraded-behavior '<unavailable behavior>' --json
# Repeat the same flags with --apply --expected-sha256 <before_sha256>.
```

Preview is the default. Apply requires the exact consumer manifest digest from
preview, preserves unrelated fields and rejects conflicting existing entries,
symlinked scenario paths and duplicate keys in the declaration path. Repeating
an identical declaration is a no-op. It does not replace the import detector or
modify approved third-party dependency records. Use scan for inferred edges;
use this declaration for explicit optional runtime contracts that must not start
the source. Editing or removing an existing different contract is not supported.

### deps update-runtime

Update only `description`, `runtime_only_rationale` and `degraded_behavior` on an
existing declaration that is already exactly `type: scenario`, enabled,
`required: false`, `runtime_only: true`, and `startup_policy: ignore`. Preview is
the default; apply requires the exact consumer manifest digest from that preview.
The command preserves unknown dependency fields and unrelated manifest bytes.
It refuses missing dependencies, duplicate keys, malformed or symlinked paths,
structural mismatches, and stale preview digests. `declare-runtime` remains
insert-only and continues to refuse overwriting an existing different contract.

```bash
scenario-dependency-analyzer deps update-runtime --scenario <consumer> --dependency <source> --description '<purpose>' --rationale '<runtime boundary>' --degraded-behavior '<unavailable behavior>' --json
# Repeat the same flags with --apply --expected-sha256 <before_sha256>.
```

---

### scan

Run dependency scan and optionally apply detected dependencies to service.json.

**Usage:**
```bash
scenario-dependency-analyzer scan <scenario> [OPTIONS]
```

**Arguments:**
- `scenario` - Scenario name to scan

**Options:**
- `--apply` - Apply inferred resources and scenarios
- `--apply-resources` - Apply only inferred resources
- `--apply-scenarios` - Apply only inferred scenarios
- `--only-scenarios <names>` - Restrict `--apply-scenarios` to the listed comma-separated, exact detected scenario names. Cannot be combined with resource application. Missing or undetected names are not invented.
- `--json` - Raw JSON output

**Examples:**
```bash
# Scan without applying changes
scenario-dependency-analyzer scan swarm-manager

# Scan and apply all detected dependencies
scenario-dependency-analyzer scan api-tools --apply

# Scan and apply only resources
scenario-dependency-analyzer scan chart-gen --apply-resources

# Apply only one detected scenario edge, leaving other detected peers untouched
scenario-dependency-analyzer scan program-runtime --apply-scenarios --only-scenarios web-console

# Get JSON output
scenario-dependency-analyzer scan my-scenario --json
```

**Output:**
```
🛰️  Scanning scenario: swarm-manager
✅ Scan complete
  Applied changes: true
  Resources added: 2
  Scenarios added: 1
  Tip: run 'git diff scenarios/swarm-manager/.vrooli/service.json' to review
```

---

### dag

Export recursive dependency DAG (Directed Acyclic Graph) for deployment orchestration.

**Usage:**
```bash
scenario-dependency-analyzer dag export <scenario> [OPTIONS]
```

**Subcommands:**
- `export` - Export recursive dependency DAG

**Arguments:**
- `scenario` - Scenario name

**Options:**
- `--recursive` - Include full recursive tree (default: true)
- `--no-recursive` - Only top-level dependencies
- `--json` - Output raw JSON
- `--output <file>` - Save to file

**Examples:**
```bash
# Export full recursive DAG
scenario-dependency-analyzer dag export swarm-manager

# Export only top-level dependencies
scenario-dependency-analyzer dag export api-manager --no-recursive

# Save to file
scenario-dependency-analyzer dag export my-app --output deps.json

# Verbose JSON output
scenario-dependency-analyzer dag export chart-gen --json
```

**Output:**
```
📊 Exporting DAG for: swarm-manager (recursive=true)
✅ DAG exported

Dependency Tree:
  - resource: postgres (2 children)
  - resource: ollama
  - scenario: data-tools (3 children)
  - scenario: browser-automation-studio

⚠️  Metadata Gaps Detected:
  • Add deployment.tiers metadata to data-tools
  • Add deployment.dependencies metadata to postgres
```

---

### graph

Generate dependency graph visualization in various formats.

**Usage:**
```bash
scenario-dependency-analyzer graph [type] [OPTIONS]
```

**Arguments:**
- `type` - Graph type: resource, scenario, or combined (default: combined)

**Options:**
- `--type <type>` - Alternative way to specify graph type
- `--format <format>` - Output format: json, dot, mermaid (default: json)
- `--output <file>` - Save output to file
- `--json` - Force JSON output
- `--actual` - Legacy flag for the Connect-backed actual interface graph; prefer `graph actual --json` for new automation

**Examples:**
```bash
# Generate combined graph (default)
scenario-dependency-analyzer graph

# Generate resource-only graph
scenario-dependency-analyzer graph resource

# Export to DOT format for Graphviz
scenario-dependency-analyzer graph combined --format dot --output deps.dot

# Generate Mermaid diagram
scenario-dependency-analyzer graph scenario --format mermaid

# Save JSON to file
scenario-dependency-analyzer graph --type combined --output graph.json

# Rank scenario centrality for swarm-manager scheduling inputs
scenario-dependency-analyzer graph centrality

# Read one scenario's centrality as JSON
scenario-dependency-analyzer graph centrality --scenario test-genie --json
```

**Output (DOT format):**
```dot
digraph Dependencies {
  rankdir=LR;
  node [shape=box];
  postgres [label="postgres"];
  swarm-manager [label="swarm-manager"];
  swarm-manager -> postgres [label="requires"];
}
```

**Visualize DOT:**
```bash
# Generate PNG from DOT file
dot -Tpng deps.dot -o graph.png

# View in browser (macOS)
dot -Tsvg deps.dot | open -f -a Safari
```

**Centrality output:**
`graph centrality` reports each scenario's direct and transitive reverse
dependency counts, required-edge weighted score, and distance to the nearest
core seed. Swarm Manager consumes this as one input to derived scenario
importance.

**Actual graph output:**
`graph actual --json` reports nodes, evidence-tagged scenario edges, transport world, and stability metadata. It is backed by `DescribeInterfaceGraph` and is the preferred machine interface for future planners.

---

### drift

Report declared-vs-actual scenario dependency drift.

**Usage:**
```bash
scenario-dependency-analyzer drift [scenario] [OPTIONS]
```

**Arguments:**
- `scenario` - Optional scenario filter; omit for fleet-wide drift

**Options:**
- `--json` - Emit machine-readable findings

**Semantics:**
- `undeclared_but_used` is a warning because import evidence proves an actual scenario edge.
- `declared_without_import_evidence` is informational because runtime URL discovery and CLI shell-out usage are not yet represented in upstream AST facts.

---

### cycles

Detect circular dependencies in the dependency graph.

**Usage:**
```bash
scenario-dependency-analyzer cycles [OPTIONS]
```

**Options:**
- `--type <type>` - Graph type: resource, scenario, combined (default: combined)
- `--json` - Output in JSON format

**Examples:**
```bash
# Check for cycles in combined graph
scenario-dependency-analyzer cycles

# Check scenario dependencies only
scenario-dependency-analyzer cycles --type scenario

# Get JSON report
scenario-dependency-analyzer cycles --json
```

**Output (no cycles):**
```
🔍 Detecting circular dependencies in combined graph...
✅ No circular dependencies detected in graph
```

**Output (cycles found):**
```
🔍 Detecting circular dependencies in combined graph...
🔴 2 circular dependencies detected in dependency graph

Detected Cycles:
  • Circular dependency: scenario-a → scenario-b → scenario-a
    Type: scenario_cycle | Length: 2 hops
  • Circular dependency: resource-x → resource-y → resource-x
    Type: resource_cycle | Length: 2 hops | ⚠️  ALL REQUIRED

Affected Dependencies:
  - scenario-a
  - scenario-b
  - resource-x
  - resource-y
```

---

### impact

Analyze the impact of removing a dependency from the system.

**Usage:**
```bash
scenario-dependency-analyzer impact <dependency> [OPTIONS]
```

**Arguments:**
- `dependency` - Dependency name (resource or scenario)

**Options:**
- `--json` - Raw JSON output

**Examples:**
```bash
# Analyze impact of removing postgres
scenario-dependency-analyzer impact postgres

# Analyze scenario dependency impact
scenario-dependency-analyzer impact swarm-manager --json
```

**Output:**
```
🔍 Analyzing impact of removing: postgres
🔴 CRITICAL IMPACT

Removing postgres would break 12 scenarios and affect 25 indirect dependents.

Direct Dependents:
  - swarm-manager (REQUIRED)
    Purpose: Store dependency metadata and analysis results
  - api-manager (REQUIRED)
    Purpose: Main data storage for API configurations

Indirect Dependents (15):
  - chart-generator
  - data-tools
  - browser-automation-studio
  ...

Recommendations:
  • Consider migration plan to alternative database
  • Update 12 scenarios to use alternative storage
  • Test all affected scenarios before removal
```

---

### propose

Analyze dependencies for a proposed scenario before building it.

**Usage:**
```bash
scenario-dependency-analyzer propose [OPTIONS]
```

**Options:**
- `--name <name>` - Proposed scenario name (required)
- `--description <desc>` - Scenario description
- `--requirements <list>` - Comma-separated requirements (required)
- `--similar <scenarios>` - Similar existing scenarios
- `--json` - Output in JSON format

**Examples:**
```bash
# Propose a new AI chatbot scenario
scenario-dependency-analyzer propose \
  --name "ai-chatbot" \
  --requirements "nlp,database,api" \
  --description "AI-powered chat assistant"

# Propose with similar scenarios
scenario-dependency-analyzer propose \
  --name "task-scheduler" \
  --requirements "cron,database" \
  --similar "swarm-manager,system-monitor"

# Get JSON output
scenario-dependency-analyzer propose \
  --name "test-scenario" \
  --requirements "postgres" \
  --json
```

**Output:**
```
🔮 Analyzing proposed scenario: ai-chatbot
✅ Analysis complete

📋 Recommended Dependencies:
Resources:
  - ollama
  - postgres
  - redis

Related Scenarios:
  - swarm-manager
  - api-manager
```

---

### optimize

Get optimization recommendations for reducing dependencies or improving deployment.

**Usage:**
```bash
scenario-dependency-analyzer optimize [scenario] [OPTIONS]
```

**Arguments:**
- `scenario` - Scenario to optimize (or "all" for system-wide)

**Options:**
- `--type <type>` - Optimization type: resource, deployment, cost, all
- `--apply` - Apply safe optimizations automatically
- `--json` - Output in JSON format

**Examples:**
```bash
# Get optimization recommendations
scenario-dependency-analyzer optimize swarm-manager

# Optimize all scenarios
scenario-dependency-analyzer optimize all --type resource

# Apply safe optimizations
scenario-dependency-analyzer optimize --apply

# Get JSON report
scenario-dependency-analyzer optimize chart-gen --json
```

**Output:**
```
🔧 Getting optimization recommendations for: swarm-manager

Scenario: swarm-manager
  Recommendations: 3
  High priority: 1
    - [resource_swap] Consider lightweight AI alternative
      Description: Replace ollama with openrouter for lower resource usage
      Confidence: 0.85
      Suggested action: review
    - [dependency_reduction] Remove unused resource
      Description: redis is declared but never used in code
      Confidence: 0.92
      Suggested action: remove
```

---

### list

Query dependencies for a specific scenario through the supported CLI.

**Usage:**
```bash
scenario-dependency-analyzer dependencies <scenario> [OPTIONS]
```

**Arguments:**
- `scenario` - Scenario name

**Options:**
- `--type <type>` - Filter by type: resources, scenarios, workflows
- `--json` - Output in JSON format

**Examples:**
```bash
# List all dependencies
scenario-dependency-analyzer dependencies swarm-manager

# Query another scenario through the supported CLI (no manual API port lookup)
scenario-dependency-analyzer dependencies deployment-manager --json

# List only resources
scenario-dependency-analyzer dependencies api-manager --type resources

# Get JSON output
scenario-dependency-analyzer dependencies chart-gen --json
```

The `--type` filter is applied by the API and accepts only `resources`, `scenarios`,
or `workflows`. The unfiltered command returns all three groups.

**Output:**
```
📋 Fetching dependencies for: swarm-manager
✅ Dependencies for swarm-manager:

resource:
  - postgres (required)
  - ollama (required)
  - qdrant
  - redis

scenario:
  - data-tools (required)
  - browser-automation-studio
```

---

### deployment

Show deployment readiness, tier fitness, and bundle metadata for a scenario.

**Usage:**
```bash
scenario-dependency-analyzer deployment <scenario> [OPTIONS]
```

**Arguments:**
- `scenario` - Scenario name

**Options:**
- `--json` - Raw JSON output

**Examples:**
```bash
# Check deployment readiness
scenario-dependency-analyzer deployment swarm-manager

# Get JSON report
scenario-dependency-analyzer deployment api-tools --json
```

**Output:**
```
🛰️  Loading deployment report for: swarm-manager
Scenario: swarm-manager
Generated: 2025-11-22T17:30:00Z

Tier readiness:
  - desktop: fitness 85%, dependencies: 5, blockers: none
  - server: fitness 95%, dependencies: 5, blockers: none
  - mobile: fitness 45%, dependencies: 5, blockers: ollama, postgres
  - saas: fitness 60%, dependencies: 5, blockers: local-file-access

Bundle dependencies:
  - resource :: postgres (tiers: desktop, server, saas)
  - resource :: ollama (tiers: desktop, server)
  - resource :: qdrant (tiers: desktop, server, saas)
  - scenario :: data-tools (tiers: desktop, server, saas, mobile)

Bundle files:
  - binary: api/swarm-manager-api (present)
  - config: .vrooli/service.json (present)
  - schema: api/internal/<domain>/schema.sql (present)
```

---

### health

Validate dependency health for one scenario through SDA's producer contract.
This is the public surface Test Genie will consume for its dependencies phase.
The current response includes Code Facts-backed surfaces, dependency readiness,
runtime dependency status for required resources/scenarios, approved dependency
governance, pnpm release-age policy validation, graph drift, and a stable
security-health dependency-index availability section.

**Usage:**
```bash
scenario-dependency-analyzer health <scenario> [OPTIONS]
```

**Arguments:**
- `scenario` - Scenario name

**Options:**
- `--json` - Output raw JSON
- `--use-cache` - Allow cached upstream facts (default: true)

**Examples:**
```bash
# Human-readable dependency health summary
scenario-dependency-analyzer health swarm-manager

# Get machine-readable producer output
scenario-dependency-analyzer health swarm-manager --json
```

**Output:**
```
Scenario: swarm-manager
Passed: false
Findings: 0
Degraded integrations: 0

Dependency Health Sections
pass: Code Facts surfaces - 3 Code Facts surface(s) discovered.
pass: Dependency readiness - Host commands, runtimes, modules, and packages passed readiness checks (6 command probe(s)).
pass: Runtime dependencies - 2 required resource(s), 1 required scenario dependency(ies) checked.
not_configured: Approved dependency governance - Approved dependency registry is present but has no records yet; observed dependencies are reported as needs-review guidance, not allowlist failures.
pass: Package release-age policy - 1 pnpm-managed dependency surface(s) checked for minimumReleaseAge >= 10080 minutes.
pass: Security Health dependency index - Security Health dependency index available=true ready=true indexed=47867 vulnerable=1041.
pass: Dependency graph drift - Declared scenario dependencies match import evidence.
```

Release-age policy uses pnpm's `minimumReleaseAge` setting. Vrooli's default is
10080 minutes. `minimumReleaseAgeExclude` entries are allowed only when the
exception is recorded in `.vrooli/dependencies/approved-dependencies.json` with
rationale and review expiry.

The `security-index` section calls `security-health deps status --json` to
report dependency-index availability and freshness. It may include aggregate
index counts, but it does not emit vulnerable-package findings into dependency
health. Vulnerability scanning and security-phase gating remain owned by
Security Health; SDA governance commands consume Security Health vulnerability
evidence only for approval, denial, and remediation decisions.

Dependency freshness belongs to SDA. `vrooli hygiene` may aggregate and render
dependency freshness, but root hygiene must call an SDA-owned provider instead
of reimplementing package topology, touched-file selection, or Go module drift
checks.

Per-scenario freshness uses Code Facts-discovered dependency surfaces and falls
back to conventional `api`, `cli`, and `ui` roots only when Code Facts is
unavailable. Fleet/touched freshness should use the same health findings after
mapping git-touched files to in-repo package/module roots and impacted scenario
surfaces. Root `go.mod` and `go.sum` changes affect all applicable Go surfaces.

Readiness findings stay on stable maturity rules: Go module presence, local
replace resolution, tidy drift, optional build freshness, Node package metadata,
lockfiles, and install state map to `package_readiness`; discovery and
classification failures map to `surface_inventory`. Any new emitted rule ID
must be registered in `.vrooli/maturity.json` before it is used.

Fixes use preview/apply semantics. The deterministic Go fix
(`dependency.go.tidy`, `dependency.gomod.replace.missing`) is Go module
convergence through `deps reconcile`, which records new requirements only
through the dependency gate. Ambiguous mappings, unsupported ecosystems, and
optional build failures stay advisory until a typed fixer owns them.

---

### freshness

Report fleet/touched package freshness for Go scenario surfaces. This is the
SDA-owned provider surface that root `vrooli hygiene` aggregates for dependency
freshness; root hygiene must not maintain its own shared-package trigger list.

**Usage:**
```bash
scenario-dependency-analyzer freshness [--touched|--all] [OPTIONS]
```

**Options:**
- `--touched` - Check only surfaces impacted by changed in-repo modules (default)
- `--all` - Check every discovered Go scenario surface
- `--module <path>` - Check one Go module by repository-relative path or module path
- `--build` - Run `go build ./...` after tidy checks
- `--concurrency <n>` - Maximum package surfaces to check concurrently (default: `8`)
- `--repo-root <path>` - Repository root (defaults to `git rev-parse --show-toplevel`)
- `--json` - Output raw JSON

**Examples:**
```bash
# Machine-readable touched-surface report for hygiene aggregation
scenario-dependency-analyzer freshness --touched --json

# Repair: freshness is read-only; repairs go through deps reconcile
scenario-dependency-analyzer deps reconcile --all-modules --apply
```

The report includes the selected mode, git-touched files, checked scenario
surfaces, stale/error counts, diff paths, fixability labels, and next actions.
Freshness never writes. Stale tidy drift is automatic and its next action is
the governed `deps reconcile --scenario <name> --apply` (one stale scenario) or
`deps reconcile --all-modules --apply`. Errored surfaces caused by missing
in-repo replaces are guided and point to `deps reconcile --all --json` for
preview before apply. Touched mode maps
changed files to in-repo Go module roots and then to scenario surfaces requiring
those modules; root `go.mod` and `go.sum` changes fan out to all Go surfaces.
An ambiguous module owner is reported as an error for that surface while the
remaining selected surfaces are still checked. Select a unique repository path
with `--module <path-to-go.mod>` to inspect one owner; a module selector that
names an ambiguous module path refuses instead of reporting.
Go modules under any `docs/` directory are retained documentation/evidence,
not active build surfaces, and are excluded from discovery.

To remove one known requirement from the repository root without a topology
scan or lockfile rewrite, use `deps remove --scenario vrooli --surface
control-plane --ecosystem go --module <module-path>`. Review the dry-run output,
then apply with `--apply --expected-sha256 <before-sha256>`; the command edits
only that exact root requirement and leaves `go.sum` unchanged.

---

### deps install

The sanctioned way to add or change a third-party dependency. It previews by
default; `--apply` performs the install. Both run the same governance and disk
admission, so a preview that says `approved` is an install that can run.

**Usage:**
```text
scenario-dependency-analyzer deps install <ecosystem>/<package>[@version] (--scenario <name> --surface <surface> | --workspace <absolute-path>) [--version <v>] [--exact] [--dev] [--apply] [--json]
```

Ecosystems are `npm`, `go`, `pip` and `cargo`; `js`, `javascript`, `golang`,
`python` and `rust` are accepted. Surfaces are `ui`, `api`, `cli`, `agent`,
`playwright-driver`, `resource`, `host-tool`, `tools/<package>`,
`platforms/<package>`, `template/<id>` and `control-plane` (Go, scenario `vrooli`).

| Request | Spelling |
|---|---|
| Registry release | `npm/react@18.3.1`, `go/gopkg.in/yaml.v3@v3.0.1` (Go needs an exact version) |
| Shared package under `packages/` (pnpm) | `npm/@vrooli/file-viewer --version file:../../../packages/file-viewer` |
| Tarball URL (pnpm, npm) | `npm/xlsx --version https://cdn.sheetjs.com/xlsx-0.20.3/xlsx-0.20.3.tgz` |
| Shared package as the target | `--scenario <any scenario> --surface tools/<package>` |

`--exact` pins the version in the manifest. A `file:` path and a plain https
tarball URL are exact by construction, so `--exact` is accepted and optional for
them. A tarball URL must have no credentials, query or fragment and end in `.tgz`
or `.tar.gz`; the lockfile records its sha512 integrity, and a preview shows the
URL and integrity that identify the artifact.

What a JavaScript install does: pnpm or npm resolves the change in a staging
copy of `package.json`, the lockfile and the workspace policy; admission sizes the
locked packages that `node_modules` lacks; apply publishes the staged files and
links `node_modules` from the frozen lock, restoring the previous files if that
fails. A surface whose `node_modules` was linked against a different pnpm store
gets its manifest and lockfile updated and `node_modules` left for
`vrooli scenario setup <scenario>`; the response is `source_updated`, not
`installed`.

When a requested `file:` package is already declared at the same specifier but
its exported source files differ from the installed projection, the preview
reports a forced frozen-lockfile relink and sizes that local package. Apply
reports `installed` only after the package export map and every declared export
file resolve from the scenario's installed projection.

`--lock-only` (with `--apply`) does the same on purpose: it publishes `package.json` and
the lockfile without linking `node_modules`, downloading nothing and writing no package
store, so the apply is a small metadata disk write rather than an install-sized one. It
applies to JavaScript surfaces; a Go install of first-party or already cached modules
is admitted the same way without a flag.

`--version override:<v>` pins a transitive package through `pnpm.overrides`. The
override is applied to the staged `package.json` before resolving, so the preview lists
the lockfile versions that enter and leave and apply publishes the manifest and its
lockfile together. By default the override is package-wide. `--override-selector <s>`
sets one exact pnpm selector instead (`brace-expansion@1`, `minimatch@3>brace-expansion`);
its last segment must name the package, and only that entry changes. Governance is
decided on the package, so the same record, scenario exceptions and range apply.

Refusals say what to run next:

| Verdict | Meaning | Next step |
|---|---|---|
| `unrecorded` | No governance record | `deps approved approve-observed` if the fleet already uses it, otherwise `deps approved approve <eco>/<pkg> --range … --rationale … --apply` |
| `first_party` | Not a refusal: the repository layout proves a `packages/*` workspace package (`file:` link to a package of that name, or a Go package in a module under `packages/`), so no record is needed | Nothing; an applied install adds one line to `.vrooli/dependencies/first-party-installs.jsonl`, and a recorded denial still blocks |
| `out_of_range`, `surface_not_allowed`, `denied` | Governance refused it | The message names the widening or replacement |
| `disk_admission_denied` | The install cannot be admitted | The message names the cause (unresolvable version, unsized source, missing capacity broker); nothing was changed |

`--help` for any `deps` command lists its flags; global `--dry-run` is not used
because every `deps` command already previews unless `--apply` is given.

#### Updating locked JavaScript packages

`deps update npm/<package>... --scenario <name> --surface <surface>` moves packages
that are already in a surface's lockfile, direct or transitive, to the newest version
their declared ranges allow. It exists for a fix a range already admits: express
4.22.1 depends on `body-parser ~1.20.3`, so a patched 1.20.9 is in range and only the
lockfile predates it. It changes the lockfile only, never a manifest range, so it adds
no dependency and needs no governance approval and no pnpm override. The preview lists
each locked version that leaves and enters; a lockfile that would not change is
reported as `current`. `--apply` publishes the lockfile and relinks `node_modules` with
the same store, admission and rollback as an install.

```text
scenario-dependency-analyzer deps update npm/body-parser npm/proxy-addr --scenario notification-hub --surface ui
scenario-dependency-analyzer deps update npm/body-parser npm/proxy-addr --scenario notification-hub --surface ui --apply
```

Direct and transitive names in one request are updated in order inside one staged
resolution: the direct names first, then the transitive ones as a second package-manager
command (pnpm would otherwise update the direct names only and leave the transitive ones
"unchanged"). The preview's command shows both, joined by `; then`.

`--lock-only` (with `--apply`) publishes the lockfile alone. Without it an apply also
links `node_modules` from the frozen lock, which downloads the entering packages into
the pnpm store and is admitted as an ordinary disk job under the install-sized floor.
With it nothing is downloaded and no store is written, so the write is kilobytes: it is
admitted as a metadata disk job, a running consumer is untouched, and its next governed
setup links the new lock. A surface whose `node_modules` is linked against a different
pnpm store (so the link is skipped anyway) is admitted the same way.

`--advisory <GHSA|CVE>[,<GHSA|CVE>...]` selects the packages by security advisory instead of by name:
the analyzer asks Security Health which packages the advisory exposes on that
scenario's surface (an id or any alias matches) and updates exactly those. The
response says what was selected. An advisory with no exposure on the surface is
`not_affected`, a clean no-op; a selected package whose declared range admits no
fix reports `current`. Several comma-separated advisories update the union of their
packages in one resolution. `--advisory all` selects every package Security Health
reports as exposed on the surface. Naming packages and `--advisory` together is refused.

Whatever the selection, the response judges the result against the advisories Security
Health reports for the selected packages: each locked version that still sits inside an
advisory is a note `exposed: <name>@<version> to <GHSA ids> (fixed in <versions>)`. That
is how a caller sees what the declared ranges could not fix (the fix needs another
release line) without keeping its own table of fixed versions.

```text
scenario-dependency-analyzer deps update --advisory GHSA-27r3-jxmh-p828 --scenario notification-hub --surface ui
```

For many scenarios use the governed program, which previews each scenario, applies
with `apply=true`, re-previews to prove the lock converged and reports which packages
stay inside an advisory:

```text
program-runtime library run scenario-dependency-analyzer.advisory-lockfile-refresh --input 'scenarios=notes notification-hub' --input parents=express
```

The envelope has one `[scenario, status, detail]` row per scenario and a count per
status. Pass `--input apply=true` only after reading the preview of the same inputs.

#### Removing JavaScript dependencies

`deps remove npm/<package> [npm/<package>...] --scenario <name> --surface <surface>`
takes direct dependencies off a pnpm or npm surface; one request removes any
number of them with a single resolution. Each name must be declared in
`dependencies`, `devDependencies` or `optionalDependencies`; a transitive package
goes away when the package that needs it does, and a name with a version is
refused. The preview runs the same staged resolution as an install and reports
how many locked packages leave the closure and which ones. `--apply` publishes the
staged `package.json` and lockfile and relinks `node_modules` from the frozen
lock with the lifecycle's store, restoring the previous files if that fails. A
removal needs no governance verdict; it shares the install's disk admission and
`source_updated` outcome for surfaces whose `node_modules` belongs to another store.

---

### deps reconcile

Converge Go modules on their import closure. Each selected module's `go.mod`
and `go.sum` are computed on a scratch copy with `go mod tidy -modfile`. Local
replaces end up exactly matching the in-repo modules the tidied `go.mod`
requires: missing ones are added, dead ones dropped. `go.sum` is put in
canonical order. A module with Go packages under an unfenced documentation
`docs/` tree is refused (docs-evidence convention). Requirements that a
module would newly record pass the dependency gate. Indirect requirements are
refused only by a recorded denial or a version outside a recorded approval
range. Direct requirements pass the same gate as `deps install`. A refused module is left untouched, and the refusal names
the `deps approved …` command that unblocks it. The policy lives in
[Go module convergence](../../../docs/package-governance.md#go-module-convergence).

**Usage:**
```bash
scenario-dependency-analyzer deps reconcile (--scenario <name> | --module <dir> | --all | --all-modules) [--surface api|cli|ui] [--apply | --check] [--json]
```

**Options:**
- `--scenario <name>` - Every Go module in one scenario, including root and runtime modules
- `--module <dir>` - Exactly one Go module directory, which may be outside the repository (Template Manager uses this for generated scenarios)
- `--all` - Every scenario reported by the SDA API
- `--all-modules` - Every buildable in-repo Go module: scenarios, resources, packages, and the control plane
- `--surface <name>` - Only report or apply candidates for this surface
- `--apply` - Write the converged files. Each write is atomic and refuses if the file changed after the preview
- `--check` - Dry run that exits non-zero when any file would change
- `--json` - Machine-readable report: `changes` (with go.mod before/after), `refused`, `failed`

Refusals and failures always exit non-zero. Retained `docs/`, `testdata/`,
`evidence/`, `fixtures/`, `bas/`, `templates/` and `.vrooli/` modules are never
selected.

---

### Resource Python first-lock bootstrap

The existing install gateway can create a resource's first `requirements.lock`
from authored `requirements.in`. The resource must declare that exact lockfile
in a `python-wheels` acquisition step, with HTTPS primary/extra index URLs.
No placeholder lock, private environment or raw package-manager command is needed.

```bash
scenario-dependency-analyzer deps install pip/torch@2.7.1+cu126 --scenario stable-audio-3 --surface resource --json
# After reviewing all direct-package approvals and the preview:
scenario-dependency-analyzer deps install pip/torch@2.7.1+cu126 --scenario stable-audio-3 --surface resource --apply --json
```

The trigger must match an authored exact direct pin. Every direct requirement
passes the existing approval, scope and version checks; approving the trigger
alone does not approve its peers. Input supports exact `name==version` lines and
named direct HTTPS wheels with an exact `#sha256=<64 lowercase hex>` fragment.
Includes, ranges, source archives, local files, URL credentials/query strings and
input-level index options refuse. Index policy comes from the resource manifest.

Apply runs a wheel-only, no-build, hash-generating resolver for Python3.12/Linux
x86_64 with a three-minute owner deadline and bounded diagnostics. Authored bytes
and index metadata are checked against the approved resolution. Publication
requires hashed entries, retained direct wheel identity/hash and all authored
pins, and refuses an existing output. This updates dependency source only:
`source_updated=true`, `installed=false`; normal resource acquisition and runtime
qualification remain separate. The CLI allows the owner deadline plus15seconds
for delivery. Dry-run does not run the resolver.

Python range evaluation supports a bounded stable-release subset: one to three
numeric public-version components; `>=`, `>`, `<=`, `<`, `==`; and comma AND.
Observed local builds such as `+cu126` are ignored for public-version constraints.
An exact full literal approval also supports versions such as the FlashAttention
post/local wheel tag. Prerelease/dev/post comparisons, partial wildcards, OR and
ordered local-version constraints are not approximated; unsupported syntax
refuses as `range_unparseable`. Existing explicit `*` approvals keep their meaning.
This is not a full PEP440 implementation. Registry keys still distinguish
pip/pypi and package punctuation; review explicit canonical-key proposals rather
than assuming an alias approval exists.

### deps approved

Inspect approved third-party dependency governance records. Approved records are
review memory, not an exhaustive allowlist. If a better dependency is
appropriate, suggest it with purpose, version/range, alternatives considered,
and security/license notes so it can be reviewed and recorded.

**Usage:**
```bash
scenario-dependency-analyzer deps approved list [OPTIONS]
scenario-dependency-analyzer deps approved search <query> [OPTIONS]
scenario-dependency-analyzer deps approved explain <ecosystem>/<package> [OPTIONS]
scenario-dependency-analyzer deps approved validate <scenario> [OPTIONS]
scenario-dependency-analyzer deps approved validate --all [OPTIONS]
scenario-dependency-analyzer deps approved triage [OPTIONS]
scenario-dependency-analyzer deps approved findings [OPTIONS]
scenario-dependency-analyzer deps approved usage <ecosystem>/<package> [OPTIONS]
scenario-dependency-analyzer deps approved upsert --file <record.json> [OPTIONS]
scenario-dependency-analyzer deps approved propose-records [OPTIONS]
scenario-dependency-analyzer deps approved upsert-batch --file <proposals.json> [OPTIONS]
scenario-dependency-analyzer deps approved security-gaps [OPTIONS]
scenario-dependency-analyzer deps approved approve-observed <ecosystem>/<package> [OPTIONS]
scenario-dependency-analyzer deps approved widen-range <ecosystem>/<package> --to-major-line [OPTIONS]
scenario-dependency-analyzer deps approved approve <ecosystem>/<package> --rationale <text> [OPTIONS]
scenario-dependency-analyzer deps approved deny <ecosystem>/<package> --reason <text> [OPTIONS]
scenario-dependency-analyzer deps approved remediate <ecosystem>/<package> --vulnerability <id> [OPTIONS]
scenario-dependency-analyzer deps approved deny-vulnerable <ecosystem>/<package> --vulnerability <id> [OPTIONS]
```

**Options:**
- `--json` - Output raw JSON
- `--ecosystem` - Filter list/search by ecosystem such as `npm` or `go`
- `--state` - Filter list by governance state
- `--all` - Validate every discovered scenario
- `--policy-mode` - Override registry policy mode: `advisory`, `strict`, or `review_gate`
- `--section` - Filter `triage` output to `security`, `seeding`, `ranges`, `hotspots`, or `expired`
- `--limit` - Maximum triage groups per section, or grouped findings, in human output
- `--scenario`, `--package`, `--severity`, `--class` - Filter `findings` output; human mode groups by dependency and class
- `--minimum-severity` - Filter `security-gaps` output by normalized vulnerability severity such as `high`
- `--file` - Read an `ApprovedDependencyRecord` JSON document for `upsert`
- `--top-unrecorded` - Maximum unrecorded dependency groups to propose as draft records
- `--minimum-scenario-count` - Only propose records for dependencies observed in at least this many scenarios
- `--from-findings` - Build an `approve-observed` decision from fleet findings and observed usage
- `--to-major-line` - Widen an existing record to the single observed major line
- `--range-strategy` - Proposal or approve-observed range strategy: `observed`, `exact`, `major_line`, `minimum`, or `wildcard`
- `--range` - Version or version range for `approve` and `deny`
- `--range-policy` - How SDA evaluates `--range`: `exact`, `major_line`, `minimum`, `dev_tooling`, or `security_denied`
- `--rationale` / `--reason` - Required review rationale for approval or denial
- `--replacement` - Replacement or remediation guidance for denied dependencies
- `--vulnerability` - Security Health vulnerability id for remediation and security-derived denial
- `--affected-range` - Affected range to deny; defaults to Security Health evidence
- `--fixed-range` - Fixed range guidance; defaults to Security Health evidence
- `--dry-run` / `--apply` - Preview or apply a governance mutation; mutation commands dry-run by default

**Examples:**
```bash
# List all recorded approvals
scenario-dependency-analyzer deps approved list --json

# Search for a known-good graph package
scenario-dependency-analyzer deps approved search "React graph library" --json

# Explain one package record
scenario-dependency-analyzer deps approved explain npm/reactflow --json

# Validate one scenario's package declarations
scenario-dependency-analyzer deps approved validate graph-studio --json

# Validate dependency governance across the fleet
scenario-dependency-analyzer deps approved validate --all --json

# Show grouped governance decisions to make next
scenario-dependency-analyzer deps approved triage

# List raw fleet governance findings for automation
scenario-dependency-analyzer deps approved findings --severity WARNING --json

# Show every scenario and surface using one dependency
scenario-dependency-analyzer deps approved usage npm/react --json

# Propose draft records for the highest-frequency unrecorded dependencies
scenario-dependency-analyzer deps approved propose-records --top-unrecorded 25 --json

# Preview applying a proposal response without writing the registry
scenario-dependency-analyzer deps approved upsert-batch --file ./proposals.json --dry-run --json

# Show vulnerable dependency exposures that are not represented by denied governance records
scenario-dependency-analyzer deps approved security-gaps --minimum-severity high

# Preview approving a dependency directly from observed fleet usage
scenario-dependency-analyzer deps approved approve-observed npm/react --from-findings --json

# Preview widening an existing approval to the observed major line
scenario-dependency-analyzer deps approved widen-range npm/react --to-major-line --json

# Preview an approval without writing the registry
scenario-dependency-analyzer deps approved approve npm/react --range "18.2.0" --range-policy major_line --rationale "Approved UI runtime framework." --json

# Apply a denied dependency decision
scenario-dependency-analyzer deps approved deny npm/left-pad --range "*" --reason "Use native string padding." --replacement "String.prototype.padStart/padEnd" --apply --json

# Preview Security Health-derived remediation without writing the registry
scenario-dependency-analyzer deps approved remediate npm/vite --vulnerability GHSA-example --json

# Preview a vulnerability-derived denied range; add --apply to write the registry
scenario-dependency-analyzer deps approved deny-vulnerable npm/vite --vulnerability GHSA-example --json

# Apply a full record from JSON
scenario-dependency-analyzer deps approved upsert --file ./record.json --apply --json

# Apply a reviewed batch proposal after editing rationale/security/license notes
scenario-dependency-analyzer deps approved upsert-batch --file ./proposals.json --apply --json
```

Validation behavior:
- recorded dependency within range: pass/info
- recorded dependency outside range: warning by default
- recorded dependency outside an explicit scenario exception: warning or error depending on the exception
- unrecorded direct dependency: warning in advisory mode, error in strict mode
- unrecorded Go indirect dependency: observed-only by default unless a denied/deprecated record exists
- Security Health vulnerability evidence: exposed through `security-gaps` and `remediate`; `deny-vulnerable` records a denied affected range through the governance API and dry-runs by default
- denied or blocked dependency: error
- deprecated dependency: warning with replacement guidance
- expired governance review: warning

Signal categories:
- `direct_runtime` - direct dependency declarations used at runtime.
- `direct_dev` - direct development/tooling declarations.
- `indirect` - Go `require_indirect` dependencies, aggregated without ordinary approval seeding noise.
- `lockfile_transitive` - lockfile-only vulnerable evidence; handled through `security-gaps`, not normal approval seeding.
- `security_vulnerable` - Security Health evidence that should be upgraded, denied, or explicitly reviewed.

Range policy behavior:
- `exact` accepts only the exact recorded version unless the recorded range itself is parseable.
- `major_line` accepts versions on the same major line at or above the recorded baseline.
- `minimum` accepts versions at or above the recorded lower bound and honors explicit upper bounds such as `<20.0.0`.
- `dev_tooling` behaves like major-line policy for broad tooling approvals while Security Health-denied ranges still fail separately.
- `security_denied` is for vulnerability-derived denied records; matching versions fail, while versions outside the affected range are not blocked by that denied record.

---

### status

Show operational status and system overview.

**Usage:**
```bash
scenario-dependency-analyzer status
```

**Examples:**
```bash
scenario-dependency-analyzer status
```

**Output:**
```
📊 Scenario Dependency Analyzer Status

✅ Service: Running
   API: http://localhost:20400

Analysis System:
  Scenarios: 45
  Resources: 12
  Database: connected
  Last Analysis: 2025-11-22T17:15:00Z
```

---

## Examples

### Complete Dependency Analysis Workflow

```bash
# 1. Check service status
scenario-dependency-analyzer status

# 2. Scan a scenario to detect dependencies
scenario-dependency-analyzer scan my-scenario

# 3. Review detected dependencies
scenario-dependency-analyzer list my-scenario --type resources

# 4. Apply detected dependencies
scenario-dependency-analyzer scan my-scenario --apply

# 5. Check for circular dependencies
scenario-dependency-analyzer cycles

# 6. Check deployment readiness
scenario-dependency-analyzer deployment my-scenario

# 7. Export dependency DAG
scenario-dependency-analyzer dag export my-scenario --output my-dag.json

# 8. Generate visualization
scenario-dependency-analyzer graph combined --format dot --output graph.dot
dot -Tpng graph.dot -o graph.png
```

### Preparing for Deployment

```bash
# 1. Scan scenario and apply dependencies
scenario-dependency-analyzer scan production-app --apply

# 2. Check tier fitness
scenario-dependency-analyzer deployment production-app

# 3. Identify blockers
scenario-dependency-analyzer deployment production-app --json | jq '.aggregates.saas.blocking_dependencies'

# 4. Export recursive DAG for deployment-manager
scenario-dependency-analyzer dag export production-app --recursive --output prod-dag.json

# 5. Verify no circular dependencies
scenario-dependency-analyzer cycles --type scenario
```

### System-Wide Analysis

```bash
# Analyze all scenarios
scenario-dependency-analyzer analyze all --verbose

# Generate combined dependency graph
scenario-dependency-analyzer graph combined --format mermaid > system-graph.mmd

# Check for optimization opportunities
scenario-dependency-analyzer optimize all --type resource

# Detect all circular dependencies
scenario-dependency-analyzer cycles
```

---

## Output Formats

### JSON
Standard JSON output for programmatic consumption:
```bash
scenario-dependency-analyzer analyze my-scenario --json | jq .
```

### DOT (Graphviz)
Graph visualization in DOT format:
```bash
scenario-dependency-analyzer graph combined --format dot
```

Render with Graphviz:
```bash
scenario-dependency-analyzer graph combined --format dot | dot -Tpng > graph.png
```

### Mermaid
Markdown-compatible diagrams:
```bash
scenario-dependency-analyzer graph combined --format mermaid
```

Use in Markdown:
````markdown
```mermaid
graph TD
  swarm-manager[swarm-manager] --> postgres[postgres]
  swarm-manager[swarm-manager] --> ollama[ollama]
```
````

---

## Integration

### CI/CD Pipeline

```yaml
# .github/workflows/dependency-check.yml
name: Dependency Analysis

on: [push, pull_request]

jobs:
  analyze:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - name: Setup Vrooli
        run: vrooli setup --yes yes
      - name: Start analyzer
        run: vrooli scenario run scenario-dependency-analyzer
      - name: Scan dependencies
        run: scenario-dependency-analyzer scan my-scenario --json > deps.json
      - name: Check for cycles
        run: scenario-dependency-analyzer cycles || exit 1
      - name: Upload results
        uses: actions/upload-artifact@v3
        with:
          name: dependency-analysis
          path: deps.json
```

### Deployment Manager Integration

```bash
# Export DAG for deployment
scenario-dependency-analyzer dag export my-app --recursive > /tmp/my-app-dag.json

# Use in deployment-manager
deployment-manager deploy my-app \
  --dag /tmp/my-app-dag.json \
  --tier saas
```

### Shell Script Integration

```bash
#!/bin/bash
# check-dependencies.sh

SCENARIO=$1

# Scan and get JSON
RESULT=$(scenario-dependency-analyzer scan "$SCENARIO" --json)

# Parse results
RESOURCES_ADDED=$(echo "$RESULT" | jq -r '.apply_summary.resources_added | length')
SCENARIOS_ADDED=$(echo "$RESULT" | jq -r '.apply_summary.scenarios_added | length')

echo "Scan complete:"
echo "  Resources added: $RESOURCES_ADDED"
echo "  Scenarios added: $SCENARIOS_ADDED"

# Check for critical issues
if scenario-dependency-analyzer cycles --json | jq -e '.severity == "critical"'; then
  echo "ERROR: Critical circular dependencies detected!"
  exit 1
fi
```

---

## Troubleshooting

### Service Not Running

```bash
$ scenario-dependency-analyzer status
❌ Error: scenario-dependency-analyzer is not running
   Start it with: vrooli scenario run scenario-dependency-analyzer
```

**Solution:**
```bash
vrooli scenario run scenario-dependency-analyzer
```

### Port Conflicts

If the scenario fails to start due to port conflicts, check allocated ports:

```bash
vrooli scenario port scenario-dependency-analyzer API_PORT
```

### Permission Issues

Ensure the CLI is executable:

```bash
chmod +x ~/.vrooli/bin/scenario-dependency-analyzer
```

---

## See Also

- [API Reference](./api.md) - HTTP API documentation
- [Integration Guide](./integration.md) - Integration patterns and examples
- [README](../README.md) - Scenario overview
- [PRD](../PRD.md) - Product requirements
