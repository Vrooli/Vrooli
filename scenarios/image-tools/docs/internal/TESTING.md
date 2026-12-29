# Checking Tarazed

## Shared guidance

Use [Test Genie](../../../../docs/TESTING.md) for a scenario verdict. Run `vrooli scenario test image-tools` at the repository root. For a server-owned run execute the exact wait command printed by the launcher once. Check the phase results and their observations. A completed process may still report a failed or unevaluated phase.

The [requirements registry](../../requirements/README.md) maps product outcomes to tests. The [flow map](../concepts/FLOWS.md) explains which system owns a transition. A green unit test cannot attest to device latency, a real purchase or a person's experience.

## Scenario-specific testing

Run make targets in `scenarios/image-tools`. Use a disposable installation for import, settings, erase and payment tests. The browser harness starts its own Go API and UI proxy with isolated storage. Never aim fixture writers at a running personal installation. The UI must have its lockfile dependencies installed.

| Check | Method | Passing observation |
|---|---|---|
| Documentation and traceability | `make requirements-check` | Every PRD target maps to an existing check. Registered browser selectors resolve. |
| Package and test ownership | `architecture-cartographer domains extract image-tools --json`, then `architecture-cartographer audit run image-tools --json` | The [domain inventory](../concepts/DOMAINS.md) covers the code in each requirement. Check the audit for unowned paths, cycles and imports crossing boundaries. The audit exits with a nonzero status when it finds violations. |
| Tool contracts | `make capability-check capability-e2e` | Catalog, bindings, generated clients and examples agree. A newly added tool executes by CLI and typed call. |
| Access and consumers | `make access-check` | Local, tunnel identity, two shared owners and guest access obey boundaries. Caller fixtures reach the service. |
| Running home installation | `make verify-running` | UI and API report the same ready build and start operation. The expected files are served and the home screen renders at both widths. |
| Installation and delivery | `make browser-test` | From an empty installation, bring in photos, search, edit details, restore, enter guest view and download a copy. |
| Library size | `make browser-scale` | At 200,000 entries, check inline previews, time to the first decoded full thumbnail, empty viewports and mounted images. |
| Recovery | `make library-recovery` | Interrupt a 30,000-file import, reopen it, restore a backup in an empty home and verify hashes and relationships. Stop another process mid-restore and verify cleanup and retry. |
| CLI transfers | `(cd api && go test -tags=image_tools_transfer -count=1 ./internal/library)` | Run against a temporary service. Interrupt an upload, retry only the failed original, reconnect a moved file and resume a portable backup after a lost response. |
| Desktop | `make desktop-check DESKTOP_PLATFORM=linux` | The packaged application opens, transforms a synthetic picture and shuts down in an isolated home. Windows and Mac require native qualification. |

### Studio preview latency

From `api`, run the preview checks and compare repeated edits on the same host.

```sh
go test -race -run 'TestPreview|TestMaskPreservesEveryOutsidePixel' ./internal/steps
go test -run '^$' -bench BenchmarkStudioPreview -benchtime=8x -count=3 -cpu=4 ./internal/steps
```

The benchmark moves Sharpen on a generated 1920 × 1280 JPEG. It measures a 256 px tool tile and a 1024 px editor preview with and without a mask. Compare time, allocations and PNG response size together. Timing includes reading the source, checking the edit and encoding the result. Measure browser and network latency separately.

The server can share one reduced source per engine for 30 seconds across requests with the same owner, source digest and preview size. Each request still reads the original, enforces access and size limits, and checks permission again before release. The race tests exercise simultaneous edits, expiry and a failed privacy check on release.

### Browser evidence

After a home restart, `make verify-running` reads the lifecycle ports and compares the running client with `ui/dist`. For a recorded journey, pass its original Vite output directory to `python3 scripts/check_running.py --bundle "$bundle"`. The JSON receipt includes a digest per file. The comparison accounts for the base URL and experience script that Vrooli adds at request time. The check uses Chrome, Python Playwright and Requests. It opens the home screen in fresh browser contexts without writing fixtures, taking screenshots or collecting any photo text. An HTTP 200 response containing only health JSON fails this check.

Run `make browser-suite` to build the client, API and browser test binary once. Each registered check gets a new home, storage namespace, ports and processes. The boot deadline measures service startup. The separate five-minute limit includes fixture preparation and teardown for each case. The command writes a JSON result to standard output and the test log to standard error.

Choose a short temporary path with room for the 200,000-photo library and the installation's disk reserve. Chromium creates a Unix socket under that path. A small memory-backed filesystem can fit the library and still refuse a clip export. The registered scale check always uses indexed photos. Run the cold variant separately. Some checks need the invented v4.1 Web Studio collection and FFmpeg. The model comparison, license import and screen recordings have separate prerequisites.

Use `python3 scripts/browser_suite.py --list` to see which requirements share a check. Pass an ID such as `IMG-P0-022` to run only its scripts. An unknown ID fails before the build begins. A failed script leaves the other checks runnable and makes the final exit status nonzero.

The [scripts](../../scripts/browser) run against the same compiled service as the first-run check. Select a script with `IMAGE_TOOLS_TEST_SCRIPT=../scripts/browser/routes.py make browser-test`. Paths are relative to the Go package in `api`. Chrome, Python Playwright, Pillow and Requests must be available. Run the default build path for a final check. A cached bundle is only useful when its source identity is known.

- `activity.py` opens a queued report from its receipt, checks display order in Arabic and observes exactly one download after the user asks for it.
- `continuity.py` verifies one automatic refresh when the initial module is missing. After startup it interrupts Quick actions while a prompt is being edited, checks the text after closing the warning and recovers on explicit reload. It also tests a failed access refresh over a native modal and an HTTP 412 after an edit on another device. It reads back the effective settings after canceling and after applying a change.
- `model_setup.py` checks transfer size, temporary space, offline defaults, availability and a refused installation. It uses a local fixture and makes no model purchase or provider download.
- `photo_transfers.py` verifies a phone transfer, a rejected replay, recovery after a failed import and restoration into a separate library.
- `studio_tools.py` opens every instant card in the capability manifest, alternating phone and desktop. It decodes the final file and checks the saved operation. An offline library may hold text overlays for missing review models. With qualified models installed the overlay must complete.
- `studio_finish.py` resizes two photos, exercises Compare and checks every downloaded RGB pixel against the saved result on desktop and phone.
- `studio_recovery.py` verifies sketch pixels, manual crop bounds, setup handoff and retaining both edits after a conflict.

### Verify face selection and deblur with installed weights

The following run copies the installed local models into a disposable home and verifies their checksums and load tests offline. It uses invented Web Studio portraits, confirms the edit for those fixtures, compares the changed pixel bounds against the fourth portrait and runs phone deblur. Set `IMAGE_TOOLS_FLOW_VIDEO` to a directory to retain both browser recordings. Run from the scenario directory.

```sh
IMAGE_TOOLS_TRYOUT_ROOT="$HOME/.vrooli/data/vrooli/image-tools/models" \
IMAGE_TOOLS_QUALIFICATION_PYTHON="$HOME/.vrooli/cache/vrooli/image-tools/pyenv/bin/python" \
IMAGE_TOOLS_QUALIFICATION_MODELS=hyperswap-1a-256,nafnet \
IMAGE_TOOLS_TEST_SCRIPT="$PWD/scripts/browser/studio_faces.py" make browser-test
```

### Other browser journeys

Run the [household exercise](../reference/license.md#replay-the-business-transition) separately with `python3 -B scripts/browser/purchase.py`. It uses a disposable shop, two isolated installations and a synthetic issuer. A successful exercise demonstrates product behavior up to the payment boundary. A live charge needs separate authorization and verification.

- `scale.py` checks that all indexed items on each requested page have a miniature. It records any frame with no visible decoded image and reports the scroll offset and miniature count. The first full thumbnail has a separate one-second budget. `IMAGE_TOOLS_COLD=1 make browser-scale` omits the seeded miniatures while keeping the same frame and timing checks.
- `routes.py` checks the seven main locations and populated screens at two widths. Check accessible names, keyboard use and contrast on meaningful page content.
- `studio.py`, `studio_batch.py`, `studio_make.py` and `studio_clip.py` exercise pixel boundaries, replay, incompatible inputs and clip results. Reopen a saved prompt in Studio. Check that a missing reviewer leaves an editable collage with both sources and that retry uses the same revision. A refusal is evidence about error recovery only. The offline clip check allows 15 seconds. For a full review, use the tryout root and Python environment above with `IMAGE_TOOLS_QUALIFICATION_MODELS=$(jq -r '.profiles.local | [.face.id,.age.id] | join(",")' api/internal/safety/profiles.json)` and `IMAGE_TOOLS_TEST_SCRIPT=../scripts/browser/studio_clip.py make browser-test`. Export the model list before invoking Make. This path allows 90 seconds and requires a finished result for each operation. Check Jobs for the resource that held the run and repeat when capacity is available.
- `studio.py` also opens the versions dialog by touch. Check the English count at 390 pixels and Japanese and Arabic with larger type at 320. The button must remain at least 44 by 44 pixels, with the full count available to a screen reader.
- `compare_design.py` captures ten v4.1 states at 1440 × 906 and 390 × 790. Set `IMAGE_TOOLS_COMPARISON` to a fresh absolute directory. It reads the invented reference collection from the local Web Studio work. The comparison and recording scripts wait for the Lino print preview to decode. Its first image is the original photograph, so checking for any loaded image can capture a misleading result.
- `tour.py` records desktop or touch interactions. Set `IMAGE_TOOLS_RECORDING` to an empty absolute directory and `IMAGE_TOOLS_PHONE=1` for touch. Inspect the downloaded image, decision and saved version as well as the recording. The tour also opens a setup quote and turns off paid work in its disposable home. It checks the setting through the API. Emulation leaves real iPhone testing open.

### Check served image operations

From `scenarios/image-tools`, run the groups that match the change. The check
needs Go, Python 3, Pillow and Requests. It compiles the API in a disposable
directory for each group. It creates test pictures and its own loopback server.
No UI build or running installation is needed.

```bash
python3 scripts/qualify_capabilities.py pixels observe reports motion > checks.json
```

`pixels` runs the compute catalog with a missing-reviewer control. `reports`
checks quality, duplicate fingerprints and image properties. `observe` retries
a report, changes the input under the same ID, disconnects and reconnects.
It attempts cancellation if still active. `motion` verifies the checksums and
decoded dimensions of three distinct parallax frames.

To exercise installed local models, pass an absolute path to the weights
directory and the locked Image Tools interpreter. For a standard installation
the following runs each group in sequence.

```bash
python3 scripts/qualify_capabilities.py \
  --weights "$HOME/.vrooli/data/vrooli/image-tools/models" \
  --python "$HOME/.vrooli/cache/vrooli/image-tools/pyenv/bin/python" \
  read cutout isnet pose depth segment repair enlarge > local-checks.json
```

Select one group to investigate a failure. `read` covers OCR, classification
and the two composed edits that require reviewers. `cutout` and `isnet` each
repeat removal three times. `pose` reads a line drawing. `depth` derives
normals from measured depth. `segment` locates a named object. `repair`
checks changes inside a mask and requires an existing LaMa export. Only the
disposable registry enables that export. `enlarge` uses the installed NCNN
runtime and a software Vulkan device for enlargement and grain removal.

The check copies local artifacts, validates them through the installer,
smoke-tests eligible loads and requests CPU-only execution. Allow temporary
space for the selected weights and their reviewers. A failed setup, unavailable
capacity, missing tool, wrong result or incomplete run exits nonzero. Inspect
`groups[].checks[]` for job events, elapsed milliseconds, verified hashes
and execution details. Logs go to stderr. A successful refusal only tests the
named hold. GPU, paid providers and arbitrary imported models are outside these groups.

For repeatable pixel performance measurements use
`(cd api && GOMAXPROCS=2 go test ./internal/ops -run '^$' -bench '^BenchmarkPhoto$' -benchtime=3x -count=3)`.
Compare the same host and thread count across runs. The benchmark covers
lighting and print preparation on 1800 × 1200 input without HTTP or disk time.

### Focused regressions

Run `go test ./...` separately in `api` and `cli`. Run `pnpm exec tsc --noEmit`, `pnpm exec eslint src` and `pnpm exec vitest run --coverage` in `ui`. Run `make coverage-floors` for the seven package-specific checks. A nonzero test exit fails the gate even when the reported percentage is high. The UI floor applies to lines, statements, functions and branches. Browser recordings cannot stand in for coverage.

Exercise access refusal before data fetch, error retry, owner changes across tabs, a missing or stale receipt, fallback after an unavailable model and resumption after a killed worker. Verify both the rendered status and persistent state. See [permissions](../reference/permissions.md), [steps](../reference/steps.md) and [the library](../reference/library.md).

## Attended GPU end-to-end (conditioning + import)

Reserve an approved host and compatible, licensed assets first. A driver probe, a skipped target or an older receipt leaves current qualification open. Do not preempt other workloads or enable a paid fallback to obtain a pass.

| Target | Additional requirements | Check |
|---|---|---|
| `make gpu-e2e` | Installed default generator, Python 3, ffprobe and ffmpeg | Decode the output and match the plan, GPU job, capacity budget and release. |
| `make gpu-e2e-import` | Approved repository in `IMAGE_TOOLS_E2E_IMPORT_REPO` | Inspect inferred family and a picture made with that import. |
| `make gpu-e2e-lora` | Compatible SD1.5 base and LCM adapter | Compare the adapted result against a fixed baseline. |
| `make gpu-e2e-controlnet` | A control map in `IMAGE_TOOLS_E2E_CONTROL_IMAGE_KEY` | Verify structure follows the intended condition. |
| `make gpu-e2e-ipadapter` | Reference in `IMAGE_TOOLS_E2E_REF_IMAGE_KEY` | Check the subject or style is actually conditioned. |
| `make gpu-e2e-conditioning` | All three adapter prerequisites | Check each constituent verdict. |

For the default generator use `GPU_E2E_OUT=/path/to/new.png make gpu-e2e`.
An unused PNG path protects previous evidence. The sibling directory
`new.receipts/` contains the preview, operation ID, submission, live event
stream, delivered result and durable job. The test repeats the same operation
ID for the download and checks the server retained one job. The default
900-second watch includes queue time. Set `GPU_E2E_TIMEOUT_SECONDS` to change
it. On timeout the test cancels its own unfinished job and checks its final state.
Without a path the test prints a new temporary directory. A missing runtime,
unavailable GPU, changed model, missing release or mismatched budget fails
the run. A successful preview alone cannot pass. Streamed Klein jobs also
have to keep peak reserved CUDA memory inside the allocator limit. Native
device allocations lie outside that counter. Inspect the picture for quality
and use the receipts for scheduling evidence.

For a slow streamed Klein job, inspect `progress.jsonl` or follow
`image-tools jobs watch <id>`. Percentages mark stages. A layer counter
identifies the block being entered, while a sampling step without a layer
records a completed step. Several layers can share a percentage. Compare
elapsed time, worker disk reads and host I/O pressure alongside GPU usage.
A CUDA context can be idle while the worker faults model pages into RAM.

On Linux, after a streamed block takes over 250 ms the worker can read the
next block's mapped checkpoint ranges in parallel (four 4 MiB buffers at
most). These are ordinary reclaimable file pages. Unmapped tensors and fast
blocks follow the normal loader path. To evaluate a change, hold model,
seed, dimensions, prompt and placement constant, compare decoded pixels
and report host pressure. A warm repeat alone cannot establish a speedup.

Use `image-tools jobs watch <id> --json` to observe a live submission. Each line is
a complete progress event. Heartbeats can repeat the same timestamp. A denied
job retains the measured wait across rechecks until preparation advances or
the job leaves that route. For staged Klein, expect the text encoder, prompt
encoding, image model, sampling steps and image completion before safety
review. Percentages mark work stages and do not predict remaining time.
Only a terminal receipt proves completion and release.

Record the device, date, model and adapter revisions, input asset reference, result and visible effect. Renew the corresponding manual attestation through the requirements owner. [Adapter registry](../reference/adapter-registry.md) documents compatibility. [Performance](PERFORMANCE.md) describes measurement limits.
