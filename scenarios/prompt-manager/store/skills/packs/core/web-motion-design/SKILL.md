---
name: web-motion-design
description: "Plan and implement purposeful motion for public websites. Use when a chosen visual direction needs a narrative reveal, direct manipulation, meaningful state change, or a distinctive motion signature. Keep still pages complete, and make motion responsive, accessible, and light enough for the delivery target."
license: "CC-BY-4.0"
metadata:
  kind: skill
  schemaVersion: 1
  modes: [practice]
  tags: [web, motion, animation, interaction, visual-design, accessibility, performance]
  icon: sparkles
  status: active
  revision: 1
  createdAt: "2026-12-10T03:12:00Z"
  updatedAt: "2026-12-10T03:12:00Z"
  requires:
    scenarios: [prompt-manager]
    commands: [prompt-manager skill read]
  origin:
    kind: authored
---

## Practice focus: Web Motion Design

Make movement clarify an offer, feedback, or story. Choose one motion idea that fits the visual direction and make the page useful without it.

### Scope and handoffs

Use this practice for public marketing sites, portfolios, service pages, product showcases, and campaign pages. Start with `prompt-manager skill read web-experience-design` and `path:docs/design/web-experiences/motion.md`.

Use `experiential-ui-design` for substantial in-product scenario interaction. Use `ux` to investigate user tasks or usability uncertainty. Use `performance` for deep profiling of a slow page or interaction. Use `polish` after the page direction and interaction model already work.

Do not add motion only to raise a subjective score. A clear static composition can be the best result.

### Method

#### 1. Choose a motion purpose

Write one purpose for each effect: feedback, origin, state change, continuity, explanation, or rare delight. If the effect has no clear purpose, remove it.

Choose the lowest motion level that serves that purpose: still, responsive, narrative, direct manipulation, or immersive. Read the public web motion catalog for pattern options and constraints. For a page intended to feel memorable or expressive, explicitly consider narrative motion or direct manipulation before settling on still.

#### 2. Make the still experience work first

Complete the offer, proof, content order, and action before implementing effects. The still view must explain what the page offers and how to continue. Keep all essential content visible when motion is disabled.

Use one prominent showpiece per page. Keep surrounding sections calm. Choose one clear subject for the motion and do not animate several layers just because the implementation allows it.

#### 3. Match implementation to the effect

| Need | Starting route |
|---|---|
| Small feedback or reveal | CSS transitions and keyframes |
| A line, map, or stateful illustration | SVG plus a short script only when state requires it |
| Direct manipulation or complex timeline | Use the project's established framework or a focused library when it materially reduces work |
| Full 3D or continuous graphics | Use canvas/WebGL only when the scene is essential to the direction and has a static fallback |

Prefer `transform` and `opacity` where they express the effect. Avoid per-frame layout work, large animated filters, unbounded loops, scroll handlers that do work every pixel, and large third-party libraries for one small transition.

#### 4. Preserve access and agency

- Provide a `prefers-reduced-motion` version. Replace large movement with an immediate state change or a small opacity change.
- Verify the effective animation is disabled in reduced-motion mode at each breakpoint that changes motion rules; a more-specific responsive selector can override a broad accessibility rule.
- Do not rely on hover alone. Provide keyboard, touch, and pointer paths for meaningful interactions.
- Keep motion interruptible. Never make visitors wait for a transition before they can read or act.
- Pair motion with text or a visible state. Color, movement, or sound alone must not carry essential meaning.
- Add controls to pause or stop nonessential animation that continues automatically.
- Avoid flashing and large, repeated scaling, zooming, or panning.

#### 5. Review the served page

Inspect the first screen, the motion's trigger and ending state, and the full phone and desktop flow. Check normal and reduced-motion settings. Operate interactive effects with pointer, keyboard, and touch when each input applies. Confirm that the visual still reads, the interaction does not block content, and the browser does not perform unnecessary layout work.

If the effect does not make the offer clearer or the story more memorable, remove it and inspect the page again. If it only works with a costly renderer or a large library, revise the effect before adding infrastructure.

### Output

Record the chosen motion level, each effect's purpose, the still state, reduced-motion behavior, and any measured performance findings in the site's existing design or review artifact. State what you inspected and what you did not measure. Do not report a frame-rate or performance score without evidence.

### Anti-patterns

| Anti-pattern | Why it fails | Better |
|---|---|---|
| Animate everything to make the page feel expensive | Motion competes with the offer and raises cost | Choose one effect tied to the page's visual thesis |
| Reveal essential copy only during scroll or hover | Content can disappear for keyboard, touch, or reduced-motion users | Keep the information visible and let motion reinforce sequence |
| Use looping motion as a substitute for a distinctive visual idea | The effect is easy to forget and can distract | Make the proof object or story carry the signature |
| Add a heavy animation library for one small transition | Runtime and maintenance cost exceed the behavior | Use CSS or SVG first |
| Ignore reduced-motion preferences | Large or repeating motion can be uncomfortable | Honor the system preference and keep the still experience complete |
| Guess that an effect performs well | Appearance does not reveal browser cost | Inspect on the target browser and report the evidence |

No known operational edge cases for standard usage.
