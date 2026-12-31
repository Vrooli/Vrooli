# The Manual interface

## Shared contract

The Vite entry in `ui/src/main.ts` starts the iframe bridge and spatial navigation. The scenario server serves the built application, public app identity files and the API proxy. Keep URLs relative to the mount so a tunneled installation can load its own typefaces, artwork and API.

## Scenario details

The editor uses browser scripts in `ui/public/manual`. They share a page context. The entry mounts the navigation from `ui/src/layout/ManualShell.ts` and loads the scripts in the order declared in `ui/src/manual.json` before opening the library. A failed bootstrap leaves a retry action.

| Owner | Responsibility |
|---|---|
| core.js, drawing.js, navigation.js | Dialogs, navigation, action dispatch, drawing helpers and dialogs |
| workspace.js | Hydration, catalog reconciliation, hash routes and serialized writes |
| lib.js, creation.js, activity.js | Search, board, new brands, families and activity |
| brand.js, places.js, guide.js, versions.js, delivery.js | Overview, placement scenes, guide, versions and delivery |
| engine.js and Image Tools | Flat drawing and image decomposition |
| bench.js, handles.js, layers.js, ideas.js, generation.js, refine.js | Candidate rounds, edits and layers |
| lit.js and scene.js | Lighting, animated views and measurements |
| checks.js | Five-question report and repair preview |
| files.js, formats.js, exports.js | Recipient-specific exports |
| settings.js, preferences.js, settings-storage.js | Preferences and policy |
| base.css and manual.css | Layout, local fonts, phone navigation and print-inspired theme |

A catalog projection becomes a managed record only when edited. Save compares serialized documents, excludes transient undo buffers and inferred layers, and queues writes. A failed request leaves the prior baseline intact so the next save retries it. The server preserves immutable versions separately.

Use `pnpm test` in the UI for focused behavior checks. Run [browser delivery](../QUICKSTART.md) against the production build to catch script ordering, stale assets, navigation, persistence and endpoint mismatches.
