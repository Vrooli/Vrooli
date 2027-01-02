# Studio and Make

[Editing guide](../../../docs/guides/studio.md) · [Visual reference](../../../../../.vrooli/work/image-tools-redesign/SPEC.md) · [Light preview measurements](../../../../../.vrooli/work/image-tools-redesign/research/experiments/effects.md)

## State and routes

**Open a photo** through `/studio/:id` or a blank canvas through `/studio/new`. Supply one of these query parameters for a particular starting point.

| Parameter | Effect |
| --- | --- |
| `picture` | Open the durable picture or draft by ID |
| `tool` | Append a card from the generated manifest |
| `model` | Choose a model for the new AI card or the step selected on return from Toolkit |
| `step`, `base` | Reopen that step and apply the model choice only if the picture still has that revision |
| `adapter` | Attach that adapter to the new card |
| `saved` | Open a stored tool and ask only for its exposed settings |
| `input` | Start a picture with a stored image reference |

New entries can also pass `prompt`, `settings`, `input`, `sketch` or `assetIds` as router state. The first persisted picture replaces the entry action in the URL with `picture`. A refresh opens that revision history without repeating the action. Make accepts `collageIds` to compose the photos selected in Photos.

Photos passes a library-scoped `gallery` return point in router state. Preserve it through revision URL replacement and Toolkit links. Keep `assetIds` in selection order for batch review. The first ID is the editor source. Other eligible IDs start selected, while covered photos require a reveal and explicit selection. A two-photo swap instead sends a one-time `referenceId`. Studio checks current details before using the reference and removes the launch action once the revision is durable.

Studio and Make share [toolSearch.ts](toolSearch.ts). Add common phrases to the capability manifest’s `aliases` and run `make capability-gen`. An exact, unique tool name or alias opens its controls. Descriptive matches remain suggestions. Reopening an unfinished model step at the tail resumes it.

The `creations` list follows a draft across promotion to a library picture by its initial revision. The server includes recoverable drafts and four recent promoted pictures. Model downloads use the same review and job receipt as Toolkit. [StudioSetup.tsx](StudioSetup.tsx) stays mounted with the step and refreshes readiness when the job settles.

For an AI card declaring `likeness: yes`, the run request carries only the selected step ID in `consent_step` alongside its revision. Changing the step clears confirmation. The server projects it into that step’s admission parameters only. Recovered work can rejoin a child job. It cannot infer a new grant from history.

Opening Toolkit saves the current edits and passes a relative return path in `state.studio`. The path contains IDs only. A model choice never starts a render. Links out to Activity use the exact child job ID. The reverse lookup, `GET /steps?job_id=…`, reads the latest picture head belonging to that owner. Each submission has a separate poll cache entry so a retry cannot inherit its predecessor’s failure.

[useEditor.ts](useEditor.ts) owns the current selection, sheets and pointer actions. [editing.ts](editing.ts) serializes writes to the versioned steps API. When a gesture arrives during a save, the next write uses the accepted revision and keeps the newer local choices. The revision response includes the active job's queue state. Opening Jobs flushes pending edits without waiting for queued work. Only a successful render supplies final bytes. The strip, board, saved tool and batch all consume the same steps. Explicit source and reference IDs survive a copy through the remapping in [model.ts](model.ts).

## Editing settings

Studio, saved tools and Toolkit share [SettingsList.tsx](SettingsList.tsx). The manifest supplies the options, wire types, numerical limits and units. Keep small choice sets directly selectable and use the same physical grid for placement in every writing direction. The active placement follows the geometry operations. Fill needs two dimensions, and explicit crop offsets take precedence over an anchor.

Range gestures update previews immediately. Exact numeric entry stays in the field until Enter or blur so that typing a seed or dimension cannot submit each prefix as a separate revision. Escape cancels the draft. Invalid values show the allowed interval and increment and revert on blur. [SettingsList.test.tsx](SettingsList.test.tsx) covers these interactions against the generated tools.

## What runs where

The scheduler exposes the last capacity refusal through `ActiveJob.shortfall` (bytes for memory, millicores for CPU). Use `waiting_since` for elapsed time across retries. Re-read both fields on every update so a previous shortage disappears as work advances.

Clip controls display seconds for the trim range. The capability metadata defines the conversion to integer milliseconds on the wire. The frame list stays in milliseconds.

- Light changes are computed on a cached browser preview. [CropFrame.tsx](CropFrame.tsx) reads the dimensions of this step’s input. Moving the crop or a corner edits a local rectangle. Confirming it writes one change. A sketch has its own history until confirmed. Other compute previews can request a smaller render from the server. Each settled change writes a revision. The original stays in the library.
- Server preview queries cancel superseded gestures and keep prior pixels only within the same library, source, operation and size. The engine checks access before reusing a reduced source. Text overlays wait for the reviewed render. A quick edit can report `review_stage` without a queue job.
- Region selection posts a single `input_ref` or one uploaded image to `/selection/segment`. The stored reference requires an owner session. `canMask` governs both the step menu and the selected-area shelf. A tool switch cancels selection.
- AI and clip cards wait for an explicit run. The card uses the manifest, compatible model list and recorded timings. One requested batch of takes uses successive seeds. The active tab submits further takes after completion. Leaving the picture stops future submissions.
- The batch sheet tries three first. The active tab submits additional pictures after confirmation, keeps the before and after revision IDs and checks for intervening edits when undoing. Closing the tab loses the one-click batch undo. Each saved picture still has its own history.
- The server resolves all input references, including collage plates, masks, pose and conditioning photos. It decides whether the job may run, whose results are visible and whether a picture needs a cover. A missing required reviewer withholds the result.
- A stored tool or a batch never supplies permission for online processing, spending, setup, private material, license terms or likeness use. [authority.go](../../../api/internal/steps/authority.go) enforces the server boundary. Keep the equivalent transfer logic in [model.ts](model.ts) aligned with it. Confirmations on a clip card expire on change or submission. A batch skips pictures with unfinished work and keeps existing finished model results by reference.

## Exercise the served application

Run from `scenarios/image-tools`. The browser target supplies a compiled UI and API in a disposable installation. The recovery journey draws a synthetic cup in memory and runs on phone and desktop. It checks Toolkit return, sketch pixels and undo, a manual crop against the source bytes, the Activity lookup and a conflicting write. The other photo journeys use the invented Web Studio reference set. The journeys require Playwright, Chrome, Pillow and the local video tools.

```sh
(cd ui && pnpm exec vitest run src/studio)
for journey in studio_recovery studio studio_batch studio_make studio_clip
do
  IMAGE_TOOLS_TEST_SCRIPT="$PWD/scripts/browser/$journey.py" make browser-test || break
done
```

Set `IMAGE_TOOLS_STUDIO_PROOF` to an output directory for screenshots. The desktop journey checks every masked pixel against the same decoder, measures next-frame brightness on the real canvas and checks which of five recipes changed. The batch journey reopens a saved tool, changes its exposed control and verifies all forty versions after undo. The phone journey verifies preflight and retry on a fresh model-free install. A held result tests the gate. Proving successful generation needs a provisioned model and checker. For clips the test accepts only the specific missing-reviewer failure or a completed result. It inspects actual PNG and GIF signatures when those steps succeed.
