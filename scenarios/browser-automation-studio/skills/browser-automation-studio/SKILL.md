---
name: "browser-automation-studio"
description: "Set up browser capture locally, take a real browser screenshot, and author, execute, or improve typed Browser Automation Studio workflows. For access to a permissioned shared session, use browser-agent-access."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["automation", "browser agent access", "browser session", "shared session", "workflow", "learning"]
  icon: "play"
  status: "active"
  revision: 57
  createdAt: "2026-09-04T00:00:00Z"
  updatedAt: "2026-11-27T00:00:00Z"
  requires:
    scenarios: ["browser-automation-studio", "git-control-tower", "program-runtime", "vrooli-memory"]
    commands: ["browser-automation-studio", "git-control-tower ux-capture", "program-runtime", "vrooli-memory"]
  learning:
    scope: "bas-usage"
    capture: "every attempt"
  origin:
    kind: "authored"
---
## Tools focus: Browser Automation Studio

Use BAS for captures, typed browser workflows, and bounded intent navigation.
BAS owns execution and version history. The usage skill chooses the route;
`browser-automation-studio-improve` regulates BAS itself.
For a coding agent that needs a permissioned shared browser session, discover
and read `browser-agent-access`; this skill focuses on BAS workflow authoring
and execution.
Scenario acceptance cases under `bas/` belong to `e2e-testing`.
Roles and step rungs follow `path:docs/agent-system/SKILL_AUTHORING.md`.

### Choose one operation

Read rows in order; the first matching row is the next step.

| Situation | One step |
|---|---|
| Operation or inputs are unknown | Read `browser-automation-studio <group> help`. **[S1]** |
| Setting up browser capture for the first time | Follow `path:scenarios/browser-automation-studio/docs/START-HERE.md` under “Set up browser capture locally” and inspect the smoke-test PNG. **[S0]** |
| Need one page without interaction | Use `git-control-tower ux-capture` for a screenshot, frozen HTML, or page outline, or `browser-automation-studio capture` for page-load video and execution artifacts. **[S1]** |
| Have the authorized workflow UUID and exact revision | Run `browser-automation-studio.do-task` with task, workflow_id, version and declared parameters. **[S3]** |
| Need to find a reusable flow | Run `browser-automation-studio.find-flows` with task and scenario when applicable. **[S3]** |
| Search returned a candidate | Read `browser-automation-studio workflows get <workflow-id>`; verify project, definition, revision, parameters, and authority before selecting it. Relevance alone does not authorize execution. **[S1]** |
| Have a new typed candidate with an explicit outcome assertion | Run `browser-automation-studio.author-flow` with flow, project_id and name. It validates, executes once, and saves only a candidate with complete passing assertion evidence; pass optional `parameters` as the ExecutionParameters object for that run. **[S3]** |
| A saved workflow failed and a repair candidate is ready | Run `browser-automation-studio.author-flow` with flow, workflow_id and expected_version. Existing assertions, graph topology, metadata and settings must remain intact; optional `parameters` reach the single candidate run unchanged. **[S3]** |
| No reusable flow exists and an authorized browser session is available | Run `browser-automation-studio.navigate-intent` with session, prompt, selected model and max_steps. **[S3]** |
| Navigation reached the goal and the task is safe to repeat | Re-run `browser-automation-studio.do-task` with `qualify=true` and the task `postconditions` so the candidate becomes a saved, independently verified revision the next run can reuse. Never on a send/purchase/delete task against a real account. **[S3]** |
| Need a navigator before intent navigation | Read `browser-automation-studio vision-navigation list-navigators`; use its current route/model contract. **[S1]** |
| Need to diagnose the failed operation | Read `browser-automation-studio executions timeline <execution-id>`. Preserve the failed step and evidence for the repair candidate. **[S1]** |
| Need to change the acceptance contract itself | Route through `scenario-work-ladder` for the owner scenario; an automated repair cannot weaken checks. **[S0]** |

Reuse a matched flow instead of reconstructing it. For a successful unfamiliar
path likely to recur, draft a parameterized typed candidate with explicit
preconditions and outcome assertions, then run author-flow. A navigation success
does not automatically establish a replayable workflow. Retain its navigation ID
as provenance when recording the authoring attempt.

### Program contracts

Use these declared programs for reusable browser work and its bounded evidence:

| Program | Purpose | Required inputs |
|---|---|---|
| `browser-automation-studio.author-flow` | Validate and save a typed workflow candidate | `flow`, `project_id`, `name`; optional `parameters` is the unchanged ExecutionParameters object for its one ad hoc run |
| `browser-automation-studio.do-task` | Search and recommend, execute an authorized revision, author a candidate, navigate, or qualify a navigation into a durable revision | `task`; then `workflow_id`+`version`(+`advice_attempt_id`), or `flow`, or `session`+`model`, or `navigation_id`; optional `parameters` follows candidate authoring and qualification verification; add `qualify=true`+`postconditions` to persist and verify what navigation found |
| `browser-automation-studio.find-flows` | Find reusable flows for a task | `task`, optional `scenario` |
| `browser-automation-studio.learning-read` | Read comparable browser-task learning outcomes | `operation`, `context_key` |
| `browser-automation-studio.navigate-intent` | Navigate an authorized session toward an intent, or resume one | `session`, `prompt`, `model`, `max_steps`, `wait_millis`; or `navigation_id` |
| `browser-automation-studio.setpoint-read` | Read the BAS improvement board | optional window inputs |
| `browser-automation-studio.smoke-flow` | Run a bounded smoke workflow and report evidence | `workflow_id`, `version` |

Invoke one with `program-runtime library run <name> --input key=value`; preserve
the execution and workflow revision as evidence.

For `browser-automation-studio.find-flows`, `partial` with
`signals.degradations` means the named Search Hub leg is unsearched. Keep any
valid saved-workflow or workflow-health candidates, but do not treat an empty
Search Hub result as evidence that no reusable flow exists. A complete healthy
empty result remains a valid miss.

For `browser-automation-studio.do-task`, `signals.search_status=partial` means
the nested find-flows result is incomplete. The parent preserves its candidates
and `signals.search_degradations`, and stops before workflow selection or
navigation. Inspect the degraded leg before choosing a candidate.

Repair starts with the failed execution and selected version, then changes the
smallest cause (for example a navigation selector or wait). The old version
remains available. Do not replace a failed flow until the candidate passes.
If the expected revision changed, read the current definition and reconsider
the candidate; do not overwrite another author's work.

### In-use settings

| Symptom | Allowed move | Record |
|---|---|---|
| Authentication expired | Inspect `session-profiles list`; refresh through the site's authorized login flow | Profile and resulting execution |
| Content has not become ready | Select an explicit readiness condition through capture/workflow inputs | Condition and observed result |
| Known workflow is available | Supply its UUID and revision directly to do-task | Reused workflow and saved orientation effort |
| Navigation reaches its budget | Preserve partial progress; narrow the next authorized attempt | Failure fingerprint and unresolved outcome |

### Verification and authority

Use the existing workflow labels, routed test storage, and execution gates.
A test fixture must not drive an arbitrary production workflow discovered by name.
Check that explicit assertions cover the user's actual request; a completed
workflow proves only its asserted behavior. Unknown or stale evidence is not success.
Keep browser sessions and service lifecycle under their owning CLI operations.
Single commands remain CLI leaves because wrapping them adds no useful composition.

### Producing video evidence

Read `path:scenarios/browser-automation-studio/api/services/export/README.md`
§"Continuous recordings and presentation" before a styled recording export.
Choose viewport, frame and cursor before capture. A continuous source and a
screenshot replay have different timing and pointer evidence. Preserve an explicit
raw/stylized choice; saved settings alone do not prove styling was applied.
Inspect the actual export's raster, first/action/result/end frames and audio.
A failed frame budget is a request to reduce FPS or shorten the section, not to
truncate its ending. Keep pointer pixels from recordings; do not invent a second
trajectory. Use `launch-video` for audience, story, source/proof scope, cut craft,
final-file review and delivery. These are distinct from a completed BAS execution.

### Learning and program use

Use `bas-usage` for comparable task evidence. Keep target, profile, and
relevant version contexts distinct; remembered selectors and endpoints require
current verification.

The declared do-task, author-flow, smoke-flow, and navigate-intent programs use the
learn verbs. Inspect their outcome and delivery receipt (`learning_json` on
`program-runtime programs get <id> --json`); nested calls share the parent attempt.

`do-task` returns `signals.learning.feedback_ref`; preserve this opaque reference
with the answer. Later user or downstream evidence can call
`learn.feedback(ref, "contradicted", evidence, dimension="usefulness")` without
re-executing the task. Child workflow/navigation references remain in result signals.
The existing `advice_attempt_id` protocol remains supported; prefer
`advice_feedback_ref` for new search-then-execute callers.

Task identity includes site, normalized task text, `profile_id`,
`environment_revision`, and the postcondition digest. Supply opaque profile and
relevant environment identities to avoid pooling incompatible accounts or versions.
Memory target notes are recalled and supplied as bounded advisory navigator context.

For one-call routing, set `auto_select=true`, `authorized_workflows` to exact
`workflow_id@version` values, and `postconditions`. Search and Memory rank only
those authorized candidates. The selected revision must contain the requested
assertions before execution. Both do-task and smoke-flow check exact artifact
eligibility; later contradictory feedback disqualifies that revision, and an
unavailable eligibility read cannot justify automatic reuse. With no matching candidate, an existing `session`
and selected `model` enable bounded navigation. Search advice grants no authority.

Navigation starts once and resumes through `navigation_id`; `wait_millis` is a
single server-side wait, up to 300000. Supply `postconditions` as bounded
`{selector, mode, expected}` observations (`exists`, `text_equals`,
`text_contains`, or `count_equals`). Supply `extraction` as
`{name, selector, attribute?, limit?}` entries. The Playwright navigator checks
these against the final page and returns named arrays in `signals.output`,
limited to 32768 bytes. A model's completion claim alone remains unverified.
`effect_policy=read_only` permits only wait/done navigator actions and final DOM
observations; click, type, navigation, and other possible effects are refused
before execution. This does not prevent autonomous background behavior already
running in the page. `explicit` uses the task's existing authority. Claude Code
navigation rejects constrained task contracts rather than silently ignoring them.

Recorded steps are returned as `candidate_flow`; they are never automatically
replayed to harden a task that has already executed. Missing/failed assertion
evidence prevents persistence. A qualified workflow is not automatically approved
for another task or account.

**Closing the loop: `do-task --input qualify=true`.** Without qualification, BAS only
ever gets better at reusing flows a person already authored — the expensive navigation
path is rediscovered every run and converges on nothing. `qualify=true` persists the
candidate with `author-flow` and then executes the *persisted revision* against the
task's own `postconditions` with `smoke-flow`; only that second execution earns the
`preference` note, so the evidence is comparable to what the reuse route produces.
When the caller supplies `parameters`, do-task forwards that same ExecutionParameters
object to candidate authoring and persisted-revision verification. Omitted parameters
leave author-flow's ad hoc execution at BAS defaults.

It costs one authored ad hoc run plus one execution of the saved revision, so it
repeats the task's effects. Pass it only where that repeat is authorized and safe —
a read-only task, an isolated fixture, or a test account — and never on a
send/purchase/delete task against a real account. It requires `postconditions`
(an unasserted replay verifies nothing) and refuses without them. A failed
qualification records an `avoid` note and never downgrades a task that already
verified on the live page; the run reports `qualification_failed` separately.

For direct operations without automatic learning, use the manual path in
`prompt-manager skill read vrooli-memory`. That skill owns attempt fields,
advice decisions, measurements, and capture recovery. Never record device or
browser contents, credentials, or private URLs in memory.

Read `prompt-manager skill read program-runtime` when invocation or result
handling is unfamiliar. The selected program contract owns inputs and statuses.
Use Memory's receipt recovery for pending capture; repeating a domain operation
does not repair capture. Domain success requires the assertions described above.

### Troubleshooting & Edge Cases

| Result | Next action |
|---|---|
| selection_required | Select the exact authorized workflow UUID/revision or a candidate/session; nothing was executed |
| version_conflict or repair baseline changed | Re-read the current definition and revise against that baseline |
| validation_failed or preserved assertion refusal | Correct the candidate; changing acceptance requires owner contract work |
| execution_pending / still_running | Retain execution ID; use the owner's documented observation path without rerunning |
| selector_not_found, timeout, auth_required | Inspect the failed timeline entry and relevant session before one repair attempt |
| no_grant / not_run_eligible | Follow the runtime's exact grant/refusal path under existing task authority |
| scenario_unreachable | Read lifecycle status; retain an unavailable outcome |
| memory_unavailable | Complete the permitted operation and retain its uncaptured record |
| No repeated-use improvement | Compare learning-read cohorts and route through the improve skill |

The do-task program delegates capture to runtime metadata.
Its outcome remains unknown for completed workflows or navigation alone.
Only a child that explicitly verifies assertions and supplies evidence may report
verified_success. The learning-read program delegates comparison to
`lib.vrooli_memory.compare_outcomes` and retains BAS's seven metric rows.
It preserves full cohort identities, resolved comparison windows, reliability,
and the shared partial, unavailable, or refused status. Incomplete timelines,
missing assertion results, and unrecognized execution states remain unknown.
Promote stable orchestration to programs and durable policy to BAS; remove
superseded workaround prose when the owner gains the operation.
