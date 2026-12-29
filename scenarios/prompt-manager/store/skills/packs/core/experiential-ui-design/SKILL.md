---
name: experiential-ui-design
description: Design scenario UIs around real tasks. Use a clickable prototype to test uncertain interactions, refine layouts from rendered references, and verify the flow on desktop and mobile.
license: CC-BY-4.0
metadata:
  kind: skill
  schemaVersion: 1
  modes: [steer, ux]
  targetDimensions: [visual, ui, accessibility]
  tags: [ui, ux, visual, mobile, responsive, design, mockup, layout, prototype, prototyping]
  icon: sparkles
  status: active
  revision: 15
  createdAt: "2026-09-21T00:00:00Z"
  updatedAt: "2026-12-27T01:31:00Z"
  requires:
    scenarios: [prompt-manager]
    commands: [prompt-manager skill read]
  origin:
    kind: authored
---

## Steer focus: Experiential UI Design

Prioritize making the UI in `scenarios/{{TARGET}}/ui/` genuinely beautiful, intuitive, and cohesive across desktop and mobile as co-equal media — not a desktop layout reflowed to fit a phone.

Your goal is to design the medium and the experience — the information architecture, the composition, the interaction model, and the unifying concept per device — rather than to restyle components or add breakpoints to an unchanged layout.

Use the relevant owner guidance already in context. Read `ux` for usability and responsive checks, `typography` when selecting type roles or faces, and `harness-goal-authoring` §6 for sustained convergence work.

### 1. Scope

In scope, within `scenarios/{{TARGET}}/ui/`:
- The information architecture of each surface: what data and actions it holds, and their priority.
- The layout composition for desktop and for mobile, chosen per medium.
- The interaction model per medium (bars, sheets, drill-in, command palette, full-screen).
- The unifying visual concept that makes the surfaces cohere and stand out.
- Mockups, and the procedural-versus-illustration asset strategy.

Out of scope (hand off to the named owner):
- Design tokens, primitives, and the design-system migration → `ui-design-system-migration`.
- Multi-language strings → `ui-i18n-adoption`.
- Pure usability heuristics, contrast ratios, and touch-target sizes → `ux`.
- Rough-edge finish once the design is settled → `polish`.
- Product capabilities, API, and data → implementation belongs to their owners. Identify
  missing behavior that prevents the approved task; include the enabling change when the
  assignment authorizes it, otherwise name the precise dependency. This boundary does not
  make a visually polished but incomplete workflow acceptable.

### 2. Core doctrine

**Design the medium, not the screen size.** Desktop and mobile are different media, not one screen at two widths. A responsive reflow that keeps the same component tree and only rearranges it is level-1; it cannot change the interaction model, and that is the ceiling most disappointing UIs hit.

| | Desktop | Mobile |
|---|---|---|
| Spatial budget | Wide, shallow — room across, one screen of height | Narrow, deep — one column, scroll is the main axis |
| Attention | Simultaneous — many panels at once | Sequential — one thing at a time |
| Input & reach | Pointer, hover, keyboard; uniform reach | Thumb, tap, swipe; bottom easy, top hard |
| Natural metaphor | Dashboard — see everything, act anywhere | Stack of cards — focus one, drill for more |

Desktop composes in **space** (put things side by side); mobile composes in **sequence** (put things in order, reveal on demand, keep primary actions in the thumb zone). Hover, side-by-side panels, and always-visible toolbars map to bottom sheets, tabs or swipe, and a FAB or thumb-bar.

**Model the content once, compose it twice.** List a surface's data and actions device-independently first, with no layout commitment. Both media must serve that whole list. Never remove content on mobile; re-sequence it. Rank the list by "what is the user here for, right now?" — the highest-ranked item, and where it fits the next one or two, must be reachable without scrolling on the mobile viewport that `ux` defines; the fold is a pressure to demote, not a countable gate. Demote the rest to scroll-below, a collapsed section, persistent chrome, or an on-demand sheet.

**Choose the simplest composition that fits the task.** Use responsive CSS when content order and interaction stay the same. Use different components when the device changes the task flow. Reuse existing data and interaction logic; do not add a hook or component tree just to satisfy a layout rule.

The 44px touch floor belongs to the library, not to call sites: `ControlBase` (so `Button` and `Pressable`) and `IconButton` raise every sub-44px size on a coarse pointer, so do not write `min-h-11` or a `[data-rcl-control]` override; opt a control out with `denseTapTarget` only for a deliberately dense strip (`scenarios/react-component-library/docs/reference/sizing-contract.md#touch-floor`).

### 2a. Build toward the current design target

**Prove one change in the actual consumer before expanding scope.** Label each render with its source (mockup, fixture with draft aliases, installed imports, or served app). Follow the public imports and lazy route that users open. A fixture adapter, shadow URL or registry link can diverge from that path. For shared changes follow the release steps in `ui-design-system-migration`. While a release is blocked, report the exact missing dependency and preserve untracked sources. Avoid polishing another parallel implementation.

**Before drawing, trace the live journey.** Decide which regions to preserve, enhance, replace or create. Mount strong regions from their real callers. For TSX, start at the repo root.

1. Run `node packages/ux-feature-audit-tools/component-region.mjs --list consumer.tsx` to find relative imports, call sites and likely fixture inputs. Add `--all` for package imports. Inspect local definitions and dynamic composition separately.
2. Replace `--list consumer.tsx` with `consumer.tsx Component preview.tsx requiredProp` to extract one invocation. Bind its inputs. Share the import, export, prop and flag checks between preview and browser test as in `scenarios/web-console/ui/tests/e2e/archive-reader.mjs`.
3. Replay the caller. If reuse is blocked, label any capture as a stand-in and name the implementation to retain.

Use the existing design document (§5) for user decisions and constraints. Explore uncertain changes in the chosen style. Recheck preserved behavior after composition, including entry, failure and return. For example, a redesigned archive should open the existing reader at the matched message and return to the selected row. Improve on mockups as evidence warrants.

| Input | Action |
| --- | --- |
| Explicit user amendment (for example, keep bottom navigation) | Preserve the request and provenance; update the target and affected assignments and review criteria. A clear in-scope amendment needs no new atlas or concept ratification. |
| Reversible redesign within the assignment | Make the strongest change that better serves the target, even when it replaces the page structure, navigation, or interaction model. Preserve required capabilities and recovery paths. Keep the old path available until the new one works; get parallel critique when useful, but do not make review ceremony a gate. |
| Capability, data, safety, or authority change | Prototype the user-visible consequences and recommend a choice. Preserve the current behavior until the authorized owner decides. Do not silently remove a capability or change who may act. |

Judge a redesign by whether users can complete their real tasks more clearly, with all required capabilities and recovery paths intact:

- **Task and hierarchy:** clearer main task, fewer competing controls; primary and frequent actions easy to find, secondary tools in a labelled menu.
- **Completeness and recovery:** the task completes with realistic data, shows state and recovers errors. For searchable lists, search and filter the full authorized scope before pagination, expose continuation and an honest end, cover lifecycle states including outstanding work, and keep selection, query and return context through drill-in; a limitation banner does not repair unreachable records.
- **Composition:** a clear attention order: task and distinguishing record content first, routine freshness and scope metadata subordinate, warning emphasis only for actionable exceptions, related filters grouped. Familiar icon buttons for unambiguous compact actions (menu, close, overflow) with accessible names; clear primary, destructive or unfamiliar actions keep their labels.
- **Component fit** — For a list, history or queue, start with the field mapping in `scenarios/react-component-library/docs/concepts/COLLECTIONS.md`. Keep domain behavior in the scenario. Verify the installed contract and repair shared defects through `ui-design-system-migration`.
- **Access and device fit:** keyboard and focus (a coherent indicator on composed controls), labels, contrast, touch targets, zoom, responsive behavior and safe areas; inspect the actual scrolling panes with long real content and machine identifiers; a flush drawer drops the outer gutter, not inner padding or inset handling.
- **Evidence:** inspect the served result on relevant desktop and phone sizes, then operate the journeys and failure states the redesign could have broken. Use realistic data where content volume changes the layout. A screenshot alone does not prove the interaction works.

Record a short note in the existing design document only when a change materially departs from the accepted direction or affects a product capability. State the affected journey, what remains supported, the reason, evidence, and whether it is a proposal or implemented. Do not create IDs, approval records, or review steps for routine design refinements. Continue with reversible work inside the assignment; ask for a decision only when the change crosses the capability, data, safety, or authority boundary above.

#### Test an uncertain interaction

Choose the decision that a static mockup cannot settle. Build a clickable prototype in the existing UI with a clear starting state, one primary action, and a visible result. Use local fixture data for unimplemented operations. Wire Back and retry so the reviewer can repeat the task without reloading.

Run the flow at phone and desktop widths. Follow it once by keyboard and once by touch or pointer. Record the entry route, action, expected change and observed result. Keep the smallest working version that resolves the decision. Verify persistence separately against the owning service before claiming the operation works.

### 2b. Repair a generic or over-designed interface

Use this pass before styling a new direction or when a rendered draft could belong to another product. For public websites, keep the offer and proof workflow in `web-experience-design` and apply this pass to the composition.

| Finding in the rendered draft | Change before the next render |
| --- | --- |
| Another product's name fits the screen and nothing else needs to change | Inspect rendered examples in the same task family. Name the exact move each example makes (such as grouping exceptions alongside the relevant entries), the choice it informs, and why it fits this task. Use `prompt-manager skill read reference-intelligence` when the existing references are weak. Keep the product's own type roles, layout and materials specific to its subject. |
| Repeated cards, chips, or equivalent headings make everything compete | Put realistic content into an unstyled hierarchy. Cut each element whose removal costs the user no information, action, or orientation. Group related content with alignment and spacing first. Keep the main object and action apparent in a thumbnail preview. |
| The new direction still feels like a template or empty shell | Pick a single distinctive focal point from the product's own content, proportion or behavior. If it disappears when the decoration is hidden, try a different composition. Keep long-use work areas visually quiet. Introduce an image, effect or motion where it makes the subject clearer, then inspect its smallest intended rendering. |
| The first screen reads, but a later state or phone layout falls apart | Put real-length content in the main, empty and relevant failure states. Make the next action or recovery legible within each state. Change the order or interaction on phone where the task warrants it. |

Render the current draft and revision at the target desktop and phone sizes with the same realistic data. Name the largest visible defect and the change that removes it. Re-render after fixing it and operate the affected journey, including recovery when in scope. A generic silhouette sends the work back to composition. Once the hierarchy, product specificity, and task hold, route remaining finish to `prompt-manager skill read polish`. Keep the compared captures and reference links with existing design evidence (R2, R8).

Craft sources: local `~/.vrooli/research/library/design-intelligence/lists/08-ai-slop-tells-and-unslop.md` (L08.1, L08.3, L08.6, L08.9, L08.18, L08.20–23) and `01-ui-craft-rules.md` (L01.3, L01.7). The loop above works when those optional source notes are unavailable.

### 3. Archetype model — classify each surface, then compose

Classify each surface with the closed registry at [`templates/design/archetypes.json`](../../../../../../../templates/design/archetypes.json); use its mobile guidance to choose effort, not to mandate a component tree.

Effort should follow the actual mismatch: change the mobile flow when the task needs it; keep lists and stable forms simple when reflow serves them. Do not add a separate component tree, hook, backdrop, mockup set, or maturity rung to satisfy a proxy. The outcome is a polished, complete experience whose implementation is easier to change.

### 4. Anti-gaming

- A breakpoint is not a design outcome. Choose reflow or a distinct interaction flow based on what helps the user complete the task.
- Do not remove content to "fit" mobile. Missing content is a different, worse product; re-sequence instead.
- Find a consequential decision the operator never named. Start past the opening screen with unfamiliar material. What does the person need to see together to decide well? Make the evidence, competing choices and consequences as carefully composed as the entrance. A working control alone proves little.
- Act, change one fact, then return through the ordinary route. Inspect the affected output on phone and desktop. If an expert has to explain what changed, or the old choice silently survives changed evidence, repair that step and replay it. In a set of products, try the least discussed one first (R2, R9).

### 5. Memory management

Read the closest existing design document and relevant references at session start. Put durable product decisions there; keep temporary exploration with the work. Do not create a standalone `*_AUDIT.md` for a session snapshot.

### 6. Output expectations

You must:
- Preserve required product behavior while making large, reversible design and architecture improvements within the assignment.
- Simplify code, styles, adapters, tests, and docs when the current structure obstructs the experience or makes redesign costly.
- Use the archetype table to choose effort, not as a requirement to build a particular component tree.
- Keep the guidance transferable — use `{{TARGET}}`, never a hardcoded scenario name.

You must NOT:
- Treat a mockup, existing page structure, or local assignment wording as a reason to preserve a weak solution when a better reversible solution fits the requested outcome.
- Remove a product capability or change data, safety, or authority behavior without the owning decision.
- Add code, tests, docs, or process that do not reduce user friction or protect a real invariant.

### Troubleshooting & Edge Cases

- **"It's responsive but doesn't change enough."** Identify the task that remains awkward, then change its hierarchy or interaction flow. Add a separate component only when it solves that task better.
- **A utility surface feels over-themed.** The concept was applied as decoration to a surface that did not need it. Lists and stable forms take restraint, not the full treatment (§3).
- **Beauty stalls because tests are green.** Green proves only the behaviors covered by those tests. Inspect the served result, operate the important journeys, and continue until the user's goal is met.
