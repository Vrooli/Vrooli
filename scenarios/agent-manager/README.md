# Mizar (agent-manager scenario)

Central orchestration and governance layer for running AI agents against the codebase in a controlled, reviewable, and extensible way.

## Purpose

agent-manager provides:
- **Single control plane** for all agent executions in the Vrooli ecosystem
- **Sandbox-first execution** via workspace-sandbox for safe, isolated runs
- **Policy enforcement** for approval rules, scopes, and concurrency
- **Portable role policy** with validated catalogs, immutable run snapshots, and explainable fallback
- **Event tracking** with append-only logs of all agent activity
- **Approval workflows** with diff review before canonical repo changes

## Customer value and positioning

Mizar helps operators understand recurring agent friction and improve supported
workflows. Aquila supplies the complementary daily conversation/review workspace.
Read [Go to market](docs/business/GO-TO-MARKET.md) and
[Monetization](docs/business/MONETIZATION.md) for the efficiency hypothesis,
workload coverage and limits on cost-saving claims.

## Choose the right primitive

Agent Manager has two deliberately different integration surfaces:

| Situation | Use | Owner of the prompt and interpretation |
| --- | --- | --- |
| A person is having a conversation with an agent. | **Run** (often owned by a consumer's session). | The person. |
| Code builds typed input and needs a typed result to continue. | Declared **Workflow**. | The workflow declaration. |

The distinction is independent of the number of agent turns: a single
programmatic agent turn is still a workflow. A workflow uses Runs as its
execution substrate, but adds a declared input/output contract, pinned prompt
provenance, validation, budgets, durable routing, and inspectable execution
history. Consumer code should retain only its two domain adapters: create a
bounded input snapshot and authorize/apply the typed terminal result. Prompt
assembly, result parsing, retries, loops, branches, and waits belong in the
workflow declaration.

Read [Workflow adoption](docs/guides/workflow-adoption.md) before adding an
agent integration, and [scenario declarations](docs/reference/scenario-declarations.md)
for the declaration schema and reconciliation commands.

## Quick Start

```bash
# From repo root
cd scenarios/agent-manager

# Build and install
make setup

# Start services
make start

# Run tests
make test
```

## Architecture

The codebase uses a **screaming architecture** where folder structure expresses the domain:

```
api/internal/
├── domain/           # Core entities (Task, Run, AgentProfile, Policy)
├── rolepolicy/       # Portable-role catalog, atomic activation, and resource-owned resolution snapshots
├── permissionpolicy/ # Desired portable permissions, projection plans, and reconciliation audit evidence
├── conformance/      # Read-only Test Genie validation of consumer configuration
├── orchestration/    # Coordination layer - wires components together
├── adapters/         # External integration seams
│   ├── runner/       # Generic runner pipeline + claude-code, codex, opencode, and grok codecs
│   ├── sandbox/      # workspace-sandbox integration
│   ├── event/        # Event streaming and storage
│   └── artifact/     # Diff and artifact collection
├── policy/           # Policy evaluation logic
├── repository/       # Persistence interfaces
├── handlers/         # HTTP handlers (thin presentation layer)
└── config/           # Configuration management
```

### Architectural Seams

The architecture is built around **deliberate boundaries (seams)** that enable testing and extensibility:

| Seam | Purpose | Interface |
|------|---------|-----------|
| **Runner** | Abstract agent execution | `runner.Runner` |
| **Sandbox** | Abstract isolation layer | `sandbox.Provider` |
| **Events** | Abstract event capture/storage | `event.Store`, `event.Collector` |
| **Policy** | Abstract policy decisions | `policy.Evaluator` |
| **Repository** | Abstract persistence | `*Repository` interfaces |

See [docs/internal/SEAMS.md](docs/internal/SEAMS.md) for detailed documentation of architectural boundaries.

### Data Flow

```
┌─────────────────────────────────────────────────────────────┐
│                     agent-manager                           │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐    │
│  │  Tasks   │  │  Runs    │  │  Events  │  │ Policies │    │
│  └────┬─────┘  └────┬─────┘  └────┬─────┘  └────┬─────┘    │
│       │             │             │             │           │
│       └─────────────┴─────────────┴─────────────┘           │
│                            │                                 │
│  ┌─────────────────────────┴─────────────────────────────┐  │
│  │                  RunnerAdapter Interface               │  │
│  │  ┌────────────┐  ┌────────────┐  ┌────────────────┐   │  │
│  │  │ claude-code│  │   codex    │  │    opencode    │   │  │
│  │  └────────────┘  └────────────┘  └────────────────┘   │  │
│  └───────────────────────────────────────────────────────┘  │
└──────────────────────────┬──────────────────────────────────┘
                           │
               ┌───────────┴───────────┐
               │   workspace-sandbox   │
               │   (isolation layer)   │
               └───────────────────────┘
```

## Core Concepts

### AgentProfile
Defines how an agent runs: portable `roleRef`, timeout, and allowed tools. A
role resolves once through resource-owned policies into the immutable candidate
snapshot stored with each new run.

### Task
Defines what needs to be done: title, description, scope path, context.

### Run
A concrete execution attempt linking a Task to an AgentProfile within a sandbox.
A run may be the child of another run; its `depth` (root 0) is capped by
`runExecution.maxChildDepth` (default 3).

### RunEvent
Append-only event stream capturing all agent activity (logs, messages, tool calls).

### Execution mode
Every run executes in one of two modes, orthogonal to sandboxed/in-place run mode:

- **`codec_pipe`** (default) — agent-manager launches the agent CLI as its own
  child process in `--print`/`exec --json` mode and decodes the stdout stream
  through the runner codec. This is the mode used for all headless and protected
  runs.
- **`interactive`** — agent-manager creates a [web-console](../web-console)
  (tmux) session and launches the *real* interactive agent CLI inside it, then
  observes the run by tailing the agent-owned on-disk transcript with the same
  codec transcript parsers. A human can watch and type into the very same
  session while the run proceeds; the run-detail UI deep-links to it. Supported
  for **claude, codex, grok** (opencode is descoped — it has no tailable
  transcript file). Completion is a transcript **terminal marker** plus a
  turn-boundary idle-debounce (interactive CLIs stay alive between turns), not
  process exit. Follow-up turns (**Continue**) are typed into the live session;
  **Stop** interrupts and tears the session down. Interactive mode is rejected
  for **protected** runs — see [docs/PROTECTED_MODE_RUNNERS.md](docs/PROTECTED_MODE_RUNNERS.md).

  Opt in per run with `--execution-mode interactive` on `run create`. The full
  architecture (plug-in seam, per-agent transcript contract, launch/seed flow,
  recovery) is documented in
  [docs/interactive-runner-design.md](docs/interactive-runner-design.md); the
  restart-recovery story it shares with codec-pipe runs is in
  [docs/runner-transcript-recovery.md](docs/runner-transcript-recovery.md).

## API Endpoints

| Method | Path | Description |
|--------|------|-------------|
| GET | `/health` | Health check |
| GET | `/api/v1/runtime/activity` | Bounded physical execution observation with optional exact count and explicit incomplete coverage |
| POST | `/api/v1/profiles` | Create agent profile |
| POST | `/api/v1/profiles/ensure` | Ensure profile by key (create if missing) |
| GET | `/api/v1/profiles` | List agent profiles |
| POST | `/api/v1/tasks` | Create task |
| GET | `/api/v1/tasks` | List tasks |
| POST | `/api/v1/runs` | Create run |
| GET | `/api/v1/runs/:id/events` | Stream run events |
| POST | `/api/v1/runs/:id/approve` | Approve run |
| POST | `/api/v1/runs/:id/reject` | Reject run |
| GET | `/api/v1/role-policy/catalog` | Inspect the active portable-role catalog projection |
| POST | `/api/v1/investigations` | Start or reattach a bounded typed investigation |
| GET | `/api/v1/investigations` | List typed investigations by operation status |
| POST | `/api/v1/investigations/{id}/result` | Persist a validated terminal investigation result |
| POST | `/api/v1/investigations/{id}/learning-retry` | Retry pending learning capture without rerunning diagnosis |

Role-policy status/validate/reload/explain, permission-policy, runner probe, purge, scenario declarations, the
workflow catalog, workflow execution runs/advance/retry/resume and investigation get/wait/cancel are served only as
`AgentManagerService` procedures
(`/agent_manager.v1.AgentManagerService/<Procedure>`). The remaining REST routes and their callers are listed in
[the transport inventory](docs/efforts/usage-intelligence/p2-transport-inventory.md).

## CLI Commands

`agent-manager run activity --json` reads the ordinary typed `GetRuntimeActivity` projection. It reuses the canonical physical executor observer without opening or closing maintenance admission. `observed_at` is the source observation start; `executing_runs` is present only when coverage is complete. `observed_executing_runs` preserves a proven physical lower bound even when other scopes are unknown. Zero observed with incomplete coverage is unknown activity. `logical_queued_runs` counts pending/starting records separately and never proves executing work. Historical imported sessions are excluded. This read does not alter run states, reconcile executors or perform host repair.

`agent-manager run import-identity --harness codex --session-id <session-id> --json`
looks up imported run provenance directly, without scanning run-list pages. A
`matched` result gives one run ID; `ambiguous` gives two IDs as evidence of a
collision. `not_observed` means only that this database lookup found no imported
run at that moment: the source may exist, discovery or import may be pending,
and native runs are outside the lookup. It does not establish transcript
freshness or completeness. Unsupported harnesses and store failures are errors,
not absence. Resource labels such as `resource:codex/sessions` normalize to
their harness identity.

```bash
# Profile management
agent-manager profile create --name "default" --role-ref code.default
# Bounded local browser task: one exact loopback origin with view/control
agent-manager profile create --name "local browser task" --profile-key "portal/local-browser-task" --role-ref browser.agent --browser-local-origin "http://127.0.0.1:24965"
agent-manager profile list

# Task management
agent-manager task create --title "Fix bug" --scope-path "src/"
agent-manager task list
agent-manager task planner-review <id> --minutes 30 --timezone America/New_York

# Run management
agent-manager run create --task-id <id>  # top-level run with the active catalog's default role
agent-manager run create --task-id <id> --role-ref code.default
agent-manager run create --task-id <id> --profile-id <id>
agent-manager run create --task-id <id> --profile-id <id> --execution-mode interactive  # run inside a live web-console session
agent-manager run create --task-id <id> --profile-id <id> --local-owner  # explicit human terminal only; agent sessions are refused
agent-manager run events <id> [--follow]
agent-manager run diff <id>
agent-manager run approve <id>
agent-manager run reject <id>
agent-manager run continue <id> --message "Resume the retained checkpoint" --idempotency-key <retained-request-key>

# Nested runs (optional; see docs/reference/effort-supervision.md#nested-runs)
agent-manager run create --task-id <id> --profile-id <id> --parent-run-id <own-run-id> --until-file kernel.md --charter /abs/CHARTER.md
agent-manager run wait <id> [--timeout 30m]                      # exit 5 timed out, 6 Agent Manager unreachable
agent-manager run wait --children <parent-id> [--since <observed_at>]
agent-manager run tree <id>
agent-manager run list --parent-run-id <parent-id>

# Role-policy operations (declared catalog remains Git-managed)
agent-manager role-policy status
agent-manager role-policy catalog
agent-manager role-policy validate
agent-manager role-policy reload
agent-manager role-policy explain profile <id>
agent-manager role-policy explain run <id>

# Desired global permission intent (resources retain native-file ownership)
agent-manager permission-policy status
agent-manager permission-policy validate
agent-manager permission-policy plan
agent-manager permission-policy doctor
agent-manager permission-policy reconcile --i-was-explicitly-authorized

# Typed, caller-neutral investigations (request JSON uses investigation-request/v1)
agent-manager investigation start --file request.json
agent-manager investigation get <investigation-id>
agent-manager investigation list --status running
agent-manager investigation wait <investigation-id> --timeout-seconds 30
agent-manager investigation cancel <investigation-id>

# Scenario-owned profile sources
agent-manager profile reconcile-scenario --scenario <scenario> --dry-run

# One bounded, real tracking/provenance verification. It creates a scratch task
# and file, asserts completion/change/provenance, then removes that scratch file.
# This prefers an unrestricted code.cheap profile and incurs real agent cost.
make smoke
# Or select the profile and Workspace Sandbox endpoint explicitly:
agent-manager scenario-smoke --profile-id <id> --workspace-sandbox-url http://127.0.0.1:<port>
```

Ordinary top-level runs can browse sites and test local apps in a fresh
browser without a custom profile. Quick Run uses the same default. An
explicit localhost-only or offline limit disables automatic access. An
existing signed-in Chrome tab requires a separate decision in Web Console
and confirmation in the extension.

`--browser-local-origin` creates an owner-authorized, task-only browser
capability for exactly one loopback origin. It sets view/control, no history,
credentials, extensions, traces, audio, or identity overrides; a 10-minute
session, 100-action, 4 MiB browser budget; an 8-turn/15-minute run bound;
localhost network access; and a protected read-only workspace. Agent Manager
mints the run grant from the saved profile. The option cannot accept a grant
receipt.

See [docs/reference/configuration.md](docs/reference/configuration.md#role-policy-catalog)
for catalog update, validation, rollback, and failure-recovery guidance.

Programmatic `run continue` callers can supply `--idempotency-key`. Retain the
same key, run ID, message, and goal setting when retrying an uncertain response.
The CLI forwards the key to the existing owner continuation protocol; it does
not retry automatically, create a replacement run, or bypass owner refusals.
Add `--reinstall-goal` only when the continuation should reinstall the retained
harness-native goal before sending the message.

### Typed investigations

The investigation surface is a bounded diagnostic operation. It owns durable
admission, evidence cuts, subject-scoped finding attribution, operation status,
and a typed result; it does not grant authority to mutate the subject or apply a
recommendation. A caller supplies a generic `subject`, question, evidence and
budgets in an `investigation-request/v1` document. `domainEvidence` is an
allow-list: the result may retain caller references only when their identity is
known and their subject runs overlap the finding; Agent Manager always retains
its own durable workflow evidence. `operationStatus` describes execution
(`queued`, `collecting`, `diagnosing`, `completed`, `failed`, or `cancelled`),
while `diagnosis` and `applicability` describe what the evidence supports.

Use `investigation wait` once for a bounded observation and then inspect the
record with `investigation get`; retry or recovery must use the durable ID and
request key rather than a transcript or an unbounded polling loop.

Note: Claude Code often uses one turn for tool use and another for tool results. If you need a final assistant message (for example, a "DONE" response), set `max_turns >= 3` on the profile.

## Dependencies

**Required**:
- SQLite - task, run, event, profile, and policy storage (embedded, no external service needed)
- workspace-sandbox - isolation and diff management

**Runners** (at least one required):
- claude-code resource
- codex resource
- opencode resource
- grok resource

## Documentation

- [PRD.md](./PRD.md) - Product requirements and operational targets
- [docs/concepts/USAGE-INTELLIGENCE.md](./docs/concepts/USAGE-INTELLIGENCE.md) - Subscription forecast, usage attribution, capture coverage and recommendations (design)
- [docs/interactive-runner-design.md](./docs/interactive-runner-design.md) - Interactive execution mode: seam, per-agent transcript contract, launch/recovery
- [docs/runner-transcript-recovery.md](./docs/runner-transcript-recovery.md) - Durable transcript + restart recovery (codec-pipe and interactive)
- [docs/RESEARCH.md](./docs/RESEARCH.md) - Research and architecture decisions
- [docs/internal/PROBLEMS.md](./docs/internal/PROBLEMS.md) - Known issues and deferred ideas
- [docs/internal/PROGRESS.md](./docs/internal/PROGRESS.md) - Development progress log
- [requirements/README.md](./requirements/README.md) - Requirements registry

## Related Scenarios

| Scenario | Relationship |
|----------|--------------|
| workspace-sandbox | Required - provides isolation |
| agent-inbox | Consumer - uses for agent chat |
| swarm-manager | Consumer - uses for scenario generation |

## Development

```bash
# Start development servers
make dev

# Run specific tests
go test ./api/...

# Format code
make fmt

# Lint
make lint
```

## Environment Variables

| Variable | Description |
|----------|-------------|
| `API_PORT` | API server port |
| `UI_PORT` | UI server port |
| `AM_SQLITE_PATH` | Direct path to SQLite database file (highest priority) |
| `DATABASE_URL` | SQLite path via `file:` protocol (e.g. `file:/path/to/db`) |
| `WORKSPACE_SANDBOX_URL` | workspace-sandbox API URL |
| `AGENT_MANAGER_WORKSPACE_ID` | Deployment-owned workspace binding included in signed run identity claims; callers cannot override it |
| `AGENT_MANAGER_ROLE_POLICY_CATALOG_PATH` | Optional path override for the declared role-policy catalog |

Terminal run transitions expose a credential-use cleanup seam. Production
wiring supplies a `CredentialUseReleaser` to the orchestrator; it receives the
verified run ID and terminal status and revokes run-bound broker, browser, and
SSH capabilities before terminal state is published. The seam is best effort
for the run result and must be idempotent; it never returns credential data.
