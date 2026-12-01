# Book Collection Bench

Reusable measurement and find/open harness for collection UIs. NB8 validates the real NB7 release index and runs only against its exact release assets. The metadata fixture only exercises harness logic; it is not a collection, a cover set, visual evidence, or an operator review.

## Local metadata-only check

```sh
npm test
node src/cli.mjs fixture --count 500 --out /tmp/book-fixture.json
node src/cli.mjs validate-fixture /tmp/book-fixture.json
node src/cli.mjs tasks --count 500
```

The fixture contains titles and stable IDs only. It cannot pass release validation or produce a runtime evidence receipt. The 500-row fixture retained in `fixtures/metadata-500.json` is explicitly a generated, metadata-only test file.

## Release manifest gate

The NB7 owner exports a normalized `vrooli.book-collection-bench/v1` manifest beside the source release index. `releaseIndex.path` is relative to the normalized manifest. Every item includes `id`, `title`, `releaseId`, `cover.path`, `cover.sha256`, plus JSON Pointer paths in `sourcePointers` that resolve those values back into the exact NB7 index record. This format is an NB8 adapter contract; adapt it only after inspecting the real NB7 index. The gate checks source index hash, pointer consistency, unique item IDs, path containment, cover hash, and image signatures. It deliberately rejects the separate metadata fixture schema.

For NB7 R2, the validated source has 12 candidate image assets across four printed-title records. Validation exposes four real books, each holding its three alternatives. No candidate is operator-selected. `buildMechanicalLoadDataset(validatedRelease, 100|500)` creates a separate mechanical performance/search stress list using repeated exact validated images and explicit synthetic row labels. It is not eligible for taste review or a claim of that many distinct real books. Real acceptance tasks target the four printed titles; the 100/500 rows are separate stress conditions. Report 12 unique image assets for four real books.

```sh
node src/cli.mjs validate-release /path/to/nb8-release-manifest.json --assets-root /path/to/nb7-release-assets --out /path/to/validated-release.json
```

Until that command succeeds on a real NB7 release, no runtime result can be marked as visual evidence.

## Page instrumentation API

Import the supported surface from `src/index.mjs` (or the package root after local workspace linking): `validateReleaseManifest`, `DEVICE_PROFILES`, `createContextOptions`, `runCondition`, and `runComparisonMatrix`.

`DEVICE_PROFILES` exports the fixed 1440×900 desktop (DPR 1) and 390×844 phone (DPR 3) profiles and their Playwright context options. `runCondition({...})` accepts a Playwright-compatible Page, a successfully validated release manifest, exact build hash, presentation/baseline identity, and measured device/browser conditions. It checks task item identity against the validated index, derives an exact-title query and a unique non-leading title-token query against two different items, captures browser name/version, user agent, viewport, screen, device scale, reduced-motion preference, and visibility, then captures a 60-second warmed rAF sample and runs profile-appropriate pointer, keyboard, touch, reduced-motion, and list-fallback paths for both tasks. It returns a JSON receipt and raw frame/memory samples; callers persist both next to their experiment artifacts. For touch variants, use `createContextOptions(DEVICE_PROFILES.phone)` when creating the Playwright context. `capturePage(page, {durationMs: 60000, warmupMs: 2000})` can be used independently. The receipt code labels JS heap scope and makes unavailable memory explicit, and marks visibility or viewport interruptions invalid for controlled comparison. rAF deltas are browser scheduling intervals, not a direct GPU timing measure.

`runComparisonMatrix()` owns the five-presentation order (plain-library baseline plus four alternatives) and rotates starting order for each repeat so one candidate is not always first. Provide a `runOne` callback that creates the appropriate isolated page/context, invokes `runCondition`, persists raw evidence and the receipt, and closes that context before returning. The commission measurement contract calls for five repeated samples per presentation/device configuration.

Collection implementations under evaluation share these semantics:

- `[data-bench-ready="true"]` marks the mounted collection and has `data-book-count` equal to distinct book-record count (four for the current NB7 source), including when cards are virtualized.
- `[data-bench-search]` is the semantic search input.
- `[data-book-result][data-book-id="<source book id>"]` marks each visible real-title match after query filtering; the harness requires a unique visible result before opening. Mechanical stress rows use their explicit synthetic IDs and are run separately.
- `[data-book-open]` is that result's unique semantic open control.
- `[data-book-detail-id="<release id>"]` is the visible opened-book identity.
- `[data-bench-list-toggle]` toggles the list fallback; the active list has `[data-bench-list-mode="true"]`.

The search control must be a labelled `<input type="search">`, `<textarea>` with `role="searchbox"`, or equivalent labelled searchbox; book open controls must be native buttons/links or focusable elements with button/link semantics. Each control remains keyboard-operable and has a non-empty accessible name containing the full target title for open actions. The harness verifies that the opened identity equals the requested release index ID. It uses `emulateMedia(reducedMotion)` and `tap()` for touch runs, and flags active Web Animations API effects over 100 ms in reduced-motion tasks.

## Run matrix and limits

The NB8 measurement contract defines four real source books plus separate 100/500-row repeated-image mechanical stress conditions, desktop/phone viewports, five 60-second samples with warm-up, rotated alternative order, and task matrix. The harness records exact release/build hashes, environment, raw intervals, summaries, memory source, visibility/viewport changes, and task outcomes. It cannot itself qualify a real ChatGPT host or identify GPU memory; host acceptance and phone-device testing must be recorded separately.

`src/run-browser.mjs` is the local Playwright runner. It uses the already-present Chrome executable and BAS `rebrowser-playwright` module; it does not download or install either. It refuses to run without matching RAM/CPU claim IDs, producer PID/start identity, active disk lease path, and a disk-reserved output/temp path. Keep private capability files outside the evidence directory. Use the Capacity Broker route recorded in the NB8 checkpoint; never infer admission from `df` alone.
