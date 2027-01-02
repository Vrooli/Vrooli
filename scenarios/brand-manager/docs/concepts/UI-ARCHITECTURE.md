# The Manual interface

## Shared contract

The Vite entry in `ui/src/main.ts` starts the iframe bridge, mounts navigation and supplies the editor with its request client, save queue, feedback area and asset resolver. Keep URLs relative to the mount so a tunneled installation can load its own typefaces, artwork and API.

## Scenario details

`ui/scripts/editor-module.mjs` packages the features in `ui/src/manual.json` as one versioned module. Each call to `startEditor(services)` owns the workspace, route, actions and renderers. The features still share lexical declarations within that instance. The browser window has no editor state or action registry. The shared Image Tools layer engine remains an external dependency.

| Owner under `ui/src` | Responsibility |
|---|---|
| layout | Desktop and phone navigation, accessible startup, recovery and save status region |
| api | Mounted URLs, request deadlines, cancellation, decoding and transport errors |
| features/shell | Action dispatch, dialogs, undo, navigation and element helpers |
| features/workspace | Hydration, routes, catalog reconciliation, document revisions, save serialization and recovery |
| features/library | Search, families, brand creation, activity and alert receipts |
| features/brand | Overview, placement scenes, guide, version review and approval |
| features/delivery | Installation, preview and link recovery |
| features/artwork | Flat drawing, lighting, layers, measurements and editing controls |
| features/ideas | Generation rounds, active jobs, preparation and refinement |
| features/checks | Five-question report, per-app evidence and reviewed metadata repairs |
| features/exports | File selection, rendering and download |
| features/settings | Preferences, agent permissions, backups and restores |
| styles | Layout, local fonts, phone navigation and print-inspired theme |

A catalog projection becomes a managed record only when edited. A save captures the membership and document bodies together, excluding inferred layers, undo buffers and active jobs. Only a matching write receipt and revision advance the saved baseline. A failed write pauses the queue, including background actions. See [recovery rules](../internal/ERROR-HANDLING.md).

Run `pnpm test` from the UI. Feature tests inject controlled dependencies into the selected production sources in manifest order. The [browser journeys](../internal/TESTING.md) use visible controls, API reads and actual file contents to verify integration. They should work after private variables are renamed.
