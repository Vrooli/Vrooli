# Toolkit, Activity and owner controls

These pages open under the same library and access check as Photos and Studio. The browser resolves prompts, thumbnails, job references and confirmations only for the current session. Guest view excludes the pages. Japanese and Arabic labels, including the one-line tool descriptions and rule explanations, come from the shared UI catalog.

## Find a tool or model

- **Toolkit** at `/toolkit` groups the generated tool manifest by purpose. Search reads ordinary labels, operation names and descriptions. A card opens the shared Studio controls. A new picture uses the current settings, and a photo tool first asks for a photo. API-only operations give their command. The illustrations in `ui/src/assets/toolkit` are the small reference thumbnails from the v4.1 design. They never stand in for an actual result.
- **Models** at `/toolkit?tab=models` shows storage, installed weights and suggestions by operation, hardware fit and verdict. Only the local storage inventory can offer to pin or remove a download. Removal needs confirmation. “Tell me when space runs short” persists on this device. A low reserve or an idle candidate prompts a suggestion in Models, This computer and Activity. Protected models stay off the suggested list. First-time installation of a model that uses the managed Python environment also shows its approximate additional space on disk. The 5.3 GB estimate comes from a fresh Linux environment and varies by system. Later models share that installation. Switching a model on or off changes availability. Choosing a default changes which model a tool requests. Expert mode also exposes backend setup and blocked entries. Host tools are inspected for the requested operation. Use the backend doctor for a full inventory.
- **Learned** at `/toolkit?tab=learned` shows existing subjects, styles and helpers. An existing photo can serve as a reference. A style's sheet accepts either a new folder name or an existing one. Clearing its folder unfiles the entry. `GET /api/v1/adapters/folders` returns the owner's folder names keyed by adapter ID. A `PUT` with `id` and `folder` changes this assignment without moving files. Search includes the folder and architecture. Teach depends on the separately qualified training workflow.
- **Your tools** at `/toolkit?tab=mine` lists saved step documents. Choose a photo to start a saved tool in Studio.
- **Add** accepts a model or style source for inspection, then asks before downloading. A home installation can also register a local model path. A license or hardware warning can still prevent installation or use.

## Work and controls

**This computer** at `/computer` reads the GPU and memory probe, active jobs, model storage and protected disk reserve. An unmeasured card has no invented allocation. The spending limit is in US dollars per month. A change needs confirmation. Zero blocks charges. A higher limit never grants a service permission to run.

**Activity** at `/activity` groups held or failed work, active and queued jobs, library analysis, import repairs and history. Open a finished job to reveal a retained result or save a rating and note. Feedback on a safety decision leaves held content withheld.

`POST /api/v1/jobs/{id}/schedule` accepts an `action` of `pause`, `tonight` or `resume`. A waiting job stays in its original queue. Tonight means the next 23:00 on the computer running the service. The same gate applies to dispatch and rerouting. During execution only restartable work, such as a resumable download, can be paused. The worker releases its resources before returning to the queue. Other running work can be cancelled. Each change checks the job owner and persistence context.

**Settings** at `/settings` controls creation, selling, online use and app profiles through `/api/v1/safety/settings`. Access, face and pet detection, source folders, import history, ZIP backup, restoration and configuration transfer have their own library operations. Display choices include theme, text size, reading direction, language, motion, handedness and expert names. Owner settings cannot switch off a required cover.

**Rules** at `/rules` reads the policy rows. Try an app with `/rules?app=<id>` and change one fact to see the server's decision. The example calls `POST /api/v1/safety/decide`. Changing an example never writes a setting, authorizes payment or releases a picture.

## What changes the next choice

The record for a model and operation is private to one owner. `model_evidence` holds runs, measured profiles, ratings, comparisons and evaluation receipts. Migration 0003 folds earlier successful and failed job traces, measurements, profiles and ratings into this table. A matching trace and sample count once. Unmatched timing samples remain available for aggregate statistics. The storage manager needs cross-owner last-use information to protect shared weights.

`GET /api/v1/evidence/{operation}` reads the model preview and returns `model_id`, `reason`, `estimated_seconds`, `setup_bytes`, `wins` and `picks`. An optional `model` asks about one specific choice. A wait uses the median of duration plus queue time across up to 21 recent successful runs for that owner, operation, model and hardware tier. Zero means unknown.

A try-out at `/toolkit?tab=try` needs two ready local models for the same tool. New picture uses the same words for each pair. Cut out and Remove use three chosen photos, one per round. Remove uses Studio’s brush to mark a single selection for both repairs. The AI submit route accepts the immutable owned upload in `input_ref` and an owned selection in `mask_ref`. Each replaces the corresponding multipart file. Each round uses the same seed for both models, shuffles their order, and waits for both pictures to load. It requests no purchase, download or online fallback. Covered and private results do not appear in the comparison. After three rounds the names and totals appear.

- `POST /api/v1/evidence/pick` accepts job IDs in `left`, `right` and `winner`. An empty winner means a tie. The server checks ownership, successful output, task, distinct models, matching photo and selection or words, and shared seed. Repeating a pair never adds another vote. A tie counts for neither model.
- With only `winner`, the same endpoint records a selected Studio take as a positive preference. A manual rating or note takes precedence.
- Automatic balanced selection compares eligible local choices. An installed model comes before a missing one. Repeated execution failures count against the model. Safety refusals never count as faults. Among reliable candidates the smoothed fraction `(wins + 1) / (picks + 2)` compares owner choices. Automated comparisons have a separate history window and cannot crowd out human choices. A completed quality evaluation with promotion evidence and ordinary ratings inform ties. Explicit defaults and named choices still undergo capability, rights and execution checks. A local preference cannot move an operation to a paid service.

## Reproduce the checks

Run in `scenarios/image-tools` with the UI dependencies installed and the ordinary browser-test prerequisites.

```sh
IMAGE_TOOLS_TEST_SCRIPT="$PWD/scripts/browser/house.py" make browser-test
(cd ui && pnpm exec vitest run src/house)
(cd api && go test ./internal/{evidence,database,measures,models,jobs,jobrunner,adapters,backends} ./handlers/api/{evidence,measures} ./handlers/{adapters,jobs,models})
```

Set `IMAGE_TOOLS_TEST_SHOTS` to a directory to save desktop, phone, Japanese and Arabic captures. The disposable server checks the empty-installation case for comparisons. Component tests drive all six simulated results. API tests use synthetic job records to exercise real storage, selection, privacy, time estimates and scheduling. `TestMakerVectors` replays the eight selection cases from `core/vectors.json`. None of these fixtures require real pictures or a paid model.

## Compare two installed repair methods

For an offline check on Linux, use a host with an existing Big-LaMa 1024 export, the two classifiers named by the local safety profile, and Python with ONNX Runtime, Pillow and NumPy. Give the test the absolute path of the directory that contains the model folders. The script below uses the standard path.

```sh
IMAGE_TOOLS_TRYOUT_ROOT="$HOME/.vrooli/data/vrooli/image-tools/models" \
IMAGE_TOOLS_TEST_SCRIPT="$PWD/scripts/browser/tryout.py" make browser-test
```

The fixture copies the named files to a new catalog. It checks the export receipt and classifier hashes, loads the ONNX model and enables only the copied export. The built-in fill tool requires no install folder. The disposable API disables automatic acquisition. An absent model, missing required check or insufficient disk reserve must stop the run. Set `IMAGE_TOOLS_TEST_SHOTS` to capture screenshots and `comparison.webm`.

The browser taps once on the first illustrated cup and draws on the next two. The same Studio brush supplies both the preview and the full-size selection. The job stream reports progress until the result is ready. The browser reads each result once, checks for distinct repairs and votes for the provider that automatic selection initially passed over. Studio then opens the next repair card with that provider’s measured wait and the reason for choosing it. The script submits another repair without a model override and checks the provider and released result. The recorded choices are scripted. They test the preference mechanism and carry no claim of visual superiority.
