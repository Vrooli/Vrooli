# Configuration Reference — Levers (Tunables)

## Agent operation approvals

In **Settings → Orchestration → Operation permissions**, an operator can
require a separate grant for each of the following verified agent operations.
All six settings default to off, including when upgrading existing settings.
The settings API persists them in `config/orchestration.json`.

| Setting | JSON field | Operation |
|---|---|---|
| Create runs and tasks | `operationApprovals.runCreation` | `run.create` |
| Manage runs and tasks | `operationApprovals.runManagement` | `agent.manage` (including deleting a run message) |
| Delete runs | `operationApprovals.runDeletion` | `run.delete` |
| Investigate runs | `operationApprovals.investigation` | `agent.investigate` |
| Manage delivery | `operationApprovals.effortDelivery` | `effort.delivery` |
| Change effort metadata | `operationApprovals.effortMetadata` | `effort.reconcile` |

Off removes the additional operation grant for verified agents with the needed
scope and matching owner. It does not remove identity, expiration, ownership,
execution limits, or other domain checks. On requires a covering grant using the
canonical evaluator. Human review decisions and settings changes remain human
actions. Service principals use their separate standing-grant policy; team
changes and downstream effects retain their own authorization. With management
approval off, stop-all affects only the verified agent owner's runs; global
stop-all requires a grant covering all runs. Fresh recovery checks both run
management for the source and run creation for the replacement. These settings
do not revoke existing direct-lineage task and run permissions or change sandbox
review behavior.

An operator can temporarily suspend one enabled operation approval from this
panel. The override applies only to that verified-agent operation, starts when
created, expires automatically after the chosen 1–1,440 minutes, and can be
cleared early. It is persisted in `operationApprovals.temporaryBypassUntil`.
The endpoint accepts `durationMinutes: 0` to clear the selected override.
Identity, scope, ownership, budgets, capability checks, and human-only decisions
remain enforced. This control changes the extra API approval requirement only;
runner prompts and browser permissions retain their own settings.

Every adjustable threshold in agent-manager lives in a single `config.Levers` struct (`internal/config/levers.go`). New durations, counts, or buffer sizes are added here — never as hard-coded literals scattered through source. This is the **only home for adjustable thresholds**, per the architecture's invariant 4.

The struct splits into fourteen sections; jump to the one that controls the behavior you're tuning.

| Section | Purpose | Audience |
|---|---|---|
| [`Execution`](#execution) | Per-run timeouts, turn limits, event buffering | Operator |
| [`Safety`](#safety) | Accident prevention (sandbox-by-default, etc.) | Operator |
| [`Concurrency`](#concurrency) | Parallelism + resource caps | Operator |
| [`Approval`](#approval) | Review workflow timings | Operator |
| [`Runners`](#runners) | Per-runner availability checks, probe timeouts | Operator |
| [`Server`](#server) | HTTP/WebSocket server tunables | Operator |
| [`Storage`](#storage) | Persistence retention windows | Operator |
| [`Spawn`](#spawn) | Runner-startup serialization + queue depth | Operator |
| [`Sandbox`](#sandbox) | workspace-sandbox availability and retry bounds | Operator |
| [`Observability`](#observability) | Structured-log format and verbosity | Operator |
| [`Heartbeat`](#heartbeat) | Run-lifecycle cadence | Internal |
| [`Recovery`](#recovery) | Transcript-tail and resume-after-restart timing | Internal |
| [`Scanner`](#scanner) | stdout/transcript buffer ceilings | Internal |
| [`Diagnostics`](#diagnostics) | Silent-launch detection, log truncation | Internal |

The "Internal" sections back individual machinery; operators rarely touch them directly. They're tuned via test-fast overrides in unit tests so the production defaults stay realistic.

## Loading order

`Levers` is constructed via `config.DefaultLevers()` at startup. The orchestration service applies persisted `OrchestrationSettings` from `config/orchestration.json`, then injects the merged values into run execution and the reconciler. The settings API and `agent-manager settings orchestration` command update that same runtime store.

Validation happens at construction (`Levers.Validate()`); invalid values fail fast at startup rather than producing strange runtime behavior.

## Runtime orchestration settings

The persisted run-execution settings are authoritative at run creation. A
settings file that lacks a field (written before the field existed) loads that
field's default. A
profile or inline run request may select smaller limits, but a request above a
global ceiling is refused with both requested and ceiling values; it is never
silently truncated. The accepted values are copied into `run.resolvedConfig`,
which is the value the executor enforces and the run read APIs report.

| JSON field | Unit | Default | Protects |
|---|---:|---:|---|
| `runExecution.runTimeoutMinutes` | minutes | 720 | Agent work duration for one turn; global wall-clock ceiling, sized to the largest declared goal-mode profile. Shorter profiles remain bounded by their own resolved timeout. |
| `runExecution.maxTurns` | turns | 1000 | Agent autonomy; global conversation-turn ceiling, sized to the largest declared fleet profile. |
| `runExecution.maxChildDepth` | levels | 3 | Nesting of child runs (root 0). A deeper child is refused with `POLICY_CHILD_DEPTH_EXCEEDED`; 0 disables Agent Manager child runs. Range 0–10. See [Nested runs](effort-supervision.md#nested-runs). |
| `healthDetection.heartbeatIntervalSeconds` | seconds | 60 | Executor liveness; timer-driven and independent of agent output. |
| `healthDetection.staleThresholdSeconds` | seconds without an executor heartbeat | 1000 | Marks an executor stale before destructive recovery. |
| `healthDetection.maxRecoveryAgeSeconds` | seconds without an executor heartbeat | 1100 | Emits a recovery-owner diagnostic for a live detached child. It never kills a positively identified runner; explicit cancellation/destructive maintenance owns termination. This is not an agent work timeout. |
| `healthDetection.reconcilerIntervalSeconds` | seconds | 30 | How frequently stale executor state is examined. |
| `goalLoop.enabled` | bool | false | For codec-pipe runs with `until` and no structured result contract, read the final `GOAL-STATUS:` line after each successful invocation. Interactive runs keep their native goal. An achievement claim without observed tool success gets one verification turn if budget remains. Claims end in `pending_verification` and require independent topic checks before closure. |
| `goalLoop.maxTurns` | turns | 40 | Cap on continuations after the initial turn. Zero selects the default. Range 0–200. |
| `goalLoop.maxConsecutiveUnknown` | turns | 2 | Stop after consecutive missing or invalid status lines. Zero disables this check. Range 0–10. |
| `goalLoop.modelWindows` | map | empty | Fallback capacities in tokens by exact model ID. OpenCode first consults a fresh provider-qualified limit in its models cache when available. A smaller configured context limit takes precedence. Missing capacity disables percentage triggers. |
| `goalLoop.lowUsagePercent` | percent | 20 | If no tool succeeded, request a more ambitious continuation when generated output falls below this share of the smaller of the context window and the known model output limit. Without an output limit use the window. Without output counts compare total invocation usage to the window. Zero selects the default. |
| `goalLoop.compactPercent` | percent | 35 | At or above this share of the context window, compact before a managed follow-up. Both attached and engine goals use the last parent request including cache reads. Cumulative spend and child calls are excluded. Always restore the original prompt, explicit operator steering and latest handoff on the next turn. Zero selects the default. |

`heartbeatIntervalSeconds < staleThresholdSeconds < maxRecoveryAgeSeconds` is
required. Settings updates that violate this ordering are rejected.

The [engine goal loop](../../../../.vrooli/work/engine-goal-loop/README.md)
defaults to off. For a managed OpenCode commission, each invocation owns its
next decision. The engine records that decision before starting another turn.
The verdict's `guidance` records the effective percentages and whether the
turn showed low usage or context pressure. If dispatch is interrupted, recovery
uses those observations even if settings or model limits have changed. Current
stop controls and turn limits still apply. Recovery reuses the recorded pressure decision.
Older verdicts without guidance use current observations.

Change the threshold in Agent Manager under Settings → Orchestration →
Managed goal compaction. The default is 35%. The engine gives a repeated
step one prompt to change approach. If the same report and unchanged reads
persist through that retry, it stops with `no_progress`.

Use `agent-manager run report <id> --json` and inspect `goal_progress.loop`.
`decisions` counts recorded verdicts. `measured` counts those with both a
known window and a context reading. `pressure` counts measured decisions
meeting the threshold, including terminal ones. The context and threshold
fields describe the last measured decision. Confirm a completed compaction
in the run events before attributing a context reduction to the loop.

The passive evidence classifier v3 counts a first-met event only when the
harness records completion. A successful process exit, a prompt quoting
success, or a pending engine claim cannot supply that event. The report
omits the first-met indices when unobserved. Turn indices use distinct
provider turn IDs. Cohort averages exclude missing time or usage readings.
Research settlement still depends on the commission's evidence.

Managed OpenCode v2 host runs request a summary inside the admitted continuation.
The summary may itself consume provider tokens. The engine waits for a completed,
nonempty summary in the matching native session before sending more work.
A failed summary interrupts continuation. Inspect the compaction event before
retrying. Attached goals persist the pending request while Web Console waits
for transcript evidence. A queued request alone never proves completion.
Older versions and sandbox launches use the handoff alone.

When OpenCode reports an unavailable model before a tool action, a managed
research run can continue its recorded session with the next model in its
approved list. An expired provider key requires a different approved provider.
The launch receipt stays bound to the original session. If no eligible model
remains, inspect the provider error before commissioning another run.

A blocked report should identify the external decision after independent work
is exhausted. An empty reason or a verbatim copy of the decision placeholder
counts against the missing-verdict budget. A concrete reason stops the loop
for review. The engine does not judge whether the reported dependency is real
or authorize the action.

A park leaves the goal open while the wait owns the session. A managed
OpenCode wake checks the last measured parent request before consuming the
wait. The park tool may end the process before its own usage arrives.
Above or at the threshold, the same summary barrier applies to the wake.
The wake delivers the producer result and restates the completion contract.
The engine labels its own wake and continuation messages so they cannot
become operator steering on a later turn. Historical messages retain their
original attribution. The engine
reads prior verdicts to recover the turn count, consecutive unknowns and
whether it already challenged an unsupported completion claim. A missing
intermediate verdict or a failed verdict write stops further automatic turns.

Managed OpenCode dispatch permits a single turn when `goalLoop.enabled` is off.
The Desk can verify the original session. A successful single turn emits
`stopped` with reason `goal_loop_disabled` and zero continuations. The stop
only records the end of that invocation. Check the independent results before
settlement. The host can require the loop for admission with
`AGENT_MANAGER_REQUIRE_MANAGED_OPENCODE_GOAL_LOOP=true` (default off).

Switching off `goalLoop.enabled` leaves an admitted invocation to finish.
If its report would require another turn, the driver records
`goal_loop_disabled` and preserves the report. It checks the setting again
before compaction and at continuation admission. An in-flight dispatch can
still confirm its original activation from the matching session event.
Re-enabling the loop alone does not restart a stopped run.

The profile timeout limits one invocation. The original commission deadline
still applies across turns and waits. Expired allowances, a disabled manager
loop or an invalidated child handoff refuse a wake before consuming the wait
handle. When the registry has a producer result and the engine is disabled
or the handoff verifier is holding a worker, it saves the result with the
original wait and retries delivery with exponential backoff up to one minute.
A restart reloads the saved result without calling the producer again. The
original commission deadline ends retries. A newer wait on the same key
cannot receive the old result.

Manual wakes, changed contracts and failures with uncertain dispatch do
not trigger this retry. Check the retained run and its events before further
action. A retained handle alone does not establish that a watcher is running.

Run reads report registration for the exact producer, key and registration
time in `watcher_active`. An absent value means unknown. Registration is a
snapshot and cannot establish progress. The public handle reports a saved
delivery and whether the wait timed out via `delivery_pending` and
`wait_timed_out`. The saved result stays private.



The existing `safetyIsolation.requireApproval` field is retained in the saved
settings but is not applied during run resolution or sandbox finalization. The
Settings dialog marks this control unavailable. Sandbox application and review
instead follow the run's resolved sandbox configuration (`manualReview` and
`autoApply`). This field does not configure operation grants for starting or
managing runs.

## Role-policy catalog

An Agent Manager installed through Get More reads the role and permission
catalogs bundled with the release it is running. During an update, the new
release must load its own catalogs before Vrooli makes it current. A package
whose identity disagrees with the launched scenario fails this check.
In a checkout, the repository contract identifies the scenario folder.
The catalog overrides below take precedence in either installation.

Portable coding intent is declared in `config/role-policy-catalog.json`. Each
role contains an ordered list of `(runner, resourceRole)` references only;
Agent Manager does not keep a concrete model inventory here. At run creation,
each resource resolves its role through its own `policy resolve --json`
protocol. The persisted execution snapshot records concrete model/fallback
choices, resource policy path and digest, provenance, permission-enforcement
posture, and unavailable-candidate diagnostics.

A role may also declare ordered `browserCandidates` with the resource role
`browser.session`. Each browser candidate must use a runner already declared
for that role's ordinary execution. It is kept separate from model candidates:
the role's `managedBrowser` flag enables a fresh isolated browser for ordinary
eligible top-level runs. Explicit tool, effect and network restrictions take
precedence. A new top-level run with no saved profile or explicit role uses
the catalog's `defaultRole`. Quick Run leaves network policy at its default
unless you choose a limit. The local runner and its isolated browser have
separate network policies. Selecting localhost-only or offline explicitly
disables automatic browser access.

Agent Manager checks the run signature and live process binding when a
profileless coding agent in Web Console, a terminal or the desktop app
requests a browser. Terminal and desktop agents receive isolated access
only. A browser opens on demand. The executor and verified browser context
endpoint receive the grant receipt. General run details show the policy.

The managed default permits HTTP and HTTPS, including local sites, with a
60-minute, 1000-action, 256 MiB budget. The shipping catalog also sets
`selectedTabBrowser` to `true` on roles with `managedBrowser`. Set it to
`false` or omit it to keep the isolated browser alone. The same eligibility
checks apply to both. A run cannot enable this option through request JSON.

The default stays isolated. Requesting `profile_mode=user_attached` from
Agent Manager selects `selected-tab-default` for an eligible run. An agent
with a live Web Console conversation can request one tab there. The owner
approves the request and shares a specific tab in Chrome. The grant excludes
history, credential references and extension administration. Custom browser
modes use explicit candidates,
a saved permission profile and a bounded run grant. Device Control owns session creation
and action authorization.

| Variable | Default | Effect |
|---|---|---|
| `AGENT_MANAGER_ROLE_POLICY_CATALOG_PATH` | `config/role-policy-catalog.json` in the running package or scenario source | Selects the portable role catalog loaded and reported by Agent Manager. |
| `AGENT_MANAGER_WORKSPACE_ID` | `local` in the lifecycle manifest | Deployment-owned workspace binding copied into signed run identity claims. It is never taken from prompt text, labels, or caller environment. |

The role catalog is a readiness dependency. A failed reload keeps the prior
active revision, and only subsequent runs see a successful new revision.

Resource role responses may also carry an operator-owned `excluded_models`
list. Agent Manager snapshots that evidence with each candidate and refuses a
denied primary, explicit override, retained continuation, recovery, or
fallback before executor effects. The resource policy owns model identifiers;
Agent Manager only applies exact runner-facing and canonical identities.

For a deploy that may require binary rollback, back up the Agent Manager SQLite
database before starting the new binary. Profiles store portable `roleRef`
intent only; historical run snapshots remain the audit source for their
concrete runner/model choices. Evolving local development data is a deliberate,
one-shot maintenance operation performed while the scenario is stopped, never
a startup side effect. Catalog rollback restores the last known-good role
document, then uses `agent-manager role-policy validate` and `agent-manager
role-policy reload`; a rejected reload leaves the active digest unchanged.

## Desired-permission catalog

Global coding-agent permission intent is declared separately in
`config/permission-policy-catalog.json`. Each rule has a stable ID, portable
`bash` matcher, action, rationale, owner, target scope, and an explicit
hard-enforcement requirement. This is not a profile or workspace-sandbox
policy: it is the desired state later projected by each resource's own
`permissions plan|reconcile` adapter.

| Variable | Default | Effect |
|---|---|---|
| `AGENT_MANAGER_PERMISSION_POLICY_CATALOG_PATH` | `config/permission-policy-catalog.json` in the running package or scenario source | Selects the desired-permissions catalog. |

The catalog records exact-byte digests and reloads atomically; a rejected
reload preserves the active revision. Agent Manager may write a temporary
portable document to invoke a resource CLI, but it never reads or writes a
resource's native permission files. Global native desired permissions,
role/fallback selection, and per-run workspace-sandbox/profile restrictions
are distinct safety layers.

Agent Manager activates this catalog at startup and retains the last
reconciliation metadata in SQLite. That evidence contains catalog digests,
resource-reported fingerprints, native target paths, enforcement posture, and
per-resource outcomes; it never contains copies of native resource files. A
reconcile requires the shared explicit-human authorization signal and runs in
deterministic runner/scope order. If any resource is unavailable or fails,
the result remains auditable but is never reported as global success.

The Settings **Permissions** tab is a compact operator surface for the same
whole-document workflow: inspect status and declared rules, validate/reload,
plan/doctor, then reconcile only after explicitly confirming authorization.
It deliberately has no per-rule editor and never exposes native resource
syntax as an Agent Manager input.

Readiness treats required hard-enforcement rules more strictly than optional
resources. A catalog with no such rule remains ready even if an optional
resource is unavailable. When a rule requires hard enforcement, current
reconciliation evidence for the active catalog digest must show a native or
hook-backed resource; missing or stale evidence, or a missing enforcing
candidate, makes `/health` degraded with an actionable operator message.

Runner credentials are optional startup inputs. Agent Manager may start with
every runner unavailable; it records runner readiness through probes and
selects or rejects a runner only when a run is requested. In particular, Codex
can authenticate through its signed-in CLI session, so `OPENAI_API_KEY` is an
optional API-key alternative rather than a scenario-start prerequisite.

## Agent-conformance validation

`agent-conformance` is a read-only Test Genie phase declared by Agent Manager.
It applies only to scenarios that declare Agent Manager or own an agent-profile
file. Its L0–L4 maturity ladder checks a declared dependency that is not
explicitly disabled; every
scenario-owned profile file is declared; `profileKey` ownership and portable
`roleRef` inputs; role catalog resolution; and, at L3, narrowly detected
direct coding-agent executable spawns.
Consumers that request a portable role directly at runtime may have no
scenario-owned profile source. Direct runner/model/policy fields are rejected
as legacy inputs.

At the top rung, conformance also reads Agent Manager's permission-policy
readiness. A required hard-enforcement rule with stale, failed, or unsupported
native projection produces a blocking permission-posture finding; the phase
does not reconcile or write native permission files itself.

When `dependencies.scenarios.agent-manager.config.profiles` is present, its
schema is strict: it must declare `reconcile`, a valid `mode`, and at least one
target-relative `sources` entry. Unknown fields, duplicate or empty sources,
and disabled dependencies are rejected by both dry-run reconciliation and
conformance validation. Omit `config` entirely when a consumer makes only a
direct portable role request and owns no profile source.

The validation provider never reconciles a profile, changes permission policy,
starts a target, or writes target source. Direct-spawn detection is gating after
fleet conformance established that its narrow executable-construction patterns
do not produce false positives. Correct a finding in the owning scenario, verify with
`agent-manager profile reconcile-scenario --scenario <scenario> --dry-run`,
then rerun the phase. User-owned SQLite state is never rewritten during
startup; back it up and perform any required local-data evolution deliberately
while the scenario is stopped.

## Execution

Run-level execution behavior.

| Field | Type | Default | Range | What it controls |
|---|---|---|---|---|
| `DefaultTimeout` | `time.Duration` | 30m | 1m–4h | Maximum execution time for a run when no profile-level timeout is set. |
| `DefaultMaxTurns` | `int` | 100 | 1–1000 | Conversation-turn cap to prevent runaway loops. |
| `EventBufferSize` | `int` | 100 | 10–10000 | Events buffered before flushing. Higher = better throughput, more memory. |
| `EventFlushInterval` | `time.Duration` | 1s | 100ms–30s | How often buffered events flush. Lower = more responsive streaming, more I/O. |

## Safety

Accident prevention; these exist to prevent operator mistakes, not adversarial attacks.

| Field | Type | Default | What it controls |
|---|---|---|---|
| `RequireSandboxByDefault` | `bool` | true | All runs use the overlayfs sandbox unless explicitly overridden. |

(Plus other safety levers — see source for current set.)

## Spawn

Runner-startup serialization. The `spawn.Dispatcher` is the single entry point for starting any run (CreateRun + ResumeRun); these levers control how many runs may be in the codex bootstrap window simultaneously and how the queue behaves under burst load.

The `Dispatcher`'s startup-window cap exists because codex's bootstrap (SQLite WAL contention, rollout-file open race, in-memory writer registration) burst-fails silently when N>1 starts overlap. The default of 1 means strict serialization of *startup*, while *running* runs proceed in parallel. Lift only after the burst-test confirms the runner tolerates parallelism in your environment.

| Field | Default | Range | What it controls |
|---|---|---|---|
| `MaxStartingConcurrency` | 1 | 1–16 | How many runs may be in the codex-bootstrap window simultaneously. The default of 1 is the safe choice; lift after burst-testing. |
| `MinSpacing` | 0 | 0–30s | Minimum delay between two successive slot-acquisition events. Useful when `MaxStartingConcurrency > 1` still produces transient races. Zero disables. |
| `QueueCapacity` | auto | 0 (auto) or 1–1024 | Maximum number of runs queued (not yet started) before `Enqueue` returns `*domain.CapacityExceededError` (HTTP 429, `Resource: "spawn_queue"`). Zero auto-derives from `Concurrency.MaxConcurrentRuns * 2`. |

`CreateRunResponse` carries `queue_depth`, `active_count`, `starting_count` populated from `Dispatcher.Stats()` so UI/CLI callers see backpressure on every accept response — there is no separate stats endpoint.

When the queue is full, callers receive `domain.ErrCodeCapacityRuns`. UI should surface this as transient backpressure, not a hard failure; the caller can retry with backoff.

Tests: `internal/orchestration/spawn/dispatcher_test.go` (unit) + `internal/orchestration/integration/spawn_serialization_test.go` (full orchestrator burst gate).

## Sandbox

Run-time workspace-sandbox availability and retry bounds. These levers apply when a sandboxed run is creating a new sandbox or finalizing post-turn checkpoint/apply. They do not replace Vrooli lifecycle's bootstrap dependency startup for agent-manager.

| Field | Default | Range | What it controls |
|---|---|---|---|
| `AvailabilityCheckTimeout` | 2s | 100ms–10s | Deadline for a single provider health check before deciding workspace-sandbox is unavailable. |
| `EnsureStartTimeout` | 60s | 5s–2m | Bound for lifecycle start plus health polling when workspace-sandbox is unavailable at run time. |
| `EnsurePollInterval` | 500ms | 50ms–5s, less than `EnsureStartTimeout` | Poll cadence while waiting for workspace-sandbox health after lifecycle start. |
| `OperationMaxAttempts` | 4 | 1–8 | Maximum attempts for retryable sandbox create/checkpoint/apply transport failures. |
| `OperationInitialBackoff` | 250ms | 25ms–5s | First retry delay for transient sandbox operation failures. |
| `OperationMaxBackoff` | 2s | initial backoff–30s | Cap on exponential retry delay. |

The production `WorkspaceSandboxEnsurer` delegates startup to `vrooli --no-stale-check scenario start workspace-sandbox`, coalesces same-process ensure calls, and relies on lifecycle's scenario lock for cross-process contention.

## Workspace Sandbox provider readiness

Process health and provider admission are separate observations. An Agent
Manager process can be healthy while Workspace Sandbox is deliberately closed
for lifecycle maintenance. Read `GET /api/v1/provider-readiness` on Agent
Manager for the owner-derived admission state: `open` means accepting,
`closed` means maintenance has closed admission, and `unknown` means the
Workspace Sandbox lifecycle owner could not be verified. Readiness is returned
with `Cache-Control: no-store`; `/api/v1/health` remains the process and service
health view.

Run launch preflight refuses a known `closed` state before dispatch. An
`unknown` observation does not claim admission is closed; the Workspace Sandbox
process-dispatch fence remains authoritative and its maintenance refusal is
still classified if closure races with preflight.

## Observability

Structured-logging output. Logging is centralised in `internal/orchestration/obs`; these levers feed `obs.Init` at server startup. The set is deliberately tiny — log shape is a contract, not a control surface.

| Field | Default | Allowed values | What it controls |
|---|---|---|---|
| `LogFormat` | `text` | `text`, `json` | Selects the slog handler. Use `text` in development for human readability; `json` in production for log aggregators. |
| `LogLevel` | `info` | `debug`, `info`, `warn`, `error` | Minimum slog level to emit. Lower = noisier, useful when reproducing a spawn-bootstrap failure; higher = cleaner steady-state logs. |

Stable log keys are declared as constants in `internal/orchestration/obs/log.go` (`KeyRunID`, `KeyRunMode`, `KeyPhase`, …). Adding a new key is a contract change — never log ad-hoc string keys.

## Heartbeat

Run-lifecycle cadence. The single home for the deferred-finalize teardown timeout, run-progress heartbeat interval, agent-idle threshold, and runner-signal grace period.

| Field | Default | What it controls |
|---|---|---|
| `RunHeartbeatInterval` | 15s | How often the executor pings `Run.LastHeartbeat`. The reconciler uses this + StaleThreshold to detect stalled runs. |
| `CheckpointInterval` | 1m | How often the checkpoint store is saved. |
| `TeardownTimeout` | 30s | Bound on `Finalize`'s detached HTTP teardown context. The 2026-04-28 mount-leak gate. |
| `AgentIdleThreshold` | (per-runner) | How long the runner can be silent before idle warnings fire. |
| `RunnerSignalGracePeriod` | (per-runner) | Wait between SIGTERM and SIGKILL when stopping a runner. |

## Recovery

Transcript-tail and resume-after-restart cadence. Drives `Reconciler.startTailer` and `RecoverInFlightRuns`.

Run state is stored below the routed durable state root in `runs/<run-id>`.
Agent Manager validates this root before admitting work: it must resolve to an
absolute writable directory outside process-ephemeral filesystems (`/tmp`,
`literal:/var/tmp`, `/run`, and `/dev/shm`). A restart reopens existing metadata and
cursors; it does not recreate them. Host power loss remains dependent on the
durable storage provider and runner/session evidence.

| Field | Default | What it controls |
|---|---|---|
| `TranscriptTailInterval` | 100ms | How often the recovery tailer polls the transcript file for new lines. |
| `RunStateRetentionDays` | 7 | How long terminal (complete, failed, cancelled, unknown) run-state directories are kept on disk. Downloaded runner caches inside them (Codex plugin catalog and curated plugin bundles) are removed one hour after the run ends. |
| `StaleRunStateRetentionDays` | 30 | How long an untouched `needs_review` run keeps its run-state directory; past it a continuation starts a fresh session. Parked runs are never swept. `0` disables. |
| `EventRetentionDays` | 30 | Age after which events of non-imported runs with a completed read-model projection are deleted. Events whose run row no longer exists are deleted at the same age. Imported runs are never age-deleted: they are the conversation-recall corpus. |
| `ImportedToolCompactionDays` | 30 | Age after which imported `tool_call` and `tool_result` payloads are compacted in place to a head and tail excerpt with the original byte count and sha256. Prose is never compacted. Each rewrite queues a conversation-search reindex. `0` disables. |
| `ImportedToolCompactionMinBytes` | 4096 | Stored payload size above which an imported tool event is compacted; each compacted value keeps a quarter of it at the head and a quarter at the tail. |

## Transcript import

The Transcript Indexer (`api/internal/transcriptindex`) captures every harness
transcript on the host by file identity (device and inode). It always reads the
built-in roots: `~/.codex/sessions`, `~/.claude/projects` (including
`<session>/subagents/*.jsonl` sidechains), the per-session web-console Codex
homes (`~/.vrooli/state/vrooli/web-console/sessions/codex/<session>/sessions`)
and Agent Manager run homes (`<run-state-root>/<run>/{runtime/,}codex/sessions`,
`.../claude/projects`). Each tick stats every file, reads changed files from
their stored offset newest change first, and is bounded to 512 MiB of reading,
so the first start back-fills all history across ticks. The `import-sweep`
CLI/REST call runs one tick now and returns its summary.

Rules the indexer applies:

- **One reader per file.** Files under a run home, and the transcript path an
  interactive run tails, are registered as run-owned: the run records their
  events and quota readings, and the indexer records only their usage
  summaries (`transcript_usage`), keyed to that run. Every other file is read
  only by the indexer. Usage attribution reads `transcript_usage` alone.
- **Durable facts.** Non-text work read after a file's newest usage report
  (images, searches, tool calls) is saved with the file's offset and attached
  to the next report after a restart.
- **One run per top-level file.** Codex fork rollouts
  (`rollout-<ts>-<parent>_<child>.jsonl`) and Claude sidechains get their own
  run, a child (`parentRunId`) of the parent file's run.
- **Status.** An external run is `running` while its file grew in the last
  10 minutes and `complete` after that. Imported runs never hold dispatch
  capacity and are skipped by process liveness.
- **Rewrites.** A file that shrank, changed its first 4 KiB, or was replaced at
  the same path (new inode) is re-read from offset 0 under the same run.
- **Parser versions.** Each file row records the version of the events its
  parser derived (`parser_version`; a codec declares it through
  `runner.TranscriptVersioner`, Codex in `codecs/codex_rollout.go`). A codec
  change that makes the same lines produce different events bumps it. A recall
  file read by an older version is then re-imported in the background: its
  run's events are dropped and the file is re-read from offset 0 under the same
  run, so nothing is duplicated, and the projection sweep re-derives its facts.
  Re-imports run newest change first and start at most 64 MiB of files per
  tick (at least one). Files outside recall have no stored events and are not
  re-imported. No operator command is involved.

| Field | Default | What it controls |
|---|---|---|
| `Interval` | 1m | Tick interval. Range 1m–24h. Env: `AGENT_MANAGER_TRANSCRIPT_IMPORT_INTERVAL` (a Go duration). |
| `ScanRoots` | none | Additional transcript directories, each an absolute path (leading `~` expands to the home dir). Read in addition to the built-in roots; a root inside a built-in root is ignored so no file is read twice. Env: `AGENT_MANAGER_TRANSCRIPT_IMPORT_SCAN_ROOTS` (comma-separated paths). |
| `Storage.ImportedCorpusMaxBytes` | 4 GiB | Recall budget: full events and search documents of indexed runs, measured on those rows alone. Recall is written only for files modified in the last 30 days. Over budget, the least recently active files lose recall; usage summaries and quota observations stay. `0` keeps summaries only. Env: `AGENT_MANAGER_STORAGE_IMPORTED_CORPUS_MAX_BYTES`. |

## Operator signals

| Variable | Default | Effect |
|---|---|---|
| `AGENT_MANAGER_OPERATOR_SIGNALS` | on | `off`, `0`, `false`, `no` or `disabled` is the off switch for operator-signal classification (reported failure, correction, frustration, satisfaction). The job reads no run events and sends nothing to a model; `usage.operator_signals` answers "switched off"; the outcome ledger stops reading new labels. Read on every pass, set in the environment of the API process and restart to apply. Stored labels (no message text) stay until purged. Privacy and limits: [Operator signals](operational-stats.md#operator-signals-usageoperator_signals). |

## Delegable operator switches

Three Agent Manager writes are operator decisions that a host may choose to
delegate to a verified agent for its own control plane. Each is off unless set
to a truthy value (`1`, `true`, `yes`, `on`); unset, `0`, `false`, `no`, `off`
and anything else leave it operator-only. Read on each request, set in the API
process environment and restart to apply.

| Variable | Default | Effect when truthy |
|---|---|---|
| `AGENT_MANAGER_ALLOW_AGENT_PERMISSION_POLICY` | off | A verified agent may reload and reconcile the shared coding-agent permission catalog. Off because an agent that rewrites its own permission files is disarming itself. |
| `AGENT_MANAGER_ALLOW_AGENT_PROFILE_RECONCILE` | off | A verified agent may reconcile a scenario's declared agent profiles (`POST /api/v1/profiles/reconcile-scenario`). Off because a profile fixes the runner, model and sandbox an agent runs under. |
| `AGENT_MANAGER_ALLOW_AGENT_ORCHESTRATION_SETTINGS` | off | A verified agent may write the live orchestration settings (run-execution levers, including `goalLoop`). Off because a lever changes how every future run behaves. |

## Scanner

Buffer ceilings for stdout and transcript readers. Higher = handles bigger lines without truncation, more memory.

| Field | Default | What it controls |
|---|---|---|
| `StdoutBufferSize` | 10MB | Maximum line length the runner stdout scanner can hold. |
| `TranscriptBufferSize` | 10MB | Same, for transcript replay. |

## Diagnostics

Heuristic windows used by `phases.ValidateRunOutcome` and stderr truncation.

| Field | Default | What it controls |
|---|---|---|
| `LaunchFailedMaxDuration` | 2s | Sub-2s sandboxed runs with zero message events get demoted to `SANDBOX_LAUNCH_FAILED`. Pin this when bwrap chdir failures masquerade as success. |
| `RateLimitTruncate` | 512B | How much error-message text is preserved in rate-limit warnings. |

## Workflow

The completion-nudge queue that drives workflow executions forward as their runs finish, so no consumer polls. See [`../internal/TEMPORAL-FLOWS.md`](../internal/TEMPORAL-FLOWS.md) (the "Workflow completion nudge + blocking wait" flow).

| Field | Default | What it controls |
|---|---|---|
| `NudgeWorkers` | 4 | Concurrent goroutines draining the nudge queue. Distinct executions drive in parallel; concurrent drives of one execution are CAS-safe. Range 1–32. |
| `NudgeDriveTimeout` | 5m | Bound on a single nudge-triggered drive; detached from any request context. Range 5s–10m. |

The `WaitWorkflowExecution` RPC timeout is per-request (`timeout_seconds`, 0 = block until terminal), not a lever.

## Workflow-runtime controls

Workflow budgets are authored controls owned by the scenario that owns the
definition. There is intentionally no implicit runtime default: every value is
required, finite, and positive, so omission is a validation error. Agent
Manager owns immutable safety ceilings; changing a ceiling is a contract review
rather than an environment tweak. This keeps a reconciled definition equally
bounded after restart and on every deployment.

| Authored field | Default | Valid range | Authoritative owner |
|---|---:|---:|---|
| `wallTimeSeconds` | none (required) | 1–86,400 | Scenario workflow author |
| `maxTurns` | none (required) | 1–1,000 | Scenario workflow author |
| `maxTokens` | none (required) | 1–10,000,000 | Scenario workflow author |
| `maxChargeMicroUsd` | none (required) | >0–10,000,000,000 (micro-USD) | Scenario workflow author |
| `maxNodeAttempts` | none (required) | 1–10,000 | Scenario workflow author |
| `maxChildren` | none (required) | 1–1,000 | Scenario workflow author |
| `maxConcurrency` | none (required) | 1–64 | Scenario workflow author |
| `maxRecursion` | none (required) | 1–16 | Scenario workflow author |
| `maxRetries` | none (required) | 1–100 | Scenario workflow author |
| `maxWaitSeconds` | none (required) | 1–86,400 | Scenario workflow author |
| edge `maxTraversals` | 0 only for acyclic edges; required for cycle edges | 0–10,000 | Scenario workflow author |

Runtime semantics are fixed: wall time is measured from the durable execution
creation timestamp; wait time consumes neither turns nor tokens; parallel
dispatch never exceeds `maxConcurrency`; child consumption rolls into the
parent budget tree; retry and recursion checks occur before dispatch; and an
exceeded bound produces a typed terminal reason instead of silent truncation.
Catalog validation rejects a definition above any ceiling before activation.

| Control group | Safety rule |
|---|---|
| Result selection | No confidence percentage; weak evidence abstains and extraction output is always locally revalidated. |
| Bindings | Selected items and serialized bytes are bounded; overflow fails with a typed diagnostic and full transcript selection is unsupported. |
| Structured output | Source, schema, candidate, depth, and diagnostics are bounded; secrets are redacted from diagnostics. |

The V1 structured-output bounds are currently contract constants: 32 KiB
canonical schema, depth 32, 64 KiB selected source, 64 KiB candidate, and 8 KiB
diagnostic message. Unknown keywords are rejected. Remote/dynamic references,
recursive schemas, unevaluated keywords, and custom validation code are not
supported. These are safety boundaries rather than runtime operator knobs;
changing them requires a ResultSpec contract review.

`extractionMode` defaults to `deterministic_only`. A caller may explicitly set
`constrained_fallback`; its blank role defaults to the portable
`extract.structured` role. Agent Manager core does not select an Ollama model or
consumer-specific categories. If no extractor adapter is wired, fallback
degrades to the durable `abstained` outcome.

Node-local execution choices are authored contract data, not operator tunables:
a node must say `fresh_run` with its own profile/role or `continue` with a named
prior conversation. There is deliberately no workflow-wide default profile or
implicit conversation-reuse switch.

## Scenario-owned workflow sources

Consumers declare workflow desired state alongside profiles in their Agent
Manager dependency configuration:

```json
{
  "profiles": {"reconcile": true, "mode": "update_if_unmodified", "sources": [".vrooli/agent-profiles/default.json"]},
  "workflows": {"reconcile": true, "sources": [".vrooli/agent-workflows/review.json"]}
}
```

Workflow paths must be unique, relative, symlink-contained regular files no
larger than 256 KiB. `agent-manager workflow validate --file <path>` validates
one document without catalog access. `workflow plan` and
`workflow reconcile-scenario --dry-run` validate all manifest sources without
writes. `workflow reconcile-scenario` and `workflow reload` atomically activate
the complete valid source set; a failed reload preserves the prior revision.
`workflow list`, `get`, and `explain` expose provenance and definitions by
owner/key or digest.

## Retention split

`Storage.EventRetentionDays` controls only the raw `run_events` log (30 days
in production, 7 in development). Those rows can contain full tool output and
are reclaimed in bounded batches by the reconciler. Durable invocation facts,
run summaries, command facts, self-report spans, and watermarks
are not retention targets and remain queryable after their source events are
removed.

An event is eligible only after the same atomic projection transaction marks
its run `projection_complete`. If that marker is absent or incomplete, the
reconciler keeps the event regardless of age; retention can therefore lag but
cannot erase evidence before its derived projection commits.

## Adding a new lever

1. Pick the section that owns the behavior. If none fits, add a new section type.
2. Add the field with a doc comment that names the trade-off (higher vs lower) and the valid range.
3. Wire it into `DefaultLevers()` with the production-realistic default that matches the literal it replaces.
4. Add a `Validate()` clause if the field has bounds.
5. Replace every literal use of the old constant with `levers.<Section>.<Field>`.
6. Update this document.

The greenfield rule applies: literal constants are deleted in the same commit that introduces the lever — no `// was 60 * time.Minute` comments left behind.

## Supervision policy lifecycle

Supervision policy is versioned data, not an environment lever. A watch copies
the active version into its immutable `WatchSpec` when it is created. A later
promotion affects only new watches. The schema is
`.vrooli/supervision-policy.schema.json`; the API rejects duplicate versions
whose canonical digest differs.

Use the typed Agent Manager policy operations in this order:

1. Create a candidate that names its predecessor.
2. Record labelled intervention outcomes with stable idempotency keys.
3. Evaluate offline replay and a bounded rollout.
4. Review the false-positive, false-negative, completion-impact, and safety counts.
5. Promote with an authenticated owner token only when both gates pass.

Promotion never expands runtime authority. The evaluator filters its symbolic
recommendation through the candidate's `allowed_actions`, and the action
service independently enforces identity, target, state, cooldown, maximum
count, and the non-waivable validation gate. Source Ledger receives a bounded
projection; an outage is returned as `degradation_reason` after Agent Manager
has committed the canonical outcome.

Reject a candidate with a durable reason when its evidence is inadequate. To
undo a bad active version, call the typed rollback operation; it marks the
active record `rolled_back` and reactivates its recorded predecessor. For an
incident, set policy control to disabled with a reason. Disabled evaluation
returns `unavailable/observe` and retains the watch cursor, so recovery replays
the same evidence. Re-enable only after the operator has captured the incident
and selected a safe active policy.


### Executable evidence and assessment

`agent-manager watch policy-candidate --policy-file <json>` creates immutable
policy data and resolves and retains Program Runtime's SHA-256 artifact digest
before admitting the candidate. This freezes its contract, Python source and
output schema before prospective holdout collection. Bootstrap policies bind at
first evaluation. Every later run
supplies that expected digest; changed bytes require a new policy version.
Program Runtime retains validated declared artifacts by digest in its library.
A pinned execution can use its archived contract, source and output schema after
source edits or a restart. Missing historical artifacts remain unavailable.
The evaluator also binds the effective AI Gateway provider, model and applied
sampling parameters on first inference; drift returns unavailable. A provider's
mutable model alias is not proof of identical underlying model weights.

A decision, metadata-only replay input, cursor advance, and per-child unassessed
outcome commit together. Action requests attach to that decision and produce
unassessed intervention observations. Use `watch policy-assess --outcome-file`
to append an evidence-bearing assessment that supersedes the exact observation.
An executed action is not evidence of benefit. Source Ledger projection retries
use the original outcome identity; a projection outage does not erase it.

`watch policy-evaluate --version` compares candidate and incumbent against the
same prospective held-out families: families first watched under the incumbent
after candidate creation. It selects at most the newest 200 assessed records,
deduplicates decisions, and has a two-minute budget. At least 20 decisions from
five independent families, both signal classes, no safety violation and no
increase in classification errors are required. The response names the incumbent,
selection rule, family count and both error counts. These cohorts must not be used
to tune the frozen candidate; a revised policy needs a new version and new cohorts.

After a passing comparison, explicitly creating a watch with the candidate version
admits a bounded rollout. Agent Manager reserves at most five distinct families
atomically. Existing family admissions survive retries and assessment updates.
Five independently admitted families with assessed outcomes and explicitly measured
completion impact are required for the rollout gate. Impact averages weight families
equally; unmeasured zero is excluded. Caller-supplied rollout counts are rejected.
Do not count a synthetic test family as operator-use evidence or interpret a
nonnegative association as a causal estimate of intervention benefit.

Unavailable evaluation cannot authorize promotion. New assessments invalidate
cached gates; a corpus changed during replay must be evaluated again. Promotion
also rejects a comparison against an incumbent that has since changed. The
scheduler prunes expired outcome/replay references and orphaned input snapshots
hourly and at startup. Outcome retention defaults to 180 days.

Use `watch policy-promote`, `policy-reject`, `policy-rollback`, and
`policy-disable` for the authenticated owner operations. Existing watches retain
their policy, and another watch cannot change a family's pinned policy. Deploy
the Program Runtime digest contract before the new Agent Manager evaluator;
an old runtime cannot satisfy its identity requirement.
