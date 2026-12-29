---
name: present-ux-decisions
description: Turn a UX redesign into one decision the operator can answer cold on a phone — today captured beside the proposal, one card (or row) per option, every picture honestly labelled. Web Studio owns the record and the ux-decision entry template; Notification Hub renders the delivered page.
license: CC-BY-4.0
metadata:
  kind: skill
  schemaVersion: 1
  modes: [practice]
  tags: [ux, decisions, redesign, web-studio, notification-hub]
  icon: git-pull-request
  status: active
  origin:
    kind: migrated
---
# Show today and the change, and let me answer from my phone

Migrated from the `experience-engineering` research topic. The design record, exact versions
and the entry template now live in **Web Studio**; delivery lives in **Notification Hub**.
Read once: `prompt-manager skill read notification-hub` (the ask, the packet, the page rules and
kit) and `prompt-manager skill read web-studio` (works, versions, capture, decisions).

## Start from the Web Studio entry template

Create the review page with the `ux-decision` template:

```sh
web-studio init "<title>" --project "<project>" --target <scenario> --template ux-decision --json
```

Edit the generated `index.html`: the ledger keeps the question, the recommendation and the
fidelity chips on a sticky rail beside the evidence. Replace the sample pictures with matched
captures (today) and the proposal at the same viewport, theme, content and state. Prefer the
`option-compare` template for two or three finished directions and `section-review` when the
operator answers per section. Every entry template shares one house design language; keep the
`studio-base` block byte-identical.

## The page

1. **Decision first.** The app and device; a headline that is the question; the problem
   measured ("eight tabs, 49 px each, every name cut"); what the affected screens are used
   for; the recommendation with one reason.
2. **Today beside the proposal**, both captured from the actual app, full phone width.
3. **One card or row per option**, each with its own picture, "keep it as it is" included:
   what changes, its cost, and what it rests on (data or judgement).
4. **What happens when you approve**, what each other answer does, and **no answer** stated
   as a real choice.
5. **One line on how to answer**: "Tap Choose, then send."
6. **"Where these pictures come from"**, collapsed: fidelity terms, capture ids, route, build.

Every picture carries a fidelity chip (`captured`, `rendered`, `composited`, `sketch`; see
`ux-capture`) and exists in light and dark. If the app ignores dark, say so. Name what the
pictures cannot show: an uncaptured state, a width where the proposal breaks (check 320 px).

## Delivery

Compose the decision through Web Studio so it binds the exact version and a compare baseline:

```sh
web-studio decisions request <work> <label> --template ux-redesign \
  --question "..." --recommendation "..." --rationale "..." --packet work/<ID>/BRIEF.md --dry-run
```

A normal request follows Studio settings and may send through Notification Hub. For a reusable
before/after capture, use the shared `HubCharts.evidence.uiViewer` (side-by-side, slider,
difference) rendered through the Hub `evidence-decision` template — do not build a second viewer.
`notification-hub pages check` photographs the page the way the Hub will show it.

## Limits

Fidelity labels say how a picture was made, not whether the design works. One operator answer
is a preference, not evidence of user benefit. Do not relabel a captured screenshot as
composited.
