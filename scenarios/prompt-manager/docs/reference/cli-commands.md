# CLI Reference

Complete documentation for the prompt-manager CLI (`prompt-manager`).

## Installation

The CLI is installed and refreshed by the scenario lifecycle. Use
`vrooli scenario start prompt-manager`; do not run or install the scenario
binary directly.

## Contract and maturity

`cli/manifest.json` is the machine-readable command contract. The current
surface, generated Connect bindings, intentionally local commands, omitted
methods, and route exceptions are declared there. The manifest is the source of
truth for that inventory; use CLI Health to validate it against generated
descriptors and the installed CLI.

CLI Health validates the manifest against the generated descriptors and Program
Runtime resolves its callable bindings from the same file. A new command is not
complete until its binding, arguments, effect, run eligibility, and permissions
describe the behavior users actually invoke.

Read commands that declare live analytical measures include `action list`,
`agent list`, `discovery-metrics`, `graph health`, `skill-usage`, `skill list`,
`tag list`, `team list`, and `topic list`. Their compute paths are served at
`/measures` and read the same domain stores as the typed RPCs; the manifest
owns the current set.

## Global Options

```
--api-base <url>   Override API base URL (default: auto-detected from lifecycle)
--auto-start       Auto-start the scenario if not running
--no-color         Disable ANSI color output (or set NO_COLOR env var)
--color            Force-enable ANSI color output
```

## Commands Overview

| Command | Description |
|---------|-------------|
| `prompt-manager skill` | Manage skills (CRUD, versions, ratings) |
| `prompt-manager agent` | Manage canonical agents (CRUD, soul, search) |
| `prompt-manager member` | Deprecated avatar compatibility projection over agents |
| `prompt-manager team` | Manage teams, heartbeat operations, handoffs, and task boards |
| `prompt-manager tag` | Manage tags |
| `prompt-manager search` | Search skills |
| `prompt-manager discover` | Discover relevant skills and opt-in Action matches |
| `prompt-manager discovery-gaps` | Clustered unmet-capability queries (discovery misses) |
| `prompt-manager discovery-metrics` | Inspect persisted discovery telemetry |
| `prompt-manager skill-usage` | Inspect persisted skill-read and discovery usage, joined to active/retired catalog identity |
| `prompt-manager heartbeat-control` | Inspect and control global heartbeat scheduling |
| `prompt-manager action` | Manage typed executable Action contracts |
| `prompt-manager graph` | Relationship graph analysis |
| `prompt-manager metadata` | Fetch URL metadata |
| `prompt-manager world` | Inspect or update world display preferences |
| `prompt-manager status` | Check API health |
| `prompt-manager configure` | View/update CLI settings |

`prompt-manager skill-usage` preserves historical telemetry rows and annotates
each with canonical identity: `active` is in the current catalog, `retired` has
retirement custody, `missing` is in neither, and `unresolved` means the store
could not prove the state or lifecycle is incomplete. The report-level
`catalogStatus` is `available` or `unavailable`; an unavailable join suppresses
the unread shortlist. That shortlist includes active skills only. Missing or
zero-read rows are not retirement recommendations.

Action and skill command validation delegates Vrooli-owned command truth to CLI
Health. Prompt Manager owns action policy, placeholders, permissions, and
run-eligibility reporting; it does not maintain a separate current-command
catalog. When CLI Health can prove a command path exists but cannot prove
arguments or action governance, Prompt Manager reports the action as
unvalidated instead of treating partial coverage as fully safe.
Skill graph health also reports CLI Health findings for Vrooli-owned commands
detected in skill content: invalid current commands are critical diagnostics,
while command-exists/arguments-unknown results remain visible as partial
coverage warnings.

---

## Skills

[CODE: cli/skills/skills.go]

### prompt-manager skill refresh

Preview selected native projections, then apply an exact reviewed digest:

```bash
prompt-manager skill refresh --runtime codex --skills scenario-work-ladder --json
prompt-manager skill refresh --runtime codex --skills scenario-work-ladder --apply --expected-digest '<digest>' --json
```

`--adopt-legacy` is an explicit migration policy for reviewed generated files with
no baseline; use it in both preview and apply. It does not override tracked local
edits. Empty scope selects configured targets/the base pack. Partial apply returns
per-row evidence and a nonzero CLI exit. The API owns the operation; the CLI does
not write native files. See the shared
[refresh and recovery contract](../../../../docs/reference/cli-commands.md#editing-projected-skills)
for statuses, backups, startup behavior, and consumption-evidence limits.

### prompt-manager skill list

List all skills with optional filtering.

```bash
prompt-manager skill list [--folder=core|local|drafts] [--tag=TAG] [--json]
```

**Options:**
| Flag | Description |
|------|-------------|
| `--folder` | Filter by folder |
| `--tag` | Filter by tag |
| `--json` | Output as JSON |

**Examples:**
```bash
prompt-manager skill list
prompt-manager skill list --folder=core
prompt-manager skill list --tag=debugging --json
```

### prompt-manager skill show

Show details of a specific skill.

```bash
prompt-manager skill show <id> [--json]
```

**Examples:**
```bash
prompt-manager skill show debugging
prompt-manager skill show my-skill --json
```

### prompt-manager skill add

Create a new skill interactively.

```bash
prompt-manager skill add <name> [--folder=local|drafts] [--description=...] [--tags=...] [--draft]
```

**Options:**
| Flag | Default | Description |
|------|---------|-------------|
| `--folder` | `local` | Target folder |
| `--description` | | Skill description |
| `--tags` | | Comma-separated tags |
| `--draft` | `false` | Mark as draft |

Content is read from stdin. End input with Ctrl+D.

**Example:**
```bash
echo "## My Skill Content" | prompt-manager skill add "My Skill" --tags=debugging,testing
```

### prompt-manager skill update

Update an existing skill.

```bash
prompt-manager skill update <id> [--name=...] [--description=...] [--content=...] [--tags=...] [--draft|--undraft] [--json]
```

**Options:**
| Flag | Description |
|------|-------------|
| `--name` | New name |
| `--description` | New description |
| `--content` | New content |
| `--tags` | Comma-separated tags (replaces existing) |
| `--draft` | Mark as draft |
| `--undraft` | Remove draft status |
| `--json` | Output as JSON |

**Example:**
```bash
prompt-manager skill update my-skill --name="Updated Name" --tags=new-tag
```

### prompt-manager skill delete

Delete a skill (with confirmation).

```bash
prompt-manager skill delete <id> [--force]
```

**Options:**
| Flag | Description |
|------|-------------|
| `--force` | Skip confirmation prompt |

### prompt-manager skill retire and restore-retired

Retire an authored core/local skill only after reviewing graph callers,
repository mentions, persisted 90-day usage, and external callers. Supply an
evidence reference for each inventory; Prompt Manager enforces zero counts,
checks persisted usage again, and preserves the skill directory, versions, and
lifecycle history under `skills/retired/`.

```bash
prompt-manager skill retire <id> --actor <id> --reason <text> \
  --graph-inbound-edges 0 --repository-mentions 0 --usage-reads-90d 0 \
  --external-callers-reviewed --external-caller-count 0 \
  --evidence graph:<inventory> --evidence repository:<inventory> \
  --evidence usage:<inventory> --evidence external-callers:<inventory> --confirm
prompt-manager skill restore-retired <id> --actor <id> --reason <text>
```

Without `--confirm`, the CLI asks for an interactive confirmation. `skill
delete` is only for disposable local/draft skills. Retirement is a reviewed
disposition with a recovery route, not permanent deletion.

### prompt-manager skill sync

Sync skills with hash-based change detection.

```bash
prompt-manager skill sync [--tag=TAG] [--json]
```

Returns skills matching the optional tag filter, with a hash for cache
invalidation. With no `--tag`, it returns all skills.

### prompt-manager skill read

Read skills by identifier, with optional combined output formatting.

```bash
prompt-manager skill read <identifier> [<identifier>...] [--lines START-END] [--resolve=auto|id|file|name] [--output=skills|combined|both|auto] [--format=xml|markdown|json] [--sep=STRING] [--strict] [--copy] [--json]
```

**Options:**
| Flag | Default | Description |
|------|---------|-------------|
| `--output` | `auto` | Output mode (auto = combined for multiple, skills for single) |
| `--format` | `xml` | Combined output format |
| `--resolve` | `auto` | Resolution mode |
| `--sep` | `\n\n---\n\n` | Separator between skills (skills output) |
| `--strict` | | Fail if any identifier is missing or ambiguous |
| `--copy` | | Copy combined output to clipboard |
| `--json` | | Output full response as JSON |
| `--lines` | | Print only lines START-END, numbered, followed by the exact command for the next page (or an end-of-output marker). Use it when a tool truncates a long skill; not combinable with `--json` |

**Example:**
```bash
prompt-manager skill read ui-health architecture-lenses --output=combined --format=markdown --copy
prompt-manager skill read adaptive-research --lines 1-160
prompt-manager skill read research/experience-engineering/present-ux-decisions
```

`research/<topic>/<name>` reads `topics/<topic>/skills/<name>/SKILL.md` and
`research/<name>` reads the supervisor's `skills/<name>/SKILL.md` in the research
home (`$VROOLI_RESEARCH_HOME`, else `~/.vrooli/research`), fresh on every read and
never catalogued. When Prompt Manager is unreachable or does not serve the id, the
CLI reads the file itself, prints one stderr line naming it, and `--lines` works
as usual.

### prompt-manager skill rate

Rate skill effectiveness (1-5).

```bash
prompt-manager skill rate <id> <rating> [--notes=...]
```

**Example:**
```bash
prompt-manager skill rate debugging 4 --notes="Very helpful for complex bugs"
```

### prompt-manager skill versions

Show version history for a skill.

```bash
prompt-manager skill versions <id> [--json]
```

**Example:**
```bash
prompt-manager skill versions my-skill
# Output:
# Version History for my-skill (current: v3):
#   v1 - 2024-01-15 10:00 - My Skill
#   v2 - 2024-01-18 12:00 - My Skill v2
#   v3 - 2024-01-20 14:30 - My Skill v3 (current)
```

### prompt-manager skill revert

Revert a skill to a specific version.

```bash
prompt-manager skill revert <id> <version> [--force]
```

**Options:**
| Flag | Description |
|------|-------------|
| `--force` | Skip confirmation prompt |

**Example:**
```bash
prompt-manager skill revert my-skill 2
# Output: Reverted to version 2 (new version: 4)
```

## Tags

[CODE: cli/tags/tags.go]

### prompt-manager tag list

List all tags.

```bash
prompt-manager tag list [--json]
```

### prompt-manager tag create

Create a new tag.

```bash
prompt-manager tag create <name> [--color=#RRGGBB] [--description=...] [--json]
```

**Example:**
```bash
prompt-manager tag create performance --color="#FF5733" --description="Performance-related skills"
```

---

## Agents

[CODE: cli/agents/agents.go]

Agents represent AI entities shown in Agent Worlds. They are organized into teams and reference skills in their markdown files.

### prompt-manager agent list

List all agents.

```bash
prompt-manager agent list [--json]
```

### prompt-manager agent show

Show agent details including appearance and metadata.

```bash
prompt-manager agent show <id> [--json]
```

### prompt-manager agent verify-conversation

Open **Check with another agent** below a saved chat and copy its command to an agent using the same installation. The command contains identifiers only. Keep them within the intended workspace.

```bash
prompt-manager agent verify-conversation <agent-id> --run <run-id> --first-request <original-request-uuid> [--team <team-id>] [--json]
```

Use the original conversation request ID. Omit the team only for an independent agent. A successful check returns the run ID and verified conversation identifiers. A mismatch or missing confirmation exits with an error. The command does not send a message, fetch the event stream on a supporting server, grant access or establish that a provider can resume the session.

### prompt-manager agent soul

Get or set the agent’s standing instructions in `AGENT.md`. The command keeps the name `soul` for compatibility.

```bash
prompt-manager agent soul <id> [--set='content'] [--file=path] [--json]
```

### prompt-manager agent create

Create a new agent.

```bash
prompt-manager agent create <name> [--body-color=#RRGGBB] [--head-color=#RRGGBB] [--accent-color=#RRGGBB] [--json]
```

**Options:**
| Flag | Default | Description |
|------|---------|-------------|
| `--body-color` | `#3B82F6` | Body color (hex) |
| `--head-color` | `#F59E0B` | Head color (hex) |
| `--accent-color` | `#10B981` | Accent color (hex) |

**Example:**
```bash
prompt-manager agent create "Alice" --body-color="#3B82F6"
```

### prompt-manager agent update

Update an agent.

```bash
prompt-manager agent update <id> [--name=...] [--body-color=...] [--head-color=...] [--accent-color=...] [--json]
```

### prompt-manager agent delete

Delete an agent (with confirmation).

```bash
prompt-manager agent delete <id> [--force]
```

## Teams

[CODE: cli/teams/teams.go]

Teams coordinate multiple agents with shared context. Purpose (`domain-stewardship`,
`delivery`, `supervision`) and lifetime (`standing`, `finite`) describe independent
properties. These labels do not grant authority or change execution. See the
[team model](../concepts/SWARM-MODEL.md#team-purpose-lifetime-and-linked-work).

### prompt-manager team list

List all teams.

```bash
prompt-manager team list [--purpose=domain-stewardship|delivery|supervision|unspecified] [--lifetime=standing|finite|unspecified] [--json]
```

### prompt-manager team show

Show team details including roles, members, and org chart.

```bash
prompt-manager team show <id> [--json]
```

**Example:**
```bash
prompt-manager team show engineering
# Output:
# Team: Engineering Team
# Mission: Build and maintain core platform
# Roles: lead, developer, reviewer
# Members: 3 agents
# Org Chart: alice -> bob
```

### prompt-manager team search

Search team names and missions with the default AI search, force text search,
or search shared file contents. Content-only flags apply to shared-file search.

Syntax: `prompt-manager team search <query> [--text] [--content] [--case-sensitive] [--whole-word] [--regex] [--limit=N] [--json]`.

`--text` skips AI search. `--content` searches shared files and supports
`--case-sensitive`, `--whole-word`, and `--regex`. `--limit` sets the maximum
result count for AI or content search. AI search falls back to text search when
the AI endpoint is unavailable.

Team heartbeat control also supports the `heartbeat-control-status`,
`heartbeat-control-pause`, `heartbeat-control-resume`, and
`heartbeat-control-policy-set` aliases. Their argument forms and policy
semantics are documented in the [heartbeat CLI reference](heartbeat-cli.md#heartbeat-auto-pause-control).

### prompt-manager team create

Create a new team.

```bash
prompt-manager team create <name> [--mission=...] [--runtime-mode=multi-process|single-process] [--coordination-pattern=independent|peer|leader-led] [--json]
```

**Options:**
| Flag | Description |
|------|-------------|
| `--mission` | Team mission statement |
| `--purpose` | Optional responsibility: `domain-stewardship`, `delivery`, or `supervision` |
| `--lifetime` | Optional lifetime: `standing` or `finite` |
| `--effort-refs` | Comma-separated canonical effort references; authored relationships, not enrollment or steering grants |
| `--runtime-mode` | Runtime mode: `multi-process` (default) or `single-process` |
| `--coordination-pattern` | Coordination pattern: `independent` (default), `peer`, or `leader-led` |
| `--lead-agent-id` | Required when using `leader-led` coordination |
| `--reporting-mode` | Reporting mode override: `none`, `org-chart`, or `leader` |
| `--messaging-mode` | Messaging mode override: `disabled`, `async-inbox`, or `in-session` |
| `--queue-policy` | Execution queue policy: `bounded-parallel` (default) or `serialized` |
| `--max-concurrent-runs` | Concurrency limit for `bounded-parallel` execution |
| `--show-org-context`, `--inject-inbox`, `--allow-peer-triggers`, `--show-task-board-guidance`, `--show-knowledge-log-guidance`, `--require-handoff` | Override individual coordination capabilities |
| `--json` | Output as JSON |

**Example:**
```bash
prompt-manager team create "Engineering" --mission="Build and maintain core platform"
prompt-manager team create "Scenario QA" --coordination-pattern=independent --queue-policy=bounded-parallel --max-concurrent-runs=2
prompt-manager team create "Director Swarm" --runtime-mode=single-process --coordination-pattern=leader-led --lead-agent-id=director
```

When you choose `--runtime-mode=single-process`, the CLI resolves the team onto the leader-led serialized preset before sending the request.

Teams are stored with a required `operatingContract`. The default create flow seeds an empty contract for teams with no members; production teams should replace it with member policies before enabling heartbeats.

### prompt-manager team update

Update an existing team.

```bash
prompt-manager team update <id> [--name=...] [--mission=...] [--operating-contract-file=path.json] [--enabled=true|false] [--archived=true|false] [--runtime-mode=multi-process|single-process] [--coordination-pattern=independent|peer|leader-led] [--json]
```

**Options:**
| Flag | Description |
|------|-------------|
| `--name` | New display name |
| `--mission` | New mission statement |
| `--operating-contract-file` | Replace the operating contract from a JSON file containing the contract object itself; invalid JSON is rejected before the update request |
| `--enabled` | Enable or disable the team |
| `--archived` | Archive or restore the team. Archiving also disables it and prevents heartbeat execution; restoring leaves it disabled until explicitly enabled. |
| `--purpose`, `--lifetime` | Set either classification independently; an explicit empty value clears it |
| `--effort-refs` | Replace authored effort references; `--effort-refs=` clears them |
| `--runtime-mode` | Change runtime mode |
| `--coordination-pattern` | Change coordination pattern |
| `--lead-agent-id` | Set or replace the explicit lead agent for leader-led teams |
| `--reporting-mode`, `--messaging-mode`, `--queue-policy`, `--max-concurrent-runs` | Update policy settings directly |
| Capability override flags | Update prompt and coordination capabilities individually |
| `--json` | Output as JSON |

### prompt-manager team operating-contract

Print the stored operating contract for a team.

```bash
prompt-manager team operating-contract <team-id>
```

The output is the `team.json.operatingContract` object. Heartbeat prompts render a member-specific resolved view from this contract.

### prompt-manager team validate-contract

Validate the team's operating contract through the API load path and print the
owner-provided findings. The command exits nonzero when validation reports
findings.

```bash
prompt-manager team validate-contract <team-id> [--json]
```

The result includes contract validation findings, including the same validation
errors used by team loading and heartbeat prompt building.

Enabled leader-led teams require `coordination.leadAgentId` to reference an active team member. The API will reject updates that would enable an invalid lead configuration.

### prompt-manager team add-member

Add an agent to a team with optional roles.

```bash
prompt-manager team add-member <team-id> <agent-id> [--roles=role1,role2]
```

**Options:**
| Flag | Description |
|------|-------------|
| `--roles` | Comma-separated role IDs to assign |

**Example:**
```bash
prompt-manager team add-member engineering alice --roles=developer,reviewer
```

### prompt-manager team update-member

Update an agent's roles within a team.

```bash
prompt-manager team update-member <team-id> <agent-id> [--roles=role1,role2] [--status=active|inactive]
```

For enabled leader-led teams, the configured lead cannot be set inactive until the lead assignment changes or the team is disabled.

### prompt-manager team remove-member

Remove an agent from a team.

```bash
prompt-manager team remove-member <team-id> <agent-id> [--force]
```

For enabled leader-led teams, the configured lead cannot be removed until the lead assignment changes or the team is disabled.

### prompt-manager team roles

List a team's role definitions.

```bash
prompt-manager team roles <team-id> [--json]
```

### prompt-manager team roles-set

Replace the team's complete role-definition list from a JSON file. Use `[]` to clear all roles.

```bash
prompt-manager team roles-set <team-id> --file role-list.json [--json]
```

### prompt-manager team trigger

Trigger heartbeats for an entire team.

```bash
prompt-manager team trigger <team-id> [--json]
```

Behavior depends on the team's resolved policy:
- **`single-process` + `leader-led`**: Triggers only the configured lead heartbeat.
- **All other team policies**: Triggers all member heartbeats with configs.

Leader-led single-process triggers fail fast if the configured lead is not an active team member or does not have a heartbeat config.

**Example:**
```bash
prompt-manager team trigger engineering
```

### prompt-manager team execution-status

Read the current queue categories and owner metadata for one team. This is a read-only view; it does not reconcile or clear retained entries.

```bash
prompt-manager team execution-status <team-id> [--json]
```

The JSON output preserves the API response, including each queued/running member's phase, dispatch state, and available task/run identifiers. It does not include task contents or request snapshots.

### prompt-manager team spend

Read bounded run-cost estimates and source coverage for every declared team. The default window is the API's last 24 hours; explicit windows use RFC3339 timestamps and may span at most 31 days. Unknown or unavailable owner reads remain visible in the run counts and mark that team's result partial.

```bash
prompt-manager team spend [--start RFC3339] [--end RFC3339] [--json]
```

`estimatedCostUSD` is an estimate from available Agent Manager run summaries, not a settled charge. Declaration history is bounded, owner reads are not an atomic snapshot, and missing/unknown usage is not treated as zero. A partial result should be read together with `knownRuns`, `observedRuns`, `unavailableRuns`, and `unqueriedRuns`.

### prompt-manager team friction-capture

Capture workflow friction in the meta-optimization knowledge inbox with caller
attribution. Supply typed fields, or provide a complete report file; the two
forms are mutually exclusive.

Use `prompt-manager team friction-capture meta-optimization` with the typed
flags below, or use `--report-file=<path.json>` to provide a complete report.

Typed reports require `--scope`, `--severity`, `--expected`, `--actual`,
`--description`, and a kebab-case `--slug`; `--honesty-flags` is optional.
Scopes are `toolchain`, `run-execution`, `prompt-team-agent-storage`,
`recurring-workaround`, and `unknown`. Severities are `blocking`, `recurring`,
and `one-off`.
`--report-file` supplies the complete report JSON and cannot be combined with
typed report flags.

---

## Graph

[CODE: cli/graph/graph.go]
[CODE: cli/graph/operating_model.go]
[CODE: cli/graph/map.go]

Inspect the relationship graph between teams, agents, skills, and CLI tools. See [Graph Concepts](../concepts/GRAPH.md) for background.

### prompt-manager graph operating-model

List declared plan-of-record models, validate their contracts, compare declared
models with their sources, or inspect team coverage.

Syntax: `prompt-manager graph operating-model <list|validate|diff|coverage> [--team X] [--id ID] [--json]`.

### prompt-manager graph map

Render the team operating map. `--write` updates `MAP.md`; `--depth` selects
team-level or member-level detail.

Syntax: `prompt-manager graph map [--json] [--write] [--depth team|member]`.

### prompt-manager graph show

Print a summary of node and edge counts by type.

```bash
prompt-manager graph show
# Output:
# Graph Summary (generated 2026-02-12T10:30:45Z)
#
# Nodes:
#   Teams:  3
#   Agents: 8
#   Skills: 25
#   CLIs:   4
#   Total:  40
#
# Edges:
#   membership: 8
#   cli-read: 15
#   ...
#   Total: 42
#
# Health: 0.65 avg across 40 scored nodes
```

### prompt-manager graph dump

Print the full graph data.

```bash
prompt-manager graph dump [--json]
```

**Options:**
| Flag | Description |
|------|-------------|
| `--json` | Output as JSON instead of human-readable |

### prompt-manager graph node

Show details for a single node including adjacent edges and health.

```bash
prompt-manager graph node <id> [--json]
```

**Example:**
```bash
prompt-manager graph node debugging
# Output:
# ID:     debugging
# Type:   skill
# Label:  Debugging
# Health: 0.78
#   Factors:
#     outgoing-edges: 0.40
#     incoming-edges: 0.80
#
# Inbound edges (3):
#   alice -[cli-read]-> (this)
#   ...
#
# Outbound edges (1):
#   (this) -[code-usage]-> cli:vrooli
```

### prompt-manager graph regenerate

Force a full graph rebuild.

```bash
prompt-manager graph regenerate
```

**Aliases:** `regen`

### prompt-manager graph orphaned-skills

List skills not referenced by any agent or other skill.

```bash
prompt-manager graph orphaned-skills [--limit N] [--json]
```

**Aliases:** `orphans`

### prompt-manager graph skillless-agents

List agents that don't reference any skills.

```bash
prompt-manager graph skillless-agents [--limit N] [--json]
```

**Aliases:** `skillless`

### prompt-manager graph empty-teams

List teams with no members.

```bash
prompt-manager graph empty-teams [--json]
```

### prompt-manager graph unaffiliated-agents

List agents not in any team.

```bash
prompt-manager graph unaffiliated-agents [--json]
```

**Aliases:** `unaffiliated`

### prompt-manager graph cliless-skills

List skills that don't reference any CLI tools.

```bash
prompt-manager graph cliless-skills [--limit N] [--json]
```

**Aliases:** `cliless`

**Note:** Computed client-side from the full graph (no dedicated API endpoint).

### prompt-manager graph popular

List the most referenced nodes.

```bash
prompt-manager graph popular [--limit 10] [--type team|agent|skill|cli] [--json]
```

**Options:**
| Flag | Default | Description |
|------|---------|-------------|
| `--limit` | 10 | Number of results |
| `--type` | | Filter by node type (client-side) |

### prompt-manager graph circular-refs

Detect circular dependencies between skills.

```bash
prompt-manager graph circular-refs [--json]
```

**Aliases:** `cycles`

### prompt-manager graph health

Show health scores for all nodes or a specific node.

```bash
prompt-manager graph health [--type team|agent|skill|cli] [--json]
prompt-manager graph health <node-id> [--json]
```

**Options:**
| Flag | Description |
|------|-------------|
| `--type` | Filter by node type |

**Example:**
```bash
prompt-manager graph health --type=skill
prompt-manager graph health debugging
```

Skill health includes command-reference diagnostics from CLI Health for
Vrooli-owned commands detected in skill instructions.

---

## Search

[CODE: cli/search/search.go]

### prompt-manager search

Search skills by content, name, or tags.

```bash
prompt-manager search <query> [--tag=...] [--folder=...] [--content] [--text] [--case-sensitive] [--whole-word] [--regex] [--limit=N] [--output=results|combined|both] [--format=xml|markdown|json] [--render-limit=N] [--json]
```

**Options:**
| Flag | Description |
|------|-------------|
| `--tag` | Filter by tag |
| `--folder` | Filter by folder |
| `--limit` | Maximum number of results |
| `--content` | Search within skill contents (line-level matches) |
| `--text` | Force text-only search (skip AI) |
| `--case-sensitive` | Case-sensitive content search |
| `--whole-word` | Whole word matching for content search |
| `--regex` | Treat query as regex for content search |
| `--output` | Output mode |
| `--format` | Combined output format |
| `--render-limit` | Limit number of skills rendered in combined output |
| `--json` | Output as JSON |

**Example:**
```bash
prompt-manager search "debugging" --folder=core
# Output:
# Search Results (3 found):
#   Debugging - core (0.95) [debugging] [debugging]
#     → ...systematic debugging approach for...
```

**Combined output example:**
```bash
prompt-manager search "react coherence" --output=combined --format=markdown
```

### prompt-manager discover

[CODE: cli/discover/discover.go]

Discover relevant skills using topic search plus AI search with a complexity budget. Use `--type action` or `--type all` to include Action matches; omitting `--type` preserves the legacy skill-only response shape.

```bash
prompt-manager discover "concept1" "concept2" [--complexity minor|moderate|major|architectural] [--limit=N] [--type skill|action|all] [--json]
```

**Action discovery examples:**

```bash
prompt-manager discover "take screenshot of scenario UI" --type all
prompt-manager discover "take screenshot of scenario UI" --type action
prompt-manager discover "debugging methodology" --type skill
```

`--type all` returns both skills and Actions with a type discriminator. Agents should prefer exact Action matches for deterministic execution and use skills when the work requires judgment.

### prompt-manager discovery-gaps

[CODE: cli/discover/discover.go]

Show clustered unmet-capability queries — the searches that `prompt-manager discover` answered with nothing useful (zero results or only sub-threshold matches). These misses are captured server-side automatically; this command reads a time window and clusters near-duplicate queries so the meta-optimization team can route each to a new action, capability-work, or cli-backlog. Counts are window-relative.

```bash
prompt-manager discovery-gaps [--since 7d] [--type skill|action|all] [--limit=N] [--json]
```

---

## Actions

Actions are typed wrappers over exactly one Vrooli-controlled CLI command. The CLI exposes CRUD, validation, and governed run commands; execution governance remains owned by the API. See [DOC: docs/concepts/ACTIONS.md].

### prompt-manager action list

List Actions with optional status, pack, tag, or owner filters.

```bash
prompt-manager action list [--pack=core|local|drafts] [--status=active|draft|archived] [--owner=...] [--tag=...] [--json]
```

### prompt-manager action show

Show an Action contract, including input schema, output schema, command target, permissions, examples, and validation status.

```bash
prompt-manager action show <id> [--json]
```

### prompt-manager action create

Create an Action from a single Vrooli CLI command. **Previews by default** (writes nothing): the command resolves the owner, infers inputs from `{{placeholders}}`, infers permissions from the owner's `cli/manifest.json`, validates the contract, and surfaces any similar existing actions. Add `--apply` to register it (default status `active`). Alternatively, pass a fully authored `--file=action.json`. Record a prose-retirement work item with its validation evidence.

```bash
# Preview (no write): infer + validate + show similar actions
prompt-manager action create --name "Show Scenario Status" --command 'vrooli scenario status {{scenario}}'

# Register it
prompt-manager action create --name "Show Scenario Status" --command 'vrooli scenario status {{scenario}}' --apply

# Refine an inferred input, set an explicit id, or target a pack
prompt-manager action create --name "Capture Page" --command 'browser-automation-studio capture {{url}} --out {{out}}' \
  --input out:path --id bas.capture --pack core --apply

# Or create from a fully authored contract (also previews unless --apply)
prompt-manager action create --file=path/to/action.json [--pack=core|local|drafts] --apply
```

`--command` and `--file` are mutually exclusive; exactly one is required. Placeholder names may use lower camel case or snake case, such as `{{scenario}}` or `{{phase_or_provider}}`, and each placeholder infers a required input. `--input name:type[:optional]` refines an inferred input (repeatable). A near-duplicate (same executable + subcommand, or high semantic similarity) is surfaced in the preview so you can `action update` an existing action instead of creating a near-duplicate. If `--pack` is omitted, the action lands in the active `local` pack so it is immediately discoverable.

### prompt-manager action update

Replace an existing Action contract from an `action.json` file. The Action ID in the file must match the path ID.

```bash
prompt-manager action update <id> --file=path/to/action.json [--json]
```

### prompt-manager action delete

Archive an Action by default. Use `--hard` only when the underlying file should be removed.

```bash
prompt-manager action delete <id> [--yes] [--hard]
```

### prompt-manager action validate

Validate that an Action contract is well-formed and points to an allowed Vrooli-controlled command.

```bash
prompt-manager action validate <id> [--json]
```

Validation should reject shell pipelines, command separators, raw external tools, missing input/output schemas, and undeclared permissions.

### prompt-manager action run

Run an active, runnable Action with typed input through the governed API runtime. The CLI remains a thin API client and does not duplicate validation, permission checks, timeout handling, concurrency throttling, stdout/stderr caps, or audit history.

```bash
prompt-manager action run <id> [--<declared-input>=<value> ...] [--input='{"key":"value"}'|--input-file=payload.json] [--dry-run] [--json]
```

Safe seed dry-run:

```bash
prompt-manager action run scenario.status.show --input='{"scenario":"prompt-manager"}' --dry-run --json
```

Declared Action inputs may be supplied directly as named flags, for example `prompt-manager action run scenario.status.show --scenario=prompt-manager --dry-run`. The CLI resolves the Action contract first, converts scalar values according to its declared type, and sends the same governed run request as the JSON forms. Do not provide the same input in both a named flag and `--input`; that is rejected as ambiguous. Use `--dry-run` to validate inputs and return the rendered argv without starting the process. Non-JSON output prints status, exit code, duration, rendered argv, stdout/stderr snippets, parsed output, and any API error message. `failed`, `timed-out`, `rejected`, and `throttled` responses return a non-zero CLI error after printing the run envelope.

Branching and implementation logic belong in the owning CLI, not in the Action wrapper.

---

## Metadata

[CODE: cli/metadata/metadata.go]

### prompt-manager metadata fetch

Fetch Open Graph metadata from a URL.

```bash
prompt-manager metadata fetch <url> [--json]
```

**Example:**
```bash
prompt-manager metadata fetch https://example.com/article
# Output:
# URL: https://example.com/article
# Title: Article Title
# Description: Article description...
# Site: Example Site
```

---

## World

### prompt-manager world config

Show the current WorldService display preferences.

```bash
prompt-manager world config [--json]
```

### prompt-manager world update

Update a world display preference. `--ambient-life` selects whether decorative wildlife, chases and reactions play; real agent work and Attention stay visible either way.

```bash
prompt-manager world update --ambient-life=on|off [--json]
```

---

## Status & Configuration

### prompt-manager status

Check API health and connectivity.

```bash
prompt-manager status
```

### prompt-manager configure

View or update CLI settings.

```bash
prompt-manager configure [api_base=URL] [token=TOKEN]
```

---

## Output Formats

Most commands support `--json` for machine-readable output:

```bash
prompt-manager skill list --json | jq '.[] | .name'
```

## Exit Codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | General error |
| 2 | API connection failed |
| 3 | Resource not found |

## Environment Variables

| Variable | Description |
|----------|-------------|
| `PM_API_BASE` | Override API base URL |
| `NO_COLOR` | Disable colored output |
