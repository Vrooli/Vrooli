# Web Studio

One workspace for **all** web and app design work: landing pages, app pages, page sets, components, component sets, one-offs and noninteractive screenshot studies. Exact versions, sandboxed live or still previews, measured capture evidence, generation inputs, findings, feedback and operator decisions through Notification Hub.

Design reference and critique history live in `~/.vrooli/work/web-studio/` (`mockups/v2/` is the visual proposal; this scenario is the operational Phase 1 implementation).

## Permanent exposure

- Route: `https://web-studio.itsagitime.com`
- Tunnel Manager route: `web-studio` · `TIER_CORE` · enabled · local port `20420` (fixed in `.vrooli/service.json`)
- Ingress + DNS managed by Tunnel Manager; `/health` external probe is UP. The app stays behind the host Cloudflare Access gate (302 to login when unauthenticated), same as other Vrooli UIs; only `/public/*` assets are eligible for the narrow Access bypass.

## What runs

- **Go API** (`api/`) — SQLite index + immutable version snapshots under the canonical data class root, REST API, snapshot preview server (path-confined, CORS), capture orchestrator, decision composer and Notification Hub CLI bridge.
- **UI** (`ui/`) — design-system workspace served on `UI_PORT`; proxies `/api` and `/preview` to the API so sandboxed `srcdoc` previews and Rive/advanced HTML load same-origin. Light/dark, responsive to 320px.
- **CLI** (`cli/`) — `web-studio` for querying, opening folders/assets, capturing, reviewing, exporting feedback and originating decisions.
- **Capture adapter chain** (`api/internal/studio/capture.py`, `lighthouse.go`, `browser_evidence.go`) — embedded headless Chromium via Playwright measures LCP/FCP/CLS/long tasks, payload bytes, overflow at 1440/390/320, tap targets, placeholder copy, reduced-motion, assets, document/heading/alt/control-name checks and screenshots. The Lighthouse CLI adapter appends real desktop/mobile category scores when installed (otherwise labelled unavailable, never faked). The optional Device Control adapter records native Device Control execution/artifact evidence over its private owner socket and reports why when it is not. Adapter capability is visible under `server.capture.adapters` in `/api/v1/overview`; `performance-health` remains the scenario-level perf authority.

## Ownership boundaries

| Concern | Owner |
|---|---|
| Projects, works, exact version snapshots/hashes, findings, feedback, markups/attachments, generation inputs, decisions record | **web-studio** |
| Ask delivery, device pushes, expiry/defaults, receipts, phone answer transport | **notification-hub** |
| UX decision presentation contract and fidelity labels (`present-ux-decisions`) | **experience-engineering** research topic |
| Version capture evidence (browser checks, screenshots, optional Lighthouse) | capture adapter here; `performance-health` / Device Control remain owners for fleet/scenario audits |
| Production pages/catalog/Stripe | target scenarios (LPBS, system-monitor, prompt-manager, web-console) |

Web Studio composes the decision page/packet, calls `notification-hub conversations ask` (with `--explainer`, `--packet`, options, recommendation) when delivery is requested, and stores the returned ask id. Answers recorded in Web Studio write the verdict back to the exact version's feedback and set its status to `reviewed`.

## Quick start

```bash
cd scenarios/web-studio
make start            # builds API/UI, installs CLI, seeds real workspace assets on first run
make status
make test
make open

# CLI (automatically finds the running API through the Vrooli control plane)
web-studio init "My redesign" --project "Design work"   # scaffold a managed work folder
web-studio works sync                                   # snapshot changed work folders as exact versions
web-studio works list
web-studio work open <folder-or-image> --title "My page" --project "Design work" --artifact html --scope page --label v1
web-studio versions upload <work-id> <archive.zip> --label v2 --notes "what changed"
web-studio capture <work-id> <label>
web-studio metrics <work-id>
web-studio findings add <work-id> <label> --title "..." --severity high --facet Truth
web-studio feedback record <work-id> <label> --verdict Promising --notes "..."
web-studio decisions request <work-id> <label> --template ux-redesign \
  --question "..." --recommendation "..." --rationale "..." --send --dry-run
web-studio decisions sync <decision-id>
```

Seeded works come from real assets already in this checkout/workspace (one **Vrooli Business Suite — redesign** work — the audit's `proposed/` landing plus its app chapter pages, shared pricing component and hero studies as versions of the single redesign — and the Web Studio proposal mockup). They are registered from `api/internal/studio/seed.json`; paths that do not exist are skipped, and seeding is idempotent by title.

## The work inbox (frictionless ingest)

Agents and the operator create UX work by dropping a folder into Web Studio's own store, then syncing — no hand-written API calls. A work is one redesign (its pages, components and studies are versions of that one work); the folder is the single home for the work's source. Ask the studio for the folder instead of guessing the path:

```bash
web-studio init "Personal Planner redesign" --project "Personal Planner" --target personal-planner
# -> created work folder <runtime-home>/data/vrooli/web-studio/works/personal-planner-redesign
```

```
<runtime-home>/data/vrooli/web-studio/works/<work-id>/
  work.json      # optional: title, project, target, artifact, scope, entry, label, notes
  index.html     # the presentation entry point (or the first .html, or the first image)
  …assets…
```

```bash
web-studio works submit ~/Downloads/landing-export --title "Pricing page redesign" --project "Growth"
web-studio works sync            # snapshot every changed folder as a new exact version (idempotent by content)
web-studio works sync --watch    # poll and sync on drop, so edits go live without a manual step
web-studio works sync --dry-run  # report what would change
web-studio versions update <work-id> <label> <path>   # amend an unreviewed version in place (not a v1.1)
web-studio works primary <work-id> <label>            # declare the work's entry point / card visual
web-studio work open <path> --capture                 # snapshot then capture (thumbnail + measured evidence)
web-studio versions add <work-id> <path> --capture
```

`init` scaffolds a folder with `work.json` and an entry `index.html` from a bundled template; the entry point is the presentation page (the page that presents the options), not necessarily the artifact. Four templates ship: `presentation` (default; a page of option cards), `review-shell` (a top-bar version/state switcher + a "what changed" sidebar + a stage, with `data-ws-region` markers), `before-after` (a draggable wipe slider between today and the proposal) and `gallery` (one component across many states). When a version's entry declares `data-ws-region`, the review rail gains a **What changed** tab that renders the marked non-stage layers from the version's own HTML, overriding only the `--ws-*` color/typography tokens. `works sync` resolves the entry (`work.json` `entry`, else `index.html`, else the first HTML, else the first image), snapshots the folder as one exact version through the same store the UI reads, and records the mapping in `works/.index.json`. An unchanged folder is never re-snapshotted, so one work folder hosts every version instead of the whole tree being copied per version. `works submit` normalizes a submitted export first: it descends a single wrapper directory and drops `__MACOSX`, `.DS_Store` and `._*` noise. `versions update` re-snapshots an existing version under the same label while it has no verdict and no bound decision; a reviewed version is immutable. Versions order by semantic version (`v4.1` above `v4`). A work can be **archived** (`works archive`, hidden from the default grid, sidebar, reviews and quality, record kept) or permanently **deleted** (`works delete --yes`); the Works page is a flat card grid with an `Archived` filter. The `works` folder is a declared storage entry (`data` class, never auto-pruned).

## API surface

`GET /health` · `GET /api/v1/overview` (includes capture adapters, unified `reviews` + `reviewSummary`) · `GET /api/v1/reviews` (unified review stream with optional ask) · `GET/POST /api/v1/projects` · `GET/POST /api/v1/works` · `POST /api/v1/works/open` · `GET/PATCH /api/v1/works/{id}` (archive via `{archived:true}`, set `primaryLabel`) · `DELETE /api/v1/works/{id}` · `POST /api/v1/works/{id}/versions` · `PUT /api/v1/works/{id}/versions/{label}` (amend an unreviewed version in place) · `POST /api/v1/works/{id}/versions/upload` (multipart zip/HTML/image) · `GET /api/v1/works/{id}/metrics` · `GET /api/v1/works/{id}/compare` · `GET /api/v1/versions/{id}` (includes `feedback.entries`) · `POST /api/v1/versions/{id}/capture` · `PUT /api/v1/versions/{id}/inputs` · `POST/PATCH findings` · `PUT feedback` · `POST /api/v1/versions/{id}/feedback/entries` (append-only thread entry; optional verdict/ratings/markups/attachments) · `POST /api/v1/versions/{id}/feedback/attachments` (draft upload) · `POST attachments` / `GET attachments/{aid}` / `DELETE attachments/{aid}` · `GET thumbnail/capture artifacts` · `GET/POST /api/v1/decisions` (compatibility aliases for asks), `POST answer` (accepts optional body/ratings/markups/attachments and writes one feedback entry), `POST send`, `POST sync`, `GET page` · `GET /api/v1/review-queue` (legacy), `GET /api/v1/quality`, `POST seed` · `GET /preview/{versionID}/{path...}`.

Preview requests are confined to the snapshot directory; traversal returns 404/400. The UI wraps HTML in an opaque sandboxed `srcdoc` with a `<base>` URL and CSP allowing inline scripts + `'wasm-unsafe-eval'` (the Web Console file-viewer pattern), so Rive and other advanced HTML run without relaxing the host page. Opening a preview in a new tab uses `preview-view.html`, which applies the same shared sandboxed document builder instead of exposing raw snapshot HTML on the UI origin.

## Quality ledger

`GET /api/v1/quality` and `#/quality` are derived only from exact-version records: skills come from finding owner attributions and recorded input traces (`skills` or a `kind: "skills"` block), trust exists only after a recorded operator verdict on an attributed version, score is the mean recorded verdict (Approve 10 · Promising 6 · Needs work 2) minus open attributed finding penalties (blocker 2.5 · high 1.5 · medium 0.75 · low 0.25), facets use actual finding labels with open/total counts, and the fix queue links each open finding to its work/version. `decisions sync` reads Hub with `notification-hub conversations get --json` and writes answered asks back to the exact version.

## Storage & data

- Canonical data root: `~/.vrooli/data/vrooli/web-studio` (variant-aware via api-core/storage; lifecycle `SCENARIO_DATA_DIR` is deliberately ignored so snapshots never mutate the source tree/source identity).
- `web-studio.db` — SQLite index (projects, works, versions, captures, findings, feedback, inputs, decisions).
- `versions/<version-id>/` — immutable copied snapshot of the registered folder/asset; previews read only from here.
- `captures/<version-id>/` — screenshots/thumb from the real capture run.
- `decisions/<decision-id>/` — composed explainer HTML and generated packet brief.
- `attachments/<version-id>/` — uploaded review files.

## UI routes

`#/works` (a flat card grid — one card per redesign, no project sections; filter/search/sort, an area filter and an `Archived` filter; a card opens the work's entry version directly, and the version breadcrumb returns to the work overview) · `#/work/:id` (versions + concept; archive/delete the work here) · `#/work/:id/:label` (Canvas Desk: preview canvas + annotations + resizable review rail; full HTML reviews have **Input / Results / Feedback**, image versions have **Input / Feedback** with a findings disclosure, decision versions have **Input / Decision** reusing the same review thread + composer with a pinned ask card and no capture action) · `#/work/:id/compare` · `#/reviews` (unified Review queue + Decisions: `All / Needs answer / In review / Decided`, search, master-detail focus panel with live preview, compact ask/recommendation/quick answer options and secondary Hub page modal; legacy `#/decisions` and `#/review-queue` redirect to filtered Reviews) · `#/quality` (derived ledger) · `#/system` (How it works: the loop across compose → ground → snapshot → capture → review → decide → climb, the assembled context stack, the ownership map, capture-adapter capability and an evidence-named maturity read). Ratings are not a page: they live in the Feedback/Decision composer and are attached only when a slider is moved. Version pages collapse the global sidebar to an icon rail; new version supports zip/HTML/image upload; uploaded files are downloadable from Feedback threads. ⌘K palette, light/dark/system theme, reduced-motion handling, mobile details/preview switch.

## Tests

```bash
cd api && GOWORK=off go test ./...
cd cli && GOWORK=off go test ./...
node --check ui/src/app.js
```

API tests cover the exact-version lifecycle (snapshot, preview + traversal refusal, finding lifecycle, feedback persistence, image evidence, decision answer write-back), append-only feedback entries with optional verdict/ratings/annotations/attachments + legacy backfill, zip/HTML/image uploads with zip-slip refusal, derived quality ledger, Hub answer sync, attachment download, Lighthouse report parsing/merging and Device Control adapter probe/capture. Live checks are recorded in `~/.vrooli/work/web-studio/VALIDATION.md`.
