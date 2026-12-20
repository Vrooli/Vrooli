---
name: web-studio
description: Register, preview, capture and review exact web/app design versions in Web Studio, and originate operator decisions through Notification Hub.
license: CC-BY-4.0
metadata:
  kind: skill
  schemaVersion: 1
  status: active
  tags: [design, ux, review, decisions]
---
# Use Web Studio for exact-version design work

Web Studio is the owner of design works, exact versions, capture evidence, findings, feedback and operator decision records. Production sites/catalogs stay with their scenarios; notification delivery stays with Notification Hub; UX decision presentation follows the experience-engineering `present-ux-decisions` contract.

## One work = one folder (start here)

A work is **one redesign**, not one page: the business-suite redesign, the personal-planner redesign, a single component study. It lives in **one managed folder** under the studio's works home. Don't hand-write API calls or guess the location — ask for the folder:

```bash
web-studio init "Personal Planner redesign" --project "Personal Planner" --target personal-planner
# -> created work folder <runtime-home>/data/vrooli/web-studio/works/personal-planner-redesign
```

`init` writes a `work.json` and an `index.html` presentation entry page. Then just drop your real files in that folder and sync:

```bash
# edit index.html and add your files (pages, components, screenshots) in the same folder
web-studio works sync        # snapshots each changed folder as a new exact version
web-studio works sync --watch
```

- **The entry point is the presentation page, not the artifact.** For a full interactive design, `index.html` is a page that presents the options and links out to them. For screenshots, components or mockups, put the comparison itself on that page. The `presentation` template `init` writes is the starting point; edit its cards.
- **Config is optional and small.** `work.json` may set as much or as little as you want — `title`, `project`, `target`, `artifact`, `scope`, `entry`, `label`, `notes`. Anything you omit is best-guessed: entry = `index.html`, else the first HTML, else the first image; project defaults to the first project.
- **A folder holds every version.** Re-sync after edits and the changed folder becomes the next exact version — never a `v1.1`. To fix a version nobody has reviewed yet, amend it in place instead of inventing a point release:
  ```bash
  web-studio versions update <work-id> <label> <path> --notes "fix: ..."
  ```
  Once a version has an operator verdict or a bound decision it is immutable evidence; add a new version instead.
- **Versions order by semantic version**, so `v4.1` sits above `v4`, and `v3.1` above `v3`. Name labels accordingly.
- **Templates set up the entry page for you.** `init` picks a starting entry page with `--template`; the four cover the common ways a design/redesign is presented:
  - `presentation` (default) — a page of option cards; the entry point is what the work card shows.
  - `review-shell` — a full HTML shell with a **top bar** (version/state switcher), a **sidebar** ("what changed") and a **stage**, for a design with several versions/states to switch between in one place.
  - `before-after` — one change as "today" vs "the proposal" with a draggable wipe slider.
  - `gallery` — one component/system across many states/variants side by side.
  The shell marks its layers with `data-ws-region="topbar|sidebar|stage"`; Web Studio renders your HTML exactly as written and only overrides colors/typography to fit its theme — it never re-implements your chrome, so no format is imposed.
- **Make your shell theme-adaptive (optional but recommended).** Drive every color and the font through the `--ws-*` custom properties (`--ws-bg`, `--ws-surface`, `--ws-surface-muted`, `--ws-line`, `--ws-ink`, `--ws-muted`, `--ws-accent`, `--ws-accent-soft`, `--ws-font`, `--ws-radius`). When a version's entry declares `data-ws-region`, Web Studio adds a **What changed** tab to the review rail and renders your marked layers there (the `sidebar`, plus `topbar`/`nav`), overriding only those tokens to match its theme. Hard-code your own palette instead if you want the shell to keep its exact look; the canvas preview always renders your HTML as-is.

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

The entry point defaults to the highest semantic version; `works primary` overrides it. Capturing is optional and heavier (it runs the browser adapter), so capture deliberately rather than on every version.

## Ground every proposal first (required)

The setup that produced proposals divorced from the target is retired. Before registering
a UX/app proposal or redesign, follow `design-proposal` (`prompt-manager skill read
design-proposal`) and its config (`templates/design/proposal/README.md`): **capture the
target's current state, reuse its real style, and keep RCL and device-control as knobs.**
A proposal with no capture grounding is incomplete, not merely low-scored. Record the
grounding so the Inputs tab can prove what was captured and obeyed:

```bash
web-studio inputs record <work> <label> --file proposal.json
```

Self-assess with `tools/assessment` before a human looks; the maker never scores its own
work. A finding about *how* the work was made routes to the owner in
`tools/assessment/owners.json`, not back onto the page.

## Ratings

Ratings live inside the review surface, not on a separate page. In a version's **Feedback** (or **Decision**) tab the
single composer takes optional ratings per aspect — clarity, art, motion, craft, conversion — and **only the sliders you
move are attached**; untouched ratings are never sent. The version's Feedback thread renders them back as chips. There
is no longer a standalone `/ratings.html`; the earlier page pointed at this same ledger but was never built, so the nav
linked to a 404. Read the numbers programmatically instead:

- The assembled per-version payload (self-assessed number, prior-version notch, AI marks, operator rating, open findings)
  is produced by `tools/design-proposal/review_payload.py` and served by
  `GET /api/v1/review-payload?folder=<path>` (confined to the runtime home, the repo, or `WEB_STUDIO_LEDGER_ROOTS`).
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
   web-studio decisions send <id>
   web-studio decisions sync <id>
   ```
   Always dry-run first. A decision binds exact versions and a compare baseline, composes an explainer + packet, and stores the Hub ask id when delivered. `decisions sync` reads the exact ask with `notification-hub conversations get --json`; an answered ask maps key/label to an option, stores note/summary, and writes verdict/status back to the version's feedback. Do not add push/expiry logic here; that is Notification Hub's job.
6. **Quality and improvement**
   `web-studio quality` derives skills only from exact-version findings and recorded input traces (`skills` entries or a skills block). Trust appears only after an operator verdict on an attributed version; open findings reduce trust by severity; the fix queue links each open finding back to its work/version.

## Rules
- One finding/feedback record belongs to one exact version; never merge versions.
- Image versions are noninteractive: browser capture does not apply; use image evidence, markups and decisions instead.
- Keep catalog/Stripe/production sites untouched; this scenario only manages design work records.
