# Portal completion charter

**Status:** Active. This is the durable target and scheduler contract for the Portal completion effort.

**Operator stance, verbatim:** “the portal is meant to be a successor and replacement to agent-inbox and app-monitor”.

**Destination:** Complete Portal as the unified, production-ready chat and app surface, implement the selected Studio redesign, close its current P0 requirements with evidence, and establish a safe, explicit disposition for every user-facing capability and owner boundary inherited from Agent Inbox and App Monitor.

**Scheduler:** the root Codex goal. The scheduler owns scope, pace, owner allocation and closure; it does no Portal domain implementation. One owner return or one due review is one unit per turn. The scheduler re-reads this charter at every unit start and after compaction.

## Authority and sources

Rules in [agent rules](../../../../docs/agent-system/RULES.md) govern this effort. The long-effort design at [LONG_EFFORT_DESIGN.md](../../../../docs/agent-system/LONG_EFFORT_DESIGN.md) supplies the scheduler and review method. Applicable rules: R1, R2, R3, R4, R5, R6, R8, R9, R10; effort design D1–D17. The winning method is `harness-goal-authoring` plus the thin-scheduler procedure in `LONG_EFFORT_DESIGN.md` §3–4. The Portal skill (`prompt-manager skill read portal`) governs owner routes, authorization, uncertain outcomes, and optional-provider failures.

Read current source before implementation or claims:

- [Portal PRD](../../PRD.md), [requirements registry](../../requirements/README.md), [P0 module](../../requirements/02-everywhere/module.json), [foundation module](../../requirements/01-foundation/module.json)
- [Studio handoff](PORTAL-STUDIO.md), [selected prototype](../mockups/portal-redesign.html), [UI architecture](../concepts/UI-ARCHITECTURE.md), [successor path](../concepts/SUCCESSOR-PATH.md)
- Experiment record: `/home/matthalloran8/.vrooli/research/topics/experience-engineering/operator-experiments/portal-redesign-20261121/{README.md,FEEDBACK.md,RESULT.json}`
- [Agent Inbox PRD](../../../agent-inbox/PRD.md), [README/migration pointer](../../../agent-inbox/README.md), [requirements](../../../agent-inbox/requirements/), [Agent Manager boundary](../../../agent-inbox/docs/reference/agent-manager-boundary.md)
- [App Monitor PRD](../../../app-monitor/PRD.md), [README/migration pointer](../../../app-monitor/README.md), [requirements](../../../app-monitor/requirements/), [maintained architecture](../../../app-monitor/docs/concepts/ARCHITECTURE.md)
- Existing v0 plan: `/home/matthalloran8/.vrooli/plans/portal-v0-core-scaffold-chat-transplant-readiness-registry.md`. It is `draft`, `needs_review`, and predates Studio. Treat it as historical evidence only; it does not define this effort's design or scope.

The 2026-11-21 experiment selected Studio (“Love it!”) as the implementation direction. That selection is not product acceptance. The static prototype's simulated app frames, sample state, and Playwright results do not prove product behavior.

## Setpoint and scorecard

Score is closed dimensions / total dimensions. Every acceptance receipt and P0 claim must name a Portal requirement ID. “Implemented” and green checks alone are not evidence of a user-visible outcome.

| Dimension | Denominator | Current evidence / setpoint |
|---|---:|---|
| PRD P0 targets | 9 (`OT-P0-001`–`009`) | PRD marks 001–002 complete; 003–009 open. Re-prove all nine at final gate. |
| Portal Everywhere P0 cases | 44 (`CAT` 8, `OPT` 10, `UI` 12, `EMB` 6, `LEARN` 5, `MIG` 3) | All 44 are `planned` in `02-everywhere/module.json`; each needs tagged passing evidence. |
| Studio production surfaces | 9 (Home, Chat, Apps, app viewer, fullscreen, Settings, Report, Inspector, Logs) | Static prototype only; zero product surfaces accepted. Reconcile routes, experience specs, selectors and persistence with the current architecture. |
| Studio operational paths | 8 (real scenario discovery, isolated embeds, Live/Shadow, inspect, logs, report, direct-open, pin/widget) | Design intent only. Show real owner-backed behavior in a served build. |
| Responsive/accessibility states | 8 viewports (320, 360, 390, 768, 1024, 1280, 1440, 1728) + keyboard and reduced motion | Prototype QA only. Capture served evidence and record keyboard and reduced-motion results. |
| Predecessor user-facing capability disposition | 100% of features inventoried from both PRDs, requirements, READMEs and owner docs | The [feature-level audit](owners/successor-disposition.md) currently records 94 stable-ID disposition rows (42 Agent Inbox, 52 App Monitor), with current Portal status and preserved access. It is an audit/routing artifact only: no parity or feature acceptance is established, and further challenge may add or change rows. |
| Release proof | 4 required gates + lifecycle + served showcase + 2 fresh hostile reviews | Required commands and closure procedure below. Unknown proof remains unknown. |

## Decisions and boundaries

1. **Studio is the only selected visual target.** Do not merge the editorial alternate. Start from `portal-redesign.html` and the Studio handoff; update `UI-ARCHITECTURE.md`, experience page specs, route table, selectors, persistence contracts and requirements together.
2. **Real owners own real surfaces.** Discover scenario identity and live/shadow endpoints from supported owner/control-plane contracts. Embed the real owner UI in an authenticated, isolated frame. Logs, reports, inspect events, lifecycle and host-operation controls use owner-backed APIs and authority. Never reproduce owner UI data as mock Portal content or grant host control from a descriptor.
3. **Keep ordinary Portal work usable through optional-provider failure.** Select fallbacks only when target, identity, account, authority, data policy and outcome remain equivalent; reconcile uncertain effects before retry.
4. **No predecessor data migration by default.** The Portal PRD excludes Agent Inbox and App Monitor data migration. Preserve those systems and their records; do not delete or retire them. New suite-surface behavior belongs in Portal. Historical access and migration requests must have an explicit safe route.
5. **Every inherited capability gets one disposition:** Portal replaces the user-facing capability; Portal routes to its named current owner; or the capability is intentionally out of scope with reason, user consequence and safe legacy access. “Not found” or “not in P0” is not a disposition. No broad parity claim from a shell redesign or checkboxes.
6. **Scope:** work broadly in `scenarios/portal/**` and Portal proto contracts where needed. Extend outside these paths only when an outcome requires another owner's files; record reason, exact path and owner boundary in `LEDGER.md` before the change. Predecessors remain read-only references; do not add suite-surface features there. Fix understood blocking defects; record other defects and continue. Leave no dead code, compatibility shims or weakened protective checks.
7. **Authority remains with owner scenarios and control plane.** Portal presents, discovers and routes. It does not take ownership of chat/run records, scenario lifecycle, host metrics, Docker, device control, or owner authorization where those are owned elsewhere.

## Architect plan and workstream boundaries

Architect pass, based on verified sources and current status (2026-11-21):

| Workstream | Destination and scorecard movement | Owner boundary / principal files | Showcase |
|---|---|---|---|
| A. Studio shell and conversation surface | Implement Studio Home/Chat/Apps, navigation, responsive shell, theme and accessible controls; preserve working Portal chat/search/companion behavior. Moves Studio surfaces and responsive/accessibility dimensions; contributes P0-005/006. | Portal UI, routes, theme, chat features, experience specs, selectors, UI architecture. One long-lived owner; no predecessor writes. | Served Home → Chat → Apps journey at required desktop/mobile widths; keyboard and reduced-motion evidence; real chat path remains available. |
| B. Federated app surface and owner-backed controls | Resolve scenario identity/topology and current readiness; implement isolated real app viewer, Live/Shadow, fullscreen, direct-open, pin and chat widget; real inspect/logs/report with bounded, authenticated owner bridges. Moves P0-003/007, Studio operational paths and app-related predecessor rows. | Portal API/proto/UI; owner APIs are consumers, not displaced authority. Extend to another owner's files only with recorded necessity. | Served real scenario gallery/viewer and embedded scenario; live/shadow switch, inspect, logs, report, direct-open, pin, widget and failure recovery produce owner-backed receipts. |
| C. Chat, companion and equivalent optional routes | Complete native companion parity, bounded context capture/annotation, voice at-most-once behavior, session persistence, and provider/route recovery without authority drift. Moves P0-004/005/006 and predecessor chat/agent rows. | Portal API/proto/UI and owner-approved integrations. Preserve existing Portal capabilities; no agent-inbox changes. | End-to-end chat and companion transitions retain conversation/run/surface identity; optional-provider absent/denied/stale/recovery cases prove only equivalent routes are used. |
| D. Governed composition and migration/support claims | Complete owner-governed task composition/reuse measurement and Assistant capture/migration receipts. Keep Inbox/App Monitor history migration excluded by default. Moves P0-008/009 and LEARN/MIG cases. | Portal API/proto/CLI/docs and explicit current owners; no predecessor storage mutation. | Receipts show acceptance checks, comparable cohorts, failure/missing telemetry honesty, reviewed record reconciliation, capture routed once, and supported claims trace to acceptance evidence. |
| E. Successor disposition and integration surface | Inventory every user-facing Agent Inbox/App Monitor capability and assign a concrete replacement, current owner route, or intentional exclusion with rationale and safe legacy entry. Implement Portal routes/surfaces needed to make the chosen disposition real. | Maintain the feature-level audit in [successor-disposition.md](owners/successor-disposition.md); Portal code only. No predecessor feature work or irreversible retirement. | For every matrix row, demonstrate the Portal flow or named owner route, or show explicit OOS and preserved legacy entry. The audit is not parity or route acceptance by itself. |
| F. Evidence closure and release | Close all 9 P0 targets and 44 acceptance cases against current code/runtime; reconcile PRD, requirements, experience specs and final evidence; obtain two consecutive fresh hostile reviews with no material findings. | Portal requirements/docs, served evidence directory, test/lifecycle artifacts. Independent reviewers own acceptance. | Exact command outputs, requirement-tagged receipts, served screenshots/video or equivalent interaction evidence, lifecycle status, and two no-material-finding reviews. |

The 44-case denominator is sourced from the current requirements registry, not estimated. Workstream overlap is resolved by these boundaries: A owns shell and chat presentation; B owns app identity/embed/viewer and owner bridge; C owns conversation, companion, capture and equivalence; D owns governed composition and Assistant evidence; E owns inherited-capability disposition and only the Portal routes needed for it; F audits evidence but does not substitute for implementation.

## Predecessor capability disposition ledger

The [feature-level audit](owners/successor-disposition.md) inventories Agent Inbox and App Monitor capabilities from both PRDs, their imported requirements, README/legacy-access material, and owner-boundary/architecture docs. Every row names an intended Portal replacement, a named current owner, or an intentional exclusion, then records current Portal status and a preserved access route.

The separate [route reachability audit](../evidence/completion/2026-11-22-successor-route-reachability/README.md) maps all 94 stable IDs to current Portal paths/selectors or the named owner route, and calls out conditional catalog paths and missing feature-specific entry behavior. Its source-level check is not served-route acceptance.

**Disposition is not parity or release acceptance.** In particular, the preserved `/apps/agent-inbox` and `/apps/app-monitor` entries establish ways to open their owners; cited served captures prove only the interactions described in their receipts. A legacy entry does not prove a missing feature works. Keep predecessor data intact and do not infer closure from a route, source implementation, or old registry status. The matrix and current owner receipts remain subject to a fresh challenge before the predecessor-disposition dimension can close.

## Proof contract

All of the following must be recorded with full output or stable evidence path; absent infrastructure is recorded as **unknown**, never passed:

1. `vrooli scenario test portal`
2. `business-health validate scenario portal`
3. `experience-manager spec validate portal --json`
4. `vrooli scenario status portal` plus lifecycle/restart checks appropriate to the final build, including healthy degradation with optional providers absent.
5. Served Studio evidence for required responsive widths and the real embedded owner scenarios. Demonstrate real Live/Shadow where available; inspect; owner logs; report submission; direct open; pin; chat widget; fullscreen/Escape; empty/degraded/recovery paths.
6. Record keyboard path and reduced-motion behavior against the implemented served build. The prototype's accessibility/performance checks do not count.
7. Every P0 completion claim maps to requirement-tagged evidence. The evidence must exercise product behavior and identify its route, selector or API and owner; a passing registry status without its receipt is insufficient.
8. After the suite turns green, commission a fresh hostile review. Address findings, rerun impacted gates, then commission a second fresh hostile review. Both must find no material correctness, edge-case, security/owner-boundary, maintainability or visual-polish gaps. A green suite is the start of review, not closure.

Keep evidence under `scenarios/portal/docs/evidence/completion/` with a dated, indexed record. Do not store credentials or private URLs.

## Scheduler procedure and owner briefs

- The scheduler re-reads this charter and `STATE.md` at unit start; after compaction it also re-reads the method skill's §2–§6. Keep `STATE.md` current and append a concise outcome to `LEDGER.md` at every owner return or review.
- First run an architect pass at effort start, when all open items become small, after any no-score movement, or on drift. A fresh ambition reviewer must accept each workstream plan before staffing it. Reviewers do not execute.
- Use at most four active long-lived owners concurrently in this 8-slot session. Each owner gets a fresh brief (`fork_turns=none`), owns one coherent outcome for 2–6 hours, re-reads this charter at each round, and leaves a checkpoint. Re-task a productive owner at a return; replace after >6h or >8 compactions, a failed outcome, or a checkpoint >2h old.
- The scheduler blocks with `wait_agent(timeout_ms: 3600000)` until an owner returns or a review is due. After recording a return, end the unit. Do not return while all owners are merely working. If no owner is active, staff the next accepted workstream before waiting.
- Every showcase claim gets a fresh, hostile challenger before it is accepted. Challenge the evidence the owner cites; do not judge by lines changed. If a route remains open, re-task or staff the highest-value route. Only a current human-owned decision with no safe alternative can block; route it with recommendation, consequence, answer path and default, while the owner continues independent work.
- Keep this charter stable and below ~25 KB. Current state belongs in `STATE.md`; history belongs in append-only `LEDGER.md`.

Fresh owner brief template:

> Destination: Complete Portal as the unified, production-ready chat and app surface, implement the selected Studio redesign, close its current P0 requirements with evidence, and establish a safe, explicit disposition for every user-facing capability and owner boundary inherited from Agent Inbox and App Monitor. Stance: “the portal is meant to be a successor and replacement to agent-inbox and app-monitor”. Re-read `scenarios/portal/docs/design/PORTAL-COMPLETION-CHARTER.md` at each round start and after compaction. Own only [accepted workstream and outcome]. Read the linked current sources, checkpoint in [path], and return only when [showcase/end state] is demonstrated with evidence and requirement IDs. You may spawn focused workers; keep owner scenarios' state, authorization and host-operation authority intact. Allowed scope is `scenarios/portal/**` and Portal proto contracts; record any necessary scope extension in the ledger before changing another owner. Return changed outcome, proof, unresolved gaps and next highest-value route. Do not claim parity from a shell or checkbox.

## Closure and operator decisions

Do not claim completion because a session or budget ends. Before closure, the manager runs the challenger brief from `LONG_EFFORT_DESIGN.md` §2a twice, each time with a fresh reviewer and current evidence. The destination remains active until two consecutive fresh hostile reviews find no material gaps and all proof-contract items pass or are explicitly unknown with a genuine operator decision that changes scope. A design-only result, a subset of capabilities, or unverified predecessor rows cannot close this goal.

If a human-owned decision becomes unavoidable, open a single concise ask with: recommended answer, consequence of alternatives, default if unanswered, answer route and absolute packet path. Keep unrelated work moving. No operator decision is currently required; data migration remains excluded by the existing PRD.
