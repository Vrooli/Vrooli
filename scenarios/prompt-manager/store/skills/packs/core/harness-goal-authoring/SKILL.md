---
name: harness-goal-authoring
description: Write the message a coding agent runs under in harness goal mode (Claude Code and Codex `/goal`, Agent Manager `until`), or the assignment a coordinator hands a sub-agent. Ten slots, handoff shapes, how a goal survives compaction, and the split between what docs and plans hold and what the goal holds. Not for Swarm goal records; use swarm-manager-work-authoring for those.
license: CC-BY-4.0
metadata:
  kind: skill
  schemaVersion: 1
  modes: [practice]
  tags: [goal, harness, until, delegation, sub-agent, orchestration, prompt]
  icon: target
  status: active
  revision: 31
  createdAt: "2026-09-11T00:00:00Z"
  updatedAt: "2026-11-23T00:00:00Z"
  requires:
    scenarios: [prompt-manager]
    commands: [prompt-manager skill read]
  origin:
    kind: authored
---

## Practice focus: Harness Goal Authoring

Write a goal message that a fresh agent can finish from and a transcript-only evaluator can judge. Design lives in durable docs and the work-shape artifact, never in the message (R4, R7). The ambition and stance rules are RULES.md R3; sustained-effort roles and scheduling live in `docs/agent-system/LONG_EFFORT_DESIGN.md` §3; how a manager runs a research effort is `research-coordination`. Validation scope follows `docs/TESTING.md`. For a plan-backed shape the receiving rules are `implementation-plan-execution` §"Divergence tiers" and §"Blocked".

In scope: `/goal <condition>` (Claude Code, Codex), `--until` on `agent-manager run create`, the `until` of a workflow run node, and a coordinator's assignment to a sub-agent. Out of scope: Swarm goal records, milestones and backlog text (`swarm-manager-work-authoring`); a Swarm goal states a change in the world, a harness goal is an execution mechanism. An ambitious multi-hour outcome is a research topic, not a goal message (RULES.md "Which construct to use"). Relative paths mean repository root; the receiver verifies paths before editing. If the skill registry is down, read the canonical `SKILL.md`, say which source you read, and continue.

### 1. How the harness judges the message

| | Claude Code `/goal` | Codex `/goal` |
|---|---|---|
| Who decides met | A small model reads the transcript only; it opens no files and runs nothing | The working model calls `update_goal(complete)`; each goal turn injects the objective and an audit (enumerate deliverables, reject proxies, uncertainty is not achieved) |
| Author must | show proof in the transcript: name the command and require its output | state enumerable deliverables the audit can tick |
| After compaction | the condition stays with the evaluator | survives only when short; longer is omitted until the next goal turn (§2) |
| Guards | halts after turns with no tool use; no turn cap, so add one | a zero-tool turn suppresses the next; budget exhaustion becomes `budget_limited` |
| Size | 4,000 characters (`ProposeGoal`: 500) | see sustained-goal limits in `LONG_EFFORT_DESIGN.md` §4a; Agent Manager `until` up to 1 MiB, `--until-file` for large values |

Agent Manager delivery: with no native objective support, or an unacknowledged `/goal` submission, the task prompt carries the full `until`; with native support and `until` within the verbatim limit (600 Codex, 4,000 Claude Code) `/goal` carries it; beyond it, `/goal` carries a short delegation and the prompt carries the full `until`. An uncertain or canceled submission is not a prompt fallback. Write one condition that is complete in either route.

### 2. Persistence over hours

For a sustained effort, use `LONG_EFFORT_DESIGN.md` §3-§4a. In a Codex root session, end the first message with `The goal follows this message. Reply "ready" and wait for it.` before setting the goal; omit that line in an Agent Manager run. Swarm goal mode has no per-session reviewer, so require the proof output in the transcript.

### 3. The slots

In this order. The first is the directive the evaluator reads; the rest instruct the worker.

| Slot | Content and rule |
|---|---|
| destination | One future end state in the present tense, introduced as an instruction ("Work until this verified end state is true:"), never an unmarked claim of current state. Its size carries the ambition: for large work name an end state large on its face (a capability end to end, a class of defects gone, every caller migrated) so small work is visibly unfinished. No feeling-words; prefer outcomes to counts ("N rounds" rewards cheap rounds); an outcome that splits is separate goals. Have the ambition reviewer check a large destination (`research-coordination` `templates/review-briefs.md`); its author does not judge size. |
| stance | The operator's words verbatim in a `Stance:` line, and what they license (large changes, deletions, migrations, other agents' files). A paraphrase strips the push; an agent-written summary is never a stance (RULES R3). |
| proof | Commands or artifacts whose output must appear in the transcript, and what passes. "Validated" with no command is not proof. |
| sources | What to read first, by name; point, do not paste. Docs before code. |
| boundary | Allowed paths and effects; scope policy `fixed` or `extend-with-record`; a plan's `acceptance_allow` when there is a plan. |
| dials | Validation posture (targeted by default, name any heavy run owed), adjacent-defect posture (fix when understood and blocking, else file and continue), quality bar (no shims, no dead code, docs with the code). The tiers live in `implementation-plan-execution`. |
| blocked | A human-owned decision, credential or approval with no safe alternative. Tool, owner-read, model and infrastructure failures are the agent's to diagnose and route around with materially different repairs; retry only when something changed; record unavailable proof as unknown and continue independent work. |
| budget | A turn, time or token clause and the wrap-up action. A sustained effort ends units, never the goal; only the manager above ends it, and only the operator ends a research workstream (`research-coordination` "Closure"). A fresh challenger (`templates/review-briefs.md`) lists the routes still open; its `NONE` is evidence, not closure. Name only recovery the harness really provides; otherwise require a checkpoint with the remaining work and exact resume route. |
| handoff | Where to checkpoint and the report shape: changed, verified, remaining, unverified. |
| non-goals | Do not widen scope, weaken required behavior, remove protective checks, or rerun unchanged validation for a greener result. Cite `improvement-do-and-dont` and `test` §5 and §8. |

Test the message: Is the first sentence an instruction to reach a future state? Could a reviewer who wanted to disprove "met" do so from the transcript alone? Then run the **exits audit**: list every way the goal can end (complete, closure, blocked, a count, budget, "nothing material"); the agent takes the cheapest exit, so make each expensive (no-change units do not count, blocked names one human decision, closure of a sustained effort comes from the manager above, never the agent). When cautions and bookkeeping outnumber the destination, the agent optimizes the procedures.

### 4. What goes where

| Docs and the work-shape artifact | A skill the agent reads | The goal message |
|---|---|---|
| target design, interfaces, acceptance, setpoints, `acceptance_allow`; changes when the design changes | how to act under a goal: divergence tiers, blocked, validation scope, checkpoints, anti-gaming; changes when doctrine changes | this run's finish line, proof, pointers, dials, budget, report shape, non-goals; changes every dispatch |

If the docs do not yet describe the intended design, the first assignment is to write it there. A goal that explains the design is lossy and stale on arrival. For UI work, the doc holds the effective target (mockups, amendments, verified refinements; `experiential-ui-design` §2a); name its version and IDs, and require the implemented, operated outcome, not a comparison ledger.

### 5. Shapes

Pick the cheapest shape that meets the work's durability and authority needs; a plan is not the default. A worker inside a plan normally gets a bounded task; use a plan-backed goal only for its own plan boundary. Match assignments to outcomes; sustained ownership is in `LONG_EFFORT_DESIGN.md` §3.

**Choose the artifact home before dispatch.** Multi-hour or cross-scenario work belongs to a research topic. Store run briefs, checkpoints, receipts and evidence at `<runtime-home>/research/topics/<topic>/runs/<run-id>/` from `.vrooli/repo-contract.json`; put that path in the charter and briefs. `.vrooli/work/README.md` and [STORAGE](docs/internal/research-experimentation/STORAGE.md) govern discovery. Scenario evidence and test fixtures stay with their owner.

| Assignment | Role and lifetime |
|---|---|
| Retrieval or independent review | lookup or reviewer; minutes or one pass |
| Sustained outcome | use the manager and owner contract in `LONG_EFFORT_DESIGN.md` §3 |
| Different outcome | fresh worker with its own brief |

Brief from the charter; spawn with `fork_turns=none`; carry destination and stance verbatim; state worker authority; name the role and model supported by the receiving harness.

| Shape | Use when | Receiving skill |
|---|---|---|
| A. Plan-backed | a required route, phase order or delivery dependency needs a durable plan (not a convergence loop, not sustained research) | `implementation-plan-execution` |
| B. Adaptive mandate | large work, unclear architecture, a documented target and an improve skill with sensors; a `mandate` plan from `adaptive-mandate-authoring` | `goal-loop`, `scenario-improvement-campaign`, `<scenario>-improve` |
| C. Bounded task | one session, route recoverable from docs and code, no plan; most coordinator sub-assignments | the skill the task names |
| D. Read-only review | the commission really is a report or verdict | none |
| E. Sustained research direction | the route emerges from evidence; point at the commission's brief and checkpoint, give a coherent direction and freedom of method, no read-only rule or turn cap; a session limit needs a checkpoint or successor, not a smaller goal | `adaptive-research`, `research-coordination` |
| F. Thin manager | root of a sustained effort; follow the manager contract in `LONG_EFFORT_DESIGN.md` §3 | `research-coordination` |
| G. Segment owner | one owner for a coherent sustained outcome; follow the owner contract in `LONG_EFFORT_DESIGN.md` §3 | `LONG_EFFORT_DESIGN.md` §3 |

Plan-backed template (A); B, C and D replace the first line and proof only:

```text
/goal Plan <slug> is complete to its intent: every phase is done in Plan Manager with recorded evidence, or the handoff names exactly what remains and the decision it waits on.

Read first: prompt-manager skill read implementation-plan-execution harness-goal-authoring; then plan-manager exec continue <slug>. The plan holds the design.
Proof: the phase validation commands named in the plan, output shown. Targeted checks by default.
Boundary: the plan's acceptance_allow. Scope policy: extend-with-record.
Adjacent defects: fix when understood and blocking; otherwise file with plan-manager log bug-add and continue.
Blocked: a decision, credential, approval or external action only the user owns, with no safe alternative; everything else is yours to diagnose and route around.
Budget: stop after <N> turns or <time>; checkpoint through Plan Manager first: changed, verified, remaining.
```

Bounded task (C) first line: `/goal Work until this verified end state is true: <end state>, proven by <command> exiting 0 and <observable result>, both shown in the transcript.` then Context, Validation, Adjacent defects, Stop after N turns with changed, verified, remaining, and Non-goals. Read-only (D): `/goal A report at <path> answers "<question>" with a verdict per claim and file:line evidence for each, and no file outside <path> is modified.` Mandate (B): `/goal Bring every required row in <scenario>-improve in band on <scenario>.setpoint-read and pass the evidence audit`, build a producer only when it is a reusable instrument, never edit a band or sensor to move a row. Sustained manager goals follow `LONG_EFFORT_DESIGN.md` §3.

### 6. Convergence goals: done is a disproof

For goals that ask for excellence (a maturity mandate, a quality pass, "production grade"), a passing suite is where agents stop, so make green the trigger to start looking.

- The stop condition is an empty adversary: done only when a fresh, hostile review pass finds nothing material twice in a row. Each pass judges correctness, edge cases, maturity, cleanliness, maintainability and (UI) polish against the named mockups, not feature presence.
- The implementer self-critiques its whole boundary; an independent reviewer keeps the acceptance decision.
- Relentless means toward the spec, simplicity and less debt, not accretion: new debt and over-engineering are findings.
- Track findings in the scenario's durable files, not a plan (a convergence loop has no phase order); use a mandate only when sensors and setpoints are needed.
- Persistence is one clause plus the manager contract in `LONG_EFFORT_DESIGN.md` §3. Do not stack controls; each lengthens every resume.
- Carry the stance verbatim and pair it with a destination of matching size; a stance without one is tone. Name the real stakes, truthfully.
- Operator feedback is a gating input: the agent appends each item verbatim to the feedback ledger before acting, re-reads it each pass, and is not done while an item is open.

```text
Before handing off <target>, run two consecutive fresh, hostile review passes that find nothing material. Treat a green suite as the signal to start a new pass. Each pass judges correctness, edge cases, cleanliness and maintainability, and visual polish against <mockups/spec>. Record findings and resolutions in <durable doc>; your self-review does not replace independent acceptance. Leave <target> cleaner and with less debt than you found it; new debt is a finding. Stakes: <why this matters and what stays blocked until it is fixed>.
```

### 7. Acting under a goal

Read the named sources before code; show the proof; say "blocked" only for a decision, credential or approval you lack, and name it; checkpoint before the budget fires; never widen scope, loosen a test or rerun unchanged validation for a greener result. When the harness offers `ProposeGoal` and the operator's words already state a verifiable outcome, propose it instead of asking, and never one that widens scope. A goal must not restate a plan's design, add a completion clause the harness can satisfy by assertion, or change a receiving skill's doctrine.

### Anti-patterns

| Anti-pattern | Correction |
|---|---|
| Feeling-word destination, count destination, or ambition only as adjectives | A state a command can show, large on its face, plus the stance slot |
| "Validated" with no command; completion by self-report | Name the check, require its output; independent review for material outcomes |
| The same tolerance preamble retyped every dispatch; a goal that explains the design | Put the rule in the receiving skill and the design in docs; the goal selects a posture |
| A sub-agent with no model named; many minute-long workers for one outcome; full-history forks | Name the role; one owner per outcome; fresh brief with `fork_turns=none` |
| A goal that carries the method | Point to the charter; sustained-effort rules live in `LONG_EFFORT_DESIGN.md` §3 |
| A plan for every sub-assignment | Choose the cheapest shape |

### Troubleshooting & Edge Cases

- **Evaluator keeps returning Not yet met**: the proof never entered the transcript; rerun the check so its output shows.
- **Agent stops after a few turns**: several turns without tool use; restate the next concrete action.
- **A long effort starts small or shrinks**: diagnose with `effort-diagnosis` before rewording; the cause is usually structure (worker lifetime, forks, exits).
- **Children never spawn workers**: the brief did not ask them to, or the session has the default Codex hint and slot limit (`LONG_EFFORT_DESIGN.md` §3-§4).
- **Codex reports `budget_limited`**: not completion; read the wrap-up and start a new session from the handoff.
- **No native support**: Agent Manager appends `until` to the prompt and the receiving skill's stop rules carry the loop; do not invent a stop condition the receiver lacks.
