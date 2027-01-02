---
id: book-studio-proof-desk
version: 1.0.0
name: Book Studio Proof Desk
description: A neutral proofing desk where book covers supply the colour; ink, an editor's blue pencil and one stamp red; Literata for titles and Archivo for the interface.
components:
  button-primary:
    tokenSource: design-tokens.css
  button-primary-loading:
    tokenSource: design-tokens.css
  button-disabled:
    tokenSource: design-tokens.css
  input-error:
    tokenSource: design-tokens.css
  alert-error:
    tokenSource: design-tokens.css
  toast-success:
    tokenSource: design-tokens.css
  empty-state:
    tokenSource: design-tokens.css
  skeleton:
    tokenSource: design-tokens.css
  inline-progress:
    tokenSource: design-tokens.css
  retry-action:
    tokenSource: design-tokens.css
constraints:
  letterSpacing: "0"
  cardRadiusMaximum: "0.5rem"
  defaultMode: "light"
  supportedModes: ["light", "dark", "system"]
  responsiveBaseline: "mobile-first"
  dominantPalette: "neutral-viewing-booth-ink-blue-pencil-stamp-red"
---

# Book Studio Proof Desk Design

`DESIGN.md` is the source of truth for scenario UI decisions. Stack-specific adapters may translate these tokens into CSS, Tailwind, egui, native mobile themes, or future targets, but adapters must not redefine the design language.

Book Studio is where one operator judges books that agents made, usually on a
phone: which cover, what is wrong, is it finished. The interface is a proofing
desk. Its surfaces are neutral, like a printer's viewing booth, so nothing on
screen tints how a cover or a spread looks. The few marks it adds come from
print production and each has one meaning (see "Proof Desk expression").

## How To Read This Document

This file combines binding guidance with illustrative examples, and the distinction matters.

- **Binding contract** (must follow): the tokens, color roles, typography scale, spacing, radius, motion rules, status-color semantics, responsive transformations, accessibility floors, and the overall "calm/dense/operational" feel target. These define the design language and must be respected.
- **Illustrative examples** (shape, not checklist): any concrete list of components, layouts, page surfaces, settings controls, or copy. These exist to communicate *shape and feel*, not to enumerate the features your scenario must (or must not) ship. If a section lists "preferred primitives" or sketches an example settings page, treat that as a representative sample — your scenario should implement every feature its users actually need, even if it is not listed here.

Concrete rule of thumb: this design tells you *how* a control should look, behave, and feel — not *which* controls your scenario must include. Match the design's visual and behavioral floor; do not constrain your scenario's feature set to whatever examples appear below.

## Intent

Book Studio has three places and one object. Concepts lists every book in
proof. Review lists the ones waiting for the operator. Bookshelf holds the
concepts that were marked complete. Concepts and Review open the same concept
view, because browsing a book and reviewing it are the same act; feedback is
available on every version, always.

The interface should feel like a well-lit desk with the proofs laid out:
quiet, exact, unhurried. Covers and spreads are the only pictures and the only
strong colour. It must not feel like an operations console, a marketing page
or a generic dashboard, and it must not decorate itself with book clip-art.

## Layout

Desktop is two panes. The sidebar holds the brand, three section tabs
(Concepts, Review, Bookshelf) and the active section's own list. The working
surface beside it shows one concept, one book, the shelf, or every cover laid
out when nothing is chosen.

A phone shows one pane at a time. A section opens on its list; choosing an
item opens it full screen with a way back. The bookshelf opens on the shelf
itself, because the shelf is its list. The section tabs become a bottom tab
bar. Nothing is removed on a phone; it is put in sequence.

The concept view is a review workspace: the book on one side, the
conversation about it on the other. The book side keeps a fixed order: cover
directions, then the whole book in a reader. The review panel has two tabs.
**Feedback** is the thread for this exact version with the text box pinned
under it. **Inputs** is what went into the version: guidance, styles, fonts,
models, checks and inherited feedback. On a wide screen the panel sits beside
the book and only the thread scrolls. Below 70rem the panel becomes a sheet
raised from a bar docked under the book, so the page stays visible while a
spot is being marked.

Feedback is a text box. A verdict, ratings for any aspects, marks on a cover
or a page, and files ride on the same message, and any one of them is enough
to send. What is attached shows above the box as small pictures and chips.
Never turn the composer back into a form: triage fields (severity, cause,
related books) live on the sent message, behind "More".

Marking happens on the page itself. Mark mode turns the reader's page into a
drawing surface: a drag is a box, a press is a pin. A mark carries a picture
of the marked spot, and that picture is the way back to the page from the
thread. Saved marks are drawn only when asked for; the page is never left
covered in old marks.

Page-level structure is unframed. Use a raised surface only for the thing
being written into (the feedback composer, a small form) and for a message in
the thread, and hairline rules or a one-pixel grid for groups of facts. Never
put a card inside a card.

## Color

Light mode is the viewing booth: a neutral warm-grey ground (`#ECEBE7`), paper
surfaces a step lighter, near-black ink. Dark mode is the same desk with the
lights down: a warm black ground with covers still shown on paper.

Three colours carry meaning and nothing else uses them:

- **Ink** (`--color-foreground`): structure, selection, anything already decided.
- **Blue pencil** (`--color-primary`, `--studio-pencil`): the operator's own
  words and what is waiting for them: feedback, the composer's target, the
  "awaiting review" state, links.
- **Stamp red** (`--color-accent`, `--studio-stamp`): the operator's decisions
  and what needs action: the preferred-cover seal, the completion stamp,
  feedback that is open.

Success, warning and danger keep their usual roles for system outcomes and are
always paired with a word. Do not add gradients, glows, tinted panels or a
second accent. A cover's own palette may appear only as small swatches beside
that cover.

## Typography

Two bundled families, both under the SIL Open Font License and both already in
the project's font registry:

- **Literata** (`--font-book`) for book titles, the page title, feedback text
  and large numbers. It is a typeface drawn for reading books on screens, and
  it is used here because the subject is books, not as a general editorial
  flourish. Use its optical-size axis at display sizes.
- **Archivo** (`--font-sans`) for everything else: labels, controls, lists.
  Small uppercase labels use its narrower width (88%).

Mechanical facts about an exact edition (version, short hash, date, page
count) are set as a **slug line**: small monospace capitals separated by
slashes, the way a printer's slug identifies a sheet. Body text is 15px, and
16px or more wherever the operator reads or writes sentences. Letter spacing
is zero except on the small uppercase labels and the slug.

## Components

Controls should be predictable, stable, and optimized for repeated work. Use icon buttons for familiar tool actions, segmented controls for modes, toggles or checkboxes for binary settings, sliders or inputs for numeric values, menus for option sets, tabs for sibling views, and command bars for high-frequency workflow actions.

Example primitives (illustrative, not a feature checklist — include whatever your scenario actually needs, styled to match these patterns):

- **Shells:** desktop sidebars, collapsible panes, resizable inspectors, bottom mobile navigation, route-level mobile panels.
- **Dialogs:** compact modal on desktop; bottom sheet or full-screen panel on mobile when content is more than a short confirmation.
- **Lists and tables:** dense rows, sticky headers when useful, clear selected state, empty/loading/error states, and bulk action affordances.
- **Status:** semantic chips, health indicators, badges, progress bars, and validation summaries with both text and color.
- **Code and files:** monospace text, stable line height, visible focus, preserved whitespace, horizontal scroll affordances, and clear added/modified/deleted states.
- **Actions:** primary action near the active work surface; destructive actions separated, confirmed, and visually distinct.

Text must not overflow or overlap at mobile or desktop sizes. Fixed-format controls such as boards, tiles, counters, toolbars, nav items, and badges need stable dimensions or responsive constraints so dynamic content cannot shift the surrounding layout.

## Responsiveness

Design mobile first, then expand to tablet and desktop. Mobile should provide complete capability, not a read-only fallback. If a workflow is important on desktop, define the mobile equivalent deliberately.

Breakpoints should be treated as behavior changes, not only width changes. Common transformations:

- Desktop sidebar -> mobile full-width drawer.
- Desktop modal -> mobile bottom sheet or full-screen panel.
- Desktop header/sidebar route navigation -> mobile bottom navigation where appropriate.
- Desktop split panes -> mobile stepwise panels or tabs with preserved context.
- Desktop hover affordance -> mobile visible affordance or long-press-safe alternative.

Use safe-area padding for mobile bottom and top chrome. Primary touch targets should be at least 44px. Avoid hiding essential actions behind hover-only UI.

## Customization

Every generated scenario should be able to support light, dark, and system mode unless the product explicitly documents a different reason. Font size scaling, reduced motion, and RTL layout should be planned from the start. For mobile-heavy workflows with frequent bottom actions, support optional left-handed and right-handed action placement when feasible.

Build a full settings/preferences surface covering everything your scenario actually needs — theme, font scale, locale, accessibility preferences, account or workspace controls, notification toggles, and scenario-specific options. Do not treat any specific subset of preferences mentioned elsewhere in this document as the complete set; those are illustrative. Style and behavior of the settings surface are governed by this design; *which* settings exist is governed by your scenario's users.

Customization should be implemented through tokens and stateful preferences, not one-off component rewrites. Local product themes may extend this design, but they should keep semantic color roles, focus behavior, responsive transformations, and accessibility guarantees intact.

## Workflow Ergonomics

Design from the user's flow, not from component inventory. For each major screen, identify the primary repeated action, the highest-risk action, the most common comparison, and the first thing a new user needs to understand.

Experienced users should be able to move quickly with short pointer travel, predictable keyboard focus, visible shortcuts where appropriate, persisted panel sizes, remembered filters, and stable navigation state. New users should see enough structure, labels, and progressive disclosure to understand what is actionable without reading documentation.

## Feedback & State

Every user-triggered operation needs visible state. Loading, submitting, saving, syncing, refreshing, empty, partial, stale, success, validation-error, request-error, permission-denied, offline, and retry states are part of the design contract, not implementation polish.

Buttons that start asynchronous work should acknowledge the click immediately, show a busy state, prevent duplicate submission when duplicate work would be harmful, and restore a usable state when the operation finishes. Forms should preserve user input on failure, place field-level validation near the affected control, and show a form-level summary when the submit action fails. Lists, tables, panels, and dashboards should have purposeful loading, empty, partial, and error states instead of blank space.

Use inline feedback near the action when the user needs to continue working in context. Use toasts only for transient confirmation or background results. Use alert panels for failures that need reading, retry, or escalation. Error messages should explain what happened, what is still safe, and the next available action without exposing stack traces, secrets, raw tokens, or irrelevant internals.

## UX-State Contract

Every major surface declares the lifecycle states that users can encounter:
`idle`, `pending`, `success`, `loading`, `saving`, `syncing`, `refreshing`,
`empty`, `partial`, `stale`, `validation-error`, `request-error`, `retrying`,
`permission-denied`, and `offline`. A scenario may add a more specific state,
but it must keep the generic state legible and actionable. The state must be
represented in the accessibility tree with a role, name, status, or alert that
explains what changed and what the user can do next.

Experience-manager's state coverage check uses this section as the contract
source. Pages that do not encounter a state may omit it with a documented
reason in their experience spec; a blank or silent state is never an omission
reason.

## Baseline Capture Matrix

The default machine-evidence run uses a bounded covering set of at most 12
captures per active surface. It includes every declared viewport, light and
dark desktop coverage, English and Arabic direction coverage, both motion
preferences, and rest/hover/focus-visible/pressed interaction states. The
matrix is a covering set rather than a Cartesian product so capture cost stays
predictable; a claim scoped to an additional axis opts into the smallest
targets needed for that claim.

## Request Lifecycle

For every network call, long-running local task, file operation, generation step, or resource mutation, design the lifecycle deliberately: idle, pending, success, failure, retrying, and disabled/unavailable. Slow operations should show progress, skeletons, spinners, streaming output, or queued status appropriate to the surface. If exact progress is unknown, show an indeterminate but visible pending state with stable layout.

Optimistic updates are allowed only when rollback is clear. If an optimistic change fails, restore the previous state or mark the item as unsynced with a retry action. Background sync should expose freshness, last-updated time, stale data, and reconnection status when the result affects decisions.

## Accessibility

Interactive controls need visible focus states, disabled states, hover/active states where supported, and readable contrast in both light and dark modes. Do not rely on color alone to communicate status. Keep target sizes usable for mouse, keyboard, touch, and remote/TV-like pointer input when relevant.

Respect reduced-motion preferences. Animations should clarify spatial change, such as drawers and sheets entering from their origin, and should never block task completion. Scrollbars and overflow regions must be discoverable on pointer-based devices.

## Do's and Don'ts

### Do

- Start UI work by reading this file and mapping the main user flows.
- Prefer compact operational surfaces over decorative composition.
- Support light, dark, and system mode from the beginning.
- Use responsive behavior changes for sidebars, dialogs, navigation, and split panes.
- Use semantic status colors consistently and pair them with text or icons.
- Preserve user preferences for theme, font scale, panel sizing, filters, and active views when useful.
- Design loading, empty, partial, success, validation-error, request-error, and retry states for every asynchronous workflow.
- Preserve user input and provide a clear next step when a form submission or mutation fails.

### Don't

- Create a marketing-style landing page as the first screen of a scenario application.
- Make mobile a cramped version of desktop.
- Hide important mobile actions behind hover-only affordances.
- Use decorative gradients, orbs, or background effects as the default visual identity.
- Let component libraries or adapter assets become a separate source of design truth.
- Introduce a new product theme without updating the scenario's root `DESIGN.md`.
- Leave users without visible feedback after they submit, save, generate, refresh, or delete something.
- Use silent failure, blank panels, disabled controls without explanation, or toasts as the only record of a blocking error.

## Proof Desk expression

These devices are the product's signature. Each one does a job; none is
decoration, and none may be used for anything else.

| Device | Where | What it means |
|---|---|---|
| Crop marks | Eight hairlines just outside the corners of a cover | This is the preferred cover. It replaces a coloured selection ring. |
| Seal | A registration-style stamp on a cover or a book | The operator decided: preferred (star) or complete (check). |
| Slug line | Above a title, in feedback entries, on the ledger | The exact edition or record these facts belong to. |
| Scorecard | One patch per aspect with something to say, at the top of the thread | The newest rating for the aspect (the operator's outranks an AI's; an AI's carries the robot mark), and whether it has open feedback or a flag from another book. |
| Earlier score | A notch on a rating slider and a line under it ("v0.3 was 4") | What the nearest earlier version of the same kind of book scored on that aspect. An unset slider rests there and still sends nothing until it is moved. |
| Mark | A blue box or pin on a page, and its picture above the text box or in a message | The exact spot a piece of feedback points at. |
| Blue rule | A two-pixel blue edge on feedback and notices | The operator wrote this, or it is waiting for them. |
| Cover as object | Hard edge, small corner radius on the fore-edge only, grounded shadow | A cover or spread is a printed thing under even light, never a rounded thumbnail. |

Review state is one dot and a word. Do not turn every status into a pill.

### Motion

Motion comes from authored Rive scenes where it shows a physical event, and
from the token durations everywhere else.

- **Stage scenes** (class `stage`): the bookshelf. Books are drawn as objects
  on boards; when the arrangement changes each book lifts, travels on an arc,
  grows slightly mid-air with a wider shadow and settles without bouncing.
- **Micro scenes** (class `micro`): the seal's press.

Every scene has a complete non-Rive equivalent drawn from the same layout
data, used for reduced motion, forced colours, a failed load, and for micro
scenes whenever the export still carries the Rive splash screen (see
`ui/motion/README.md`). The DOM always owns text, links, focus and semantics;
a scene never decides anything.

Interface transitions stay under 300 ms on an ease-out, never scale from
zero, and do not run on hover for touch input. Nothing loops at rest.

### Stop using

Blue selection rings on covers, rounded-corner cover thumbnails, a badge per
status, cards wrapping page sections, a coloured header band, decorative book
or quill icons, gradients behind covers, and any second accent colour.
