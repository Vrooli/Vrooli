# Web Studio — Product Requirements

> **Template Version**: 2.0

## 🎯 Overview

**Purpose**: One operational workspace for all web and app design work so Vrooli can query, preview, capture, review and improve exact design versions instead of scattered mockup folders.

**Primary users**: design/research agents producing web/app work; the operator reviewing and answering taste calls.

## 🎯 Operational Targets

### 🔴 P0 – Must ship for viability
- [x] OT-P0-001 | Exact version snapshots | any HTML folder or image is hashed and copied into an immutable version snapshot; previews serve only that snapshot.
- [x] OT-P0-002 | Workspace hierarchy | projects → works → versions; works carry artifact format (HTML/component/image) and scope (full/page/page set/component/component set/one-off).
- [x] OT-P0-003 | Sandboxed preview | HTML versions load live in a resizable dock via opaque `srcdoc` + base URL + CSP with `'wasm-unsafe-eval'` (Rive runs live); images show as still previews with dimensions.
- [x] OT-P0-004 | Per-version capture evidence | one capture binds measured Web Vitals, payload bytes, responsive/content/motion checks and screenshots to the exact version; no top-level captures page.
- [x] OT-P0-005 | Review loop | per-version findings (add/resolve/dismiss), append-only feedback thread entries (notes, drawings, attachments, optional verdict and ratings), exportable JSON, compare with deltas.
- [x] OT-P0-006 | Inputs provenance | Distinguish source imports from recorded generation context. Bind composed inputs, references and exclusions to the exact snapshot.
- [x] OT-P0-007 | Decisions | a decision is a review with a packaged ask attached to the exact version/compare pair: it composes an explainer + packet, records status/ask id, and writes answers back to version feedback/status. Decision versions reuse the version workspace with only **Input** and **Decision** tabs (no Results/Feedback, no capture); the Decision tab is the same review thread and composer as Feedback, with a pinned ask card and answer choices in the composer (notes, ratings, annotations and attachments all work). Delivery/provenance is a collapsed disclosure and Notification Hub handoff is optional; direct answers write a normal feedback entry with verdict and choice metadata.

### 🟠 P1 – Should have post-launch
- [x] OT-P1-001 | CLI | open/query/capture/review/decision commands with JSON output.
- [x] OT-P1-002 | Real seed | registers existing workspace design assets idempotently as one work per redesign, matched by title so re-seeding never duplicates. Covers Vrooli Business Suite (audit landing + app chapters, pricing component and hero studies as versions), Web Studio, Infrastructure UX, Personal Planner, Nutrition Planner, Account Experience (with its today/baseline screenshots) and Device Control (hero and example variants alongside their baselines); a missing source is skipped, not invented.
- [ ] OT-P1-003 | Notification Hub delivery bridge | dry-run/real send through `notification-hub conversations ask` with explainer, options, recommendation and packet; stores ask id.
- [x] OT-P1-004 | Responsive + themes | light/dark/system and 320–1440 with keyboard-accessible resize/palette.
- [x] OT-P1-005 | Canvas Desk version workspace | full HTML reviews use three tabs (`Input / Results / Feedback`); image versions use `Input / Feedback` with browser-capture complexity removed and findings in a collapsible rail disclosure; decision versions use `Input / Decision` and reuse the exact same review thread + composer with a pinned ask card and answer choices. Every version has live/still preview with direct annotation overlay and tool dock (pointer/pin/pen/box/arrow, colors, undo/clear), icon-rail shell, chat-style thread, single composer with optional verdict or decision answer, tucked-away ratings (only touched scores attached), and resizable review rail. Results combines measured evidence/chart/Rive signal and findings with progressive disclosure for HTML versions.

- [x] OT-P1-006 | Unified Reviews desk | Review queue and Decisions converge into one `Reviews` nav item and stream (`All / Needs answer / In review / Decided`) with search and a master-detail focus panel (live preview or image compare, compact ask/recommendation/quick answer or passive-review context, evidence); `Request decision` packages an ask in place; Hub page remains available as a secondary modal from the review; legacy `#/review-queue` and `#/decisions` redirect to the filtered Reviews stream.

- [x] OT-P1-007 | Work folders & entry templates | Initialize a managed folder with a presentation, review shell, before-and-after slider or gallery. Sync the entry and declared or discovered pages together. Sort numeric releases semantically and protect reviewed snapshots from amendment.

- [x] OT-P1-008 | Review shell regions | Mark optional topbar, sidebar and stage elements with data-ws-region. Keep authored HTML, controls and commentary synchronized in the isolated preview. Allow reviewers to return to the original presentation.

- [x] OT-P1-009 | Works library | Show one searchable card per redesign. Open the declared entry directly, with a separate link for pending decisions. Keep archived work out of active reviews and quality metrics, allow restoration and require confirmation for permanent deletion.

### 🟢 P2 – Future / expansion
- [x] OT-P2-001 | Skill trust from exact-version findings + feedback | Quality is derived only from records: skills come from finding owner attributions and recorded input traces (`skills` / skills blocks), trust exists only after a recorded verdict on an attributed version, score is verdict mean minus open-finding severity penalties, facets use actual finding labels, and the fix queue links to exact work/version findings. No synthetic skill list or reviews.
- [x] OT-P2-002 | Native Device Control/performance-health capture adapters | HTML capture runs an explicit adapter chain: embedded Playwright measures exact-version vitals/checks/screenshots, the Lighthouse CLI adapter appends real desktop/mobile category scores when the binary exists (otherwise unavailable), and the optional Device Control adapter records native Device Control execution/artifact evidence over its private owner socket (otherwise reports the reason). Adapter capability is exposed in `/api/v1/overview`; performance-health remains the scenario-level perf authority.
- [x] OT-P2-003 | Multi-file/zip upload for new versions | `POST /api/v1/works/{id}/versions/upload` and `web-studio versions upload` accept a `.zip` (safe extraction, traversal/symlink/size limits), single HTML file or image and snapshot through the same hash path; the UI New version dialog supports file upload and host path as fallback.
- [x] OT-P2-004 | Hub answer sync + review artifacts | `POST /api/v1/decisions/{id}/sync` and `web-studio decisions sync` pull an answered Hub ask via `conversations get`, map key/label answers, store note/summary and write verdict/status back to the exact version. Uploaded attachments are downloadable through the API and UI. Opening an HTML preview in a new tab uses the same opaque sandboxed document builder as the dock instead of a raw same-origin page.

- [x] OT-P2-005 | Revision feedback | A revision brief identifies the reviewed source and its feedback. Recheck inherited findings on the new version, preserve historical reviews and keep sibling options independent.

## 🧱 Tech Direction Snapshot

Preferred stack includes Go for the API and CLI, SQLite for the registry and HTML for proposals. The API owns the SQLite catalog and snapshot files. The CLI imports managed folders and records provenance. The browser displays the same version and evidence through an isolated preview. Review decisions remain linked to their source snapshots.

## 🤝 Dependencies & Launch Plan

Start the scenario with the Vrooli lifecycle, wait for readiness and open a seeded design or sync a managed folder. Check its entry and review thread before requesting a decision. Browser measurements require Playwright and Chromium. Lighthouse, Device Control and Notification Hub are optional. A missing adapter must be visible to reviewers.

## 🎨 UX & Branding

Show a searchable card grid with a recognizable entry preview for each redesign. Open the declared presentation directly and let the reviewer switch versions without losing the review tools. Keep authored navigation and commentary interactive. Accessibility requires keyboard control, visible focus and readable contrast on narrow screens in both themes.

**Boundaries**
- No live LPBS catalog, Stripe or production-site mutations.
- No duplicate push/scheduling/receipt engine: delivery belongs to Notification Hub.
- No fake Lighthouse scores or metrics: unavailable evidence is labelled unavailable.
