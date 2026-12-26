# Book Studio

Build and review exact book editions with data-driven book types, covers, print profiles, composition checks, anchored notes, and reproducible proofs. Retained books live in the project edition store (`~/.vrooli/data/vrooli/book-studio/editions`), indexed by `catalog.json`; shared type guidance lives in `packages/book-interiors`.

This scenario was generated from the `python-uv-react-vite` template and packages
the standard full-stack Vrooli scenario shape:

- Go API with a Python edition repository worker (`api/`)
- React + TypeScript + Vite UI (`ui/`)
- CLI wrapper (`cli/`)
- Lifecycle + health wiring (`.vrooli/service.json`)
- Requirements registry, generated L0 experience contract, and progress log
  (`requirements/`, `experience/`, `docs/internal/PROGRESS.md`)

> **Start here:** open [`docs/START-HERE.md`](docs/START-HERE.md). It
> owns the first-session initialization protocol — charter, requirements,
> domain map, design language, placeholder replacement, and first real
> vertical slice. Run `make orient` for a machine-readable gate status.


## Project publishing defaults

`config/project.json` owns project-wide author/publisher defaults (`author: "Matt Halloran"`, publisher, copyright year, language). Cover bylines, title pages, colophons, interactive editions and EPUB `dc:creator` read it; a specific book source or cover spec may still override a field deliberately.

## Book types, templates, and library

Book Studio reads type templates and critic checks from `packages/book-interiors`, the shared repository data package. Add or edit a template there and run its generator; Book Studio presets, skill references, and checks consume the same data.

```bash
node packages/book-interiors/bin/rules.mjs templates list
node packages/book-interiors/bin/rules.mjs checks list --applies picture-book --severity blocker
node packages/book-interiors/bin/rules.mjs references generate --out scenarios/book-studio/skills/book-studio-book-design/references
cd scenarios/book-studio
PYTHONPATH=api/src/book_studio/engine python3 -m template_book api/src/book_studio/engine/source/template-picture-book-sample.json --html /tmp/sample.html
PYTHONPATH=api/src python3 -m book_studio.library --store-dir ~/.vrooli/data/vrooli/book-studio/editions catalog --output docs/library/catalog.json
```

See [`docs/guides/book-type-system.md`](docs/guides/book-type-system.md) for the ownership table, add-a-type workflow, calibration pairs, and library import commands. See [`docs/library/CATALOG.md`](docs/library/CATALOG.md) for the current book/rating inventory.

## Interactive and web-first editions

The shared interactive strategy lives in `packages/asset-generation` (`interactive-web-book`, `browser-print-pdf`, role default `book-interactive`, and 3 styles in `styles/interactive.json`), the `interactive-lesson` template/checks in `packages/book-interiors`, and the Book Studio engine/builder:

- `book_studio.engine.interactive_book` — renders staged or chaptered self-contained HTML from structured lesson JSON (`book-studio/interactive-lesson/v1`), emits its clean print PDF via Chromium/print CSS and a companion EPUB, and runs structural + Playwright checks at 320/390/430/1024 px plus print trim/page/footer checks. Output has no remote assets, no eval/new Function and no inline event handlers, so it works offline and under Web Console's no-eval preview CSP.
- `book_studio.interactive_builder` — accepts a config with lesson JSON, style ids and two deliberate variants (for example call-first and rule-first), retains `interactive.html`, `interior.pdf`, `interior.epub`, audit/previews and `interactive-manifest.json` in the edition store, and refreshes the catalog.

```bash
cd scenarios/book-studio
PYTHONPATH=api/src python3 -m book_studio.interactive_builder api/src/book_studio/engine/proofs/say-it-clearly-interactive/interactive-config.json
```

The project-owned proof sources are `api/src/book_studio/engine/proofs/say-it-clearly-interactive/` and `clear-notes-interactive/` (lesson JSON, SVG/raster art, config). The engine inlines raster and SVG art, adds the project author byline and produces deterministic HTML/PDF/EPUB outputs. Staged lessons now support a proper workbook curriculum: `rule` lessons explain patterns, `quiz` pages record choices without revealing answers, `task`/`write` pages provide writing space, and a separate `keys` page holds model answers/explanations linked from every question; staged workbook styles print at 8.5×11 with ruled lines and a two-column answer-key section. `interactive_builder` retains two deliberate variants per book and runs structural + browser checks. Read the `book-studio-interactive-design` skill before authoring or revising one. Earlier recovered proofs under `output/portfolio-2026-12-08/books/` are provenance only; the reusable pattern lives in the engine/styles/template/store.

## Production readiness, release and marketing

An edition is production-ready only when the operator marks that exact retained
edition in its owner `.deliverables` record (`publish_as_is: true` or an explicit
operator approval). Book Studio does not pick a single title: any number of
approved editions can move through the same per-edition release path.

```bash
cd scenarios/book-studio
PYTHONPATH=api/src python3 -m book_studio.releases readiness
PYTHONPATH=api/src python3 -m book_studio.releases prepare <edition-id>
PYTHONPATH=api/src python3 -m book_studio.releases record <edition-id> \
  --kind listing_opened --channel <channel> --url <url> --evidence <receipt>
```

`prepare` writes a private `releases/<edition-id>/release.json` and
`release-brief.md` under the edition store with the exact files, operator
approval, rights/license concerns, proof audit, listing fields and marketing
checklist. It never publishes, contacts anyone or charges money. See
[`docs/guides/release-and-marketing.md`](docs/guides/release-and-marketing.md) and
the [`book-studio-release`](skills/book-studio-release/SKILL.md) skill.

## Proof library

Generated proof editions are served by `GET /api/proofs` and `GET /api/proofs/{proof}` with contained preview assets at `/api/proofs/{proof}/asset/...`. The web UI reads them through the concept view (Concepts and Review sections, `/concepts/:key` and `/review/:key`): cover directions with wrap receipts, the page-by-page reader, automated audit gates, scene provenance and PDF/EPUB links. The old `/proofs` page no longer exists; the route redirects to `/concepts`.

Proof storage is split by durability and declared in `.vrooli/service.json` `storage.entries`:

- **Canonical editions** — `data` class, subpath `editions` (`~/.vrooli/data/vrooli/book-studio/editions`): immutable package bytes, package assets, cover wraps/receipts, audit/provenance metadata and `BOOK-PROOF.md`, verified by `.edition.json` hashes.
- **Proof presentation cache** — `cache` class, subpath `proofs` (`~/.vrooli/cache/vrooli/book-studio/proofs`): derived web previews, scene thumbnails, proof records, gate metadata and `index.json`; regenerable within the 8 GiB cache budget.

Import a proof bundle into the library (the edition must already be retained in the edition store):

```bash
PYTHONPATH=api/src python3 -m book_studio.proofs \
  --proofs-dir ~/.vrooli/cache/vrooli/book-studio/proofs \
  ingest --bundle "$PROOF_BUNDLE" --store-dir ~/.vrooli/data/vrooli/book-studio/editions
```

The proof library currently holds 24 generated proofs across picture book, board book, early reader, illustrated nonfiction, exercise workbook, interactive lesson, novel, chapter book and prompt journal categories. Latest open-posture hillclimbs (2026-12-16) are *A Place Out of the Rain* v0.9.0 (`4f0a4f03…`, 32 pp, rewritten read-aloud story, 24pt story-page type with an arch spot on every text page, 12 unique collage scenes, three consistent-cast covers) and *A Place Out of the Rain — Board Book* v0.3.1 (`ae5062ab…`, 28 pp, cut-paper collage interior set, three 7×7 cover directions). The new early-reader category proof is *The Very Best Puddle* v0.1.0 (`e02b6e2a…`, 32 pp, 12 unique gouache scenes, 40pt early-reader text pages with oval balloon wash, three cover directions, read-together/word-list/talk-about-it matter). Earlier cross-category proofs include *The Lantern Hour*, *The Map in the Margins*, *How a Street Works*, *The Small Weather Book* v0.3.0, *Clear Notes at Work* v0.3.0 (plus two interactive variants) and *The Keeper of Small Rooms* v0.2.1.

The concept view uses a cover-first whole-book view: `GET /api/editions/{id}/proof/whole-book` serves a retained `whole-book.pdf` when present or prepends the first retained cover wrap to the interior PDF live, falling back to the interior for editions with no retained cover. The reader links the same whole-book proof alongside the interior PDF/EPUB.

Every retained proof/interactive edition is also registered as an owner `.deliverables` record so its evidence appears in the portfolio weekly report. `book_studio.proof_builder` and `book_studio.interactive_builder` register new editions automatically; backfill or verify with:

```bash
PYTHONPATH=api/src python3 -m book_studio.deliverables \
  --store-dir ~/.vrooli/data/vrooli/book-studio/editions \
  sync --catalog-output docs/library/catalog.json
```

The proof builder refuses to retain a new edition when its automated audit fails; failed work remains only in the build work directory for diagnosis. The latest corpus evidence and exact IDs are recorded in the research topic at `knowledge/BOOK-CORPUS-2026-12-16.md`.

```bash
book-studio proofs list
book-studio proofs show <proof-id> --json
```

## Production snapshots, structured review and quality ledger

Book Studio owns a durable quality ledger under the `quality` data store
(`~/.vrooli/data/vrooli/book-studio/quality`), shown in the Review section of the UI,
through `/api/quality/*` and the `book-studio quality` CLI. It replaces ad-hoc
feedback files and the offline review page's browser-only storage as the source
of truth; offline review JSON can still be imported.

- **Production snapshots** (`book_studio.snapshot`) join retained edition
  evidence into one content-hashed record: template, route/model/style choices,
  resolved form axes and their `set`/`random`/`default`/`unrecorded` sources,
  seeds, guidance posture (`strict`/`adaptive`/`open`), skills used,
  deviations/innovations, execution runs, audit evidence and explicit unknowns.
  Historical editions are captured honestly with unrecorded fields called out.
- **Structured findings** (`book_studio.quality`) are durable records tied to an
  exact edition and snapshot, with quality facet, kind, severity, scope
  (edition/page/cover/asset), decision/rating, root cause class and shared
  entity (for example `cover-style:gouache-storybook-cover`). Status changes are
  append-logged in the finding history.
- **Propagation and risk checks** derive candidate affected editions from shared
  production features (cover/illustration style, template, skills, model, route,
  typography) and confirmed shared entities, explain why each matched, and let
  you link confirmed affected editions; blocker/high findings and
  `revise`/`reject` decisions auto-create investigation flags on related
  retained editions (`config/quality.json` `auto_flag.flag_decisions`; `quality
  flags`, `quality flag-update`). Open blocker/high flags block those related
  editions in `quality check` until resolved or dismissed. The Review section
  lists the concepts that are waiting or carry open feedback, so one structured
  finding on a cover/illustration/prose facet propagates to related books
  without duplicating feedback.
- **Review and the concept view**: the web UI has three sections that share one
  shell: **Concepts** (`/concepts`), **Review** (`/review`) and **Bookshelf**
  (`/bookshelf`). Concepts and Review open the same concept view
  (`/concepts/:key`, `/review/:key`); the Review sidebar lists the concepts that
  are awaiting review or have open feedback, each with the reason it is queued.
  The concept view shows cover directions with a one-press preferred cover, a
  page-by-page reader of the whole book, and a review panel with two tabs.
  **Feedback** is the thread for the exact version with a text box under it;
  one message can carry text, a verdict, ratings for any aspects, marks drawn
  on a cover or a page, and files, and any one of them is enough to send
  (`docs/reference/feedback-api.md`). **Inputs** shows what went into the
  version (snapshot, form sources, models, routes, fonts, gates, unknowns and
  the resolved prompt). Structured findings and investigation flags are
  written and listed from the Feedback tab. The
  cross-book **quality ledger** at `/review/ledger` holds the investigation-flag
  queue, shared causes/owners and the trust summary. Marking a concept complete
  moves it to the Bookshelf. The old offline
  `api/tools/build_deliverables_review.py` HTML page is retained only as a legacy
  export helper; the Review section is the live review surface. See
  [`docs/concepts/UI-ARCHITECTURE.md`](docs/concepts/UI-ARCHITECTURE.md).
- **Shared causes and owners**: `quality causes` groups all open findings by
  `shared_entity` or root-cause class, computes affected editions and exposes
  owner work queues for fixing shared generators/styles/skills instead of
  patching one export.
- **Comparison and fix verification**: `quality compare <from> <to>` diffs two
  production snapshots (features, guidance, audit, unknowns, artifacts);
  `quality verify <finding-id>` shows review evidence for a finding's
  `fix_edition_id` (fix audit, open blockers, relevant anchor changes, fix check
  and shared-entity absence) without auto-verifying the finding.
- **Release gating**: operator-approved release packets include the exact
  edition quality check and refuse preparation while an open blocker affects the
  edition; marking the blocker accepted records the disposition.
- **Trust evidence** joins retained audit evidence, open findings/blockers and
  calibrated operator/critic ratings (ledger ratings, deliverable verdicts and
  imported exact-review manifests) by template, style, route, model, skill and
  posture. States and thresholds are policy in `config/quality.json`; the result
  records rating counts, means and reasons so it stays explainable.
- **Guidance posture and vocabulary** are data in `config/quality.json`; skills
  carry judgment and pointers, while every departure is recorded in the
  snapshot rather than forbidden. New builds without an explicit `guidance`
  block record the template's default launchpad skills and bind each skill to
  its `SKILL.md` digest.
- **Catalog visibility**: the library catalog includes per-edition and per-book
  quality summaries (snapshot, posture, open findings/blockers) alongside exact
  ratings and deliverable records.
- **Historical evidence and verdict adoption**: production snapshots enrich
  legacy flow-path editions from retained `engine-manifest.json`,
  `customization.json`, `page-map.json`, `trim.json` and figure provenance, and
  classify fixed-layout handoffs honestly. `quality sync` (and `quality
  import-verdicts`) import exact operator/critic deliverable verdicts with notes
  or revision decisions into structured findings idempotently, preserving their
  source hash so trust ratings are never double counted.
- **Judgements are recorded once, where every reader looks**: a score, verdict
  or note given in the review panel is written to the edition's owner
  `.deliverables` record through `tools/deliverable-records`, so
  `tools/assessment` and research climbs read the operator's ratings without a
  second ledger. `book-studio quality sync` backfills; the mapping is data in
  `config/quality.json` (`shared_record`). See
  [the feedback API](docs/reference/feedback-api.md#the-shared-record).
- **Explicit guidance recipes**: active proof/interactive configs declare their
  guidance posture, launchpad skills and known deviations; a regression test
  checks every engine config references real scenario skills.

```bash
book-studio quality sync
book-studio quality snapshots
book-studio quality snapshot <edition-id> --json
book-studio quality check <edition-id> --json
book-studio quality causes
book-studio quality compare <base-edition-id> <target-edition-id>
book-studio quality verify <finding-id>
book-studio quality import-verdicts
book-studio quality findings --edition <edition-id> --status open
book-studio quality add <edition-id> "Cover title loses contrast at thumbnail size." \
  --facet cover --severity high --root-cause style-data \
  --shared-entity cover-style:paper-essay-cover
book-studio quality propagate <finding-id>
book-studio quality update <finding-id> --linked-editions <affected-edition-id>
book-studio quality update <finding-id> --status fixed --fix-edition <new-edition-id>
book-studio quality flags --status open
book-studio quality flag-update <flag-id> --status resolved --resolution-note "Fixed the shared style."
book-studio quality prompt --posture open --template picture-book
book-studio quality prompt --edition <edition-id> --json
book-studio quality trust --json
```

The proof and interactive builders capture a snapshot, run a quality check
against open findings, and accept an optional `guidance` block (posture, skills,
deviations). Backfill existing editions with
`PYTHONPATH=api/src python3 -m book_studio.quality sync`. Import an existing
`book-review-feedback/v1` export with
`python3 -m book_studio.quality import-review < export.json`.

## Local edition review

From the scenario directory, use the same private store for import and review.
The importer returns the edition ID. A fixed-layout note takes a page number.
An editable note also takes the block ID from the retained page map.

```bash
PYTHONPATH=api/src python3 -m book_studio.editions "$MANIFEST" --sha256 "$MANIFEST_SHA256" --store-dir "$STORE"
PYTHONPATH=api/src python3 -m book_studio.review --store-dir "$STORE" editions
PYTHONPATH=api/src python3 -m book_studio.review --store-dir "$STORE" add "$EDITION_ID" --page 22 --text "Review this page."
PYTHONPATH=api/src python3 -m book_studio.review --store-dir "$STORE" list "$EDITION_ID"
PYTHONPATH=api/src python3 -m book_studio.review --store-dir "$STORE" download "$EDITION_ID" pdf "$OUTPUT_PDF"
PYTHONPATH=api/src python3 -m book_studio.review --store-dir "$STORE" download "$EDITION_ID" whole-book "$OUTPUT_WHOLE_BOOK_PDF"
```

Use `epub` for the digital edition. Downloads verify the exact edition bytes and
require a new output path.

For a running scenario, use the scenario CLI to list editions and download
a proof to a new path. Like Video Studio, Book Studio is a local scenario with
no sign-in gate; the CLI resolves the API port automatically.

```bash
book-studio editions list --json
book-studio editions anchors "$EDITION_ID"
book-studio editions add-note "$EDITION_ID" --page "$PAGE" --block "$BLOCK_ID" --text-file "$NOTE_FILE"
book-studio editions notes "$EDITION_ID" --json
book-studio editions build "$EDITION_ID" "$NOTE_ID" --version "$VERSION" --text-file "$REPLACEMENT" --json
book-studio editions download "$EDITION_ID" pdf "$OUTPUT_PDF" --json
book-studio editions changes "$CANDIDATE_ID"
book-studio editions promote "$CANDIDATE_ID" --base "$EDITION_ID" --json
```

Omit `--block` for a whole-page note on a fixed-layout edition.
The build command needs the renderer configured on the scenario API. It returns
a candidate edition ID for review and preserves the current selection. After
review, promotion requires the exact candidate and current base IDs.
For a publisher review edition, use `publisher-epub` to download the separately
validated publisher file.
A successful download reports the byte count and SHA-256. The file is published
only after the complete response arrives.

The publisher ZIP can be checked offline against its edition ID and member
hashes. An edition with a matched cover or learner sample includes the PDF and
its binding receipt. The verifier checks that each receipt identifies both the
packaged print interior and its companion PDF. Add the download receipt's
SHA-256 to check the entire archive against that receipt.

```bash
book-studio editions download "$PUBLISHER_EDITION_ID" publisher-packet "$PACKET" --json
book-studio editions verify-packet "$PUBLISHER_EDITION_ID" "$PACKET" --sha256 "$ZIP_SHA256"
```

For a facilitator handout, use **Download reader sample** on the revision bench
(`/revisions`) or download just the PDF through the CLI. Book Studio checks the sample receipt
against both the retained print interior and the sample before serving it.

```bash
book-studio editions download "$PUBLISHER_EDITION_ID" reader-sample reader-sample.pdf --json
```

## What's In This Scenario

- The review home selects editions, opens or downloads verified proofs, and
  saves notes through the local API. The local edition and review commands
  exercise the same repository directly. The remaining example routes are
  scaffold views. Book Studio intentionally runs without a sign-in profile,
  matching Video Studio's local operator workflow.
- Lifecycle metadata, Makefile entrypoints, health checks, endpoint
  metadata, testing config, and CLI install wiring.
- Domain-first API shape with per-domain service, repository, schema,
  handler module, mocks, and tests.
- SQLite by default. Add external resources to `.vrooli/service.json`
  only when this scenario actually needs them.
- UI/CLI guardrails for i18n, accessibility, API base resolution,
  declarative command args, generated Connect clients, and report-shaped
  output.
- Baseline PWA/native-readiness metadata: web app manifest,
  standalone-mode mobile tags, proxy-safe relative install asset URLs,
  a minimal app-shell service worker, safe-area CSS tokens, and generic
  placeholder icons ready for scenario-specific replacement.
- Page headers, settings rows, tabs, bottom navigation, empty states,
  buttons, badges and async regions come from `react-component-library` as
  linked package imports. The two-pane frame (`ui/src/layout/StudioShell.tsx`
  and `StudioFrame.tsx`) is local because `AppShell` has no slot for a
  section's own list; the reason is recorded in
  [`docs/reference/component-library-gaps.md`](docs/reference/component-library-gaps.md).
- Root-level `DESIGN.md` plus UI token assets from the selected design kit,
  `templates/design/book-studio-proof-desk` (Literata and Archivo fonts).
- `experience/` specs for the routes the UI serves: Concepts, Review,
  Bookshelf, the revision bench, Notes and Settings.
- A documentation contract in `docs/manifest.json`, with stubs for
  domains, flows, data, integrations, monetization, deployment,
  runbooks, observability, security, performance, and durable
  decisions.

## Placeholders vs. Durable Scaffolding

The generated scaffold is intentionally not the product. When you build
the real UX, treat these as **placeholders** to replace:

- The `notes` domain (proto, API, CLI, UI feature) — a worked vertical
  slice meant to be copied once and then deleted.
- The bare-minimum settings surface once your scenario needs more than
  theme and locale.

Treat these as **durable seams** to preserve, even as you rewrite the
visual layout:

- i18n wiring (`SUPPORTED_LOCALES`, `useTranslation`, `setLocale`).
- Accessibility primitives (`role`, `aria-*`, `data-testid` selectors).
- Design tokens (`bg-app-background`, `rounded-panel`, etc.).
- Library components linked through `react-component-library adoptions link`;
  inspect `react-component-library components list` and run `adoptions preflight`
  before hand-rolling anything generic.
- The shell in `ui/src/layout/StudioShell.tsx` and `StudioFrame.tsx`, built
  from library `Tabs` and `BottomNav`; Settings owns every preference.
- The feature-folder pattern under `ui/src/features/<name>/`.
- The proto → API → CLI → UI vertical-slice shape.

## Optional externally gated UI

Book Studio currently runs as a local, no-sign-in scenario (same posture as
Video Studio): `.vrooli/service.json` declares no `authentication` profile and
the API mounts no auth middleware. If this scenario is ever exposed beyond the
local operator host, add an explicit authentication profile deliberately. The
template supports Cloudflare Access by declaring an `authentication` profile in
`.vrooli/service.json` and binding the non-secret application identifiers at
runtime:

```json
{
  "authentication": {
    "profile": "cloudflare_access",
    "team_domain": "${VROOLI_CLOUDFLARE_ACCESS_TEAM_DOMAIN}",
    "audience": "${VROOLI_CLOUDFLARE_ACCESS_AUDIENCE}",
    "policy_mode": "operator_managed",
    "owner": "tunnel-manager"
  }
}
```

The lifecycle derives `VROOLI_AUTH_PROVIDERS=cloudflare_access` and asks
tunnel-manager to resolve the team-domain and application-audience values from
the scenario's managed route. Do not copy an audience tag into each scenario;
the route and Access application are the centralized source of truth. The API
verifies the origin assertion; it never parses a browser cookie or stores a
token. If that gated profile is adopted later, the custom server must install
`authn.Middleware` explicitly because only the standard `server.Run` handler
path is wrapped automatically; Book Studio currently mounts no auth middleware
and declares no authentication profile. The `/public` asset exception is owned
by tunnel-manager and is not an authentication mechanism.

**Connect-RPC is the default transport.** Every domain endpoint goes
through a proto service and generated Connect handlers/clients. If
you find yourself writing `Path: "/api/v1/..."` as a literal string in
an `EndpointDescriptor`, stop — use a proto service method instead.
Codegen rejects literal Paths that lack an explicit `RESTException`
tag; the four allowed REST reasons (multipart upload, webhook
receiver, third-party shape, ops probe) are enumerated in
`api/internal/module/module.go`. The notes attachments endpoint is
the worked REST example.

[`docs/START-HERE.md`](docs/START-HERE.md) describes the replacement
workflow in full.

## Running The Scenario

```bash
# Build API + UI, install pnpm deps, install scenario CLI
make setup   # wraps `vrooli scenario setup`

# Start API + UI in the background
make start   # wraps `vrooli scenario start`
```

See [`docs/QUICKSTART.md`](docs/QUICKSTART.md) for the full clone-to-running flow.

Run tests with `make test` (which runs `vrooli scenario test`) or invoke
`test-genie execute book-studio --preset comprehensive` directly for
finer-grained presets.

## Documentation Map

| Need | Start Here |
|---|---|
| Initialize after generation | [`docs/START-HERE.md`](docs/START-HERE.md) |
| Establish UI design language | `DESIGN.md` at this scenario's root |
| Decide, configure and adopt the UI | [`docs/guides/choosing-ui.md`](docs/guides/choosing-ui.md), [`docs/concepts/EXPERIENCE.md`](docs/concepts/EXPERIENCE.md) |
| Author UX intent | [`experience/README.md`](experience/README.md) |
| Run the scenario | [`docs/QUICKSTART.md`](docs/QUICKSTART.md) |
| Understand the architecture | [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md) |
| Map product domains | [`docs/concepts/DOMAINS.md`](docs/concepts/DOMAINS.md) |
| Track workflows, data, and integrations | [`docs/concepts/FLOWS.md`](docs/concepts/FLOWS.md), [`docs/concepts/DATA.md`](docs/concepts/DATA.md), [`docs/concepts/INTEGRATIONS.md`](docs/concepts/INTEGRATIONS.md) |
| Capture monetization and launch strategy | [`docs/business/MONETIZATION.md`](docs/business/MONETIZATION.md), [`docs/business/GO-TO-MARKET.md`](docs/business/GO-TO-MARKET.md) |
| Prepare deployment and operations | [`docs/operations/DEPLOYMENT.md`](docs/operations/DEPLOYMENT.md), [`docs/operations/RUNBOOK.md`](docs/operations/RUNBOOK.md), [`docs/operations/OBSERVABILITY.md`](docs/operations/OBSERVABILITY.md) |
| Write tests | [`docs/internal/TESTING.md`](docs/internal/TESTING.md) |
| Add or update seams/fakes | [`docs/internal/SEAMS.md`](docs/internal/SEAMS.md) |
| Configure env vars, ports, CLI config | [`docs/reference/configuration.md`](docs/reference/configuration.md) |
| Add API endpoints | [`docs/reference/api-endpoints.md`](docs/reference/api-endpoints.md) |
| Add CLI commands | [`docs/reference/cli-commands.md`](docs/reference/cli-commands.md) |
| Implement CLI domains | [CLI Core's domain authoring guide](/packages/cli-core/README.md#scenario-cli-domains) |

## Working Rules

1. **Read [`docs/START-HERE.md`](docs/START-HERE.md) first.** It owns the first implementation workflow.
2. **Run `make orient`** as a progress check — it reports initialization gates from `.vrooli/orientation.json`.
3. **Update `PRD.md` and `requirements/`** before feature work. Operational targets drive code + tests.
4. **Read root `DESIGN.md` before UI work.** Tokens, motion, and status semantics are binding; specific component lists in the design are illustrative — implement everything your scenario actually needs.
5. **Keep `experience/` aligned with routes.** Start at L0, then add priorities, claims, bindings, states, and journeys before flipping pages active.
6. **Update `docs/concepts/DOMAINS.md`** before adding product code.
7. **Keep `docs/manifest.json` accurate.** Durable docs should be registered there with a truthful maturity value.
8. **Append progress entries** to `docs/internal/PROGRESS.md` whenever you land work.
9. **Add resources** to `.vrooli/service.json` only when needed; this scenario ships with no resource dependencies (SQLite is in-process).
10. **Keep boundaries**: only edit within this scenario's directory.

## pnpm Everywhere

This scenario assumes pnpm. If you run another package manager, convert
lockfiles yourself before committing. Scripts use `pnpm` directly (no
`npm` fallbacks) to reduce drift.

## Need Inspiration?

Read `docs/guides/choosing-ui.md` before opening `ui/`. Then open
`scenarios/browser-automation-studio/` to see the same template shape taken to
completion on the API and CLI side; its UI predates the library shell.
