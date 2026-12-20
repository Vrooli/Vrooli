# Web Studio — Product Requirements

**Purpose**: One operational workspace for all web and app design work so Vrooli can query, preview, capture, review and improve exact design versions instead of scattered mockup folders.

**Primary users**: design/research agents producing web/app work; the operator reviewing and answering taste calls.

## Operational targets

### P0 — viability
- [x] **OT-P0-001 Exact version snapshots** — any HTML folder or image is hashed and copied into an immutable version snapshot; previews serve only that snapshot.
- [x] **OT-P0-002 Workspace hierarchy** — projects → works → versions; works carry artifact format (HTML/component/image) and scope (full/page/page set/component/component set/one-off).
- [x] **OT-P0-003 Sandboxed preview** — HTML versions load live in a resizable dock via opaque `srcdoc` + base URL + CSP with `'wasm-unsafe-eval'` (Rive runs live); images show as still previews with dimensions.
- [x] **OT-P0-004 Per-version capture evidence** — one capture binds measured Web Vitals, payload bytes, responsive/content/motion checks and screenshots to the exact version; no top-level captures page.
- [x] **OT-P0-005 Review loop** — per-version findings (add/resolve/dismiss), append-only feedback thread entries (notes, drawings, attachments, optional verdict and ratings), exportable JSON, compare with deltas.
- [x] **OT-P0-006 Inputs provenance** — every version records what produced it (source manifest/import trace or explicitly recorded generation trace) with inspectable blocks and excluded context.
- [x] **OT-P0-007 Decisions** — a decision is a review with a packaged ask attached to the exact version/compare pair: it composes an explainer + packet, records status/ask id, and writes answers back to version feedback/status. Decision versions reuse the version workspace with only **Input** and **Decision** tabs (no Results/Feedback, no capture); the Decision tab is the same review thread and composer as Feedback, with a pinned ask card and answer choices in the composer (notes, ratings, annotations and attachments all work). Delivery/provenance is a collapsed disclosure and Notification Hub handoff is optional; direct answers write a normal feedback entry with verdict and choice metadata.

### P1 — workflow depth
- [x] **OT-P1-001 CLI** — open/query/capture/review/decision commands with JSON output.
- [x] **OT-P1-002 Real seed** — registers existing workspace design assets idempotently as one work per redesign, matched by title so re-seeding never duplicates. Covers Vrooli Business Suite (audit landing + app chapters, pricing component and hero studies as versions), Web Studio, Infrastructure UX, Personal Planner, Nutrition Planner, Account Experience (with its today/baseline screenshots) and Device Control (two hero directions plus a today baseline capture); a missing source is skipped, not invented.
- [x] **OT-P1-003 Notification Hub delivery bridge** — dry-run/real send through `notification-hub conversations ask` with explainer, options, recommendation and packet; stores ask id.
- [x] **OT-P1-004 Responsive + themes** — light/dark/system and 320–1440 with keyboard-accessible resize/palette.
- [x] **OT-P1-005 Canvas Desk version workspace** — full HTML reviews use three tabs (`Input / Results / Feedback`); image versions use `Input / Feedback` with browser-capture complexity removed and findings in a collapsible rail disclosure; decision versions use `Input / Decision` and reuse the exact same review thread + composer with a pinned ask card and answer choices. Every version has live/still preview with direct annotation overlay and tool dock (pointer/pin/pen/box/arrow, colors, undo/clear), icon-rail shell, chat-style thread, single composer with optional verdict or decision answer, tucked-away ratings (only touched scores attached), and resizable review rail. Results combines measured evidence/chart/Rive signal and findings with progressive disclosure for HTML versions.
  - API: `POST /api/v1/versions/{id}/feedback/entries`, `POST /api/v1/versions/{id}/feedback/attachments` (draft upload), `DELETE /api/v1/versions/{id}/attachments/{aid}`; `GET /api/v1/versions/{id}` includes `feedback.entries`; legacy single-blob feedback backfills once into an entry preserving verdict/notes/markups/attachments.

- [x] **OT-P1-006 Unified Reviews desk** — Review queue and Decisions converge into one `Reviews` nav item and stream (`All / Needs answer / In review / Decided`) with search and a master-detail focus panel (live preview or image compare, compact ask/recommendation/quick answer or passive-review context, evidence); `Request decision` packages an ask in place; Hub page remains available as a secondary modal from the review; legacy `#/review-queue` and `#/decisions` redirect to the filtered Reviews stream.
  - API: `GET /api/v1/reviews` returns the unified stream + summary; `GET /api/v1/overview` includes `reviews` and `reviewSummary`. `GET/POST /api/v1/decisions*` remain as compatibility aliases for ask creation, delivery, answer and sync.

- [x] **OT-P1-007 Work folders & entry templates** — a work is one redesign. `web-studio init` scaffolds a managed folder (`work.json` + an entry page) under the scenario's works home; four templates cover the common ways a design/redesign is presented: `presentation` (option cards), `review-shell` (top-bar switcher + "what changed" sidebar + stage), `before-after` (wipe slider) and `gallery` (one component across states). `works sync` snapshots each changed folder as one exact version, so an agent edits one folder and syncs instead of hand-writing API calls. Versions order by semantic version (`v4.1` above `v4`); `versions update` amends an unreviewed version in place while a reviewed version stays immutable; `primaryLabel` declares a work's entry point (the card/hero visual).
  - API: `POST /api/v1/works/open`, `POST /api/v1/works/{id}/versions`, `PUT /api/v1/works/{id}/versions/{label}` (amend), `PATCH /api/v1/works/{id}` (`primaryLabel`).

- [x] **OT-P1-008 Review shell regions** — a version's entry HTML may mark its own chrome with `data-ws-region="topbar|sidebar|stage"`. Web Studio reads those regions at snapshot time (`versions.regions`) and, on the version workspace, adds a **What changed** tab that renders the agent's marked non-stage layers from the version's own HTML in the same opaque sandbox, overriding only the `--ws-*` color/typography tokens. The chrome stays the agent's HTML and is never re-implemented.

- [x] **OT-P1-009 Works library** — the Works page is a flat card grid (one card per redesign, no collapsible project sections) with format/status/area/archived filters, search and sort. A work can be **archived** (reversible; hidden from the grid, sidebar, reviews and quality, record kept) or **deleted** permanently (`works delete --yes`); quality and the review stream skip archived works.
  - API/CLI: `PATCH /api/v1/works/{id}` (`archived`), `DELETE /api/v1/works/{id}`; `web-studio works archive|unarchive|delete`.

### P2 — learning
- [x] **OT-P2-001 Skill trust from exact-version findings + feedback** — Quality is derived only from records: skills come from finding owner attributions and recorded input traces (`skills` / skills blocks), trust exists only after a recorded verdict on an attributed version, score is verdict mean minus open-finding severity penalties, facets use actual finding labels, and the fix queue links to exact work/version findings. No synthetic skill list or reviews.
- [x] **OT-P2-002 Native Device Control/performance-health capture adapters** — HTML capture runs an explicit adapter chain: embedded Playwright measures exact-version vitals/checks/screenshots, the Lighthouse CLI adapter appends real desktop/mobile category scores when the binary exists (otherwise unavailable), and the optional Device Control adapter records native Device Control execution/artifact evidence over its private owner socket (otherwise reports the reason). Adapter capability is exposed in `/api/v1/overview`; performance-health remains the scenario-level perf authority.
- [x] **OT-P2-003 Multi-file/zip upload for new versions** — `POST /api/v1/works/{id}/versions/upload` and `web-studio versions upload` accept a `.zip` (safe extraction, traversal/symlink/size limits), single HTML file or image and snapshot through the same hash path; the UI New version dialog supports file upload and host path as fallback.
- [x] **OT-P2-004 Hub answer sync + review artifacts** — `POST /api/v1/decisions/{id}/sync` and `web-studio decisions sync` pull an answered Hub ask via `conversations get`, map key/label answers, store note/summary and write verdict/status back to the exact version. Uploaded attachments are downloadable through the API and UI. Opening an HTML preview in a new tab uses the same opaque sandboxed document builder as the dock instead of a raw same-origin page.

## Non-goals / boundaries
- No live LPBS catalog, Stripe or production-site mutations.
- No duplicate push/scheduling/receipt engine: delivery belongs to Notification Hub.
- No fake Lighthouse scores or metrics: unavailable evidence is labelled unavailable.
