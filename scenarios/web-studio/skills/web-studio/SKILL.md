---
name: web-studio
description: Propose new features and redesigns in the actual product UI. Capture the current experience first, then register, preview and review exact Web Studio versions. Also supports standalone work and operator decisions.
license: CC-BY-4.0
metadata:
  kind: skill
  schemaVersion: 1
  status: active
  tags: [design, ux, review, decisions]
---
# Use Web Studio for exact-version design work

Web Studio is the owner of design works, exact versions, capture evidence, findings, feedback, operator decision records and the entry templates. Production sites/catalogs stay with their scenarios; notification delivery stays with Notification Hub; UX decision presentation follows the `present-ux-decisions` skill (Prompt Manager skill store) and the `ux-decision` template.

## Start with the product people use

For any change inside an existing product, **including a new feature**, read
`design-proposal` before choosing a template. Read the brief and parent feedback,
then capture the current route and the states the change touches. Where does the
same kind of action already live? Start with that component and its existing
interaction. A new row, panel or persistent control needs a reason. Keep temporary
choices out of the normal path.

Render the real screen with safe fixture data and change only the affected parts.
Prefer the product’s own components, styles, fonts and assets. For any language
or framework, an isolated build, native preview or editable browser capture can
supply that context. If only screenshots are available, preserve untouched areas
and label reconstructed interactions. If access is missing, identify what is
missing and label the proposal approximate. Never claim a verified match without
a baseline. A standalone design can use any stack.

Compare before and after at matching viewport, theme, content and state. Check
unchanged regions for drift in spacing, typography, wrapping and control size.
Try the ordinary task without using the feature. Show the changed flow in its
real surroundings. Keep review controls outside the proposed product. State what
was rendered, simulated, intentionally redesigned or left unverified.

Record the capture so the Inputs tab can prove what was captured and obeyed:

```bash
web-studio inputs compose "$folder" presentation --brief brief.md --grounding proposal.json
```

Self-assess with `tools/assessment` before a human looks; the maker never scores its own
work. A finding about *how* the work was made routes to the owner in
`tools/assessment/owners.json`, not back onto the page.

## Start from a saved creative brief

When the operator supplies a request, read `web-studio briefs get <id> --json`.
Find requests with `web-studio briefs list --work <work-id>`. The work already exists.
Keep its ID and exact parent, use a fresh output label and follow the
[saved request workflow](../../cli/requests.md). Pass `--request <id>` in place
of `--brief` and `--from` in the examples below. Read the resulting prompt and
parent feedback before designing. Preserve the request when composing again
with evidence. A request to propose a design leaves implementation and approval
to separate decisions.

Use each selected reference only for the named qualities. Replay custom Fieldwork
settings as well as the seed. Never transfer its sample task to a real commission.
Leave unselected decisions open. When a proposed direction changes shared visuals,
identify the other affected surfaces, what should stay local and what should move
to shared components. On implementation, inspect those surfaces together at
desktop and phone widths within the approved scope.

## Research before designing

Use the research policy from `inputs compose` before the first design pass. Online is
the default unless the brief restricts access. For a sensitive brief search only with
public, generic task language. Look for excellent working examples and first-party
tool documentation that can change the approach. Compare against local capabilities,
including techniques outside the existing catalog. Try a small example. Record the
source, observation date, effect and limits in the appropriate owner. Improve the
reference, option, tool guidance or regression check when supported. Preserve
uncertain leads as candidates and keep approved defaults until independent comparisons
support promotion. Then create the work. A research instruction is never a research receipt.

Pass a record of what was consulted via `--references FILE`. Use `--research local` or
`--research off` as directed. See [design inputs](../../design-inputs/README.md) for
extending the decision catalog and supplying `--decisions FILE`.

For a flagship page or a set of landing pages, compose with `--ambition showpiece --research online`
and the `campaign` medium. Capture opens the linked pages too, so give every page a link from the entry.

## Decide what deserves to move

Default to agent judgment per moment. Honor an explicit motion direction independently
from visual identity. Keep posters and sustained reading strong at rest. For tools,
make frequent results immediate and local. For exploration, consider transitions that
preserve position, user-controlled timing, and a distinctive reveal. Test a still
alternative. Name the purpose, trigger, easing, duration and cancellation behavior.
An unrelated state update must not replay a scene. Check rapid reversal, focus retention,
touch without dragging, reduced motion enabled mid-action and a complete static result.
Record observed gaps separately from preferences. See the motion references and policy
in [design inputs](../../design-inputs/README.md).

Before reusing local examples, distinguish a required convention from an existing defect.
Record what to preserve, what can change and what must improve. Use strong external
peers where allowed. A prior operator-approved result is evidence for that brief only.

## Compose the creative decisions

Identify the product type and the tasks that must survive. Select the relevant capabilities
for that work, such as interaction design, typography, illustration, data display, writing,
motion and testing. Give each a specific method and source. Use the target kit and capture
for inherited values. When a new direction is allowed, consult individual records in
`templates/design/aesthetics/` and the relevant design-intelligence lists. A collection
name cannot identify a treatment.

In the direction file passed to `inputs compose`, record each material decision, its scope,
the resolved value, why it fits, the consulted skill or source ID, and who chose it.
Distinguish inherited values, operator pins, authored choices, compatible substitutions
and seeded draws. For draws preserve the sampler version, seed, ordered eligible options
and exclusions. Keep pins and required behavior stable. Record new ideas outside the
catalog explicitly. Leave missing historical decisions unknown.

Show how choices affect a working design. Compare different approaches first, then hold
other decisions fixed to test one suspected improvement. Link feedback to the smallest
supported scope and check related work before changing shared defaults. See the
`design-room` and `collection` versions of `how-web-studio-improves` for an interactive
example. The example's local controls do not submit generation jobs.

## Start or continue one design

Run `web-studio works list --all --json` first. Match the target scenario and the user journey across projects, including archived work. A new title, visual direction, author or round of feedback on the same proposal belongs in its version history. Related routes and alternatives stay together. Separate independent commissions such as a storefront and an account billing study.

For delegated work, the coordinator assigns the existing work ID, parent label and fresh output label before design starts. One owner syncs the integrated result. After sync, verify the new version's parent, open it and its predecessor, and compare the active work IDs with the original list. An extra work for the same proposal is a delivery defect. Preserve the originals and review records when reconciling duplicates.

Read published metadata with `web-studio work show <work-id> --json` and snapshot files with `web-studio versions source <work-id> <label> [file]`. Omitting `file` streams that version's entry page.

1. Continue with `web-studio works resume <work-id> --json`. Inspect the published parent and the returned folder for unsynced edits. In work.json set `workId`, a fresh `label` and the exact parent in `revises` before sync, even when preparing a separate source folder. Only for a new commission, choose a template with `web-studio templates` and run `web-studio init "Planner redesign" --project Planner --target personal-planner --template review-shell --json`. Use the returned path as `$folder` and folder ID as `$id`.
2. For an existing target, inspect its current design with `design-proposal`. Respect the requested degree of change. Default to continuity. For a new product record audience, constraints and references. For a revision read `web-studio brief <work> <parent>`, add `--from <work>--<parent>` below and set `revises` in work.json to that parent. Leave independent alternatives unlinked.
3. Assemble the brief before designing. Use the actual label (init defaults to presentation). Put private source notes outside preview assets. Only include text appropriate for studio reviewers. The command prints the prompt to use and saves it under .studio/inputs. Include the actual skills used, design direction and evidence, with optional --kit and --references files.

```sh
web-studio inputs compose "$folder" presentation --brief brief.md --grounding proposal.json --direction direction.md --skills design-proposal,creative-pairs --agent Codex
```

4. Read [Folio](../../docs/folio.md) for attribution. Consult `web-studio evidence list --context work` for task evidence and match exact revisions in `scenarios/web-studio/ui/dist/library/catalog.json`. Record the resources actually used with `web-studio inputs confirm "$folder" presentation --uses uses.json --model "$model" --execution "$run_id"` after designing and before sync. Supply the actual generating model (provider and exact model ID) and execution ID when known. Omit unavailable flags. Never infer a model from the agent name. Use `web-studio quality --json` → `generators` to compare analogous reviewed versions before the next design. Inspect the linked feedback and vary one choice at a time. Include skills, tools, specimen IDs, combinations and reasons. Plans and general verdicts cannot confirm use. Submit only observed AI assessments with a note identifying the critic and task. Leave operator ratings untouched.

5. Edit index.html, the page the card opens. It can present options or run the design itself. Link self-contained versions/<label>/index.html folders or map `versions` from labels to paths in work.json. Compose inputs for each independently generated label. Use `web-studio works sync "$id" --dry-run --json`, then `web-studio works sync "$id"` or `--watch`. Capture the presentation and reviewable HTML options. Repeat sync amends changed named snapshots until human feedback, decisions or reviewed findings freeze them. Publish the next revision under a fresh label. Unlabeled single entries auto-number.
6. Check `web-studio brief <work> <label>` and `web-studio quality`. Reproduce recurring issues across the linked examples. Correct the responsible page, skill or template and recheck a new build. Only an observed pass closes an inherited check automatically. Review manual findings separately. Never invent an operator verdict or backfill an unknown generation prompt.

See [managed folders](../../docs/managed-folders.md) and [revision feedback](../../docs/REVISION-FEEDBACK.md).

- **Templates set up the entry page for you.** `init` picks a starting entry page with `--template`; these cover the common ways a design/redesign is presented:
  - `presentation` (default) — a page of option cards; the entry point is what the work card shows.
  - `review-shell` — a full HTML shell with a **top bar** (preview state controls), a **sidebar** ("what changed") and a **stage**, for a design with contextual states such as morning and evening.
  - `before-after` — one change as "today" vs "the proposal" with a draggable wipe slider.
  - `gallery` — one component/system across many states/variants side by side.
  - `ux-decision` — a decision ledger: a sticky summary rail beside a scrolling evidence column (today vs proposal, then one row per option).
  - `option-compare` — two or three finished directions compared against the criteria the choice rests on.
  - `section-review` — one card per section, each answered approve / change / drop with an optional note (the Hub `section_review` form).
  - **The template is the quality floor.** Every entry template shares one house design language (the `studio-base` block: Inter, the blue/cyan operational palette, 8px radii, light and dark). Match or exceed its craft; a template that looks like a wireframe under-sells the work.
  Keep the top bar to one horizontally scrollable row. Omit titles, round labels, version lists and links to pages reachable in the product. Studio already shows the title and versions. When learning from the historical planner shells, use the current template for controls.

  Use one HTML file for a live proposal. Keep product navigation and actions inside `data-ws-region="stage"`. Mark only review controls as `data-ws-region="topbar"` and commentary as `data-ws-region="sidebar"`. Studio detects these attributes on sync. Studio mirrors the top bar above the preview and the sidebar in **Guide**. It forwards clicks and form changes to the live document. Keep custom gestures, canvas and shadow DOM in the stage.
- Preserve the template’s `html[data-ws-docked]` rules to hide both review regions and expand the stage, including during feedback. Style the narrow rail with `html[data-ws-mirror]` and optional `--ws-*` theme tokens. Verify standalone switching, rail switching, contextual notes and state retention across tabs. Leave plain proposals unmarked.


## Archive and delete

Most reviews end by *not* being worth pursuing further. Hide those without losing their record:

```bash
web-studio works archive <work-id>     # hidden from the default grid, sidebar, reviews and quality; record kept
web-studio works unarchive <work-id>
web-studio works delete <work-id> --yes # permanent: work, versions, captures and feedback are removed
web-studio works delete <work-id> --yes --keep-source  # keep the inbox folder (it will re-sync as a new work)
```

Prefer `archive`: it is reversible and keeps the evidence. `delete` is irreversible and is the only move that removes the record; by default it also removes the mapped inbox folder so the work does not silently reappear on the next `works sync` (pass `--keep-source` to keep it). In the UI, a work's page has **Archive** / **Delete**, and the Works page has an **Archived** filter.

## Entry point and thumbnails

```bash
web-studio works primary <work-id> <version-label>     # declare which version is the work's entry/card visual
web-studio work open <path> --capture                   # snapshot, then capture immediately (thumbnail + measured evidence)
web-studio versions add <work-id> <path> --capture
```

Named sync pins the presentation. Without a declared entry Web Studio falls back to semantic order. Capturing is optional and heavier (it runs the browser adapter), so capture deliberately rather than on every version.

## Ratings

Ratings live inside the review surface, not on a separate page. In a version's **Feedback** (or **Decision**) tab the
single composer takes optional ratings per aspect — clarity, art, motion, craft, conversion — and **only the sliders you
move are attached**; untouched ratings are never sent. The version's Feedback thread renders them back as chips. There
is no longer a standalone `/ratings.html`; the earlier page pointed at this same ledger but was never built, so the nav
linked to a 404. Read the numbers programmatically instead:

- The assembled per-version payload (self-assessed number, prior-version notch, AI marks, operator rating, open findings)
  is produced by `tools/design-proposal/review_payload.py` and available through
  `web-studio review-payload <work-folder> [--work <deliverable-id>] --json` (confined to the runtime home, the repo, or `WEB_STUDIO_LEDGER_ROOTS`).
- The ledger owns the data and the engine owns the number; Web Studio only draws them.

## Workflow

1. **Register work or version**
   ```bash
   web-studio work open <folder|image> --title "<work>" --project "<project>" --entry <file> --label v1
   web-studio versions add <work> <path> --entry <file> --label v2 --notes "what changed"
   web-studio versions upload <work> <archive.zip|page.html|image> --entry <file> --label v2 --notes "what changed"
   ```
   The folder/file is snapshotted under the scenario data root and hashed. Do not rely on a mutable source path for review.
2. **Capture exact-version evidence**
   ```bash
   web-studio capture <work> <label>
   web-studio metrics <work>
   ```
   Capture measures real browser values (LCP, FCP, CLS, long tasks, payload bytes, overflow, tap targets, placeholder copy, reduced-motion branch, asset failures, document/heading/alt/control-name checks, screenshots). The adapter chain exposes capability in `/api/v1/overview`: Lighthouse CLI adds real desktop/mobile category scores when installed (otherwise explicitly unavailable); Device Control adds native execution/artifact evidence over its private owner socket (otherwise reports why); Playwright remains the measured baseline. Never replace missing evidence with invented numbers.
3. **Review — unified Reviews desk (`#/reviews`)**
   - Review queue and Decisions are one stream (All / Needs answer / In review / Decided). Select a review for live preview, ask/recommendation/options or passive-review evidence; answer a decision inline or through the Hub page modal.
   - Decision versions open in the same version workspace with only **Input** and **Decision** tabs and no capture; the Decision tab is the same review thread + composer with a pinned ask card and answer choices alongside notes, ratings, annotations and attachments. Delivery/provenance is collapsed; Hub handoff is optional.
   - Image versions use **Input / Feedback** (findings in a collapsible disclosure, no browser capture); full HTML reviews keep **Input / Results / Feedback**.
   - CLI reference: `web-studio decisions ...` remains the ask/delivery/sync interface (aliases over the same exact-version record).

   - `web-studio findings add|list|resolve <work> <label> ...`
   - UI version workspace has three tabs: **Input** (provenance), **Results** (measured evidence + findings with progressive disclosure), **Feedback** (chat-style thread over the live preview). Draw directly on the preview with pointer/pin/pen/box/arrow tools; annotations become numbered entries. The single bottom composer accepts notes, drawings, files, optional verdict and optional ratings; verdict can be unselected and untouched ratings are not attached.
   - `web-studio feedback record <work> <label> --verdict Promising --notes "..."` posts an append-only feedback entry (`POST /api/v1/versions/{id}/feedback/entries`).
   - `web-studio compare <work> --base v1 --compare v2` or the Compare UI.
4. **Record inputs**
   The import trace is recorded automatically from the real manifest. For generated versions, record the assembled context with `web-studio inputs record <work> <label> --file trace.json` so reviewers can see what the agent saw and where to fix inputs. Include top-level `skills: [{name, role}]` (or a `kind: "skills"` block with a `skills` list) to attribute the version to skills for the quality ledger.
5. **Decisions and answer sync**
   ```bash
   web-studio decisions request <work> <label> --template ux-redesign \
     --question "..." --recommendation "..." --rationale "..." --packet work/<id>/BRIEF.md --send --dry-run
   web-studio decisions send <id> --dry-run
   web-studio decisions sync <id>
   ```
   A dry run validates the packet without creating a decision or sending a message. A normal request now follows studio notification settings and may send automatically. Use `--record-only` for a local decision when delivery is unwanted or unauthorized. Reserve `--send` for explicit delivery. A decision binds exact versions and a compare baseline, composes an explainer + packet, and stores the Hub ask id when delivered. `decisions sync` reads the exact ask with `notification-hub conversations get --json`; an answered ask maps key/label to an option, stores note/summary, and writes verdict/status back to the version's feedback. Do not add push/expiry logic here; that is Notification Hub's job.
6. **Quality and improvement**
   `web-studio quality` reports findings and associations. Use `web-studio evidence list` for targeted ratings. A linked verdict describes the entire version.

## Rules
- One finding/feedback record belongs to one exact version; never merge versions.
- Image versions are noninteractive: browser capture does not apply; use image evidence, markups and decisions instead.
- Keep catalog/Stripe/production sites untouched; this scenario only manages design work records.
