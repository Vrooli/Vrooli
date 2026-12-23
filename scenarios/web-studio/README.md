# Web Studio

One workspace for **all** web and app design work: landing pages, app pages, page sets, components, component sets, one-offs and noninteractive screenshot studies. Exact versions, sandboxed live or still previews, measured capture evidence, generation inputs, findings, feedback and operator decisions through Notification Hub.

## Request a design

Open [New work](http://localhost:20420/#/commission) or **Request version** on an exact version. Describe the task, set constraints, or combine both. Project accepts a new name. The target can be external or left blank. Use **Design decisions** to set broad direction, specify a detail or add a custom decision. References are opt-in. Use the version picker, a Fieldwork seed, or **Use in brief** in the Design Library. Say what to borrow from each.

Drafts stay in this browser when storage is available. **Save brief** stores an assignment under **Saved briefs** on the work. Saving does not dispatch a job. Give the copied instructions to a Vrooli agent, who can [compose from the saved request](cli/requests.md). A revision carries the exact predecessor and its review. Use **Upload version** for an existing artifact.

## How it works

[How it works](http://localhost:20420/#/system) follows a trail guide from brief to revision and verification. In Explore, keep the illustration or shuffle the seed. **Open studio** carries the current direction into the editor. Open **Motion & touch** for the motion policy. Use **More** for comparison, research, feedback and exports.

[Design library](http://localhost:20420/#/library) indexes the shared aesthetic records, kits, archetypes, Fieldwork controls, tagged active core design skills and studies. Records that have a compatible Fieldwork option can be opened in the current draft. Every record can be attached to a brief.

In a work, **All versions** shows thumbnails and local creation times, newest first. Sequence numbers reflect insertion order within that work and break timestamp ties. **Branches** follows recorded revision links. A missing parent starts a separate tree. Keep using `--from work--label` for revisions. Folder structure is independent of history.

**View brief** offers the decision file for the current direction. A visit to [Workspace evidence](http://localhost:20420/#/system/evidence) or the library preserves the exercise. Download before opening a work or reloading. To use those choices in a managed work folder, supply your own task in `brief.md` and run the following command.

```sh
web-studio inputs compose . fieldwork --brief brief.md --decisions decisions.json
```

Workspace evidence and the Input tab of a saved version show its recorded decisions, including origins and sources. The live record is separate from the exercise. Use version feedback for durable reviews.

The UI build stages the shared registry, research and design policies, references, templates and licensed fonts through `ui/scripts/fieldwork.mjs`. The trail presets and renderer live in `ui/src/fieldwork/`. No work folder or personal review history is required for the build. With Python Playwright, Chromium, the CLI and a running local Studio, run `python3 ui/tests/fieldwork_browser.py http://localhost:20420` to exercise the page and the CLI handoff in a temporary directory.

## See a page at another screen size

The preview has a size menu: this screen, phone, tablet, laptop, desktop and large. The page is laid out at the chosen size and scaled to fit, so a phone can show the real desktop version. Pinch or use the zoom buttons to look closer, and drag to move. **Tall** shows more of the page at once.

## Show real product components

[Product pieces](tools/product-pieces/README.md) compiles a scenario's own components into a script a design page can load. Use it instead of redrawing an interface.

## Permanent exposure

- Route: `https://web-studio.itsagitime.com`
- Tunnel Manager route: `web-studio` · `TIER_CORE` · enabled · local port `20420` (fixed in `.vrooli/service.json`)
- Ingress + DNS managed by Tunnel Manager; `/health` external probe is UP. The app stays behind the host Cloudflare Access gate (302 to login when unauthenticated), same as other Vrooli UIs; only `/public/*` assets are eligible for the narrow Access bypass.

## What runs

- **Go API** (`api/`) — SQLite index + immutable version snapshots under the canonical data class root, REST API, snapshot preview server (path-confined, CORS), capture orchestrator, decision composer and Notification Hub CLI bridge.
- **UI** (`ui/`) — design-system workspace served on `UI_PORT`; proxies `/api` and `/preview` to the API so sandboxed `srcdoc` previews and Rive/advanced HTML load same-origin. Light/dark, responsive to 320px.
- **CLI** (`cli/`) — `web-studio` for querying, opening folders/assets, capturing, reviewing, exporting feedback and originating decisions.
- **Capture adapter chain** (`api/internal/studio/capture.py`, `lighthouse.go`, `browser_evidence.go`) — embedded headless Chromium via Playwright measures LCP/FCP/CLS/long tasks, payload bytes, overflow at 1440/390/320, tap targets, placeholder copy, reduced-motion, assets, document/heading/alt/control-name checks and screenshots. For a page set it also opens every linked page in the same folder (up to 12) and names what is wrong on each. `Section variety` warns when small lines above headlines and two-tone headlines both dominate; one repeated habit is only noted. `Reading load` counts paragraph words under each headline and warns when the opening, or half the sections, run past 15. The Lighthouse CLI adapter appends real desktop/mobile category scores when installed (otherwise labelled unavailable, never faked). The optional Device Control adapter records native Device Control execution/artifact evidence over its private owner socket and reports why when it is not. Adapter capability is visible under `server.capture.adapters` in `/api/v1/overview`; `performance-health` remains the scenario-level perf authority.

## Ownership boundaries

| Concern | Owner |
|---|---|
| Projects, works, exact version snapshots/hashes, findings, feedback, markups/attachments, generation inputs, decisions record | **web-studio** |
| Ask delivery, device pushes, expiry/defaults, receipts, phone answer transport | **notification-hub** |
| UX decision presentation skill and fidelity labels (`present-ux-decisions`) | **prompt-manager** skill store (Web Studio owns the `ux-decision` entry template) |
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
web-studio versions source <work-id> <label> [file]  # read a published snapshot file through Web Studio
web-studio capture <work-id> <label>
web-studio metrics <work-id>
web-studio findings add <work-id> <label> --title "..." --severity high --facet Truth
web-studio feedback record <work-id> <label> --verdict Promising --notes "..."
web-studio decisions request <work-id> <label> --template ux-redesign \
  --question "..." --recommendation "..." --rationale "..." --send --dry-run
web-studio decisions sync <decision-id>
web-studio reviews --json
web-studio settings reviews get --json
web-studio settings notifications get --json
web-studio review-payload <work-folder> [--work <deliverable-id>] --json
```

Use the CLI for Web Studio operations. It discovers the local API through the Vrooli control plane; avoid hand-building HTTP requests to the scenario port. Review and notification settings also support `set` with explicit values; see `web-studio help` for flags.

Seeded works come from real assets already in this checkout/workspace (one **Vrooli Business Suite — redesign** work — the audit's `proposed/` landing plus its app chapter pages, shared pricing component and hero studies as versions of the single redesign — and the Web Studio proposal mockup). They are registered from `api/internal/studio/seed.json`; paths that do not exist are skipped, and seeding is idempotent by title.

## Reviewing and handing off work

Open Works to see previews, titles and work status. A work opens its primary version directly. Use the information button for metadata, saved briefs and upload or archive actions. Compare and Request version both preserve the selected version. Browser measurements live under Results.

The status picker records delivery progress independently from feedback on each version. Draft and In review are inferred until a stage is saved. Revising, Implementing, Partially delivered and Complete are explicit choices. Copying a handoff prompt leaves progress unchanged. An approved design can still need implementation. New feedback never silently reopens completed work.

Visible gallery, review and version screens check for changes every ten seconds. A version stays pinned while other versions arrive. Replacing the selected snapshot reloads its preview and leaves any feedback draft available for review. Sync managed files with `web-studio works sync` or run the watcher to publish edits.

Settings controls automatic Notification Hub delivery for new work, updates and agent decisions across the studio. All three default on. Work alerts are best effort. A decision saved with failed delivery retains its ID for inspection and explicit retry. Use `web-studio decisions request` with `--dry-run` for validation or `--record-only` to keep a request local. A normal request follows Settings. Sync replies using `web-studio decisions sync <decision-id>`.

## Managed proposals

Start with `web-studio works list`. Use `--archived` for retired designs and `--all` for the complete inventory. Each work opens its declared presentation. Continue with `web-studio works resume <work-id> --json` to get the active folder. Choose a starting point with `web-studio templates` and follow [managed folders](docs/managed-folders.md) for imports, custom entries and independent page histories. [The schema](docs/work.schema.json) describes the optional manifest.

```sh
web-studio init "Planner redesign" --project Planner --template review-shell --json
# Use the returned path as $folder. Prepare the brief and grounding outside the preview.
web-studio inputs compose "$folder" presentation --brief brief.md --grounding proposal.json --agent Codex
# Use the printed prompt and edit the presentation in the folder.
web-studio works sync planner-redesign --dry-run --json
web-studio works sync planner-redesign
web-studio capture planner-redesign presentation
web-studio brief planner-redesign presentation
```

The Input tab distinguishes a direct import from a recorded prompt. Only include reviewable text. The .studio directory stays outside preview files, but its inputs are visible via the API. The system page shows actual prompt blocks and evidence coverage for active works. The Quality page identifies matching open findings across active works by title, facet and owner. Confirm the cause before applying a shared change. See [revision feedback](docs/REVISION-FEEDBACK.md) for carrying evidence forward.

Each named snapshot can be amended until reviewed. `versions update` is available for a direct amendment. Reviewed work stays available under its original label. Use `works archive` to retire a design while retaining evidence.

## API surface

`GET /health` · `GET /api/v1/overview` (includes capture adapters, unified `reviews` + `reviewSummary`) · `GET /api/v1/reviews` (unified review stream with optional ask) · `GET/POST /api/v1/projects` · `GET/POST /api/v1/works` · `POST /api/v1/works/open` · `GET/PATCH /api/v1/works/{id}` (archive via `{archived:true}`, set `primaryLabel`) · `DELETE /api/v1/works/{id}` · `POST /api/v1/works/{id}/versions` · `PUT /api/v1/works/{id}/versions/{label}` (amend an unreviewed version in place) · `POST /api/v1/works/{id}/versions/upload` (multipart zip/HTML/image) · `GET /api/v1/works/{id}/metrics` · `GET /api/v1/works/{id}/compare` · `GET /api/v1/versions/{id}` (includes `feedback.entries`) · `POST /api/v1/versions/{id}/capture` · `PUT /api/v1/versions/{id}/inputs` · `POST/PATCH findings` · `PUT feedback` · `POST /api/v1/versions/{id}/feedback/entries` (append-only thread entry; optional verdict/ratings/markups/attachments) · `POST /api/v1/versions/{id}/feedback/attachments` (draft upload) · `POST attachments` / `GET attachments/{aid}` / `DELETE attachments/{aid}` · `GET thumbnail/capture artifacts` · `GET/POST /api/v1/decisions` (compatibility aliases for asks), `POST answer` (accepts optional body/ratings/markups/attachments and writes one feedback entry), `POST send`, `POST sync`, `GET page` · `GET /api/v1/review-queue` (legacy), `GET /api/v1/quality`, `POST seed` · `GET /preview/{versionID}/{path...}`.

Preview requests are confined to the snapshot directory; traversal returns 404/400. The UI wraps HTML in an opaque sandboxed `srcdoc` with a `<base>` URL and CSP allowing inline scripts + `'wasm-unsafe-eval'` (the Web Console file-viewer pattern), so Rive and other advanced HTML run without relaxing the host page. Opening a preview in a new tab uses `preview-view.html`, which applies the same shared sandboxed document builder instead of exposing raw snapshot HTML on the UI origin.

## Quality ledger

[Folio and Library Lab](docs/folio.md) cover specimen reviews, experiment scheduling and resource attribution. `GET /api/v1/quality` reports finding owners, historical skill associations and revision-specific repairs. `GET /api/v1/evidence` separates confirmed task assessments from showcase evidence. `decisions sync` reads Hub with `notification-hub conversations get --json` and writes answered asks back to the exact version.

## Storage & data

- Canonical data root: `~/.vrooli/data/vrooli/web-studio` (variant-aware via api-core/storage; lifecycle `SCENARIO_DATA_DIR` is deliberately ignored so snapshots never mutate the source tree/source identity).
- `web-studio.db` — SQLite index (projects, works, versions, captures, findings, feedback, inputs, decisions).
- `versions/<version-id>/` — immutable copied snapshot of the registered folder/asset; previews read only from here.
- `captures/<version-id>/` — screenshots/thumb from the real capture run.
- `decisions/<decision-id>/` — composed explainer HTML and generated packet brief.
- `attachments/<version-id>/` — uploaded review files.

## UI routes

`#/works` (a flat card grid — one card per redesign, no project sections; filter/search/sort, an area filter and an `Archived` filter; a card opens the work's entry version directly, and the version breadcrumb returns to the work overview) · `#/work/:id` (versions + concept; archive/delete the work here) · `#/work/:id/:label` (Canvas Desk: preview canvas + annotations + resizable review rail; full HTML reviews have **Input / Results / Feedback**, image versions have **Input / Feedback** with a findings disclosure, decision versions have **Input / Decision** reusing the same review thread + composer with a pinned ask card and no capture action) · `#/work/:id/compare` · `#/reviews` (unified Review queue + Decisions: `All / Needs answer / In review / Decided`, search, master-detail focus panel with live preview, compact ask/recommendation/quick answer options and secondary Hub page modal; legacy `#/decisions` and `#/review-queue` redirect to filtered Reviews) · `#/quality` (derived ledger) · `#/system` (Fieldwork) · `#/system/evidence` (workspace evidence). Ratings are not a page: they live in the Feedback/Decision composer and are attached only when a slider is moved. Version pages collapse the global sidebar to an icon rail; new version supports zip/HTML/image upload; uploaded files are downloadable from Feedback threads. ⌘K palette, light/dark/system theme, reduced-motion handling, mobile details/preview switch.

## Tests

```bash
cd api && GOWORK=off go test ./...
cd cli && GOWORK=off go test ./...
node --check ui/src/app.js
```

API tests cover the exact-version lifecycle (snapshot, preview + traversal refusal, finding lifecycle, feedback persistence, image evidence, decision answer write-back), append-only feedback entries with optional verdict/ratings/annotations/attachments + legacy backfill, zip/HTML/image uploads with zip-slip refusal, derived quality ledger, Hub answer sync, attachment download, Lighthouse report parsing/merging and Device Control adapter probe/capture. Live checks are recorded in `~/.vrooli/work/web-studio/VALIDATION.md`.

See [design inputs](design-inputs/README.md) for research modes, named creative choices, compatibility rules and reproducible sampling.
