# UI architecture

The shared contract is in the [UI Architecture shared guide](/scenarios/template-manager/docs/concepts/UI-ARCHITECTURE.md);
Template Manager owns it. This file maps Book Studio's own UI. The look and
feel are in [`DESIGN.md`](../../DESIGN.md), and the per-route contract is in `experience/`.

## Sections and routes

The route table is `ui/src/app/routes.tsx`. Three sections share one shell.

| Section | Routes | Shows |
|---|---|---|
| Concepts | `/concepts`, `/concepts/:key` | Every book concept in proof; one concept in the concept view |
| Review | `/review`, `/review/:key`, `/review/ledger` | The concepts waiting for the operator, in the same concept view; the cross-book quality ledger |
| Bookshelf | `/bookshelf`, `/bookshelf/:key` | Concepts marked complete, standing on shelves; one book with lifecycle, listings, analytics sources and recorded events |

Other routes: `/revisions` (page-anchored notes and the revision bench, linked
from the reader and from Settings), `/settings`, and the template's example
`/notes` (not linked from the navigation). `/` redirects to Review when anything is waiting and to Concepts
otherwise (`ui/src/pages/HomeRedirect.tsx`). `/proofs` redirects to `/concepts`.

## Frame

`ui/src/layout/StudioShell.tsx` holds the skip link and the phone tab bar
(library `BottomNav`). `ui/src/layout/StudioFrame.tsx` lays out each page: on
desktop a sidebar with the brand, the section tabs (library `Tabs`) and the
active section's own list, beside the working surface; on a phone one pane at
a time, chosen by whether the route names an item. The section list is data in
`ui/src/layout/sections.tsx`, so the tabs and the tab bar cannot drift. The
shell is local because `AppShell` has no slot for section content; see
[`component-library-gaps.md`](../reference/component-library-gaps.md).

## Features

Each page in `ui/src/pages/` composes a frame with a feature under `ui/src/features/`.

- `concepts/`: the concept list and cover wall, and the concept view (cover directions and the page-by-page reader) that hosts the review panel.
- `feedback/`: the review panel. `ReviewSessionProvider` holds one edition's unsent message (text, verdict, ratings, marks, files) and the marking state the reader and the panel share; the draft survives leaving the view. `ReviewPanel` hosts the same thread, composer and Inputs tab as a rail beside the book or as a phone sheet with a docked bar. `MarkLayer` draws and takes marks over a page image as fractions of the image. The message contract is [`feedback-api.md`](../reference/feedback-api.md).
- `bookshelf/`: the shelf, its index, and the book detail.
- `ledger/`: the quality ledger (flags, shared causes, trust).
- `review/`: the revision bench behind `/revisions`.
- `motion/`: Rive scenes and their policy (below).
- `health/`, `notes/`: the template's health card and example domain.

## Data layer

`ui/src/api/studio.ts` types the REST responses and owns query keys; the
contract is [`concepts-and-books-api.md`](../reference/concepts-and-books-api.md).
`ui/src/hooks/useStudioData.ts` holds the query and mutation hooks, and each
write invalidates the projections it can change. The server owns every
projection; the UI does not recompute counts or review state.

## Design kit

The kit is `templates/design/book-studio-proof-desk`, selected in
`.vrooli/service.json` `generation.design`. It supplies the tokens
(`ui/src/design-tokens.css`) and the bundled Literata and Archivo fonts
(`ui/src/fonts/`).

## Motion

Rive scenes are authored in `ui/motion/` (see its README) and built by
`ui/scripts/build-motion.mjs` into `ui/src/features/motion/assets/`, with a
`manifest.json` that records each file's size and hash. The runtime is
`@rive-app/canvas`, pinned at 2.55.1. `ui/src/features/motion/policy.ts`
decides whether a scene may play, from the manifest, the "Bookshelf motion"
setting in Settings, `?motion=off|all`, reduced-motion and forced-colors
preferences, and test mode. Every scene has a complete non-Rive version (the DOM
shelf, the SVG seal) that is used whenever the policy refuses the scene or it
fails to load, so a refused scene loses nothing.

## Tests

Unit and component tests sit beside their sources. `ui/src/test-utils/studioFixtures.ts`
is the shared fetch stub: it describes a small catalogue in the server's
response shapes, so tests assert on what screens send and show. Motion scenes
do not run under test. For suites and gates, follow [`docs/internal/TESTING.md`](../internal/TESTING.md).
