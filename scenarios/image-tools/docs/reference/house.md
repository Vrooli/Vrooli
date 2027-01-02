# Toolkit, Activity and owner controls

These pages open under the same library and access check as Photos and Studio. The browser resolves prompts, thumbnails, job references and confirmations only for the current session. Guest view excludes the pages. Japanese and Arabic labels, including the one-line tool descriptions and rule explanations, come from the shared UI catalog.

## Jump to an action

Use **Ctrl K** or **⌘ K** from the library, or open **Settings → Quick actions**. Search for a tool, import, Activity or an owner setting. Use the arrow keys and Enter to open a result. Escape returns to the current view. The shortcut stays out of a photo, Studio, Guest view and open dialogs.

The small activity indicator follows running work as you move between pages. It opens the job, or the list when several are active. A completed download refreshes model choices even if you have left the setup sheet. Activity keeps the full history.

## Find a tool or model

- **Toolkit** at `/toolkit` groups the generated tool manifest by purpose. Search reads ordinary labels, operation names and descriptions. A card opens the shared Studio controls. A new picture uses the current settings, and a photo tool first asks for a photo. API-only operations give their command. The illustrations in `ui/src/assets/toolkit` are the small reference thumbnails from the v4.1 design. They never stand in for an actual result.
- **Models** at `/toolkit?tab=models` lists local files, suggestions and the rest of the catalog. The tool filter asks the operation picker which models this computer can run, including indirect techniques and their limitations. Selecting a row shows setup, memory and commercial-use requirements. Expert mode includes technical evidence, backend setup and blocked entries.
- **Learned** at `/toolkit?tab=learned` shows existing subjects, styles and helpers. An existing photo can serve as a reference. A style's sheet accepts either a new folder name or an existing one. Clearing its folder unfiles the entry. `GET /api/v1/adapters/folders` returns the owner's folder names keyed by adapter ID. A `PUT` with `id` and `folder` changes this assignment without moving files. Search includes the folder and architecture. Teach depends on the separately qualified training workflow.
- **Your tools** at `/toolkit?tab=mine` lists saved step documents. Choose a photo to start a saved tool in Studio.
- **Add** accepts a model or style source for inspection, then asks before downloading. Personal local mode can also register an existing model path. Imported add-ons show their compatibility status separately from download progress. A license or hardware warning can still prevent installation or use.

### Set up, try and manage a model

Use `/toolkit?tool=<id>` to open a tool, `/toolkit?tab=models&operation=<operation>&model=<id>` for one model and tool, or `/toolkit?tab=learned&adapter=<id>` for a style or helper. Dismissing the sheet keeps the search. Studio can carry the active picture and step through setup, then apply the chosen model to that step.

1. Select **Get** on a row to review the transfer. The sheet estimates model files, temporary storage and the first shared Python environment. That last estimate comes from a fresh Linux installation and can vary by system. The available figure excludes the disk reserve. Confirm in the sheet to start work. A source that needs manual setup shows instructions under **Details**.
2. Follow the job in the sheet or open it in **Activity**. You can close the sheet while it runs. The available controls depend on whether the worker can pause or resume that job. Cancellation asks first. After a failed setup, review the requirement before retrying.
3. **Check installation** revalidates an installed model after confirmation. It can fetch missing files. The operation picker reports readiness again after the job finishes. Runtime checks and rights can still prevent use.
4. **Always use for this tool** sets a default for one operation. **Choose automatically** releases it. **Available for work** controls the model across operations. **Follow catalog settings** clears an availability override.
5. **Keep** protects a download. **Free up space** lists eligible downloads for selection and review. Confirm the total to remove only the selected files. The server rechecks protections and reports skipped items. Removing a local reference leaves the original file where it was. **Tell me when space runs short** saves the warning preference on this device.

## Work and controls

**This computer** at `/computer` reads the GPU and memory probe, active jobs, model storage and protected disk reserve. An unmeasured card has no invented allocation. Current jobs link to Activity and include online work and downloads. A job’s presence here says nothing about which device is handling it. The spending limit is in US dollars per month. A change needs confirmation. Zero blocks charges. A higher limit never grants a service permission to run.

**Spending** at `/computer#spending` separates provider-reported costs from estimates for unfinished work. The monthly period begins at midnight UTC on the first. The page shows the next reset in your time zone. The installation can apply a lower per-job or rolling daily limit. A missing ledger prevents paid work. Check with the provider for the final bill.

Use **Set another limit** to enter an amount, then **Apply**. If a second device changed the limit, compare the current amount with your entry. **Keep current limit** closes the sheet without a write. **Use my limit** applies the draft to the refreshed settings. Buying a [household license](license.md) does not change these amounts.

**Activity** at `/activity` groups held or failed work, active and queued jobs, library analysis, import repairs and history. A link to `/activity?job=<id>` opens one job even beyond the loaded history. Open a finished job to reveal a retained result or analysis report, or save a rating and note. A saved edit opens its latest revision in Studio. A failed download can retry that specific model or adapter, or link to the existing download. Review setup and spending failures in their respective controls before trying again. Feedback on a safety decision leaves held content withheld. For an interrupted import, choose the folder again if Activity offers it. A category issue can open the already imported photo. A missing source folder, unsupported file or size limit calls for correcting the source first.

`POST /api/v1/jobs/{id}/schedule` accepts an `action` of `pause`, `tonight` or `resume`. A waiting job stays in its original queue. Tonight means the next 23:00 on the computer running the service. The same gate applies to dispatch and rerouting. During execution only restartable work, such as a resumable download, can be paused. The worker releases its resources before returning to the queue. Check `Job.can_pause` for the current capability. Activity asks before canceling a job. A running job reports canceling until cleanup finishes. Each change checks the job owner and persistence context.

**Settings** at `/settings` controls creation, selling, online use and app profiles through `/api/v1/safety/settings`. Access, face and pet detection, source folders, import history, ZIP backup, restoration and configuration transfer have their own library operations. Display choices include theme, text size, reading direction, language, motion, handedness and expert names. Owner settings cannot switch off a required cover.

**Rules** at `/rules` reads the policy rows. Try an app with `/rules?app=<id>` and change one fact to see the server's decision. The example calls `POST /api/v1/safety/decide`. Changing an example never writes a setting, authorizes payment or releases a picture.

## What changes the next choice

The record for a model and operation is private to one owner. `model_evidence` holds runs, measured profiles, ratings, comparisons and evaluation receipts. Migration 0003 folds earlier successful and failed job traces, measurements, profiles and ratings into this table. A matching trace and sample count once. Unmatched timing samples remain available for aggregate statistics. The storage manager needs cross-owner last-use information to protect shared weights.

`GET /api/v1/evidence/{operation}` reads the model preview and returns `model_id`, `reason`, `estimated_seconds`, `model_bytes`, `peak_bytes`, `setup_bytes`, `local_file`, `manual_install`, `wins` and `picks`. The peak includes temporary space and model files. Add `setup_bytes` once for the shared runtime. Zero bytes can mean an unknown size. Calculating these sizes makes no request to the model source and reserves no disk space. An optional `model` asks about one specific choice. A wait uses the median of duration plus queue time across up to 21 recent successful runs for that owner, operation, model and hardware tier. Zero means unknown.

A try-out at `/toolkit?tab=try` needs two ready local models for the same tool. New picture uses the same words for each pair. Cut out and Remove use three chosen photos, one per round. Remove uses Studio’s brush to mark a single selection for both repairs. The AI submit route accepts the immutable owned upload in `input_ref` and an owned selection in `mask_ref`. Each replaces the corresponding multipart file. Each round uses the same seed for both models, shuffles their order, and waits for both pictures to load. It requests no purchase, download or online fallback. Covered and private results do not appear in the comparison. A broken preview can be loaded again without another generation. After three rounds the names and totals link back to each model.

- `POST /api/v1/evidence/pick` accepts job IDs in `left`, `right` and `winner`. An empty winner means a tie. The server checks ownership, successful output, task, distinct models, matching photo and selection or words, and shared seed. Repeating a pair never adds another vote. A tie counts for neither model.
- With only `winner`, the same endpoint records a selected Studio take as a positive preference. A manual rating or note takes precedence.
- Automatic balanced selection compares eligible local choices. An installed model comes before a missing one. Repeated execution failures count against the model. Safety refusals never count as faults. Among reliable candidates the smoothed fraction `(wins + 1) / (picks + 2)` compares owner choices. Automated comparisons have a separate history window and cannot crowd out human choices. A completed quality evaluation with promotion evidence and ordinary ratings inform ties. Explicit defaults and named choices still undergo capability, rights and execution checks. A local preference cannot move an operation to a paid service.

## Reproduce the checks

Run in `scenarios/image-tools` with the UI dependencies installed and the ordinary browser-test prerequisites.

```sh
IMAGE_TOOLS_TEST_SCRIPT="$PWD/scripts/browser/house.py" make browser-test
IMAGE_TOOLS_TEST_SCRIPT="$PWD/scripts/browser/model_setup.py" make browser-test
(cd ui && pnpm exec vitest run src/house)
(cd api && go test ./internal/{evidence,database,measures,models,jobs,jobrunner,adapters,backends} ./handlers/api/{evidence,measures} ./handlers/{adapters,jobs,models})
```

Set `IMAGE_TOOLS_TEST_SHOTS` to a directory to save desktop, phone, Japanese and Arabic captures. The disposable server checks the empty-installation case for comparisons. The model setup script changes and restores a built-in model default and availability, compares the catalog and setup estimates, and rejects the install request in the browser to check the visible error without downloading a model. Component tests drive all six simulated results. API tests use synthetic job records to exercise real storage, selection, privacy, time estimates and scheduling. `TestMakerVectors` replays the eight selection cases from `core/vectors.json`. None of these fixtures require real pictures or a paid model.

## Open a deferred report

This check submits a synthetic PNG to the built-in probe, waits on the job and opens its link from a desktop keyboard and a phone touchscreen. It checks that the report is fetched only when requested, then verifies the dimensions, format and return to Activity. Run from the scenario directory.

```sh
IMAGE_TOOLS_TEST_SCRIPT="$PWD/scripts/browser/activity.py" make browser-test
```

## Compare two installed repair methods

For an offline check on Linux, use a host with an existing Big-LaMa 1024 export, the two classifiers named by the local safety profile, and Python with ONNX Runtime, Pillow and NumPy. Give the test the absolute path of the directory that contains the model folders. The script below uses the standard path.

```sh
IMAGE_TOOLS_TRYOUT_ROOT="$HOME/.vrooli/data/vrooli/image-tools/models" \
IMAGE_TOOLS_TEST_SCRIPT="$PWD/scripts/browser/tryout.py" make browser-test
```

The fixture copies the named files to a new catalog. It checks the export receipt and classifier hashes, loads the ONNX model and enables only the copied export. The built-in fill tool requires no install folder. The disposable API disables automatic acquisition. An absent model, missing required check or insufficient disk reserve must stop the run. Set `IMAGE_TOOLS_TEST_SHOTS` to capture screenshots and `comparison.webm`.

The browser taps once on the first illustrated cup and draws on the next two. The same Studio brush supplies both the preview and the full-size selection. The job stream reports progress until the result is ready. The browser reads each result once, checks for distinct repairs and votes for the provider that automatic selection initially passed over. Studio then opens the next repair card with that provider’s measured wait and the reason for choosing it. The script submits another repair without a model override and checks the provider and released result. The recorded choices are scripted. They test the preference mechanism and carry no claim of visual superiority.
