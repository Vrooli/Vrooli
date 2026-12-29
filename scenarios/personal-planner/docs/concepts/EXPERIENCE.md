# Experience Design

## Purpose Of This Document

The UI decision for Personal Planner: what it is compared to, the surface
that matters most, the frame, what the design answers for, and the
information architecture. The approved visual oracle is the v4 Observatory
redesign (Web Studio work `personal-planner-redesign`); the binding look is
[`../../DESIGN.md`](../../DESIGN.md), and the code map is
[`UI-ARCHITECTURE.md`](UI-ARCHITECTURE.md).

## The Comparison

**Compared to:** the calm, editorial personal planners (Sunsama, Amie,
Structured, Fantastical), not operational consoles or a raw calendar grid.

**Why this bar:** feature parity is table stakes. The differentiator is beauty
and calm paired with honest accounting: a place you want to open each morning,
with numbers underneath that never lie green.

**Explicitly not:** a white-card dashboard, a marketing site, or a neon "AI
product".

## The Primary Surface

**Today** answers "what can I usefully do now?" and "what needs me?".

- An eyebrow with the greeting and the time, then the serif date heading.
- The engine's fit sentence ("Your day fits, with 5 h still free", or how
  far over it is) and the day's parts (meetings, planned, buffer, free), then the work in
  groups: slipped, scheduled, any time today, done. Checking a row off sends
  the revision it saw and offers Undo.
- Slipped work offers the gaps the engine says it fits. A block whose time
  passed un-finished is kept as history, never erased: it stays visible on its
  day (Today and Calendar) as **missed**, and when the planner re-placed it,
  the row says where it moved and links to that day. A miss never counts
  against capacity.
- The Now card while a focus session runs; "Close the day" in the evening.
- **Your day**: an agenda with a true time scale and a now line, beside the
  list on desktop; a List/Agenda switch on phone.

States with their own copy: loading, empty (offer capture, never a fake plan),
nothing fits, over capacity, a source unavailable, a failed save (input kept),
a running session.

## Shell Configuration

The Observatory draws its own frame (a recorded ejection, see
[`../reference/component-library-gaps.md`](../reference/component-library-gaps.md)):

- **Desktop:** a collapsible rail (Today, Inbox, Calendar, Goals, Review;
  Settings at its foot; collapses by itself below 1100 px), a top bar with the
  capture bar (⌘K) and the Auto/Day/Night sky control.
- **Phone (below 760 px):** a top bar with search and You, and a tab bar
  (Today, Calendar, capture, Inbox, Goals). The You sheet holds Review,
  Settings and the sky control.
- The scenery world sits behind every page and moves with the scroll camera.

## What The Design Is Accountable For

- Server figures shown as the server computed them (capacity, free time,
  forecasts, estimate ratios).
- Time geometry that tells the truth: block position and height are real time.
- Every change undoable where the server allows it, and refused writes
  explained.
- Owner-only titles from connected calendars (decision D1); shared views keep
  their own privacy projection.
- FYI never counts against the day (machine activity, FYI calendars).
- WCAG 2.2 AA: an axe sweep of every page in both skies is a test gate;
  contrast is judged on painted screenshots.
- Exact match to v4 on desktop and phone, day and night.

## Information Architecture

| Place | Holds |
|---|---|
| Today | The day: fit, work groups, Now card, agenda, Close the day. |
| Inbox | Everything waiting for a decision: new work, app requests (Nooch, Content Desk, Agent Manager), reservation reviews, Portfolio changes. All / Mine / Apps tabs; one-at-a-time card stack with keys; the Nooch handoff card. Decisions: Today, Schedule, Goal, Someday, Drop, or the answer an app's change allows (keep, release, accept, move). |
| Calendar | Day, week and month over one feed: native events, connected calendars, routines, planned blocks, app date tags, machine activity. Lenses (All, Me, FYI), saved views, Calendars and Display panels, drawers for every item, Nutrition Planner proposals. |
| Goals | Goal cards; a goal's milestones, linked work, promises, "When will it land?" with the pace what-if, and why it moved. |
| Review | Close the day (three steps), the week (chart, story, goals, next week's top three), estimates (swarm, padding offer, trend). |
| Settings | Appearance, Your hours, Calendars, Planning, Reminders, Sharing, Data, About. |

Modes over a page, not places: **capture** (palette with natural-language
chips, "Fits?", search), **focus** (the scope, the mini-bar, `?focus=1`),
**what-if**. Old addresses redirect; see
[`UI-ARCHITECTURE.md`](UI-ARCHITECTURE.md).

## Cross-References

- [`../../DESIGN.md`](../../DESIGN.md): design contract
- [`UI-ARCHITECTURE.md`](UI-ARCHITECTURE.md): code layers, data flow, sync routes
- [`DOMAINS.md`](DOMAINS.md): the capabilities behind each place
- `experience/`: machine-readable page specs
