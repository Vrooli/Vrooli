# Standing teams, Swarm Manager and Plan Manager — a work route that works — mission

Mode: build
Last architect pass: 2026-11-09 · Last ambition review: 2026-11-09 ACCEPT with five amendments, all applied (fresh reviewer on the readiness revision; run it again when commissioning)

## Operator intent (verbatim)

All six operator messages are in [OPERATOR-WORDS.md](OPERATOR-WORDS.md), whole and in order; read it once before you plan.
Two passages are pinned here because they set the stance, each quoted whole. Outside the quotes: speech-to-text renders "Swarm
Manager" as "store manager" and "Plan Manager" as "plane manager"; "objective-based teams" are the seven standing teams
(director-swarm, infra-health, meta-optimization, monetization, marketing-crew, scenario-qa, effort-supervision).

What the teams are for (the fifth message, whole):

> "I had you investigate all of that and set up a research task. So the idea is that since research can implement things and is in a working state where can do powerful ambitious work somewhat reliably that we would do all of these fixes through that research task. However, I feel like we need to do more work to make sure that the research task we created is accurate and detailed and properly covers. You know the context of everything and you know like if we run it it will you know (Work) ambitiously end reliably to fully achieve our goals here and you know we leave the objective base teams and all of the related infrastructure in a significantly more professional and reliable state with a significant amount of the debt eliminated. So what I would like you to do is do your own deep investigations and update the research task accordingly so that it is more likely to be successful once I do give the go ahead on enabling it. This is really important because the objective based teams are meant to as the name suggest progress, our objectives in a meaningful and autonomous way whereas the research is more or less things that I have to set up with you through discussions of what I want you know the teams are meant to sort of be more proactive in figuring out what is best for us and really trying to think of their place in this app ecosystem as a hole and how they can meaningfully drive progress and self improve themselves and the ecosystem as a whole . And I feel like we have a good foundation here, but there's just simply too much complexity and issues and friction and yeah, we just like I feel like if we can wrangle in the complexity and fix everything. I think this can be an extremely powerful alternative to the research tasks." — 2026-11-09, Claude Code session d404bd65-8ff2-435e-bd13-941a0d9f956b, message 1

What the route is, and what is wrong with it (the first message, third paragraph, whole):

> "To be clear, this is different than research like it's not meant to be the same exact way of working or else you know I would just use a research tasks. Obviously, this set up is meant to be a bit different and at least for now things are still meant to flow through swarm manager as that act as a place to like I said, you store all of the work and track it and help prioritize everything we do still want to try to adopt that approach . It's just that using swarm manager and getting things done with. It has significant reliability and quality issues. It also doesn't seem to be at least I don't think connected to our notification set up at all so I never receive any notifications when new things get added there when things are progressing there when things run into issues when there's stuff that needs my review when there's things that need my review and you know, I haven't responded like you know like maybe if there was some sort of like thing like on a schedule it's like hey like you know you still got all this stuff in review you know to help nudge me forward there's like a whole like notification system missing and then it's probably a bunch of issues with using store manager and querying it and you know just making sense of everything in there because there's probably a lot of issues in there which are under specified or stale or outdated, and we have tried to set up the guidance on creating things in there so that they are written in a more written so that they are less likely to get stale as quickly like I think that's part of the whole set up there with store manager and I think we even have documentation to try to map out the full like implicit state machine for how you should think about the whole system, but yeah, I imagine you know there's still significant amount of debt and complexity and you know things that aren't easy to understand with that set up things where agents may not finally write, you know, documentation and guidance for using things you know issues with just the statement machine itself being implicit instead of explicit or deferring state machines instead of like you know consolidating things better maybe there's more contradictions in the code or duplication or messiness sounds like a whole bunch of issues there and then it's probably issues with how swarm manager spawns agents to execute things. There may be issues with if we approve something. Maybe you know we want fallbacks where we can execute those stuff directly rather than going through store manager when you know which may have issues again you know I don't know, but like there I know store manager has a significant amount of code and implementation. That's been done into it and there was a large push a while ago to set this up and make it a core part of how work progresses and it's just had so much issues and friction and complexity and it just it's been so ineffective to use that we've pretty much completely abandon it in practice so we need to figure out how to proceed and improve it and drive down the debt and complexity significantly ." — 2026-11-09, operator message commissioning the investigation, third paragraph

The operator's words on approval (the sixth message) are pinned in [DECISIONS.md](DECISIONS.md). The operator also confirmed the
standing-team allowance, kept the roster, kept Plan Manager as supported but optional, and kept Swarm Manager's analytics,
audio, search and session surfaces (the second to fourth messages).

## End state

Standing objective teams are a working way to move Vrooli's objectives, next to research and delivery, and they are the proactive
one. A team does not wait to be commissioned: each wake starts from the team's mission, its computed scorecard, its peers'
scorecards and the state of the ecosystem, decides what would move its objective most, and acts. It changes things in its lane
itself or through a long-lived owner, plans at full scale with its own architect pass and ambition review, and improves its own
mission, instruments, programs and prompts. Swarm Manager is the board for all of it: every wake and every owner has an item,
the team's workstreams are goals on the board tied to its objective, and the operator sees, ranks and steers everything there.
Work inside the limit the operator set for a team needs no further decision; work outside it gets one decision, and one answer
can decide a batch. The operator approves a short list of things, once: an approval reaches the grantee and all of its children
for as long as it lasts, and a team's approval reaches its future heartbeats until it expires or is revoked. The operator is
told when work is filed, progresses, fails or needs them, on a phone, and is nudged when something ages. The cascade is real:
objectives reach every team verbatim, director-swarm reads the other teams' scorecards and can re-rank their work, and a flat
scorecard is re-planned by tool. A plan is one supported shape and never the gate, and Plan Manager's follow-through is repaired.
Swarm Manager, Prompt Manager's team machinery, Plan Manager and the canon are each materially smaller, with fewer mechanisms to
understand than today. The mission is done when the operator has turned on at least one team and it has moved its objective for
14 days, inside its limit, through changes the operator did not initiate, and every other team has a packet that lets the
operator do the same.

What makes this route different from research, and must stay true: nobody commissions the work; the team's objective and
scorecard choose it; teams correct each other through the cascade; and all of it is visible and steerable on one board.

### Operator interaction and resilience

Operator attention is a scarce dependency. An owner prepares the evidence, recommendation, scope, consequences, and a
safe default before asking; the operator chooses or approves in one short response and is never asked to investigate,
run commands, assemble a packet, or make a sequence of decisions an owner could have batched. Present related decisions
together, state what proceeds while an answer is pending, and keep unrelated work moving. A decision that truly needs
operator judgment remains theirs; convenience must not silently widen authority.

The route must remain useful through infrastructure changes and partial outages. Keep durable work and decision state
in the board, and make service integrations replaceable behind declared interfaces. If a notification, dispatcher,
model, or optional service is unavailable, preserve work and its identity, expose the degraded hop, and resume or use a
safe fallback when available; never lose or duplicate an item or bypass its authorization. Prove fallback behavior at
the route hop it covers, and avoid making an optional service a prerequisite for unrelated work.

## Scorecard

"Today" is the 2026-11-09 baseline, re-checked that evening. The facts behind each cell and the commands that re-measure them are
in [STARTING-EVIDENCE.md](background/mission-hardening-20261109/STARTING-EVIDENCE.md#scorecard-baseline-detail) and the
[readiness findings](background/commission-readiness-20261109/README.md).

| Dimension | Today | Target |
|---|---|---|
| Team autonomy and output | 7 of 7 teams off. 3 of 210 team-filed items completed. A wake runs a median of 136 s. 0 teams have a mission, a computed scorecard or a way to choose their work, and no standing member has run on a profile that can edit. | Every team runs from a mission and a computed scorecard, re-plans its own work, and has landed work it originated and an improvement to itself. Every team run has an item on the board. One live team has moved its scorecard for 14 days. The digest reports landed changes per owner-hour beside research's, as a reading. |
| Authority, approval and instruments | 24 of 59 dispatches failed on authority. The live grants expire 2026-11-13 and 2026-11-15 and count every open session of their approver. A scheduled run holds 0 scopes; a grant reaches 0 child runs and 0 later runs; 1 of 11 approval effects checks for a verified human; 0 teams have a spend reading. Two teams have no instrument. | Zero authority refusals at declared concurrency over two weeks. An approval reaches every descendant, and a team's approval its future heartbeats; zero repeat asks; 11 of 11 effects require a verified human. Each team's spend prints from one command and stays inside the operator's limit. 7 of 7 instruments alive. |
| Swarm work route | 0 of 132 team backlog items can execute: a plan gate at 3 sites and a Plan Manager call inside goal mode. An item takes about 13 steps and 4 human decisions. Agents are refused on create. 1 of 4 work shapes has a path. No batch decision, no direct fallback. | Every wake and owner has one item, filed, started and finished with no human gate. An item outside a team's limit reaches one decision and executes by its shape, with no plan required. One answer decides a batch. An approved item executes with the dispatcher stopped. |
| Operator attention | Swarm Manager has raised 1 ask ever; nothing notifies for filing, progress, failure, review or ageing. The decision badge says 519 and about 35 are the operator's. 43 proposals wait unannounced, the oldest since July. No screen lists what waits; the board loads about 3.5 MB on a phone. | Every item milestone and waiting state emits a hub event that links to the item. A digest lists only real waits; nothing waits 14 days without a nudge; one answer decides a batch. A phone inbox shows what waits, oldest first, and clears a batch in one confirm. |
| Ledger and inboxes | 477 of 1,176 items in backlog, untouched for 30 days; `stale` true on all; 204 drops without a reason; no team or objective on items; 877 bug reports and 18 friction reports open with no drain. No verb answers what a team filed or why an item is stuck. | A reset with a reason on every drop. Items carry team, objective and acceptance. 90% of filed items dispositioned within 14 days, read from the ledger. Both inboxes hold nothing older than 14 days. Each named question has one verb. |
| Plan Manager usability | 79 of 230 executions completed; 135 idle and never closed; 760 of 786 findings untriaged; autofill overwrites authored content; a read verb can start a run; authoring needs over an hour of preparation. | Idle runs close with a reason through one reconcile verb. Read verbs never start runs. Findings resolve within 14 days. A cold agent authors a 6 to 8 phase plan in 12 or fewer calls and closes it. |
| Canon, prompts and switches | 7,340 canon lines in 30 files, restated in Prompt Manager. Ten places describe the item lifecycle and disagree; the canon test is red; 5 documented verbs do not exist. The wake prompt averages 26.7 KB. 7 on/off layers disagree. | One doctrine; one item state table generated from code; nothing contradicts the allowance; a test fails on a stale reference or a missing verb. The wake carries the mission under 12 KB. One team switch and one global kill. |
| Debt and complexity | Swarm Manager 96.3k non-test Go, 185 CLI verbs (122 without usable help), a 74.0k-line UI. Prompt Manager heartbeat and `memberflow` 28.9k, beside an 8.4 GB database that is one telemetry table. Plan Manager 38.7k. Every lifecycle conversion so far added lines. | Reductions name the structures removed; lines are the readout: Swarm Go down 25% net or the named shortfall, UI 59k or lower, CLI 120 verbs or fewer; heartbeat and `memberflow` down 40%; Plan Manager down 20%; the telemetry table bounded. Fewer mechanisms to understand than today. |

## Workstreams

Each row is a destination. Its card under [cards/](cards/README.md) holds the full destination, what already exists to reuse, the
level of proof, the first obstacle and the evidence to read. An owner reads this file, its card, [TERRITORY.md](TERRITORY.md)
and [OPERATOR-WORDS.md](OPERATOR-WORDS.md) once, then re-reads its card and this file's End state. An owner may enlarge a row and may not
shrink it.

**Order.** The route is proven only by a live team, so a live team comes first and the rest widens around it.

- **Stage 0, keep-alive and guards** (first hours): the grant counter and the prepared renewal (SW3), the finite-prompt snapshot and canary (SW23), the contract route test, red (SW17), and the pilot packet (SW6).
- **Stage 1, one member live** (first window, on the operator's enable decision): one member of meta-optimization wakes on the existing delivery-style profile under a tight cap, every run is an item on the board, and a finished owner cannot block the next wake (SW6; SW2, SW1, SW19 and SW21 in part; SW16 starts its 14-day clock).
- **Stage 2, the route and the truth, while the pilot runs**: SW1, SW2, SW8's item table, SW5, SW7, SW21, SW25, SW4 and SW18's state block for the pilot team, SW9's doctrine.
- **Stage 3, approval that reaches and a second team**: SW24, SW3's enforced limit, SW17's forked rehearsal for the hub and grant hops, SW10 and SW19 for monetization.
- **Stage 4, all teams**: SW4, SW19, SW10, SW18 and SW22 for the other five, each enabled from its packet (SW6, SW16), then SW11.
- **In parallel from the first window**, gating nothing: SW12 (after SW25 has taken what it reuses), SW13 with SW22's ledger-derived measures, SW14, SW15, SW20.

**Proof levels.** Every showcase names one. *Contract*: in-process tests through each owner's existing test seams, wired hop by hop
with recorded payloads; no live state. *Rehearsal*: a shadow Notification Hub on its own for anything that would page the operator, and a small forked-tree shadow
(Agent Manager, Swarm Manager, Notification Hub, the event bus) for hops that mint authority; if the forked shadow proves
unbuildable, those hops are proven on the live pilot team under a grant the operator issues. *Live pilot*: a capped, operator-approved window, for what only
a real model on a real lane can show. `--instance shadow` on the live tree is not isolation and is never a proof level.

**Interfaces to freeze in the first window**, because several rows build against them: the item-per-run record (run id, team,
objective, milestones); the decision record for approve and batch (who, when, content hash, ask id); the verified-human identity
shape; the team-mission schema; and one owner for protobuf regeneration per window, named in the commission packet, since six rows change protos.

| ID | Destination | Dimensions | Magnitude | Showcase | Status |
|---|---|---|---|---|---|
| SW1 | Swarm Manager is the board for all team work and routes it by shape: every wake and owner has an item, an item outside a team's limit gets one decision and one launch path, and no path requires a plan. [Card](cards/SW01.md) | Swarm work route; Team autonomy and output; Ledger and inboxes | 170–260 h · swarm-manager, prompt-manager events | A contract test per work shape, two with a failing Plan Manager client; in the live pilot every team run has exactly one item. | open |
| SW2 | The standing wake starts real work: it acts in its lane, starts or steers a long-lived owner on the existing delivery-style profile, files an item, or says why not, from a mission-built prompt under 12 KB. [Card](cards/SW02.md) | Team autonomy and output; Canon, prompts and switches | 90–140 h · prompt-manager heartbeat | The finite-team prompt is byte-identical; a live pilot wake lands a change, another starts an owner that works past an hour, a third steers it. | open |
| SW3 | Unattended work can launch and stays inside a limit the operator set: a grant that counts only its own runs, one-action renewal, a service identity for Swarm Manager, and a per-team spend reading that becomes an enforced limit. [Card](cards/SW03.md) | Authority, approval and instruments | 130–210 h · agent-manager, swarm-manager, scenario-authenticator | Zero refusals at declared concurrency beside 20 unrelated open sessions; an over-limit launch is refused by name; a team's daily spend prints from one command. | open |
| SW4 | Each team has a mission, a computed scorecard and the means to direct itself; its workstreams are goals on the board that it regenerates with the architect, ambition and challenger briefs. Pilot team first. [Card](cards/SW04.md) | Team autonomy and output; Canon, prompts and switches | 180–280 h · prompt-manager team store and programs, swarm-manager goals | All 7 missions validate and all 7 scorecards print computed values; a live team re-plans a small set of goals into a larger one with no operator message. | open |
| SW5 | The operator is told, truthfully and in batches: a feed that counts only their decisions, a hub event per item milestone, a digest of real waits, a 14-day nudge, one answer per batch, and asks withdrawn when resolved. [Card](cards/SW05.md) | Operator attention | 120–190 h · swarm-manager, notification-hub, prompt-manager | On a shadow hub: a seeded ageing review yields an event, a digest line and a nudge; one answer decides a batch; a resolved item withdraws its ask. | open |
| SW6 | Each team goes live from a packet: a plumbing run, a live scorecard reading, caps, expected cost, a one-command stop and one prepared enable decision. The capped live window is the qualification. Pilot: one member of meta-optimization. [Card](cards/SW06.md) | Team autonomy and output; Authority, approval and instruments | 90–150 h · prompt-manager team config, one fixture, agent-manager usage | The pilot packet reaches the operator in the first window; each of the 7 teams has a packet with a daily cost estimated from the pilot's measurement and a proven stop command. | open |
| SW7 | The ledger becomes a flow: a reset with a reason on every drop, items that carry team, objective and acceptance, create-time rejection of content that goes stale, and one verb each for what a team filed, why an item is stuck and what is running. [Card](cards/SW07.md) | Ledger and inboxes | 100–160 h · swarm-manager backlog, goals, captures, CLI; `packages/proto` | A reset report with a reason on every drop; `create` names the missing field or the stale-prone content; the three verbs answer from a seeded ledger. | open |
| SW8 | The remaining lifecycles become explicit state machines, the backlog item first: one edge table and one transition owner for every writer, with a generator that keeps the published table equal to the code. [Card](cards/SW08.md) | Swarm work route; Debt and complexity | 70–120 h · swarm-manager, prompt-manager, plan-manager | A syntax check fails any writer that bypasses the table; the generated table equals the code; event-derived and ledger counts agree. | open |
| SW9 | One doctrine replaces the overlap: a single `STANDING_TEAMS.md`, one generated item state table, one ladder, no passage that forbids acting, and scenario docs cut to what a user needs. [Card](cards/SW09.md) | Canon, prompts and switches; Debt and complexity | 100–160 h · docs/agent-system, prompt-manager, swarm-manager and plan-manager docs | The canon test is green and fails on a seeded stale heading, an unknown item state and a documented verb that does not exist. | open |
| SW10 | Every team has a live instrument, and an unavailable instrument means repair or route, never stop. [Card](cards/SW10.md) | Authority, approval and instruments | 120–190 h · infrastructure-manager, command-center, the desks and ledger | All seven scorecards print with no instrument down, read under an agent identity. | open |
| SW11 | Prompt Manager's team machinery is small: one team switch and one global kill that do what they say, unused machinery deleted, and a bounded telemetry table. Finite delivery teams keep their behaviour. [Card](cards/SW11.md) | Canon, prompts and switches; Debt and complexity | 110–180 h · prompt-manager heartbeat, `memberflow`, store | `resume` is correct for every team state; stop leaves no owner alive after 5 minutes; the database is under 100 MB; heartbeat and `memberflow` are 17.4k lines or fewer. | open |
| SW12 | Swarm Manager is simplified in place by named structures: unreachable, broken and duplicate UI, plan-only vocabulary, duplicate verbs and the second verb registry, then what SW1 and SW8 make redundant. [Card](cards/SW12.md) | Debt and complexity; Swarm work route | 150–250 h · swarm-manager api, cli, ui | A deletion manifest by bucket with caller checks; owner phases green including a UI render phase; Go 72k or the named shortfall, UI 59k, CLI 120 verbs with generated help. | open |
| SW13 | The kept surfaces (analytics, audio, search, sessions) are cleaned in place, each with a named owner, a behavioural test and fewer lines; analytics read the ledger. [Card](cards/SW13.md) | Debt and complexity; Ledger and inboxes | 100–180 h · swarm-manager stats, measures, audio, search, sessions | The four flows pass end to end, analytics agree with the ledger, and velocity is non-zero on seeded work. | open |
| SW14 | Plan Manager's follow-through is repaired: idle runs close through one reconcile verb, read verbs never start runs, findings resolve, autofill stops overwriting, and authoring is short. [Card](cards/SW14.md) | Plan Manager usability | 100–170 h · plan-manager, plan skills | A cold agent authors a 6 to 8 phase plan in 12 or fewer calls and closes it; the historical idle runs reconcile, each with a reason. | open |
| SW15 | Plan Manager is reduced: the investigation machinery, legacy import and redundant adapters go, the oversized service is split, and the plan skills become one entry. [Card](cards/SW15.md) | Plan Manager usability; Debt and complexity | 80–140 h · plan-manager, plan proto, plan skills | Consumers build and pass with the investigation surface gone; one plan skill entry remains; non-test Go is 31k or lower. | open |
| SW16 | Teams in live operation, the programme's exit: an enabled team staffs owners from its goals inside its limit and moves its scorecard, tuned with `effort-diagnosis`. The 14 days are elapsed time. [Card](cards/SW16.md) | Team autonomy and output; Operator attention | 150–250 h · the enabled team's owners, missions, scorecards, limits | One live team moves at least two scorecard rows over 14 days through landed changes the operator did not initiate, with every run on the board. | open |
| SW17 | The route is proven without touching live state: a contract route test through every hop that names its red hop, and a small forked rehearsal only for hops that page the operator or mint authority. [Card](cards/SW17.md) | Authority, approval and instruments; Swarm work route | 150–230 h · test seams in four owners, fork tooling, a Test Genie phase | One command runs the route test and names the red hop; an unpinned dependency fails closed in the rehearsal with zero live writes. | open |
| SW18 | The cascade is real and teams see the ecosystem: a pre-wake state block, a flat row re-planned by tool, director-swarm able to re-rank another team's goals, and no two owners editing the same paths unknowingly. [Card](cards/SW18.md) | Team autonomy and output | 120–200 h · prompt-manager programs, swarm-manager goal ranking, team contracts | A seeded flat row triggers a re-plan; live, director-swarm re-ranks a second team's goals and that team picks it up with no operator message. | open |
| SW19 | The allowance is true in the system: structured contract data with a self-edit right, every contradicting rule and skill line deleted, authority fields a team cannot change, and a decision on whether lane boundaries are enforced. [Card](cards/SW19.md) | Team autonomy and output; Canon, prompts and switches | 100–160 h · prompt-manager `teamcontract`, team contracts and skills | A live member edits code in its lane and its own HEARTBEAT file; a self-edit that widens the allowance is rejected; validators are green for all seven teams. | open |
| SW20 | The inboxes drain: reports clustered by class, a class fixed where one change closes many, the rest routed or closed with a reason, and a named consumer that keeps draining. [Card](cards/SW20.md) | Ledger and inboxes; Team autonomy and output | 80–160 h · prompt-manager topics, `report-bug`, the two inboxes | Both inboxes hold nothing older than 14 days and a class table shows which fix closed how many reports. | open |
| SW21 | Prompt Manager's run lifecycle is reliable: its run request carries `until` and `charter`, it can stop and continue its own runs, the team is stored on the run, and attempts reconcile by run id. [Card](cards/SW21.md) | Authority, approval and instruments | 40–70 h · prompt-manager heartbeat client and executor, agent-manager | The recorded classes of dispatch failure replay red then green; 50 dispatches leave none "running"; Prompt Manager stops an owner it started. | open |
| SW22 | Teams get sensing and fusion: an `ecosystem-pulse` composed from sweeps that already exist, a team-health program, ledger-derived measures, and program authoring as normal team work. [Card](cards/SW22.md) | Authority, approval and instruments; Team autonomy and output | 90–150 h · program-runtime, prompt-manager programs, swarm-manager measures | A named past incident replays from a fixture and is flagged by two sources; team-health prints all seven teams; a live team registers a program of its own. | open |
| SW23 | The programme cannot break what it stands on and can see itself: one canary before and after every landing in shared machinery, and one command for the eight scorecard rows and the lines deleted, moved and added. [Card](cards/SW23.md) | Authority, approval and instruments; Debt and complexity | 50–90 h · a canary program, a Test Genie phase, the scorecard command | A seeded wake-path break turns the canary red within minutes; the scorecard command reproduces the 2026-11-09 baseline. | open |
| SW24 | The operator approves few things, once, and an approval reaches everyone it was meant for: a verified-human check everywhere, routes declared by tier, grants that reach child runs, team grants that reach future heartbeats until revoked, and the dead approval code deleted. [Card](cards/SW24.md) | Authority, approval and instruments; Debt and complexity | 220–360 h · `packages/api-core`, agent-manager, swarm-manager, prompt-manager, notification-hub | A grant reaches a child and grandchild and stops on revocation; an unverified answer is refused by every effect; a team grant is held by the next three heartbeats with no ask. | open |
| SW25 | The board works on a phone: an inbox of what waits for the operator, oldest first, batch decisions in one confirm, an item sheet with evidence, and a link from every hub event. [Card](cards/SW25.md) | Operator attention; Debt and complexity | 70–120 h · swarm-manager ui and api, notification-hub links | A phone-size capture shows no horizontal scroll and a first load under 400 KB; a recorded flow opens a hub link, batch-approves five items and sees the ask withdrawn. | open |

## Approval flow

Mode `build`. Owners change anything in the repository within AGENTS.md: Prompt Manager's wake path, prompts, switches and team
stores; Swarm Manager and Plan Manager code, CLI, UI and docs; Agent Manager's authority path, profiles and grant accounting;
Notification Hub events; the canon; skills (through prompt-manager); programs; tests; deletions and migrations. They validate
with owner tests, the relevant Test Genie phases and the row's showcase at its proof level. Anything in Real boundaries goes to
the operator as one prepared decision, in plain words, first in the commission's `Needs you` list and through Notification Hub,
never as a raw API call to run by hand; the other rows keep running. The decisions this mission expects to bring, the defaults
that apply until each is answered, what an approval reaches and the grant guards are in [DECISIONS.md](DECISIONS.md).

### Standing-team allowance (confirmed by the operator 2026-11-09)

Teams use this inside their own lane without approval, and each team's mission states it in its boundary:

- Fix defects in their lane instead of filing a report and waiting: code, scenarios, docs and prompts in their domain.
- Edit docs, skills and prompts in their lane (skills through prompt-manager).
- Run governed programs, and build new ones for sensing and analysis.
- Launch long-lived owner agents that implement larger changes, within a time and budget the mission sets.
- Delete dead code, duplicates and stale docs in their lane when each deletion is verifiable at a glance.

These still go to the operator as one prepared decision: spending money or paid services; publishing or contacting anything
externally; production systems or private data; changing the operator's objectives or the team roster; letting an agent approve
work, its own or another's; retiring a whole scenario or user-facing capability. Narrowing or widening the allowance is an
operator edit to this section.

Work inside a team's limit needs no further decision: the operator's limit decision is its acceptance, recorded on the item,
and the item closes on independent evidence, never on its worker's word. No agent identity performs an acceptance.

## Real boundaries

- Turning a team or member on in the live instance. One decision per team, from its packet, with its caps; the pilot is one member.
- Spend: no paid services and no new credentials. Each team's limit, the live grants' limits and the model tier the programme runs on are the operator's numbers.
- The team roster (operator decision 2026-11-09: no merging, retiring or adding teams or members) and the objectives in `docs/director-swarm/strategy/OBJECTIVES.md`, including any target number.
- Approving work and minting authority: plan acceptance, the review decision and goal close-out, issuing a grant or a service identity, and a team's authority fields stay the verified operator's. Each grant an owner needs live is a prepared decision, never self-issued.
- Retiring a whole scenario or a user-facing capability: Plan Manager stays supported and optional, and Swarm Manager keeps its analytics, audio, search and session surfaces (operator decisions 2026-11-09).
- Retained operator evidence is archived or closed with a reason, never deleted: ledger items, plans and their mirrors, inbox entries, supervision assessments.

## Exemplar

No unit yet matches the mission. The target unit is the pilot: one member of meta-optimization wakes on schedule with no
operator message, reads its mission and state, chooses something in its lane worth doing, works on it for more than an hour
directly or through a child owner, lands the change with its tests, and the board shows one item for that run, filed, started
and finished, with a hub event the operator can open on a phone. The next wake sees that result and chooses the next thing.
Pin the first real run like that here.

The nearest precedent is not a standing team. Finite delivery orchestrators are scheduled Prompt Manager wakes that already run
in place for hours and spawn goal-bearing children (one ran 358 hours with 106 children); the profile is chosen in the member's
`heartbeat.json`. effort-supervision, the one standing team that produced value until it was disabled on 2026-10-21, ran the
same way and had a consumer for its output. Copy that shape, not the two-minute observe-and-file wake.

## Not this

- A prompt that says "you may act" over a system that refuses, or more rules on top of 64 safety rules and seven ladders. Change the profile, the contract data and the authority, delete the hedges, and prove it with a run.
- Infrastructure first and a live team last. Three passes of planning put the first live wake behind about 2,900 hours of rows and an eight-service rehearsal; the pilot comes first and the proof levels are sized to what each hop needs.
- Team work the board cannot see: a work list in a team file, an owner launched beside Swarm Manager, a second ledger, approval queue or notification path in Prompt Manager. That would be research with a heartbeat.
- A second approval system, an ask for what an identity, a lineage, a team grant or the limit already covers, or an approval the grantee could give itself.
- Counting relocation or a state-machine conversion as reduction, or planning a reduction as a line budget. Name what is removed and who absorbs it, and report deleted, moved and added lines separately.
