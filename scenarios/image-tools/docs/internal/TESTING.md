# Checking Tarazed

## Shared guidance

Use [Test Genie](../../../../docs/TESTING.md) for a scenario verdict. Run `vrooli scenario test image-tools` at the repository root. For a server-owned run execute the exact wait command printed by the launcher once. Check the phase results and their observations. A completed process may still report a failed or unevaluated phase.

The [requirements registry](../../requirements/README.md) maps product outcomes to tests. The [flow map](../concepts/FLOWS.md) explains which system owns a transition. A green unit test cannot attest to device latency, a real purchase or a person's experience.

## Scenario-specific testing

Run make targets in `scenarios/image-tools`. Use a disposable installation for import, settings, erase and payment tests. The browser harness starts its own Go API and UI proxy with isolated storage. Never aim fixture writers at a running personal installation. The UI must have its lockfile dependencies installed.

| Check | Method | Passing observation |
|---|---|---|
| Documentation and traceability | `make requirements-check` | Every PRD target maps to an existing check. Registered browser selectors resolve. |
| Tool contracts | `make capability-check capability-e2e` | Catalog, bindings, generated clients and examples agree. A newly added tool executes by CLI and typed call. |
| Access and consumers | `make access-check` | Local, tunnel identity, two shared owners and guest access obey boundaries. Caller fixtures reach the service. |
| Running home installation | `make verify-running` | UI and API report the same ready build and start operation. The expected files are served and the home screen renders at both widths. |
| Installation and delivery | `make browser-test` | From an empty installation, bring in photos, search, edit details, restore, enter guest view and download a copy. |
| Library size | `make browser-scale` | At 200,000 entries, check inline previews, time to the first decoded full thumbnail, empty viewports and mounted images. |
| Recovery | `make library-recovery` | Interrupt a 30,000-file import, reopen it, restore a backup in an empty home and verify hashes and relationships. Stop another process mid-restore and verify cleanup and retry. |
| CLI transfers | `(cd api && go test -tags=image_tools_transfer -count=1 ./internal/library)` | Run against a temporary service. Interrupt an upload, retry only the failed original, reconnect a moved file and resume a portable backup after a lost response. |
| Desktop | `make desktop-check DESKTOP_PLATFORM=linux` | The packaged application opens, transforms a synthetic picture and shuts down in an isolated home. Windows and Mac require native qualification. |

### Browser evidence

After a home restart, `make verify-running` reads the lifecycle ports and compares the running client with `ui/dist`. For a recorded journey, pass its original Vite output directory to `python3 scripts/check_running.py --bundle "$bundle"`. The JSON receipt includes a digest per file. The comparison accounts for the base URL and experience script that Vrooli adds at request time. The check uses Chrome, Python Playwright and Requests. It opens the home screen in fresh browser contexts without writing fixtures, taking screenshots or collecting any photo text. An HTTP 200 response containing only health JSON fails this check.

Run `make browser-suite` to build the application once and execute each registered browser check in an independent home. The command writes a JSON result to standard output and the test log to standard error. The scale case builds 200,000 temporary entries. Some checks need the invented v4.1 Web Studio collection and FFmpeg. The model comparison, license import and screen recordings have separate prerequisites.

Use `python3 scripts/browser_suite.py --list` to see which requirements share a check. Pass an ID such as `IMG-P0-022` to run only its scripts. An unknown ID fails before the build begins. A failed script leaves the other checks runnable and makes the final exit status nonzero.

The [scripts](../../scripts/browser) run against the same compiled service as the first-run check. Select a script with `IMAGE_TOOLS_TEST_SCRIPT=../scripts/browser/routes.py make browser-test`. Paths are relative to the Go package in `api`. Chrome, Python Playwright, Pillow and Requests must be available. Run the default build path for a final check. A cached bundle is only useful when its source identity is known.

- `scale.py` checks that all indexed items on each requested page have a miniature. It records any frame with no visible decoded image and reports the scroll offset and miniature count. The first full thumbnail has a separate one-second budget. `IMAGE_TOOLS_COLD=1 make browser-scale` omits the seeded miniatures while keeping the same frame and timing checks.
- `routes.py` checks the seven main locations and populated screens at two widths. Check accessible names, keyboard use and contrast on meaningful page content.
- `studio.py`, `studio_batch.py`, `studio_make.py` and `studio_clip.py` exercise pixel boundaries, replay, incompatible inputs and clip results. A refusal is evidence about error recovery only. A clip still queued after 15 seconds fails with the current job state. Check Jobs for the resource that held the run and repeat when capacity is available.
- `studio.py` also opens the versions dialog by touch. Check the English count at 390 pixels and Japanese and Arabic with larger type at 320. The button must remain at least 44 by 44 pixels, with the full count available to a screen reader.
- `compare_design.py` captures ten v4.1 states at 1440 × 906 and 390 × 790. Set `IMAGE_TOOLS_COMPARISON` to a fresh absolute directory. It reads the invented reference collection from the local Web Studio work. The comparison and recording scripts wait for the Lino print preview to decode. Its first image is the original photograph, so checking for any loaded image can capture a misleading result.
- `tour.py` records desktop or touch interactions. Set `IMAGE_TOOLS_RECORDING` to an empty absolute directory and `IMAGE_TOOLS_PHONE=1` for touch. Inspect the downloaded image, decision and saved version as well as the recording. Emulation leaves real iPhone testing open.

### Focused regressions

Run `go test ./...` separately in `api` and `cli`. Run `pnpm exec tsc --noEmit`, `pnpm exec eslint src` and `pnpm exec vitest run --coverage` in `ui`. Run `make coverage-floors` for the seven package-specific checks. A nonzero test exit fails the gate even when the reported percentage is high. The UI floor applies to lines, statements, functions and branches. Browser recordings cannot stand in for coverage.

Exercise access refusal before data fetch, error retry, owner changes across tabs, a missing or stale receipt, fallback after an unavailable model and resumption after a killed worker. Verify both the rendered status and persistent state. See [permissions](../reference/permissions.md), [steps](../reference/steps.md) and [the library](../reference/library.md).

## Attended GPU end-to-end (conditioning + import)

Reserve an approved host and compatible, licensed assets first. A driver probe, a skipped target or an older receipt leaves current qualification open. Do not preempt other workloads or enable a paid fallback to obtain a pass.

| Target | Additional requirements | Check |
|---|---|---|
| `make gpu-e2e` | Local text-to-image runtime and weights | Inspect dimensions, model identity and a real output. |
| `make gpu-e2e-import` | Approved repository in `IMAGE_TOOLS_E2E_IMPORT_REPO` | Inspect inferred family and a picture made with that import. |
| `make gpu-e2e-lora` | Compatible SD1.5 base and LCM adapter | Compare the adapted result against a fixed baseline. |
| `make gpu-e2e-controlnet` | A control map in `IMAGE_TOOLS_E2E_CONTROL_IMAGE_KEY` | Verify structure follows the intended condition. |
| `make gpu-e2e-ipadapter` | Reference in `IMAGE_TOOLS_E2E_REF_IMAGE_KEY` | Check the subject or style is actually conditioned. |
| `make gpu-e2e-conditioning` | All three adapter prerequisites | Check each constituent verdict. |

Record the device, date, model and adapter revisions, input asset reference, result and visible effect. Renew the corresponding manual attestation through the requirements owner. [Adapter registry](../reference/adapter-registry.md) documents compatibility. [Performance](PERFORMANCE.md) describes measurement limits.
