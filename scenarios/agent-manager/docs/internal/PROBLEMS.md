# Problems & Known Issues: agent-manager

## Open Issues

### Maintenance, restart and startup readiness

For an authorized ordinary Agent Manager replacement, use `make restart` or
`vrooli scenario restart agent-manager`. The control plane builds a stale
replacement before stopping the serving instance and preserves detached API
executors during the restart. Persistent Web Console sessions and durable run
recovery remain owned by their existing services. Inspect readiness and the
original run IDs afterward; a healthy process alone does not prove recovered work.

Do not require Agent Manager to drain or fence itself for this restart. The
control plane deliberately removed that circular dependency. A force flag,
`--local-owner` credential, a new human grant, and manual admission closure are
not additional prerequisites for ordinary operator-authorized restart. This does
not authorize stopping runs, destructive maintenance, or restarting dependency
parents. See [runner recovery](../runner-transcript-recovery.md) for the receiving
checks and the limitations of durable transcripts.

On 2026-11-03, two ordinary live restarts retained the Web Console and harness
session identities for all 23 captured attached records. A startup replay
conflict on six read-only imported records was traced to importing historical
`running` status into managed-run recovery; startup and manual recovery now
leave those imports with their external owner. A separate restart delay came
from an optional Ollama ensure after the stop; dependency observation now runs
before the stop, and an unavailable optional resource is reported as degraded
without starting it or pulling models. Restart evidence is retained in the
research home under `topics/experiment-operations/runs/research-direction-validation-attention-20261101/evidence/agent-manager-restart-20261103.json`.
Matching session identities do not prove useful progress for every run.

Standalone setup/dependency rebuild and operations that do require an owner
maintenance proof retain their own control-plane gates. Do not transfer the
restart exception to those operations. The maintenance API reports admission,
revision, durable work and physical executor inventory. Unknown or partial scope
is not a drained proof; terminal accounting does not exclude a live process.
Its host-scope observation comes from `vrooli runtime executor-scope --json`,
not a private host walker. A closed gate or complete inventory establishes safety,
not authority. Preserve canonical verified-human requirements on explicit
maintenance begin/drain/resume; do not impersonate a human to obtain such a proof.

Source owners: `internal/lifecycle/lifecycle.go` (restart/build ordering),
`internal/lifecycle/provider_fence.go` (provider fence), and the teardown owner
with `TestAgentManagerRestartPreservesDetachedExecutorTree` and
`TestAgentManagerRestartDoesNotRequireOwnerMaintenance`. A normal stop has a
different teardown contract and is not a substitute for restart.

Startup recovery runs asynchronously with per-step 30-second contexts. `/health`
is HTTP200 with `readiness=false` while initializing; `/api/v1/health` and the
Connect Health RPC remain unavailable until ready. Rebuildable historical
accounting/statistics and other-scenario declaration failures remain health
findings, not permanent global readiness failures. Required ownership and AM
self-declaration recovery remain readiness-gated. Expected security lifecycle
refusals are operating findings, not liveness failures; the refusal guard stays
unchanged. These distinctions do not claim useful recovered-work progress or
complete unknown accounting under the effort recovery completion gate.

Deterministic maintenance tests cover concurrent admission, preserving work on
timeout, abrupt-process restart, resting review/history, false-FAILED executors,
unknown physical scopes, root-lock ordering/persistence, and initializing versus
ready. Live lifecycle adoption and complete host-scope exclusion are separate
owner integration obligations, not implied by these local tests.

Focused validation checkpoint (2026-09-12 15:51 UTC): the following checks pass
after main restored generated AM/PM contracts. The historical-readiness regression
was red before the classification repair. No shared owner was restarted.

```bash
cd scenarios/agent-manager/api
go test ./internal/maintenance -race -count=1 -timeout=60s
go test . -run '^TestRouter(MountsDurableMaintenance|ReportsInitializing)' -race -count=1 -timeout=60s
go test ./internal/orchestration -run '^(TestMaintenance|TestContinuationAccepted|TestParkRun_AndWake|TestWakeRun_Concurrent)' -race -count=1 -timeout=60s
go test ./internal/wiring -run '^TestLifecycleRefusals' -race -count=1 -timeout=60s
go build ./...
cd ../cli
go test . -run '^TestMaintenanceCLI' -race -count=1 -timeout=60s
go build ./...
```

Follow-up regressions reproduced a CLI evidence loss: the shared client returns
503 bodies through `APIError.RawResponse`, while maintenance read only the nil
response bytes. The CLI now displays the bounded error-envelope state (closed
revision, inventory and unknown evidence) in JSON and human output, retaining a
nonzero exit. Missing state never becomes a fabricated open revision zero.
Decode/output is capped at 256 KiB.

The imported-history regression also reproduced a false logical blocker.
Explicit `execution_mode=imported` is a read-only projection even if historical
status is `unknown` or `running`; it must not count as admitted work or contribute
retained historical PIDs to AM's physical inventory. An imported row claiming
active finalization is an ownership contradiction and must remain explicit
unknown, not empty proof. Managed and legacy unknowns, positive managed terminal
executor evidence, and managed active finalization remain in scope. Tests retain
every historical row. A private workflow continuation
now has a focused test through successful mock-runner completion while admission
stays closed; a new explicit continuation of the same run remains refused.

Final owner-client checkpoint: the complete maintenance package passes with
`-race`, including 16,384 exact executor identities and a 10,811-reference SQL
inventory under the unchanged observation deadline. Router, scoped admission /
continuation, wiring, and CLI maintenance race regressions pass; API and CLI
`go build ./...` pass. Red-to-green evidence covers imported retained PIDs, the
old 128-reference client limit, repeated SQL-page deadline exhaustion, and
canonical CLI help. Help now shows required begin reason (1-512 bytes), resume
revision, drain timeout bounds, and optional explicit local-owner authentication.

#### Host process identity read failures are scoped by PID — 2026-11-13

`agent-manager maintenance status` reported an incomplete host identity inventory
for completed attached run `fffeb356-0fe7-4545-88ba-c8b75d6221c1` when an
unrelated host PID (469254) had an unreadable environment. The executor-scope
observer now retains per-PID identity failures and continues the bounded table
scan. Unrelated failures no longer block an exact attached-key, established
containment, and cgroup-gone absence proof; an unreadable target PID or a failed
process-table read remains unknown. Regressions cover both outcomes and ensure
the environment read error is not exposed. Each process-table pass still reads
every live identity, now through a fixed 16-worker pool; exact lease
revalidation and provenance queries use bounded batches. A 1,200-process
fixture with delayed reads and 25% unreadable identities completes under the
existing four-second deadline. An 8,194-reference fixture with 130 attached
gone proofs uses four lease snapshots and one provenance lookup per page.
`go test ./internal/maintenance -count=1` and
`go test -race ./internal/maintenance -count=1` pass. No live run or process
records were changed.

At main's 16:36 live cut, three `swarm-manager/goal-session-drain` executions
remain cancelling: `391b1e6d-3b4b-40ef-9256-356cfb3183c9`,
`e0353446-ad61-40ab-8551-362281c0d8cc`, and
`f5bb29d2-6f27-427c-bb44-57685a24eb2a`. Read-only joins show one dispatched
fresh-run attempt each, `child_finalization_pending`, terminal children with
PID0, and incomplete parent accounting / unmeasured charge. The owning path is
`orchestration/workflow_execution.go::RecoverWorkflowExecutions` through
`cleanupWorkflowChildren`, then
`workflowruntime/engine.go::recordCleanupDisposition` and
`engine_cleanup_accounting.go::rebuildOrdinaryUsage`. Operator cancellation
explicitly requires original accounting even during recovery. This is an owner
accounting reconciliation boundary, not authority to hide cancelling workflows
in maintenance or fabricate zero usage. No workflow or run rows were changed.

#### Terminal receipt filtering correction — 2026-09-12

Scoped W3 repair, following the owner's instruction to supersede only samples
before an authoritative receipt. Two hypotheses were confirmed independently:
the projection's `i != selectedIndex` predicate removed later usage/charges, and
the meter's latched terminal-authority flag accepted later unfinished usage as
settled even after that filtering predicate was corrected. The regression was
red for later usage, unpriced charge and positive metered charge; correcting
only the predicate left the later-usage assertion red.

The projection now suppresses only earlier samples in the same invocation.
Later usage withdraws terminal authority until another authoritative receipt;
later unpriced charges remain unknown, positive charges remain measured, and
invalid later accounting remains an error. Original event objects and history
are unchanged. No codec, maintenance-safety policy or live state was changed
for this correction. Strict cancellation accounting remains required.

Focused regression and adjacent original-receipt recovery validation:

```bash
cd scenarios/agent-manager/api
go test ./internal/orchestration -run '^(TestWorkflowTerminalReceipt|TestWorkflowReceipt|TestContinuationReceipt|TestWorkflowMeter|TestWorkflowRecoveryReconcilesOriginalNativeTerminalReceipt)' -race -count=1 -timeout=90s
go build ./...
```

### OpenCode provider/session isolation and supervision recovery — 2026-09-12

The managed USI failure was not evidence of exhausted OpenRouter credit.
Interactive OpenCode explicitly selected OpenRouter through global `model` and
`small_model`; managed USI explicitly selected the Go subscription. Private
`XDG_DATA_HOME` isolated sessions but originally omitted the provider-auth link.
The earlier link repair is retained. This follow-up honors a selected inherited
data root without borrowing a different store's login, refreshes only the link,
and reads failure logs from the affected run's data directory. Credential bytes
remain in their owner store, and terminal skill cleanup preserves sessions.
Focused credential-root, replay and log-classification regressions pass.

Normal lifecycle adoption completed under
`startop-dfc66e8e0833bf53dbe40f3be080d12b` at 13:44:39 UTC. USI subsequently
launched fresh attempt 41, run `45871a66-b5a7-4af0-b9a6-4897e94771f4`, with the
pinned Go model and nine successful tool calls at the observation cut. Its live
report had not populated actual-model or final usage; do not treat those fields
as zero or a completed qualification. Old unusable sessions were not continued.

Supervision now observes bounded declared resolution-source hashes and legacy
operator answers, separates observation roles from business runtime and permits
explicitly granted failed-run CONTINUE with a session and recovery hypothesis.
It does not synthesize a new session, start a shell driver, or derive grants from
files. Missing-session pre-admission qualification and recurring legacy-driver
control/grant integration remain owner work. See the cross-owner contract in
[effort-supervision.md](../reference/effort-supervision.md#authority).

Restart also reconfirmed slow synchronous historical recovery before HTTP
readiness (`main.go::startRecovery`); terminal-accounting warnings were retained,
not erased to make startup green. Prior investigation already recorded this
startup ordering in imported run `2b1afd7c-d98f-42ce-af96-8a9c949ef5b9`, event
`71b80d01-2d20-4c96-b17b-abb9630c2ac3`. Reuse that evidence for owner repair;
do not infer this turn introduced the historical recovery debt.

### Continuation credential generation — 2026-09-12

Effort-supervision's disposable directive was delivered but its target's signed
acknowledgment was refused as unauthenticated. A realistic continuation regression
reproduced `identity token has been revoked`: minting replaced the credential hash
but retained the previous turn's revocation timestamp. Fresh-run assessment worked,
which falsified a broad Codex shell-environment failure.

The identity phase now gives each mint a distinct generation, persists its hash
with cleared prior-generation revocation, and preserves owner/scopes. Terminal
continuations revoke that fresh credential; parked handling remains separate.
Tests prove old credentials remain invalid, the fresh credential works during the
turn, terminal use is rejected, and same-second issuance cannot revive an old token.
Focused continuation/park/verification, identity/phase suites and race regressions
pass. See `continue_env_identity_test.go` and `phases/identity_test.go`.

Status: repaired and live-qualified for the bounded continuation case. After
normal lifecycle adoption, run `3795a4d0-0ef7-45d4-a093-58c1361d7e5d` accepted
the original directive `25755827-b98e-4a95-9e76-e5deda8aa23d` using its own
signed identity (revision 4, `ACCEPTED`). No operator token or second directive
was substituted. This is not general crash
recovery or autonomous business-steering certification.

### Swarm engagement budget qualification — 2026-09-08

Prior evidence: Swarm's contract-development readiness review identified
post-child token accounting as insufficient for approved aggregate ceilings
(`scenarios/swarm-manager/docs/concepts/ARCHITECTURE.md`). This pass tested two
competing causes: missing child usage versus admission paths ignoring known usage.

Three deterministic regressions failed before the fix: an invalid structured
result at the token limit scheduled a repair; a node with a 50-turn/1000-second
allowance received it despite only 10 turns/10 seconds remaining; and an exact
token-limit result could lead into another agent node. Directly supplying usage
confirmed control-flow/admission gaps, not missing metering, in those cases.

The sequential interpreter now checks known spend before new work and before
repair, retains actual overrun usage, and clips supported child turn/time limits
to the remaining workflow allowance. Valid exact-limit completion is distinct
from permission to start more work. An owner-issued `WorkflowEngagementGrant`
is now admitted only when it narrows the pinned declaration, persisted with the
execution, reapplied after restart, and protected against idempotency mutation.
The grant is exposed in the operator execution projection. The entire
`internal/workflowruntime` package passes, including `-race`; see
`engine_budget_admission_test.go` and `engagement_grant_test.go`.

Still unqualified: hard in-flight token/charge ceilings, unknown/live usage,
concurrent-child reservations, nested workflow allowance inheritance, Swarm
per-engagement dispatch fencing, native-goal/fallback continuation, and
provider-owned terminal evidence. The existing workflow revision budget is not
by itself a Swarm engagement reservation. Do not enable contract-development
launch based solely on this repair. These changes were not activated by
restarting Agent Manager's shared live service.

Scoped Test Genie unit run `20260909-002357-03cecc07` returned FAIL, reporting
execution-readiness, architecture and coverage findings. This pass does not
attribute those broader findings to the admission repair or claim a clean
scenario certificate from the passing workflow-runtime tests.

### P-013: Some evidence planes are intentionally unavailable without runtime signals (2026-08-04)
**Severity**: Medium
**Description**: Transcript evidence is now fully governed and replayable, but
receipt joins only become confident when the target scenario emits a matching
receipt. Meta-optimization coverage cells also report observed adherence as
unavailable until an Agent Manager adherence reader is configured; they must
not infer adherence from declared skills or from transcript command names.
Optional provider credentials remain absent in the local validation environment,
so model-backed investigation reruns cannot be treated as measured reasoning
quality.
**Mitigation**: Every unavailable surface carries an explicit reason and keeps
its denominator/omitted/unmatched counts. Native and imported receipt
availability remain separate. Deterministic friction and evidence-quality
signals are still validated without inventing model conclusions.
**Status**: Deliberate honesty boundary; add the runtime readers and provider
credentials before claiming those measurements are available.

### R-007: Dead scope-lock code pretended to serialize editors (resolved 2026-09-02)
**Symptom**: On 2026-09-02 one agent session deleted another's tolerance
table and tests within minutes of their creation; nothing on the host could
say which sessions were editing the tree.
**Root cause**: `LockRepository`, `LockManager`, `domain.ScopeLock` and the
`scope_locks` table were unwired dead code: the orchestrator held a `locks`
field no caller ever set, so the lock surface read as a capability while
serializing nothing. The launcher also never sent a working directory, so the
`runs` row could not name a tree.
**Fix**: The lock repository, manager, domain type, validation, table and
tests were deleted. Visibility now lives where the process does: the launcher
records an editor lease (tree, scope, pid, claims) in the control plane's
runtime registry, sends `working_dir` and `scope` at attach, and advisory
claims name an overlapping holder at launch (`docs/reference/agent-sessions.md`).
**Validation**: `TestLauncherSendsWorkingDirAndScope` and
`TestClaimOverlapNamesHolderAndContinues` (`packages/cli-core/cliutil`);
`TestEditorLeaseExpiresOnlyOnProofOfDeath` (`internal/scenarioruntime`);
agent-manager's domain and database suites pass without the lock code.

### R-006: Installed resource policy CLIs lagged the repository schema (resolved 2026-08-04)
**Symptom**: Investigation creation returned HTTP 400 because every
`code.smart` runner candidate failed resource-role preflight with only
`exit status 1` exposed in the API error.
**Root cause**: The installed `resource-codex`, `resource-claude-code`,
`resource-opencode`, and `resource-grok` binaries predated the resource policy
catalog's `model_aliases` field and rejected the current JSON before emitting a
role response. Agent Manager's resolver also discarded the command diagnostic
when classifying the non-zero exit.
**Fix**: Reinstalled all four resource CLIs through `vrooli resource install`,
added a bounded command-diagnostic suffix to resource-resolution errors, and
added a regression test covering the `unknown field "model_aliases"` failure.
**Validation**: All four installed CLIs resolve `code.smart`; the live
investigation run `8e868f7c-7565-4b06-bec9-335081b125b7` passed preflight,
selected Codex `gpt-5.6-sol`, completed with a schema-valid structured result,
and required only the expected manual review. Agent Manager API tests and all
four resource CLI test suites pass.

### P-014: Imported-run persistence nullability defects resolved (2026-08-04)
**Severity**: High (resolved)
**Description**: Full-corpus adoption exposed two empty-value defects that
native runs did not exercise: `runs.canary_arm` and
`invocation_read_model_watermarks.last_event_at` were bound as SQL NULL while
their durable schemas require non-NULL values.
**Mitigation**: Empty canary arms are bound as explicit empty strings, and an
empty projection uses its projection timestamp as the watermark time. Focused
regression tests cover both paths; the governed corpus was re-synced and
projection-refreshed after the fixes.
**Status**: Resolved and validated against the live corpus.

### P-010: Historical analytics are bounded by read-model coverage (2026-08-02)
**Severity**: Medium
**Description**: Stats measures are projection-backed and report validity,
source window, filters, and history floor. Runs older than the available
read-model window cannot be presented as complete history.
**Mitigation**: The Stats page defaults to a seven-day window, displays the
earliest available read-model timestamp and outside-history run count, and
keeps legacy operational health endpoints separate from analytical measures.
Rebuild retained invocation evidence before making historical comparisons.
**Status**: Deliberate durability boundary; full-history reconstruction remains
dependent on retained source events.

### P-011: Subscription charge allocation is not automatic (2026-08-02)
**Severity**: Medium
**Description**: Runner billing declarations and subscription periods are
available, but a subscription fee is not silently allocated across workloads
or runs. Allocation requests without an explicit basis are rejected.
**Mitigation**: Inspect the run cost measure (dollars exist only for per-token billed runs), configure non-overlapping operator
subscription periods, and use an explicit allocation basis once a pricing
allocator is available. Unknown and unpriced consumption remain visible.
**Status**: Deliberate safety boundary; do not infer accounting treatment from
provider labels or token volume.

### P-012: Legacy stats transport remains for operational compatibility (2026-08-02)
**Severity**: Low
**Description**: The Stats page's analytical panels use typed Connect measures,
while the older REST stats handler and operational fallback endpoints remain
in the server for existing clients and health surfaces.
**Mitigation**: New analytics must use the measure registry and evidence
metadata. Legacy endpoints are not authoritative for the Stats page and are
tracked for a later compatibility retirement.
**Status**: Intentional migration seam.

### P-006: Consumption and charge model rollout
**Severity**: Medium
**Description**: Consumption, charge, yield, billing basis, and workload identity are now separate durable facts. Historical rows with retained events can be rebuilt with `agent-manager usage reindex --full`; rows whose source events were pruned are explicitly reported as unreplayable.
**Mitigation**: Run bounded replay windows and compare `invocation_read_model_runs.total_tokens` with the joined `runs.summary.tokensUsed` oracle. Agent Manager currently starts in documented best-effort mode while the `workspace-sandbox` dependency is unhealthy.
**Status**: Resolved in implementation; final suite and live oracle evidence remain release-validation records.

### P-009: Legacy analytical columns and external goal snapshots retired
**Severity**: Low (migration)
**Description**: The read model no longer stores separate authoritative/estimated/unknown cost columns or Codex goal-token snapshots. Historical event JSON remains readable through normalization, while canonical consumption is projected from usage payloads and run summaries provide the independent reconciliation oracle.
**Mitigation**: Startup rebuilds only the affected SQLite read-model table, copying retained analytical columns before dropping retired fields. Final validation inspects the live schema and checks the token oracle.
**Status**: Resolved in implementation; retain this entry as the migration record.

### P-002: Runner Process Stability
**Severity**: Medium
**Description**: Agent runners (claude-code, codex, opencode) may hang, crash, or produce unexpected output. Need robust timeout and cleanup handling.
**Mitigation**: Configurable timeouts per AgentProfile; process group tracking for cleanup; structured error events on failure.
**Status**: Design consideration - timeout enforcement planned for P0.

### P-003: Event Log Growth
**Severity**: Low (initially)
**Description**: Append-only RunEvent logs will grow continuously. Long-running installations may accumulate significant data.
**Mitigation**: Retention policies; archival to cold storage; compression of old events.
**Status**: Deferred to P1/P2 - acceptable for alpha/beta phases.

### P-004: Scope Lock Deadlock Potential
**Severity**: Medium
**Description**: Path-scoped locks could theoretically deadlock if not carefully managed, though single-scope-per-run design minimizes risk.
**Mitigation**: Delegate to workspace-sandbox mutual exclusion; avoid multi-scope transactions.
**Status**: Design consideration - workspace-sandbox handles scope conflicts.

### P-005: Runner Adapter Capability Discovery
**Severity**: Low
**Description**: Different runners support different capabilities (message streaming, tool events, cost reporting). Need runtime capability discovery.
**Mitigation**: RunnerAdapter interface includes capability query method.
**Status**: Planned for P1 (OT-P1-006).

## Deferred Ideas

### D-001: Multi-Project Support
**Description**: Current design assumes single project root. Future may require managing agents across multiple repositories.
**Reason for deferral**: Complexity; not needed for initial Vrooli use cases.
**Consideration**: Design types/APIs to not preclude multi-project.

### D-002: Agent Collaboration
**Description**: Multiple agents working on related tasks within same run, passing context between them.
**Reason for deferral**: Complexity; single-agent runs sufficient for initial use cases.
**Consideration**: Multi-phase runs (OT-P2-001) provide sequential agent chaining.

### D-003: Cost Budgeting
**Description**: Set cost budgets per task/agent; pause or abort when budget exceeded.
**Reason for deferral**: Requires cost tracking (P2) as foundation.
**Consideration**: AgentProfile could include cost limits once tracking implemented.

### D-004: Agent Learning from Feedback
**Description**: Use approval/rejection patterns to improve agent behavior over time.
**Reason for deferral**: Complex ML/feedback loop; out of scope for orchestration layer.
**Consideration**: Event logs provide training data if needed later.

## Resolved Issues

### P-008: Lifecycle incorrectly required Codex API key (resolved 2026-07-29)
**Root cause**: The Codex resource declared `OPENAI_API_KEY` as required, so the
lifecycle credential resolver stopped Agent Manager before runner probes ran.
This contradicted the optional Agent Manager runner dependency and Codex's
signed-in CLI authentication path.
**Resolution**: The descriptor is now optional and a real-manifest regression
test enforces that every Agent Manager runner resource has only optional
credentials. `make start` subsequently completed with Agent Manager healthy and
both API/UI listeners bound without an API key.

## Test Gaps

## UX Issues

### Resolved: Import did not match runner-backed conversation workflow (2026-07-30)

The initial import surface required a local file upload and mobile navigation
used a bottom-positioned menu. Import now reads the session locations declared
by coding-agent resource manifests, lets an operator choose a runner and select
saved conversations, and marks conversations already associated with a run.
The header hamburger opens the same primary navigation in an overlay drawer on
mobile; desktop retains the persistent sidebar.

## Work ladder

- W3 finding (2026-10-31): `safetyIsolation.requireApproval` is persisted but not consumed by run resolution or sandbox finalization. Sandbox application uses each run's `manualReview` and `autoApply`; the Settings dialog now marks the saved option unavailable. This does not change or configure operation grants.

- Rung: W0 — configurable operation approval (2026-10-31).
- Evidence: the operator requests Agent Manager approval gates be configurable and disabled by default for agent task/run work. `docs/reference/configuration.md` records the operation settings and remaining restrictions; preserve separate human-only decisions and existing identity/scope/owner checks.

- Localized rung: W3 — delivery-stop decision context (2026-10-26).
- Evidence: native `delivery-nh-redesign-20261024` omitted `big_picture` and `technical_details`; `Note` contained only a generic acceptance warning. Both inbox components already render the existing explanation fields and preserve paragraphs. The focused native handback regression failed on the absent producer context before repair.
- Repair: terminal handback supplies product/effort identity, stop/clock, option consequences, reported progress, per-surface targets, the single recorded handoff, operator needs, limitations and evidence references through the existing decision fields. The native goal-home snapshot carries the bounded handoff; missing or ambiguous handoffs remain explicitly unknown. The same outcome is persisted before publication; retry preserves stored decision content and identity. Historical published decisions remain unchanged. Focused regression and scenario phase receipts are recorded in the work-record; acceptance of Notification Hub itself remains open.


- Proposed plan-triggered investigation scope (2026-09-05): W0 contract extension required before implementation. The operator requested reusable, meaningful investigations with explicit stale/missing evidence and memory improvement. `OT-P0-012` promises "durable invocation facts" and `OT-P0-014` promises "Durable Plan-Family Supervision"; neither explicitly defines a reusable finite investigation with clean, inconclusive, and actionable outcomes. This is a scoped design finding, not a new full-scenario gate verdict; the prior recall validation below remains unchanged.
- Investigation evidence: `.vrooli/agent-manager/investigate.json` requires nonempty categories and recommendations and couples diagnosis to approval/apply. `api/internal/orchestration/run_report.go` checks watermark presence, not coverage against the report event boundary. `api/internal/orchestration/investigation_findings.go` derives evidence-quality flags from keywords and associates each recommendation with every source run. `CreateInvestigationRun` generates a fresh internal idempotency key on every call. These source findings require targeted behavioral validation before repair claims.
- Live investigation-tool observation (2026-09-05): `agent-manager run report 2f952a9c-f8fc-4df8-a1cd-ff9edf6e6cd1` reported 28 unresolved Bash calls and 28 successes under an unnamed tool. `agent-manager run investigate --help` exposed no option details. The historical example run `8e868f7c-7565-4b06-bec9-335081b125b7` returned 404. No investigator was launched and no scenario suite was run for this exploratory assessment.

- Rung: W3 / R4 validated for searchable conversation history
- W0 evidence: target `OT-P0-013` defines durable, attributable prior-conversation recall as an Agent Manager capability, distinct from distilled memory and repository provenance.
- W1 evidence: requirements `REQ-P0-015` through `REQ-P0-026` specify canonical projection, text/regex/semantic/hybrid retrieval, stable identity, privacy deletion, bounded context, lifecycle recovery, Search Hub federation, governed program reuse, UI/CLI surfaces, telemetry, and retention behavior.
- W2 evidence: comprehensive Test Genie run `20260905-054133-a6dcfb61` produced the requirements-sync snapshot; Agent Manager requirement validation now passes at L3 with the conversation module complete and linked to executable tests. Search Hub owns the federated mapping/routing evidence and Meta Optimization Manager owns answer-space row 37.
- W3 / R4 evidence: the promoted live projection has exact catalog/FTS parity, optional semantic degradation preserves lexical service, event-specific append reconciliation is bounded, cold observational counts do not block retrieval, the governed recall program completed successfully, final direct/federated overlay evals both pass 3/3, and Meta Optimization Manager reports `answer/37` as `NOW` with condition `ok`.
- Measured: 2026-09-05

### P-007: Unit coverage policy gaps remain after reliability hardening (2026-07-23)
**Severity**: Medium (verification)
**Description**: Unit Health now passes the production-to-testutil boundary and
CLI shared-fixture checks. Current measured coverage is API 75.0% against 75%
and CLI 57.6% against 75%; focused reliability tests are green, but the CLI Go
coverage gates remain open. The UI reports 32.7% and four inherited Vitest
threshold-projection errors (native threshold 0 versus policy 85).
**Mitigation**: Continue behavior-focused tests in the API orchestration and
handler paths, then CLI command result/error paths. UI feature coverage is
outside the reliability plan, so preserve the truthful policy finding rather
than weakening the contract.
**Status**: Open.

### P-006: Comprehensive health suite has unrelated inherited debt (2026-07-11)
**Severity**: Medium (verification), not a role/permission cutover defect.
**Description**: Test Genie run `20260711-155454-0b8cfb01` reached terminal
`FAIL` in broad existing health phases: structure, contracts, UI, API,
dependencies, quality, unit, storage, tidiness, security, measures, proto, and
templates. Its provider-conformance and business phases passed. The docs phase
was unavailable because Knowledge Observatory cannot compile its stale
`AgentProfile.RunnerType`/`Model` adapter usage after the hard cutover; that
external consumer defect is tracked as `knw-1783784244326771566`.
**Mitigation**: Keep role-policy, permission-policy, profile-reconcile, and
agent-conformance validation focused and green; resolve each owning health
provider or scenario debt independently before treating the comprehensive
scenario suite as a release gate for this cutover.
**Status**: Open; not remediated by compatibility restoration.

The role-policy boundary has focused coverage for catalog validation and
atomic activation, profile-to-snapshot resolution, cross-runner fallback,
explicit runner-default launch, unavailable-runner skips, terminal exhaustion,
persisted-candidate restart/resume, and catalog reload during execution.
Repository tests cover the clean role-only profile schema and historical
snapshot round trips. Operator contract tests cover status, catalog inspection,
validation, failed-reload preservation, explanation, and removal of the
whole-document mutation command. Seeded-profile reconciliation validates
scenario-owned `roleRef` files; the broader API suite retains only the
separately tracked app-issue-tracker missing-manifest fixture failure. Unit
Health also reports pre-existing UI policy-projection drift and
requirement-tagging debt outside this plan.

## Technical Debt

### TD-003: Resolved — durable analytics parity and raw aggregate retirement (2026-07-30)
**Resolution:** Every retained statistics question now reads
`invocation_read_model_*` projections. The compatibility summary/drill-down
transport remains for product callers, but it no longer computes from raw
event JSON. Same-snapshot repository coverage includes status, success,
duration, cost/token provenance, runner/profile/model breakdowns, tools,
errors, time-series, and pricing model catalog.

### Resolved: Legacy profile inputs
Profiles store one portable `roleRef`. Database startup applies the current
declarative schema without changing persisted operator data. Historical runs
keep their persisted snapshot (or their honest snapshot-less runner/model
projection) without consulting current policy.

### TD-001: Template README Cleanup
**Description**: Generated README.md is template boilerplate, needs replacement with scenario-specific content.
**Priority**: Should be done during initial development.

### TD-002: UI Placeholder
**Description**: UI is minimal scaffold from template; dashboard will need full implementation.
**Priority**: Deferred to OT-P2-007.

## Resolved Incidents

### R-006: Stats projection stopped at replay boundary (2026-07-30)
**Symptom**: The Stats page showed no data despite completed Codex runs. A
manual invocation-corpus replay populated historical metrics, but newly
completed executor runs still did not appear.
**Root cause**: The executor's finalization seam persisted terminal runs
directly. It bypassed the shared status-transition helper, which was the only
path that invoked the durable invocation read-model projection.
**Fix**: The executor now invokes a best-effort terminal observer after final
state persistence. Agent Manager wires that observer to the durable projection,
so normal and resumed executor runs update Stats without replay.
**Validation**: API orchestration tests pass. In the live scenario, a completed
Codex smoke run increased the selected profile's Stats count from 1 to 2
without replay; terminal trends showed the new run.

### P-006: Receipt projection policy engine remains externally owned (2026-07-30)
**Status**: Deliberate dependency.
**Detail**: Agent Manager preserves opaque receipt projections and reports
`policy_absent` when Vrooli Events provides no policy version or projected
fields. Enabling scenario-specific projection fields requires the Vrooli Events
receipt projection policy engine; Agent Manager must not infer or hardcode
response keys.

### P-007: Endpoint generation target was unavailable (resolved 2026-07-30)
**Status**: Resolved in Agent Manager.
**Detail**: `api/cmd/gen-endpoints` now derives the endpoint inventory from
the mux route registrations and served Connect descriptors. `make endpoints`
regenerates `.vrooli/endpoints.json` deterministically; the former blocker
`knw-1785387885739969825` is no longer applicable.

### R-005: Model-policy hard cutover omitted first-party consumers (2026-07-10)
**Symptom**: Managed `test-genie` startup failed to compile after the generated
agent-manager contract removed `ModelPreset`; prompt-manager's manual JSON
client still compiled but would have sent the now-unknown `model_preset` field.
**Root cause**: The hard-cutover consumer inventory covered agent-manager and
scenario-owned profile JSON, but did not search the entire repository for typed
proto consumers and manual HTTP projections before deleting the generated enum
and field.
**Fix**: Migrated test-genie, scenario-to-cloud, system-monitor,
scenario-to-desktop, and prompt-manager heartbeat adapters to portable
`roleRef` values and updated their contract tests. The supported scenario
profile files use the same role contract.
**Prevention**: Proto hard cutovers require a repo-wide structural consumer
search that includes generated-type imports and manual JSON field projections;
target-scenario compilation alone is not a sufficient consumer matrix.
**Validation**: All affected adapter packages pass focused tests, stale
production references are absent, and test-genie starts healthy through the
managed lifecycle.

### R-004: workspace-sandbox unavailable during sandboxed run setup/finalization (2026-05-19)
**Symptom**: Default sandboxed runs could fail at `sandbox_creating` with `SANDBOX_CREATE` caused by `connect: connection refused` when workspace-sandbox had stopped or was still starting after agent-manager boot. Completed runner turns could also fail post-turn checkpoint/apply when workspace-sandbox became unavailable before finalization.
**Root cause**: Agent-manager bootstrap correctly relies on Vrooli lifecycle to start declared dependencies, but individual run setup did not re-check or recover if workspace-sandbox later became unhealthy. Sandbox create/apply/checkpoint made one HTTP attempt and surfaced terse run summaries.
**Fix**: Fresh sandbox setup now performs a bounded provider health check, invokes the `WorkspaceSandboxEnsurer` seam on run-time unavailability, and retries transient create failures with the same `sandbox:run:{runID}` idempotency key. Post-turn checkpoint/apply retries retryable transport failures after one ensure attempt. The production ensurer delegates startup to `vrooli --no-stale-check scenario start workspace-sandbox`, coalesces same-process ensure calls, and leaves cross-process locking to lifecycle.
**Validation**: `internal/orchestration/phases/setup_test.go`, `internal/orchestration/phases/finalize_test.go`, `internal/orchestration/workspace_sandbox_ensurer_test.go`, and `internal/config/levers_test.go` cover recovery, retry bounds, stable idempotency, and concurrency coalescing.

### R-003: Global run-event streaming and WebSocket subscription races (2026-04-30)
**Symptom**: The UI subscribed to all WebSocket events at app startup, which kept run lists fresh but also streamed and retained full event bodies for unrelated runs. Backend broadcast filtering also read per-client subscription fields while the socket read pump could mutate them.
**Root causes**:
1. `subscribeAll` was used as a coarse substitute for a lightweight list-status subscription.
2. The run event store treated all live `run_event` messages as timeline state, regardless of selected-run subscription intent.
3. WebSocket client subscription state had no single synchronization boundary between fanout and client message handling.
**Fix**: `RUN_STATUS` delivery is now global metadata, full run-event/progress payloads remain subscription-scoped, the UI no longer calls `subscribeAll` by default, the store only tracks live events for subscribed runs, selected-run coordination moved into `useSelectedRunController`, reconnect decisions became explicit/tested, and backend subscription fields are guarded.
**Validation**: `go test -race ./internal/handlers -run 'WebSocketHub|Broadcast|Subscription'`, UI type-check/unit tests, orchestration/domain lifecycle tests, lint, and scenario validation were run during the hardening pass.

### R-002: Split realtime state caused stale run timelines and action flags (2026-04-30)
**Symptom**: `App.tsx` and `RunsPage.tsx` both consumed WebSocket messages and reconciled run events independently. Fixes to one path left another stale path behind, especially around reconnects, terminal status updates, and stop/continue action flags.
**Root causes**:
1. WebSocket subscriptions were sent only when the socket was open, so desired subscriptions could be lost across reconnect.
2. Selected-run events, run snapshots, last sequence, terminal reconciliation, and action hydration lived in component-local state instead of one reducer.
3. Backend append/broadcast and stop/continue status mutation paths had duplicate sequencing and hydration logic.
**Fix**: The realtime event architecture pass introduced durable append-before-broadcast, a shared status transition helper, durable WebSocket subscription intent, and a single UI run event store with REST `after_sequence` gap-fill.
**Validation**: Backend event/lifecycle tests, UI type-check/unit tests, and targeted handler/CLI tests were run during the pass. Full scenario validation remains the final rollout gate.

### R-001: Silent launch failure after protected-sandbox cutover (2026-04-28)
**Symptom**: swarm-manager initiative-feedback runs landed in `RUN_STATUS_NEEDS_REVIEW` after ~134ms with 0 assistant messages and exit code 0. The runner never produced output; the run looked complete.
**Root causes** (four stacked defects):
1. SandboxLauncher posted the *host* merged path as `WorkingDir` to workspace-sandbox `/processes`. Inside the bwrap mount namespace the merged dir is bind-mounted at `/workspace`; the host path does not exist there, so bwrap exited 1 with `Can't chdir to ...: No such file or directory` before claude launched.
2. workspace-sandbox `StreamProcessLogs` raced the wait reaper for fast-failing processes — the SSE stream closed before `RecordExit` ran, so no `event: exit` was emitted.
3. `sandboxLaunchedProcess.finalizeWaitErr` treated missing exit info as success.
4. swarm-manager profile hardcoded `ManualReview=true`, so even silent failures landed in NEEDS_REVIEW.
**Fix**: committed 2026-04-28. The fix translates paths at the SandboxLauncher boundary, adds `WaitForExit` server-side, surfaces `ErrSandboxNoExitInfo` and emits stderr on success, adds `validateRunOutcome` to demote silent successes, and removes ManualReview from the swarm-manager profile.
**Affected commits**: `3e8b004704` through `26af7314ab` (Sandboxing auto-approval p1..p5).


### 2026-09-05 — Supervision empirical calibration and model identity remain open

**Symptom:** `friction-digest` leaves supervision coverage unknown and cannot
claim live policy improvement without assessed candidate decisions.

**Cause:** Owner coverage now counts retained outcomes, assessments, decisions,
actions, applied actions, observed children and families before response sampling.
That population does not establish the number of eligible but never-watched
children. Candidate creation freezes the evaluator artifact; first inference
binds effective provider, model and applied parameters. A mutable provider model
alias still does not identify underlying weights or a route-catalog revision.

**Completion boundary:** Add an owner measure of eligible/watched child intervals
and missed terminal observations. Extend the effective inference identity with
an authoritative route/model revision when AI Gateway exposes one; current
provider/model/parameter drift already fails closed. Collect operator-reviewed
positive and negative cases and a bounded
candidate rollout before promotion. Fixtures establish behavior, not empirical
completion benefit. Keep coverage, unassessed labels, and absent baselines null.

**Owner:** Agent Manager supervision, consuming AI Gateway attribution.
**References:** `docs/reference/configuration.md`, `skills/agent-manager-improve/SKILL.md`,
`.vrooli/program-runtime/friction-digest.py`.

## Work ladder

- Rung: W0/W3 targeted extension (2026-09-06); full scenario certification remains open.
- Evidence: Named goals include Agent Manager investigation surfaces, while the approved plan adds a caller-neutral durable investigation contract, subject-specific finding edges, and bounded programs. Focused implementation tests pass; the full scenario gate was not used as evidence because the shared checkout has unrelated inherited failures.
- Targeted W3 evidence (2026-09-06): investigation contract coverage, typed orchestration attribution, handler lifecycle, prose-quality conservatism, verification-aware reread detection, and caller-supplied domain-evidence allow-listing pass. The active `agent-manager/investigate-typed` workflow is revision 1.2.0 with typed diagnosis fields and bounded evidence references.
- Learning boundary (2026-09-06): completed typed results now own one stable Memory attempt and expose a diagnosis-preserving pending retry. Live Memory completion and independent advice-benefit measurement remain unassessed.
- Owner-suite evidence (2026-09-06): run `20260906-054134-20a28539` failed broad inherited/shared checks, including manifest/schema, UI, dependency, documentation, performance, unit-placement, storage, security, measures, proto, template, and event-declaration checks. It is retained as a certification limitation, not collapsed into the targeted result.
- Blocker: The approved plan's PRD/requirements extension and full owner certification are not yet complete. The execution baseline receipt is partial because source identity changed before producer work began.
- Measured: 2026-09-06

## 2026-09-14 — Supervisor friction findings preserve mitigation boundaries

Recurring friction is detected from durable invocation episodes and routed through
the existing `report-friction` / meta-optimization intake. Findings now retain a
candidate workaround, its acceptance impact, and a suspected owner as structured
metadata. The recurring publisher explicitly records that its candidate is not an
approved workaround; owner review remains required before reuse or promotion.

Focused evidence: findings, Prompt Manager client, orchestration, and legacy
finding-column migration tests pass. The broader package run passes the changed
findings/database/orchestration/supervision/prompt-manager packages; an unrelated
retained-run configuration fixture still fails in the broader handlers package.


## 2026-10-14T02:41:28.803666+00:00 — Work references incorrectly became owner identity

Original Planner/Nooch owners resumed lawfully after consent but their child admission refused `run claims do not match the retained parent identity` (POLICY_SCOPE_DENIED). Planner identity claims showed its exact run/task, `subject=path:docs/AUDITABILITY_CONTRACT.md`, scopes empty. `phases.GenerateIdentityToken` fell back from absent persisted OwnerSubject to Run.Subject[0], which contains work references. Two new source regressions reproduced this mismatch before correction. Removed only that fallback; explicit-owner fixtures now use OwnerSubject. Scoped identity/caller tests pass. Historical empty owner/zero authority, exact-parent/task/owner checks, profile/request scope ceilings and manual review remain intact. Native unit qualification and serving adoption remain pending; complete AM executor-scope/drain evidence is required before lifecycle replacement, followed by reissued retained-parent identity and original exact-task child-create proof. Do not weaken the mismatch check, remove headers, assign owner identities, change profiles or use another launcher. Evidence: docs/internal/delivery-operations/2026-10-12/sources/execution-evidence/2026-10-13/identity-repair-summary.json. Source pass is not consumer closure.


## 2026-10-14T03:10:31.675440+00:00 — Interactive stable-create has no authenticated creator owner

Original Nooch E30 and Desktop E3 native admissions failed before worker prompt/session Create with `web-console stable-create identity unsupported; no Create submitted`. Read-only SessionsService/List on live WC reports supportsStableCreateIdentity=true and stableCreateOwner empty, matching AM wiring NewClient(baseURL,nil). WC List derives creator owner from verified PrincipalFromContext; the transport supplies none. No session-store capability absence is established. Preserve stable UUID/owner/fingerprint checks and do not substitute an execution mode, invent a principal, drop an offered credential or restart as proof. Required owner boundary: carry a verified authorized session-creator principal through the registered native route; qualify stable create, uncertain-result get-by-ID owner/fingerprint readback, conflict refusal, original interactive prompt delivery and existing-session preservation. Existing reports: Desktop knw-1791945836169396257, Nooch knw-1791946783491615210. Evidence: docs/internal/delivery-operations/2026-10-12/sources/execution-evidence/2026-10-13/web-console-stable-create-capability.json. Shared AM identity correction is source/serving/consumer-qualified and final unit 20261014-024937-9072cd54 PASS; this is a separate remaining boundary.

## Work ladder — history-independent authorization startup (2026-10-14)

- Rung: W3. A lifecycle reload required for the shared team-preparation policy failed before the authorization service became available.
- Evidence: the actual 12 GB database hit `event_payload_migration_scan: context deadline exceeded` after 60 seconds. `initSchema` selected every historical run_events payload on each startup. This is domain data handling, not host remediation.
- Repair: remove eager historical payload rewriting from schema initialization. Existing domain event readers already normalize the retired fields, and an explicit existing migration helper remains separately testable. No historical row is deleted or rewritten by this repair.
- Desired-behavior regression: `api/internal/adapters/database/repository_event_queries_test.go::TestInitializeSchemaPreservesLegacyEventBytesAndReadsThem` proves repeated schema initialization preserves exact old bytes and subsequent typed reads retain output/error semantics.
- Runtime and scoped Test Genie outcomes will be recorded after the recovered lifecycle.


### Interactive consent missing-capability diagnosis — 2026-10-14

A team-preparation browser confirmation reached the issuer but failed because the existing verified owner's Agent Manager capability binding omitted prompt-manager:read/write. The pending request remained unapproved. Browser approval GET previously offered Confirm without checking those prerequisites, and POST returned only “required capability not granted.”

The same reviewed-policy scope check now powers a read-only browser preflight and the final issuer error. GET lists missing capabilities and withholds confirmation until eligible; reviewed-policy scope failures retain ErrCapability and name the missing delegated scopes. The early base agent-manager:write gate keeps its existing refusal, while GET preflight also lists that base prerequisite. Independent human/provider, expiry, exact process, frozen ceilings and reviewed target checks are unchanged. Focused regression failed before repair and passes after repair; current race checks include successful eligible fixture approval, no authority on denied approval, browser guidance, origin/agent-header refusal and existing policy/supersession cases. Real remote consent remains a separate human operation.

### Interactive research supervisor transcript ownership — 2026-10-31

- Rung: W3, localized interactive execution defect; no W0–W2 conformance claim.
- Evidence: run `9f7943d2-5aa0-44a3-bec8-384f1394f160` recorded `replay_event_conflict` immediately after a child was spawned, then falsely ended without a terminal marker while its terminal remained active. Its Codex home contains distinct parent and worker rollouts. The retention owner archived the session two hours after that false terminal status.
- Cause: Codex transcript rediscovery assumed one rollout per run-scoped home and selected the newest file, including child sessions. Re-reading the parent after a child selection changed parser context and could conflict with immutable events. The coordinator treated an observation error as proof of run termination.
- Repair: pin Codex rediscovery to the verified runner session and preserve live run state on observation errors for owner recovery. Focused regressions cover a newer child, same-session rotation, rejected rotation persistence, and monitor failure. Production wakeup and full research-window reliability remain separate qualification work.
- Validation: generated protobuf verifier passed; the complete interactive Go package, focused recovery cases, and focused race tests passed. Test Genie unit run `20261031-131724-f2a9eca6` failed on the pre-existing `TestScenarioSourceFilesStayBelowSizeLimit` and `TestIndexerRelinksLegacySnapshotImportsAndDeletesTheirCopy`; its retained diagnostic reported no recovery test failures. The serving scenario was not reloaded, so live behavior remains unverified.

## Cleanup History

### Delivery consolidation — 2026-10-23

W3 cleanup: isolated explicit legacy import, removed the unused tolerant legacy reader and
constant filename/reader adapters, and shared runtime parsing with conversion verification.
Tests share one fixture editor; overlapping conversion assertions were removed while actual
interrupted/repeated import coverage remains. STATUS workaround bytes count once in the
30,000-byte resume budget, protected by exact-boundary regressions. The existing Efforts UI
now reads native surface/unit/clock/frozen-outcome facts without another store.

Evidence and limits: scoped Agent Manager Test Genie `20261024-011539-50913eb0` passed unit
and structure; docs initially retained ten historical/other-reference errors. The fixture-link
correction and packet relocation reduced the latest docs run
`20261024-013357-37daaad1` to five absolute-path errors outside this guide. Prompt Manager
`20261024-011538-a9ea00e4` passed structure and retained 109 broader docs errors, including
manifest schema debt. Focused goalhome/supervision and full CLI suites pass; UI tests and
TypeScript pass. Current entry point: `path:.vrooli/work/README.md`. Source/test counts and
receipts: `~/.vrooli/plan-artifacts/delivery-consolidation-20261023/`. No team activation or
product acceptance is implied. Knowledge Observatory's docs-append operation refused this
problems entry with HTTP 400; the operator-authorized source edit preserves the observation.

## Work ladder — manual browser run creation, 2026-11-05

- Rung: W3. A verified browser human was classified as an offered owner, then
  rejected for lacking a second raw bearer (`offered caller identity is blank`).
  With AUTH-01 enabled, the HTTP handler independently rejected that same
  verified principal because it checked only raw credential headers.
- Repair: preserve verified human context through both boundaries. Explicit
  whitespace-only credentials remain invalid. Existing expiry, scope, requested
  owner, child-parent and second run-identity verifiers remain in force; no
  authentication setting, grant or principal binding is broadened.
- Evidence: new browser regressions first failed with the exact reported error
  and HTTP 401, then passed. Focused orchestration/handler race checks include
  signed-origin and personal-local principal sources, expired/unverified owners,
  absent expiry, read-only scopes, blank subjects, malformed offered credentials,
  invalid second run tokens and requested-owner mismatch. A further adversarial
  pass found context-first identity resolution ignored a separately supplied
  bearer; both proofs now validate and share only intersected scopes and the
  earlier expiry. Final race cases include foreign owner, missing scopes, expired
  second proof and unavailable verifier. Full handler suite
  passed in 14.093 seconds. Protobuf verification retains the previously filed
  23-output drift observation; no generated output was edited.
- Adoption: ordinary restart `startop-10242d75079e0e57a70494ed056409b9`
  succeeded. All 41 originally running native agent scopes remained running
  after replacement (42 afterward); direct API health subsequently returned
  healthy/readiness=true. Per-run reconnection is not thereby proven: retained
  attached-session recovery reports include lease identity mismatch/superseded
  binding refusals that require classification against actual live sessions.
- Validation limits: Test Genie unit `20261105-190541-da8be4a7` stopped on
  TEST_DEPENDENCY_MISSING because SDA was killed again at 14:02:33 EST.
  The user journal explicitly reports systemd-oomd killing its service scope.
  SDA recovery and a new unit qualification remain in progress.
  Authenticated remote browser spawn is unverified: the available browser
  inventory is empty. Do not treat source/serving adoption as full consumer proof.
- Separate observed reliability gap: read-only maintenance inventory refuses
  16,851 physical references against a 16,384 protocol bound. No maintenance
  fence was opened or drained. Normal operator restart preserves executors and
  remains independent of that standalone-maintenance proof.

Final browser-admission hardening was adopted via normal restart
`startop-7403811b3c5da1d33928f6fd663845ee`; all 42 native agent scopes
recorded immediately before this replacement remained running afterward.
Focused final creation/identity race checks passed (orchestration 15.785s,
handlers 3.878s). Unit retry `20261105-190754-01b5751b` is attached through
wait session 96397 and remains owned by Test Genie. At 19:10:31 UTC, direct
health explicitly reported startup initialization in `scenario_declarations`;
the lifecycle's successful verdict does not itself prove completed application
readiness. The attempted log attachment returned terminal without output; it supplied no
readiness evidence. A subsequent direct health read reported healthy and
readiness=true after initialization. No additional restart was used.

### Spawn diagnostic panic containment — 2026-11-05

Unit retry `20261105-190754-01b5751b` finished failed. Downloaded canonical
findings artifact `artifact_6f48d382c1a4432755673782a04a30a3` identifies a
race in `TestDispatcher_WorkerSurvivesSinkPanic`: worker and enqueue emissions
can arrive in either order, so the second-emission panic escaped from the
request path. Shared lifecycle emission now contains only the diagnostic sink
call, records errors/panics, and retains the transition log. Dispatcher-local
worker wrapping was removed in favor of this common owner. Ten repeated race
runs of obs/spawn passed. This protects accepted work and queue slots; it does
not convert a diagnostic failure into successful event persistence.

The same run identified two native lifecycle fixture failures after dual-owner
verification was tightened. Both fixtures explicitly offer a disposable bearer
as well as a context principal; they now install an exact-token owner verifier
instead of relying on the ignored bearer. Actual parent/child and parallel-worker
lifecycle regressions plus browser adversarial cases passed with race detection
in 68.998s. New scoped Test Genie unit run `20261105-191611-562113ac` passed in
220 seconds (72 advisory warnings, zero errors). Source, tests and process
adoption remain separate from authenticated remote consumer qualification.

Spawn-event containment is serving after normal restart
`startop-48d924bef65613f3f1b198820d57f9d1`; all 42 original native agent
scopes survived. Direct health returned healthy/readiness=true after startup.
The same adoption confirms both Agent Manager service scopes now carry the
control-plane recovery preference `ManagedOOMPreference=avoid`. This does not
prove authenticated remote browser delivery or reconnect every historical run.

## Work ladder — physical inventory capacity, 2026-11-06

- Rung: W3. Read-only maintenance status refused 17,029 retained physical
  references against the 16,384 executor-scope bound. A larger hydration
  regression independently reproduced SQLite's `too many SQL variables`.
- Repair: root and consumer accept at most 65,536 identities and 32 MiB per
  direction. Identity-only hydration uses SQL batches of at most 512 bind
  parameters before one indexed control-plane host observation. The existing
  four-second host deadline and total 65,536 PID-sample budget remain. Overflow,
  changed identity, missing coverage and unavailable evidence remain incomplete.
- Evidence: capacity, surviving-tail executor, shared-label amplification,
  cancellation, wire bounds and SQL hydration regressions pass with race
  detection. At full capacity the shared-label fixture retained every requested
  identity and used 4,642,013 response bytes with 65,536 PID samples. The root
  update verified through enrolled operation `9b4ad44d6edd82eb285f7fa5dd4d5597`.
  Ordinary AM restart `startop-5235e16174b87ca2264904ee49fc4be1` completed;
  all 41 captured native scopes retained their invocation and scope identities.
  Evidence is retained in the outage reliability plan artifacts under
  `am-executor-inventory-capacity-evidence-20261106/`.
  Fresh Test Genie run `20261106-173903-90315052` passed unit (184 seconds,
  72 warnings) and dependencies (11 seconds, 11 warnings and one info).
- Limits: this is bounded capacity, not unlimited history retention. The live
  inventory passes the capacity boundary but still refuses exclusion for
  attached run `e0cad393-94d9-4c17-8fab-3bf8d21963a7`: its recorded Claude
  process exists while exact run identity/reuse proof is unavailable. No
  process was stopped, history removed, admission closed or empty proof claimed.
  Running-row continuity does not establish useful progress for every run.


## E2E Issues — leased Quick Run acceptance, 2026-11-06

The shared request middleware now pins the paired SQL/file lease before an
HTTP handler or WebSocket captures context. Typed asynchronous notifications
retain that exact partition. Focused race regressions and fresh Agent Manager
unit/dependency run `20261106-185248-76761aa1` passed. Normal adoption preserved
all 41 captured native scope identities and all 40 captured running session
identities; those observations do not establish useful progress for every run.

The registered bounded Quick Run case is **not accepted**. Its first receipt
reported success although disconnected graph nodes executed only navigation;
known Workflow Health finding `knw-1793918131438345485` applies. After connecting
the graph, run `6d8ba893-24e0-4d82-8598-2f983f0f7ae3` reached admission but correctly
refused an in-place override for the protected `code.cheap` configuration. The
case now selects sandboxed. Its disposable workspace parameter also remained
literal: Workflow Health's selected-case path creates an empty routing lease
but does not execute declared seeds or forward their output. Integrate Test
Genie's existing seed-session owner before another live attempt, preserving
lease identity, heartbeat, cleanup and primary-write evidence. Do not bypass
isolation or duplicate shell seed execution in Workflow Health.

No agent was admitted in that attempt. The provider retained 91 test SQL
requests, zero primary SQL/file leaks and successful cleanup. Authenticated
remote creation remains unverified. Detailed evidence and remaining work live
in the outage goal's `request-pinning-websocket-milestone.json`. Knowledge
Observatory `docs add --doc problems` returned HTTP 400 (append unsupported);
this source update preserves the observation through the authorized fallback.

### Follow-up: browser notification boundary and startup-loop evidence

The located rung is W3: the bounded browser run must receive its actual agent
answer and terminal state. Attempt `1e0a74e6-2b7b-434b-9d49-9fdc202f8014`
installed the typed seed-owned lease, launched protected Codex run
`92f9da8a-ed0b-4baf-b3f1-bfe1d1452995`, and the backend exited successfully in
4.8 seconds and deleted its sandbox. The browser received neither the assistant
message nor completion: Chromium omits Playwright's extra HTTP headers on
WebSocket handshakes, so its socket correctly remained in the primary
notification partition. Shared development-only WebSocket marking and BAS's
fresh-context constructor hook now preserve that boundary; negative routing,
actual Chromium handshake and exact partition race regressions pass.

The hub now disconnects affected subscribers for durable reconciliation when
its notification queue fills, instead of blocking runner finalization. Server
cleanup closes hijacked sockets and releases the hub loop; late notifications
cannot block. Reconnection reloads the durable run snapshot as well as its
events, so a missed terminal status cannot leave the selected run running.
These changes have focused API race and UI regression evidence. They require
serving adoption and a new full browser witness before acceptance.

Attempt `95cdba94-207e-4d01-8b6e-0e167b44fe8c` refused before BAS or storage
installation during a separate Autoheal-owned replacement of Agent Manager.
The runtime registry retained a degraded/readiness-false startup snapshot after
the lifecycle had declared healthy; Autoheal consumed that cached state and
restarted the already-recovered API. Preserve the supervision policy and repair
the owning lifecycle readiness/snapshot boundary. This attempt has zero browser
effects and does not qualify the WebSocket fix. Current evidence is retained
under the outage goal's `recovery-owner/` artifact directory. Remote authenticated
creation and the complete automatically triggered protected repair remain open.

Delayed HTTP reads could also replace a newer terminal notification with an
older running snapshot. Status notifications now reload the same routed durable
row as HTTP/list reads and carry its exact `updated_at`; a failed bounded read
disconnects only that partition for reconciliation. Callback objects are not
commit evidence. The run-model owner retires its old timestamp trigger, which
overwrote repository revisions with second-precision time. This idempotent
trigger retirement changes no columns or retained rows. Fresh and existing
database regressions preserve nanoseconds and repeated schema application.
The UI rejects older revisions from all three inputs, merges equal-revision
partial metadata and detail, and permits a newer continuation after completion.
Accepted full snapshots clear absent optional results; partial notifications
preserve hydrated fields.
Gap responses clear only their own reconciliation request, so an earlier read
cannot discard a later terminal/reconnect request. A transient HTTP failure
retains the intent and retries with delays capped at 30 seconds; both reads use
the existing API deadline. Superseded intents, unsubscribe and unmount cancel
the paired reads and retry timer. Actual WebSocket, durable
detail/list and UI regressions cover these boundaries; serving adoption and the
full operated recovery journeys remain required.

### Follow-up: actionable unobserved-run inventory, 2026-11-13

Rung W3: `run activity` counted active native runs without a persisted PID/PGID
but returned only the aggregate count, so an operator could not identify which
durable records needed owner reconciliation. The inventory now retains exact
run IDs in its existing unknown diagnostic, states the missing PID/PGID reason,
and reports the exact count of IDs omitted after the 64-ID sample. Tests prove
three IDs are all surfaced and a 70-run fixture reports 64 IDs plus six omitted
while activity and maintenance remaining stay unknown. No live records were
changed.

Focused evidence: from `scenarios/agent-manager/api`,
`go test ./internal/maintenance -run '^(TestActivityInventoryIdentifiesLogicalRunsWithoutPersistedProcessIdentity|TestActivityInventoryBoundsUnobservedRunIDDiagnosticsAndReportsOmissionCount|TestInventoryBatchFailureReportsOwnerCauseWithoutMissingRowFlood)$' -count=1 -timeout=90s` passed.

### Follow-up: bounded physical proof and one legacy attached-run uncertainty, 2026-11-13

The control-plane executor inventory previously spent its entire deadline
repeatedly asking systemd for the same parent slice and then querying thousands
of historical scope units one at a time. The owner now caches the parent slice
across calls, batches exact process/lease checks, and uses one bounded complete
systemd scope snapshot for gone-unit checks. The installed root CLI completed a
70,187-reference read in 3.2 seconds, proving 29,207 absent and reporting
40,980 as unknown with specific causes. Those historical rows remain unknown;
the check does not infer death or change Agent Manager records.

The current maintenance projection still fails closed for one attached run,
`fffdf89f-ca80-4d20-bbc9-da2908b5a741`. Its durable run is complete and its
leader PID is absent, but the older run has no established containment
provenance, so the owner cannot prove whether descendants remain. The safe
outcome is unknown until owner evidence or a supported legacy recovery can
prove the exact scope is gone. Do not delete, detach, or rewrite the record to
make maintenance appear complete.

This uncertainty blocks claiming a complete physical drain; it does not block
the operator's normal supported `vrooli scenario restart agent-manager` path.
That restart preserves detached executors and does not require Agent Manager to
self-drain. Capture the original run IDs before restart and verify they remain
recoverable afterward.

Focused verification passed for `internal/agentsession`, `internal/maintenance`,
`internal/scenarioruntime`, and the full `packages/platform-go` module. The root
CLI was activated through `make install`. Agent Manager was restarted through
the supported lifecycle path to activate its attached-identity changes; all 38
run IDs captured before restart remained retrievable afterward (six complete,
32 running). No run history was edited and no executor process was killed.

The shared launcher also had a future-proofing gap: it forwarded the Web Console
session ID only inside the optional human-delegation branch. A Web Console
session without that delegation therefore lost the correlation ID needed for
future attached-session identity recovery. The launcher now forwards the
correlation header independently; Agent Manager persists it without granting
authority. Regressions passed for launcher forwarding without delegation and
for Agent Manager persistence with zero delegated owner scopes. Existing
non-Web-Console attaches may still have no Web Console session ID; their
independent process and containment evidence remains authoritative.

## 2026-12-09 — Legacy Workspace Sandbox lifecycle refusal loses classification

Three GCT staged-message child runs recorded Workspace Sandbox HTTP 503
responses saying the private lifecycle control socket was unavailable. The
legacy response body had no structured `reason`, so `SandboxLauncher` wrapped
it as generic `RUNNER_EXECUTION`; the durable error details nevertheless
proved the provider process had not started. Workflow status consequently
lost the specific retryable no-start receipt, and GCT blocked the saved input.

The sandbox launcher now maps that exact legacy 503 message to the existing
typed lifecycle error. Workflow metering can also recover the exact persisted
legacy event when, and only when, its execution-effect details prove no start.
Nonmatching errors, unknown starts, and post-start failures remain generic.
Focused sandbox adapter and workflow metering regressions pass with
`-buildvcs=false`; the API candidate builds to `/tmp`. Agent Manager had 20
executing runs at 00:23 UTC, so this source fix was not activated by restarting
the API at that time. The cause was later established as `/tmp` cleanup unlinking
the socket pathname while the old API process continued serving; see the GCT
incident record. The subsequent supported restart and activation are recorded
below.

### Recovery projection activated (2026-12-09 01:44 UTC)

The socket outage cause was established in the correlated GCT incident: `/tmp`
cleanup removed the bound pathname while the old Workspace Sandbox process
continued serving. Workspace Sandbox now runs the managed-state socket build
and reports the socket connected. The Agent Manager legacy receipt projection
was activated by supported restart operation
`startop-a49ad32d388ade1b99a091af15a82af5`; it completed healthy on build
`sha256:0de3fc5b7dc068637ecf5a0085aeb61b07555cc4d3136f45957c00515c1e75b8`.

Before restart, 43 running records were captured. All attached record IDs
remained present, three imported records were read as completed, and the
post-restart physical activity observer remained complete (21 executing at
01:44 UTC). The exact workflow metering and failure-summary tests passed. This
activates the classification fix; it does not independently prove a new sandbox
launch or a full-selection draft.

## Work ladder — ambiguous Web Console Create after caller deadline (2026-12-24)

W3 implementation. Interactive launches reserve a deterministic Web Console
session ID before submitting Create. The client already read back exact ID,
owner, and request fingerprint after ambiguous transport errors, but skipped
that readback when the Create deadline had also expired the caller context.
The regression `TestReservedCreateReconcilesAfterCallerDeadlineExpires`
failed before the fix with `deadline_exceeded`; it now passes by reading the
reserved identity under an independent three-second context. No Create retry
is issued. Live F3078 server-side latency remains unmeasured; its previous
owner tested only an ordinary CLI Create, which returned in 0.12 seconds.
