# System Design

The one design document. File shapes, the courier's rules and the desk's state files are in
[`../reference/FILE-CONTRACT.md`](../reference/FILE-CONTRACT.md); choices, alternatives and
switch costs in [`../DECISIONS.md`](../DECISIONS.md).

## 1. Shape

A Go API, a thin CLI and a phone UI over it. The API reads the research home and the Codex
session homes (`~/.vrooli/state/vrooli/web-console/sessions/codex/<session>/`), runs the
skill scripts, types into Web Console sessions only on the operator's action, and carries
decisions to and from Notification Hub. No database: a memory cache keyed by path, size and
mtime. `api/internal/home` parses everything the desk shows and returns each derived field
as `{value, known, source_path, observed_at}`. Other readers each have one purpose:
`api/internal/writer` reads a file it appends to (and a charter for the Steering line),
`api/internal/launch` reads the stance and kernel it types, and the skill scripts
(`packet.py`, `mission_check.py`) parse packets and missions. `api/internal/writer` makes
every desk write.

The optional scenario dependencies are `web-console`, `vrooli-events`,
`data-backup-manager`, `agent-manager`, and `notification-hub`, declared in
`.vrooli/service.json`. Data Backup Manager uses `startup_policy: try_start`; the
other four use `ignore`. The capability registry reports availability for the
capabilities it exposes, and calls use bounded timeouts. An unavailable peer
leaves its associated fields unknown or the associated action pending; a timed
out check says "not reached just now". A start command is offered only for a
scenario its lifecycle does not list running. Python tooling is a local host
capability, not a scenario dependency.

## 2. Surface

activity: `GetOverview`, `ListCommissions`, `GetCommission`, `ListTopics`, `GetChanges`.
launch: `GetLaunchOptions`, `Preflight`, `Build`, `GetLaunchMessages`, `Launch`, `GetLaunch`,
`Control`, `TestLaunch`, `GetLaunchTest`. operator: `ListNeedsYou`, `Answer`, `AddEntry`,
`EnableSteering`, `ListReviews`, `AddVerdict`, `SetCourier`, `TestCourier`, `MarkSeen`. The
CLI has one verb per RPC (`research-desk help`; `cli/manifest.json`). `ListNeedsYou` is also
the courier's dry run. REST exceptions: `GET /health` and the home file route
(FILE-CONTRACT §1). Protos: `packages/proto/schemas/research-desk/v1/`; `make endpoints` generates
`.vrooli/endpoints.json`.

**Codes for clients, words for people.** Clients branch on codes, never on sentences:
`DeliveryReason`, `EntryReading`, `WebConsoleAccess`, `DerivedTime.at_least`, the capability
`status` (`available`, `unavailable`, `unknown`), the changes `Baseline`, and each blocker's
`recommended`. A sentence says what is wrong and what the operator can choose and names no
command; a command-line next step travels beside it (`shared.CommandHint` on an error,
`Lens.command` on a lens), printed by the CLI as "(next: …)". Limits come from the skill's
`limits.json` through the API (`packet_limits`, `entry_chars_max`), never from a copy.

## 3. Recognition

For a managed native launch, the run receipt binds the Web Console session and
thread. Other goals naming the charter appear as related, even if newer.
OpenCode uses the verified launch receipt and the matching Agent Manager root
run, session and charter. A completed process needs a matching engine stop
event before the Desk reports it stopped. A closure or settlement then marks
the commission ended. If the runtime cannot confirm the binding or stop, the
state remains unknown and the verified start and deadline stay visible.

The following recognition rules apply to Codex sessions without a managed binding.

**exact**: `LAUNCH.json` names the session, or the commission's absolute charter path appears
in a `thread_goals.objective` (any status; `goals_1.sqlite` opened `?mode=ro`) or a
`history.jsonl` entry starting `/goal ` in any Codex home. An objective that points at
`<home>/attachments/<id>/goal-objective.md` is read from that file. **related**: any other
`history.jsonl` entry naming the folder; shown, never used for state. State uses the newest
exact match; only matches from a day before the packet's earliest file onward count. No match: `unknown`; transcripts are not searched.

## 4. Commission state

Derived on every read, never stored, from: packet files, `LAUNCH.json`, the exact thread's
goal status, the TUI process (a non-app-server `codex` whose environment has
`CODEX_HOME=<home>`), the newest write (commission files, the home's newest rollout,
`topics/<t>/runs/<commission>/CHECKPOINT.md`) and the allowance end (goal `created_at_ms`
plus the allowance in `KERNEL.txt` or the spec).

| State | Rule, first match wins |
|---|---|
| `ended` | discarded in `LAUNCH.json`; goal `complete`; or allowance passed and no TUI |
| `prepared` | complete packet, no match, no `LAUNCH.json`, no goal naming the charter in any readable Codex home, `STATE.md` and `LEDGER.md` unchanged since the build |
| `unknown` | no exact match |
| `stopped` | no TUI, goal not `complete`, allowance not passed; **recoverable** when its goal was `active`, `usage_limited`, `budget_limited` or `blocked`, the allowance end is known, the folder is intact and nothing a person did ended it (no `stop` control, not superseded, not under Agent Manager) |
| `live` | TUI, goal `active`; `stalled` after 70 minutes without a write |
| `paused` | TUI, goal `paused` |
| `limited` | TUI, goal `usage_limited` or `budget_limited`, or `blocked` when the turn error below cannot be read; a `usage_limited` goal is resumed at the quota reset (Quota stalls, §6) |
| `halted` | TUI, goal `blocked`, and the thread's rollout says its newest turn ended on an error |

**Halted.** Codex marks a goal `blocked` when a goal turn ends on an error (a dropped stream,
an overloaded model, a refused model, flagged content). The desk reads the newest turn boundary
of the exact thread's rollout (`task_complete` with an `error`, read back from the end, at most
`num[threshold]:16` MiB) and classifies the error with `packages/codex-rollout/turn_errors.json`: rules match
`codex_error_info`, the HTTP status and message text to a class (`transient`, `capacity`,
`output_limit`, `configuration`, `policy`, `unrecognised`), and each class names its recovery.
The table is the one place both live; a new error shape is a rule, a policy change a field. The
commission's `halt` carries the error, its class and the recovery plan (§6). A usage or budget
limit stays `limited`; it is a quota stall, not a halt (below).

**Recoverable.** After a host restart or crash no window is open, so a commission that was
running reads `stopped`. When nothing ended it, its `flags` say `recoverable:` (`now`,
`commissions`, `commission`; `commissions --state stopped` lists them). The desk never
relaunches by itself: a relaunch starts a session, which is the steward's authority
(`build --relaunch-of`).

A `SETTLEMENT.json` records how a commission without a structured closeout ended — `landed`,
`incomplete` (with its owner and next step) or `superseded` (FILE-CONTRACT.md §3a; older records
read `closed`, `closed_partial`, `continued_elsewhere` and `prepared` in those words). A valid
settlement ends the commission unless a window for it is still open, so an ended run never stays
`unknown` once its disposition is recorded. Completed records include cited activity start/end
times used by historical overlap checks; a never-launched packet superseded by a named one has
none. Its citations are relative to the research home and must resolve to regular files under
that home. The record is immutable.

**The operator's word.** An `unknown` commission carries `never_started`: it may launch on
the operator's word only when the packet is complete, there is no `LAUNCH.json`, and no
match or goal naming the charter was found in any Codex home the desk can read (unreadable
homes are named).

**When an entry is read** (`entry_reading`): `never` (ended), `not_until_steering`,
`next_unit` (live), `after_resume` (paused, limited or halted), `at_start` (prepared or stopped), else
`unknown`.

The supervisor's status line is shown beside the state as a claim. When commissions overlap
when they share a topic and their intervals intersect (start to now while a window is open,
else to the known end, else to the last write: "stopped or ended (allowance unknown)");
`open_overlaps` are the pairs open now. A
topic reports its newest run-folder write (with its commission), `mission` and `last_review`;
a write its commission's state does not explain carries a note. `ListTopics` also returns
bounded navigation metadata for optional `CURRENT.md`, `TOOLS.md` and regular files under
`feedback/`. These are links and evidence only: the desk does not parse their contents,
duplicate their state, or make them prerequisites. The existing read-only `route[example]:/api/v1/home/<path>`
route serves each linked file under the research-home boundary.

## 5. Launch

**Preflight** gates a spec or a commission (`packet.py preview` or `check`) and gives each
topic a verdict over every commission naming it (found from the `PACKET.json` spec, a
`### Card` link, a charter link, or run folders `topics/<t>/runs/<commission>[-<suffix>]/`).

**Blockers and supersession** (the one statement of these rules). An earlier commission
blocks when it is `live`, `paused` or `limited`, or `unknown` with an open or unchecked
session, an unknown last write, or a write in the last 24 hours; an older quiet `unknown` is
listed as `quiet`. Each blocker offers `supersede` and `run_alongside` and a `recommended`
choice with its reason: supersede when paused or limited past its allowance, or when
`unknown` and stale (below); run alongside when `unknown` with no session or goal found
("nothing to stop; it stays launchable"); none otherwise. The request resolves each blocker; the spec's `run_alongside` and `supersedes`
count as choices and the request wins. `stopped` and `ended` commissions block nothing (their
newest checkpoint is offered as `read_first`), and neither does one with a `SETTLEMENT.json`
or `CLOSURE.json` and no live goal: it has ended. A commission that is itself `unknown`
launches only on the operator's word. Choices made before a packet exists go to `Build`,
which writes them into the spec, so the charter names them. Before anything launches, every
superseded commission with an open window must pass the checks of §6, or the whole launch is
refused naming it, except a stale one: `unknown`, its Codex thread unknown, and no write for
12 hours. That one is recorded as superseded with that reason, and nothing is typed into or
ended for it; the launch then stops each through its own session (a failure is step
`supersede`, nothing new starts) and marks it discarded with `superseded_by`, so it derives
`ended`. A packet launched as it is records a supersede chosen at Launch in the two
`LAUNCH.json` files only; the desk never rewrites `README.md`.

**Suggestions.** `GetLaunchOptions` with topics returns stance quotes, as written, from the
newest desk-built `PACKET.json` naming them, else the quoted lines of the newest started
one's `STANCE-MESSAGE.txt`, else none and why; plus workstreams and `limits.json` defaults.
Preflight also gives `owner_reading` and, for an existing packet, `packet_state` (its
`STATE.md`, first `num[threshold]:12` lines or `num[threshold]:800` characters, verbatim); neither blocks. **Build** runs `packet.py build`. **Relaunch** (`build --relaunch-of <id>`) rebuilds
from the old `PACKET.json` spec with `supersedes` set and `carry_baseline_from` when the old
commission has a `BASELINE.json`.

**Automatic launch** (`launch/launcher.go`) runs in the background through Web Console's HTTP
API with `X-Idempotency-Key: <commission>#1`: a persistent session running
`vrooli-agent-launcher --agent codex -- --yolo -m <model> -c model_reasoning_effort=<effort>`
(its own `CODEX_HOME`) under Web Console's `idle` policy for `session.idle_archive_after` in
`limits.json` (default 6h): once Codex has written nothing for that long with no goal active and
no turn or sub-agent running, Web Console archives the session to free its memory and notes why,
and Reopen brings the thread and its goal back (the commission then reads `stopped` or `ended`
until reopened); paste the stance; wait for `ready`; type `/goal <kernel>`; verify the
goal is `active` with the kernel as objective. Each Enter waits one second and the input row
is read back ([Codex measurements](../internal/evidence/codex-measurements.md)). Steps go to
`LAUNCH.json` (FILE-CONTRACT §3); nothing else is sent. **Manual**: `GetLaunchMessages` gives
the charter path, stance and kernel to copy. **Launch test** runs the automatic path on one
labelled throwaway session with a completing kernel, then pauses, resumes and stops it.

## 6. Control

Only on the operator's action (one exception: automatic recovery, below), only for an exact
match with a TUI, through Web Console
terminal input; each is recorded in `LAUNCH.json` `controls`. Before typing, the session must
show the commission's own thread with the cursor in Codex's input row and no choice open, or
the control is refused. Pause and Resume may go in during a turn; Re-send stance and Stop
wait for an idle input row.

| Action | Mechanism |
|---|---|
| Wind down | `OPERATOR.md` entry `wind-down`, read at the next unit; the desk writes one 30 minutes before the allowance and pauses the goal 15 minutes after it if the closeout did not |
| Pause, Resume | `/goal pause` or `/goal resume`, Enter; only an active goal is paused, only a paused or halted one resumed |
| Stop | `/goal pause`; Ctrl+C twice when idle; stop that home's app-server; verify no TUI. Never delete the session |
| Discard | Stop if open, then `discarded` with the operator's reason |
| Re-send stance | paste `STANCE-MESSAGE.txt` again, Enter |

A control runs detached from the request for up to two minutes, so a dropped connection
never leaves half a stop.

**Automatic recovery.** Every minute the desk's writer instance passes over `halted` and
`limited` commissions. A halt whose class resumes, with allowance left, gets `/goal resume` typed into
its own thread through the Resume path above (same readiness checks), `backoff[n]` after the
error (transient: 2, 5, 10 minutes; capacity: 10, 20, 40), at most `max_attempts` within the
class's `window`. Each commission is re-read under its claim first, so one halted turn gets one
attempt per due time. A halt escalates instead, once, when its class never resumes
(configuration, policy, unrecognised), the cap is reached, the error is older than the class's
`stale_after` (nobody acted while it was fresh), or the allowance ended or is unknown. Every act
is a `recoveries` entry in `LAUNCH.json` (FILE-CONTRACT §3). An escalated halt, and a resume
over ten minutes late (the pass is not running), is a window flag: `now` prints it and the
steward's commission-fog risk reads it from `now --json`, so the steward, not the operator,
decides whether to resume (`control <id> resume`), relaunch or stop it. A halt about to be
resumed is not flagged.

**Quota stalls.** The same pass resumes a `usage_limited` goal at the quota's reset: the reset
time is the newest `token_count` record of the exact thread's rollout whose window is at 100%
(the frames Agent Manager ingests as quota observations, read from the thread's own account),
plus two minutes. The commission stays `limited` until then and `state_rule` says when. With no
reset time in the rollout it reads `limited (resume unknown)` and follows the `capacity` class's
backoff, cap, window and staleness from `turn_errors.json`, then escalates. A quota resume is a
`recoveries` entry with class `quota` (rule `usage-limit-reset` or `usage-limit-backoff`), so it
is never counted as a worker stall or a halt. The desk resumes only what the quota stopped: a
`budget_limited` goal (a budget someone set; no reset lifts it), one paused or stopped through the
desk after the limit, a limit that lifts after the allowance ends, and a goal limited again after
the cap are escalated to the steward as `flags`, like an escalated halt.

**Automatic wind-down.** A parallel pass every minute gives each `live` commission a wind-down entry
once its allowance is within 30 minutes, then, 15 minutes after the allowance, pauses a goal that
still has not stopped. It re-reads the commission under its claim before either act; a wind-down
after the goal started is never duplicated, and the pause is recorded as an `auto-pause` control
with its outcome. The session and owners are left intact, so a resumed manager can write the
closeout.

## 7. Operator file and courier

`say`, `answer` and `verdict` append in the grammar of FILE-CONTRACT §4; `dry_run` returns
the exact text. `enable-steering` adds the Steering line to an older charter, only on the
operator's action (`dry_run` shows text and path); until then each entry warns that it will
not be read. A level's decision (a topic's `DECISIONS.md`, the supervisor's `ATTENTION.md`)
is answered into that level's `INBOX.md`; a commission's older item into its `OPERATOR.md`.
An answer is **read** once the inbox entry is drained, or `STATE.md` is rewritten after it. The courier
(rules: FILE-CONTRACT §5, "Courier") publishes each decision to Vrooli Events as
`research_desk.needs_you.decision_requested.v1` with a page inline: the item's `Explainer:`
page, or a summary page built from the item. Notices go as `.notification.v1`. Notification
Hub turns them into an ask (its page as the explainer) or a notice; the desk reads asks back
as its ask-reader. Every Hub answer lands in the owning level's `INBOX.md` (and a
commission's item's `OPERATOR.md`), even after the item left the files. `now` shows the last pass.

## 8. Since last look

`mark-seen` records the operator's look (ledger lengths, checkpoint mtimes, workstream
statuses); `--all` records every one. `GetChanges` compares with the look, or with `since`,
or covers the last 24 hours, and says which (`baseline_kind` `look`, `asked`, `last_day`):
new ledger text and its `showcase` lines, changed checkpoints, workstream status changes and
modified files (walk capped at 20,000 entries, `truncated` when hit). Without a look, ledger
text is the sections under headings dated after `since`, and `not_shown` names what needs a
look.

## 9. Focus and review

The desk measures each role's read set per commission against `limits.json` `read_sets`;
`ceilings_test.go` fails when a role is over its ceiling. An owner's total includes its
topic's `MISSION.md` (`owner_topic`), held not to the ceiling but to a `mission_bytes` flag.
The `research-review` skill writes
`reviews/<id>/REVIEW.md`, an optional `REVIEW.html` and `proposals/`; the desk lists reviews,
reads their topics from `## <topic>` headings or `topics/<topic>` links (else unknown), and
appends verdicts to `VERDICTS.md`.

## 10. Identity and instances

**Who may act.** Reads, `Preflight`, `Build` and `GetLaunchMessages` are open to every
verified caller, so an agent's `Build` writes a packet folder into the real home. `Launch`
and `Control` accept a verified agent during the temporary commissioning window.
Ownerless, zero-scope requests use Desk ownership. Owner-delegated requests
require matching provenance and `research-desk:write`. After expiry the grant
requirement resumes. The Desk rechecks each superseded
commission and the background action. A caller presenting a restricted grant or
paired proof remains bound to its terms. For an exact grant use `research-management`
on `research-desk:commission/<id>`. Stopping requires separate closeout authority.
See [commissioning policy](../DECISIONS.md). `AddEntry` permits an agent to add
only the fixed wind-down entry under a `research-wind-down` grant for that exact commission;
the entry records the grant attribution. Freeform directions and every other operator action
remain operator-only. A failed verification never falls back to operator access; a local caller
with no token passes as the operator (accepted; PROBLEMS.md).

**Web Console access.** The desk's service credential when it has one, else Web Console's
local availability policy; the operator's token is never forwarded. Shown as
`WebConsoleAccess` (`SERVICE_CREDENTIAL`, `AVAILABILITY_POLICY`, `UNAVAILABLE`). A refusal
turns automatic launch off with Web Console's words; manual launch remains.

**Instances.** Only the lifecycle-managed live instance writes, types or runs the courier,
under the lock in FILE-CONTRACT §1. Tests point the desk elsewhere with
`RESEARCH_DESK_{RESEARCH,STATE,CODEX}_DIR`.

## 11. Proofs and scope

Each requirement's validation is in `requirements/01-must-ship/module.json`; evidence from the
real home is in `docs/internal/evidence/` and `make real-home-check` re-runs it. Out of scope:
scheduling owners; writing `STATE.md`, `LEDGER.md`, checkpoints or missions; deleting sessions
or research files; rewriting older folders; non-Codex harnesses.

## 12. Research supervision operating model

The **commission manager** is the supervisor agent in the admitted research session. **Research Desk** is the service that builds and launches the commission packet, exposes research/runtime evidence, and records supervision receipts. The Desk service is not the portfolio steward, and its profile file does not make the service itself an owner scheduler. **Agent Manager** supplies run identity and parent edges; the owning operation still evaluates permission at the effect boundary.

The portfolio steward owns portfolio priorities and durable cross-scenario repairs. A research supervisor owns its commission, staffing and escalation. A workstream owner owns its research result, evidence and worker direction. Workers return bounded results and proof. Every supervisor is also an agent doing its own assigned work, so measurements compose by actor and role.

```mermaid
flowchart BT
    W["Worker<br/>bounded task, result, proof, effort"]
    A["Research agent<br/>workstream result, ambition, integration, worker supervision"]
    M["Research supervisor<br/>commission result, staffing, dependencies, escalation"]
    P["Portfolio steward<br/>capacity, durable repairs, whole-system improvement"]
    G["Research Model<br/>required result, gates, needed-by, evidence quality"]
    AM["Agent Manager<br/>run identity, lineage, runtime, effort, friction"]
    OP["Operation owners<br/>tool capability, permissions, effects and receipts"]
    W -->|result and evidence| A
    A -->|verified progress and exceptions| M
    M -->|portfolio outcomes and recurring repair needs| P
    G -. goal and progress .-> A
    G -. goal and progress .-> M
    AM -. runtime evidence .-> W
    AM -. runtime evidence .-> A
    AM -. runtime evidence .-> M
    OP -. capability and authority evidence .-> A
    OP -. capability and authority evidence .-> M
```

| Mode | Choose it when | Next action | End it when |
|---|---|---|---|
| **Optimize** | A sourced goal or ambition gap exists and a useful move is known | Choose a goal-linked experiment or assignment within the remaining allocation | The result changes, a gate closes, a discriminating proof arrives, or the next step is no better than waiting |
| **Monitor** | Execution is healthy and the target holds or a credible proof is due soon | Wait until the next source-backed observation and check it | Evidence expires, a threshold changes, or a proof is verified |
| **Recover** | An owner confirms an execution or capability failure | Route the repair to its owner and verify its effect | The route works, a bounded fallback fails, or the issue needs escalation |
| **Calibrate** | Goal, data, tool or model evidence cannot support a decision | Obtain one finite, decision-relevant observation or repair the evidence/model | The next decision is supported, or the missing input is routed to its owner |

```mermaid
flowchart LR
    C["Calibrate<br/>uncertain evidence"] -->|decision supported| O["Optimize<br/>verified gap and useful move"]
    O -->|target holds| M["Monitor<br/>cheap scheduled check"]
    M -->|new gap or expired proof| O
    O -->|confirmed failure| R["Recover<br/>owner route and effect check"]
    M -->|confirmed failure| R
    R -->|route restored| M
    R -->|evidence still unclear| C
    O --> D["Every mode records actor, goal, reason,<br/>evidence, next observation, deadline and consumed dwell"]
    M --> D
    R --> D
    C --> D
    D --> C
```

Optimize renewals follow the source-owned [receipt and next-step contract](../../skills/research-coordination/references/supervision.md#optimize-renewal). Missing evidence remains unknown; the model may select Calibrate to resolve it.

### Exact actor episode history and effort join

Mode dwell is cumulative per exact supervisor actor, goal and mode. Actor A's remaining allocation cannot be borrowed by actor B. A managed actor identity comes from Agent Manager's server-verified active run on every ledger write; a supplied `--actor-run-id` must match, and a UUID without an ambient verified token is refused. Managed actors write to `<ResearchDir>/actors/<run-uuid>/supervision.jsonl`; native and legacy unbound commission history remains in its commission ledger.

```mermaid
flowchart LR
    ID[Agent Manager identity and run tree] -->|verified UUID and exact lineage| W[Research Desk writer]
    C[Commission packet, launch and parent bounds] --> W
    W -->|derive from ResearchDir and run UUID| H[actors/run-uuid/supervision.jsonl]
    N[Native or legacy commission history] --> L[cohorts/commission-id/supervision.jsonl]

    Q[Episode query: commission + actor UUID + episode] --> V[Prove exact membership in complete commission tree]
    V -->|only after proof| R[Read exact actor episode]
    R --> D[Episode wall interval]
    R --> M[Cumulative actor/goal/mode dwell]
    V --> E[Agent Manager bounded actor effort]
    D --> O[Separate measures; unknown stays unknown]
    M --> O
    E --> O
```

An episode query selects the exact `(commission_id, actor_run_id, episode_id)`, verifies complete membership in the commission tree before reading the actor home, and returns cumulative mode dwell separately from episode wall time and Agent Manager effort. Missing identity or lineage stays unknown. Focused source tests cover this join and cross-commission cumulative dwell; live managed hierarchy behavior remains unproven.

For an operator's whole-tree view, `research-desk supervision-hierarchy <commission-id>` joins each uniquely identified actor's episodes and effort after the same exact-root and complete-tree checks. Its report keeps Agent Manager parent edges distinct from Research Desk role labels and shows missing actor homes as unknown or partial.

Agent Manager owns exact runtime identity, parent lineage and run effort. Research Desk owns commission and episode receipts. The Research Model owns required results and gates. Each operation owner owns its tool capability, authorization and effect receipt. Supervisors consume those facts and route failures; they should not copy the tool's success rules into prompts.

**Current maturity:** the selector, finite dwell policy, result-contract packet binding, source-level managed run joins, immutable parent-to-child result-contract admission, and exact actor-home episode read are implemented and source-tested. Agent Manager retains each opaque packet snapshot and digest on the parent run, requires a child to bind to an exact declaration from its authenticated direct parent, and returns the binding on run and tree reads. The callback uses base64 so packet JSON bytes survive transport exactly. The present charter still launches native workstream owners and workers. Profile reconciliation and the reverse service credential remain runtime prerequisites; a live managed hierarchy, routed steward repair, and intervention-versus-wait effectiveness remain open. The topic's `MISSION.md` links the visual and source evidence.

### Measurement and intervention ownership

Measure each actor once by exact run identity, then add the duties that come with its role. A supervisor's own run health and effort do not prove that it supervised well. Likewise, a child's terminal state does not prove research progress. These facts stay separate and are joined only where the owning source can establish identity.

| Actor | Common measures | Added supervisory measures |
|---|---|---|
| Worker | Current run state, accepted assignment, verified result/evidence, elapsed interval, active effort, cost when available, and blocker/source coverage | Result quality against the assigned contract, evidence handoff, and whether the assigned work advanced its parent result |
| Research agent / workstream owner | The common measures for its own run and its exact workers | Progress and ambition against the unchanged workstream result and gates; worker integration; child dwell/review obligations; unresolved local friction |
| Research supervisor / commission manager | The common measures for its own run and exact workstream owners | Commission delivery, staffing and dependencies; child review/wake obligations; mode allocation; correct retask, wait, replace, or escalation decisions |
| Portfolio steward | The common measures for its own run and exact commissions | Portfolio delivery and capacity; recurring friction routed to its source owner; later proof that the repair changed outcomes; model, measurement, and authority-system improvement |

Report episode wall time, cumulative actor/goal/mode dwell, active Agent Manager effort, and monetary cost as separate values. For parallel children, active effort adds across runs; wall time is the union of their overlapping intervals. Missing values remain unknown. A mode is allowed time only while its named observation, expected result, review deadline, and exit condition remain current. Optimize continuation uses the source-owned result-contract and renewal checks above; a supervisor does not earn progress credit from activity, assignment size, or a child saying it is done.

```mermaid
flowchart TD
    OBS["Read current owner evidence<br/>and confirm run/goal identity"] --> TYPE{"What does the evidence support?"}
    TYPE -->|"Confirmed worker or assignment problem"| LOCAL["Direct manager clarifies, retasks,<br/>raises ambition, or replaces under its authority"]
    TYPE -->|"Confirmed runtime failure"| RUNTIME["Direct manager handles the run;<br/>Agent Manager remains owner of runtime facts"]
    TYPE -->|"Confirmed tool/capability failure"| CAP["Use a supported fallback if available;<br/>route the durable repair to the operation owner"]
    TYPE -->|"Authority held or human choice required"| AUTH["Hold the effect and route to the authority owner<br/>or operator; do not infer approval"]
    TYPE -->|"Goal, model, or evidence is insufficient"| CAL["Calibrate once in a finite window;<br/>then route the missing input to its owner or stop"]
    TYPE -->|"Recurring across commissions"| STEWARD["Portfolio steward records a named repair owner,<br/>review time, and next observation in canonical feedback"]
    LOCAL --> RECORD["Record evidence, decision, expected effect,<br/>next observation, dwell, effort, and cost coverage"]
    RUNTIME --> RECORD
    CAP --> RECORD
    AUTH --> RECORD
    CAL --> RECORD
    STEWARD --> RECORD
    RECORD --> REVIEW["At the next observation, compare the result<br/>with the goal and prior evidence"]
    REVIEW --> OBS
```

Use the earliest explicit trigger: confirmed failure, expired proof, an unmet review obligation, or a verified result/ambition gap. Otherwise wait for the scheduled proof while its evidence remains current. For repeated cross-commission friction, Agent Manager provides the finding and run evidence; it does not assign the repair. The Portfolio Steward owns the decision and retains `resolution_owner`, `review_by`, and `next_observation` in its existing feedback lifecycle. Do not create a second repair ledger.

There is not yet a calibrated numeric severity score or a general live effectiveness threshold. The routing above uses evidence type, direct ownership, human authority boundaries, recurrence scope, and finite review obligations. Until representative live comparisons establish speed, quality, cost, and interruption bounds, keep those outcomes separate and do not claim that an intervention beat waiting.
