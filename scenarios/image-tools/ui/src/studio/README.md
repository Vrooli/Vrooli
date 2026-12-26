# Studio and Make

[Editing guide](../../../docs/guides/studio.md) · [Visual reference](../../../../../.vrooli/work/image-tools-redesign/SPEC.md) · [Light preview measurements](../../../../../.vrooli/work/image-tools-redesign/research/experiments/effects.md)

## State and routes

**Open a photo** through `/studio/:id` or a blank canvas through `/studio/new`. Supply one of these query parameters for a particular starting point.

| Parameter | Effect |
| --- | --- |
| `picture` | Open the durable picture or draft by ID |
| `tool` | Append a card from the generated manifest |
| `adapter` | Attach that adapter to the new card |
| `saved` | Open a stored tool and ask only for its exposed settings |
| `input` | Start a picture with a stored image reference |

New entries can also pass `prompt`, `settings`, `input`, `sketch` or `assetIds` as router state. The first persisted picture replaces the entry action in the URL with `picture`. A refresh opens that revision history without repeating the action. Make accepts `collageIds` to compose the photos selected in Photos.

[useEditor.ts](useEditor.ts) owns the current selection, sheets and pointer actions. [editing.ts](editing.ts) serializes writes to the versioned steps API. When a gesture arrives during a save, the next write uses the accepted revision and keeps the newer local choices. The revision response includes the active job's queue state. Opening Jobs flushes pending edits without waiting for queued work. Only a successful render supplies final bytes. The strip, board, saved tool and batch all consume the same steps. Explicit source and reference IDs survive a copy through the remapping in [model.ts](model.ts).

## What runs where

- Light changes are computed on a cached browser preview. Crop uses a window on the prior image. Other compute previews can request a smaller render from the server. Each settled change writes a revision. The original stays in the library.
- AI and clip cards wait for an explicit run. The card uses the manifest, compatible model list and recorded timings. One requested batch of takes uses successive seeds. The active tab submits further takes after completion. Leaving the picture stops future submissions.
- The batch sheet tries three first. The active tab submits additional pictures after confirmation, keeps the before and after revision IDs and checks for intervening edits when undoing. Closing the tab loses the one-click batch undo. Each saved picture still has its own history.
- The server resolves all input references, including collage plates, masks, pose and conditioning photos. It decides whether the job may run, whose results are visible and whether a picture needs a cover. A missing required reviewer withholds the result.

## Exercise the served application

Run from `scenarios/image-tools`. The browser target supplies a compiled UI and API in a disposable installation. The photo journeys use the invented Web Studio reference set. The other two generate dark test swatches and a two-second clip. They require Playwright, Chrome and the local video tools.

```sh
(cd ui && pnpm exec vitest run src/studio)
for journey in studio studio_batch studio_make studio_clip
do
  IMAGE_TOOLS_TEST_SCRIPT="$PWD/scripts/browser/$journey.py" make browser-test || break
done
```

Set `IMAGE_TOOLS_STUDIO_PROOF` to an output directory for screenshots. The desktop journey checks every masked pixel against the same decoder, measures next-frame brightness on the real canvas and checks which of five recipes changed. The batch journey reopens a saved tool, changes its exposed control and verifies all forty versions after undo. The phone journey verifies preflight and retry on a fresh model-free install. A held result tests the gate. Proving successful generation needs a provisioned model and checker. For clips the test accepts only the specific missing-reviewer failure or a completed result. It inspects actual PNG and GIF signatures when those steps succeed.
