---
name: design-proposal
description: Propose or redesign a web/app experience grounded in a real capture of the target. Use before any UX/app mockup, redesign, or design proposal. Capture first, reuse the target's own style, keep RCL and device-control as knobs, and self-assess with the shared engine so the loop never waits on the operator.
license: CC-BY-4.0
metadata:
  kind: skill
  schemaVersion: 1
  modes: [practice]
  tags: [ux, design, redesign, capture, self-assessment, hillclimb, web, app, rcl, device-control]
  icon: sparkles
  status: active
  revision: 3
  origin:
    kind: authored
---
# Propose design the grounded way

Read once: `docs/design/design-proposal.md` (the loop) and
`templates/design/proposal/README.md` (the config). This skill is the entry the
agent follows. It changes one thing above all: **you look at the target before you
draw it.**

## The failure this prevents

A proposal that ignores the app's real style, or never captured the app as it is,
is a guess wearing a screenshot. It gets rejected, or worse, gets copied and makes
the product look worse. Do not skip step 1.

## Steps

### 0. Write `proposal.json`
Copy `templates/design/proposal/example.proposal.json`. Set `target` (framework is
free text), `style.source`, and the knobs: `compose.rcl` (`off` unless told
otherwise), `validators.deviceControl` (`false` unless a real-device read changes the
verdict), which `validators.mechanical` checks run, and `posture`.

### 1. Capture the current experience before designing

A new feature inside an existing product counts as a change to that product.
Identify the relevant screen, the entry point, the open state and the ordinary
path without the feature. Capture them before edits. Save pixels, structure
and computed styles under `grounding/` at 1440, 390 and 320 in the real themes.
Use `react-component-library page capture` for supported web targets or an
authorized equivalent such as a browser test or native preview. Record the
source, revision, fixture, viewport, theme and state. Use only explicitly shared
personal tabs. A missing required capture stays incomplete.

Prefer an isolated rendering of the product's actual screen. Import its controls,
styles, fonts and assets, replace live data and effects with fixtures and patch
only the proposed change. A frozen DOM with its CSS or a native rendering can
work in any stack. With screenshots alone, retain the surrounding pixels and
label approximations. For a new standalone product, choose the implementation
from the brief.

### 2. Derive the real style
If the target has `DESIGN.md` with an `id:`, read `templates/design/<kit>/`. Otherwise
read the L3 census: the dominant ground, the one reserved accent, the type family,
the surface steps, the radii. Write them into `style.constraints`. **This is what the
proposal must obey** — the reserved accent stays reserved, the type family stays put.

### 3. Propose

Locate the closest existing action before adding surface area. Reuse its row,
appearance, focus behavior and sizing. Reveal occasional choices on demand.
Compare matched before and after captures of the untouched path as well as the
new flow. Explain any intentional differences and fix accidental shifts before
showing the proposal.

Read `web-studio` for the managed folder contract. Reuse the existing work or run
`web-studio init "<title>" --template review-shell --json`. Choose a different
layout with `web-studio templates` when appropriate. Use the returned path as
`$folder` and ID as `$id`. For revisions read `web-studio brief <work> <parent>`,
set `revises` on the next label and include `--from <work>--<parent>` below.
Assemble the reviewable prompt for each generated option before designing.

```sh
web-studio inputs compose "$folder" presentation --brief brief.md --grounding proposal.json --direction direction.md --skills design-proposal
```

Use the printed brief. Follow explicit requests for a new style or shell and
document the departures. By default preserve continuity with the captured app.

Fork the frozen capture; edit the regions that change; leave the rest exactly as the
app. Give each version a `fidelity` label. Produce the sitemap/route the target
needs. With `compose.rcl:off`, build against the target's tokens; with `on`, adopt
governed primitives. Keep the app's own shell (nav, machine/selector, status) intact.

### 4. Self-assess before a human looks
Run the declared checks and the critic; register the version; let
`tools/assessment` produce the number per aspect. Do not mark your own work
verified — the maker never scores itself. An operator rating is optional and only
ever improves the number; it is never required.

### 5. Register and review
```sh
web-studio works sync "$id" --json
web-studio capture <work> presentation
web-studio brief <work> presentation
```
Substitute the actual label when it differs from presentation. Follow up on
failed checks and verify inherited findings on the next revision.
The Inputs tab shows what you captured and what you obeyed; Feedback carries the
thread, optional ratings (marked AI vs operator), and marks on specific regions.

### 6. Route the improvement
A finding about the page → fix the page. A finding about **how you work** (missing
lens, weak critic, wrong rule) → route it to the owner in
`tools/assessment/owners.json` and improve that, not the page. That is the climb.

## Rules

- An absent value is never `0` and never healthy; label every picture's fidelity.
- One ledger (`tools/deliverable-records`), one number (`tools/assessment`); never a
  second copy.
- RCL and device-control are knobs. Do not assume RCL; do not skip device evidence
  when a real-device read would change the verdict.
- Framework is free text. Require only a served entry and evidence, never React/TS/RCL.
- Operator ratings calibrate but are never required; reserve sensor time while trust is low.

## Troubleshooting

- **Capture failed / app behind sign-in:** use the operator's browser route
  (`browser-agent-access`); mark the fidelity and the missing lens honestly. Never
  substitute invented numbers or a fabricated screenshot.
- **No `DESIGN.md`:** derive style from the L3 census and record it in `style.constraints`.
- **Tempted to skip capture for speed:** that is the exact defect this skill exists to
  prevent. Capture first.
