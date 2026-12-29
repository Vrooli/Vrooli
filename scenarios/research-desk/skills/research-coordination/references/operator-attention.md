# Levels, decisions and inbox

The operator answers decisions on a phone with no context (R9). Decisions travel up, friction down.

## Words the operator reads

Everything the operator reads — a decision, a chat explanation, a brief, a report — names a project, milestone or risk by its real title ("Aquila and Business Suite sales", "Pin the reviewed release version"). An internal identifier (`O5`, `M2e`, `F3164`), a run name or a path is never the operator's label. If the identifier is useful, put the title first and the code after it in parentheses. A sentence that only makes sense after looking up a code is a defect; the operator reads it on a phone with no context (R9).

## Levels

| | Topic: `~/.vrooli/research/topics/<t>/` | Research home: `~/.vrooli/research/` | Steward: `~/.vrooli/portfolio/` |
|---|---|---|---|
| Open decisions | `DECISIONS.md`, `## Needs you` | `ATTENTION.md`, `## Actionable now` (`## Proposals awaiting approval` above it) | `DECISIONS.md`, generated; raise with `steward/bin/steward.py ask --id <ID> … --packet steward/asks/<ID>/BRIEF.md` |
| Inbox | `INBOX.md` | `INBOX.md` | `INBOX.md` |
| Planned work, packets | `work/<ID>/BRIEF.md` | `work/<ID>/BRIEF.md` | `steward/asks/<ID>/BRIEF.md`; `steward/delegations/<id>/` |
| History | `history/` | `ATTENTION-HISTORY.md`, `history/` | `history/INBOX.md`, `steward/state/`, `LEDGER-ARCHIVE.md` |

Topics decide within mission. The research home owns cross-topic scope and restructures. The steward owns planning, focus, projects, income, capacity and fleet simplification. Follow mission and operator direction. Keep durable direction in the level folder (R4), actions in `ATTENTION.md`, status in `STATE.md`.

## Route an item: does it ask the operator to choose?

- **Yes, and only the operator holds it** (a bright line, a direction that changes what the operator gets, or something that cannot be undone): a decision at the level whose scope it is in. Prepare one concrete request and keep every other workstream moving. Before a credential ask, read `vrooli credentials list` and ask only for what is missing.
- **Agents can resolve it**: assign the work. Not reviewable yet: finish the preparation. Later evidence removed the need: mark it superseded; do not send it.
- **No**: an inbox entry at the level that owns the fix; a sibling topic counts. A worker's question is a `clarification` to the level that briefed it, answered by amending the packet. A planned risk that fires becomes `work/<ID>/BRIEF.md` at its level. A defect in a scenario's code belongs to no level: write it as a `vrooli-memory journal note` naming the defect, its evidence and the owning code.
- **Operator direction given in chat** goes, with its `Source:`, to the inbox of the level whose scope it limits. Capacity is the steward's; spend is the operator's, raised by the steward, which never grants itself money.
- **Progress the operator need not act on** is never pushed. Only decisions go to Notification Hub.

## A decision: packet, page, item

The raiser understands it best, so it writes all three before asking:

1. **Packet** `work/<ID>/BRIEF.md`: what a fresh executor runs on the answer with no other context.
   ```markdown
   Checked: <UTC> <the premise, verified live, and how>
   ## Destination / ## What changes   identities, paths, the cause
   ## Commands   each: directory, as whom, the command, what it prints, its undo (operator-only marked)
   ## On each answer
   - `<key>`: what it settles, what executes and its proof, or `nothing`   (one per option)
   - `other`: what the operator's own words settle
   ```
2. **Page** `work/<ID>/page.html` per the `notification-hub` skill, or for an operational unblock `operational-decision.json` (`situation`, one to six verified `facts` with `label` and `value`, optional `limit`); the Hub takes consequences from `## On each answer`.
3. **Item**, written with `python3 -I scripts/needs_you.py write --file <draft> --section "<level's section>" --target <decisions file>`, which refuses an item whose packet or page is missing (grammar: `scenarios/research-desk/docs/reference/FILE-CONTRACT.md` §5):

```markdown
### CLOUD-GPU — Rent a cloud GPU for the render tests?
Two to six plain sentences for a stranger: what it is about, why only the operator decides,
what each answer leads to. No IDs, run names or paths.
Recommended: rent — Rent one cloud GPU for up to $40.
Reason: The local GPU is busy for nine days, and the render tests block two workstreams.
Options: rent — Rent one cloud GPU for up to $40; wait — Wait for the local GPU.
If silent: wait on 2026-11-27
Packet: work/CLOUD-GPU/BRIEF.md
Explainer: work/CLOUD-GPU/page.html
Details: IDs, paths and evidence for the agent that acts on the answer.
```

IDs match `[A-Z0-9][A-Z0-9_-]{0,127}`, UPPER-KEBAB, naming the decision, never a workstream. Option keys match `[a-z0-9-]{1,32}`; `other` is dropped (the Hub adds free text to every ask). `Recommended:` names one option. A notice has no `Recommended:`; a secret has `Secret: <where it goes>`, never the value; an item about a whole commission adds `Commission: <id>`. `If silent: <key> on <YYYY-MM-DD>` is what silence does: the courier makes it the Hub ask's default, due at the end of that UTC day. A bright-line item has `If silent: none`. Never invent a default for an item already sent. Relay an item byte for byte. `needs_you.py open` lists every open decision and waiting answer from files alone; every reply to the operator opens with them. The steward's `DECISIONS.md` projects these items (computed, never copied).

## Delivery and answers

- Before filing HTML run `notification-hub pages check <page> --cover-file <cover.json>` with the actual cover. A page alone misses `explainer_restates`.
- After edits require `needs_you.py preflight <ID> --level <owner> --json` (`topic:<slug>` or `supervisor`). Keep the courier verdict. Exit 0 means ready or open. Fix holds and recheck. Verify delivery by review two. Never send by hand. One reminder per day with new context.
- The answer arrives in **the owning level's `INBOX.md`** as `from research-desk · answer` (key, note, `Packet:`, `Source: hub ask <id>`), even when the asker has stopped. The next agent there adds it under `## Operator answer` in the packet (feedback amends; it never starts a new packet), starts the executor with exactly what `needs_you.py spawn <ID> --level <owner>` prints, moves the item to `history/DECISIONS.md` and drains the entry. When no live commission reads that inbox, the research manager starts the executor.
- Answered, dismissed, withdrawn and expired are distinct, and none stays actionable; unreadable is `unknown`.
- If the executor needs anything the packet does not say, fix the packet-writing step, not the executor.

## Inbox

```markdown
### 2026-11-15T09:12Z · from ceo · friction
The terminal freezes during long agent sessions (second report; see feedback/terminal-freeze.md).
Source: operator chat (session 6b8ba06c, 2026-11-15T09:05Z)
```

Kinds: `feedback` (the operator's view of direction or quality), `friction`, `answer`, `clarification`, `priority`, `decision` (please raise or carry one). Senders: `operator`, `ceo` (the steward), `supervisor` (the research manager), `topic:<name>`, `commission:<id>`, or an agent name. `Source:` says where operator words came from; `About:` whom they addressed.

- Write: `inbox.py append <level folder> --from <sender> --kind <kind> [--source …] [--about …] --body '…'` (it stamps the time; single quotes keep `$`).
- Drain at start: `inbox.py drain <level folder> --entry <stamp> --did '…'` moves the entry verbatim to `history/INBOX.md` with an `Acted:` line.
- The steward routes down with `steward.py feedback route <F> --topic <t>` or `feedback send-down`.
- An operator concern that must outlive the conversation becomes `feedback/<slug>.md` (lower-kebab) at the owning level, in the operator's words. Grep `feedback/` first; a repeat is a dated recurrence that raises priority, never a new record.

Spawn messages are one line plus the stance verbatim (R3). Owner of planned work: "You own `<topic>/work/<ID>`. Read `<abs>/BRIEF.md` and the topic's `MISSION.md`, then build toward the brief's showcase." The scoped spawn command adds a re-check when `Checked:` is over a day old and prints nothing for a brief that cannot run cold.

## Proposals

A `propose-then-build` topic sends each new maintained capability under `## Proposals awaiting approval` as `### PROPOSAL-<TOPIC>-<slug> — <title>` with: what the operator can do afterwards; what Vrooli lacks (the command that proves it); what the prototype really did and what it faked; what gets built, by resource and scenario name, with magnitude and showcase; a recommendation with options (build, smaller first step, defer, decline); and what the topic does meanwhile. Run `ecosystem-fit` on the shape first. On approval the proposal becomes a `build` workstream.
