# Decisions

Each standing choice: what was chosen, the alternatives, why, and the cost to switch.
Evidence: the real research home, 2026-11-11 and 2026-11-12.

**Temporary commissioning policy, December 21, 2026.** The operator wants this
chat to commission work without an operator identity for two weeks. In
`api/internal/authority/commissioning_authority.json`, both `research.launch`
and `research.control` require an extra grant after 2027-01-04 18:02 UTC.
Before that instant the Desk accepts verified owner delegation with write scope.
With `deskOwned` enabled it also takes responsibility for requests from live
ownerless, zero-scope agents. The resulting managed work belongs to the exact
commission. The original agent run remains on the receipt. The authenticated
Desk callback checks the deadline each time. It cannot assign this work to
a human account. Explicitly restricted proofs, closeout and human decisions
retain their own rules.

Set `optionalUntil` per operation and rebuild and restart the Desk to change
the window. Removing the deadline disables Desk ownership. Expiry does not
require a restart. The separate whole-grant review below has no effect on it.

**Commissioning as a whole is a separate, data-driven authority, off for now.** The grant-based
path honours an exact `research-management` grant on one named commission, or a
`research-commissioning` grant (`research.commission` on `research-desk:commission/*`) that
covers preparing and launching any commission. The whole-commission authority is data,
embedded from `api/internal/authority/commissioning_authority.json` and consulted at the
admit, so it is switched off (review after 2027-01-03) by editing one file, not by code. The
exact policy cannot be widened to cover it: `research-management` rejects a wildcard target,
so a whole grant must arrive through `research-commissioning`. A whole grant the policy has
not enabled is refused with the distinct `commissioning_disabled` cause naming the review
date, never as a missing grant, so the caller sees the authority exists and is deliberately
paused. The retained launch authority still records operation `research.launch` and the
exact commission, so managed landing receipts are unchanged. Switch: low; set
`wholeCommissioning.enabled` true after the review.

**Activity projection reads bounded Agent Manager runtime evidence.** The original PRD
excluded Agent Manager and limited activity to research-home and harness-session files.
The operator's approved research-supervision mission (2026-12-07) supersedes that scope:
supervision needs exact run identity, hierarchy, effort coverage and retained episode
linkage to explain measured work. Research Desk is a read-only evidence lens; Agent Manager
remains the owner of runtime facts and authorization, and missing or incomplete evidence
stays unknown or unverified. The Business Health wizard cannot safely apply this narrow
change: its persisted research-desk session is stale and its apply operation replaces the
full PRD and all requirement modules, including richer existing validations. This contract
update preserves existing validation evidence while narrowly updating OT-P0-004, its linked
requirement, and matching integration/dependency/guardrail text. The separate packet
contract decision below adds the approved Research Model revision binding. Switch: medium;
retain this decision and the corresponding mission acceptance criteria as the cross-scenario
contract.

**A launch packet freezes its parent result contract.** The approved research-supervision
mission requires child assignments to preserve the parent goal instead of shrinking it in
prompt prose. Each planned workstream therefore carries the exact Research Model revision,
result target, quality-gate IDs/targets, needed-by value (including unknown), and source
evidence refs through the packet and owner card; supervision renewal must reject a silent
revision change. Research Desk owns packet/episode linkage, while the Research Model remains
the single goal definition and its check receipts remain the source of progress evidence.
No scalar ambition score or target value is invented. Switch: medium; new parent revisions
must be explicitly related rather than substituted into an existing assignment.

**A separate scenario, never in the loop.** Alternatives: Agent Manager goal homes, a Web
Console feature, skills only. Agent Manager refused programme-three's folder, so a decision
never reached the operator. A Web Console feature ties research to terminal restarts. Skills
alone give no one-tap launch and no view of what is moving. Switch: low; everything kept is a
file.

**No database.** Alternative: keep the template SQLite as an index. Top-level mtimes and
checkpoints give last activity without walking 3.3 million files. Switch: low; a cache
behind `internal/home`.

**`OPERATOR.md` for direction, answers and wind-down.** Alternatives: append to the charter
(programme-three reached 36 KB that way), write `STATE.md` (two writers), chat (replayed
after every compaction). Older charters get the Steering line only on the operator's action.
Switch: medium; the template and the writer change together.

**Commission state from evidence.** Alternatives: the supervisor's status prose (stale), Web
Console `native-thread-state` (managed sessions only). Supervisors never mark a goal
`complete`, so the TUI process and the allowance end decide `ended`. Switch: low; one
function.

**An ordinary Codex TUI through the governed launcher.** Alternatives: managed Codex
(`SetNativeGoal`), the CLIs. A TUI's app-server outlives Web Console restarts; the governed
launcher gives each session its own Codex home; the HTTP API with an idempotency key avoids
CLIs that rebuild mid-launch. Switch: medium; the terminal seam.

**Control by `/goal pause|resume` and quitting; sessions are never deleted.** Alternatives:
ask the supervisor in chat (it takes a kept message slot and depends on obedience), the
managed-session goal API (not available for a TUI session), deleting the session (removes the
Codex home and transcripts). Both slash commands act during a turn and take no kept slot
([measurements](internal/evidence/codex-measurements.md)). The desk writes the existing wind-down
control 30 minutes before the allowance and pauses a goal that ignores it 15 minutes after, so a
manager that runs past its clock is stopped at a safe boundary rather than left open for days.
Switch: low; `Launcher.Pause`,
`Resume` and `Stop`.

**Relaunch is a new commission.** Alternative: attempts inside one folder. Owner run folders
are keyed by commission id, so a second attempt would resume the bad one's checkpoints.
Switch: low.

**One packet renderer, `packet.py`, in the skill.** Alternative: a Go builder. One renderer
serves the desk and an agent with no desk. Switch: medium.

**The spec passes through verbatim.** Alternative: a typed spec message. `packet.py`
validates every field, and a typed copy would be a second reader to keep in step. The desk
reads only `topics`, `run_alongside` and `supersedes`. Switch: medium (proto and UI form).

**One needs-you grammar, `### ID — title`.** Alternatives: numbered items, hashed ids.
`ATTENTION.md` already used this form; one parser; merge by ID. Switch: low.

**"Read" means `STATE.md` was rewritten after the entry.** Alternative: parse rollout tool
calls. A file time needs no transcript parsing and no supervisor duty. Switch: low.

**"Since last look" from a desk snapshot.** Alternatives: ledger timestamps (formats vary),
browser storage (not shared between phone and desktop). A deletable snapshot outside the
research home, recorded only by `mark-seen`, so reading never writes there; with none, the
last 24 hours, ledger text only under dated headings. Switch: low.

**Skills moved with compatibility links.** Alternative: no links. Launched charters name the
old paths. Switch: low; remove the links when no running commission names them (PROBLEMS.md).

**Only the live instance writes.** Alternatives: every instance writes under per-file locks
(two couriers would both append), a leader chosen through a peer (a new dependency). An
exclusive lock file; other instances read. Switch: low; `writer.Held`.

**Stalled after 70 minutes; the launch screen shows preflight and both messages.**
Alternatives: a stall threshold in `limits.json` or per commission, a launch wizard. A unit
rarely runs past an hour, and one screen keeps the manual copy beside the Launch button.
Switch: low; the constant `home.StallAfter`.

**One RPC per goal and verb (23).** Alternative: fewer RPCs with modes. Each RPC maps
to one CLI verb, and the UI calls each. Switch: medium.

**One Build RPC; relaunch is a source.** Alternative: a `Relaunch` RPC. Same script, same
result, one fewer surface. Switch: low.

**The launch and courier tests are product commands.** Alternative: scripts under `test/`.
The operator re-runs `launch-test` after a Codex or Web Console upgrade, and `courier-test`
because the first failure was a decision silently not arriving. Neither runs by itself.
Switch: low.

**Automatic launch through whichever Web Console access exists, shown.** The desk's service
principal when its credential is present, else Web Console's local availability policy;
alternatives: refuse automatic launch until the credential exists (manual only, for no gain
in authority), forward the operator's browser token (needs an open browser). The access is
recorded and shown as an enum. The credential client is not built (PROBLEMS.md). Switch: low;
`webConsoleCredential` in `api/wiring.go`.

**Launch and Control for agents through shared operation grants.** Alternative: refuse every
agent (the first build), or a desk-local approval list. The operator directed the standard
approval route: the `research-management` policy and the canonical evaluator, with control
coverage for every superseded commission. Other operator actions stay operator-only. Switch:
low; `wire.ResearchOperation`.

**The courier sends every decision as an event that carries its page; off until chosen.**
Alternatives: the supervisor delivers (fragile), Agent Manager decisions, the desk's own
verified Hub sender (the route before 2026-11-15: a second credential, parallel routes while it was
not issued, and an authenticator outage stopped all sending), an owner-scoped Hub grant (it
would make the desk the recipient). Notification Hub now stores an event's inline page as the
ask's explainer (`operatordecision.Facts.Explainer`), the route every scenario producer uses;
the page is bounded by one event (720 KiB as JSON) instead of 2 MiB, and the Hub attributes
the event by its source as it does for every producer. Every decision carries a page: the
item's own, or a summary built from the item. Off for commissions the desk did not launch,
because older files hold items that must never page the operator. Switch: low;
`internal/courier/hub.go`, `pages.go`.

**A decision belongs to its level, and every answer lands in that level's inbox.**
Alternatives: keep items with the commission and relay late answers to a live successor (the
2026-11-14 fix; it stranded answers once the successors ended too), or copy items up into
`ATTENTION.md` (a second source). A topic's `DECISIONS.md` and the supervisor's `ATTENTION.md`
outlive every commission, and the level's `INBOX.md` is the channel its next agent drains, so no
successor logic and no copies (`scenarios/research-desk/skills/research-coordination/references/operator-attention.md`). The supervisor's decisions are
on by default, because the courier is the one route. Switch: medium; `levels.go` in `api/internal/home`,
`afterlife.go` in `api/internal/courier`.

**A single first-sightings record for the courier.** Alternative: a per-switch item list plus
separate first-seen and first-held files (three records of one fact). Present-before-switch,
the two-hour wait and reused IDs all follow from when an item was first found. Switch: low;
`internal/courier`.

**Blockers are resolved in the request.** Alternatives: refuse and send the operator to stop
the old commission first (several screens for one launch); let any `unknown` commission block
(most of the home's are `unknown` and quiet for days). Rules: SYSTEM §5. A packet launched as
it is records a supersede in `LAUNCH.json` only, because the desk never rewrites a charter.
Switch: low; `launch/preflight.go`.

**The operator's word for an unprovable start.** Alternative: keep such a commission
unlaunchable. A `STATE.md` touched after the build cannot prove the packet unstarted, yet
the operator knows. The word is accepted only when the desk's own search finds nothing, and
is recorded with what was searched. Switch: low; `home.neverStarted`.

**The desk owns the words and the codes.** Operator entries and verdicts are rendered by the
one function the dry run and the append share, and every state a client branches on has a
code. Alternative: the UI rebuilds the grammar and reads prose (it drifted once). Switch: low.

**A turn that ended on an error is halted, resumed by data, then the steward's.** Codex
blocks a goal when a turn errors, and the desk read that as `limited`: on 2026-11-20 two
commissions lost 8 h 44 m and 5 h 49 m of allowance to one dropped stream, unnoticed.
Alternatives: string checks in the desk (each consumer would grow its own), resume every
blocked goal (loops on a refused model or flagged content), page the operator per blip (R9).
The classification and recovery policy are one table, `packages/codex-rollout/turn_errors.json`,
owned by the package Agent Manager and Web Console already read rollouts through, so any
consumer applies the same classes; the desk owns only the actuator. Automatic resume is the one
control not on the operator's action, bounded by backoff, a cap, staleness and the allowance,
and recorded in `LAUNCH.json`. Past that, the halt is a window flag the steward's existing risk
reads. Switch: low; the table, `home/halt.go`, `launch/recover.go`.

**A launch's goal is decided by the goal row.** A Web Console call that times out after
`/goal` went in (2026-11-21, the read-back took over 3 s) says nothing about the goal; the
launch reads `goals_1.sqlite` for the goal patience and fails at `goal_sent` only when no goal
with the kernel appears. Alternative: a longer Web Console timeout (it only moves the edge).
Switch: low; `launch/launcher.go`.

Replaced: sending decisions through the Hub's `Ask` → "The courier publishes events" → the
desk's own verified sender → "The courier sends every decision as an event that carries its
page"; speaking with the operator's local session → "Automatic launch through whichever Web
Console access exists"; refusing every agent at Launch and Control
→ "Launch and Control for agents through shared operation grants".
