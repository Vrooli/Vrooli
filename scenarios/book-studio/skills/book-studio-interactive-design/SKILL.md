---
name: "book-studio-interactive-design"
description: "Build web-first interactive books and lessons from structured lesson JSON and shared interactive styles, with direct answer routing, bounded feedback, accessible self-contained HTML and a clean print PDF/EPUB derived from the same source."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["book", "interactive", "lesson", "workbook", "reader", "html", "print", "accessibility"]
  icon: "book-open"
  status: "active"
  revision: 3
  createdAt: "2026-12-15T00:00:00Z"
  updatedAt: "2026-12-21T00:00:00Z"
  requires:
    scenarios: ["book-studio"]
    commands:
      - "node packages/asset-generation/bin/generation.mjs interactive list --json"
      - "node packages/asset-generation/bin/generation.mjs routes choose --role book-interactive"
      - "node packages/book-interiors/bin/rules.mjs templates get interactive-lesson --json"
      - "cd scenarios/book-studio && PYTHONPATH=api/src python3 -m book_studio.interactive_builder <config.json>"
  origin:
    kind: "authored"
---
## Practice focus: Interactive and web-first books / workbooks

Start web-first when the book is educational or reader-active (choices, writing practice, worked keys, a simulator or rich diagrams), and derive the print companion from the same source. Operator direction: 2026-12-13 (*English practice · Running late*) preferred the distinctive option B design, demanded a proper introduction/format, repeatable creation for lower-powered agents and **two deliberate versions per round**; 2026-12-15 asked to go much further: remove duplicate cover/header "slop", stop copying web pages to print, and build a **proper curriculum** — lessons that explain patterns, practice quizzes/writing tasks with **answers in a separate answer key**, and a print companion designed as a workbook.

The capability is shared data, not a one-off HTML file:

- Route/strategy: `packages/asset-generation/routes.json` (`interactive-web-book`, `browser-print-pdf`, default role `book-interactive` with 2 distinct variants and HTML+PDF+EPUB deliverables).
- Styles: `packages/asset-generation/styles/interactive.json` (`cafe-roleplay-lesson` for conversation/role-play practice, `workbook-staged-writer` for independent writing/training workbooks, `field-guide-reader` for long-form chapters with a sticky contents rail and simulator). Workbook/café print companions use 8.5 × 11 in workbook trim so writing lines and answer keys fit.
- Template/checks: `packages/book-interiors/templates/interactive-lesson.json` + applicable critic checks (offline/no-eval, direct answer route, practice/answer-key separation, writing space/retention, phone fit, print companion, accessibility).
- Engine: `scenarios/book-studio/api/src/book_studio/engine/interactive_book.py` renders staged or chaptered self-contained HTML, its print PDF from Chromium/print CSS, a companion EPUB, structural audit and Playwright checks at 320/390/430/1024 px. Staged lesson kinds: `cover`, `intro`, `rule` (explanation + examples + pattern), `quiz` (questions with options, **no inline answers**), `task`/`write`/`role` (writing prompt, no inline model), and `keys` (model answers, explanations, return links). A quiz question `qid` must have a key item `key-{qid}`; a task page `id` must have a key item `key-{id}` or an item with `source` matching the page id.
- Builder/store: `scenarios/book-studio/api/src/book_studio/interactive_builder.py` retains HTML/PDF/EPUB + audit/previews as immutable editions in the Book Studio store and refreshes the catalog.

### Prove the lesson survives the change of medium

Start with a consequential choice. For example, show two nearly identical print orders with different deadlines. Let the learner see why a vague handoff fails, model a precise request, then change the setting for independent practice. Cover the illustration during review. If no teaching clue disappears, redesign its role. Supply that clue in accessible text as well.

Keep the editable lesson, figures and stable task IDs together. Follow one unfamiliar task from the opening through explanation, independent response, key and return in the retained HTML and printed workbook. Record both routes by ID and page. A learner with only paper must have the clues, response space and cross-references. Offer the offline lesson alongside the book.

For a route experiment, hold the brief, art budget, writer and assessment task fixed. Compare a print-led unit to one designed interactively first and exported. Blind the print comparison, then test the companion separately. Report transfer errors, lost visual clues and repair time. Clear Notes and Say It Clearly are different courses, so a preference between them cannot isolate a route effect.

### Art direction and movement

Apply [workbook composition](../book-studio-book-design/SKILL.md#workbook-composition) to each direction. Honor a preference for stillness, subtle transitions or expressive animation. When the brief leaves movement open, choose by what the reader is doing. A poster or writing exercise usually works best still. A short transition can keep a reader oriented between steps. A diagram might teach through a dramatic, reader-controlled replay of how a process unfolds.

Keep the prompt, writing surface and focus stable as the reader works. Try the lesson with reduced motion and inspect the print companion. Show essential changes as labelled stages wherever animation is unavailable.

### Workflow

1. Query the live defaults before designing:
   ```bash
   node packages/asset-generation/bin/generation.mjs routes choose --role book-interactive
   node packages/asset-generation/bin/generation.mjs interactive list --json
   node packages/book-interiors/bin/rules.mjs templates get interactive-lesson --json
   node packages/book-interiors/bin/rules.mjs checks list --applies interactive-lesson
   ```
2. Write structured lesson JSON (`schema: book-studio/interactive-lesson/v1`) rather than raw HTML:
   - staged: unique page ids, a clean `cover` (title, subtitle, art, author — no duplicate kicker/tag lines), an `intro` that explains the goal and the workbook's Part 1/Part 2/Part 3 structure, `rule` lessons with `eyebrow`, `lead`, `body`, `pattern` and `examples`, `quiz` pages with a `questions` array (`id`, `prompt`, `options`, `correct`, `answer`, `why`), `task`/`write` pages with `write: {label, lines}` and `answer`/`why`, and a `keys` page whose `items` carry `id: "key-<qid or page id>"`, `source`, `label`, model `answer` and `why`.
   - **Answer separation is structural:** question/task pages must not contain `correct` feedback, `why` copy or model answers. Each quiz question links directly to its `key-{qid}` item in the keys page; each task links to `key-{page id}`. On screen, choosing an option records it in a live status region and tells the reader to compare with the answer key; on print, options show as A/B/C lines and the answer key is a separate section at the back.
   - chapters: unique chapter ids, optional mast art/reading map, body blocks, original inline diagrams, exercises with direct worked-key ids and return links, optional `rule30` simulator.
   - Keep text as data (escaped) and only put authored markup in explicit `body_html`/figure/art fields. Validate before building; the builder fails closed on audit/browser/print problems.
3. Choose the layout/style by the reader's job (not one chassis): staged conversation/role-play practice, staged writer's workbook, or chapters field guide. Default to **two variants** (sequence and/or style) so the operator can compare; keep cover first and keys after all practice in every order. Compare meaningful variants (for example lesson-first vs practice-first, or interleaved vs lessons-then-practice), not cosmetic tweaks.
4. Point config at the lesson and one or more variants, then build:
   ```json
   {
     "book_key": "say-it-clearly-at-work", "title": "Say It Clearly at Work",
     "version": "0.9.0", "store_version": "0.9.0-interactive",
     "template_id": "interactive-lesson", "lesson": "lesson.json",
     "variants": [
       {"slug": "call-first", "style": "cafe-roleplay-lesson", "label": "Call first"},
       {"slug": "rule-first", "style": "cafe-roleplay-lesson", "label": "Rule first"}
     ]
   }
   ```
   ```bash
   cd scenarios/book-studio
   PYTHONPATH=api/src python3 -m book_studio.interactive_builder <config.json>
   ```
5. Inspect the emitted phone/keys/print previews and open the playable HTML. The builder fails closed if structural audit or Playwright checks fail; fix the lesson data, renderer or style, never the exported HTML/PDF.
6. Record exact edition ids/versions and give the operator the review page or linked playable files. Keep research/earlier artifacts as provenance only; retained editions live in the Book Studio store and catalog.

### Non-negotiable checks

- **Self-contained offline**: inline CSS/JS/SVG/raster art; no remote fonts, scripts, images, analytics, fetch or XMLHttpRequest.
- **No eval / inline handlers**: works under Web Console's no-eval preview CSP (`script-src 'unsafe-inline' 'self'`); use `addEventListener` and data attributes.
- **Direct answer routing**: every quiz question/task links to its answer-key item and the key returns to the task; contents/info includes the key page. This fixes the recorded *Say It Clearly at Work* v0.2.5 navigation failure.
- **Practice/answer-key separation**: quiz and task pages contain no inline `data-correct`, no `why` and no model answer; choices are recorded neutrally in a `role=status` live region; the keys page holds answers and explanations at the back. Legacy immediate-choice scenes remain supported for older lessons but new workbooks use the separated model.
- **Writing space**: labelled textarea on screen, retained while navigating the open tab, and ruled lines sized for the hand in print; page footers reference the answer-key page.
- **Print companion designed as print**: 8.5 × 11 workbook trim for staged workbook styles; each staged page is exactly one PDF page with no footer overlap; quiz pages stay compact, answer keys use a readable two-column layout at the back, writing lines remain visible, cover/print chrome is clean and screen controls are hidden. Do not simply print the phone layout.
- **Phone and print parity**: no horizontal overflow at 320/390/430/1024 px; focus moves to the new page heading; clean cover with no duplicated series/tagline rows.
- **Accessibility**: accessible SVG labels/titles (or decorative `aria-hidden`), visible focus for interactive controls, reduced-motion CSS, live HTML for all essential words.
- **No demo labels or meta slop in the artifact**: no repeated series/kicker rows on covers, no time-stamped role arrows invented as decoration, no "demo" labels over art; put limitations in the manifest/review notes.

### Anti-patterns

| Anti-pattern | Why it fails | Better |
|---|---|---|
| One-off HTML written directly per book | Not repeatable with lower-powered agents; design and checks drift | Structured lesson JSON + style id + shared engine; variants are data |
| Starting with print and bolting on a web page | Hard to judge interaction and phone design; double authoring | Start web-first from lesson JSON; derive print PDF/EPUB from the same source and print CSS |
| Jumping straight into exercises | Operator: a book needs an introduction and proper format | `cover` → `intro` with goal/how-to and part structure → lessons → practice → keys |
| Showing answers immediately on the question page | Operator: a proper workbook has quizzes whose answers are elsewhere | `quiz` questions record choices neutrally and link to `key-{qid}` items in a separate Part 3 answer key |
| Printing the phone layout unchanged | Operator: web editions must not merely be copied for print | Print CSS + 8.5 × 11 workbook trim; separate compact quiz pages, ruled writing pages and a two-column answer-key section |
| Duplicating series/kicker/taglines at the top of every page | Operator called the repeated first rows "slop" | One clean book title/running head; cover shows title, subtitle, art and author only |
| Asking readers to scroll/search for answers | Recorded navigation score 1/2 on Say It Clearly at Work | Direct task-to-key links, return links, contents includes keys |
| Using eval, remote fonts or a server to ship the lesson | Breaks offline use and Web Console preview CSP | Inline everything; event listeners; local files only |
| Treating exported PDF/HTML as the source | Defects return on the next book | Fix lesson JSON, style, renderer or check and rebuild the edition |
| Only one variant | Operator cannot compare directions or sequencing | Default two deliberate variants; bind feedback to exact edition ids |

### References

- `packages/asset-generation/styles/interactive.json` and `catalog/interactive.json`
- `packages/book-interiors/templates/interactive-lesson.json` and its generated reference in `skills/book-studio-book-design/references/types/interactive-lesson.md`
- `scenarios/book-studio/api/src/book_studio/engine/proofs/say-it-clearly-interactive/` (config, lesson JSON, art)
- `~/.vrooli/research/topics/niche-book-production/knowledge/INTERACTIVE-BOOK-STRATEGY.md`
